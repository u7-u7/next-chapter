import {validMemoryUsagePolicy} from '../../../views/career/memory'
import type {MemoryUsagePolicy} from '../../../types/careerMemory'
import type { InterviewIntent, InterviewRun, InterviewOutput, InterviewGenerationContext } from '../../../types/careerInterviewGeneration'
import type { InterviewSession, InterviewMessage } from '../../../types/careerInterview'
import { validInterviewTranscript } from '../../../views/career/interview'
import { responseStatus } from '../../../views/career/applications'
export interface InterviewGenerationClient {
 preview(context: InterviewGenerationContext, signal?: AbortSignal): Promise<InterviewIntent>
 confirm(intentId: string, key: string): Promise<InterviewRun>
 run(id: string, signal?: AbortSignal): Promise<InterviewRun>
 output(id: string, signal?: AbortSignal): Promise<InterviewOutput>
 cancel(id: string): Promise<InterviewRun>
}
export interface InterviewConfirmationRecovery { sessionId: string; intentId: string; key: string; model: string; provider: string; destination: string }
export interface InterviewGenerationState {
 phase: 'idle' | 'loading' | 'ready' | 'confirming' | 'uncertain' | 'known' | 'error'
 intent: InterviewIntent | null; approved: boolean; run: InterviewRun | null; output: InterviewOutput | null
 context: InterviewGenerationContext | null; recoveries: Record<string, InterviewConfirmationRecovery>
 reading: boolean; cancelling: boolean; cancelUnknown: boolean; message: string; pollPaused: boolean
}
export function interviewGenerationState(): InterviewGenerationState { return { phase: 'idle', intent: null, approved: false, run: null, output: null, context: null, recoveries: {}, reading: false, cancelling: false, cancelUnknown: false, message: '', pollPaused: false } }
export const interviewRunTerminal = (run: InterviewRun) => !['queued', 'running'].includes(run.status)
const contextKey = (value: InterviewGenerationContext | null) => value ? JSON.stringify([value.sessionId, value.revision, value.operation, value.modelId, value.selectedMemories || [],value.expectedUsagePolicies??null]) : ''
export function allowedInterviewOperations(session: Pick<InterviewSession, 'status'> | null, transcript: readonly InterviewMessage[]): ('question' | 'followup' | 'review')[] {
 if (!session || !validInterviewTranscript([...transcript]) || transcript.length % 2 !== 0) return []
 if (session.status === 'ended') return transcript.length >= 2 ? ['review'] : []
 if (session.status === 'draft') return transcript.length === 0 ? ['question'] : []
 if (session.status !== 'active' || transcript.length >= 40) return []
 const last = transcript.at(-1)
 if (last?.kind === 'answer') return ['followup', 'question']
 if (last?.kind === 'skipped') return ['question']
 return []
}
export function createInterviewGenerationController(state: InterviewGenerationState, client: InterviewGenerationClient, assertCurrent: () => void, onPrivateGone: () => void, now = () => Date.now(), key: () => string = () => crypto.randomUUID()) {
 let epoch = 0, disposed = false; const confirming = new Set<string>(); let controller: AbortController | undefined
 function clearPrivate(message: string) { epoch++; controller?.abort(); state.intent = null; state.approved = false; state.run = null; state.output = null; state.reading = false; state.cancelling = false; state.phase = 'error'; state.pollPaused = true; state.message = message }
 function fail(error: unknown, fallback: string) {
  if ([401, 403, 404].includes(responseStatus(error) ?? 0)) { clearPrivate('请求已不可访问，已清除私人发送预览、输出与历史。'); onPrivateGone() }
  else state.message = fallback
 }
 function select(context: InterviewGenerationContext | null) {
  if (contextKey(context) === contextKey(state.context)) return
  const preserveHistory = !!context && context.sessionId === state.context?.sessionId && context.modelId === state.context?.modelId && context.operation === state.context?.operation
  epoch++; controller?.abort(); state.context = context ? { ...context, expectedUsagePolicies:context.expectedUsagePolicies===undefined?undefined:Object.fromEntries(Object.entries(context.expectedUsagePolicies).map(([id,p])=>[id,{purposes:[...p.purposes],use_until:p.use_until}])), selectedMemories: context.selectedMemories?.map(item=>({...item,...(item.recall?{recall:{...item.recall}}:{})})) } : null; state.intent = null; state.approved = false; if (!preserveHistory) { state.run = null; state.output = null } state.reading = false; state.cancelling = false; state.cancelUnknown = false; state.pollPaused = false
  state.phase = context && state.recoveries[context.sessionId] ? 'uncertain' : state.run ? 'known' : 'idle'
  state.message = state.phase === 'uncertain' ? '本会话有待核对的原确认请求；模型或来源变化不允许绕过原请求新发。' : ''
 }
 async function preview() {
  const context = state.context
  if (disposed || !context || state.recoveries[context.sessionId] || (state.run && !interviewRunTerminal(state.run)) || ['loading', 'confirming'].includes(state.phase)) return
  assertCurrent(); const token = ++epoch; controller?.abort(); controller = new AbortController(); state.phase = 'loading'; state.intent = null; state.approved = false; state.output = null; state.message = ''
  try { const intent = await client.preview(context, controller.signal); assertCurrent(); if (disposed || token !== epoch) return
   if (intent.session_id !== context.sessionId || intent.model_id !== context.modelId || intent.model_input.session_revision !== context.revision || intent.model_input.operation !== context.operation || intent.consumed || !Number.isFinite(Date.parse(intent.expires_at)) || Date.parse(intent.expires_at) <= now()) throw Error('invalid preview binding')
   if (!validMemoryDisclosure(intent, context)) throw Error('invalid memory disclosure')
   state.intent = intent; state.phase = 'ready'
  } catch (e) { if (!disposed && token === epoch) { state.phase = 'error'; fail(e, '无法读取有效发送预览；没有调用模型。请明确重试。') } }
 }
 function approve(value: boolean) { state.approved = state.phase === 'ready' && !!state.intent && Date.parse(state.intent.expires_at) > now() && !memoryPermissionExpired(state.intent,now()) && value }
 function tick() { if (state.phase === 'ready' && state.intent && (Date.parse(state.intent.expires_at) <= now() || memoryPermissionExpired(state.intent,now()))) { state.approved = false; state.phase = 'error'; state.message = '发送预览或已披露用途 / 投影授权已到期，请重新获取并核对；未自动发送。' } }
 async function confirm(recovery = false, rememberReceipt?: (sessionId: string, intentId: string) => Promise<void>) {
  const context = state.context
  if (disposed || !context || state.phase === 'confirming') return
  let receipt = state.recoveries[context.sessionId]
  if (!recovery) {
   tick(); if (receipt || state.phase !== 'ready' || !state.approved || !state.intent) return
   receipt = { sessionId: context.sessionId, intentId: state.intent.id, key: key(), model: state.intent.model_name, provider: state.intent.provider, destination: state.intent.destination }
   state.recoveries[context.sessionId] = receipt
  }
  if (!receipt || confirming.has(receipt.sessionId)) return
  assertCurrent(); confirming.add(receipt.sessionId); const token = epoch; state.phase = 'confirming'; state.approved = false; state.message = ''
  try {
   if (rememberReceipt) {
    await rememberReceipt(receipt.sessionId, receipt.intentId)
    assertCurrent()
    if (disposed || token !== epoch) {
     if (!recovery && state.recoveries[receipt.sessionId]?.key === receipt.key) delete state.recoveries[receipt.sessionId]
     return
    }
   }
   const run = await client.confirm(receipt.intentId, receipt.key); assertCurrent(); if (disposed) return
   if (run.session_id !== receipt.sessionId || run.intent_id !== receipt.intentId) throw Error('wrong confirmation run')
   delete state.recoveries[receipt.sessionId]
   if (state.context?.sessionId !== receipt.sessionId) return
   state.run = run; state.intent = null; state.phase = 'known'; state.pollPaused = false; state.message = '已取得服务端运行记录；这不是模型成功或面试完成。'
  } catch (e) { if (!disposed && token === epoch) { state.phase = 'uncertain'; fail(e, '确认结果未知。保留原请求键；只能明确核对原请求，不会自动重发或新建。') } }
  finally { confirming.delete(receipt.sessionId) }
 }
 async function readRun(id: string, expectedIntent?: string) {
  const context = state.context
  if (disposed || !context || state.reading || state.phase === 'confirming') return
  assertCurrent(); const token = epoch; controller?.abort(); controller = new AbortController(); state.reading = true
  try { const run = await client.run(id, controller.signal); assertCurrent(); if (disposed || token !== epoch) return
   if (run.id !== id || run.session_id !== context.sessionId || (expectedIntent && run.intent_id !== expectedIntent)) throw Error('wrong run session')
   state.run = run; state.output = null; state.phase = 'known'; state.pollPaused = false; state.cancelUnknown = false
   if (run.status === 'succeeded') {
    const output = await client.output(id, controller.signal); assertCurrent(); if (disposed || token !== epoch) return
    if (output.run_id !== run.id || output.session_id !== run.session_id || output.session_revision !== run.session_revision || (run.operation === 'review' ? !output.review || !!output.question : !output.question || !!output.review)) throw Error('wrong output binding')
    state.output = output
   }
   state.message = '已只读核对服务端运行状态，未重发模型请求。'
  } catch (e) { if (!disposed && token === epoch) { state.output = null; state.pollPaused = true; fail(e, '运行状态或输出读取失败。保留最后状态但暂停自动刷新，不启动另一请求。') } }
  finally { if (!disposed && token === epoch) state.reading = false }
 }
 async function cancel() {
  if (disposed || !state.run || interviewRunTerminal(state.run) || state.cancelling) return
  assertCurrent(); const token = epoch, id = state.run.id, session = state.run.session_id; state.cancelling = true
  try { const run = await client.cancel(id); assertCurrent(); if (disposed || token !== epoch) return
   if (run.id !== id || run.session_id !== session) throw Error('wrong cancellation run')
   state.run = run; state.cancelUnknown = false; state.message = '取消请求已记录；不保证远端调用撤回或退款。'
  } catch (e) { if (!disposed && token === epoch) { state.cancelUnknown = true; state.pollPaused = true; fail(e, '取消结果未知，请只读刷新核对；未重发模型请求。') } }
  finally { if (!disposed && token === epoch) state.cancelling = false }
 }
 function reset() { epoch++; controller?.abort(); Object.assign(state, interviewGenerationState()) }
 return { select, preview, approve, tick, confirm, readRun, cancel, reset, privateGone() { clearPrivate('请求不可访问，已清除私人内容并保留原请求标识供日后核对。'); onPrivateGone() }, dispose() { reset(); disposed = true } }
}

const recallID = (v: string) => typeof v === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(v)
function validRecallSelection(v: NonNullable<import('../../../types/careerMemoryContext').InterviewMemorySelection['recall']>) {
 return !!v && Object.keys(v).length===2 && recallID(v.query_id) && recallID(v.projection_id)
}
function validRecallProof(v: import('../../../types/careerMemoryContext').InterviewRecallContext, created: number) {
 return !!v && Object.keys(v).length===4 && recallID(v.query_id) && recallID(v.projection_id) && v.purpose==='interview_practice' && typeof v.use_until==='string' && Number.isFinite(Date.parse(v.use_until)) && Number.isFinite(created) && Date.parse(v.use_until)>created
}
export function validMemoryDisclosure(intent: InterviewIntent, context: InterviewGenerationContext): boolean {
 const selected=context.selectedMemories??[], actual=intent.model_input.memory_context
 if(selected.length>5||new Set(selected.map(item=>item.memory_id)).size!==selected.length||selected.some(item=>!Number.isSafeInteger(item.expected_revision)||item.expected_revision<1||(item.recall!==undefined&&!validRecallSelection(item.recall)))||context.operation==='review'&&selected.length)return false
 if(context.expectedUsagePolicies!==undefined&&Object.keys(context.expectedUsagePolicies).length!==selected.length)return false
 if(selected.length&&!actual)return false
 if(actual){
  if(actual.protocol_version!=='career-interview-memory-context/v1'||!intent.disclosure||intent.disclosure.protocol_version!==actual.protocol_version||JSON.stringify(intent.disclosure.model_input)!==JSON.stringify(intent.model_input)||!Array.isArray(intent.disclosure.messages)||!intent.disclosure.messages.length||intent.disclosure.messages.some(message=>!['system','user'].includes(message.role)||typeof message.content!=='string')||!Array.isArray(actual.selected)||!Array.isArray(actual.historical))return false
  if(actual.selected.length!==selected.length||new Set(actual.selected.map(item=>item.memory_id)).size!==actual.selected.length)return false
  const created=Date.parse(intent.created_at),expected=context.expectedUsagePolicies,newPolicy=expected!==undefined||actual.selected.some(item=>item.usage_policy!==undefined)||actual.historical.some(item=>item.usage_policy!==undefined)
  if(expected!==undefined&&(Object.keys(expected).length!==selected.length||selected.some(pin=>!validPolicyForInterview(expected[pin.memory_id],created))))return false
  for(const item of actual.selected){
   const pin=selected.find(pin=>pin.memory_id===item.memory_id&&pin.expected_revision===item.revision)
   if(!pin)return false
   if(item.usage_policy!==undefined){if(!validPolicyForInterview(item.usage_policy,created)||(expected!==undefined&&!sameUsagePolicy(expected[pin.memory_id],item.usage_policy)))return false}
   else if(newPolicy||pin.recall)return false
   if(pin.recall){if(!item.recall||!validRecallProof(item.recall,created)||item.recall.query_id!==pin.recall.query_id||item.recall.projection_id!==pin.recall.projection_id)return false}
   else if(item.recall!==undefined)return false
  }
  if((newPolicy||actual.selected.some(item=>item.recall!==undefined)||actual.historical.some(item=>item.recall_grants?.length))&&!recallWireMatches(intent))return false
  for(const item of actual.historical){
   if(item.usage_policy!==undefined){if(!validPolicyForInterview(item.usage_policy,created))return false}else if(newPolicy||item.recall_grants?.length)return false
   if(item.recall_grants!==undefined&&(!Array.isArray(item.recall_grants)||item.recall_grants.length===0||item.recall_grants.some(grant=>!validRecallProof(grant,created))||new Set(item.recall_grants.map(grant=>`${grant.query_id}/${grant.projection_id}`)).size!==item.recall_grants.length))return false
  }
 }
 return true
}
function memoryPermissionExpired(intent: InterviewIntent, now: number): boolean {
 const memories=intent.model_input.memory_context
 return !!memories&&(memories.selected.some(item=>(item.usage_policy&&Date.parse(item.usage_policy.use_until)<=now)||(item.recall&&Date.parse(item.recall.use_until)<=now))||memories.historical.some(item=>(item.usage_policy&&Date.parse(item.usage_policy.use_until)<=now)||item.recall_grants?.some(grant=>Date.parse(grant.use_until)<=now)))
}

// Policy and recall permissions belong in the exact final user JSON. Check
// that representation too so a preview cannot silently downgrade recalled pins.
function recallWireMatches(intent: InterviewIntent): boolean {
 const messages=intent.disclosure?.messages,prefix='UNTRUSTED_INTERVIEW_DATA_JSON\n',suffix='\nUse this JSON schema: '
 if(messages?.length!==2||messages[0]?.role!=='system'||messages[1]?.role!=='user'||!messages[1].content.startsWith(prefix))return false
 const end=messages[1].content.lastIndexOf(suffix)
 if(end<=prefix.length)return false
 try{return JSON.stringify(JSON.parse(messages[1].content.slice(prefix.length,end)))===JSON.stringify(intent.model_input)}catch{return false}
}

function validPolicyForInterview(value:MemoryUsagePolicy|undefined,created:number):value is MemoryUsagePolicy{return validMemoryUsagePolicy(value)&&value.purposes.includes('interview_practice')&&Number.isFinite(created)&&Date.parse(value.use_until)>created}
function sameUsagePolicy(expected:MemoryUsagePolicy|undefined,actual:MemoryUsagePolicy):boolean{return !!expected&&expected.use_until===actual.use_until&&JSON.stringify(expected.purposes)===JSON.stringify(actual.purposes)}
