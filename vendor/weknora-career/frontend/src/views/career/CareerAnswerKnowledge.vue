<script setup lang="ts">
import{computed,onMounted,onUnmounted,ref,watch}from 'vue'
import{onBeforeRouteLeave}from 'vue-router'
import{careerAnswersClient}from '@/api/careerAnswers'
import{careerVectorsClient}from '@/api/careerVectors'
import type{CareerScopeGuard}from './scope'
import type{KnowledgeHit,KnowledgeSource}from '@/types/careerKnowledge'
import { answerCostEstimateText, answerRateQuoteText, answerTokenUsageText } from '@/types/careerAnswers'
import type{AnswerCapabilities,AnswerIssue,AnswerView}from '@/types/careerAnswers'
import type{VectorQueryPreview}from '@/types/careerVectors'
import{answerCapabilitiesValid,answerSourcesValid,answerViewValid,answerPinDigest,answerError,answerStatus,answerTime}from './answerKnowledge'
import{authorizedKnowledgeSource,searchableSource,knowledgeStatus}from './knowledgeEvidence'
import{queryPreviewValid,vectorRequestKey}from './vectorKnowledge'
import{latestRead,requireSuccess}from './state'
import{extractionPoll}from './extraction'
import CareerModelPreference from '@/components/career/CareerModelPreference.vue'
const props=defineProps<{scope:CareerScopeGuard;rows:KnowledgeSource[];listValid:boolean;locked:boolean;keywordReady:boolean}>()
const emit=defineEmits<{citation:[KnowledgeHit];privateGone:[]}>()
const client=careerAnswersClient(props.scope),vectors=careerVectorsClient(props.scope),meta=latestRead(),reads=latestRead(),poll=extractionPoll()
const caps=ref<AnswerCapabilities|null>(null),loading=ref(false),busy=ref(false),sendBusy=ref(false),unknown=ref(false),error=ref(''),feedback=ref('')
const model=ref(''),mode=ref<AnswerIssue['mode']>('keyword'),question=ref(''),selected=ref<string[]>([]),queries=ref<VectorQueryPreview[]>([]),queryID=ref('')
const recordPolicies=ref<string[]>([])
const view=ref<AnswerView|null>(null),recordID=ref(''),pins=ref(''),request=ref<AnswerIssue|null>(null),key=ref(''),approved=ref(false),recent=ref<AnswerView[]>([]),omitted=ref(0),deleteConfirm=ref(false),clock=ref(Date.now())
let alive=true,epoch=0,timer:ReturnType<typeof setInterval>|null=null
const locked=computed(()=>props.locked||busy.value||sendBusy.value),sources=computed(()=>props.rows.filter(searchableSource))
const availableQueries=computed(()=>queries.value.filter(q=>q.mode===mode.value&&q.status==='succeeded'&&q.top_k<=10&&queryPreviewValid(q,q,props.rows)))
const allowedModels=computed(()=>caps.value?.available?caps.value.models.map(m=>m.id):[])
const canPreview=computed(()=>!locked.value&&!unknown.value&&props.listValid&&allowedModels.value.includes(model.value)&&question.value.trim()!==''&&Array.from(question.value).length<=1000&&(mode.value==='keyword'?props.keywordReady&&selected.value.length>0&&selected.value.every(id=>sources.value.some(s=>s.policy_id===id)):availableQueries.value.some(q=>q.id===queryID.value&&q.query===question.value)))
const canSend=computed(()=>!locked.value&&!unknown.value&&approved.value&&props.listValid&&view.value?.status==='awaiting_consent'&&answerSourcesValid(view.value,props.rows)&&Date.parse(view.value.expires_at)>clock.value)
function current(n=epoch){return alive&&n===epoch&&props.scope.ensureCurrent()}
function clearView(){reads.cancel();poll.stop();view.value=null;recordID.value='';pins.value='';recordPolicies.value=[];request.value=null;key.value='';approved.value=false;unknown.value=false;deleteConfirm.value=false}
function clearPrivate(){epoch++;meta.cancel();clearView();caps.value=null;question.value='';selected.value=[];queries.value=[];queryID.value='';model.value='';recent.value=[];busy.value=false;sendBusy.value=false;loading.value=false;omitted.value=0}
function edit(){epoch++;clearView();error.value='';feedback.value=''}
function useDefaultModel(id:string){
 if(!current()||locked.value||unknown.value||recordID.value||!allowedModels.value.includes(id))return
 model.value=id
}
function chooseQuery(){const q=availableQueries.value.find(q=>q.id===queryID.value);edit();question.value=q?.query??''}
function chooseMode(){edit();question.value='';queryID.value=''}
function fail(e:unknown,metadata=false){error.value=answerError(e);if([401,403].includes(knowledgeStatus(e)??0)||!metadata&&knowledgeStatus(e)===404){clearPrivate();emit('privateGone')}else if(!metadata){view.value=null;approved.value=false;poll.stop()}}
async function loadCapabilities(){if(!current())return;const t=meta.start();loading.value=true;try{const c=requireSuccess(await client.capabilities(t.signal)).data;if(t.isCurrent()&&current()){if(!answerCapabilitiesValid(c))throw {status:422};caps.value=c}}catch(e){if(t.isCurrent()){caps.value=null;fail(e,true)}}finally{if(t.isCurrent())loading.value=false}}
async function apply(v:AnswerView,n:number,expected?:AnswerIssue,previous?:AnswerView){
 if(!props.listValid)throw {status:503}
 if(!await answerViewValid(v,props.rows,expected,previous)||recordID.value&&v.id!==recordID.value)throw {status:422}
 const digest=await answerPinDigest(v);if(pins.value&&pins.value!==digest)throw {status:422};if(!current(n))return false
 // A read started during sending may arrive after the terminal send reply.
 // Keep the terminal fact rather than restoring an old spinner/consent state.
 if(view.value&&['succeeded','unknown','cancelled','no_evidence'].includes(view.value.status)&&['awaiting_consent','sending'].includes(v.status))return false
 view.value=v;recordID.value=v.id;pins.value=digest;recordPolicies.value=[...new Set(v.evidence.map(h=>h.policy_id))];approved.value=false;unknown.value=false;deleteConfirm.value=false;if(v.status==='sending')poll.schedule(()=>void read(),2000);return true
}
async function prepare(){if(!current()||!canPreview.value)return;const n=epoch,body:AnswerIssue={question:question.value,model_id:model.value,mode:mode.value,query_id:mode.value==='keyword'?'':queryID.value,selections:mode.value==='keyword'?selected.value.map(policy_id=>({policy_id,generation:1})):[]};clearView();busy.value=true;error.value=''
 try{const v=requireSuccess(await client.preview(body)).data;if(!current(n))return;if(!await apply(v,n,body))return;if(current(n)){request.value=body;key.value=vectorRequestKey();feedback.value=v.status==='no_evidence'?'没有找到可用证据，本次未发送聊天模型。':'预览未发送。请核对接收方、完整消息与来源，再单独确认。'}}catch(e){if(current(n))fail(e)}finally{if(current(n))busy.value=false}}
async function send(){const p=view.value;if(!p||!canSend.value||!current())return;const n=epoch;sendBusy.value=true;approved.value=false;error.value='';try{const v=requireSuccess(await client.send(p.id,key.value)).data;if(!current(n))return;if(!await apply(v,n,request.value??undefined,p))return;if(current(n))feedback.value=v.status==='succeeded'?'回答已保存。以下为模型建议，请逐条核对引用；重读不会再次调用模型。':'请核对服务器状态，不自动新发请求。'}catch(e){if(current(n)){unknown.value=true;fail(e);feedback.value='发送结果尚未确认，已保留原记录 ID；可能已使用额度。'}}finally{if(current(n))sendBusy.value=false}}
async function read(){const id=recordID.value,p=view.value;if(!id||!current()||busy.value)return;const n=epoch,t=reads.start();busy.value=true;error.value='';try{const v=requireSuccess(await client.view(id,t.signal)).data;if(!t.isCurrent()||!current(n))return;if(!await apply(v,n,request.value??undefined,p??undefined))return;if(current(n)){if(!key.value)key.value=vectorRequestKey();feedback.value=v.status==='awaiting_consent'?'原意向尚未消费；原请求可能仍在处理。继续须重新勾选，仍只发送一次。':'已读取原记录，不新增模型请求。'}}catch(e){if(t.isCurrent()&&current(n))fail(e)}finally{if(t.isCurrent()&&current(n))busy.value=false}}
async function cancel(){const id=recordID.value;if(!id||!current()||busy.value||props.locked)return;const p=view.value,n=++epoch;reads.cancel();poll.stop();busy.value=true;approved.value=false;try{const v=requireSuccess(await client.cancel(id)).data;if(!current(n))return;if(!await apply(v,n,undefined,p??undefined))return;feedback.value='已取消。若曾发送，不能撤回供应商已收到的内容；额度事实会保留。'}catch(e){if(current(n))fail(e)}finally{if(current(n)){busy.value=false;sendBusy.value=false}}}
async function remove(){const id=recordID.value;if(!id||!current()||locked.value||!deleteConfirm.value)return;const n=++epoch;busy.value=true;reads.cancel();poll.stop();try{const r=requireSuccess(await client.remove(id));if(r.data?.deleted!==true)throw {status:422};if(current(n)){clearView();question.value='';recent.value=recent.value.filter(r=>r.id!==id);feedback.value='问答文本已删除，原文不变；最小请求墓碑和已用额度保留。'}}catch(e){if(current(n))fail(e)}finally{if(current(n))busy.value=false}}
async function loadRecent(){if(!current()||locked.value||!props.listValid)return;const n=epoch;busy.value=true;try{const rows=requireSuccess(await client.recent()).data;if(!current(n))return;if(!Array.isArray(rows)||rows.length>20)throw {status:422};const valid:AnswerView[]=[];let hidden=0;for(const r of rows){if(!answerSourcesValid(r,props.rows)){hidden++;continue};if(!await answerViewValid(r,props.rows))throw {status:422};valid.push(r)}if(current(n)){recent.value=valid;omitted.value=hidden}}catch(e){if(current(n)){recent.value=[];fail(e)}}finally{if(current(n))busy.value=false}}
async function openRecent(r:AnswerView){if(!current()||locked.value||unknown.value)return;edit();recordID.value=r.id;await read()}
async function loadQueries(){if(!current()||locked.value)return;const n=epoch;busy.value=true;try{const rows=requireSuccess(await vectors.recent()).data;if(!current(n))return;if(!Array.isArray(rows)||rows.length>20)throw {status:422};queries.value=rows.filter(q=>q.status==='succeeded'&&q.top_k<=10&&queryPreviewValid(q,q,props.rows))}catch(e){if(current(n)){queries.value=[];fail(e,true);feedback.value='可先在向量区完成最多返回 10 个片段的查询，再读取此列表。'}}finally{if(current(n))busy.value=false}}
function claimCitations(index:number){const v=view.value;if(!v?.output)return [];const start=v.output.claims.slice(0,index).reduce((n,c)=>n+c.citations.length,0);return v.citations.slice(start,start+v.output.claims[index].citations.length)}
function cite(hit:KnowledgeHit){if(current()&&props.listValid&&view.value?.status==='succeeded'&&answerSourcesValid(view.value,props.rows))emit('citation',hit)}
function closeLocal(){if(locked.value)return;epoch++;clearView();question.value='';feedback.value='本地预览已关闭。可从最近记录只读核对；此操作不撤回已经发送的内容。'}
function sourcesChanged(){
 if(!props.scope.ensureCurrent()){clearPrivate();return}
 if(!props.listValid){view.value=null;approved.value=false;recent.value=[];poll.stop();return}
 const allowed=new Set(props.rows.filter(authorizedKnowledgeSource).map(s=>s.policy_id))
 if(recordPolicies.value.some(id=>!allowed.has(id))||view.value&&!answerSourcesValid(view.value,props.rows)){
  epoch++;clearView();question.value='';sendBusy.value=false;busy.value=false;feedback.value='来源授权已变化，消息、答案和引用已清除。'
 }
 selected.value=selected.value.filter(id=>sources.value.some(s=>s.policy_id===id));recent.value=recent.value.filter(r=>answerSourcesValid(r,props.rows))
 queries.value=queries.value.filter(q=>queryPreviewValid(q,q,props.rows))
 if(queryID.value&&!queries.value.some(q=>q.id===queryID.value)){queryID.value='';if(mode.value!=='keyword')question.value=''}
}
watch(()=>[props.rows,props.listValid] as const,sourcesChanged)
onBeforeRouteLeave(()=>{if(sendBusy.value||unknown.value||view.value?.status==='awaiting_consent'||question.value&&!view.value){feedback.value='请先核对或取消当前意向，或明确关闭本地预览后离开。';return false};return true})
onMounted(()=>{void loadCapabilities();timer=setInterval(()=>{clock.value=Date.now()},1000)});onUnmounted(()=>{alive=false;clearPrivate();if(timer!==null)clearInterval(timer)})
</script>
<template><section class="career-card answer-panel"><h2>带引用的个人资料问答</h2><p>回答是模型建议，引用存在不代表结论已经核实。原文和查询的向量授权不能替代本次回答发送确认。</p><p>每次确认共用 1 次日请求额度，可能产生供应商费用；超时和未知结果保留已用次数。可在设置页核对发送权限与额度。</p>
<p v-if="error" role="alert" class="career-error">{{ error }}</p><p v-if="feedback" role="status">{{ feedback }}</p><p v-if="loading" role="status">正在核对问答配置…</p><p v-if="caps&&!caps.available">当前问答未就绪，请核对部署配置、个人模型和私有检索状态。仍可只读核对已有记录。</p><button type="button" :disabled="locked||loading" @click="loadCapabilities">重新读取问答配置</button>
<CareerModelPreference v-if="allowedModels.length&&!recordID" :scope="scope" :model-ids="allowedModels" :disabled="locked||unknown" @choose="useDefaultModel"/>
<form @submit.prevent="prepare"><fieldset :disabled="locked||unknown"><legend>选择本次问题和材料</legend><label>回答模型<select aria-label="回答模型" v-model="model" @change="edit"><option value="">请选择允许的对话模型</option><option v-for="m in caps?.models||[]" :key="m.id" :value="m.id">{{ m.model_name }} · {{ m.provider }} · {{ m.destination }}</option></select></label><label>证据检索方式<select aria-label="证据检索方式" v-model="mode" @change="chooseMode"><option value="keyword" :disabled="!keywordReady">本页来源的关键词检索</option><option value="vector">已确认的向量查询</option><option value="hybrid">已确认的混合查询</option></select></label>
<template v-if="mode==='keyword'"><p>只使用本页明确选择的来源，最多返回 10 个原文片段。</p><label v-for="s in sources" :key="s.policy_id"><input v-model="selected" type="checkbox" :value="s.policy_id" @change="edit">{{ s.title||s.policy_id.slice(0,8) }}</label></template><template v-else><button type="button" :disabled="locked" @click="loadQueries">读取已有成功查询（不发送模型）</button><label>固定查询<select aria-label="固定查询" v-model="queryID" @change="chooseQuery"><option value="">请选择本页来源的已确认查询</option><option v-for="q in availableQueries" :key="q.id" :value="q.id">{{ q.query }} · {{ q.created_at }}</option></select></label><p>复用最多 10 个命中的查询结果；不会重新发送 embedding，问题须与原查询一致。</p></template>
<label>你的问题<textarea v-model="question" rows="3" maxlength="4000" :readonly="mode!=='keyword'" @input="edit"/></label><p>{{ Array.from(question).length }} / 1000 个 Unicode 字符</p><button type="submit" :disabled="!canPreview">预览回答消息（不调用聊天模型）</button></fieldset></form>
<section v-if="view" class="answer-preview"><h3>本次记录 · {{ answerStatus[view.status] }}</h3><p>问题：{{ view.question }}</p><p>{{ view.model_name }} · {{ view.provider }} · {{ view.destination }}</p><p v-if="view.delivery_may_have_occurred && view.status !== 'sending'">{{ answerTokenUsageText(view.token_usage) }}</p><p v-if="view.rate_quote">{{ answerRateQuoteText(view.rate_quote) }}</p><p v-if="view.estimated_cost">{{ answerCostEstimateText(view.estimated_cost) }}</p><p>创建于 {{ answerTime(view.created_at) }}；未确认意向有效至 {{ answerTime(view.expires_at) }}。</p><details><summary>核对将发送的完整系统规则和用户消息</summary><article v-for="(m,i) in view.messages" :key="i"><h4>{{ m.role==='system'?'系统规则':'用户消息与原文片段' }}</h4><pre>{{ m.content }}</pre></article></details><details><summary>核对固定的原文片段与版本（{{ view.evidence.length }} 个）</summary><article v-for="(h,i) in view.evidence" :key="i"><p>片段 c{{ i+1 }} · 版本 {{ h.source.version_id.slice(0,8) }} · 原文字符 [{{ h.evidence.start }}, {{ h.evidence.end }})</p><pre>{{ h.evidence.quote }}</pre></article></details>
<template v-if="view.status==='awaiting_consent'"><label><input v-model="approved" type="checkbox" :disabled="locked||unknown">我已核对接收方和完整消息，明确同意本次发送并使用 1 次请求额度</label><button type="button" :disabled="!canSend" @click="send">确认本次回答发送一次</button></template><p v-if="sendBusy" role="status">确认请求处理中，是否已经发送请以服务器状态为准…</p><p v-if="view.delivery_may_have_occurred">本次可能已送达模型；取消或删除不能撤回供应商已收到的资料。</p>
<section v-if="view.output" class="answer-output" aria-live="polite"><h3>模型建议 · 请核对引用</h3><p v-if="view.output.status==='insufficient_evidence'">现有证据不足，未生成事实性回答。{{ view.status==='no_evidence'?'本次没有调用聊天模型。':'' }}</p><article v-for="(claim,i) in view.output.claims" :key="i"><p>{{ claim.text }}</p><div v-for="(h,j) in claimCitations(i)" :key="j"><blockquote>{{ h.evidence.quote }}</blockquote><button type="button" :disabled="locked||!listValid" @click="cite(h)">核对回答引用 {{ i+1 }}.{{ j+1 }} · 原文 [{{ h.evidence.start }}, {{ h.evidence.end }})</button></div></article></section></section>
<section v-if="recordID"><p>记录 {{ recordID.slice(0,8) }}；{{ unknown?'结果尚未确认，只核对原记录，不自动重发。':'' }}</p><button type="button" :disabled="busy||props.locked" @click="read">只读取本次状态与结果</button><button v-if="sendBusy||view?.status==='awaiting_consent'||view?.status==='sending'" type="button" :disabled="busy||props.locked" @click="cancel">取消当前问答意向 / 执行</button><label><input v-model="deleteConfirm" type="checkbox" :disabled="locked">我确认删除这份问答文本与结果；原件、额度事实不变</label><button type="button" :disabled="locked||!deleteConfirm" @click="remove">删除当前问答记录</button></section><button type="button" :disabled="locked" @click="closeLocal">关闭本地预览与问题草稿</button>
<h3>最近问答</h3><button type="button" :disabled="locked" @click="loadRecent">读取最近 20 条（不发送模型）</button><p v-if="omitted">有 {{ omitted }} 条记录依赖本页以外的来源，请在来源分页显示后重新核对。</p><ul><li v-for="r in recent" :key="r.id"><button type="button" :disabled="locked||unknown" @click="openRecent(r)">{{ r.question }} · {{ answerStatus[r.status] }} · {{ answerTime(r.created_at) }}</button></li></ul></section></template>
<style scoped>.answer-panel{min-width:0}.answer-panel fieldset{border:0;padding:0;min-width:0}.answer-panel h3{margin-top:24px}.answer-panel textarea{display:block;width:100%;box-sizing:border-box;padding:10px;border:1px solid var(--c-line);border-radius:8px;background:var(--c-surface);color:inherit;resize:vertical}.answer-panel pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:320px;overflow:auto;font:inherit;line-height:1.6}.answer-panel p,.answer-panel blockquote{overflow-wrap:anywhere}.answer-panel article{border-top:1px solid var(--c-line);padding:10px 0}.answer-panel blockquote{margin:8px 0;padding:10px;border-left:3px solid var(--c-line);white-space:pre-wrap}.answer-panel details{margin:14px 0}.answer-panel summary{cursor:pointer}.answer-preview,.answer-output{min-width:0}</style>
