import {jsonSnapshot} from '../../views/career/state'
import type { CareerProposalDecision, CareerProposalStatus, CareerProposalReviewView, CareerApprovedComposition } from '../../types/careerProposal'
import type { CareerScopeGuard } from '../../views/career/scope'
export interface CareerProposalClient {
 get(id: string, revision?: number): Promise<CareerProposalReviewView>
 save(id: string, revision: number, decisions: CareerProposalDecision[]): Promise<CareerProposalReviewView>
 approve(id: string, revision: number, key: string): Promise<CareerApprovedComposition>
}
export function initialProposalState() { return { opaqueApproval:null as {run_id:string;revision:number;key:string}|null,view: null as CareerProposalReviewView | null, decisions: [] as CareerProposalDecision[], approved: null as CareerApprovedComposition | null, busy: false, dirty: false, confirmed: false, historical: false, needsRefresh: false, approvalUncertain: false, message: '' } }
export function validProposalView(v: CareerProposalReviewView, id: string): boolean {
 if (!v || ('operation' in v&&v.operation!==undefined&&v.operation!=='') || typeof v.stale !== 'boolean' || typeof v.can_approve !== 'boolean' || v.review?.run_id !== id || !Number.isInteger(v.review.revision) || v.review.revision < 0 || v.review.revision > 50 || !v.composition_id || !Number.isInteger(v.boundary_revision) || v.boundary_revision < 1 || !Array.isArray(v.groups) || !Array.isArray(v.review.decisions) || !Array.isArray(v.before_order) || !Array.isArray(v.after_order)) return false
 const groupIds = v.groups.map(g => g.id), unique = new Set(groupIds)
 if (unique.size !== groupIds.length || !groupIds.every(Boolean)) return false
 const same = (ids: string[]) => ids.length === unique.size && new Set(ids).size === unique.size && ids.every(i => unique.has(i))
 if (!same(v.before_order) || !same(v.after_order)) return false
 const decisions = v.review.decisions
 return new Set(decisions.map(d => d.block_id)).size === decisions.length && decisions.every(d => unique.has(d.block_id) && ['pending','accepted','rejected'].includes(d.status)) && v.groups.every(g => Array.isArray(g.members) && g.members.every(m => m && typeof m.id === 'string' && typeof m.field === 'string' && typeof m.value === 'string'))
}
export function createProposalReview(state: ReturnType<typeof initialProposalState>, client: CareerProposalClient, scope: CareerScopeGuard, makeKey: () => string = () => crypto.randomUUID(),onUnavailable:(status:number)=>void=()=>{}) {
 let epoch = 0, id = '', approvalKey = ''
 function invalidate() { epoch++; id = ''; approvalKey = ''; Object.assign(state, initialProposalState()) }
 function current(n: number) { if (!scope.ensureCurrent()) { invalidate(); return false }; return epoch === n }
 function denied(error:unknown){const v=error as {status?:number;$httpStatus?:number;response?:{status?:number}}|null;const status=v?.status??v?.$httpStatus??v?.response?.status??0;if(![401,403,404].includes(status))return false;const opaque=state.view&&approvalKey?{run_id:id,revision:state.view.review.revision,key:approvalKey}:state.opaqueApproval;epoch++;Object.assign(state,initialProposalState(),{opaqueApproval:opaque,approvalUncertain:!!opaque,message:'私人审阅访问失效，已清除正文和决定；如有未知批准，仅保留原请求标识，不自动重新提交。'});onUnavailable(status);return true}
 function accept(v: CareerProposalReviewView) {
  if (!validProposalView(v, id)) throw Error('invalid review')
  state.view = jsonSnapshot(v); state.decisions = jsonSnapshot(v.review.decisions); state.dirty = false; state.confirmed = false; state.needsRefresh = false; approvalKey = ''
 }
 async function load(run: string, revision?: number) {
  if (state.busy || state.approvalUncertain) return
  invalidate(); id = run; state.historical = revision !== undefined; const n = epoch
  if (!current(n)) return
  state.busy = true
  try { const v = await client.get(id, revision); if (current(n)) { if (revision !== undefined && v.review.revision !== revision) throw Error('wrong revision'); accept(v) } }
  catch (e) { if (current(n)&&!denied(e)) state.message = '无法读取建议审阅。未修改任何内容；请核对任务和权限后刷新。' }
  finally { if (current(n)) state.busy = false }
 }
 function editable() { return !!state.view && !state.busy && !state.historical && !state.needsRefresh && !state.approvalUncertain && !state.approved && !state.view.stale }
 function decide(block: string, status: CareerProposalStatus) {
  if (!current(epoch) || !editable() || !['pending','accepted','rejected'].includes(status)) return
  const decision = state.decisions.find(d => d.block_id === block); if (!decision) return
  decision.status = status; state.dirty = JSON.stringify(state.decisions) !== JSON.stringify(state.view!.review.decisions); state.confirmed = false; approvalKey = ''
 }
 async function save() {
  const n = epoch
  if (!current(n) || !editable() || !state.dirty || !state.view) return
  const revision = state.view.review.revision, decisions = state.decisions.map(d => ({ ...d })); state.busy = true; state.confirmed = false; state.message = ''
  try { const next = await client.save(id, revision, decisions); if (current(n)) {
   if (next.review.revision !== revision + 1 || JSON.stringify(next.review.decisions) !== JSON.stringify(decisions)) throw Error('unexpected save')
   accept(next)
  } } catch (e) { if (current(n)&&!denied(e)) { state.needsRefresh = true; state.message = '审阅保存冲突或结果未知。本地选择已保留，不能直接覆盖或批准；请刷新最新审阅后重新核对。' } }
  finally { if (current(n)) state.busy = false }
 }
 function canApprove() { return editable() && !state.dirty && state.view!.review.revision > 0 && state.view!.can_approve === true && state.decisions.every(d => d.status !== 'pending') }
 function confirm(value: boolean) { if (!current(epoch)) return; state.confirmed = canApprove() && value }
 async function approve(recover = false) {
  const n = epoch
  if (!current(n) || state.busy || !state.view || (recover ? !state.approvalUncertain || !approvalKey : !canApprove() || !state.confirmed)) return
  if (!approvalKey) approvalKey = makeKey()
  const revision = state.view.review.revision, key = approvalKey
  state.busy = true; state.confirmed = false; state.message = ''
  try { const approved = await client.approve(id, revision, key); if (current(n)) {
   if (!approved.id || approved.run_id !== id || approved.review_revision !== revision || approved.composition_id !== state.view!.composition_id || approved.boundary_revision !== state.view!.boundary_revision || JSON.stringify(approved.block_order) !== JSON.stringify(state.view!.after_order)) throw Error('wrong approved version')
   state.approved = jsonSnapshot(approved); state.approvalUncertain = false
  } } catch (e) { if (current(n)&&!denied(e)) { state.approvalUncertain = true; state.message = '批准结果未知，可能已保存版本。不会自动再次批准；仅可用原请求编号核对结果。' } }
  finally { if (current(n)) state.busy = false }
 }
 return { load, decide, save, canApprove, confirm, approve: () => approve(false), recover: () => approve(true), invalidate, editable }
}
