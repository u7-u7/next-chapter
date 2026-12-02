<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,watch} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {careerPreferencesClient} from '@/api/careerPreferences'
import {careerResearchClient} from '@/api/careerResearch'
import {careerVectorsClient} from '@/api/careerVectors'
import type {CareerScopeGuard} from './scope'
import type {KnowledgeHit,KnowledgeSource} from '@/types/careerKnowledge'
import type {CareerStructureBasis} from '@/types/career'
import type {ResearchCapabilities,ResearchStart,ResearchSummary,ResearchStepView,ResearchView} from '@/types/careerResearch'
import type {VectorQueryPreview} from '@/types/careerVectors'
import {researchCapabilitiesValid,researchSummaryValid,researchSourcesValid,researchViewValid,researchHistoryValid,researchPins,researchHeadPins,researchStale,researchStatus,researchStepStatus,researchTime,researchError,researchActionLabel,researchAuthorizationStamp} from './researchKnowledge'
import {authorizedKnowledgeSource,sameKnowledgeBasis,knowledgeStatus} from './knowledgeEvidence'
import {queryPreviewValid,vectorRequestKey} from './vectorKnowledge'
import {latestRead,requireSuccess} from './state'
import {extractionPoll} from './extraction'
import {validPreferences} from './preferences'
const props=defineProps<{scope:CareerScopeGuard;rows:KnowledgeSource[];listValid:boolean;locked:boolean}>()
const emit=defineEmits<{citation:[KnowledgeHit];privateGone:[]}>()
const client=careerResearchClient(props.scope),preferences=careerPreferencesClient(props.scope),vectors=careerVectorsClient(props.scope),meta=latestRead(),reads=latestRead(),details=latestRead(),recentReads=latestRead(),poll=extractionPoll()
const caps=ref<ResearchCapabilities|null>(null),model=ref(''),question=ref(''),selected=ref<string[]>([]),queries=ref<VectorQueryPreview[]>([]),queryIDs=ref<string[]>([])
const view=ref<ResearchView|null>(null),sessionID=ref(''),history=ref<ResearchStepView|null>(null),recent=ref<ResearchSummary[]>([]),loading=ref(false),reading=ref(false),recentLoading=ref(false),busy=ref(false),sending=ref(false),unknown=ref(false),createUnknown=ref(false),approved=ref(false),deleteConfirm=ref(false),error=ref(''),feedback=ref(''),clock=ref(Date.now())
const sourceBases=ref<CareerStructureBasis[]>([])
let alive=true,modelChosen=false,epoch=0,timer:ReturnType<typeof setInterval>|null=null,sendAbort:AbortController|null=null,actionAbort:AbortController|null=null
let startPins:ResearchStart|null=null,basePin='',headPins=new Map<string,string>(),sendKey='',policies:string[]=[]
let authorizationStamp=researchAuthorizationStamp(props.rows)
const locked=computed(()=>props.locked||busy.value||sending.value||reading.value||recentLoading.value),sources=computed(()=>props.rows.filter(authorizedKnowledgeSource))
const sourcesCurrent=computed(()=>!!view.value&&researchSourcesValid(view.value,props.rows)&&view.value.selections.every((s,i)=>{const row=props.rows.find(r=>r.policy_id===s.policy_id);return !!row?.source&&sameKnowledgeBasis(sourceBases.value[i],row.source)}))
const availableQueries=computed(()=>queries.value.filter(q=>q.status==='succeeded'&&q.top_k<=10&&queryPreviewValid(q,q,props.rows)&&q.selections.every(s=>selected.value.includes(s.policy_id))))
const canCreate=computed(()=>!locked.value&&!unknown.value&&!sessionID.value&&caps.value?.available&&props.listValid&&caps.value.models.some(m=>m.id===model.value)&&!!question.value.trim()&&Array.from(question.value).length<=1000&&selected.value.length>0&&selected.value.length<=20&&selected.value.every(id=>sources.value.some(s=>s.policy_id===id))&&queryIDs.value.every(id=>availableQueries.value.some(q=>q.id===id)))
const canPreview=computed(()=>!locked.value&&!unknown.value&&view.value?.status==='open'&&caps.value?.available&&props.listValid&&sourcesCurrent.value)
const canSend=computed(()=>!locked.value&&!unknown.value&&approved.value&&view.value?.status==='open'&&view.value.head?.status==='awaiting_consent'&&caps.value?.available&&props.listValid&&sourcesCurrent.value&&Date.parse(view.value.head.expires_at)>clock.value)
const canResume=computed(()=>!locked.value&&!unknown.value&&view.value?.status==='tool_pending'&&caps.value?.available&&props.listValid&&sourcesCurrent.value)
const canCancel=computed(()=>!busy.value&&!recentLoading.value&&!props.locked&&!!view.value&&['open','sending','tool_pending'].includes(view.value.status))
const answer=computed(()=>view.value?.head?.output?.action==='final'?view.value.head.output.answer:null)
function current(n=epoch){return alive&&n===epoch&&props.scope.ensureCurrent()}
function clearSession(){reading.value=false;reads.cancel();details.cancel();poll.stop();view.value=null;history.value=null;sessionID.value='';sourceBases.value=[];basePin='';headPins.clear();sendKey='';startPins=null;policies=[];approved.value=false;unknown.value=false;createUnknown.value=false;deleteConfirm.value=false}
function clearPrivate(){epoch++;recentReads.cancel();recentLoading.value=false;sendAbort?.abort();actionAbort?.abort();sendAbort=null;actionAbort=null;meta.cancel();clearSession();caps.value=null;model.value='';modelChosen=false;question.value='';selected.value=[];queryIDs.value=[];queries.value=[];recent.value=[];busy.value=false;sending.value=false;loading.value=false}
function edit(){approved.value=false;queryIDs.value=queryIDs.value.filter(id=>availableQueries.value.some(q=>q.id===id));error.value=''}
function chooseModel(){modelChosen=true;edit()}
function fail(e:unknown,metadata=false){error.value=researchError(e);if([401,403].includes(knowledgeStatus(e)??0)||!metadata&&knowledgeStatus(e)===404){clearPrivate();emit('privateGone')}else if(!metadata){view.value=null;history.value=null;approved.value=false;deleteConfirm.value=false;poll.stop()}}
async function apply(v:ResearchView,n:number,canApply=()=>true){
 if(!current(n)||!canApply())return false
 if(!props.listValid)throw {status:503}
 if(view.value&&researchStale(v,view.value))return false
 if(!await researchViewValid(v,props.rows,startPins??undefined,view.value??undefined)||sessionID.value&&v.id!==sessionID.value)throw {status:422}
 const pin=await researchPins(v,props.rows);if(basePin&&basePin!==pin)throw {status:422}
 const h=v.head,hp=h?await researchHeadPins(h):'';if(h&&headPins.has(h.id)&&headPins.get(h.id)!==hp)throw {status:422}
 if(!current(n)||!canApply()||!props.listValid||view.value&&researchStale(v,view.value))return false
 if(h){headPins.set(h.id,hp);if(view.value?.head?.id!==h.id)sendKey=vectorRequestKey()}
 basePin=pin;policies=v.selections.map(s=>s.policy_id);sourceBases.value=v.selections.flatMap(s=>{const b=props.rows.find(r=>r.policy_id===s.policy_id)?.source;return b?[{...b}]:[]});sessionID.value=v.id;view.value=v;history.value=null;approved.value=false;deleteConfirm.value=false;unknown.value=false;createUnknown.value=false
 if(v.status==='sending'||v.status==='tool_pending'&&sending.value)poll.schedule(()=>void read(),2000);return true
}
async function loadCapabilities(){
 if(!current())return
 const t=meta.start();loading.value=true
 try{
  const c=requireSuccess(await client.capabilities(t.signal)).data
  if(!t.isCurrent()||!current())return
  if(!researchCapabilitiesValid(c))throw {status:422}
  caps.value=c
  if(c.available&&!modelChosen&&!model.value&&!sessionID.value)void readDefaultModel(c,t)
 }catch(e){if(t.isCurrent()){caps.value=null;fail(e,true)}}
 finally{if(t.isCurrent())loading.value=false}
}
async function readDefaultModel(c:ResearchCapabilities,t:ReturnType<typeof meta.start>){
 try{
  const p=requireSuccess(await preferences.get(t.signal)).data
  if(!validPreferences(p))throw {status:422}
  // A default only prefills a new form. A user's choice and restored sessions take precedence.
  if(!t.isCurrent()||!current()||modelChosen||model.value||sessionID.value)return
  const id=p.preferences.preferred_chat_model_id
  if(c.models.some(m=>m.id===id))model.value=id
 }catch{
  if(t.isCurrent()&&current()&&!modelChosen&&!model.value&&!sessionID.value)feedback.value='默认模型暂不可读取，可以手动选择。'
 }
}
async function create(){if(!current()||!canCreate.value)return;const n=++epoch;clearSession();startPins={question:question.value,model_id:model.value,selections:selected.value.map(policy_id=>({policy_id,generation:1})),query_ids:[...queryIDs.value]};busy.value=true;error.value='';actionAbort=new AbortController()
 try{const v=requireSuccess(await client.create(startPins,actionAbort.signal)).data;if(await apply(v,n))feedback.value='会话已建立，尚未发送模型。请生成并核对第一轮预览。'}catch(e){if(current(n)){unknown.value=true;createUnknown.value=true;fail(e);feedback.value='建立结果未确认。请读取最近记录并核对，不能自动重复创建。'}}finally{if(current(n)){busy.value=false;actionAbort=null}}}
async function preview(){const p=view.value;if(!p||!canPreview.value||!current())return;const n=epoch;busy.value=true;error.value='';approved.value=false;actionAbort=new AbortController()
 try{const v=requireSuccess(await client.preview(p.id,p.revision,actionAbort.signal)).data;if(await apply(v,n))feedback.value='本轮预览已保存，尚未发送。请核对接收方与完整消息，重新确认。'}catch(e){if(current(n)){unknown.value=true;fail(e);feedback.value='预览结果未确认，请只读取当前会话核对。'}}finally{if(current(n)){busy.value=false;actionAbort=null}}}
async function send(){const p=view.value,h=p?.head;if(!p||!h||!canSend.value||!current())return;const n=epoch;sending.value=true;approved.value=false;error.value='';sendAbort=new AbortController()
 try{const v=requireSuccess(await client.send(p.id,h.id,p.revision,sendKey,sendAbort.signal)).data;if(await apply(v,n))feedback.value=v.status==='open'?'本轮行动与本地观察已保存。下一轮需要新的预览和确认。':'已核对本轮服务器状态，不自动发送下一轮。'}catch(e){if(current(n)){unknown.value=true;fail(e);feedback.value='发送结果未确认，可能已使用额度。只读取原会话，不自动重发。'}}finally{if(current(n)){sending.value=false;sendAbort=null}}}
async function read():Promise<ResearchView|null>{const id=sessionID.value;if(!id||!current()||!props.listValid||busy.value||reading.value||recentLoading.value)return null;const n=epoch,t=reads.start();reading.value=true;error.value='';try{const v=requireSuccess(await client.view(id,t.signal)).data;if(await apply(v,n,t.isCurrent)){feedback.value='已读取原会话；读取状态不调用模型。';return v}}catch(e){if(t.isCurrent()&&current(n))fail(e)}finally{if(t.isCurrent()&&current(n))reading.value=false}return null}
async function resume(){const p=view.value,h=p?.head;if(!p||!h||!canResume.value||!current())return;const n=epoch;busy.value=true;actionAbort=new AbortController();error.value=''
 try{const v=requireSuccess(await client.resume(p.id,h.id,p.revision,actionAbort.signal)).data;if(await apply(v,n))feedback.value='已核对保存的本地读取；本次没有发送模型或 embedding。'}catch(e){if(current(n)){unknown.value=true;fail(e)}}finally{if(current(n)){busy.value=false;actionAbort=null}}}
async function cancel(){const p=view.value;if(!p||!canCancel.value||!current())return;const n=++epoch;reads.cancel();reading.value=false;poll.stop();busy.value=true;approved.value=false;error.value='';const oldSend=sendAbort;actionAbort=new AbortController()
 try{const v=requireSuccess(await client.cancel(p.id,p.revision,actionAbort.signal)).data;if(await apply(v,n)){oldSend?.abort();feedback.value='已取消会话。已送达供应商的内容无法撤回，可能已用的额度保留。'}}catch(e){if(current(n)){unknown.value=true;fail(e);feedback.value='取消结果未确认，请只读取原会话核对。'}}finally{if(current(n)){busy.value=false;sending.value=false;sendAbort=null;actionAbort=null}}}
async function remove(){const p=view.value;if(!p||!current()||locked.value||!deleteConfirm.value)return;const n=++epoch;busy.value=true;reads.cancel();poll.stop();actionAbort=new AbortController()
 try{const r=requireSuccess(await client.remove(p.id,p.revision,actionAbort.signal));if(r.data?.deleted!==true)throw {status:422};if(current(n)){clearSession();question.value='';recent.value=recent.value.filter(s=>s.id!==p.id);feedback.value='研究文本、行动与观察已删除；原件和最小额度事实保留。'}}catch(e){if(current(n)){unknown.value=true;fail(e)}}finally{if(current(n)){busy.value=false;actionAbort=null}}}
async function loadRecent(){
 if(!current()||locked.value||!props.listValid)return
 const n=epoch,t=recentReads.start();recentLoading.value=true;error.value=''
 try{
  const rows=requireSuccess(await client.recent(t.signal)).data
  if(!t.isCurrent()||!current(n)||!props.listValid)return
  if(!Array.isArray(rows)||rows.length>20||rows.some(r=>!researchSummaryValid(r)))throw {status:422}
  recent.value=rows
 }catch(e){if(t.isCurrent()&&current(n)){recent.value=[];fail(e,true)}}
 finally{if(t.isCurrent())recentLoading.value=false}
}
async function openRecent(r:ResearchSummary){if(!current()||locked.value||!props.listValid)return;if(sessionID.value||view.value){feedback.value='请先关闭当前本地预览，再打开另一条研究记录。';return}const expected=createUnknown.value?startPins:null;epoch++;clearSession();startPins=expected;sessionID.value=r.id;const opened=await read();if(opened){question.value=opened.question;model.value=opened.model_id}}
async function loadQueries(){if(!current()||locked.value||sessionID.value||unknown.value)return;const n=epoch;busy.value=true;try{const rows=requireSuccess(await vectors.recent()).data;if(!Array.isArray(rows)||rows.length>20)throw {status:422};if(current(n))queries.value=rows.filter(q=>q.status==='succeeded'&&q.top_k<=10&&queryPreviewValid(q,q,props.rows))}catch(e){if(current(n)){queries.value=[];fail(e,true)}}finally{if(current(n))busy.value=false}}
async function showStep(id:string){const p=view.value;if(!p||!current()||locked.value||!props.listValid||!sourcesCurrent.value)return;const n=epoch,t=details.start();history.value=null;try{const h=requireSuccess(await client.step(p.id,id,t.signal)).data;if(!await researchHistoryValid(p,h))throw {status:422};const pin=await researchHeadPins(h);if(headPins.has(h.id)&&headPins.get(h.id)!==pin)throw {status:422};if(t.isCurrent()&&current(n)&&props.listValid&&sourcesCurrent.value&&view.value?.id===p.id){headPins.set(h.id,pin);history.value=h}}catch(e){if(t.isCurrent()&&current(n))fail(e)}}
function claimCitations(i:number){const v=view.value,a=answer.value;if(!v||!a)return [];const start=a.claims.slice(0,i).reduce((n,c)=>n+c.citations.length,0);return v.citations.slice(start,start+a.claims[i].citations.length)}
function cite(hit:KnowledgeHit){if(current()&&props.listValid&&sourcesCurrent.value)emit('citation',hit)}
function closeLocal(){if(props.locked||busy.value||recentLoading.value||sending.value)return;epoch++;clearSession();question.value='';feedback.value='本地内容已关闭；服务端记录不受影响，可从最近研究重新读取。'}
function sourcesChanged(){
 if(!props.scope.ensureCurrent()){clearPrivate();return}
 const stamp=researchAuthorizationStamp(props.rows)
 if(!props.listValid||stamp!==authorizationStamp){
  // Earlier reads can contain private text even if the same session is reopened after recovery.
  reads.cancel();details.cancel();recentReads.cancel();reading.value=false;recentLoading.value=false
  history.value=null;recent.value=[];approved.value=false
 }
 if(!props.listValid){view.value=null;deleteConfirm.value=false;poll.stop();return}
 authorizationStamp=stamp
 if([...policies,...selected.value].some(id=>!props.rows.some(s=>s.policy_id===id&&authorizedKnowledgeSource(s)))||view.value&&!sourcesCurrent.value){
  epoch++;sendAbort?.abort();actionAbort?.abort();clearSession();question.value='';sending.value=false;busy.value=false
  feedback.value='来源授权或当前分页已变化，私人消息和引用已清除。可在来源显示后重读历史。'
 }
 selected.value=selected.value.filter(id=>sources.value.some(s=>s.policy_id===id))
 queries.value=queries.value.filter(q=>queryPreviewValid(q,q,props.rows))
 queryIDs.value=queryIDs.value.filter(id=>availableQueries.value.some(q=>q.id===id))
}
watch(()=>[props.rows,props.listValid] as const,sourcesChanged)
function leaveRisk(){return sending.value||busy.value||recentLoading.value||unknown.value||!!question.value&&!view.value||view.value?.head?.status==='awaiting_consent'}
function beforeUnload(event:BeforeUnloadEvent){if(!props.scope.ensureCurrent())return;if(leaveRisk()){event.preventDefault();event.returnValue=''}}
onBeforeRouteLeave(()=>{if(!props.scope.ensureCurrent())return true;if(leaveRisk()){feedback.value='请先核对或取消执行，或明确关闭本地草稿后离开。';return false};return true})
onMounted(()=>{void loadCapabilities();window.addEventListener('beforeunload',beforeUnload);timer=setInterval(()=>{clock.value=Date.now()},1000)})
onUnmounted(()=>{alive=false;clearPrivate();window.removeEventListener('beforeunload',beforeUnload);if(timer!==null)clearInterval(timer)})
</script>
<template>
<section class="career-card research-panel" aria-labelledby="research-title">
 <h2 id="research-title">个人资料研究 Agent</h2>
 <p>在你选择的资料中检索、读取原文，再生成带引用的回答。每轮只处理一个模型行动，新证据进入下一轮前须重新确认；不自动连续调用模型。</p>
 <p>每次发送共用 1 次日请求额度，可能产生供应商费用；未知或超时不退还可能已用次数。模型建议需人工核对引用。</p>
 <p v-if="error" role="alert" class="career-error">{{ error }}</p><p v-if="feedback" role="status">{{ feedback }}</p>
 <p v-if="loading" role="status">正在读取研究配置…</p><p v-if="busy||recentLoading" role="status">正在核对研究记录与操作，请稍候…</p><p v-if="caps&&!caps.available">研究服务当前未就绪。仍可读取、取消或删除已有会话；请核对独立研究配置与个人模型设置。</p>
 <button type="button" :disabled="locked||loading" @click="loadCapabilities">重新读取研究配置</button>
 <form v-if="!sessionID" @submit.prevent="create"><fieldset :disabled="locked||unknown"><legend>建立本次私人研究</legend>
  <label>研究模型<select v-model="model" aria-label="研究模型" @change="chooseModel"><option value="">选择允许的对话模型</option><option v-for="m in caps?.models||[]" :key="m.id" :value="m.id">{{ m.model_name }} · {{ m.provider }} · {{ m.destination }}</option></select></label>
  <p>选择当前页的本人授权来源，最多 20 份。会话建立后问题、模型和材料清单固定。</p><label v-for="s in sources" :key="s.policy_id"><input v-model="selected" type="checkbox" :value="s.policy_id" @change="edit">研究来源：{{ s.title||s.policy_id.slice(0,8) }}</label>
  <details><summary>可选：复用已确认的向量 / 混合查询</summary><button type="button" :disabled="locked" @click="loadQueries">读取成功查询（不发送 embedding）</button><p>查询全部来源必须属于上方所选材料。研究只重读这些已有结果，不新建查询。</p><label v-for="q in availableQueries" :key="q.id"><input v-model="queryIDs" type="checkbox" :value="q.id" @change="edit">{{ q.query }} · {{ q.mode==='hybrid'?'混合':'向量' }} · {{ researchTime(q.created_at) }}</label></details>
  <label>研究问题<textarea v-model="question" aria-label="研究问题" rows="3" maxlength="4000" @input="edit"/></label><p>{{ Array.from(question).length }} / 1000 个 Unicode 字符</p>
  <button type="submit" :disabled="!canCreate">建立研究会话（不调用模型）</button>
 </fieldset></form>
 <section v-if="view" class="research-session"><h3>研究会话 · {{ researchStatus[view.status] }}</h3><p>问题：{{ view.question }}</p><p>记录 {{ view.id.slice(0,8) }} · {{ view.selections.length }} 份固定来源 · {{ view.query_ids.length }} 个已有查询</p>
  <button v-if="view.status==='open'" type="button" :disabled="!canPreview" @click="preview">{{ view.head?.status==='awaiting_consent'?'重新生成本轮预览（取消旧预览）':'生成下一轮消息预览' }}</button>
  <section v-if="view.head" class="research-disclosure"><h4>第 {{ view.head.number }} / 8 轮 · {{ researchStepStatus[view.head.status] }}</h4><p>接收方：{{ view.head.model_name }} · {{ view.head.provider }} · {{ view.head.destination }}</p><p v-if="view.head.status==='awaiting_consent'">本预览有效至 {{ researchTime(view.head.expires_at) }}；下一轮需要新的确认。</p><p v-else>本轮预览创建于 {{ researchTime(view.head.created_at) }}；已保存的行动与观察可供历史核对。</p>
   <details><summary>核对本轮将发送的完整消息</summary><article v-for="(m,i) in view.head.messages" :key="i"><h5>{{ m.role==='system'?'完整系统规则':'用户问题、工具定义与已取得证据' }}</h5><pre>{{ m.content }}</pre></article></details>
   <label v-if="view.head.status==='awaiting_consent'"><input v-model="approved" type="checkbox" :disabled="locked||unknown">我已核对接收方和本轮完整消息，同意发送本轮并使用 1 次请求额度</label>
   <button v-if="view.head.status==='awaiting_consent'" type="button" :disabled="!canSend" @click="send">确认发送本轮一次</button>
   <p v-if="sending" role="status">本轮请求处理中，正在核对服务器状态；不会自动发送下一轮。</p>
   <p v-if="view.head.delivery_may_have_occurred">本轮内容可能已送达模型；取消或删除不能撤回供应商已收到的内容。</p>
   <p v-if="view.status==='tool_pending'">模型动作已经保存。恢复只执行已选定的本地读取，不调用模型或 embedding，也不延长原执行截止时间。</p><button v-if="view.status==='tool_pending'" type="button" :disabled="!canResume" @click="resume">只恢复已保存的本地读取</button>
  </section>
  <section v-if="answer" aria-live="polite"><h4>模型建议 · 请核对引用</h4><p v-if="answer.status==='insufficient_evidence'">材料证据不足，本次没有生成事实性回答。</p><article v-for="(claim,i) in answer.claims" :key="i"><p>{{ claim.text }}</p><div v-for="(hit,j) in claimCitations(i)" :key="j"><blockquote>{{ hit.evidence.quote }}</blockquote><button type="button" :disabled="locked||!listValid" @click="cite(hit)">核对研究引用 {{ i+1 }}.{{ j+1 }} · 原文 [{{ hit.evidence.start }}, {{ hit.evidence.end }})</button></div></article></section>
  <h4>实际行动与观察</h4><p v-if="!view.steps.length">尚未生成预览或调用模型。</p><ol><li v-for="s in view.steps" :key="s.id"><p>第 {{ s.number }} 轮 · {{ researchStepStatus[s.status] }} · {{ researchActionLabel(s) }}</p><p v-if="s.outcome">{{ s.outcome==='success'?`本地读取已核对，${s.observed?.length||0} 个原文片段`:'本地工具不可用，未补造证据' }}</p><button type="button" :disabled="locked" @click="showStep(s.id)">核对这份预览与已保存行动</button></li></ol>
  <label><input v-model="deleteConfirm" type="checkbox" :disabled="locked">我确认删除整份研究文本、行动与观察；原件和已用额度事实保留</label><button type="button" :disabled="locked||!deleteConfirm" @click="remove">删除当前研究记录</button>
 </section>
 <section v-if="history"><h3>历史预览 · 第 {{ history.number }} 轮</h3><p>{{ history.model_name }} · {{ history.provider }} · {{ history.destination }}</p><details><summary>查看这份历史预览的完整消息</summary><pre v-for="(m,i) in history.messages" :key="i">{{ m.role }}：{{ m.content }}</pre></details><p>{{ researchActionLabel(history) }}</p><pre v-if="history.output">{{ JSON.stringify(history.output,null,2) }}</pre><button type="button" @click="history=null">关闭历史详情</button></section>
 <section v-if="sessionID"><p v-if="reading" role="status">正在只读核对当前研究记录…</p><p v-if="unknown" role="alert">操作结果未确认；已保留原记录，只读取状态，不自动重发。</p><button type="button" :disabled="busy||recentLoading||props.locked||reading||!listValid" @click="read">只读取当前研究状态</button><button v-if="canCancel" type="button" @click="cancel">取消当前研究执行 / 意向</button></section>
 <p v-if="createUnknown" role="alert">建立结果未知。请先读取最近记录并核对问题、模型和材料；不会自动重复创建。</p>
 <p>关闭本地内容不会取消执行或删除服务端记录；结果未知时请先读取状态核对。</p><button type="button" :disabled="props.locked||busy||recentLoading||sending" @click="closeLocal">关闭本地研究内容与草稿</button>
 <h3>最近研究</h3><button type="button" :disabled="locked||!listValid" @click="loadRecent">读取最近 20 条研究（不发送模型）</button><p v-if="!recent.length">尚未读取最近记录；列表不填充示例数据。</p><ul><li v-for="r in recent" :key="r.id"><button type="button" :disabled="locked" @click="openRecent(r)">{{ r.question }} · {{ researchStatus[r.status] }} · {{ researchTime(r.created_at) }}</button></li></ul>
</section>
</template>
<style scoped>
.research-panel,.research-session{min-width:0}.research-panel fieldset{border:0;padding:0;min-width:0}.research-panel h3{margin-top:24px}.research-panel textarea{display:block;width:100%;box-sizing:border-box;padding:10px;border:1px solid var(--c-line);border-radius:var(--app-radius-md);background:var(--c-surface);color:inherit;resize:vertical}.research-panel pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:320px;overflow:auto;font:inherit;line-height:1.6}.research-panel p,.research-panel blockquote{overflow-wrap:anywhere}.research-panel article{border-top:1px solid var(--c-line);padding:10px 0}.research-panel blockquote{margin:8px 0;padding:10px;border-left:3px solid var(--c-line);white-space:pre-wrap}.research-panel details{margin:14px 0}.research-panel summary{cursor:pointer}.research-panel ol{padding-left:20px}.research-panel li{padding:5px 0}
</style>
