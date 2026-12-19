import { randomUUID } from 'node:crypto'
import type { PoolClient } from 'pg'
import type { AgentMessage } from '@earendil-works/pi-agent-core'
import type { ChatMessage, Preferences, Task, RagHit as PublicHit } from '../../../shared/contracts.js'
import type { RagHit } from '../rag/types.js'
import { liveLease } from './lease.js'
import { pool, transaction } from '../db.js'
import { canReviewInterview } from '../workspace-history.js'
import { AppError, notFound } from '../errors.js'
import type { AgentOutcome, AgentProgress, AiInput, PreviewInput, SourcePin, TaskInput, TaskRow } from './types.js'

interface SessionRow {
  id: string
  owner: string
  kind: 'chat' | 'interview'
  document_ids: string[]
  source_pins: SourcePin[]
  messages: ChatMessage[]
  pi_messages: AgentMessage[]
}
export interface CreatedTask { task: TaskRow; history: AgentMessage[]; inserted: boolean }

export function taskView(row: TaskRow): Task {
  return { id: row.id, documentIds: [...(row.input.documentIds ?? [])], kind: row.kind, sessionId: row.session_id, status: row.status,
    output: row.output, error: row.error, citations: publicCitations(row.citations ?? []),
    ...(row.usage ? { usage: row.usage } : {}), createdAt: row.created_at.toISOString(), updatedAt: row.updated_at.toISOString() }
}

function publicCitations(hits: RagHit[]): PublicHit[] {
  return hits.map(hit => ({ ...hit, source: { ...hit.source } }))
}

export function requestSignature(input: AiInput): string {
  return JSON.stringify({ kind: input.kind, message: input.message, documentIds: [...input.documentIds].sort(), sessionId: input.sessionId ?? null,
    sourceMode: input.sourceMode, maskContacts: input.maskContacts, previewDigest: input.previewDigest,
    expectedPreferencesRevision: input.expectedPreferencesRevision ?? null, expectedProviderRevision: input.expectedProviderRevision ?? null })
}

export function assertReplay(task: TaskRow, input: AiInput): void {
  const replay = task.input.expectedPreferencesRevision === undefined && task.input.expectedProviderRevision === undefined
    ? { ...input, expectedPreferencesRevision: undefined, expectedProviderRevision: undefined } : input
  if (requestSignature(task.input) !== requestSignature(replay)) {
    throw new AppError(409, 'idempotency_conflict', '这次操作编号已用于不同内容，请刷新后重新发起。')
  }
}

function pinSignature(pins: SourcePin[]): string {
  return JSON.stringify(pins.map(pin => [pin.id, pin.kind, pin.versionId, pin.policyId, pin.generation, pin.textSha256]).sort((a, b) => String(a[0]).localeCompare(String(b[0]))))
}

export async function findRequest(owner: string, key: string): Promise<TaskRow | undefined> {
  return (await pool.query<TaskRow>('SELECT * FROM job_assistant.tasks WHERE owner=$1 AND request_key=$2', [owner, key])).rows[0]
}

export async function loadTask(owner: string, id: string): Promise<TaskRow> {
  const row = (await pool.query<TaskRow>('SELECT * FROM job_assistant.tasks WHERE owner=$1 AND id=$2', [owner, id])).rows[0]
  if (!row) throw notFound()
  return row
}

export async function createTask(owner: string, input: TaskInput, preferences: Preferences, credentialRevision: number, verifyPreview: (history: AgentMessage[]) => void): Promise<CreatedTask> {
  return transaction(async db => {
    const current = (await db.query<{ provider_id: string; model_id: string; allow_ai: boolean; revision: number }>('SELECT * FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [owner])).rows[0]
    const existing = (await db.query<TaskRow>('SELECT * FROM job_assistant.tasks WHERE owner=$1 AND request_key=$2', [owner, input.idempotencyKey])).rows[0]
    if (existing) { assertReplay(existing, input); return { task: existing, history: [], inserted: false } }
    if (!current?.allow_ai || current.provider_id !== preferences.providerId || current.model_id !== preferences.modelId || current.revision !== preferences.revision) {
      throw new AppError(409, 'preferences_changed', 'AI 设置已变化，请核对后重新发起。')
    }
    await guardCredential(db, owner, preferences.providerId, credentialRevision)
    let sessionId: string | null = null
    let history: AgentMessage[] = []
    if (input.kind === 'rewrite') verifyPreview(history)
    else {
      const session = await ensureSession(db, owner, input)
      sessionId = session.id
      history = session.pi_messages ?? []
      verifyPreview(history)
      const busy = await db.query('SELECT id FROM job_assistant.tasks WHERE owner=$1 AND session_id=$2 AND status IN (\'queued\',\'running\') LIMIT 1', [owner, sessionId])
      if (busy.rowCount) throw new AppError(409, 'session_busy', '这个会话已有任务正在进行，请等待完成或先取消。')
      if (input.kind === 'review' && !await canReviewInterview(db, owner, session.id)) throw new AppError(409, 'interview_answer_required', '回答至少一道面试问题后，就可以复盘本场练习。')
      const message: ChatMessage = { role: 'user', content: input.message, createdAt: new Date().toISOString() }
      await db.query('UPDATE job_assistant.sessions SET messages=$3,updated_at=now() WHERE owner=$1 AND id=$2', [owner, sessionId, JSON.stringify([...session.messages, message])])
    }
    const task = (await db.query<TaskRow>(`INSERT INTO job_assistant.tasks(id,owner,request_key,kind,session_id,provider_id,credential_revision,status,input,updated_at)
      VALUES($1,$2,$3,$4,$5,$6,$7,'queued',$8,clock_timestamp()) RETURNING *`, [randomUUID(), owner, input.idempotencyKey, input.kind, sessionId, preferences.providerId, credentialRevision, JSON.stringify(input)])).rows[0]!
    return { task, history, inserted: true }
  })
}

function validateSession(row: SessionRow | undefined, input: PreviewInput, pins: SourcePin[]): asserts row is SessionRow {
  if (!row) throw notFound()
  const kind = input.kind === 'review' ? 'interview' : input.kind
  if (row.kind !== kind || pinSignature(row.source_pins ?? []) !== pinSignature(pins)) {
    throw new AppError(409, 'session_materials_changed', '会话资料或版本已变化，请新建会话后再选择资料。')
  }
  if (row.pi_messages?.some((item, index) => index % 2 === 0
    ? item.role !== 'user' || !('plainTurn' in item) || item.plainTurn !== 1
    : item.role !== 'assistant')) {
    throw new AppError(409, 'legacy_session', '旧版会话可能混有资料全文，已保留为只读。请新建对话或练习，重新选择需要发送的资料。')
  }
  if (JSON.stringify(row.pi_messages).length > 450_000) throw new AppError(409, 'session_context_limit', '这段会话较长，请新建会话继续。')
}

export async function previewHistory(owner: string, input: PreviewInput, pins: SourcePin[]): Promise<AgentMessage[]> {
  if (!input.sessionId) return []
  const row = (await pool.query<SessionRow>('SELECT kind, source_pins, pi_messages FROM job_assistant.sessions WHERE owner=$1 AND id=$2', [owner, input.sessionId])).rows[0]
  validateSession(row, input, pins)
  return row.pi_messages ?? []
}

async function ensureSession(db: PoolClient, owner: string, input: TaskInput): Promise<SessionRow> {
  const kind = input.kind === 'interview' || input.kind === 'review' ? 'interview' : 'chat'
  if (input.sessionId) {
    const row = (await db.query<SessionRow>('SELECT * FROM job_assistant.sessions WHERE owner=$1 AND id=$2 FOR UPDATE', [owner, input.sessionId])).rows[0]
    validateSession(row, input, input.sourcePins)
    return row
  }
  return (await db.query<SessionRow>(`INSERT INTO job_assistant.sessions(id,owner,kind,title,document_ids,source_pins)
    VALUES($1,$2,$3,$4,$5,$6) RETURNING *`, [randomUUID(), owner, kind, Array.from(input.message).slice(0, 36).join(''), JSON.stringify(input.documentIds), JSON.stringify(input.sourcePins)])).rows[0]!
}

async function guardCredential(db: PoolClient, owner: string, provider: string, revision: number): Promise<void> {
  const current = (await db.query<{ revision: number; enabled: boolean; present: boolean }>('SELECT revision,enabled,ciphertext IS NOT NULL AS present FROM job_assistant.credentials WHERE owner=$1 AND provider=$2', [owner, provider])).rows[0]
  if (!current?.enabled || !current.present || current.revision !== revision) throw new AppError(409, 'key_changed', '连接配置或 Key 已变化，本次任务已停止。')
}

export async function claimTask(task: TaskRow): Promise<boolean> {
  const result = await pool.query(`UPDATE job_assistant.tasks SET status='running',updated_at=clock_timestamp()
    WHERE owner=$1 AND id=$2 AND status='queued' AND ${liveLease}`, [task.owner, task.id])
  return result.rowCount === 1
}

export async function renewTask(task: TaskRow): Promise<void> {
  const result = await pool.query(`UPDATE job_assistant.tasks SET updated_at=clock_timestamp()
    WHERE owner=$1 AND id=$2 AND status='running' AND ${liveLease}`, [task.owner, task.id])
  if (!result.rowCount) throw new AppError(409, 'task_cancelled', '本次任务已停止。')
}

export async function saveProgress(task: TaskRow, progress: AgentProgress): Promise<void> {
  await transaction(async db => {
    const preference = (await db.query<{ allow_ai: boolean }>('SELECT allow_ai FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [task.owner])).rows[0]
    if (!preference?.allow_ai) throw new AppError(409, 'permission_changed', 'AI 资料发送许可已关闭，本次任务已停止。')
    await guardCredential(db, task.owner, task.provider_id, task.credential_revision)
    const result = await db.query(`UPDATE job_assistant.tasks SET output=$3,citations=$4,usage=$5,updated_at=clock_timestamp()
      WHERE owner=$1 AND id=$2 AND status='running' AND ${liveLease}`, [task.owner, task.id, progress.output, JSON.stringify(progress.citations), progress.usage ? JSON.stringify(progress.usage) : null])
    if (!result.rowCount) throw new AppError(409, 'task_cancelled', '本次任务已停止。')
  })
}

export async function finishTask(task: TaskRow, outcome: AgentOutcome): Promise<void> {
  await transaction(async db => {
    const preference = (await db.query<{ allow_ai: boolean }>('SELECT allow_ai FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [task.owner])).rows[0]
    const current = (await db.query<TaskRow>(`SELECT * FROM job_assistant.tasks WHERE owner=$1 AND id=$2 AND ${liveLease} FOR UPDATE`, [task.owner, task.id])).rows[0]
    if (!current || !['queued', 'running'].includes(current.status)) return
    if (current.status !== 'running' && outcome.status === 'succeeded') return
    if (outcome.status !== 'succeeded') {
      await db.query(`UPDATE job_assistant.tasks SET status=$3,error=$4,usage=COALESCE($5::jsonb,usage),
        output=CASE WHEN length($6::text)>length(output) THEN $6 ELSE output END,
        citations=CASE WHEN jsonb_array_length($7::jsonb)>jsonb_array_length(citations) THEN $7::jsonb ELSE citations END,
        updated_at=now() WHERE owner=$1 AND id=$2 AND status IN ('queued','running')`,
        [task.owner, task.id, outcome.status, outcome.error, outcome.usage ? JSON.stringify(outcome.usage) : null, outcome.output, JSON.stringify(outcome.citations)])
      return
    }
    if (!preference?.allow_ai) throw new AppError(409, 'permission_changed', 'AI 资料发送许可已关闭，本次任务已停止。')
    await guardCredential(db, task.owner, task.provider_id, task.credential_revision)
    await db.query("UPDATE job_assistant.tasks SET status='succeeded',output=$3,citations=$4,usage=$5,error=NULL,updated_at=now() WHERE owner=$1 AND id=$2 AND status='running'", [task.owner, task.id, outcome.output, JSON.stringify(outcome.citations), JSON.stringify(outcome.usage)])
    if (task.session_id) {
      const message: ChatMessage = { role: 'assistant', content: outcome.output, citations: publicCitations(outcome.citations), createdAt: new Date().toISOString() }
      await db.query('UPDATE job_assistant.sessions SET messages=messages || $3::jsonb,pi_messages=$4,updated_at=now() WHERE owner=$1 AND id=$2', [task.owner, task.session_id, JSON.stringify([message]), JSON.stringify(outcome.messages)])
    }
  })
}

export async function cancelTask(owner: string, id: string, error = '你已取消本次任务，已有输出供你核对，不会自动重发。'): Promise<TaskRow> {
  await loadTask(owner, id)
  await pool.query("UPDATE job_assistant.tasks SET status='cancelled',error=$3,updated_at=now() WHERE owner=$1 AND id=$2 AND status IN ('queued','running')", [owner, id, error])
  return loadTask(owner, id)
}
