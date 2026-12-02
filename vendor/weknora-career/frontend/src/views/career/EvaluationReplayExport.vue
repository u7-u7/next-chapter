<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { careerEvaluationClient } from '@/api/careerEvaluation'
import { careerEvaluationRunClient } from '@/api/careerEvaluationRun'
import type { EvaluationObservation } from '@/types/careerEvaluation'
import { documentDownloads } from './documents'
import { evaluationStatus } from './evaluation'
import { canReplayEvaluation, evaluationPairedReplay, evaluationReplayReport, pairedReplaySelection, type EvaluationReplayRecord } from './evaluationReplay'
import type { CareerScopeGuard } from './scope'
import { latestRead, requireSuccess } from './state'

const props = defineProps<{ record: EvaluationReplayRecord; comparison?: EvaluationObservation; scope: CareerScopeGuard; disabled: boolean }>()
const emit = defineEmits<{ privateGone: [] }>()
const state = ref<'idle' | 'loading' | 'saved' | 'failed'>('idle')
const reads = latestRead()
const downloads = documentDownloads()
const selection = computed(() => props.comparison ? pairedReplaySelection(props.record, props.comparison) : null)
const canDownload = computed(() => props.comparison ? !!selection.value : canReplayEvaluation(props.record))

function clear() {
  reads.cancel()
  downloads.clear()
  state.value = 'idle'
}

watch(() => [props.record.id, props.record.dataset_revision, props.comparison?.id, props.disabled], clear, { flush: 'sync' })
onUnmounted(clear)

async function readReport(selected: EvaluationReplayRecord, paired: typeof selection.value, request: ReturnType<typeof reads.start>, current: () => boolean) {
  const client = careerEvaluationClient(props.scope)
  if (paired) {
    const bundle = requireSuccess(await client.pairedReplay(
      paired.native.dataset_id, paired.native.id, paired.openviking.id, request.signal,
    )).data
    if (current()) return evaluationPairedReplay(bundle, paired)
    return
  }
  const dataset = requireSuccess(await client.get(selected.dataset_id, selected.dataset_revision, request.signal)).data
  if (!current()) return
  // Reauthorize the record after reading its frozen source revision so a
  // removed record or source cannot be exported from stale UI state.
  const record = 'origin' in selected
    ? requireSuccess(await client.observation(selected.dataset_id, selected.id, request.signal)).data
    : requireSuccess(await careerEvaluationRunClient(props.scope).get(selected.id, request.signal)).data
  if (!current()) return
  if (record.id !== selected.id || record.dataset_id !== selected.dataset_id || record.dataset_revision !== selected.dataset_revision) {
    throw new Error('Evaluation export identity changed')
  }
  return evaluationReplayReport(dataset, record)
}

async function download() {
  const selected = props.record
  const paired = selection.value, comparisonId = props.comparison?.id
  if (props.disabled || state.value === 'loading' || !canDownload.value || !props.scope.ensureCurrent()) return
  const request = reads.start()
  const current = () => request.isCurrent() && !props.disabled && props.comparison?.id === comparisonId &&
    selected.id === props.record.id && selected.dataset_revision === props.record.dataset_revision && props.scope.ensureCurrent()
  state.value = 'loading'
  try {
    const report = await readReport(selected, paired, request, current)
    if (!report || !current()) return
    const filename = paired ? 'career-evaluation-comparison.json' : 'career-evaluation-replay.json'
    downloads.save(new Blob([JSON.stringify(report, null, 2) + '\n'], { type: 'application/json' }), filename, () => {
      if (!current()) throw new Error('Evaluation export is stale')
    })
    state.value = 'saved'
  } catch (cause) {
    if (!current()) return
    if ([401, 403, 404].includes(evaluationStatus(cause))) {
      clear()
      emit('privateGone')
    } else {
      state.value = 'failed'
    }
  }
}
</script>

<template>
  <div v-if="canDownload">
    <button type="button" :disabled="disabled || state === 'loading'" @click="download">
      {{ state === 'loading' ? '正在核对固定修订…' : comparison ? '下载两边的逐案对照（JSON）' : '下载可复算的评测报告（JSON）' }}
    </button>
    <p>文件包含原问题、证据、人工标注和逐案结果，下载后由你保管。</p>
    <p v-if="state === 'saved'" role="status">已请求下载此报告。</p>
    <p v-if="state === 'failed'" role="alert">未能核对报告与固定修订，请刷新报告后再试。</p>
  </div>
</template>
