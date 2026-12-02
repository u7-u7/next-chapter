<script setup lang="ts">
import {reactive,ref,computed,nextTick,onMounted,onUnmounted,watch} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {careerEvaluationClient} from '@/api/careerEvaluation'
import type {EvaluationContent,EvaluationEvidenceInput,EvaluationMutation,EvaluationObservationContent,EvaluationCase,EvaluationBoundObservation} from '@/types/careerEvaluation'
import {evaluationState,evaluationController,datasetContent,codepoints,metricText,ratioText,evaluationEvidenceLabel,evidenceInput,rebaseEvaluationDraft} from './evaluation'
import {useCareerScope} from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
import EvaluationSourcePicker from './EvaluationSourcePicker.vue'
import EvaluationObservationForm from './EvaluationObservationForm.vue'
import EvaluationReport from './EvaluationReport.vue'
import EvaluationReplayExport from './EvaluationReplayExport.vue'
import EvaluationLivePanel from './EvaluationLivePanel.vue'
const boundObservation = ref<EvaluationBoundObservation|null>(null)
const state=reactive(evaluationState()),draft=ref<EvaluationContent|null>(null),baseline=ref(''),confirmDraft=ref(false),importing=ref(false),importDirty=ref(false),sourceQuotes=ref<Record<string,string>>({})
function resetLocal(){draft.value=null;baseline.value='';confirmDraft.value=false;importing.value=false;importDirty.value=false;sourceQuotes.value={};boundObservation.value=null}
const {guard:scope,changed,reload}=useCareerScope(()=>{control.clear();resetLocal()})
const control=evaluationController(state,careerEvaluationClient(scope),()=>scope.ensureCurrent(),resetLocal)
const liveBlocking=ref(false)
const manualLocked=computed(()=>changed.value||state.locked||state.busy||state.loading||!!state.pending)
const locked=computed(()=>manualLocked.value||liveBlocking.value)
const conflictPanel=ref<HTMLElement|null>(null), draftHeading=ref<HTMLElement|null>(null)
const reconciliation=computed(()=>state.conflict&&state.dataset&&state.fresh&&draft.value
 ? rebaseEvaluationDraft(state.dataset,draft.value,state.fresh):null)
watch(()=>state.conflict,active=>{if(active)conflictPanel.value?.focus()},{flush:'post'})
watch(draft,()=>{confirmDraft.value=false},{deep:true,flush:'sync'})
const dirty=computed(()=>liveBlocking.value||state.busy||!!state.pending||!!state.receiptHint||importDirty.value||!!draft.value&&JSON.stringify(draft.value)!==baseline.value)
function leave(){return !dirty.value||!state.busy&&!liveBlocking.value&&window.confirm('有未保存的标注 / 人工观测或未知请求恢复键。离开会丢失本地内容与恢复键，仍继续？')}
onBeforeRouteLeave(leave)
const unload=(e:BeforeUnloadEvent)=>{if(dirty.value){e.preventDefault();e.returnValue=''}}
onMounted(()=>{control.list();window.addEventListener('beforeunload',unload)})
onUnmounted(()=>{control.clear();resetLocal();window.removeEventListener('beforeunload',unload)})
async function select(id:string,revision?:number){if(!leave())return;resetLocal();await control.select(id,revision)}
function edit(create=false){if(locked.value||!leave()||state.historical&&!create)return;resetLocal();if(create){state.dataset=null;state.observation=null;state.comparison=null;state.historical=false;draft.value={title:'',evidence:[],cases:[]}}else if(state.dataset)draft.value=datasetContent(state.dataset);baseline.value=JSON.stringify(draft.value)}
function close(){if(leave())resetLocal()}
function addEvidence(e:EvaluationEvidenceInput,preview:string){if(!draft.value||locked.value||draft.value.evidence.length>=100)return;if(state.dataset&&!state.dataset.evidence.length){state.error='无来源的手工数据集不能改成关联来源；请明确新建关联数据集。';return}draft.value.evidence.push(evidenceInput(e));sourceQuotes.value[e.id]=preview;confirmDraft.value=false}
function removeEvidence(id:string){if(!draft.value)return;if(draft.value.cases.some(c=>c.relevant_evidence_ids.includes(id))){state.error='先明确移除案例中的相关标注，才能移除目录单元。';return}draft.value.evidence=draft.value.evidence.filter(e=>e.id!==id);confirmDraft.value=false}
function addCase(){draft.value?.cases.push({id:crypto.randomUUID(),question:'',annotation_state:'unlabeled',relevant_evidence_ids:[],reference_answer:''});confirmDraft.value=false}
function annotate(c:EvaluationCase,event:Event){const checked=(event.target as HTMLInputElement).checked;if(!checked&&(c.relevant_evidence_ids.length||c.reference_answer)&&!window.confirm('取消人工确认将清除此案例的本地golden与参考答案，继续？')){(event.target as HTMLInputElement).checked=true;return}c.annotation_state=checked?'human_confirmed':'unlabeled';if(!checked){c.relevant_evidence_ids=[];c.reference_answer=''}confirmDraft.value=false}
function relevance(c:EvaluationCase,id:string,event:Event){if((event.target as HTMLInputElement).checked)c.relevant_evidence_ids.push(id);else c.relevant_evidence_ids=c.relevant_evidence_ids.filter(v=>v!==id);confirmDraft.value=false}
function request(method:EvaluationMutation['method'],action:EvaluationMutation['action'],body:Record<string,unknown>,observationId?:string):EvaluationMutation{return {method,id:state.dataset?.id??'',action,...(observationId?{observationId}:{}),body:{...body,idempotency_key:crypto.randomUUID()}}}
async function save(){if(!draft.value||locked.value||state.conflict||!confirmDraft.value||!draft.value.cases.length||state.historical&&!!state.dataset)return;await control.write(request(state.dataset?'put':'post','',{...draft.value,explicit_confirm:true,...(state.dataset?{expected_revision:state.dataset.revision}:{})}));if(!state.pending&&!state.error)resetLocal()}
function startImport(){if(!state.dataset||locked.value||!leave())return;resetLocal();importing.value=true}
function startBoundObservation(bound:EvaluationBoundObservation){
 if(!state.dataset||locked.value||!!state.receiptHint||bound.datasetId!==state.dataset.id||
    bound.content.dataset_revision!==state.dataset.revision||!leave())return
 resetLocal()
 boundObservation.value=bound
 importing.value=true
}

async function importObservation(value:EvaluationObservationContent){if(!state.dataset||locked.value)return;await control.write(request('post','/observations',{...value,...(boundObservation.value ? {retrieval_ref:boundObservation.value.ref} : {}),explicit_confirm:true}));if(!state.pending&&!state.error)resetLocal()}
async function recover(){await control.write();if(!state.pending&&!state.error)resetLocal()}
async function remove(observationId?:string){if(!state.dataset||locked.value||!observationId&&state.historical)return;const notice=observationId?'删除此不可变人工观测与报告？数据集历史来源依赖不会因此解除。':'删除数据集的全部修订、人工观测与报告？';if(!window.confirm(notice+'不可撤销，不代表擦除备份、WAL 或下载副本。'))return;await control.write(request('delete',observationId?'/observations':'',observationId?{}:{expected_revision:state.dataset.revision},observationId));if(!state.pending&&!state.error)resetLocal()}
function rebase(){
 const merged=reconciliation.value?.content
 if(!merged||locked.value||!window.confirm('载入双方不冲突的人工标注？请重新核对目录和案例后单独保存。'))return
 if(!control.acceptFresh()||!state.dataset)return
 baseline.value=JSON.stringify(datasetContent(state.dataset))
 draft.value=merged
 confirmDraft.value=false
 state.message='已载入合并后的草稿。请重新核对人工标注后再保存。'
 void nextTick(()=>draftHeading.value?.focus())
}
function acknowledge(){if(!state.locked&&window.confirm('只读历史不能证明旧请求未执行。你已核对最新数据集/报告，明确结束未知请求核对并允许后续独立写入？不自动重发。'))control.acknowledgeLostReceipt()}
</script>
<template><section class="evaluation-workspace"><h1>私有评测中心</h1><p class="boundary">人工标注与人工观测导入不会执行检索，原提供方标签仍是用户自报、未核实。下方“同语料检索实测”须独立完整披露并确认，检索记录排名。回答需单独确认，引用是否支持回答由你审阅。</p><CareerScopeNotice v-if="changed" @reload="reload" /><p v-if="state.error" class="career-error" role="alert">{{ state.error }}</p><p v-if="state.message" role="status">{{ state.message }}</p><section v-if="state.locked"><p>私人正文、报告与来源缓存已清除。重新核对不会写入。</p><button :disabled="state.loading" @click="control.list(0,true)">只读重新核对访问</button></section><section v-if="state.receiptHint"><p>原请求结果未知；失权后只留 opaque 标识，无私人请求正文。不能重构原请求，只读结果也不能证明原操作未执行。</p><button :disabled="state.locked||state.busy" @click="acknowledge">我已核对，明确结束未知请求核对</button></section><section v-if="state.pending"><p>保留原请求与原幂等键；不会采用当前表单内容重新导入。</p><button :disabled="state.locked||state.busy||changed" @click="recover">显式恢复原请求</button></section>
<section v-if="state.conflict" ref="conflictPanel" aria-label="核对并发标注" tabindex="-1">
 <button :disabled="locked" @click="control.latestConflict()">只读核对最新数据集</button>
 <section v-if="state.fresh">
  <p>最新修订 {{ state.fresh.revision }} · {{ state.fresh.title }}</p>
  <ul v-if="reconciliation?.conflicts.length" role="status"><li v-for="(message,index) in reconciliation.conflicts" :key="index">{{ message }}</li></ul>
  <details><summary>查看最新目录与案例，以便对比本地草稿</summary><pre>{{ JSON.stringify(datasetContent(state.fresh),null,2) }}</pre></details>
  <button v-if="reconciliation?.content" :disabled="locked" @click="rebase">载入双方不冲突的标注</button>
  <button :disabled="locked" @click="select(state.fresh!.id)">{{ draft?'放弃草稿并读取最新数据集':'重新读取最新数据集' }}</button>
 </section>
</section>
<nav class="actions"><button :disabled="locked" @click="control.list(state.offset)">刷新私有数据集</button><button :disabled="locked||!!state.receiptHint" @click="edit(true)">新建人工标注数据集</button></nav><p v-if="state.loading" role="status">读取中…</p><p v-if="!state.loading&&!state.rows.length&&!state.locked">暂无可显示数据集；不会填入示例评测结果。</p><ul><li v-for="row in state.rows" :key="row.id"><button :disabled="locked" @click="select(row.id)">{{ row.title }} · 修订 {{ row.revision }}</button> {{ row.case_count }} 案例 / {{ row.evidence_count }} 目录单元</li></ul><nav class="actions"><button :disabled="locked||state.offset===0" @click="control.list(Math.max(0,state.offset-20))">上一页</button><span>共 {{ state.total }} 个</span><button :disabled="locked||state.offset+state.rows.length>=state.total" @click="control.list(state.offset+20)">下一页</button></nav>
<form v-if="draft&&!state.locked&&!changed" @submit.prevent="save"><h2 ref="draftHeading" tabindex="-1">{{ state.dataset?'保存新数据集修订':'新建数据集' }}</h2><fieldset :disabled="locked||!!state.receiptHint"><label>名称<input v-model="draft.title" required @input="confirmDraft=false"></label><h3>来源目录：相关与无关候选都应保留</h3><p>证据 ID 及其来源版本一旦保存不可改绑，退休 ID 不可重用。文档使用码点范围，记忆使用整条已确认表述；每个单元分别计数，不是文档、记忆或语义召回率。</p><ul><li v-for="evidence in draft.evidence" :key="evidence.id">{{ evidence.id }} · {{ evaluationEvidenceLabel(evidence) }}<p>{{ sourceQuotes[evidence.id]??state.dataset?.evidence.find(e=>e.id===evidence.id)?.quote??'原文预览未载入' }}</p><button type="button" @click="removeEvidence(evidence.id)">移除此修订单元（历史依赖保留）</button></li></ul><EvaluationSourcePicker v-if="!state.dataset||state.dataset.evidence.length" :scope="scope" :disabled="locked||draft.evidence.length>=100" @choose="addEvidence" @private-gone="control.privateLost()" /><p v-else>当前无来源手工数据集不能转为关联来源；请新建。</p><h3>人工问题与 golden 标注</h3><article v-for="(c,index) in draft.cases" :key="c.id"><h4>案例 {{ index+1 }} · {{ c.id }}</h4><label>问题<textarea v-model="c.question" required @input="confirmDraft=false"></textarea></label><p>{{ codepoints(c.question) }}/2000 码点</p><label><input type="checkbox" :checked="c.annotation_state==='human_confirmed'" @change="annotate(c,$event)">我已人工核对这个案例的相关证据集合（允许确认空集合）</label><fieldset :disabled="c.annotation_state!=='human_confirmed'"><legend>golden：选择相关目录单元</legend><label v-for="e in draft.evidence" :key="e.id"><input type="checkbox" :checked="c.relevant_evidence_ids.includes(e.id)" @change="relevance(c,e.id,$event)">{{ e.id }} · {{ sourceQuotes[e.id]??state.dataset?.evidence.find(item=>item.id===e.id)?.quote??'原文预览未载入' }} · {{ evaluationEvidenceLabel(e) }}</label><label>人工参考答案（可为空，不代表认证真值）<textarea v-model="c.reference_answer" @input="confirmDraft=false"></textarea></label></fieldset><p>{{ c.annotation_state==='unlabeled'?'未标注，不参与检索宏平均':c.relevant_evidence_ids.length?'已人工确认相关目录集合':'已人工确认本目录无相关证据；不是证明问题普遍无答案' }}</p><button type="button" @click="draft.cases.splice(index,1);confirmDraft=false">移除此修订案例</button></article><button type="button" :disabled="draft.cases.length>=50" @click="addCase">添加空白案例</button><label><input v-model="confirmDraft" type="checkbox">我明确保存全部目录、案例与人工标注；没有将 AI 输出冒充人工确认<span v-if="state.dataset?.source_state.changed">，并已核对来源当前变化</span></label><button type="submit" :disabled="!confirmDraft||!draft.cases.length||state.conflict||state.historical&&!!state.dataset">保存私有数据集修订</button></fieldset><button type="button" :disabled="state.busy" @click="close">关闭草稿（不保存）</button></form>
<EvaluationLivePanel :dataset="draft||importing?null:state.dataset" :scope="scope" :disabled="manualLocked||!!state.receiptHint||!!draft||importing" :scope-changed="changed" :access-lost="state.locked" @blocking="liveBlocking=$event" @private-gone="control.privateLost()" @revision="select($event.id,$event.revision)" @bound-observation="startBoundObservation" />
<section v-if="state.dataset&&!draft&&!state.locked&&!changed"><h2>{{ state.dataset.title }} · 固定修订 {{ state.dataset.revision }}</h2><p v-if="state.historical">历史 / 原请求回执只读；可基于该明确固定修订导入人工观测，不把它当最新数据集。</p><p v-if="state.dataset.source_state.changed" role="alert">来源当前已变化，旧版本和原文不会被静默重绑。</p><nav class="actions"><button :disabled="locked" @click="select(state.dataset!.id)">显式读取最新版本</button><button :disabled="locked||state.historical||!!state.receiptHint" @click="edit()">编辑为新修订</button><button :disabled="locked" @click="control.history()">读取修订历史</button><button :disabled="locked" @click="control.observations()">读取人工观测报告</button><button :disabled="locked||!!state.receiptHint" @click="startImport">人工导入此修订观测</button><button :disabled="locked||state.historical||!!state.receiptHint" @click="remove()">删除数据集和全部报告</button></nav><details><summary>固定目录与案例原文</summary><article v-for="e in state.dataset.evidence" :key="e.id"><h4>{{ e.id }} · {{ evaluationEvidenceLabel(e) }}</h4><p>{{ e.quote }}</p><p v-if="e.source_kind==='memory'">固定记忆修订 {{ e.memory_basis.revision }} · 正文 SHA-256 {{ e.memory_basis.content_sha256 }} · 引用 SHA-256 {{ e.quote_sha256 }}。整条用户确认表述由服务器重建，不是原始文件或已核实事实；定位不等于支持论断。</p><p v-else>文档原文位置由服务器重建，定位不等于支持论断。</p></article><article v-for="c in state.dataset.cases" :key="c.id"><h4>{{ c.question }}</h4><p>{{ c.annotation_state==='unlabeled'?'未标注':'人工确认' }} · golden {{ c.relevant_evidence_ids.join('、')||'空集合' }}</p><p>参考答案：{{ c.reference_answer||'未提供' }}</p></article></details>
<ul><li v-for="r in state.history" :key="r.revision"><button :disabled="locked" @click="select(state.dataset!.id,r.revision)">修订 {{ r.revision }}</button> {{ r.created_at }}</li></ul><nav v-if="state.historyTotal" class="actions"><button :disabled="locked||state.historyOffset===0" @click="control.history(Math.max(0,state.historyOffset-20))">历史上一页</button><span>共 {{ state.historyTotal }} 修订</span><button :disabled="locked||state.historyOffset+state.history.length>=state.historyTotal" @click="control.history(state.historyOffset+20)">历史下一页</button></nav>
<EvaluationObservationForm v-if="importing" :key="`${state.dataset.id}:${state.dataset.revision}`" :dataset="state.dataset" :bound="boundObservation" :scope="scope" @private-gone="control.privateLost()" :disabled="locked||!!state.receiptHint" @submit="importObservation" @dirty="importDirty=$event" /><button v-if="importing" :disabled="state.busy" @click="close">关闭观测草稿（不导入）</button>
<ul><li v-for="observation in state.observations" :key="observation.id">{{ observation.provider_label||'未提供标签' }}（用户自报） · r{{ observation.dataset_revision }} / k{{ observation.k }}<button :disabled="locked" @click="control.observation(observation.id)">读取报告</button><button :disabled="locked||!state.observation" @click="control.observation(observation.id,true)">只读对比同基准报告</button><button :disabled="locked||!!state.receiptHint" @click="remove(observation.id)">删除该观测</button></li></ul><nav v-if="state.observationTotal" class="actions"><button :disabled="locked||state.observationOffset===0" @click="control.observations(Math.max(0,state.observationOffset-20))">报告上一页</button><span>共 {{ state.observationTotal }} 报告</span><button :disabled="locked||state.observationOffset+state.observations.length>=state.observationTotal" @click="control.observations(state.observationOffset+20)">报告下一页</button></nav><template v-if="state.observation"><EvaluationReport :value="state.observation" />
<EvaluationReplayExport :key="state.observation.id" :record="state.observation" :scope="scope"
  :disabled="locked" @private-gone="control.privateLost()" /></template><section v-if="state.comparison&&state.observation"><h3>{{ state.observation.retrieval?'同一实测批次的引用审阅对比':'同数据修订 / k / 算法的人工观测对比' }}</h3><p>只比较所记录的观测，不证明两个实际系统的因果优劣。宏平均分母必须同时查看。</p><p>报告 A：{{ state.observation.report.macro.eligible_cases }} 有效案例，P {{ metricText(state.observation.report.macro.precision_at_k) }}；报告 B：{{ state.comparison.report.macro.eligible_cases }} 有效案例，P {{ metricText(state.comparison.report.macro.precision_at_k) }}。</p><p v-if="state.observation.retrieval&&state.comparison.retrieval">报告 A 引用支持 {{ ratioText(state.observation.report.pooled_citations.support_precision) }} · 审阅覆盖 {{ ratioText(state.observation.report.pooled_citations.judgment_coverage) }}。报告 B 引用支持 {{ ratioText(state.comparison.report.pooled_citations.support_precision) }} · 审阅覆盖 {{ ratioText(state.comparison.report.pooled_citations.judgment_coverage) }}。</p>
<EvaluationReplayExport v-if="state.observation.retrieval && state.comparison.retrieval"
  :key="`paired:${state.observation.id}:${state.comparison.id}`" :record="state.observation"
  :comparison="state.comparison" :scope="scope" :disabled="locked" @private-gone="control.privateLost()" />
<EvaluationReport :value="state.comparison" />
<EvaluationReplayExport :key="state.comparison.id" :record="state.comparison" :scope="scope"
  :disabled="locked" @private-gone="control.privateLost()" /></section></section>
</section></template>
<style scoped>
.evaluation-workspace{display:grid;grid-template-columns:minmax(0,1fr);gap:var(--app-space-4);color:var(--c-text)}
.actions{display:flex;flex-wrap:wrap;gap:var(--app-space-3);align-items:center}
fieldset,article,.boundary{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);margin-block:var(--app-space-3);min-width:0}
label{display:block;margin-block:var(--app-space-3)}
input:not([type=checkbox]),textarea,select{display:block;max-width:100%;width:100%;box-sizing:border-box;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2)}
p,li{overflow-wrap:anywhere}pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:24em;overflow:auto}textarea{min-height:5em}button:disabled{cursor:not-allowed;opacity:.6}
</style>
