import {jsonSnapshot} from '../../views/career/state'
import type { CareerApprovedComposition } from '../../types/careerProposal'
import type { CareerScopeGuard } from '../../views/career/scope'
export interface ApprovedHistoryClient {
 list(compositionId: string, offset: number, signal: AbortSignal): Promise<{ success: boolean; data: CareerApprovedComposition[]; total: number }>
 get(id: string, signal: AbortSignal): Promise<{ success: boolean; data: CareerApprovedComposition }>
}
export function initialApprovedHistory() { return { rows: [] as CareerApprovedComposition[], total: 0, offset: 0, loading: false, listError: '', selectedId: '', detail: null as CareerApprovedComposition | null, detailLoading: false, detailError: '', detailFresh: false } }
export function createApprovedHistory(state: ReturnType<typeof initialApprovedHistory>, scope: CareerScopeGuard, client: ApprovedHistoryClient, onUnavailable?: (status: number) => void,operation:''|'rewrite'='') {
 let epoch = 0, selection = 0, composition = '', listRequest: AbortController | undefined, detailRequest: AbortController | undefined
 function clear() { epoch++; selection++; listRequest?.abort(); detailRequest?.abort(); composition = ''; Object.assign(state, initialApprovedHistory()) }
 function denied(cause: unknown) { const status = (cause as { status?: number } | null)?.status; return status === 401 || status === 403 || status === 404 ? status : 0 }
 function clearDenied(status: number) { const id = composition; clear(); composition = id; state.listError = '登录或访问权限已失效，或记录不存在；已清除本地批准历史，请核对后刷新。'; state.detailError = state.listError; onUnavailable?.(status) }
 function current(n: number) { if (!scope.ensureCurrent()) { clear(); return false }; return n === epoch }
 function valid(v: CareerApprovedComposition) { return !!v && (v.operation??'')===operation && !!v.id && v.composition_id === composition && Number.isInteger(v.review_revision) && v.review_revision > 0 && Number.isInteger(v.boundary_revision) && v.boundary_revision > 0 && Array.isArray(v.block_order) && v.block_order.every(id => typeof id === 'string') }
 function clearDetail() { selection++; detailRequest?.abort(); state.selectedId = ''; state.detail = null; state.detailFresh = false; state.detailLoading = false; state.detailError = '' }
 async function list(offset = state.offset) {
  const n = epoch
  if (!composition || state.loading || !current(n) || !Number.isInteger(offset) || offset < 0 || offset > 10000) return
  if (offset !== state.offset) clearDetail()
  else { selection++; detailRequest?.abort(); state.detailLoading = false }
  state.detailFresh = false; state.loading = true; state.listError = ''; listRequest = new AbortController()
  try { const result = await client.list(composition, offset, listRequest.signal); if (current(n)) {
   if (!result.success || !Array.isArray(result.data) || result.data.length > 20 || !Number.isInteger(result.total) || result.total < 0 || !result.data.every(valid) || new Set(result.data.map(v => v.id)).size !== result.data.length) throw Error('invalid page')
   state.rows = result.data.map(v => jsonSnapshot(v)); state.total = result.total; state.offset = offset
   if (state.selectedId && !state.rows.some(row => row.id === state.selectedId)) clearDetail()
  } } catch (cause) { if (current(n)) { const status = denied(cause); if (status) clearDenied(status); else state.listError = '无法刷新批准历史，以下保留的是上次读取结果，不代表当前可访问；下载和选择已禁用，请刷新后重试。' } }
  finally { if (current(n)) state.loading = false }
 }
 async function start(id: string) { clear(); composition = id; await list(0) }
 async function select(id: string) {
  const n = epoch
  if (!composition || state.loading || state.listError || !current(n) || !id || !state.rows.some(v => v.id === id)) return
  clearDetail(); state.selectedId = id; const s = selection; state.detailLoading = true; detailRequest = new AbortController()
  try { const result = await client.get(id, detailRequest.signal); if (current(n) && s === selection) {
   if (!result.success || !valid(result.data) || result.data.id !== id) throw Error('invalid detail')
   state.detail = jsonSnapshot(result.data); state.detailFresh = true
  } } catch (cause) { if (current(n) && s === selection) {
   const status = denied(cause)
   if (status) clearDenied(status)
   else { state.detailError = '所选批准版本读取未完成，未用缓存替代，也未修改历史。'; state.listError = '选择和下载已暂停，请先刷新列表再重新核对所选版本。' }
  } }
  finally { if (current(n) && s === selection) state.detailLoading = false }
 }
 return { start, list, select, clear }
}
