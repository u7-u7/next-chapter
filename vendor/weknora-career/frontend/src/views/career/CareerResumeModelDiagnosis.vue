<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { cancelCareerDiagnosis, confirmCareerDiagnosisIntent, createCareerDiagnosis, getCareerDiagnosis, getCareerDiagnosisCapabilities, getCareerDiagnosisIntent, getCareerDiagnosisReview, issueCareerDiagnosisIntent, listCareerDiagnoses, listCareerDiagnosisFindings, saveCareerDiagnosisReview } from '@/api/career'
import type { CareerDiagnosisCallView, CareerDiagnosisCapabilities, CareerDiagnosisDecision, CareerDiagnosisEvidence, CareerDiagnosisFinding, CareerDiagnosisIntentView, CareerDiagnosisReport, CareerDiagnosisReview, CareerResult, CareerStructure } from '@/types/career'
import type { CareerScopeGuard } from './scope'
import type { StructureSource } from './structure'
import { structureError } from './structure'
import { documentIntent, documentTime } from './documents'
import { evidenceSegments, extractionLocator } from './extraction'
import { latestRead, requireSuccess } from './state'
import CareerModelPreference from '@/components/career/CareerModelPreference.vue'
import { modelDiagnosisLabels, validDiagnosisChoice, validateModelDiagnosisFindings, validateModelDiagnosisIntent, validateModelDiagnosisReport, validateModelDiagnosisReview } from './resumeModelDiagnosis'

const props = defineProps<{ scope: CareerScopeGuard; source: StructureSource; structure: CareerStructure | null; locked: boolean }>()
const emit = defineEmits<{ 'source-unavailable': [status: number] }>()
const capLoading = ref(false), historyLoading = ref(false), findingLoading = ref(false), reviewLoading = ref(false)
const preferencesBlocked = ref(true), preferenceRefresh = ref(0)
const capabilities = ref<CareerDiagnosisCapabilities | null>(null), modelId = ref(''), includeReview = ref(false)
const report = ref<CareerDiagnosisReport | null>(null), reports = ref<CareerDiagnosisReport[]>([]), historyOffset = ref(0), historyTotal = ref(0)
const intent = ref<CareerDiagnosisIntentView | null>(null), approved = ref(false), uncertain = ref(false), busy = ref(''), error = ref(''), reading = ref(false)
const callOffset = ref(0)
const findings = ref<CareerDiagnosisFinding[]>([]), findingsOffset = ref(0), findingsTotal = ref(0)
const review = ref<CareerDiagnosisReview | null>(null), selectedReviewRevision = ref(''), decisionDraft = ref<Record<string, CareerDiagnosisDecision['status']>>({})
const located = ref<CareerDiagnosisEvidence | null>(null), mark = ref<HTMLElement | null>(null)
const capRead = latestRead(), historyRead = latestRead(), reportRead = latestRead(), findingRead = latestRead(), reviewRead = latestRead(), operationRead = latestRead()
const creationKey = documentIntent(), confirmationKey = documentIntent()
let epoch = 0, mounted = true, timer: ReturnType<typeof setTimeout> | undefined
const sourceKey = computed(() => JSON.stringify([props.source.documentId, props.source.versionId, props.source.extractionRunId, props.source.sourceSha256, props.source.textSha256]))
const dirty = computed(() => Object.keys(decisionDraft.value).length > 0)
const disabled = computed(() => !!busy.value || props.locked || reading.value)
const selectedModel = computed(() => capabilities.value?.models.find(m => m.id === modelId.value))
const orderedCalls = computed(() => [...report.value?.calls ?? []].sort((a, b) => a.position - b.position))
const visibleCalls = computed(() => orderedCalls.value.slice(callOffset.value, callOffset.value + 20))
const delivered = computed(() => JSON.stringify([report.value?.id, report.value?.calls.filter(c => c.delivery_may_have_occurred).map(c => c.id).sort()]))
watch(delivered, () => { preferenceRefresh.value++ })
watch(preferencesBlocked, () => { approved.value = false })
const activeCalls = computed(() => !!report.value?.calls.some(c => ['queued', 'leased', 'sending'].includes(c.status)))
const canCancel = computed(() => !!report.value && !['complete', 'cancelled', 'expired'].includes(report.value.status))
const historicalReview = computed(() => !!review.value && review.value.revision !== report.value?.review_revision)
const reviewRevisions = computed(() => Array.from({ length: report.value?.review_revision ?? 0 }, (_, i) => i + 1))
const locatedText = computed(() => located.value?.kind === 'user_review' ? report.value?.review_text ?? '' : props.source.sourceText)
const segments = computed(() => evidenceSegments(Array.from(locatedText.value), located.value))
function stopPoll() { if (timer) clearTimeout(timer); timer = undefined }
function current(n: number) { return mounted && n === epoch && props.scope.ensureCurrent() }
function clear() {
  epoch++; stopPoll(); for (const r of [capRead, historyRead, reportRead, findingRead, reviewRead, operationRead]) r.cancel()
  capLoading.value = false; historyLoading.value = false; findingLoading.value = false; reviewLoading.value = false
  preferencesBlocked.value = true; preferenceRefresh.value++
  capabilities.value = null; modelId.value = ''; includeReview.value = false; report.value = null; reports.value = []; historyOffset.value = 0; historyTotal.value = 0
  intent.value = null; approved.value = false; uncertain.value = false; busy.value = ''; error.value = ''; reading.value = false
  callOffset.value = 0; findings.value = []; findingsOffset.value = 0; findingsTotal.value = 0; review.value = null; selectedReviewRevision.value = ''; decisionDraft.value = {}; located.value = null; creationKey.reset(); confirmationKey.reset()
}
function failure(cause: unknown, n: number, write = false) {
  if (!current(n)) return
  const f = cause as { status?: number; $httpStatus?: number; response?: { status?: number } }
  const status = f?.response?.status ?? f?.status ?? f?.$httpStatus ?? 0
  if ([401, 403, 404].includes(status)) { clear(); emit('source-unavailable', status); return }
  stopPoll(); error.value = structureError(cause); if (write) uncertain.value = true
}
function resetConsent() { intent.value = null; approved.value = false; confirmationKey.reset() }
watch(sourceKey, () => { void initialize() })
watch(() => props.structure ? `${props.structure.id}/${props.structure.revision}` : '', () => { includeReview.value = false; creationKey.reset(); approved.value = false })
watch([modelId, includeReview], () => { creationKey.reset(); approved.value = false })
onMounted(() => { void initialize() })
onBeforeUnmount(() => { mounted = false; clear() })
function canLeave() { return !props.scope.ensureCurrent() || (!busy.value && (!dirty.value || window.confirm('有未保存的模型诊断决定。确认离开并放弃这些决定草稿？'))) }
defineExpose({ canLeave, dirty, busy })
async function initialize() {
  clear(); if (!props.scope.ensureCurrent() || props.source.kind !== 'resume') return
  await Promise.all([loadCapabilities(), loadHistory(0)])
}
async function loadCapabilities() {
  const n = epoch, read = capRead.start(); capLoading.value = true; capabilities.value = null
  try {
    const value = requireSuccess(await getCareerDiagnosisCapabilities(props.scope, read.signal)).data
    if (current(n) && read.isCurrent()) {
      if (!value || typeof value.available !== 'boolean' || !Array.isArray(value.models) || value.models.some(m => !validDiagnosisChoice(m))) throw Error('invalid diagnosis capabilities')
      capabilities.value = value; if (!modelId.value) modelId.value = value.models[0]?.id ?? ''
    }
  } catch (e) { if (read.isCurrent()) failure(e, n) }
  finally { if (current(n) && read.isCurrent()) capLoading.value = false }
}
async function loadHistory(offset = historyOffset.value) {
  const n = epoch, read = historyRead.start(), source = { ...props.source }; historyLoading.value = true
  try {
    const value = requireSuccess(await listCareerDiagnoses(props.scope, source.documentId, source.versionId, offset, read.signal))
    const valid = Array.isArray(value.data) && Number.isSafeInteger(value.total) && value.total >= value.data.length && (await Promise.all(value.data.map(r => validateModelDiagnosisReport(r, source)))).every(Boolean)
    if (current(n) && read.isCurrent()) { if (!valid) throw Error('invalid diagnosis history'); reports.value = value.data; historyTotal.value = value.total; historyOffset.value = offset }
  } catch (e) { if (read.isCurrent()) failure(e, n) }
  finally { if (current(n) && read.isCurrent()) historyLoading.value = false }
}
async function acceptReport(value: CareerDiagnosisReport, n: number) {
  if (!await validateModelDiagnosisReport(value, props.source)) throw Error('diagnosis source mismatch')
  if (!current(n)) return false
  report.value = value; located.value = null; uncertain.value = false; return true
}
function poll() {
  stopPoll(); if (!activeCalls.value || !mounted) return
  timer = setTimeout(() => { void refreshReport(true) }, 2000)
}
async function openReport(id: string) {
  if (disabled.value || !canLeave()) return
  resetConsent(); decisionDraft.value = {}; findingsOffset.value = 0; review.value = null
  await refreshReport(false, id); if (report.value?.id === id) await loadReview()
}
async function refreshReport(background = false, id = report.value?.id) {
  if (!id || !props.scope.ensureCurrent()) return
  const n = epoch, read = reportRead.start(); if (!background) reading.value = true
  try {
    const value = requireSuccess(await getCareerDiagnosis(props.scope, id, read.signal)).data
    if (current(n) && read.isCurrent()) { if (value.id !== id) throw Error('wrong report'); if (!await acceptReport(value, n)) return; await loadFindings(findingsOffset.value); poll() }
  } catch (e) { if (read.isCurrent()) failure(e, n) }
  finally { if (current(n) && read.isCurrent()) reading.value = false }
}
async function operate<T>(name: string, request: (signal: AbortSignal) => Promise<CareerResult<T>>, apply: (value: T, n: number) => Promise<void> | void) {
  if (disabled.value || !props.scope.ensureCurrent()) return
  const n = epoch, read = operationRead.start(); busy.value = name; error.value = ''
  try { const value = requireSuccess(await request(read.signal)).data; if (current(n) && read.isCurrent()) await apply(value, n) }
  catch (e) { if (read.isCurrent()) failure(e, n, true) }
  finally { if (current(n) && read.isCurrent()) busy.value = '' }
}
async function createReport() {
  const runId = props.source.extractionRunId
  if (!capabilities.value?.available || !selectedModel.value || !runId || (includeReview.value && !props.structure)) return
  const source = { ...props.source }, pin = includeReview.value && props.structure ? { structure_id: props.structure.id, revision: props.structure.revision } : undefined
  const input = { extraction_run_id: runId, model_id: modelId.value, ...(pin ? { review: pin } : {}) }
  const key = creationKey.forInput(JSON.stringify([sourceKey.value, input]))
  await operate('create', signal => createCareerDiagnosis(props.scope, source.documentId, source.versionId, { ...input, idempotency_key: key }, signal), async (value, n) => {
    if (value.model.id !== input.model_id || JSON.stringify(value.review) !== JSON.stringify(pin ?? null)) throw Error('wrong report input')
    resetConsent(); decisionDraft.value = {}; findingsOffset.value = 0; if (!await acceptReport(value, n)) return; await Promise.all([loadFindings(0), loadReview(), loadHistory()])
  })
}
function eligible(call: CareerDiagnosisCallView) { return ['pending', 'awaiting_consent'].includes(call.status) && call.children.every(id => report.value?.calls.some(c => c.id === id && c.status === 'succeeded')) && !['complete', 'cancelled', 'expired'].includes(report.value?.status ?? '') }
function nextPendingStep() { const index = orderedCalls.value.findIndex(eligible); if (index >= 0) callOffset.value = Math.floor(index / 20) * 20 }
async function prepareCall(call: CareerDiagnosisCallView) {
  if (!report.value || !eligible(call) || uncertain.value) return
  const saved = report.value, source = { ...props.source }; resetConsent()
  await operate('issue', signal => issueCareerDiagnosisIntent(props.scope, saved.id, call.id, signal), async (value, n) => { const valid = await validateModelDiagnosisIntent(value, saved, source); if (!current(n)) return; if (!valid || value.call_id !== call.id) throw Error('wrong diagnosis intent'); intent.value = value; approved.value = false; uncertain.value = false })
}
async function reconcileIntent() {
  if (!intent.value || !report.value) return
  const saved = intent.value, savedReport = report.value, source = { ...props.source }, n = epoch, read = operationRead.start(); busy.value = 'reconcile'; approved.value = false
  try {
    const value = requireSuccess(await getCareerDiagnosisIntent(props.scope, saved.id, read.signal)).data
    const valid = await validateModelDiagnosisIntent(value, savedReport, source)
    if (current(n) && read.isCurrent() && report.value?.id === savedReport.id) { if (!valid) throw Error('wrong intent'); intent.value = value; uncertain.value = false; if (value.consumed) await refreshReport() }
  } catch (e) { if (read.isCurrent()) failure(e, n) }
  finally { if (current(n) && read.isCurrent()) busy.value = '' }
}
async function confirmCall() {
  if (!approved.value || preferencesBlocked.value || uncertain.value || !intent.value || intent.value.consumed || !report.value) return
  const saved = intent.value, id = report.value.id, key = confirmationKey.forInput(saved.id); approved.value = false
  await operate('confirm', signal => confirmCareerDiagnosisIntent(props.scope, saved.id, key, signal), async (value, n) => { if (value.id !== id) throw Error('wrong confirmed report'); if (!await acceptReport(value, n)) return; resetConsent(); await loadFindings(findingsOffset.value); poll() })
}
async function cancelReport() {
  if (!report.value || !canCancel.value) return
  const id = report.value.id
  await operate('cancel', signal => cancelCareerDiagnosis(props.scope, id, signal), async (value, n) => { if (value.id !== id) throw Error('wrong cancelled report'); if (!await acceptReport(value, n)) return; resetConsent(); stopPoll(); await loadFindings(findingsOffset.value) })
}
async function loadFindings(offset = findingsOffset.value) {
  if (!report.value || !props.scope.ensureCurrent()) return
  const saved = report.value, n = epoch, read = findingRead.start(); findingLoading.value = true
  try {
    const value = requireSuccess(await listCareerDiagnosisFindings(props.scope, saved.id, offset, read.signal))
    const valid = Number.isSafeInteger(value.total) && value.total >= value.data.length && await validateModelDiagnosisFindings(value.data, saved, props.source)
    if (current(n) && read.isCurrent() && report.value?.id === saved.id) { if (!valid) throw Error('wrong diagnosis findings'); findings.value = value.data; findingsTotal.value = value.total; findingsOffset.value = offset; located.value = null }
  } catch (e) { if (read.isCurrent()) failure(e, n) }
  finally { if (current(n) && read.isCurrent()) findingLoading.value = false }
}
async function loadReview(revision?: number) {
  if (!report.value || !props.scope.ensureCurrent()) return
  if (dirty.value) { error.value = '诊断决定草稿仍保留；请先保存或放弃草稿，再切换决定历史。'; return }
  const saved = report.value, n = epoch, read = reviewRead.start(); reviewLoading.value = true
  try {
    const value = requireSuccess(await getCareerDiagnosisReview(props.scope, saved.id, revision, read.signal)).data
    if (current(n) && read.isCurrent() && report.value?.id === saved.id) { if (dirty.value) { error.value = '决定草稿已变化；没有用迟到历史响应覆盖它。'; return }; if (!validateModelDiagnosisReview(value, saved) || (revision !== undefined && value.revision !== revision)) throw Error('wrong decision revision'); review.value = value; selectedReviewRevision.value = revision === undefined ? '' : String(revision) }
  } catch (e) { if (read.isCurrent()) failure(e, n) }
  finally { if (current(n) && read.isCurrent()) reviewLoading.value = false }
}
function decisionFor(id: string) { return decisionDraft.value[id] ?? review.value?.decisions.find(d => d.finding_id === id)?.status ?? 'pending' }
function chooseDecision(id: string, status: string) {
  if (disabled.value || reviewLoading.value || historicalReview.value || !['pending', 'accepted', 'dismissed'].includes(status)) return
  const value = status as CareerDiagnosisDecision['status'], original = review.value?.decisions.find(d => d.finding_id === id)?.status ?? 'pending'
  if (value === original) delete decisionDraft.value[id]; else decisionDraft.value[id] = value
}
async function saveDecisions() {
  if (!report.value || !review.value || !dirty.value || historicalReview.value) return
  const id = report.value.id, revision = review.value.revision, changes = Object.entries(decisionDraft.value).map(([finding_id, status]) => ({ finding_id, status }))
  await operate('review', signal => saveCareerDiagnosisReview(props.scope, id, revision, changes, signal), value => { if (!report.value || value.report_id !== id || !validateModelDiagnosisReview(value, report.value)) throw Error('wrong saved decisions'); review.value = value; report.value.review_revision = value.revision; decisionDraft.value = {}; uncertain.value = false })
}
async function discardDecisions() { if (disabled.value) return; decisionDraft.value = {}; await loadReview() }
async function locate(e: CareerDiagnosisEvidence) { if (!report.value || !props.scope.ensureCurrent()) return; located.value = e; await nextTick(); mark.value?.scrollIntoView({ block: 'center', behavior: 'smooth' }); mark.value?.focus() }
function findingScope(finding: CareerDiagnosisFinding) { const c = report.value?.calls.find(call => call.id === finding.call_id); return c?.core ? `${c.channel === 'user_review' ? '人工审阅' : '原文'}检查范围 [${c.core.start}, ${c.core.end})；不是对原文件事实的核验。` : '跨步骤汇总；语义支持性仍需人工核对。' }
function changeReview(value: string) { void loadReview(value ? Number(value) : undefined) }
</script>

<template>
  <section class="model-diagnosis" aria-labelledby="model-diagnosis-title">
    <div class="career-card-heading"><div><h3 id="model-diagnosis-title">整份提取文本 · 模型诊断</h3><p class="career-subtitle">分段覆盖全部提取文字，再逐步汇总；模型建议不是事实核验或录用概率。</p></div><t-button size="small" variant="outline" :disabled="disabled" @click="loadCapabilities">刷新能力</t-button></div>
    <p v-if="!capabilities" class="career-help">{{ capLoading ? '正在读取服务端诊断能力…' : '尚未取得可用能力，请刷新核对。' }} 没有替代示例结果。</p><p v-else-if="!capabilities.available" class="career-notice">模型诊断尚未就绪或已关闭（{{ capabilities.reason }}）；仍可使用独立的原文规则检查与已有报告历史。</p>
    <CareerModelPreference :scope="scope" :model-ids="capabilities?.models.map(m => m.id) ?? []" :disabled="disabled" :refresh-key="preferenceRefresh" @choose="modelId = $event" @blocked="preferencesBlocked = $event" />
    <div class="model-diagnosis-create"><div class="career-field"><label for="diagnosis-model-choice">本次新报告使用的模型</label><select id="diagnosis-model-choice" v-model="modelId" :disabled="disabled || !capabilities?.available"><option value="">请选择</option><option v-for="m in capabilities?.models ?? []" :key="m.id" :value="m.id">{{ m.model_name }} · {{ m.provider }}</option></select></div><label class="model-diagnosis-check"><input v-model="includeReview" type="checkbox" :disabled="disabled || !structure" />单独包含当前已保存人工审阅 {{ structure ? `${structure.id.slice(0, 8)} · r${structure.revision}` : '（无已保存修订，不包含草稿）' }}</label><p class="career-help">人工审阅全文与原件原文独立分段，不作为原件资历证据。创建计划本身不会发送；每个原文、人工审阅或汇总请求都须另外核对完整消息并确认。</p><t-button theme="primary" variant="outline" :disabled="disabled || !capabilities?.available || !selectedModel" :loading="busy === 'create'" @click="createReport">创建完整检查计划（不发送）</t-button></div>
    <p v-if="error" class="career-notice career-error" role="alert">{{ error }}</p><p v-if="uncertain" class="career-notice">写入结果尚未确认。请先刷新报告/历史或核对同一意向；不会自动重发、换模型或把剩余内容视为完成。</p>
    <section class="model-diagnosis-history"><div class="career-card-heading"><h4>已保存的诊断历史（{{ historyTotal }}）</h4><t-button size="small" variant="outline" :disabled="disabled" @click="loadHistory()">刷新历史</t-button></div><p v-if="historyLoading" class="career-help" role="status">正在核对已保存诊断历史…</p><p v-else-if="!reports.length" class="career-help">尚未读取到此原件版本的报告；读取失败会另行显示，不用合成报告代替。</p><ol><li v-for="item in reports" :key="item.id"><button class="career-link-button" :disabled="disabled" @click="openReport(item.id)">{{ documentTime(item.created_at) }} · {{ modelDiagnosisLabels[item.status] }} · {{ item.id.slice(0, 8) }}</button></li></ol><div class="career-pagination"><t-button size="small" variant="text" :disabled="disabled || !historyOffset" @click="loadHistory(Math.max(0, historyOffset - 20))">上一页历史</t-button><t-button size="small" variant="text" :disabled="disabled || historyOffset + reports.length >= historyTotal" @click="loadHistory(historyOffset + 20)">下一页历史</t-button></div></section>
    <section v-if="report" aria-label="当前模型诊断报告"><div class="career-card-heading"><h4>{{ modelDiagnosisLabels[report.status] }} · {{ report.id.slice(0, 8) }}</h4><div><t-button size="small" variant="outline" :disabled="disabled" @click="refreshReport()">核对服务端状态</t-button><t-button v-if="canCancel" size="small" theme="danger" variant="outline" :disabled="disabled" @click="cancelReport">停止后续诊断</t-button></div></div><p>原文已完成范围 {{ report.completed_runes }} / {{ report.plan.text_runes }} 个 Unicode 字符 · {{ report.plan.cores.length }} 片；{{ report.review ? `另含人工审阅 ${report.completed_review_runes} / ${report.plan.review_runes} 字符` : '不含人工审阅' }}。最多 {{ report.plan.max_calls }} 次实际请求，绝非自动授权数量。</p><p class="career-help">{{ report.model.provider }} · {{ report.model.model_name }} · {{ report.model.destination }}；计划到期 {{ documentTime(report.expires_at) }}，最终由服务端判断。{{ report.review ? `报告绑定人工审阅 ${report.review.structure_id.slice(0, 8)} · r${report.review.revision}` : '报告仅绑定不可变提取原文' }}。</p><p v-if="!report.coverage_complete" class="career-notice">整份诊断未完成；未授权、失败或未知步骤不能算作已检查。已完成部分可供核对，不代表剩余材料没有问题。</p><p v-if="report.unknown_calls" class="career-notice">{{ report.unknown_calls }} 次调用结果未知，可能已被供应商接收或计费；不会因刷新或重启自动重发。若新建报告，将是独立计划和授权。</p><p v-if="report.summary" class="model-diagnosis-summary">{{ report.summary }}</p>
      <ol class="model-diagnosis-calls" aria-label="诊断步骤"><li v-for="call in visibleCalls" :key="call.id"><strong>{{ call.kind === 'summary' ? '汇总' : call.channel === 'user_review' ? '人工审阅片段' : '原文片段' }} {{ call.position + 1 }}</strong><span v-if="call.core"> [{{ call.core.start }}, {{ call.core.end }})</span><span> · {{ modelDiagnosisLabels[call.status] }}</span><small v-if="call.safe_code"> · {{ call.safe_code }}</small><small v-if="call.delivery_may_have_occurred"> · 可能已发送</small><t-button v-if="eligible(call)" size="small" variant="outline" :disabled="disabled || uncertain" @click="prepareCall(call)">查看本次完整发送内容</t-button></li></ol>
      <div class="career-pagination"><t-button size="small" variant="text" :disabled="disabled || !callOffset" @click="callOffset = Math.max(0, callOffset - 20)">上一页步骤</t-button><span>共 {{ orderedCalls.length }} 个持久步骤</span><t-button size="small" variant="text" :disabled="disabled || callOffset + visibleCalls.length >= orderedCalls.length" @click="callOffset += 20">下一页步骤</t-button><t-button size="small" variant="outline" :disabled="disabled" @click="nextPendingStep">定位下一待确认步骤（不发送）</t-button></div>
      <section v-if="intent" class="model-diagnosis-disclosure" aria-label="本次发送完整披露"><h4>本次只确认一个请求</h4><p>{{ intent.model.provider }} · {{ intent.model.model_name }} · {{ intent.model.destination }}</p><p>意向 {{ intent.id }} · 到期 {{ documentTime(intent.expires_at) }}。内容可能含身份、机构、日期等私人信息，不自动脱敏；取消不承诺撤回或退费。</p><p v-if="intent.consumed" class="career-notice">此意向已消费，只能核对原报告；不产生新的发送许可。</p><template v-else><h5>实际完整消息</h5><article v-for="(message, i) in intent.messages ?? []" :key="i"><strong>{{ message.role }}</strong><pre tabindex="0">{{ message.content }}</pre></article><details><summary>完整选定输入 JSON</summary><pre tabindex="0">{{ JSON.stringify(intent.exact_payload, null, 2) }}</pre></details><label class="model-diagnosis-check"><input id="diagnosis-one-call-consent" v-model="approved" type="checkbox" :disabled="disabled || preferencesBlocked || uncertain" />我已核对上述本次完整消息，同意发送至该目的地；此次调用可能计入个人预算和供应商费用。</label><t-button theme="primary" :disabled="disabled || preferencesBlocked || !approved || uncertain" :loading="busy === 'confirm'" @click="confirmCall">确认本次一个请求</t-button></template><t-button size="small" variant="outline" :disabled="disabled" @click="reconcileIntent">核对同一意向状态（不发送）</t-button><t-button size="small" variant="text" :disabled="disabled || uncertain" @click="resetConsent">关闭本次披露</t-button></section>
      <section aria-label="诊断建议与个人决定"><div class="career-card-heading"><h4>模型建议（{{ findingsTotal }}）</h4><div><t-button size="small" variant="outline" :disabled="disabled" @click="loadFindings()">刷新本页建议</t-button><t-button size="small" variant="outline" :disabled="disabled || dirty" @click="loadReview()">读取最新决定</t-button></div></div><p class="career-help">引用字面存在不保证建议的语义正确。接受、忽略或待确认只记录你的决定，不改原件、原结构事实、匹配分或记忆。</p><div class="career-field"><label for="diagnosis-review-history">个人决定历史</label><select id="diagnosis-review-history" :value="selectedReviewRevision" :disabled="disabled || reviewLoading || dirty" @change="changeReview(($event.target as HTMLSelectElement).value)"><option value="">最新决定</option><option v-for="revision in reviewRevisions" :key="revision" :value="String(revision)">只读修订 {{ revision }}</option></select></div><p v-if="historicalReview" class="career-notice">当前是只读决定历史，不覆盖新修订。</p><p v-if="findingLoading" role="status">正在核对本页建议与来源…</p><p v-if="reviewLoading" role="status">正在读取个人决定修订…</p><ol class="model-diagnosis-findings"><li v-for="finding in findings" :key="finding.id"><h5>{{ finding.message }}</h5><p>{{ finding.suggestion }}</p><p class="career-help">{{ findingScope(finding) }}</p><p v-if="finding.scope === 'document'" class="career-help">这是本次检查范围内的未识别提示，不证明原件缺少相关内容。</p><p v-if="!finding.evidence.length" class="career-help">没有编造原文引文；请结合绑定来源自行核对。</p><div v-for="(e, i) in finding.evidence" :key="`${e.kind}:${e.start}:${e.end}:${i}`"><t-button size="small" variant="outline" :disabled="disabled" @click="locate(e)">{{ e.kind === 'user_review' ? '定位人工审阅文字（非原件）' : '定位原件提取文字' }} [{{ e.start }}, {{ e.end }})</t-button><small v-if="e.kind === 'user_review'"> · r{{ e.review_revision }}，不代表事实核验</small><small v-for="(locator, l) in e.locators" :key="l"> · {{ extractionLocator({ start: e.start, end: e.end, locator }) }}</small><pre>{{ e.quote }}</pre></div><label :for="`diagnosis-decision-${finding.id}`">我的决定</label><select :id="`diagnosis-decision-${finding.id}`" :value="decisionFor(finding.id)" :disabled="disabled || reviewLoading || historicalReview || !review" @change="chooseDecision(finding.id, ($event.target as HTMLSelectElement).value)"><option value="pending">待确认</option><option value="accepted">接受建议</option><option value="dismissed">忽略建议</option></select></li></ol><div class="career-pagination"><t-button size="small" variant="text" :disabled="disabled || !findingsOffset" @click="loadFindings(Math.max(0, findingsOffset - 20))">上一页建议</t-button><span>{{ findingsTotal }} 条；分页不代表只检查本页</span><t-button size="small" variant="text" :disabled="disabled || findingsOffset + findings.length >= findingsTotal" @click="loadFindings(findingsOffset + 20)">下一页建议</t-button></div><p v-if="dirty" class="career-help">有未保存的决定草稿；刷新检查状态不会替你保存或覆盖它。</p><div class="career-form-actions"><t-button :disabled="disabled || reviewLoading || !dirty || historicalReview" :loading="busy === 'review'" theme="primary" @click="saveDecisions">保存本次决定</t-button><t-button :disabled="disabled || !dirty" variant="outline" @click="discardDecisions">放弃决定草稿并读取最新</t-button></div></section>
      <section v-if="located" class="model-diagnosis-source" aria-label="诊断建议绑定文字"><div class="career-card-heading"><h4>{{ located.kind === 'user_review' ? '报告绑定的人工审阅文字（非原件）' : '绑定的原件提取文字' }} [{{ located.start }}, {{ located.end }})</h4><t-button size="small" variant="text" @click="located = null">关闭定位</t-button></div><pre tabindex="0">{{ segments.before }}<mark ref="mark" tabindex="-1">{{ segments.selected }}</mark>{{ segments.after }}</pre></section>
    </section>
  </section>
</template>

<style scoped>
.model-diagnosis { margin-top: 1.25rem; padding: 1rem; border: 1px solid var(--td-component-border); border-radius: var(--app-radius-xl); }
.model-diagnosis-create, .model-diagnosis-history, .model-diagnosis-disclosure { margin: 1rem 0; }
.model-diagnosis-check { display: flex; align-items: flex-start; gap: .5rem; margin: .75rem 0; }
.model-diagnosis-check input { flex: 0 0 auto; margin-top: .25rem; }
.model-diagnosis-calls, .model-diagnosis-findings { padding-inline-start: 1.5rem; }
.model-diagnosis-calls li, .model-diagnosis-findings li { padding: .65rem 0; border-bottom: 1px solid var(--td-component-border); }
.model-diagnosis pre { max-height: 30rem; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; }
.model-diagnosis-summary { white-space: pre-wrap; overflow-wrap: anywhere; }
.model-diagnosis-source mark { background: var(--td-warning-color-2); color: var(--td-text-color-primary); }
.model-diagnosis select, .model-diagnosis button { max-width: 100%; }
@media(max-width:640px) { .model-diagnosis { padding: .75rem; } .model-diagnosis .career-card-heading { align-items: flex-start; flex-direction: column; } }
</style>
