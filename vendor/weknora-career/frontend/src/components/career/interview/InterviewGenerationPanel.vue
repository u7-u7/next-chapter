<script setup lang="ts">
import InterviewMemoryPicker from './InterviewMemoryPicker.vue'
import InterviewRecallPicker from './InterviewRecallPicker.vue'
import {mergeInterviewMemories} from './recallPicker'
import { opaqueRunID } from '../generationRun'
import CareerModelPreference from '../CareerModelPreference.vue'
import type {MemoryUsagePolicy} from '../../../types/careerMemory'
import type {InterviewMemorySelection,InterviewHistoryItem} from '../../../types/careerMemoryContext'
import { ref, reactive, computed, watch, onMounted, onUnmounted } from 'vue'
import type { CareerScopeGuard } from '../../../views/career/scope'
import type { InterviewSession, InterviewMessage } from '../../../types/careerInterview'
import type { InterviewGenerationCapabilities, InterviewOperation, InterviewRun } from '../../../types/careerInterviewGeneration'
import { careerInterviewGenerationClient, interviewGenerationCapabilities, getInterviewRunByIntent, listInterviewGenerationHistory } from '../../../api/careerInterviewGeneration'
import { interviewGenerationState, createInterviewGenerationController, interviewRunTerminal, allowedInterviewOperations } from './generation'
import type { InterviewSource } from './evidence'
import { loadMatchSource } from '../../../views/career/matchSource'
import { latestRead, requireSuccess, careerError } from '../../../views/career/state'
import { responseStatus } from '../../../views/career/applications'
import InterviewEvidence from './InterviewEvidence.vue'
import InterviewReview from './InterviewReview.vue'
const props = defineProps<{session: InterviewSession | null; transcript: readonly InterviewMessage[]; scope: CareerScopeGuard; disabled?: boolean; accessLocked?: boolean; resumeIntent?: string; rememberReceipt?: (sessionId: string, intentId: string) => Promise<void>}>()
const emit = defineEmits<{blocking:[boolean]; busy:[boolean]; privateGone:[]; refreshed:[]}>()
const state = reactive(interviewGenerationState()), capability = ref<InterviewGenerationCapabilities | null>(null), capabilityError = ref(''), capabilityLoading = ref(false), modelId = ref(''), operation = ref<InterviewOperation>('question')
const history = ref<InterviewHistoryItem[]>([]), total = ref(0), offset = ref(0), historyError = ref(''), historyLoading = ref(false)
const manualSelections=ref<InterviewMemorySelection[]>([]),recalledSelections=ref<InterviewMemorySelection[]>([]),recallBlocking=ref(false),recallsFresh=ref(true),selectionError=ref(''),pickerEpoch=ref(0)
const manualUsagePolicies=ref<Record<string,MemoryUsagePolicy>>({}),recalledUsagePolicies=ref<Record<string,MemoryUsagePolicy>>({})
const expectedUsagePolicies=computed(()=>({...manualUsagePolicies.value,...recalledUsagePolicies.value}))
const selectedMemories=computed(()=>mergeInterviewMemories(manualSelections.value,recalledSelections.value)??[])
const selectionKey=computed(()=>JSON.stringify([props.session?.id,props.session?.revision,modelId.value,operation.value,pickerEpoch.value]))
function resetMemorySelections(){manualUsagePolicies.value={};recalledUsagePolicies.value={};manualSelections.value=[];recalledSelections.value=[];selectionError.value='';recallsFresh.value=true;pickerEpoch.value++}
function updateManual(values:InterviewMemorySelection[]){if(!mergeInterviewMemories(values,recalledSelections.value)){selectionError.value='手动与召回选择不能重复同一记忆，合计最多 5 条。';return}manualSelections.value=values.map(v=>({...v}));selectionError.value=''}
function updateRecalled(values:InterviewMemorySelection[]){if(!mergeInterviewMemories(manualSelections.value,values)){selectionError.value='手动与召回选择不能重复同一记忆，合计最多 5 条。';return}recalledSelections.value=values.map(v=>({...v,...(v.recall?{recall:{...v.recall}}:{})}));selectionError.value=''}
const preferencesBlocked=ref(false)
const preferenceRefresh=ref(0)
const sources = ref<InterviewSource[]>([]), sourcesError = ref(''), sourcesLoading = ref(false)
const pendingRunCancel = ref<{ id: string; sessionId: string } | null>(null)
const capRead=latestRead(), historyRead=latestRead(), sourceRead=latestRead(), receiptRead=latestRead()
const receiptLoading = ref(false), receiptError = ref('')
const control = createInterviewGenerationController(state, careerInterviewGenerationClient(props.scope), props.scope.assertCurrent, () => { capRead.cancel();historyRead.cancel();sourceRead.cancel();clearReceiptRead();capabilityLoading.value=false;capability.value=null;capabilityError.value='';historyLoading.value=false;sourcesLoading.value=false;history.value=[];total.value=0;sources.value=[];sourcesError.value='';resetMemorySelections();emit('privateGone') })
const operations: Record<InterviewOperation,string>={question:'生成新题 / 首题',followup:'生成下一次追问',review:'生成主观复盘'}
const statuses: Record<InterviewRun['status'],string>={queued:'已排队',running:'服务端处理中',succeeded:'已成功记录结果',failed:'失败',cancelled:'已取消',timed_out:'超时',unknown:'发送结果未知'}
const allowedOperations = computed(()=>allowedInterviewOperations(props.session,props.transcript))
const recovery = computed(()=> props.session ? state.recoveries[props.session.id] : undefined)
const payload = computed(()=>state.intent?JSON.stringify(state.intent.disclosure ?? state.intent.model_input,null,2):'')
const mayPreview = computed(()=>!receiptLoading.value&&!recallBlocking.value&&!selectionError.value&&recallsFresh.value&&!preferencesBlocked.value && !props.disabled && !props.accessLocked && capability.value?.available && !!props.session && !!modelId.value && allowedOperations.value.includes(operation.value) && !recovery.value && !['loading','confirming'].includes(state.phase) && (!state.run || interviewRunTerminal(state.run)))
watch(()=>[props.session?.id,props.session?.revision,modelId.value,operation.value],resetMemorySelections,{flush:'sync'})
watch(()=>state.phase,value=>{if(value==='uncertain')resetMemorySelections()},{flush:'sync'})
function clearReferences(){sourceRead.cancel();sources.value=[];sourcesError.value='';sourcesLoading.value=false}
watch(()=>[props.session?.id,props.session?.revision,modelId.value,operation.value,JSON.stringify(selectedMemories.value),JSON.stringify(expectedUsagePolicies.value)],()=>{
 clearReferences();control.select(props.session?{sessionId:props.session.id,revision:props.session.revision,modelId:modelId.value,operation:operation.value,selectedMemories:operation.value==='review'?[]:selectedMemories.value.map(item=>({...item})),expectedUsagePolicies:operation.value==='review'?{}:expectedUsagePolicies.value}:null)
},{immediate:true,flush:'sync'})
watch(()=>props.session?.id,()=>{historyRead.cancel();history.value=[];total.value=0;offset.value=0;historyError.value='';if(props.session)loadHistory()},{flush:'sync'})
watch(()=>state.output?.run_id,id=>{if(id)emit('refreshed')})
// 请求额度在 worker 消费发送许可时预留，排队确认后的读取可能还未包含它。
watch([()=>state.run?.id,()=>state.run?.delivery_may_have_occurred],([id,delivered])=>{if(id&&delivered)preferenceRefresh.value++},{flush:'sync'})
watch(allowedOperations,values=>{if(values.length&&!values.includes(operation.value))operation.value=values[0]!},{immediate:true})
const generationBusy=computed(()=>recallBlocking.value||state.phase==='confirming'||state.cancelling||!!pendingRunCancel.value)
const generationBlocked=computed(()=>generationBusy.value||Object.keys(state.recoveries).length>0||state.cancelUnknown)
// 只读核对可以单独清除cancelUnknown，父页不能继续保留旧的阻塞信号。
watch(generationBlocked,value=>emit('blocking',value),{flush:'sync'})
watch(generationBusy,value=>emit('busy',value),{flush:'sync'})
watch(()=>props.disabled,value=>{if(value){capRead.cancel();historyRead.cancel();clearReferences();clearReceiptRead();capability.value=null;history.value=[];resetMemorySelections();control.reset()}},{flush:'sync'})
async function loadCapability(){
 if(props.disabled)return
 const token=capRead.start();capabilityLoading.value=true;capabilityError.value=''
 try{const result=requireSuccess(await interviewGenerationCapabilities(props.scope,token.signal));if(!token.isCurrent())return;capability.value=result.data;if(!result.data.models.some(m=>m.id===modelId.value))modelId.value=result.data.models[0]?.id||''}
 catch(e){if(token.isCurrent()){capability.value=null;capabilityError.value=careerError(e);if([401,403,404].includes(responseStatus(e)??0)){control.privateGone();history.value=[];clearReferences()}}}
 finally{if(token.isCurrent())capabilityLoading.value=false}
}
async function loadHistory(){
 if(props.disabled||!props.session)return
 const session=props.session.id,token=historyRead.start();historyLoading.value=true;historyError.value=''
 try{const result=requireSuccess(await listInterviewGenerationHistory(props.scope,session,offset.value,token.signal));if(!token.isCurrent())return;if(result.data.items.some(item=>item.kind==='run'?(!item.run||item.run.session_id!==session||!!item.tombstone):(item.kind!=='tombstone'||!item.tombstone||!!item.run)))throw Error('wrong history');history.value=result.data.items;total.value=result.data.total}
 catch(e){if(token.isCurrent()){history.value=[];historyError.value=careerError(e);if([401,403,404].includes(responseStatus(e)??0)){control.privateGone();clearReferences()}}}
 finally{if(token.isCurrent())historyLoading.value=false}
}
function clearReceiptRead() {
 receiptRead.cancel(); receiptLoading.value=false; receiptError.value=''
}
async function readLinkedRun() {
 const session=props.session?.id, intent=props.resumeIntent
 if (!session || !intent || props.disabled || props.accessLocked || capabilityLoading.value || receiptLoading.value ||
     state.reading || state.phase==='confirming' || !props.scope.ensureCurrent()) return
 const ticket=receiptRead.start(); receiptLoading.value=true; receiptError.value=''
 try {
  const run=requireSuccess(await getInterviewRunByIntent(props.scope,session,intent,ticket.signal)).data
  if (!ticket.isCurrent() || !props.scope.ensureCurrent()) return
  if (run.session_id!==session || run.intent_id!==intent || !opaqueRunID(run.id)) throw new Error('wrong linked run')
  await control.readRun(run.id,intent)
 } catch(e) {
  if (!ticket.isCurrent() || !props.scope.ensureCurrent()) return
  const status=responseStatus(e)
  if (status===401 || status===403) control.privateGone()
  else receiptError.value=status===404 ? '恢复链接暂无可读取的运行。可重新检查本会话历史。' : '无法只读核对恢复链接，请重试。'
 } finally { if (ticket.isCurrent()) receiptLoading.value=false }
}
watch(() => props.accessLocked, locked => { if (locked) clearReceiptRead() }, { flush:'sync' })
watch(() => [props.session?.id, props.resumeIntent], () => { clearReceiptRead(); void readLinkedRun() }, { flush:'post' })
async function send(recover=false){if(props.disabled||recallBlocking.value||(props.accessLocked&&!recover))return;await control.confirm(recover,props.rememberReceipt);preferenceRefresh.value++;if(state.run){await loadHistory();await control.readRun(state.run.id)}}
function cancel(){if(!props.disabled&&!props.accessLocked&&state.run&&!interviewRunTerminal(state.run)&&!state.cancelling&&!state.cancelUnknown)pendingRunCancel.value={id:state.run.id,sessionId:state.run.session_id}}
function closeCancel(){if(!state.cancelling)pendingRunCancel.value=null}
async function confirmCancel(){
 const pending=pendingRunCancel.value
 if(!pending||props.disabled||props.accessLocked||state.cancelling||state.run?.id!==pending.id||state.run.session_id!==pending.sessionId||interviewRunTerminal(state.run)){closeCancel();return}
 await control.cancel();pendingRunCancel.value=null
}
watch(()=>[props.session?.id,props.disabled,props.accessLocked,state.run?.id,state.run?.status],()=>{if(pendingRunCancel.value&&(props.disabled||props.accessLocked||props.session?.id!==pendingRunCancel.value.sessionId||state.run?.id!==pendingRunCancel.value.id||interviewRunTerminal(state.run)))pendingRunCancel.value=null},{flush:'sync'})
async function readSources(){
 if(props.disabled||!props.session||!state.output)return
 const session=props.session,token=sourceRead.start();sourcesLoading.value=true;sourcesError.value='';sources.value=[]
 try{const [resume,job]=await Promise.all([loadMatchSource(props.scope,'resume',session.basis.resume.structure_id,session.basis.resume.revision,token.signal),loadMatchSource(props.scope,'job',session.basis.job.structure_id,session.basis.job.revision,token.signal)]);if(token.isCurrent())sources.value=[{id:resume.structure.id,kind:'resume',text:resume.text},{id:job.structure.id,kind:'job',text:job.text}]}
 catch(e){if(token.isCurrent()){sourcesError.value=careerError(e);if([401,403,404].includes(responseStatus(e)??0)){control.privateGone();history.value=[]}}}
 finally{if(token.isCurrent())sourcesLoading.value=false}
}
let timer:ReturnType<typeof setInterval>|undefined,poller:ReturnType<typeof setInterval>|undefined
onMounted(()=>{void loadCapability().then(readLinkedRun);if(props.session)loadHistory();timer=setInterval(()=>control.tick(),500);poller=setInterval(()=>{if(!props.disabled&&state.run&&!interviewRunTerminal(state.run)&&!state.pollPaused&&!state.cancelling&&!state.cancelUnknown)control.readRun(state.run.id)},3000)})
onUnmounted(()=>{if(timer)clearInterval(timer);if(poller)clearInterval(poller);capRead.cancel();historyRead.cancel();clearReferences();clearReceiptRead();control.dispose()})
</script>
<template>
<section class="career-card interview-generation"><h2>逐次私有资料发送与生成</h2><p>每个首题、追问或复盘都需要独立披露和同意。创建会话、确认条目不等于同意模型发送。</p>
<CareerModelPreference :scope="scope" :model-ids="capability?.models.map(m=>m.id)||[]" :refresh-key="preferenceRefresh" :disabled="disabled||recallBlocking||state.phase==='confirming'" @choose="modelId=$event" @blocked="preferencesBlocked=$event" />
<button :disabled="disabled||capabilityLoading" @click="loadCapability">刷新生成能力</button><p v-if="capabilityLoading" role="status">读取服务端能力…</p><p v-if="capabilityError" role="alert">{{ capabilityError }}</p><p v-if="!capability?.available" class="career-notice">当前模型生成不可用：{{ capability?.reason || '尚未取得可用能力声明' }}。不使用假问题或假评分。</p>
<template v-if="session"><label>本次操作<select v-model="operation" :disabled="disabled||recallBlocking||state.phase==='confirming'"><option v-for="(label,value) in operations" :key="value" :value="value">{{ label }}</option></select></label><p v-if="!allowedOperations.includes(operation)">当前会话状态不能执行此操作；先完成当前问题或明确结束会话。</p><label>服务端允许的模型<select v-model="modelId" :disabled="disabled||recallBlocking||state.phase==='confirming'||!capability?.available"><option value="">请选择</option><option v-for="model in capability?.models || []" :key="model.id" :value="model.id">{{ model.provider }} / {{ model.model_name }}</option></select></label><InterviewMemoryPicker v-if="operation!=='review'&&!accessLocked" :key="selectionKey" :scope="scope" :session-id="session.id" :excluded-memory-ids="recalledSelections.map(v=>v.memory_id)" :max-selections="5-recalledSelections.length" :disabled="disabled||recallBlocking||state.phase==='confirming'" @change="updateManual" @policies="manualUsagePolicies=$event" @private-gone="control.privateGone()"/><InterviewRecallPicker v-if="operation!=='review'&&!accessLocked" :key="`recall-${selectionKey}`" :scope="scope" :session-key="selectionKey" :excluded-memory-ids="manualSelections.map(v=>v.memory_id)" :max-selections="5-manualSelections.length" :disabled="disabled||state.phase==='loading'||state.phase==='confirming'||!!recovery||!!state.run&&!interviewRunTerminal(state.run)" :access-locked="!!accessLocked" @change="updateRecalled" @policies="recalledUsagePolicies=$event" @fresh="recallsFresh=$event" @blocking="recallBlocking=$event" @private-gone="control.privateGone()"/><p v-if="selectionError" role="alert">{{ selectionError }}</p><p v-if="operation==='review'">复盘不接受新记忆；只依据实际回答证据评分，历史依赖仍完整披露。</p><button :disabled="!mayPreview" @click="control.preview()">获取确切发送预览（不调用模型）</button>
<p v-if="state.message" role="status">{{ state.message }}</p><article v-if="state.intent"><h3>本次发送预览</h3><dl><dt>服务商 / 模型</dt><dd>{{ state.intent.provider }} / {{ state.intent.model_name }}</dd><dt>接收地址</dt><dd>{{ state.intent.destination }}</dd><dt>有效期</dt><dd>{{ state.intent.expires_at }}</dd></dl><p>{{ state.intent.disclosure ? '以下是服务端冻结的完整最终 system/user 消息（含输出格式要求）与模型输入；当前选择和历史依赖分别列明。' : '旧无记忆协议：以下是用户资料 payload，不含固定 system/schema 约束提示。' }}内容是绑定版本成功提取原文与问答，不是修正后条目，不是匿名数据；服务商可能处理个人资料并收费。</p><p v-if="state.intent.delivery_warning" role="alert">任一更早请求可能已经执行或收费，后续成功也不能排除此风险。本次重新确认可能再次收费。</p><pre>{{ payload }}</pre><label><input type="checkbox" :checked="state.approved" :disabled="disabled||recallBlocking||state.phase!=='ready'" @change="control.approve(($event.target as HTMLInputElement).checked)"/>我已核对完整资料、服务商和接收地址，同意本次发送。</label><button :disabled="recallBlocking||preferencesBlocked||disabled||accessLocked||!capability?.available||state.phase!=='ready'||!state.approved" @click="send()">确认本次发送</button></article>
<article v-if="recovery" role="alert"><h3>原确认结果待核对</h3><p>原请求 {{ recovery.intentId }} · {{ recovery.provider }} / {{ recovery.model }} · {{ recovery.destination }}。保留同一请求键；模型或来源选择改变不产生另一次授权。恢复可能取得原运行，若服务端尚未消费且配置仍允许，也可能首次确认生效。</p><button :disabled="disabled||recallBlocking||state.phase==='confirming'" @click="send(true)">仅核对 / 恢复原确认请求</button></article>
<section><h3>真实运行历史</h3><template v-if="resumeIntent"><button type="button" :disabled="disabled||accessLocked||receiptLoading||state.reading" @click="readLinkedRun">只读核对链接中的原运行</button><p v-if="receiptLoading" role="status">正在读取原运行记录…</p><p v-if="receiptError" role="alert">{{ receiptError }}</p></template><button :disabled="disabled||historyLoading" @click="loadHistory">刷新历史（不发送）</button><p v-if="historyError" role="alert">{{ historyError }}</p><ul><li v-for="item in history" :key="item.kind==='run'?item.run.id:item.tombstone.id"><button v-if="item.kind==='run'" :disabled="disabled||state.reading||state.phase==='confirming'" @click="control.readRun(item.run.id)">{{ operations[item.run.operation] }} · {{ statuses[item.run.status] }} · r{{ item.run.session_revision }} · {{ item.run.id.slice(0,8) }}</button><p v-else>上下文已删除 · {{ item.tombstone.id }} · {{ item.tombstone.status }}；仅保留不含私文的状态记录。{{ item.tombstone.delivery_may_have_occurred?'可能已向外部发送，不能撤回。':'未声称远端存在输出。' }}</p></li></ul><p>共 {{ total }} 条，本页 {{ offset+(history.length?1:0) }}–{{ offset+history.length }}</p><button :disabled="historyLoading||!offset" @click="offset-=20;loadHistory()">上一页</button><button :disabled="historyLoading||offset+20>=total" @click="offset+=20;loadHistory()">下一页</button></section>
<article v-if="state.run"><h3>{{ statuses[state.run.status] }} · {{ operations[state.run.operation] }}</h3><p>运行 {{ state.run.id }} · 固定会话修订 {{ state.run.session_revision }}。历史修订只读，不意味着当前会话停在该修订。</p><p v-if="state.run.delivery_may_have_occurred||state.run.delivery_warning||state.run.status==='unknown'" role="alert">模型请求可能已执行或收费；不自动重投。新的尝试必须重新获取服务端预览并独立同意。</p><p v-if="state.reading" role="status">只读刷新中…</p><button :disabled="disabled||state.reading" @click="control.readRun(state.run.id)">只读核对状态</button><button v-if="!interviewRunTerminal(state.run)" :disabled="disabled||state.cancelling||state.cancelUnknown" @click="cancel">请求取消本地运行</button><p v-if="state.cancelUnknown">取消结果未知，请只读核对；不承诺远端撤回或退款。</p></article>
<article v-if="state.output?.question"><h3>服务器记录的问题与引用</h3><p class="generated-text">{{ state.output.question.text }}</p><button :disabled="disabled||sourcesLoading" @click="readSources">读取固定来源以核对引用（不发送）</button><p v-if="sourcesError" role="alert">{{ sourcesError }}</p><InterviewEvidence v-for="(reference,index) in state.output.question.source_references" :key="`s-${index}`" :reference="reference" :sources="sources"/><InterviewEvidence v-for="(reference,index) in state.output.question.answer_references" :key="`a-${index}`" :reference="reference" :transcript="transcript"/></article>
<InterviewReview v-if="state.output?.review" :review="state.output.review" :transcript="transcript"/>
</template><p v-else>先选择已有私有会话。没有会话时不创建发送意向。</p>
<t-dialog v-if="pendingRunCancel" :visible="!disabled&&!accessLocked" header="取消本次面试生成运行？" :close-btn="!state.cancelling" :close-on-esc-keydown="!state.cancelling" :close-on-overlay-click="false" :confirm-btn="{content:'确认取消本地运行',disabled:state.cancelling,loading:state.cancelling}" :cancel-btn="{content:'继续等待',disabled:state.cancelling}" @confirm="confirmCancel" @cancel="closeCancel" @close="closeCancel"><p>运行 {{ pendingRunCancel?.id }}。只取消本次核对的运行，不保证远端调用撤回或退款。只有服务端确认后才显示已取消；结果未知时继续只读核对，不自动重发模型请求。</p></t-dialog>
</section>
</template>
<style scoped>
label { display:flex; flex-direction:column; gap:var(--app-space-1); margin:var(--app-space-3) 0; } select { background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2);border-radius:var(--app-radius-sm); } button { padding:var(--app-space-2);margin:var(--app-space-1);background:var(--c-surface);color:var(--c-text);border:1px solid var(--c-line);border-radius:var(--app-radius-sm); } pre,.generated-text { white-space:pre-wrap;overflow-wrap:anywhere; } pre { max-height:34rem;overflow:auto; } article { border-top:1px solid var(--c-line);padding:var(--app-space-3) 0; }
</style>
