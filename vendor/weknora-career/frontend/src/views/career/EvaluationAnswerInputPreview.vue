<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { careerEvaluationRunClient } from '@/api/careerEvaluationRun'
import type { EvaluationAnswerInputs, EvaluationRun } from '@/types/careerEvaluationRun'
import { evaluationStatus } from './evaluation'
import type { CareerScopeGuard } from './scope'
import { latestRead, requireSuccess } from './state'
import EvaluationAnswerPairControls from './EvaluationAnswerPairControls.vue'

const props = defineProps<{ run: EvaluationRun; scope: CareerScopeGuard; disabled: boolean }>()
const emit = defineEmits<{ privateGone: [] }>()
const caseId = ref('')
const value = ref<EvaluationAnswerInputs | null>(null)
const busy = ref(false)
const failed = ref(false)
const reads = latestRead()
const terminal = computed(() => !!props.run.confirmed_at &&
  ['succeeded', 'partial', 'failed', 'cancelled'].includes(props.run.status))
const labels = { prepared: '已备好完整消息', no_evidence: '成功返回空排名，无回答依据', not_observed: '未取得可用排名' }

function clear() {
  reads.cancel()
  value.value = null
  busy.value = false
  failed.value = false
}

watch([caseId, terminal, () => props.disabled, () => props.run.id], clear, { flush: 'sync' })
onUnmounted(clear)

async function preview() {
  if (!terminal.value || props.disabled || busy.value || !caseId.value || !props.scope.ensureCurrent()) return
  const cid = caseId.value
  const run = props.run
  const ticket = reads.start()
  const current = () => ticket.isCurrent() && !props.disabled && run.id === props.run.id && terminal.value &&
    cid === caseId.value && props.scope.ensureCurrent()
  busy.value = true
  failed.value = false
  value.value = null
  try {
    const result = requireSuccess(await careerEvaluationRunClient(props.scope).answerInputs(run.id, cid, ticket.signal)).data
    if (!current()) return
    if (result.run_id !== run.id || result.case_id !== cid || result.run_digest !== run.payload_digest ||
        result.dataset_revision !== run.dataset_revision) throw new Error('Answer inputs are stale')
    value.value = result
  } catch (cause) {
    if (!current()) return
    if ([401, 403, 404].includes(evaluationStatus(cause))) {
      clear()
      emit('privateGone')
    } else {
      failed.value = true
    }
  } finally {
    if (current()) busy.value = false
  }
}
</script>

<template>
  <section v-if="terminal" class="answer-input-preview">
    <h4>查看配对回答输入</h4>
    <label>案例<select v-model="caseId" :disabled="disabled">
      <option value="">请选择问题</option>
      <option v-for="c in run.disclosure.cases" :key="c.case_id" :value="c.case_id">{{ c.query }}</option>
    </select></label>
    <button type="button" :disabled="disabled || busy || !caseId" @click="preview">
      {{ busy ? '正在读取…' : '查看两边的完整回答输入' }}
    </button>
    <p v-if="failed" role="alert">未能读取固定回答输入，请重新核对批次。</p>
    <div v-if="value">
      <p>共用提示 {{ value.protocol_version }} · 温度选项 {{ value.temperature }}（由模型协议解释） · 最多 {{ value.max_tokens }} 输出 token · 缓存 {{ value.cache_retention }}。本操作只读取原排名和消息。</p>
      <p>协议 SHA-256 {{ value.protocol_digest }}</p>
      <details v-for="item in [{ label: 'Native', arm: value.native }, { label: 'OpenViking', arm: value.openviking }]" :key="item.label">
        <summary>{{ item.label }} · {{ labels[item.arm.status] }}</summary>
        <p v-if="item.arm.payload_digest">输入 SHA-256 {{ item.arm.payload_digest }} · 证据 SHA-256 {{ item.arm.evidence_digest }}</p>
        <ul v-if="item.arm.candidates.length">
          <li v-for="pin in item.arm.candidates" :key="pin.candidate_id">{{ pin.candidate_id }} → 证据 {{ pin.evidence_id }}</li>
        </ul>
        <div v-for="message in item.arm.messages" :key="message.role">
          <strong>{{ message.role }}</strong>
          <pre>{{ message.content }}</pre>
        </div>
      </details>
      <EvaluationAnswerPairControls :key="value.case_id" :run-id="value.run_id" :case-id="value.case_id" :scope="scope" :disabled="disabled" @private-gone="emit('privateGone')" />
    </div>
  </section>
</template>

<style scoped>
.answer-input-preview { border: 1px solid var(--c-line); border-radius: var(--app-radius-md); padding: var(--app-space-3); }
label { display: block; margin-bottom: var(--app-space-2); }
select { display: block; max-width: 100%; }
p, li, pre { overflow-wrap: anywhere; }
pre { white-space: pre-wrap; }
</style>
