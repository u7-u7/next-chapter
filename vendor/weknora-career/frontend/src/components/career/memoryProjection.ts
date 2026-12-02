import type { ProjectionApproval, ProjectionCapabilities, ProjectionIssue, ProjectionPage, ProjectionPreview, ProjectionResult, ProjectionView } from '../../types/careerMemoryProjection'
import { projectionPurposeLabels } from '../../types/careerMemoryProjection'
import type { CareerScopeGuard } from '../../views/career/scope'
import { memoryStatus } from '../../views/career/memory'

export interface ProjectionClient {
 capabilities(signal?: AbortSignal): Promise<ProjectionResult<ProjectionCapabilities>>
 list(offset: number, signal?: AbortSignal): Promise<ProjectionResult<ProjectionPage>>
 get(id: string, signal?: AbortSignal): Promise<ProjectionResult<ProjectionView>>
 issue(body: ProjectionIssue, signal?: AbortSignal): Promise<ProjectionResult<ProjectionPreview>>
 confirm(id: string, body: ProjectionApproval, signal?: AbortSignal): Promise<ProjectionResult<ProjectionView>>
 revoke(id: string, signal?: AbortSignal): Promise<ProjectionResult<ProjectionView>>
}
export function projectionState() { return { capabilities: null as ProjectionCapabilities | null, rows: [] as ProjectionView[], total: 0, offset: 0, loading: false, busy: false, locked: false, error: '', message: '', preview: null as ProjectionPreview | null, detail: null as ProjectionView | null, approved: false, pending: null as { id: string; body: ProjectionApproval } | null, pendingRevoke: '' } }
const uuid = (v: string) => /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(v)
const date = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v))
function validView(v: ProjectionView) { return !!v && uuid(v.id) && uuid(v.memory_id) && Number.isInteger(v.memory_revision) && v.memory_revision >= 2 && v.memory_revision <= 100 && Object.hasOwn(projectionPurposeLabels, v.purpose) && typeof v.destination === 'string' && date(v.use_until) && date(v.created_at) && (v.retired_at === null || date(v.retired_at)) && ['send_started', 'acknowledged', 'ready'].every(k => typeof v[k as keyof ProjectionView] === 'boolean') && ['none', 'pending', 'observed_absent', 'verified'].includes(v.cleanup_state) && typeof v.error_code === 'string' }
function value<T>(r: ProjectionResult<T>) { if (r?.success !== true || !r.data) throw Error('invalid projection result'); return r.data }
export function projectionController(s: ReturnType<typeof projectionState>, scope: CareerScopeGuard, api: ProjectionClient, onPrivateGone: () => void = () => {}, makeKey: () => string = () => crypto.randomUUID(), onAuthorizationChanged: () => void = () => {}) {
 let epoch = 0, previewEpoch = 0, readVersion = 0
 const requests = new Set<AbortController>(), previews = new Set<AbortController>()
 function clear() { epoch++; previewEpoch++; for (const c of requests) c.abort(); requests.clear(); previews.clear(); Object.assign(s, projectionState()) }
 function privateLost() { clear(); s.locked = true; s.error = '登录或私人访问已失效；已清除投影正文、历史和本地恢复信息。服务器操作可能已执行，请重新登录后只读核对。'; onPrivateGone() }
 function current(n: number) { if (!scope.ensureCurrent()) { clear(); return false }; return epoch === n && !s.locked }
 function token(preview = false) { const c = new AbortController(); requests.add(c); if (preview) previews.add(c); return { signal: c.signal, done: () => { requests.delete(c); previews.delete(c) } } }
 function invalidatePreview() { previewEpoch++; for (const c of previews) c.abort(); previews.clear(); s.preview = null; s.approved = false }
 function fail(cause: unknown, fallback: string) { if ([401, 403, 404].includes(memoryStatus(cause))) privateLost(); else s.error = fallback }
 function authorizationSnapshot() { return s.capabilities ? JSON.stringify([s.capabilities.available, s.capabilities.recall_available, s.capabilities.destination, s.rows.map(v => [v.id, v.memory_id, v.memory_revision, v.purpose, v.destination, v.use_until, v.retired_at, v.ready])]) : null }
 async function refresh(offset = s.offset) {
  const n = epoch
  if (!current(n) || s.loading || !Number.isInteger(offset) || offset < 0 || offset > 10000) return
  const version = ++readVersion
  const t = token(); s.loading = true; s.error = ''
  try {
   const [caps, page] = await Promise.all([api.capabilities(t.signal), api.list(offset, t.signal)])
   if (!current(n) || version !== readVersion) return
   const c = value(caps), p = value(page)
   if (typeof c.available !== 'boolean' || typeof c.destination !== 'string' || c.max_use_hours !== 720 || typeof c.recall_available !== 'boolean' || !Array.isArray(p.items) || p.items.length > 20 || p.items.some(v => !validView(v)) || new Set(p.items.map(v => v.id)).size !== p.items.length || !Number.isInteger(p.total) || p.total < 0 || p.limit !== 20 || p.offset !== offset) throw Error('invalid projection page')
   const before = authorizationSnapshot()
   s.capabilities = { ...c }; s.rows = p.items.map(v => ({ ...v })); s.total = p.total; s.offset = offset
   // 列表可能读到另一页面造成的退休；通知同页消费者丢弃旧授权快照。
   if (before !== null && before !== authorizationSnapshot()) onAuthorizationChanged()
   if (!c.available || s.preview && s.preview.destination !== c.destination) invalidatePreview()
  } catch (e) { if (current(n) && version === readVersion) { onAuthorizationChanged(); fail(e, '投影状态读取失败，当前展示可能是旧状态。请显式刷新，不据此推断发送或清理成功。') } }
  finally { if (current(n) && version === readVersion) s.loading = false; t.done() }
 }
 async function issue(input: ProjectionIssue) {
  const n = epoch
  if (!current(n) || s.busy || s.pending || s.pendingRevoke || !s.capabilities?.available) return
  invalidatePreview(); const version = previewEpoch, frozen = { ...input }, t = token(true); s.busy = true; s.error = ''; s.message = ''
  try {
   const p = value(await api.issue(frozen, t.signal))
   if (!current(n) || version !== previewEpoch) return
   if (!uuid(p.id) || p.memory_id !== frozen.memory_id || p.memory_revision !== frozen.expected_revision || p.purpose !== frozen.purpose || p.destination !== s.capabilities?.destination || !date(p.use_until) || Date.parse(p.use_until) !== Date.parse(frozen.use_until) || !date(p.expires_at) || typeof p.content !== 'string' || !p.content.trim() || Array.from(p.content).length > 300) throw Error('invalid projection preview')
   s.preview = { ...p }; s.approved = false
  } catch (e) { if (current(n) && version === previewEpoch) fail(e, '未取得有效授权预览。没有确认投影；请核对当前记忆、来源、期限和个人发送设置。') }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 async function confirm(recover = false) {
  const n = epoch
  if (!current(n) || s.busy || s.pendingRevoke) return
  if (!recover) {
   if (s.pending || !s.preview || !s.approved || Date.now() >= Date.parse(s.preview.expires_at)) return
   s.pending = { id: s.preview.id, body: { explicit_confirm: true, idempotency_key: makeKey() } }; s.approved = false
  }
  if (!s.pending) return
  const frozen = { id: s.pending.id, body: { ...s.pending.body } }, t = token(); s.busy = true; s.error = ''
  try {
   const v = value(await api.confirm(frozen.id, frozen.body, t.signal)); if (!current(n)) return
   if (!validView(v)) throw Error('invalid projection receipt')
   s.pending = null; invalidatePreview(); s.message = '已取得该代授权回执。后台可能已发送；请刷新状态。此授权不自动把记忆送入任何模型上下文。'
   await refresh(s.offset)
  } catch (e) { if (current(n)) {
   if ([400, 409, 422].includes(memoryStatus(e))) { s.pending = null; invalidatePreview() }
   fail(e, s.pending ? '授权请求结果未知。保留原确认号和同一请求键，仅可显式恢复原请求；不会自动重新发送正文。' : '授权未获确认。请只读核对后重新获取预览并明确决定。')
  } } finally { if (current(n)) s.busy = false; t.done() }
 }
 async function inspect(id: string) {
  const n = epoch
  if (!current(n) || s.busy || !uuid(id)) return
  const t = token(); s.busy = true; s.error = ''; s.detail = null
  try { const v = value(await api.get(id, t.signal)); if (!current(n)) return; if (!validView(v) || v.id !== id) throw Error('invalid projection read'); s.detail = { ...v } }
  catch (e) { if (current(n)) fail(e, '单代投影读取失败，不推断原请求是否执行。请显式核对。') }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 function acknowledgeUnknown(approved: boolean) {
  if (!current(epoch) || s.busy || !approved || !s.detail) return
  s.pending = null; s.pendingRevoke = ''; invalidatePreview(); s.message = '已明确结束本地未知请求恢复。该只读记录不能证明旧请求未执行，也未撤销服务器授权；后续操作需独立决定。'
 }
 async function revoke(id?: string) {
  const n = epoch
  if (!current(n) || s.busy || s.pending || (id && !uuid(id))) return
  if (id && s.pendingRevoke) return
  const target = id || s.pendingRevoke; if (!target) return
  s.pendingRevoke = target; invalidatePreview(); const t = token(); s.busy = true; s.error = ''
  try {
   const v = value(await api.revoke(target, t.signal)); if (!current(n)) return
   if (!validView(v) || v.id !== target || !v.retired_at) throw Error('invalid revocation receipt')
   s.pendingRevoke = ''; s.message = '已撤销本代本地使用许可，清理工作保留。远端写入可能已发生或晚到，请刷新核对；这不是物理擦除证明。'; await refresh(s.offset)
  } catch (e) { if (current(n)) fail(e, '撤销结果尚未确认；可显式核对并恢复同一代撤销。不会创建新授权或重发正文。') }
  finally { if (current(n)) s.busy = false; t.done() }
 }
 return { refresh, issue, confirm, revoke, inspect, acknowledgeUnknown, clear, privateLost, invalidatePreview }
}
export function projectionStatus(v: ProjectionView) {
 if (v.retired_at) return v.cleanup_state === 'verified' ? '已撤销；当前精确 Ref 的三项缺失观测已核验（不含父级摘要、缓存、备份或物理擦除）' : v.cleanup_state === 'observed_absent' ? '已撤销；当前观察不存在，旧写入仍可能晚到，继续清理' : '已撤销；远端清理待完成 / 依赖不可用'
 if (v.ready) return '精确 Ref 已观察到正文、元数据与检索一致；每次使用仍需当前权限复核'
 return v.send_started ? '发送许可已消费；结果未知或尚待核对，不自动重发正文' : '已独立授权；尚未消费发送许可（仍受全局隐私与预算约束）'
}
