import {jsonSnapshot} from '../../views/career/state'
import {rewriteStatus} from './rewrite'
import type { CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
export interface GenerationRunClient { get(id: string): Promise<CareerGenerationRun>; cancel(id: string): Promise<CareerGenerationRun> }
export const activeGenerationRun = (r: CareerGenerationRun | null) => r?.status === 'queued' || r?.status === 'running'
export const opaqueRunID = (v: unknown): string => typeof v === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v) ? v : ''
export function initialGenerationRunState() { return { run: null as CareerGenerationRun | null, busy: false, paused: false, cancelUncertain: false, message: '' } }
export function createGenerationRunMonitor(state: ReturnType<typeof initialGenerationRunState>, client: GenerationRunClient, scope: CareerScopeGuard,onUnavailable:(status:number)=>void=()=>{}) {
 let epoch = 0, id = ''
 function invalidate() { epoch++; id = ''; state.run = null; state.busy = false; state.paused = true; state.cancelUncertain = false; state.message = '' }
 function current(n: number) { if (!scope.ensureCurrent()) { invalidate(); return false }; return n === epoch }
 function accept(run: CareerGenerationRun) {
  if ((run.operation!==undefined&&run.operation!==''&&run.operation!=='rewrite') || run.id !== id || !['queued','running','succeeded','failed','cancelled','timed_out','unknown'].includes(run.status)) throw Error('invalid run response')
  state.run = jsonSnapshot(run)
 }
 function denied(e:unknown){const status=rewriteStatus(e);if(![401,403,404].includes(status))return false;invalidate();state.message='任务或来源访问失效，已清除本页任务状态与私人结果。';onUnavailable(status);return true}
 async function read() {
  const n = epoch
  if (!id || state.busy || !current(n)) return
  state.busy = true; state.message = ''
  try { const value = await client.get(id); if (current(n)) { accept(value); state.paused = false; state.cancelUncertain = false } }
  catch (e) { if (current(n)&&!denied(e)) { state.paused = true; state.message = '无法核对最新任务状态。显示结果可能已过时；自动轮询已暂停，请手动刷新。' } }
  finally { if (current(n)) state.busy = false }
 }
 async function start(value: string) { invalidate(); id = opaqueRunID(value); if (!id) { state.message = '任务编号无效，未读取或创建任务。'; return }; await read() }
 async function tick() { if (!current(epoch)) return; if (!state.paused && activeGenerationRun(state.run)) await read() }
 async function cancel() {
  const n = epoch
  if (!id || state.busy || state.cancelUncertain || !activeGenerationRun(state.run) || !current(n)) return
  state.busy = true; state.message = ''
  try { const value = await client.cancel(id); if (current(n)) { accept(value); state.paused = false } }
  catch (e) { if (current(n)&&!denied(e)) { state.cancelUncertain = true; state.paused = true; state.message = '取消结果无法确认。不会自动重发取消；请先刷新状态。远端可能已接收资料或产生费用。' } }
  finally { if (current(n)) state.busy = false }
 }
 return { start, read, tick, cancel, invalidate }
}
