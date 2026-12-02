import type { CareerScopeGuard } from '../../views/career/scope'
import { memoryStatus } from '../../views/career/memory'
import type { ProjectionPage, ProjectionResult, ProjectionPurpose } from '../../types/careerMemoryProjection'
import { projectionPurposeLabels } from '../../types/careerMemoryProjection'
import type { MemoryRecallApproval, MemoryRecallCapabilities, MemoryRecallGrant, MemoryRecallIssue, MemoryRecallMemory, MemoryRecallResponse, MemoryRecallResult, MemoryRecallView } from '../../types/careerMemoryRecall'
export interface MemoryRecallClient {
 capabilities(signal?: AbortSignal): Promise<MemoryRecallResponse<MemoryRecallCapabilities>>
 grants(signal?: AbortSignal): Promise<ProjectionResult<ProjectionPage>>
 history(signal?: AbortSignal): Promise<MemoryRecallResponse<{ items: MemoryRecallView[] }>>
 get(id: string, signal?: AbortSignal): Promise<MemoryRecallResponse<MemoryRecallResult>>
 issue(body: MemoryRecallIssue, signal?: AbortSignal): Promise<MemoryRecallResponse<MemoryRecallView>>
 send(id: string, body: MemoryRecallApproval, signal?: AbortSignal): Promise<MemoryRecallResponse<MemoryRecallResult>>
 remove(id: string, signal?: AbortSignal): Promise<MemoryRecallResponse<{ deleted: boolean }>>
}
export function memoryRecallState() { return { capabilities: null as MemoryRecallCapabilities | null, grants: [] as MemoryRecallGrant[], history: [] as MemoryRecallView[], loading: false, busy: false, locked: false, error: '', message: '', preview: null as MemoryRecallView | null, result: null as MemoryRecallResult | null, approved: false, pending: null as { id: string; body: MemoryRecallApproval } | null, pendingDelete: '' } }
const uuid = (v: string) => typeof v === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(v)
const date = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v))
export function validRecallQuery(v: string) { return !!v.trim() && Array.from(v).length <= 1000 && new TextEncoder().encode(v).length <= 4096 }
function validMemory(v: MemoryRecallMemory) { return !!v && uuid(v.projection_id) && uuid(v.memory_id) && Number.isInteger(v.memory_revision) && v.memory_revision >= 2 && v.memory_revision <= 100 && ['profile', 'preference', 'fact', 'task'].includes(v.kind) && typeof v.content === 'string' && !!v.content.trim() && Array.from(v.content).length <= 300 && date(v.use_until) }
function validView(v: MemoryRecallView) { return !!v && uuid(v.id) && typeof v.query === 'string' && validRecallQuery(v.query) && Object.hasOwn(projectionPurposeLabels, v.purpose) && typeof v.destination === 'string' && Number.isInteger(v.top_k) && v.top_k >= 1 && v.top_k <= 5 && ['awaiting_consent', 'sending', 'succeeded', 'unknown'].includes(v.status) && typeof v.error_code === 'string' && typeof v.delivery_may_have_occurred === 'boolean' && date(v.created_at) && date(v.expires_at) && Date.parse(v.expires_at) > Date.parse(v.created_at) && Date.parse(v.expires_at) - Date.parse(v.created_at) <= 300000 && Array.isArray(v.selected) && v.selected.length >= 1 && v.selected.length <= 5 && v.selected.every(validMemory) && new Set(v.selected.map(m => m.projection_id)).size === v.selected.length }
function validResult(v: MemoryRecallResult) { return !!v && validView(v.query) && typeof v.available === 'boolean' && typeof v.reason === 'string' && Array.isArray(v.hits) && v.hits.length <= v.query.top_k && new Set(v.hits.map(m => m.projection_id)).size === v.hits.length && v.hits.every(m => validMemory(m) && Number.isFinite(m.score) && v.query.selected.some(s => s.projection_id === m.projection_id && s.memory_id === m.memory_id && s.memory_revision === m.memory_revision && s.kind === m.kind && s.content === m.content && Date.parse(s.use_until) === Date.parse(m.use_until))) && (!v.available || v.query.status === 'succeeded') && (v.available || v.hits.length === 0) }
function live(v: MemoryRecallView, now: number) { return Date.parse(v.expires_at) > now && v.selected.every(m => Date.parse(m.use_until) > now) }
function data<T>(v: MemoryRecallResponse<T>) { if (!v?.success || !v.data) throw Error('invalid recall response'); return v.data }
export function usableRecallGrants(rows: MemoryRecallGrant[], purpose: ProjectionPurpose, destination: string, now = Date.now()) { return rows.filter(v => uuid(v.id) && uuid(v.memory_id) && v.purpose === purpose && v.destination === destination && v.retired_at === null && v.ready === true && date(v.use_until) && Date.parse(v.use_until) > now) }
export function memoryRecallController(s: ReturnType<typeof memoryRecallState>, scope: CareerScopeGuard, api: MemoryRecallClient, onPrivateGone: () => void = () => {}, makeKey: () => string = () => crypto.randomUUID()) {
 let epoch = 0, previewEpoch = 0, readVersion = 0
 const requests = new Set<AbortController>(), previews = new Set<AbortController>()
 function clear() { epoch++; previewEpoch++; for (const c of requests) c.abort(); requests.clear(); previews.clear(); Object.assign(s, memoryRecallState()) }
 function privateLost() { clear(); s.locked = true; s.error = '私人访问或身份已失效；已清除查询、记忆正文、结果和恢复信息。重新进入后请只读核对，既有发送可能已发生。'; onPrivateGone() }
 function current(n: number) { if (!scope.ensureCurrent()) { clear(); return false }; return epoch === n && !s.locked }
 function token(preview = false) { const c = new AbortController(); requests.add(c); if (preview) previews.add(c); return { signal: c.signal, done: () => { requests.delete(c); previews.delete(c) } } }
 function invalidatePreview() { previewEpoch++; for (const c of previews) c.abort(); previews.clear(); s.preview = null; s.approved = false }
 // 相邻区域正在更改投影或原生记忆时，旧候选不再表示当前授权。
 // 保留未知发送 / 删除的原编号；取消本地读取不能证明服务器没有执行。
 function invalidateAuthorization() {
  epoch++; readVersion++; invalidatePreview()
  for (const c of requests) c.abort()
  requests.clear(); s.loading = false; s.busy = false
  s.grants = []; s.history = []; s.result = null; s.error = ''
  s.message = '投影或记忆许可可能已变化，已清除旧候选与结果；请只读刷新当前授权，不会自动查询或发送。'
 }
 function fail(e: unknown, message: string) { if ([401, 403, 404].includes(memoryStatus(e))) privateLost(); else s.error = message }
 function expire(now = Date.now()) {
  if (s.preview && !live(s.preview, now)) { invalidatePreview(); s.message = '预览或所选投影已到期，请重新获取当前授权预览。' }
  if (s.result && !live(s.result.query, now)) { s.result = null; s.message = '查询或投影已到期，已清除本地结果正文；不再展示为可用上下文。' }
  s.history = s.history.filter(v => live(v, now)); s.grants = s.grants.filter(v => Date.parse(v.use_until) > now)
 }
 async function refresh() {
  const n = epoch
  if (!current(n) || s.loading || s.busy) return
  const version = ++readVersion, t = token(); s.loading = true; s.error = ''
  try {
   const [caps, grants, history] = await Promise.all([api.capabilities(t.signal), api.grants(t.signal), api.history(t.signal)])
   if (!current(n) || version !== readVersion) return
   const c = data(caps), g = data(grants), h = data(history)
   if (typeof c.available !== 'boolean' || typeof c.recall_available !== 'boolean' || typeof c.destination !== 'string' || !Array.isArray(g.items) || g.items.length > 20 || !Array.isArray(h.items) || h.items.length > 20 || h.items.some(v => !validView(v)) || new Set(h.items.map(v => v.id)).size !== h.items.length) throw Error('invalid recall history')
   s.capabilities = { ...c }; s.grants = g.items.map(v => ({ ...v })); s.history = h.items.map(v => structuredClone(v))
   function permits(view: MemoryRecallView) {
    if (!c.available || !c.recall_available || view.destination !== c.destination) return false
    const eligible = usableRecallGrants(s.grants, view.purpose, c.destination)
    return view.selected.every(memory => eligible.some(grant => grant.id === memory.projection_id && grant.memory_id === memory.memory_id && grant.memory_revision === memory.memory_revision))
   }
   const lostPreview = s.preview && !permits(s.preview)
   const lostResult = s.result && !permits(s.result.query)
   if (lostPreview) invalidatePreview()
   if (lostResult) s.result = null
   if (lostPreview || lostResult) s.message = '当前投影授权已变化，已清除旧召回内容。'
   expire()
  } catch (e) { if (current(n) && version === readVersion) { invalidatePreview(); s.result = null; s.grants = []; s.history = []; s.message = ''; fail(e, '召回状态读取失败，已清除旧结果和历史。可只读刷新以核对当前授权。') } }
  finally { if (current(n) && version === readVersion) s.loading = false; t.done() }
 }
 async function issue(input: MemoryRecallIssue) {
  const n = epoch
  if (!current(n) || s.busy || s.pending || s.pendingDelete || !s.capabilities?.available || !s.capabilities.recall_available || !validRecallQuery(input.query)) return
  const choices = usableRecallGrants(s.grants, input.purpose, s.capabilities.destination)
  if (!Number.isInteger(input.top_k) || input.top_k < 1 || input.top_k > 5 || input.projection_ids.length < 1 || input.projection_ids.length > 5 || new Set(input.projection_ids).size !== input.projection_ids.length || input.projection_ids.some(id => !choices.some(v => v.id === id))) return
  invalidatePreview(); s.result = null; const version = previewEpoch, frozen = { ...input, projection_ids: [...input.projection_ids] }, t = token(true); s.busy = true; s.error = ''; s.message = ''
  try {
   const v = data(await api.issue(frozen, t.signal)); if (!current(n) || version !== previewEpoch) return
   if (!validView(v) || v.status !== 'awaiting_consent' || v.delivery_may_have_occurred || v.query !== frozen.query || v.purpose !== frozen.purpose || v.top_k !== frozen.top_k || v.destination !== s.capabilities?.destination || v.selected.length !== frozen.projection_ids.length || v.selected.some(m => !frozen.projection_ids.includes(m.projection_id) || !choices.some(g => g.id === m.projection_id && g.memory_id === m.memory_id && g.memory_revision === m.memory_revision && Date.parse(g.use_until) === Date.parse(m.use_until))) || !live(v, Date.now())) throw Error('invalid recall preview')
   s.preview = structuredClone(v); s.approved = false
  } catch (e) { if (current(n) && version === previewEpoch) fail(e, '未取得有效查询预览，没有向 OpenViking 发出查询。请核对当前用途、投影状态和正文。') }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 function acceptResult(v: MemoryRecallResult, id: string) {
  if (!validResult(v) || v.query.id !== id) throw Error('invalid recall result')
  invalidatePreview(); s.result = live(v.query, Date.now()) ? structuredClone(v) : null
  if (s.pending?.id === id) s.pending = null
  s.message = v.available ? '已取回服务端当前重建的私人记忆候选；未自动发送给面试或其他模型。' : '该查询当前没有可用结果；发送可能已发生。不会自动重新查询。'
 }
 async function send(recover = false) {
  const n = epoch
  if (!current(n) || s.busy || s.pendingDelete) return
  if (!recover) { if (s.pending || !s.preview || !s.approved || !live(s.preview, Date.now())) return; s.pending = { id: s.preview.id, body: { explicit_confirm: true, idempotency_key: makeKey() } }; s.approved = false }
  if (!s.pending) return
  const frozen = { id: s.pending.id, body: { ...s.pending.body } }, t = token(); s.busy = true; s.error = ''
  try { const v = data(await api.send(frozen.id, frozen.body, t.signal)); if (current(n)) acceptResult(v, frozen.id) }
  catch (e) { if (current(n)) { if ([400, 409, 422].includes(memoryStatus(e))) { s.pending = null; invalidatePreview() }; fail(e, s.pending ? '查询发送结果未知，保留原确认号和同一键。可只读核对，或显式恢复原请求；不会自动重发。' : '该请求未获确认，请只读核对后重新获取预览。') } }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 async function inspect(id: string) {
  const n = epoch
  if (!current(n) || s.busy || s.loading || !uuid(id)) return
  const t = token(); s.busy = true; s.error = ''; s.result = null
  try { const v = data(await api.get(id, t.signal)); if (current(n)) acceptResult(v, id) }
  catch (e) { if (current(n)) fail(e, '查询记录读取失败。未自动发出新查询，旧记录不作为当前可用上下文。') }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 async function remove(id?: string) {
  const n = epoch
  if (!current(n) || s.busy || s.pending || (id && (!uuid(id) || s.pendingDelete))) return
  const target = id || s.pendingDelete; if (!target) return
  s.pendingDelete = target; const t = token(); s.busy = true; s.error = ''; invalidatePreview()
  try { const v = data(await api.remove(target, t.signal)); if (!current(n)) return; if (v.deleted !== true) throw Error('invalid recall delete'); s.pendingDelete = ''; if (s.result?.query.id === target) s.result = null; s.history = s.history.filter(v => v.id !== target); s.message = '已删除本次查询的本地记录；不撤回已发送的查询，也不删除独立投影。' }
  catch (e) { if (current(n)) fail(e, '查询删除结果未知，可显式恢复同一记录删除；不自动重新查询。') }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 function acknowledgeUnknown(approved: boolean) { if (!current(epoch) || s.busy || !approved) return; s.pending = null; s.pendingDelete = ''; invalidatePreview(); s.message = '已结束本地未知请求恢复，没有改变服务端授权或撤回发送。后续查询需独立预览并另行同意。' }
 return { clear, privateLost, invalidatePreview, invalidateAuthorization, refresh, issue, send, inspect, remove, expire, acknowledgeUnknown }
}
