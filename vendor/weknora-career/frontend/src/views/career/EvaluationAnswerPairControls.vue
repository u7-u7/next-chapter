<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { careerEvaluationAnswerPairClient } from '@/api/careerEvaluationAnswerPair'
import type { EvaluationAnswerAttempt, EvaluationAnswerModels, EvaluationAnswerPair } from '@/types/careerEvaluationRun'
import { answerCostEstimateText, answerRateQuoteText, answerTokenUsageText } from '@/types/careerAnswers'
import { evaluationStatus } from './evaluation'
import type { CareerScopeGuard } from './scope'
import { latestRead, requireSuccess } from './state'
import { validGeneration } from './status'
import CareerModelPreference from '@/components/career/CareerModelPreference.vue'

const props = defineProps<{ runId:string; caseId:string; scope:CareerScopeGuard; disabled:boolean }>()
const emit = defineEmits<{ privateGone:[] }>()
const client = careerEvaluationAnswerPairClient(props.scope)
type Arm = 'native'|'openviking'
const arms: { key:Arm; label:string }[] = [{key:'native',label:'Native'},{key:'openviking',label:'OpenViking'}]
const phaseLabels = {awaiting_consent:'待确认',sending:'发送状态待核对',succeeded:'回答已保存',unknown:'结果未知',cancelled:'已取消',no_evidence:'本地无证据'}
const pair = ref<EvaluationAnswerPair|null>(null)
const catalog = ref<EvaluationAnswerModels|null>(null)
const model = ref('')
const approved = reactive<Record<Arm,boolean>>({native:false,openviking:false})
const sendKeys = new Map<string,string>()
const issueIntent = ref<{model:string;key:string}|null>(null)
const busy = ref(false)
const message = ref('')
const requests = latestRead()
const allowedModels = computed(() => catalog.value?.available ? catalog.value.models.map(entry => entry.id) : [])
const canIssue = computed(() => !!catalog.value?.available && (!!issueIntent.value || allowedModels.value.includes(model.value)))

function useDefaultModel(id:string) {
  if (!props.scope.ensureCurrent() || props.disabled || busy.value || issueIntent.value || pair.value || !allowedModels.value.includes(id)) return
  model.value = id
}

function clearApprovals() {
  approved.native = approved.openviking = false
}
function clear() {
  requests.cancel()
  pair.value = null
  catalog.value = null
  model.value = ''
  issueIntent.value = null
  sendKeys.clear()
  clearApprovals()
  busy.value = false
  message.value = ''
}
watch(() => [props.runId,props.caseId], clear, {flush:'sync'})
watch(() => props.disabled, value => {
  if (value) {requests.cancel();busy.value=false;clearApprovals()}
}, {flush:'sync'})
onUnmounted(clear)

async function work(fn: (signal:AbortSignal, current:()=>boolean)=>Promise<void>) {
  if (props.disabled || busy.value || !props.scope.ensureCurrent()) return
  busy.value = true
  message.value = ''
  const request = requests.start()
  const current = () => request.isCurrent() && !props.disabled && props.scope.ensureCurrent()
  try {
    await fn(request.signal,current)
  } catch (cause) {
    if (!current()) return
    if ([401,403,404].includes(evaluationStatus(cause))) {clear();emit('privateGone')}
    else message.value = '未确认操作结果。可只读核对，重试会沿用原请求。'
  } finally {
    if (current()) busy.value=false
  }
}

function applyPair(value:EvaluationAnswerPair|null) {
  if (value && (value.run_id!==props.runId || value.case_id!==props.caseId)) throw new Error('Pair changed')
  pair.value=value
  clearApprovals()
}

function load() {
  return work(async(signal,current)=>{
    const m=requireSuccess(await client.models(signal)).data
    const v=requireSuccess(await client.latest(props.runId,props.caseId,signal)).data
    if (!current()) return
    if (!validGeneration(m)) throw new Error('invalid answer model catalog')
    catalog.value=m
    if (!issueIntent.value && !allowedModels.value.includes(model.value)) model.value=''
    applyPair(v)
  })
}

function issue() {
  if (!canIssue.value) return
  return work(async(signal,current)=>{
    const intent=issueIntent.value??{model:model.value,key:crypto.randomUUID()}
    issueIntent.value=intent
    const p=requireSuccess(await client.issue(props.runId,props.caseId,intent.model,intent.key,signal)).data
    if (!current()) return
    if (p.model_id!==intent.model) throw new Error('Model changed')
    applyPair(p)
    issueIntent.value=null
  })
}

function canSend(key:Arm) {
  const a=pair.value?.[key]
  return !busy.value && !props.disabled && approved[key] &&
    a?.status==='awaiting_consent' && Date.parse(a.expires_at)>Date.now() && a.messages.length===2
}

function act(key:Arm, action:'read'|'send'|'cancel') {
  const selected=pair.value
  const a=selected?.[key]
  if (!a || action==='send' && !canSend(key)) return
  return work(async(signal,current)=>{
    approved[key]=false
    let result:EvaluationAnswerAttempt
    if (action==='send') {
      const idempotencyKey=sendKeys.get(a.id)??crypto.randomUUID()
      sendKeys.set(a.id,idempotencyKey)
      result=requireSuccess(await client.send(a.id,idempotencyKey,signal)).data
    } else {
      result=requireSuccess(await client[action](a.id,signal)).data
    }
    if (!current()) return
    if (result.id!==a.id || result.mode!=='evaluation' || result.model_id!==selected.model_id || pair.value?.id!==selected.id) {
      throw new Error('Answer binding changed')
    }
    pair.value={...selected,[key]:result}
  })
}
</script>

<template>
  <section aria-label="配对回答执行">
    <h4>用同一模型回答两边</h4>
    <button type="button" :disabled="disabled||busy" @click="load">读取可用模型与已保存配对</button>
    <p v-if="message" role="alert">{{ message }}</p>
    <p v-if="catalog&&!catalog.available">当前没有可用的私有问答模型。</p>
    <template v-if="catalog?.available">
      <CareerModelPreference v-if="!pair" :scope="scope" :model-ids="allowedModels" :disabled="disabled||busy||!!issueIntent" @choose="useDefaultModel"/>
      <label>共用模型
        <select v-model="model" :disabled="disabled||busy||!!issueIntent">
          <option value="">请选择</option>
          <option v-for="m in catalog.models" :key="m.id" :value="m.id">{{ m.model_name }} · {{ m.provider }}</option>
        </select>
      </label>
      <button type="button" :disabled="disabled||busy||!canIssue" @click="issue">
        {{ issueIntent?'核对原配对披露':'保存配对模型与完整披露（不发送）' }}
      </button>
    </template>
    <div v-if="pair">
      <p>配对 {{ pair.id }} · 两边分别确认。成功空排名保留本地结果。</p>
      <article v-for="arm in arms" :key="arm.key">
        <h5>{{ arm.label }}</h5>
        <template v-if="pair[arm.key]">
          <p>{{ phaseLabels[pair[arm.key]!.status] }} · {{ pair[arm.key]!.error_code }} · {{ pair[arm.key]!.model_name }}</p>
          <p v-if="pair[arm.key]!.delivery_may_have_occurred && pair[arm.key]!.status !== 'sending'">{{ answerTokenUsageText(pair[arm.key]!.token_usage) }}</p>
          <p v-if="pair[arm.key]!.rate_quote">{{ answerRateQuoteText(pair[arm.key]!.rate_quote!) }}</p>
          <p v-if="pair[arm.key]!.estimated_cost">{{ answerCostEstimateText(pair[arm.key]!.estimated_cost!) }}</p>
          <p>接收方 {{ pair[arm.key]!.destination }} · 同意期限 {{ pair[arm.key]!.expires_at }}</p>
          <details v-if="pair[arm.key]!.messages.length" open>
            <summary>完整发送内容</summary>
            <div v-for="msg in pair[arm.key]!.messages" :key="msg.role"><strong>{{ msg.role }}</strong><pre>{{ msg.content }}</pre></div>
          </details>
          <template v-if="pair[arm.key]!.status==='awaiting_consent'">
            <label><input v-model="approved[arm.key]" type="checkbox" :disabled="disabled||busy">我同意只发送这边的消息</label>
            <button type="button" :disabled="!canSend(arm.key)" @click="act(arm.key,'send')">确认这边发送</button>
          </template>
          <button type="button" :disabled="disabled||busy" @click="act(arm.key,'read')">只读核对此回答</button>
          <button v-if="['awaiting_consent','sending'].includes(pair[arm.key]!.status)" type="button" :disabled="disabled||busy" @click="act(arm.key,'cancel')">取消这边执行</button>
          <pre v-if="pair[arm.key]!.output">{{ JSON.stringify(pair[arm.key]!.output,null,2) }}</pre>
        </template>
        <p v-else>未取得检索结果。</p>
      </article>
    </div>
  </section>
</template>

<style scoped>
section,article { border:1px solid var(--c-line); border-radius:var(--app-radius-md); padding:var(--app-space-3); margin-block:var(--app-space-3); min-width:0 }
label { display:block; margin-block:var(--app-space-2) }
p,pre { overflow-wrap:anywhere }
pre { white-space:pre-wrap }
select { max-width:100% }
</style>
