import { AppError } from '../errors.js'
import { randomUUID } from 'node:crypto'
import { heartbeatMs, recoveryMs, repeat } from './lease.js'
import { pool, recoverInterruptedTasks } from '../db.js'
import { describeProvider, getPreferences, reserveRequest, resolveCredential, resolveProviderModel } from '../settings.js'
import type { Task } from '../../../shared/contracts.js'
import type { AgentMessage } from '@earendil-works/pi-agent-core'
import type { AiActor, AiInput, PreviewInput, AgentOutcome, TaskRow } from './types.js'
import { guardSources, prepareSources, searchSources } from './sources.js'
import { previewInput } from './model-input.js'
import { runAgent } from './runtime.js'
import { assertReplay, cancelTask, claimTask, createTask, findRequest, finishTask, loadTask, previewHistory, renewTask, saveProgress, taskView } from './repository.js'

interface ActiveRun { owner: string; provider: string; controller: AbortController }
export class AiService {
  private readonly active = new Map<string, ActiveRun>()
  private readonly owned = new Set<Promise<unknown>>()
  private closing = false
  private readonly stopRecovery = repeat(recoveryMs, recoverInterruptedTasks, () => {
    console.error('AI task recovery failed', { code: 'ai_recovery_failed' })
  })

  async preview(actor: AiActor, input: PreviewInput) {
    this.assertOpen()
    validateInput({ ...input, idempotencyKey: 'preview' })
    const sources = await prepareSources(actor.rag, input.documentIds)
    const pins = sources.map(source => source.pin)
    const history = await previewHistory(actor.owner, input, pins)
    await guardSources(actor.rag, pins)
    return previewInput({ ...input, sources, history })
  }

  create(actor: AiActor, input: AiInput): Promise<Task> {
    this.assertOpen()
    return this.track(this.createOwned(actor, input))
  }

  private async createOwned(actor: AiActor, input: AiInput): Promise<Task> {
    this.assertOpen()
    validateInput(input)
    const existing = await findRequest(actor.owner, input.idempotencyKey)
    if (existing) { assertReplay(existing, input); return taskView(existing) }
    const preferences = await getPreferences(actor.owner)
    if (input.expectedPreferencesRevision !== undefined && input.expectedPreferencesRevision !== preferences.revision) {
      throw new AppError(409, 'preferences_changed', '默认模型或发送设置已变化，请刷新并重新确认本次发送。')
    }
    if (!preferences.allowAi) throw new AppError(409, 'permission_required', '请先在 API Key 页面允许 AI 处理你确认的资料。')
    if (!preferences.dailyLimit) throw new AppError(429, 'daily_limit', '请先设置本日模型请求额度。')
    const credential = await resolveProviderModel(actor.owner, preferences.providerId, preferences.modelId, input.expectedProviderRevision)
    const revision = credential.revision
    credential.apiKey = ''
    const sources = await prepareSources(actor.rag, input.documentIds)
    if (input.kind === 'rewrite' && sources.filter(source => source.pin.kind === 'resume').length !== 1) {
      throw new AppError(422, 'resume_required', '请为每次改写选择一份简历。')
    }
    this.assertOpen()
    const created = await createTask(actor.owner, { ...input, sourcePins: sources.map(source => source.pin), modelId: preferences.modelId }, preferences, revision, history => {
      // Compare inside the session lock. A concurrent completed turn also
      // invalidates consent, even when the document versions are unchanged.
      if (input.previewDigest && previewInput({ ...input, history, sources }).digest !== input.previewDigest) {
        throw new AppError(409, 'preview_changed', '资料或会话内容已变化。请刷新预览后重新确认。')
      }
    })
    if (created.inserted && this.closing) {
      await finishTask(created.task, failedOutcome(new AppError(503, 'service_shutdown', '服务正在重启，本次任务已中断。')))
      return taskView(await loadTask(actor.owner, created.task.id))
    }
    if (created.inserted) {
      const controller = new AbortController()
      this.active.set(created.task.id, { owner: actor.owner, provider: preferences.providerId, controller })
      const pending = new Promise<void>(resolve => setImmediate(resolve)).then(() => this.execute(actor, created.task, created.history, sources, controller))
      void this.track(pending, created.task.id)
    }
    return taskView(created.task)
  }

  async get(owner: string, id: string): Promise<Task> { return taskView(await loadTask(owner, id)) }

  async cancel(owner: string, id: string): Promise<Task> {
    const row = await cancelTask(owner, id)
    const running = this.active.get(id)
    if (running?.owner === owner) running.controller.abort(new AppError(409, 'task_cancelled', '你已取消本次任务，已有输出已保留。'))
    return taskView(row)
  }

  abortProvider(owner: string, provider: string): void {
    for (const running of this.active.values()) {
      if (running.owner === owner && running.provider === provider) {
        running.controller.abort(new AppError(409, 'key_changed', '连接配置或 Key 已更新、停用或删除，本次任务已停止。'))
      }
    }
  }

  async close(): Promise<void> {
    this.closing = true
    for (const run of this.active.values()) run.controller.abort(new AppError(503, 'service_shutdown', '服务正在重启，本次任务已中断。请核对已有输出后重新发起。'))
    await Promise.allSettled([...this.owned, this.stopRecovery()])
  }

  private assertOpen(): void {
    if (this.closing) throw new AppError(503, 'service_shutdown', '服务正在重启，请稍后再试。')
  }

  private track<T>(pending: Promise<T>, taskId?: string): Promise<T> {
    this.owned.add(pending)
    void pending.then(() => this.owned.delete(pending), () => {
      this.owned.delete(pending)
      if (taskId) console.error('AI task state could not be persisted', { taskId, code: 'ai_persistence_failed' })
    })
    return pending
  }

  private async execute(actor: AiActor, task: TaskRow, history: AgentMessage[], sources: Awaited<ReturnType<typeof prepareSources>>, controller: AbortController): Promise<void> {
    let stopHeartbeat: ReturnType<typeof repeat> | undefined
    try {
      controller.signal.throwIfAborted()
      if (!await claimTask(task)) return
      stopHeartbeat = repeat(heartbeatMs, () => renewTask(task), () => {
        controller.abort(new AppError(503, 'service_shutdown', '任务已停止或无法确认连接，请核对已有输出。'))
      })
      controller.signal.throwIfAborted()
      const selected = await resolveProviderModel(actor.owner, task.provider_id, task.input.modelId, task.credential_revision)
      selected.apiKey = ''
      const pins = sources.map(source => source.pin)
      const citations = await searchSources(actor.rag, pins, task.input.message.trim().slice(0, 500))
      const outcome = await runAgent({
        model: selected.model, kind: task.kind, message: task.input.message,
        history, sources, controller, initialCitations: citations,
        maskContacts: task.input.maskContacts, sourceMode: task.input.sourceMode,
        credential: () => resolveCredential(actor.owner, task.provider_id, task.credential_revision),
        reserve: async () => {
          // A different replica may have cancelled this task since the last heartbeat.
          await renewTask(task)
          await reserveRequest(actor.owner)
        },
        guard: async () => {
          await guardSources(actor.rag, pins)
          if (!(await getPreferences(actor.owner)).allowAi) throw new AppError(409, 'permission_changed', 'AI 资料发送许可已关闭，本次任务已停止。')
        },
        search: query => searchSources(actor.rag, pins, query),
        progress: value => saveProgress(task, value),
      })
      if (outcome.status === 'succeeded') await guardSources(actor.rag, pins)
      await finishTask(task, outcome)
    } catch (error) {
      await finishTask(task, failedOutcome(error))
    } finally {
      await stopHeartbeat?.()
      this.active.delete(task.id)
    }
  }

  testConnection(owner: string, provider: string, options: { modelId?: string; expectedRevision?: number } = {}): Promise<{ ok: boolean; modelId: string; message: string }> {
    this.assertOpen()
    return this.track(this.checkConnection(owner, provider, options))
  }

  private async checkConnection(owner: string, provider: string, options: { modelId?: string; expectedRevision?: number }): Promise<{ ok: boolean; modelId: string; message: string }> {
    const preferences = await getPreferences(owner)
    const description = await describeProvider(owner, provider)
    const modelId = options.modelId ?? (preferences.providerId === provider ? preferences.modelId : description.models[0]?.id)
    if (!modelId) throw new AppError(422, 'invalid_provider', '请选择预设服务商。')
    const credential = await resolveProviderModel(owner, provider, modelId, options.expectedRevision ?? description.revision)
    const revision = credential.revision
    credential.apiKey = ''
    const controller = new AbortController()
    this.assertOpen()
    const key = randomUUID()
    this.active.set(key, { owner, provider, controller })
    try {
      const result = await runAgent({
        model: credential.model, kind: 'chat', message: '这是一次用户主动发起的 API 连接测试，请只回复 OK，不要调用工具。',
        history: [], sources: [], controller,
        // Always-thinking models share their response budget with reasoning.
        timeoutMs: credential.model.thinkingLevelMap?.off === null ? 60_000 : 30_000,
        requestLimit: 1, maxTokens: credential.model.thinkingLevelMap?.off === null ? 1024 : 64,
        credential: () => resolveCredential(owner, provider, revision), reserve: () => reserveRequest(owner, false),
        guard: async () => {}, search: async () => [], progress: async () => {},
      })
      if (result.status === 'succeeded') {
        controller.signal.throwIfAborted()
        await resolveCredential(owner, provider, revision)
        const updated = await pool.query('UPDATE job_assistant.credentials SET tested_at=now() WHERE owner=$1 AND provider=$2 AND revision=$3 AND enabled', [owner, provider, revision])
        if (updated.rowCount !== 1) throw new AppError(409, 'key_changed', '连接配置或 Key 已变化，请测试当前配置。')
      }
      return { ok: result.status === 'succeeded', modelId, message: result.status === 'succeeded' ? '模型已返回真实响应，连接可用。' : result.error ?? '模型测试未完成，请核对 Key 或稍后重试。' }
    } finally { this.active.delete(key) }
  }
}

function validateInput(input: AiInput): void {
  if (!['chat', 'rewrite', 'interview', 'review'].includes(input.kind) || !input.message.trim() || input.message.length > 20_000 || !input.idempotencyKey || input.idempotencyKey.length > 200 || input.documentIds.length > 20 || new Set(input.documentIds).size !== input.documentIds.length) {
    throw new AppError(422, 'invalid_ai_input', '请填写问题、选择资料后重新发起。')
  }
  if ([input.expectedPreferencesRevision, input.expectedProviderRevision].some(value => value !== undefined && (!Number.isSafeInteger(value) || value < 0))) {
    throw new AppError(422, 'invalid_revision', '请刷新并核对当前连接与默认模型配置。')
  }
  if (input.kind === 'review' && !input.sessionId) throw new AppError(422, 'interview_required', '请选择已回答过问题的模拟面试。')
  if (input.kind === 'rewrite' && input.sessionId) throw new AppError(422, 'standalone_rewrite', '请在简历优化页面单独发起改写。')
  if (input.kind === 'rewrite' && !input.documentIds.length) throw new AppError(422, 'resume_required', '请先选择需要改写的简历。')
}

function failedOutcome(error: unknown): AgentOutcome {
  const status = error instanceof AppError && error.code === 'service_shutdown' ? 'interrupted'
    : error instanceof AppError && ['task_cancelled', 'key_changed'].includes(error.code) ? 'cancelled' : 'failed'
  return { status, error: error instanceof AppError ? error.message : '任务未完成，请核对已有输出后重试。',
    output: '', citations: [], messages: [] }
}

export type { AiActor, AiInput } from './types.js'
