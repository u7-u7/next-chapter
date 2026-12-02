import type { RetentionFields, RetentionPage, RetentionSettings, RetentionPreview, RetentionConfirm } from '../../types/careerRetention'
import type { careerRetentionClient } from '../../api/careerRetention'
import { latestRead, requireSuccess } from './state'
import { preferenceStatus } from './preferences'

const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
const count = (value: unknown): value is number => Number.isSafeInteger(value) && typeof value === 'number' && value >= 0
const date = (value: unknown): value is string => typeof value === 'string' && value.length <= 64 && Number.isFinite(Date.parse(value))
const nullableDate = (value: unknown) => value === null || date(value)
const uuid = (value: unknown): value is string => typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value)
const digest = (value: unknown): value is string => typeof value === 'string' && /^[0-9a-f]{64}$/.test(value)
export const retentionFields = (value: RetentionFields): RetentionFields => ({ resume_days: value.resume_days, job_days: value.job_days })
export function validRetentionFields(value: unknown): value is RetentionFields {
  return record(value) && count(value.resume_days) && value.resume_days <= 3650 && count(value.job_days) && value.job_days <= 3650
}
const countKeys = ['published_sessions', 'messages', 'outputs', 'memories', 'roadmaps', 'pending_intents', 'pending_runs', 'unknown_runs', 'disclosure_snapshots']
const validCounts = (value: unknown) => record(value) && countKeys.every(key => count(value[key]))
export function validRetentionPage(value: unknown): value is RetentionPage {
  if (!record(value) || value.scope !== 'sources/v1' || !record(value.policy) || !validRetentionFields(value.policy) || !count(value.policy.revision) || typeof value.policy.enabled !== 'boolean' || !nullableDate(value.policy.created_at) || !nullableDate(value.policy.updated_at) || typeof value.maintenance_available !== 'boolean' || !record(value.progress)) return false
  const p = value.progress
  return count(p.deleted_sources) && nullableDate(p.last_run_at) && typeof p.last_safe_code === 'string' && p.last_safe_code.length <= 128 && count(p.pending_native_cleanup) && count(p.pending_projection_cleanup) && Array.isArray(p.recent) && p.recent.length <= 100 && p.recent.every(e => record(e) && uuid(e.id) && ['resume', 'job'].includes(String(e.kind)) && digest(e.root_hash) && count(e.policy_revision) && date(e.deleted_at) && validCounts(e.impact_counts) && typeof e.delivery_may_have_occurred === 'boolean')
}
export function validRetentionPreview(value: unknown, requested: RetentionSettings): value is RetentionPreview {
  if (!record(value) || !validRetentionFields(value) || value.scope !== 'sources/v1' || !uuid(value.id) || !digest(value.digest) || value.expected_revision !== requested.expected_revision || value.resume_days !== requested.resume_days || value.job_days !== requested.job_days || !date(value.created_at) || !date(value.expires_at) || Date.parse(value.expires_at) <= Date.parse(value.created_at) || !Array.isArray(value.assets) || value.assets.length > 100) return false
  const basis = Date.parse(value.created_at)
  const ids = new Set<string>(); let itemCount = 0
  return value.assets.every(asset => {
    if (!record(asset) || !record(asset.target) || !['resume', 'job'].includes(String(asset.target.kind)) || !uuid(asset.target.id) || !count(asset.target.expected_revision) || asset.target.expected_revision < 1 || asset.target.operation !== 'delete' || typeof asset.title !== 'string' || asset.title.length > 1000 || !date(asset.last_updated_at) || !date(asset.due_at) || !validCounts(asset.impact_counts) || typeof asset.delivery_may_have_occurred !== 'boolean' || !Array.isArray(asset.items) || asset.items.length > 4096) return false
    const days = asset.target.kind === 'resume' ? requested.resume_days : requested.job_days
    itemCount += asset.items.length
    if (!days || itemCount > 4096 || Date.parse(asset.due_at) > basis || Date.parse(asset.due_at) - Date.parse(asset.last_updated_at) !== days * 86400000) return false
    if (ids.has(asset.target.id)) return false
    ids.add(asset.target.id)
    return asset.items.every(item => record(item) && typeof item.kind === 'string' && item.kind.length <= 128 && uuid(item.id) && count(item.revision) && date(item.created_at) && ['delete', 'erase_context', 'retain_opaque', 'retire_projection'].includes(String(item.action)) && typeof item.delivery_may_have_occurred === 'boolean')
  })
}

type PendingConfirmation = { id: string; expectedRevision: number; body: RetentionConfirm }
export function retentionState() {
  return { page: null as RetentionPage | null, draft: { resume_days: 0, job_days: 0 }, preview: null as RetentionPreview | null, approved: false, busy: false, stopping: false, loading: false, error: '', feedback: '', confirmUnknown: false, disableUnknown: false, pendingConfirmation: null as PendingConfirmation | null, pendingDisabled: null as RetentionSettings | null }
}
export type RetentionState = ReturnType<typeof retentionState>
export const retentionDirty = (s: RetentionState) => !!s.page && JSON.stringify(s.draft) !== JSON.stringify(retentionFields(s.page.policy))
export const retentionUnknown = (s: RetentionState) => s.confirmUnknown || s.disableUnknown
export function retentionError(error: unknown) {
  const status = preferenceStatus(error)
  if (status === 409) return '策略、资料或级联影响已变化，请读取当前策略并重新预览；不会沿用旧确认。'
  if (status === 400 || status === 422) return '请核对0–3650天、完整影响范围或容量限制；0表示该类原件不由策略清理。'
  if (status === 401 || status === 403) return '私人设置访问已失效，已清除本页内容；请重新核对登录与空间。'
  return '尚未安全确认结果；请读取当前策略核对，不用空策略或示例代替。'
}

export function retentionController(s: RetentionState, client: ReturnType<typeof careerRetentionClient>, current: () => boolean, newKey: () => string = () => crypto.randomUUID()) {
  const reads = latestRead(); let epoch = 0, previewGeneration = 0, alive = true
  const live = (version: number) => alive && version === epoch && current()
  function clearPreview() { previewGeneration++; s.preview = null; s.approved = false }
  function clear() { epoch++; reads.cancel(); Object.assign(s, retentionState()) }
  function fail(error: unknown) {
    const message = retentionError(error)
    if ([401, 403].includes(preferenceStatus(error) ?? 0)) clear()
    s.error = message
  }
  function accept(page: RetentionPage, replaceDraft = false) {
    if (!validRetentionPage(page)) throw new Error('invalid retention response')
    if (s.page && (page.policy.revision < s.page.policy.revision || page.policy.revision === s.page.policy.revision && page.progress.deleted_sources < s.page.progress.deleted_sources)) return false
    const initial = !s.page, preserveDraft = retentionDirty(s) || retentionUnknown(s) || !!s.preview
    if (s.page && (page.policy.revision !== s.page.policy.revision || page.progress.deleted_sources !== s.page.progress.deleted_sources)) clearPreview()
    s.page = page
    if (replaceDraft || initial || !preserveDraft) s.draft = retentionFields(page.policy)
    return true
  }
  async function load() {
    if (!current() || s.loading || s.stopping) return
    const version = epoch, read = reads.start(); s.loading = true; s.error = ''
    try { const page = requireSuccess(await client.get(read.signal)).data; if (live(version) && read.isCurrent()) accept(page) }
    catch (error) { if (live(version) && read.isCurrent()) fail(error) }
    finally { if (live(version) && read.isCurrent()) s.loading = false }
  }
  async function preview() {
    if (!current() || s.busy || s.stopping || retentionUnknown(s) || !s.page || !validRetentionFields(s.draft) || s.draft.resume_days + s.draft.job_days === 0) return
    const version = epoch, body = { ...retentionFields(s.draft), expected_revision: s.page.policy.revision }; s.busy = true; s.error = ''; clearPreview(); const generation = previewGeneration
    try { const value = requireSuccess(await client.preview(body)).data; if (!validRetentionPreview(value, body)) throw new Error('invalid retention preview'); if (live(version) && generation === previewGeneration && s.page?.policy.revision === body.expected_revision) { s.preview = value; s.approved = false } }
    catch (error) { if (live(version)) fail(error) }
    finally { if (live(version)) s.busy = false }
  }
  async function confirm(recover = false) {
    if (!current() || s.busy || s.stopping) return
    if (!recover) {
      if (!s.preview || !s.approved || !s.page?.maintenance_available || retentionUnknown(s)) return
      s.pendingConfirmation = { id: s.preview.id, expectedRevision: s.preview.expected_revision, body: { expected_digest: s.preview.digest, explicit_automatic_cascade_consent: true, idempotency_key: newKey() } }
    }
    const pending = s.pendingConfirmation; if (!pending) return
    const version = epoch; s.busy = true; s.error = ''; clearPreview()
    try {
      const value = requireSuccess(await client.confirm(pending.id, pending.body)).data
      if (value.applied_revision !== pending.expectedRevision + 1 || !validRetentionPage(value.page) || value.page.policy.revision < value.applied_revision) throw new Error('invalid retention receipt')
      if (live(version) && s.pendingConfirmation === pending) {
        s.pendingConfirmation = null; s.confirmUnknown = false
        const preserveDraft = !!s.page && !s.page.policy.enabled && s.page.policy.revision > value.applied_revision
        if (accept(value.page, !preserveDraft)) s.feedback = `原确认回执对应修订 ${value.applied_revision}；服务器当前策略${value.page.policy.enabled ? '已启用' : '已停用'}。`
      }
    } catch (error) {
      if (live(version) && s.pendingConfirmation === pending) {
        const known = [400, 401, 403, 404, 409, 422].includes(preferenceStatus(error) ?? 0)
        s.confirmUnknown = !known; if (known) s.pendingConfirmation = null
        fail(error)
      }
    } finally { if (live(version)) s.busy = false }
  }
  async function disable() {
    if (!current() || s.busy || s.stopping || retentionUnknown(s) || !s.page || !validRetentionFields(s.draft)) return
    s.pendingDisabled = { ...retentionFields(s.draft), expected_revision: s.page.policy.revision }
    // Vue wraps stored objects; compare the stored reference on completion so
    // a successful save or unknown response is not silently discarded.
    const pending = s.pendingDisabled, version = epoch
    s.busy = true; s.error = ''; s.feedback = ''; clearPreview()
    try {
      const page = requireSuccess(await client.disable(pending)).data
      if (!validRetentionPage(page) || page.policy.enabled || page.policy.revision !== pending.expected_revision + 1 || page.policy.resume_days !== pending.resume_days || page.policy.job_days !== pending.job_days) throw new Error('withdrawal not confirmed')
      if (live(version) && s.pendingDisabled === pending) {
        const accepted = accept(page, true)
        s.pendingDisabled = null; s.disableUnknown = false
        if (accepted) s.feedback = '已保存期限并停用自动清理；已执行的删除不能撤回。'
      }
    }
    catch (error) { if (live(version) && s.pendingDisabled === pending) { s.disableUnknown = ![400, 401, 403, 404, 409, 422].includes(preferenceStatus(error) ?? 0); if (!s.disableUnknown) s.pendingDisabled = null; fail(error) } }
    finally { if (live(version)) s.busy = false }
  }
  async function stopCurrent() {
    if (!current() || s.stopping) return
    const version = epoch; s.stopping = true; s.error = ''; clearPreview(); reads.cancel(); s.loading = false
    try {
      // A newer disabled revision fences an earlier in-flight activation. Read
      // current fields rather than saving an unrelated local edit as part of stop.
      for (let attempt = 0; attempt < 2; attempt++) {
        const page = requireSuccess(await client.get()).data; if (!validRetentionPage(page)) throw new Error('invalid retention response'); if (!live(version)) return
        accept(page)
        const pending = { ...retentionFields(page.policy), expected_revision: page.policy.revision }
        try {
          const stopped = requireSuccess(await client.disable(pending)).data; if (!live(version)) return
          if (!validRetentionPage(stopped) || stopped.policy.enabled || stopped.policy.revision <= pending.expected_revision) throw new Error('stop not confirmed')
          accept(stopped); s.pendingDisabled = null; s.disableUnknown = false; s.feedback = '服务器当前策略已停用。未保存的期限草稿仍保留；旧确认回执可单独核对。'; return
        } catch (error) { if (preferenceStatus(error) === 409 && attempt === 0) continue; if (live(version)) { s.pendingDisabled = pending; s.disableUnknown = true }; throw error }
      }
    } catch (error) { if (live(version)) { fail(error); s.feedback = '停用结果尚未确认，请勿据此认为清理已经停止。' } }
    finally { if (live(version)) s.stopping = false }
  }
  function finishRecovery() {
    if (!s.page || s.page.policy.enabled || s.busy || s.stopping) return
    const minimum = Math.max(s.pendingConfirmation?.expectedRevision ?? -1, s.pendingDisabled?.expected_revision ?? -1)
    if (s.page.policy.revision <= minimum) { s.error = '当前停用状态不能阻止旧确认稍后生效；请先明确核对并停用。'; return }
    s.pendingConfirmation = null; s.pendingDisabled = null; s.confirmUnknown = false; s.disableUnknown = false; s.feedback = '已结束旧请求核对；当前较新停用修订已阻止旧确认再激活，不会撤回此前已执行的删除。'
  }
  function discard() { if (s.page && !s.busy && !s.stopping && !retentionUnknown(s)) { s.draft = retentionFields(s.page.policy); clearPreview() } }
  return { load, preview, confirm, disable, stopCurrent, finishRecovery, discard, clearPreview, clear, dispose() { alive = false; clear() } }
}
