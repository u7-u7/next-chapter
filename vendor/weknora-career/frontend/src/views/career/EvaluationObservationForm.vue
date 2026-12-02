<script setup lang="ts">
import {ref,computed,watch,onUnmounted,reactive} from 'vue'
import type {EvaluationDataset,EvaluationObservationContent,EvaluationCaseObservation,EvaluationBoundObservation} from '@/types/careerEvaluation'
import {emptyObservation,exactSpan,codepoints,evaluationStatus} from './evaluation'
import {jsonSnapshot,latestRead,requireSuccess} from './state'
import {careerEvaluationAnswerPairClient} from '@/api/careerEvaluationAnswerPair'
import {generatedReviewPreview} from './evaluationGeneratedReview'
import type {CareerScopeGuard} from './scope'
const props=defineProps<{dataset:EvaluationDataset;disabled:boolean;bound?:EvaluationBoundObservation|null;scope:CareerScopeGuard}>(),emit=defineEmits<{submit:[value:EvaluationObservationContent];dirty:[value:boolean];privateGone:[]}>()
const draft=ref(props.bound?jsonSnapshot(props.bound.content):emptyObservation(props.dataset)),confirmed=ref(false),baseline=JSON.stringify(draft.value)
watch(draft,()=>{confirmed.value=false;emit('dirty',JSON.stringify(draft.value)!==baseline)},{deep:true,flush:'sync'})
const valid=computed(()=>draft.value.cases.every(c=>c.state==='not_observed'?!!c.reason:c.reason===''&&new Set(c.retrieved_evidence_ids).size===c.retrieved_evidence_ids.length&&c.retrieved_evidence_ids.every(id=>props.dataset.evidence.some(e=>e.id===id))&&codepoints(c.answer)<=8000&&c.citations.every(r=>props.dataset.evidence.some(e=>e.id===r.evidence_id)&&exactSpan(c.answer,r.answer_start,r.answer_end)!==null)))
const reviews = reactive<Record<string, NonNullable<ReturnType<typeof generatedReviewPreview>>>>({})
const modelReads = latestRead()
const modelLoading = ref('')
const modelError = ref('')
const pairClient = careerEvaluationAnswerPairClient(props.scope)
watch(() => props.disabled, disabled => {
 if (disabled) {modelReads.cancel();modelLoading.value=''}
}, {flush:'sync'})
onUnmounted(() => modelReads.cancel())

async function loadGenerated(c: EvaluationCaseObservation) {
 const b = props.bound
 if (!b || props.disabled || modelLoading.value || !props.scope.ensureCurrent()) return
 if ((c.answer || c.citations.length || c.reported_latency_ms !== null || c.generated_review) &&
     !window.confirm('用已保存的回答替换此案例的本地答案和引用判断？')) return
 const before = JSON.stringify(c)
 const ticket = modelReads.start()
 const current = () => ticket.isCurrent() && !props.disabled && props.scope.ensureCurrent() &&
   props.bound?.ref.run_id === b.ref.run_id && props.bound.ref.arm === b.ref.arm
 modelLoading.value = c.case_id
 modelError.value = ''
 try {
   const pair = requireSuccess(await pairClient.latest(b.ref.run_id,c.case_id,ticket.signal)).data
   if (!current()) return
   if (JSON.stringify(c) !== before) {
     modelError.value = '此案例在读取期间已修改。请重新选择是否载入回答。'
     return
   }
   const answer = pair?.[b.ref.arm]
   if (!pair || pair.run_id !== b.ref.run_id || pair.case_id !== c.case_id ||
       !answer || answer.model_id !== pair.model_id) {
     modelError.value = '此案例没有可审阅的已保存回答。'
     return
   }
   const review = generatedReviewPreview(answer)
   if (!review) {
     modelError.value = '此案例没有可审阅的已保存回答。'
     return
   }
   reviews[c.case_id] = review
   c.answer = ''
   c.citations = []
   c.reported_latency_ms = null
   c.generated_review = {answer_id:answer.id,support:review.citations.map(()=>'unreviewed')}
 } catch (cause) {
   if (!current()) return
   if ([401,403,404].includes(evaluationStatus(cause))) emit('privateGone')
   else modelError.value = '未能读取该案例的回答。'
 } finally {
   if (current()) modelLoading.value = ''
 }
}

function discardGenerated(c: EvaluationCaseObservation) {
 if (!window.confirm('清除此案例暂存的引用判断并返回人工录入？')) return
 delete reviews[c.case_id]
 delete c.generated_review
}

function stateChange(c:EvaluationCaseObservation,event:Event){if(props.bound)return;const next=(event.target as HTMLSelectElement).value as EvaluationCaseObservation['state'];if(next==='not_observed'&&(c.answer||c.retrieved_evidence_ids.length||c.citations.length||c.reported_latency_ms!==null)&&!window.confirm('改为未观测将清除此案例的本地结果/答案/引用/耗时，仍继续？')){(event.target as HTMLSelectElement).value=c.state;return}c.state=next;c.reason=next==='observed'?'':'not_attempted';if(next==='not_observed'){c.retrieved_evidence_ids=[];c.answer='';c.citations=[];c.reported_latency_ms=null}}
function latency(c:EvaluationCaseObservation,event:Event){const v=(event.target as HTMLInputElement).value;c.reported_latency_ms=v===''?null:Number(v)}
function move(c:EvaluationCaseObservation,index:number,delta:number){if(props.bound)return;const to=index+delta;if(to<0||to>=c.retrieved_evidence_ids.length)return;[c.retrieved_evidence_ids[index],c.retrieved_evidence_ids[to]]=[c.retrieved_evidence_ids[to]!,c.retrieved_evidence_ids[index]!]}
function submit(){if(props.disabled||!confirmed.value||!valid.value||modelLoading.value)return;emit('submit',JSON.parse(JSON.stringify(draft.value)))}
</script>
<template><form @submit.prevent="submit"><h3>{{ bound?'实测排名的人工引用审阅':'人工观测导入 — 未执行实时检索' }}</h3><p v-if="bound">固定批次 {{ bound.ref.run_id }} · {{ bound.ref.arm === 'native' ? 'Native BM25' : 'OpenViking' }}。排名与 K 来自该批次，可填写人工答案，也可载入已保存的模型回答，逐条核对引文。</p><p>固定数据集修订 {{ dataset.revision }}。必须明确覆盖每个案例；未观测与已观测但空结果不同。这里只保存你的观测并计算指标。</p><fieldset :disabled="disabled"><label>k（1–100）<input v-model.number="draft.k" :disabled="!!bound" type="number" min="1" max="100" required></label><label>提供方标签（用户自报、未认证，不是运行选择器）<input v-model="draft.provider_label"></label><article v-for="(c,index) in draft.cases" :key="c.case_id"><h4>{{ index+1 }}. {{ dataset.cases.find(item=>item.id===c.case_id)?.question }}</h4><label>是否实际记录到观测<select :disabled="!!bound" :value="c.state" @change="stateChange(c,$event)"><option value="not_observed">未观测</option><option value="observed">已观测（允许空检索结果）</option></select></label><label v-if="c.state==='not_observed'">原因<select v-model="c.reason" :disabled="!!bound"><option value="not_attempted">未尝试</option><option value="output_unavailable">没有可用输出</option><option value="manually_omitted">人工明确未记录</option></select></label><template v-else><h5>按原始排名逐条记录（超过 k 的位置也保留）</h5><ol><li v-for="(id,rank) in c.retrieved_evidence_ids" :key="rank"><select v-model="c.retrieved_evidence_ids[rank]" :disabled="!!bound" required><option value="">选择目录内证据</option><option v-for="e in dataset.evidence" :key="e.id" :value="e.id">{{ e.id }} · {{ e.quote }}</option></select><button type="button" :disabled="!!bound||rank===0" @click="move(c,rank,-1)">上移原排名</button><button type="button" :disabled="!!bound||rank===c.retrieved_evidence_ids.length-1" @click="move(c,rank,1)">下移原排名</button><button type="button" :disabled="!!bound" @click="c.retrieved_evidence_ids.splice(rank,1)">移除误录位置</button></li></ol><button type="button" :disabled="!!bound||c.retrieved_evidence_ids.length>=100" @click="c.retrieved_evidence_ids.push('')">追加原始结果位置</button><p>目录外结果不能忽略后导入：请先新建数据集修订纳入该证据，再重新记录完整观测；重复结果也不会自动去重。</p><button v-if="bound" type="button" :disabled="!!modelLoading" @click="loadGenerated(c)">读取此案例的已保存回答</button>
<template v-if="c.generated_review && reviews[c.case_id]">
  <h5>已保存回答</h5>
  <pre v-if="reviews[c.case_id]!.answer" class="saved-answer">{{ reviews[c.case_id]!.answer }}</pre>
  <p v-else>无足够证据。没有引文可审阅。</p>
  <section v-for="(citation,ci) in reviews[c.case_id]!.citations" :key="ci">
    <p>{{ citation.claim }}</p>
    <p>证据 {{ citation.evidenceId }} · 原引文 <q>{{ citation.quote }}</q></p>
    <label>人工支持判断
      <select v-model="c.generated_review!.support[ci]">
        <option value="unreviewed">未审阅</option><option value="supported">支持</option><option value="unsupported">不支持</option>
      </select>
    </label>
  </section>
  <button type="button" @click="discardGenerated(c)">移除已载入回答</button>
</template>
<template v-else><label>实际记录的答案（可为空）<textarea v-model="c.answer"></textarea></label><p>{{ codepoints(c.answer) }}/8000 码点，不自动截断。</p><label>{{ bound?'回答自报耗时 ms（未认证）':'自报耗时 ms（未认证，空值表示未提供）' }}<input :value="c.reported_latency_ms??''" type="number" min="0" max="86400000" @input="latency(c,$event)"></label><h5>人工引用支持判断（不是模型客观评分）</h5><section v-for="(citation,ci) in c.citations" :key="ci"><label>答案 start 码点<input v-model.number="citation.answer_start" type="number" min="0" required></label><label>答案 end 码点<input v-model.number="citation.answer_end" type="number" min="1" required></label><p>答案片段：{{ exactSpan(c.answer,citation.answer_start,citation.answer_end)??'范围无效' }}</p><label>证据单元<select v-model="citation.evidence_id" required><option value="">请选择</option><option v-for="e in dataset.evidence" :key="e.id" :value="e.id">{{ e.id }} · {{ e.quote }}</option></select></label><label>你的人工支持判断<select v-model="citation.support"><option value="unreviewed">未审阅</option><option value="supported">我判断支持</option><option value="unsupported">我判断不支持</option></select></label><button type="button" @click="c.citations.splice(ci,1)">移除误录引用</button></section><button type="button" :disabled="!c.answer||c.citations.length>=50" @click="c.citations.push({answer_start:0,answer_end:0,evidence_id:'',support:'unreviewed'})">添加引用</button></template></template></article><p v-if="modelError" role="alert">{{ modelError }}</p><p v-if="!valid" role="alert">请核对重复/空证据 ID、答案长度和引用码点。不会自动删去无效位置。</p><label><input v-model="confirmed" type="checkbox">我明确确认完整人工观测和人工判断；标签与耗时未经平台认证，没有要求执行模型或检索</label><button type="submit" :disabled="!valid||!confirmed||!!modelLoading">保存人工观测与计算报告</button></fieldset></form></template>

<style scoped>
form, fieldset, article {
  min-inline-size: 0;
}
fieldset, article {
  border: 1px solid var(--c-line);
  border-radius: var(--app-radius-md);
  padding: var(--app-space-3);
  margin-block: var(--app-space-3);
}
label {
  display: block;
  margin-block: var(--app-space-3);
}
input:not([type=checkbox]), textarea, select {
  display: block;
  inline-size: 100%;
  max-inline-size: 100%;
  box-sizing: border-box;
}
p, li {
  overflow-wrap: anywhere;
}
.saved-answer {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-block-size: 24em;
  overflow: auto;
}
</style>
