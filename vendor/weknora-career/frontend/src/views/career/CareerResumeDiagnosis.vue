<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { diagnoseCareerResume } from '@/api/career'
import type { CareerEvidence, CareerResumeDiagnosis, CareerStructure } from '@/types/career'
import type { CareerScopeGuard } from './scope'
import type { StructureSource } from './structure'
import { structureError } from './structure'
import { diagnosisPin, diagnosisSectionLabels, diagnosisSectionStates, diagnosisSelectionKey, validateResumeDiagnosis } from './resumeDiagnosis'
import { evidenceSegments, extractionLocator } from './extraction'
import { latestRead, requireSuccess } from './state'

const props = defineProps<{ scope: CareerScopeGuard; source: StructureSource; structure: CareerStructure | null; locked: boolean }>()
const emit = defineEmits<{ 'source-unavailable': [status: number] }>()
const report = ref<CareerResumeDiagnosis | null>(null), loading = ref(false), error = ref(''), located = ref<CareerEvidence | null>(null), mark = ref<HTMLElement | null>(null)
const request = latestRead()
const pin = computed(() => diagnosisPin(props.structure))
const selection = computed(() => diagnosisSelectionKey(props.source, pin.value))
const runes = computed(() => Array.from(props.source.sourceText))
const segments = computed(() => evidenceSegments(runes.value, located.value))
function clear() { request.cancel(); report.value = null; located.value = null; loading.value = false; error.value = '' }
watch(selection, clear)
onBeforeUnmount(clear)
async function check() {
  const runId = props.source.extractionRunId
  if (loading.value || props.locked || !props.scope.ensureCurrent() || !runId) return
  const read = request.start(), key = selection.value, source = { ...props.source }, saved = props.structure
  loading.value = true; error.value = ''; report.value = null; located.value = null
  try {
    const result = requireSuccess(await diagnoseCareerResume(props.scope, source.documentId, source.versionId, { extraction_run_id: runId, ...(pin.value ? { review: { ...pin.value } } : {}) }, read.signal))
    const valid = await validateResumeDiagnosis(result.data, source, saved)
    if (read.isCurrent() && selection.value === key && props.scope.ensureCurrent()) {
      if (!valid) throw new Error('diagnosis source mismatch')
      report.value = result.data
    }
  } catch (cause) {
    if (read.isCurrent() && selection.value === key && props.scope.ensureCurrent()) {
      const failure = cause as { status?: number; $httpStatus?: number; response?: { status?: number } }
      const status = failure?.response?.status ?? failure?.status ?? failure?.$httpStatus ?? 0
      if ([401, 403, 404].includes(status)) emit('source-unavailable', status)
      else error.value = structureError(cause)
    }
  } finally { if (read.isCurrent() && selection.value === key) loading.value = false }
}
async function locate(evidence: CareerEvidence) {
  if (!report.value || !props.scope.ensureCurrent()) return
  located.value = evidence
  await nextTick(); mark.value?.scrollIntoView({ block: 'center', behavior: 'smooth' }); mark.value?.focus()
}
</script>

<template>
  <section class="resume-diagnosis" aria-labelledby="resume-diagnosis-title">
    <div class="career-card-heading"><div><h3 id="resume-diagnosis-title">整份原文规则检查</h3><p class="career-subtitle">检查本次完整提取文本，可核对原文位置；不调用模型、不生成录用或能力评分。</p></div><t-button theme="primary" variant="outline" :loading="loading" :disabled="loading || locked" @click="check">{{ loading ? '正在检查…' : '检查当前材料' }}</t-button></div>
    <p class="career-help">{{ pin ? `包含已保存审阅 ${pin.structure_id.slice(0, 8)} · r${pin.revision}` : '未选择已保存审阅修订；仅检查原文，不包含未保存的草稿。' }} 原文出现、用户确认与事实核验相互独立。解析可能遗漏图片等内容，本检查不能恢复 OCR 或证明材料完整。</p>
    <p v-if="loading" role="status">正在核对原文与来源版本…</p>
    <p v-if="error" class="career-notice career-error" role="alert">{{ error }} 不显示缓存或替代结果。</p>
    <template v-if="report">
      <p class="career-help">已扫描 {{ report.scanned_runes }} / {{ report.text_runes }} 个 Unicode 字符 · {{ report.finding_count }} 条复核提示 · 规则 {{ report.ruleset_version }}。{{ report.review ? `待审阅 ${report.proposed_count} / 已确认 ${report.confirmed_count} / 已拒绝 ${report.rejected_count}` : '原文规则模式' }}</p>
      <dl class="resume-diagnosis-sections"><template v-for="section in report.sections" :key="section.kind"><dt>{{ diagnosisSectionLabels[section.kind] }}</dt><dd>{{ diagnosisSectionStates[section.state] }}</dd></template></dl>
      <p v-if="report.truncated" class="career-notice">全文已扫描，共 {{ report.finding_count }} 项；这里只显示前 100 项，不代表其余位置没有问题。</p>
      <p v-if="!report.findings.length" class="career-notice">当前规则没有产生提示；这不代表简历完整、表述优质或资历已经核实。</p>
      <ol v-else class="resume-diagnosis-findings"><li v-for="finding in report.findings" :key="finding.id"><p>{{ finding.message }}</p><small v-if="finding.claim_id">审阅条目 {{ finding.claim_id.slice(0, 8) }}</small><div v-for="evidence in finding.evidence" :key="`${evidence.start}:${evidence.end}`"><t-button size="small" variant="outline" @click="locate(evidence)">核对原文 [{{ evidence.start }}, {{ evidence.end }})</t-button><small v-for="(locator, l) in evidence.locators" :key="l"> · {{ extractionLocator({ start: evidence.start, end: evidence.end, locator }) }}</small><small> · {{ evidence.coverage === 'full' ? '位置已覆盖' : evidence.coverage === 'partial' ? '位置局部覆盖' : '位置覆盖未知' }}</small><pre>{{ evidence.quote }}</pre></div><small v-if="!finding.evidence.length">{{ finding.claim_id ? '该条目没有可引用的原文范围，请回到已选审阅条目核对。' : '此项针对整份材料或未识别内容，不编造原文引用。' }}</small></li></ol>
      <section v-if="located" class="resume-diagnosis-source" aria-label="检查提示绑定原文"><div class="career-card-heading"><h4>检查提示绑定原文 [{{ located.start }}, {{ located.end }})</h4><t-button size="small" variant="text" @click="located = null">关闭原文定位</t-button></div><pre tabindex="0">{{ segments.before }}<mark ref="mark" tabindex="-1">{{ segments.selected }}</mark>{{ segments.after }}</pre></section>
    </template>
  </section>
</template>

<style scoped>
.resume-diagnosis { margin: 1.25rem 0; padding: 1rem; border: 1px solid var(--td-component-border); border-radius: var(--app-radius-xl); }
.resume-diagnosis-sections { display: grid; grid-template-columns: minmax(5rem, 8rem) minmax(0, 1fr); gap: .5rem; }
.resume-diagnosis-sections dd { margin: 0; }
.resume-diagnosis-findings { padding-inline-start: 1.5rem; }
.resume-diagnosis-findings li { padding: .75rem 0; border-bottom: 1px solid var(--td-component-border); }
.resume-diagnosis pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 28rem; overflow: auto; font: inherit; }
.resume-diagnosis-source { margin-top: 1rem; }
.resume-diagnosis-source mark { background: var(--td-warning-color-2); color: var(--td-text-color-primary); }
.resume-diagnosis button { max-width: 100%; white-space: normal; }
@media (max-width: 640px) { .resume-diagnosis .career-card-heading { align-items: flex-start; flex-direction: column; } }
</style>
