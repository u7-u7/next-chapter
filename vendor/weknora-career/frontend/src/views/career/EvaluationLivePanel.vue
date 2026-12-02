<script setup lang="ts">
import {computed,onMounted,onUnmounted,reactive,ref,watch} from 'vue'
import type {EvaluationDataset,EvaluationMemoryEvidence,EvaluationBoundObservation} from '../../types/careerEvaluation'
import type {ProjectionPurpose,ProjectionView} from '../../types/careerMemoryProjection'
import {projectionPurposeLabels} from '../../types/careerMemoryProjection'
import type {EvaluationRun,EvaluationRankedHit} from '../../types/careerEvaluationRun'
import type {CareerScopeGuard} from './scope'
import {careerEvaluationRunClient} from '../../api/careerEvaluationRun'
import {evaluationRunState,evaluationRunController,evaluationRunDatasetIssue,evaluationRunCorpus,evaluationRunGrantChoices,evaluationRunStatusLabels,evaluationRunCaseLabels,evaluationDisclosureJSON,evaluationObservationFromRun} from './evaluationRun'
import {metricText} from './evaluation'
import EvaluationReplayExport from './EvaluationReplayExport.vue'
import EvaluationAnswerInputPreview from './EvaluationAnswerInputPreview.vue'
const props=defineProps<{dataset:EvaluationDataset|null;scope:CareerScopeGuard;disabled:boolean;scopeChanged:boolean;accessLost:boolean}>()
const emit=defineEmits<{blocking:[boolean];privateGone:[];revision:[{id:string;revision:number}];boundObservation:[EvaluationBoundObservation]}>()
const state=reactive(evaluationRunState()),purpose=ref<ProjectionPurpose>('interview_practice'),k=ref(1),selected=ref<Record<string,string>>({}),finishChoice=ref(false),now=ref(Date.now())
const control=evaluationRunController(state,props.scope,careerEvaluationRunClient(props.scope),()=>emit('privateGone'))
const corpus=computed(()=>state.dataset?evaluationRunCorpus(state.dataset):[]),issueMessage=computed(()=>state.dataset?evaluationRunDatasetIssue(state.dataset):'请选择一个已保存的数据集修订。')
const choices=computed(()=>state.dataset?evaluationRunGrantChoices(state.dataset,state.grants,purpose.value,state.capabilities?.destination??'',now.value):{})
const nativeLabels={pending:'尚未完成',succeeded:'已完成',failed:'失败'}
const pendingID=computed(()=>state.pending?.runID??state.receiptHint?.runID??state.pendingCancel)
const cannotChange=computed(()=>props.disabled||props.scopeChanged||props.accessLost||state.locked||state.loading||state.busy||!!pendingID.value)
const canIssue=computed(()=>!cannotChange.value&&!issueMessage.value&&state.capabilities?.available&&Number.isInteger(k.value)&&k.value>=1&&k.value<=corpus.value.length&&corpus.value.every(e=>choices.value[e.memory_ref.memory_id]?.some(g=>g.id===selected.value[e.memory_ref.memory_id])))
const exactResultDataset=computed(()=>!!state.result&&state.dataset?.id===state.result.dataset_id&&state.dataset.revision===state.result.dataset_revision)
const answerReviewChoices=computed(()=>{
 const dataset=state.dataset,run=state.result
 if(!dataset||!run||!exactResultDataset.value)return []
 return (['native','openviking'] as const).flatMap(arm=>{
  const draft=evaluationObservationFromRun(dataset,run,arm)
  return draft?[draft]:[]
 })
})
let adoptingPreview=false
async function restore(id:string){await control.inspect(id,true);const value=state.preview;if(!value)return;adoptingPreview=true;try{purpose.value=value.disclosure.purpose;k.value=value.disclosure.k;selected.value=Object.fromEntries(value.disclosure.manifest.map(m=>[m.memory_id,m.projection_id]))}finally{adoptingPreview=false}}
function clearDraft(){selected.value={};k.value=1;finishChoice.value=false}
function quoteFor(v:EvaluationRun,evidenceID:string):EvaluationMemoryEvidence|undefined{if(state.dataset?.id!==v.dataset_id||state.dataset.revision!==v.dataset_revision)return;return state.dataset.evidence.flatMap(e=>e.source_kind==='memory'?[e]:[]).find(e=>e.id===evidenceID&&v.disclosure.manifest.some(m=>m.evidence_id===e.id&&m.memory_id===e.memory_ref.memory_id&&m.revision===e.memory_ref.revision&&m.content_sha256===e.memory_basis.content_sha256))}
function readyChoice(memoryID:string,grant:ProjectionView){return choices.value[memoryID]?.some(v=>v.id===grant.id)??false}
function resultHits(v:EvaluationRun,caseID:string,arm:'native'|'openviking'):EvaluationRankedHit[]|null{if(arm==='native')return v.native_status==='succeeded'?v.native?.cases.find(c=>c.case_id===caseID)?.hits??null:null;const c=v.cases.find(c=>c.case_id===caseID);return c?.status==='succeeded'?c.hits:null}
function elapsed(v:number|null|undefined){return typeof v==='number'?`${v.toFixed(3)} ms`:'未完成 / 无实测值'}
async function preview(){if(canIssue.value)await control.issue(purpose.value,k.value,{...selected.value})}
function showRevision(run:EvaluationRun){if(!state.busy&&!pendingID.value)emit('revision',{id:run.dataset_id,revision:run.dataset_revision})}
watch([purpose,k,selected],()=>{if(!adoptingPreview)control.invalidatePreview()},{deep:true,flush:'sync'})
watch(()=>props.dataset,()=>{clearDraft();if(props.scopeChanged||props.accessLost)control.privateLost();else void control.bind(props.dataset)},{immediate:true,deep:false,flush:'sync'})
watch(()=>props.disabled,value=>{if(value)control.invalidatePreview()},{flush:'sync'})
watch(()=>props.scopeChanged,value=>{if(value){clearDraft();control.privateLost()}},{flush:'sync'})
watch(()=>props.accessLost,value=>{if(value){clearDraft();control.privateLost()}},{flush:'sync'})
watch(()=>state.pending?.runID??state.receiptHint?.runID??state.pendingCancel,()=>{finishChoice.value=false},{flush:'sync'})
watch(()=>state.busy||!!state.pending||!!state.receiptHint||!!state.pendingCancel,value=>emit('blocking',value),{flush:'sync'})
let clock:ReturnType<typeof setInterval>|undefined
onMounted(()=>{clock=setInterval(()=>{now.value=Date.now();control.expire(now.value)},1000)})
onUnmounted(()=>{if(clock)clearInterval(clock);control.clear();emit('blocking',false)})
</script>
<template>
<section class="live-evaluation" aria-label="同语料检索实测">
 <h2>同语料 Native / OpenViking 检索实测</h2>
 <p>两边使用同一批完整记忆、全部案例问题、K 和用途。Native 在本地建立独立 BM25 索引；OpenViking 只接收准确问题与已授权投影引用，不发送简历/JD，也不生成答案或进入模型上下文。不会自动创建投影、标注相关性或启动检索。</p>
 <p>未人工标注的案例可查看真实排名和耗时，质量指标仍为 null。两边算法不同；OpenViking 的 embedding 身份来自部署声明，不能据此声称同模型实验或因果优劣。</p>
 <p v-if="state.error" role="alert">{{ state.error }}</p><p v-if="state.message" role="status">{{ state.message }}</p>
 <p v-if="state.locked||scopeChanged||accessLost">私人来源或访问已不可用；正文和预览已清除。已开始的发送不能撤回，恢复身份后须从服务器只读核对。</p>
 <section v-if="pendingID" aria-label="实测收据恢复">
  <p>原批次 {{ pendingID }} 的确认或取消仍待核对；不会采用当前表单或建立新批次重试。</p>
  <button type="button" :disabled="state.busy||state.loading||state.locked||scopeChanged||accessLost||disabled" @click="control.inspect(pendingID)">只读核对原批次（不发送）</button>
  <button v-if="state.pending" type="button" :disabled="state.busy||state.loading||state.locked||scopeChanged||accessLost||disabled" @click="control.confirm(true)">显式恢复原确认收据（同一批次与键）</button>
  <button v-if="state.pendingCancel" type="button" :disabled="state.busy||state.loading||state.locked||scopeChanged||accessLost||disabled" @click="control.cancel()">显式恢复同一批次取消</button>
  <label><input v-model="finishChoice" type="checkbox" :disabled="state.busy">我已了解原操作可能发生，明确结束本地收据恢复，不声明服务端未执行。</label><button type="button" :disabled="state.busy||!finishChoice" @click="control.acknowledge(finishChoice)">结束本地收据恢复（不改服务端）</button>
 </section>
 <template v-if="state.dataset&&!state.locked&&!scopeChanged&&!accessLost">
  <p v-if="state.dataset.source_state.changed" role="alert">历史来源有变化，服务器会重核本次完整目录和用途/投影；历史状态不等于本次授权。</p><p>当前固定数据集：{{ state.dataset.title }} · 修订 {{ state.dataset.revision }}。目录 {{ state.dataset.evidence.length }} 条，问题 {{ state.dataset.cases.length }} 个；不会从其他 owner 或普通文档索引补充语料。</p>
  <button type="button" :disabled="state.busy||state.loading||disabled" @click="control.refresh()">只读刷新实测能力、投影与运行历史</button><p v-if="state.loading" role="status">读取当前能力、投影与历史…</p>
  <p v-if="issueMessage" role="alert">{{ issueMessage }}</p>
  <p v-if="!state.capabilities?.available">当前部署或依赖尚不满足实测条件：{{ state.capabilities?.reason||'尚未取得可用能力' }}。已有运行仍可只读核对，不自动运行替代实现。</p>
  <form v-if="!issueMessage&&state.capabilities?.available" @submit.prevent="preview"><fieldset :disabled="cannotChange"><legend>整批准确输入</legend>
   <label>共同用途<select v-model="purpose"><option v-for="(name,value) in projectionPurposeLabels" :key="value" :value="value">{{ name }}</option></select></label>
   <label>K（不超过共同记忆数）<select v-model="k"><option v-for="n in corpus.length" :key="n" :value="n">{{ n }}</option></select></label>
   <p>Native {{ state.capabilities.native_algorithm }} / {{ state.capabilities.native_engine_version }}；OV 接收地址 {{ state.capabilities.destination }}。</p>
   <article v-for="e in corpus" :key="e.id"><p>证据 {{ e.id }} · 记忆 {{ e.memory_ref.memory_id }} · 修订 {{ e.memory_ref.revision }}</p><pre>{{ e.quote }}</pre><p>正文 SHA-256 {{ e.memory_basis.content_sha256 }}</p>
    <label>手选此记忆当前就绪的同用途投影<select v-model="selected[e.memory_ref.memory_id]"><option :value="undefined">请选择</option><option v-for="grant in choices[e.memory_ref.memory_id]??[]" :key="grant.id" :value="grant.id">{{ grant.id }} · 至 {{ grant.use_until }}</option></select></label>
    <p v-if="!choices[e.memory_ref.memory_id]?.length">已读取的投影中没有本修订可用记录。请翻页读取，或先去记忆中心独立授权并等待就绪；不会缩减共同语料。</p>
    <p v-if="selected[e.memory_ref.memory_id]&&!state.grants.some(g=>g.id===selected[e.memory_ref.memory_id]&&readyChoice(e.memory_ref.memory_id,g))">先前选择当前不可用，请重新核对。</p>
   </article>
   <nav><button type="button" :disabled="state.grantOffset===0" @click="control.refresh(Math.max(0,state.grantOffset-20))">投影上一页</button><span>当前第 {{ Math.floor(state.grantOffset/20)+1 }} 页，共 {{ state.grantTotal }} 代记录；仅手动读取分页</span><button type="button" :disabled="state.grantOffset+state.grantPage.length>=state.grantTotal" @click="control.refresh(state.grantOffset+20)">投影下一页</button></nav>
   <details><summary>全部 {{ state.dataset.cases.length }} 条准确问题（每条执行一次 OV 查询）</summary><ol><li v-for="c in state.dataset.cases" :key="c.id"><p>{{ c.id }} · {{ c.annotation_state==='unlabeled'?'未标注':'人工标注' }}</p><pre>{{ c.question }}</pre></li></ol></details>
   <p>每条记忆的 Native 用途许可与独立投影都须在期限内，服务端会逐项重核。这里只选择已有授权，不延长期限，也不代替下一步查询同意。</p>
   <button type="submit" :disabled="!canIssue">读取完整整批披露（不执行检索）</button>
  </fieldset></form>
  <article v-if="state.preview" aria-label="整批检索准确披露"><h3>整批最终披露</h3>
   <p>批次 {{ state.preview.id }} · 固定修订 {{ state.preview.dataset_revision }} · 用途 {{ projectionPurposeLabels[state.preview.disclosure.purpose] }} · K={{ state.preview.disclosure.k }}</p>
   <p>Native {{ state.preview.disclosure.native_algorithm }} / {{ state.preview.disclosure.native_engine_version }}；OV 接收地址 {{ state.preview.disclosure.destination }}。最多 {{ state.preview.disclosure.cases.length }} 次 OV 查询；可能调用 embedding 并占用个人请求额度，费用以实际配置为准。</p>
   <p>本预览有效至 {{ state.preview.expires_at }}。执行期限还将裁到全部用途与投影最早到期时间。引用只限定检索范围，不证明记忆陈述为事实。</p>
   <ul><li v-for="m in state.preview.disclosure.manifest" :key="m.evidence_id"><p>证据 {{ m.evidence_id }} · 记忆 {{ m.memory_id }} · 修订 {{ m.revision }} · 投影 {{ m.projection_id }}</p><pre>{{ quoteFor(state.preview,m.evidence_id)?.quote??'固定正文不匹配，不能用当前草稿替代' }}</pre><p>正文 SHA-256 {{ m.content_sha256 }} · Native 许可至 {{ m.native_use_until }} · OV 投影至 {{ m.use_until }}</p></li></ul>
   <ol><li v-for="c in state.preview.disclosure.cases" :key="c.case_id"><p>案例 {{ c.case_id }}</p><pre>{{ c.query }}</pre><details><summary>本条实际外发请求（凭据由服务端管理，不在披露中）</summary><pre>{{ JSON.stringify(c.request,null,2) }}</pre></details></li></ol>
   <details><summary>完整最终协议与请求内容</summary><pre>{{ evaluationDisclosureJSON(state.preview.disclosure) }}</pre></details><p>披露 SHA-256 {{ state.preview.payload_digest }}；接收部署摘要 {{ state.preview.disclosure.recipient_digest }}。</p>
   <label><input v-model="state.approved" type="checkbox" :disabled="cannotChange">我已核对全部准确问题、共同记忆范围、用途、接收地址、期限和查询次数上限，明确同意这一次整批本地检索及 OV 查询发送。</label>
   <button type="button" :disabled="cannotChange||!state.approved" @click="control.confirm()">明确确认并执行此整批实测</button><button type="button" :disabled="state.busy" @click="control.invalidatePreview()">关闭预览（不确认）</button>
  </article>
  <article v-if="state.result" aria-label="真实检索运行结果"><h3>服务器实测结果</h3>
   <p>批次 {{ state.result.id }} · 固定修订 {{ state.result.dataset_revision }} · {{ evaluationRunStatusLabels[state.result.status] }} · {{ state.result.safe_code }}</p><p>创建 {{ state.result.created_at }} · 最近状态 {{ state.result.updated_at }} · 执行截止 {{ state.result.deadline_at??'尚未确认' }}</p>
   <p>这是一次固定批次的历史事实，不是后续模型或新查询的授权；预览到期不会重跑历史结果。取消只能阻止后续执行，已发送的查询不能撤回。</p>
   <p v-if="!exactResultDataset">当前数据集修订不同，不能拿当前正文替代该运行语料。</p><button v-if="!exactResultDataset" type="button" :disabled="state.busy||!!pendingID" @click="showRevision(state.result)">读取此运行的固定数据集修订</button>
   <p>两臂原始分数独立，不归一化或当作质量分；失败、未知、未运行不算空结果成功。本次实测记录检索排名。配对回答与人工引用审阅使用下方独立入口。</p>
   <p>Native 状态 {{ nativeLabels[state.result.native_status] }} · 实际建索引耗时 {{ elapsed(state.result.native?.index_build_ms) }}（单列，不藏入逐查询耗时）</p>
   <article v-for="c in state.result.disclosure.cases" :key="c.case_id"><h4>案例 {{ c.case_id }}</h4><pre>{{ c.query }}</pre><div class="arm-grid"><section><h5>Native BM25</h5><p>查询耗时 {{ elapsed(state.result.native?.cases.find(v=>v.case_id===c.case_id)?.query_elapsed_ms) }}</p><p v-if="resultHits(state.result,c.case_id,'native')===null">该臂未取得成功结果，不视为空命中。</p><p v-else-if="!resultHits(state.result,c.case_id,'native')?.length">已完成，实际返回空排名。</p><ol v-else><li v-for="hit in resultHits(state.result,c.case_id,'native')??[]" :key="hit.evidence_id"><p>证据 {{ hit.evidence_id }} · 原始分数 {{ hit.score }}</p><pre>{{ quoteFor(state.result,hit.evidence_id)?.quote??'请读取对应固定修订以查看正文' }}</pre></li></ol></section><section><h5>OpenViking</h5><p>{{ evaluationRunCaseLabels[state.result.cases.find(v=>v.case_id===c.case_id)!.status] }} · {{ state.result.cases.find(v=>v.case_id===c.case_id)?.safe_code }}</p><p>本次尝试耗时 {{ elapsed(state.result.cases.find(v=>v.case_id===c.case_id)?.query_elapsed_ms) }}；发送{{ state.result.cases.find(v=>v.case_id===c.case_id)?.delivery_may_have_occurred?'可能已经发生':'尚未记录消费，不能据此证明未发生' }}</p><p v-if="resultHits(state.result,c.case_id,'openviking')===null">尚无成功排名；未知案例不会自动重发。</p><p v-else-if="!resultHits(state.result,c.case_id,'openviking')?.length">已完成，实际返回空排名。</p><ol v-else><li v-for="hit in resultHits(state.result,c.case_id,'openviking')??[]" :key="hit.evidence_id"><p>证据 {{ hit.evidence_id }} · 原始分数 {{ hit.score }}</p><pre>{{ quoteFor(state.result,hit.evidence_id)?.quote??'请读取对应固定修订以查看正文' }}</pre></li></ol></section></div></article>
   <div class="arm-grid"><section v-for="arm in [{name:'Native',value:state.result.native_report},{name:'OpenViking',value:state.result.openviking_report}]" :key="arm.name"><h4>{{ arm.name }} 检索指标</h4><template v-if="arm.value?.metrics"><p>有效人工标注案例 {{ arm.value.metrics.macro.eligible_cases }} / 全案例 {{ arm.value.metrics.total_cases }}；未标注 {{ arm.value.metrics.unlabeled_cases }}；未观测 {{ arm.value.metrics.not_observed_cases }}。</p><p>P@K {{ metricText(arm.value.metrics.macro.precision_at_k) }} · R@K {{ metricText(arm.value.metrics.macro.recall_at_k) }} · MRR@K {{ metricText(arm.value.metrics.macro.mrr_at_k) }}</p></template><p v-else>尚未形成指标；未标注或未完成不能解释为 0 或 100%。</p></section></div>
   <button v-for="review in answerReviewChoices" :key="review.ref.arm" type="button"
     :disabled="cannotChange" @click="emit('boundObservation',review)">
     基于 {{ review.ref.arm==='native'?'Native':'OpenViking' }} 排名审阅回答
   </button>
   <EvaluationAnswerInputPreview :key="'answer-inputs-'+state.result.id" :run="state.result" :scope="scope"
     :disabled="cannotChange" @private-gone="control.privateLost()" />
   <EvaluationReplayExport :key="state.result.id" :record="state.result" :scope="scope"
     :disabled="state.busy||state.loading||disabled||scopeChanged||accessLost" @private-gone="control.privateLost()" />
   <button type="button" :disabled="state.busy||state.loading||disabled" @click="control.inspect(state.result.id)">只读刷新此批次状态（不补发）</button><button v-if="['awaiting_consent','queued','running'].includes(state.result.status)" type="button" :disabled="state.busy||state.loading||disabled" @click="control.cancel(state.result.id)">取消此批次后续执行（不能撤回已发送查询）</button>
  </article>
  <h3>真实运行历史</h3><p>只读历史不会启动 worker、再次确认或重发未知案例。人工观测报告仍在原区域，不能冒充这里的执行记录。</p><p v-if="!state.loading&&!state.history.length">暂无本数据集可读运行。</p>
  <ul><li v-for="run in state.history" :key="run.id"><p>{{ run.id }} · 修订 {{ run.dataset_revision }} · {{ evaluationRunStatusLabels[run.status] }} · {{ run.created_at }}</p><button type="button" :disabled="state.busy||state.loading||disabled" @click="control.inspect(run.id)">只读核对此运行</button><button v-if="run.status==='awaiting_consent'&&run.dataset_revision===state.dataset.revision" type="button" :disabled="cannotChange" @click="restore(run.id)">重新核对此未确认批次的完整预览</button><button v-if="run.dataset_revision!==state.dataset.revision" type="button" :disabled="state.busy||!!pendingID" @click="showRevision(run)">读取对应固定修订</button></li></ul>
  <nav><button type="button" :disabled="state.busy||state.loading||disabled||state.historyOffset===0" @click="control.refresh(state.grantOffset,Math.max(0,state.historyOffset-20))">运行上一页</button><span>共 {{ state.historyTotal }} 次</span><button type="button" :disabled="state.busy||state.loading||disabled||state.historyOffset+state.history.length>=state.historyTotal" @click="control.refresh(state.grantOffset,state.historyOffset+20)">运行下一页</button></nav>
 </template>
 <p v-else-if="!state.locked&&!scopeChanged&&!accessLost">请选择已保存的数据集修订，再核对实测条件。</p>
</section>
</template>
<style scoped>
.live-evaluation{display:grid;gap:var(--app-space-3);border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);min-width:0}
article,fieldset{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-3);min-width:0;margin-block:var(--app-space-3)}
label{display:block;margin-block:var(--app-space-3)}select{display:block;width:100%;max-width:100%;box-sizing:border-box;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2)}
p,li{overflow-wrap:anywhere}pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:24em;overflow:auto}.arm-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,20rem),1fr));gap:var(--app-space-3)}nav{display:flex;flex-wrap:wrap;gap:var(--app-space-2);align-items:center}button:disabled{cursor:not-allowed;opacity:.6}
</style>
