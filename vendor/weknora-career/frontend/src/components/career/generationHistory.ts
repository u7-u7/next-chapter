import {jsonSnapshot} from '../../views/career/state'
import type { CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
import { opaqueRunID } from './generationRun'
export interface GenerationHistoryClient { list(id: string, offset: number, signal: AbortSignal): Promise<{ success: boolean; data: CareerGenerationRun[]; total: number }> }
export function initialGenerationHistory() { return { rows: [] as CareerGenerationRun[], total: 0, offset: 0, loading: false, error: '' } }
export function createGenerationHistory(state: ReturnType<typeof initialGenerationHistory>, scope: CareerScopeGuard, client: GenerationHistoryClient,operation:''|'rewrite'='') {
 let epoch = 0, id = '', request: AbortController | undefined
 function clear() { epoch++; request?.abort(); id = ''; Object.assign(state, initialGenerationHistory()) }
 function current(n: number) { if (!scope.ensureCurrent()) { clear(); return false }; return epoch === n }
 async function list(offset = state.offset) {
  const n = epoch
  if (!id || state.loading || !current(n) || !Number.isInteger(offset) || offset < 0 || offset > 10000) return
  state.loading = true; state.error = ''; request = new AbortController()
  try { const result = await client.list(id, offset, request.signal); if (current(n)) {
   if (!result.success || !Array.isArray(result.data) || result.data.length > 20 || !Number.isInteger(result.total) || result.total < 0 || new Set(result.data.map(r => r.id)).size !== result.data.length || result.data.some(r => (r.operation??'')!==operation || !opaqueRunID(r.id) || r.composition_id !== id || !Number.isInteger(r.boundary_revision) || r.boundary_revision < 2 || !['queued','running','succeeded','failed','cancelled','timed_out','unknown'].includes(r.status) || typeof r.delivery_may_have_occurred !== 'boolean')) throw Error('invalid private history')
   state.rows = result.data.map(r => jsonSnapshot(r)); state.total = result.total; state.offset = offset
  } } catch (cause) { if (current(n)) {
   // utils/request rejects with the normalized {status, message} object, not an
   // Axios response shape. Explicit loss of access must erase cached metadata.
   const status = (cause as { status?: number } | null)?.status
   if (status === 401 || status === 403 || status === 404) {
    state.rows = []; state.total = 0; state.offset = 0
    state.error = '登录或访问权限已失效，或记录不存在；已清除本地历史。未触发任何重新发送。'
   } else state.error = '运行历史读取失败。保留的是旧列表，不能据此重试发送；请刷新后重新选择查看。'
  } }
  finally { if (current(n)) state.loading = false }
 }
 async function start(compositionId: string) { clear(); id = opaqueRunID(compositionId); if (id) await list(0) }
 function selectable(runId: string) { return current(epoch) && !state.loading && !state.error && state.rows.some(r => r.id === runId) }
 return { start, list, selectable, clear }
}
