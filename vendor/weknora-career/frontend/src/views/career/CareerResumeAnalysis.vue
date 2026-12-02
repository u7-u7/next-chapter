<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, onBeforeRouteUpdate } from 'vue-router'
import { downloadCareerExtractionText, cancelCareerExtraction, getCareerDocument, getCareerExtraction, getCareerExtractionCapabilities, getCareerExtractionOutput, listCareerDocuments, listCareerExtractions, retryCareerExtraction, startCareerExtraction, startCareerJobExtraction, listCareerJobExtractions } from '@/api/career'
import type { CareerDocument, CareerDocumentKind, CareerDocumentDetail, CareerExtractionCapabilities, CareerExtractionOutput, CareerExtractionRun } from '@/types/career'
import { documentDownloads, documentIntent, documentTime } from './documents'
import { evidenceSegments, extractionActive, extractionLabels, extractionLocator, extractionPoll, extractionRequestError, extractionRetryable, extractionRunError, runMatchesSource, validateExtractionOutput } from './extraction'
import { latestRead, requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
import CareerStructureReview from './CareerStructureReview.vue'

const route = useRoute()
const kind = computed<CareerDocumentKind>(() => route.query.kind === 'job' || typeof route.query.job === 'string' ? 'job' : 'resume')
const noun = computed(() => kind.value === 'job' ? '岗位 JD' : '简历')
onBeforeRouteUpdate(() => !operation.value && canLeaveReview())
const structureReview = ref<{ canLeave: () => boolean } | null>(null)
function canLeaveReview() { return structureReview.value?.canLeave() ?? true }
const capabilities = ref<CareerExtractionCapabilities | null>(null)
const capabilitiesLoading = ref(false)
const capabilitiesError = ref('')
const documents = ref<CareerDocument[]>([])
const documentsTotal = ref(0)
const documentsOffset = ref(0)
const documentsLoading = ref(false)
const documentsError = ref('')
const documentId = ref('')
const detail = ref<CareerDocumentDetail | null>(null)
const detailLoading = ref(false)
const detailError = ref('')
const versionId = ref('')
const version = computed(() => detail.value?.versions.find(v => v.id === versionId.value) || null)
const runs = ref<CareerExtractionRun[]>([])
const knownRuns = ref<CareerExtractionRun[]>([])
const runsTotal = ref(0)
const runsOffset = ref(0)
const runsLoading = ref(false)
const runsLoaded = ref(false)
const runsError = ref('')
const currentRun = ref<CareerExtractionRun | null>(null)
const selectedRunId = ref('')
const runLoading = ref(false)
const runError = ref('')
const output = ref<CareerExtractionOutput | null>(null)
const outputLoading = ref(false)
const outputError = ref('')
const selectedEvidence = ref(-1)
const evidenceOffset = ref(0)
const evidenceMark = ref<HTMLElement | null>(null)
const outputRunes = computed(() => Array.from(output.value?.markdown || ''))
const activeBlock = computed(() => output.value?.source_blocks[selectedEvidence.value] || null)
const segments = computed(() => evidenceSegments(outputRunes.value, activeBlock.value))
const visibleEvidence = computed(() => (output.value?.source_blocks || []).slice(evidenceOffset.value, evidenceOffset.value + 25).map((block, index) => ({ block, index: evidenceOffset.value + index, snippet: outputRunes.value.slice(block.start, Math.min(block.end, block.start + 140)).join('') })))
const operation = ref<'start' | 'retry' | 'cancel' | null>(null)
const actionError = ref('')
const feedback = ref('')
const confirmCancel = ref(false)
const capRead = latestRead(), docsRead = latestRead(), sourceRead = latestRead(), historyRead = latestRead(), runRead = latestRead(), outputRead = latestRead()
const textDownloadRead = latestRead(), textDownloads = documentDownloads()
const textDownloading = ref(false), textDownloadError = ref('')
const canDownloadText = computed(() => !!currentRun.value && currentRun.value.status === 'succeeded' && currentRun.value.has_output && selectedRunId.value === currentRun.value.id && validRun(currentRun.value) && !operation.value && !textDownloading.value)
async function downloadSourceText() {
  if (!scope.ensureCurrent() || !canDownloadText.value || !currentRun.value) return
  const request = textDownloadRead.start(), generation = selectionGeneration, runId = currentRun.value.id
  textDownloading.value = true; textDownloadError.value = ''
  const assertPin = () => {
    scope.assertCurrent()
    if (!mounted || !request.isCurrent() || generation !== selectionGeneration || selectedRunId.value !== runId || !currentRun.value || !validRun(currentRun.value, runId) || currentRun.value.status !== 'succeeded' || !currentRun.value.has_output) throw new Error('source changed')
  }
  try {
    const blob = await downloadCareerExtractionText(scope, runId, request.signal)
    assertPin()
    textDownloads.save(blob, 'extracted-source-text.docx', assertPin)
  } catch (cause) {
    if (mounted && request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent()) {
      if (!privateFailure(cause)) textDownloadError.value = '提取文本导出失败；不提供缓存或替代文件。格式上限为 1 MiB UTF-8，CR 换行及不支持字符须由服务端明确拒绝。'
    }
  } finally { if (request.isCurrent() && generation === selectionGeneration) textDownloading.value = false }
}
const poll = extractionPoll()
const startIntent = documentIntent(), retryIntent = documentIntent()
let sourceGeneration = 0
let selectionGeneration = 0
let mounted = true
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(clearScopeState)
const hasCurrentChain = computed(() => !!capabilities.value?.parser_version && knownRuns.value.some(run => run.parser_version === capabilities.value!.parser_version))
const canStart = computed(() => capabilities.value?.ready && !!version.value && version.value.source_kind === 'file' && runsLoaded.value && !runsLoading.value && !runsError.value && !hasCurrentChain.value && !operation.value)
const hasRetryChild = computed(() => !!currentRun.value && knownRuns.value.some(run => run.parent_run_id === currentRun.value?.id))
const canRetry = computed(() => capabilities.value?.ready && currentRun.value && extractionRetryable(currentRun.value) && currentRun.value.parser_version === capabilities.value.parser_version && !hasRetryChild.value && !operation.value)
const canCancel = computed(() => currentRun.value && extractionActive(currentRun.value.status) && !operation.value)
function clearOutput() { outputRead.cancel(); output.value = null; outputLoading.value = false; outputError.value = ''; selectedEvidence.value = -1; evidenceOffset.value = 0 }
function clearSelection() {
  textDownloadRead.cancel(); textDownloads.clear(); textDownloading.value = false; textDownloadError.value = ''
  selectionGeneration++; poll.stop(); runRead.cancel(); clearOutput(); currentRun.value = null; selectedRunId.value = ''; runLoading.value = false; runError.value = ''; confirmCancel.value = false
}
function clearVersion() {
  sourceGeneration++; historyRead.cancel(); clearSelection(); runs.value = []; knownRuns.value = []; runsTotal.value = 0; runsOffset.value = 0; runsLoading.value = false; runsLoaded.value = false; runsError.value = ''
  versionId.value = ''; operation.value = null; actionError.value = ''; feedback.value = ''; startIntent.reset(); retryIntent.reset()
}
function clearScopeState() {
  capRead.cancel(); docsRead.cancel(); sourceRead.cancel(); clearVersion()
  capabilities.value = null; capabilitiesLoading.value = false; capabilitiesError.value = ''; documents.value = []; documentsTotal.value = 0; documentsOffset.value = 0; documentsLoading.value = false; documentsError.value = ''
  documentId.value = ''; detail.value = null; detailLoading.value = false; detailError.value = ''
}
function privateFailure(cause: unknown) { const e=cause as {status?:number;$httpStatus?:number;response?:{status?:number}}; if ([401,403,404].includes(e?.response?.status??e?.status??e?.$httpStatus??0)) { clearScopeState(); documentsError.value='访问状态已变化，列表缓存已清除；请刷新列表重新核对，不代表没有资料。'; feedback.value='来源或登录访问已失效，私人原文、任务与列表缓存已清除。'; return true }; return false }
function diagnosisSourceUnavailable(status: number) { privateFailure({ status }) }
async function loadCapabilities() {
  if (!scope.ensureCurrent() || capabilitiesLoading.value) return
  const request = capRead.start(); capabilitiesLoading.value = true; capabilitiesError.value = ''
  try { const result = requireSuccess(await getCareerExtractionCapabilities(scope, request.signal)); if (request.isCurrent() && scope.ensureCurrent()) capabilities.value = result.data }
  catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) { capabilities.value = null; capabilitiesError.value = extractionRequestError(cause) } }
  finally { if (request.isCurrent() && scope.ensureCurrent()) capabilitiesLoading.value = false }
}
async function loadDocuments(nextOffset = documentsOffset.value) {
  if (!scope.ensureCurrent() || documentsLoading.value) return
  const request = docsRead.start(); documentsLoading.value = true; documentsError.value = ''
  try {
    const result = requireSuccess(await listCareerDocuments(scope, kind.value, nextOffset, request.signal))
    if (request.isCurrent() && scope.ensureCurrent()) { documents.value = result.data; documentsTotal.value = result.total; documentsOffset.value = nextOffset }
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent())  { documentsError.value = extractionRequestError(cause); privateFailure(cause) } }
  finally { if (request.isCurrent() && scope.ensureCurrent()) documentsLoading.value = false }
}
async function selectDocument(id: string, initialVersion?: string, skipReviewGuard = false) {
  if (!scope.ensureCurrent() || (!skipReviewGuard && !canLeaveReview())) return
  sourceRead.cancel(); clearVersion(); detail.value = null; detailError.value = ''; documentId.value = id; detailLoading.value = false
  if (!id) return
  const request = sourceRead.start(); detailLoading.value = true
  try {
    const result = requireSuccess(await getCareerDocument(scope, kind.value, id, request.signal))
    if (request.isCurrent() && scope.ensureCurrent()) {
      if (result.data.document.id !== id || result.data.document.kind !== kind.value) throw new Error('source kind mismatch')
      detail.value = result.data
      const target = initialVersion || result.data.document.current_version_id
      if (!result.data.versions.some(v => v.id === target)) { detailError.value = '指定版本不存在或已不可访问，请重新选择原件版本。'; return }
      detailLoading.value = false
      await selectVersion(target, true)
    }
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent())  { detailError.value = extractionRequestError(cause); privateFailure(cause) } }
  finally { if (request.isCurrent() && scope.ensureCurrent()) detailLoading.value = false }
}
async function selectVersion(id: string, skipReviewGuard = false) {
  if (!scope.ensureCurrent() || (!skipReviewGuard && !canLeaveReview())) return
  clearVersion()
  if (!detail.value?.versions.some(v => v.id === id)) return
  versionId.value = id; if (version.value?.source_kind === 'file') await loadHistory(0)
}
function rememberRun(run: CareerExtractionRun) {
  // A history snapshot may arrive after a newer poll/cancellation acknowledgement.
  // Persisted terminal states are immutable across the selected run and history.
  const previous = knownRuns.value.find(item => item.id === run.id)
  if (previous && (!extractionActive(previous.status) || (previous.status === 'running' && run.status === 'queued'))) run = previous
  knownRuns.value = [...knownRuns.value.filter(item => item.id !== run.id), run]
  runs.value = runs.value.map(item => item.id === run.id ? run : item)
  return run
}
async function loadHistory(nextOffset = runsOffset.value) {
  if (!scope.ensureCurrent() || !version.value || version.value.source_kind !== 'file' || runsLoading.value) return
  const request = historyRead.start(), generation = sourceGeneration
  runsLoading.value = true; runsError.value = ''
  try {
    const result = requireSuccess(await (kind.value === 'job' ? listCareerJobExtractions : listCareerExtractions)(scope, documentId.value, versionId.value, nextOffset, request.signal))
    if (request.isCurrent() && generation === sourceGeneration && scope.ensureCurrent()) {
      if (!result.data.every(run => runMatchesSource(run, documentId.value, version.value, kind.value))) throw new Error('source binding mismatch')
      runs.value = result.data; runsTotal.value = result.total; runsOffset.value = nextOffset; runsLoaded.value = true
      for (const run of result.data) rememberRun(run)
      if (!selectedRunId.value && runs.value[0]) await selectRun(runs.value[0])
    }
  } catch (cause) { if (request.isCurrent() && generation === sourceGeneration && scope.ensureCurrent())  { runsError.value = extractionRequestError(cause); privateFailure(cause) } }
  finally { if (request.isCurrent() && generation === sourceGeneration && scope.ensureCurrent()) runsLoading.value = false }
}
function validRun(run: CareerExtractionRun, expectedId?: string) { return runMatchesSource(run, documentId.value, version.value, kind.value) && (!expectedId || run.id === expectedId) }
async function selectRun(run: CareerExtractionRun) {
  if (!scope.ensureCurrent() || operation.value || !validRun(run) || !canLeaveReview()) return
  clearSelection(); currentRun.value = run; selectedRunId.value = run.id; actionError.value = ''; feedback.value = ''
  await refreshRun()
}
async function loadOutput() {
  if (!scope.ensureCurrent() || outputLoading.value || !currentRun.value || currentRun.value.status !== 'succeeded' || !currentRun.value.has_output || operation.value === 'cancel') return
  if (output.value && !canLeaveReview()) return
  if (output.value) clearOutput()
  const request = outputRead.start(), generation = selectionGeneration, runId = currentRun.value.id, hash = currentRun.value.source_sha256
  outputLoading.value = true; outputError.value = ''
  try {
    const result = requireSuccess(await getCareerExtractionOutput(scope, runId, request.signal))
    if (request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent() && currentRun.value?.id === runId && currentRun.value.status === 'succeeded') {
      if (!validateExtractionOutput(result.data, hash)) throw new Error('invalid output evidence')
      output.value = result.data; selectedEvidence.value = -1; evidenceOffset.value = 0
    }
  } catch (cause) { if (request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent()) { output.value = null; outputError.value = '解析结果未能安全加载或证据范围不符合约定，请重试或检查服务。不会展示错误位置的引用。'; privateFailure(cause) } }
  finally { if (request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent()) outputLoading.value = false }
}
async function refreshRun() {
  if (!scope.ensureCurrent() || !selectedRunId.value || runLoading.value || operation.value === 'cancel') return
  poll.stop()
  const request = runRead.start(), generation = selectionGeneration, id = selectedRunId.value
  runLoading.value = true; runError.value = ''
  try {
    const result = requireSuccess(await getCareerExtraction(scope, id, request.signal))
    if (request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent()) {
      if (!validRun(result.data, id)) throw new Error('source binding mismatch')
      const run = rememberRun(result.data)
      if (output.value && (run.status !== 'succeeded' || !run.has_output) && !canLeaveReview()) { runError.value = '最新任务状态与当前输出不同；已保留未保存审阅，请先处理草稿再刷新。'; return }
      currentRun.value = run
      if (run.status === 'succeeded' && run.has_output && !output.value) await loadOutput()
      else if (run.status !== 'succeeded' || !run.has_output) clearOutput()
      if (extractionActive(run.status)) poll.schedule(() => { void refreshRun() })
    }
  } catch (cause) { if (request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent()) { runError.value = extractionRequestError(cause); const failure = cause as { status?: number; $httpStatus?: number; error?: { code?: number } }; if ([401, 403, 404].includes(failure?.status ?? failure?.$httpStatus ?? 0) || [1001, 1002, 1003].includes(failure?.error?.code ?? 0)) clearOutput(); poll.stop(); privateFailure(cause) } }
  finally { if (request.isCurrent() && generation === selectionGeneration && scope.ensureCurrent()) runLoading.value = false }
}
async function submitRun(retry = false) {
  if (!scope.ensureCurrent() || operation.value || (retry ? !canRetry.value : !canStart.value) || !version.value) return
  if (!canLeaveReview()) return
  clearOutput()
  const generation = sourceGeneration, id = documentId.value, vid = versionId.value, hash = version.value.sha256
  const parserVersion = capabilities.value?.parser_version, parentRun = retry ? currentRun.value : null
  const parent = parentRun?.id ?? null
  const key = (retry ? retryIntent : startIntent).forInput(JSON.stringify([id, vid, hash, parserVersion, parent || 'initial']))
  operation.value = retry ? 'retry' : 'start'; actionError.value = ''; feedback.value = ''; confirmCancel.value = false; poll.stop()
  try {
    const result = requireSuccess(retry ? await retryCareerExtraction(scope, parent!, key) : await (kind.value === 'job' ? startCareerJobExtraction : startCareerExtraction)(scope, id, vid, key))
    if (mounted && generation === sourceGeneration && scope.ensureCurrent()) {
      const run = result.data
      if (!validRun(run) || run.parser_version !== parserVersion || run.id === parent ||
          run.parent_run_id !== parent || run.attempt !== (parentRun?.attempt ?? 0) + 1) throw new Error('extraction receipt does not match the submitted attempt')
      clearSelection(); currentRun.value = rememberRun(run); selectedRunId.value = run.id
      feedback.value = '任务请求已确认；排队不等于完成，状态与文本结果以服务端为准。'
      operation.value = null; await loadHistory(0); await refreshRun()
    }
  } catch (cause) { if (mounted && generation === sourceGeneration && scope.ensureCurrent())  { actionError.value = extractionRequestError(cause, true); privateFailure(cause) } }
  finally { if (mounted && generation === sourceGeneration && scope.ensureCurrent()) operation.value = null }
}
function askCancel() { if (scope.ensureCurrent() && canCancel.value) { confirmCancel.value = true; actionError.value = '' } }
function closeCancel() { if (scope.ensureCurrent() && operation.value !== 'cancel') confirmCancel.value = false }
async function cancelRun() {
  if (!scope.ensureCurrent() || !canCancel.value || !currentRun.value || !confirmCancel.value) return
  const generation = sourceGeneration, id = currentRun.value.id
  poll.stop(); historyRead.cancel(); runsLoading.value = false; runRead.cancel(); clearOutput(); runLoading.value = false; selectionGeneration++
  operation.value = 'cancel'; actionError.value = ''; feedback.value = ''
  try {
    const result = requireSuccess(await cancelCareerExtraction(scope, id))
    if (mounted && generation === sourceGeneration && scope.ensureCurrent()) {
      if (!validRun(result.data, id)) throw new Error('source binding mismatch')
      currentRun.value = result.data; rememberRun(result.data); confirmCancel.value = false
      feedback.value = result.data.status === 'cancelled' ? '取消已由服务端确认；迟到结果不会发布。' : '取消请求已返回，请核对最新任务状态。'
    }
  } catch (cause) {
    if (mounted && generation === sourceGeneration && scope.ensureCurrent()) { if (privateFailure(cause)) return; actionError.value = extractionRequestError(cause, true); confirmCancel.value = false; operation.value = null; await refreshRun() }
  } finally { if (mounted && generation === sourceGeneration && scope.ensureCurrent()) operation.value = null }
}
function locateEvidence(index: number) {
  if (!scope.ensureCurrent() || !output.value?.source_blocks[index]) return
  selectedEvidence.value = index
  nextTick(() => { evidenceMark.value?.scrollIntoView({ behavior: 'auto', block: 'center' }); evidenceMark.value?.focus() })
}
function changeDocument(event: Event) { const target = event.target as HTMLSelectElement; if (!canLeaveReview()) { target.value = documentId.value; return }; void selectDocument(target.value, undefined, true) }
function changeVersion(event: Event) { const target = event.target as HTMLSelectElement; if (!canLeaveReview()) { target.value = versionId.value; return }; void selectVersion(target.value, true) }
function queryString(value: unknown) { return typeof value === 'string' ? value : '' }
let previousKind = kind.value
function followQuery() { if (previousKind !== kind.value) { clearScopeState(); previousKind = kind.value; void loadDocuments(0); void loadCapabilities() }; const id = queryString(kind.value === 'job' ? route.query.job : route.query.resume); void selectDocument(id, queryString(route.query.version) || undefined, true) }
watch(() => [route.query.resume, route.query.job, route.query.kind, route.query.version], followQuery)
onMounted(() => { loadCapabilities(); loadDocuments(); followQuery() })
onUnmounted(() => { textDownloadRead.cancel(); textDownloads.clear(); mounted = false; sourceGeneration++; selectionGeneration++; poll.stop(); capRead.cancel(); docsRead.cancel(); sourceRead.cancel(); historyRead.cancel(); runRead.cancel(); outputRead.cancel() })
</script>

<template>
  <header class="career-page-header"><div><p class="career-eyebrow">NATIVE TEXT · TRACEABLE EVIDENCE</p><h1>{{ kind === 'job' ? '岗位 JD 原文与证据' : '简历原文与证据' }}</h1><p>从私有原件提取文本并核对位置。{{ kind === 'job' ? '提取后可审阅岗位要求。' : '简历模型诊断使用独立配置与逐次授权。' }}</p></div><span class="career-badge">原生文本解析</span></header>
  <div class="career-notice"><span aria-hidden="true">ⓘ</span><span><strong>{{ kind === 'job' ? '岗位要求需要逐项审阅。' : '原文与模型诊断分别保存。' }}</strong> {{ kind === 'job' ? '规则候选须确认后才能用于材料覆盖匹配。' : '模型诊断需单独配置、核对完整消息并逐次授权。' }} 原件不自动写入普通知识库或索引。扫描页须启用本地 OCR，无法识别时会明确报告失败。</span></div>
  <CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" />
  <template v-else>
    <section class="career-card extraction-service"><div class="career-card-heading"><div><h2>解析服务</h2><p class="career-subtitle">只有显式配置并就绪的自托管原生 reader 才能启动任务；不使用外部模型兜底。</p></div><t-button size="small" variant="outline" :loading="capabilitiesLoading" :disabled="capabilitiesLoading" @click="loadCapabilities">刷新能力</t-button></div><p v-if="capabilitiesLoading" role="status" class="career-help">正在核对服务能力…</p><p v-else-if="capabilitiesError" class="career-notice career-error" role="alert">{{ capabilitiesError }}</p><template v-else-if="capabilities"><div class="extraction-inline"><span class="career-badge" :class="{ 'is-planned': !capabilities.ready }">{{ capabilities.ready ? '解析服务就绪' : capabilities.configured ? '已配置但暂不可用' : '未配置解析服务' }}</span><span class="career-help">解析器版本：{{ capabilities.parser_version || '未提供' }}</span></div><p v-if="!capabilities.ready" class="career-notice">{{ capabilities.reason === 'invalid_configuration' ? '服务配置未通过检查。' : capabilities.configured ? '请管理员检查自托管 reader 与工作进程，再刷新能力。' : '请管理员配置受信任的自托管 reader 与任务工作进程。未配置时不会发送原件，也不提供模拟结果。' }}</p><p class="career-help">执行时限 {{ capabilities.timeout_seconds }} 秒 · 同时最多 {{ capabilities.max_active_runs }} 个活动任务 · 每条链最多 {{ capabilities.max_attempts }} 次尝试。每个账号最多保留 1000 个任务；派生输出总计上限 100 MiB。</p></template></section>
    <section class="career-card extraction-source"><div class="career-card-heading"><div><h2>选择不可变原件版本</h2><p class="career-subtitle">切换版本或离开页面会停止本页轮询，但不会自动取消服务端任务。</p></div><RouterLink class="career-text-link" :to="kind === 'job' ? '/career/jobs' : '/career/resumes'">管理{{ noun }}原件 →</RouterLink></div><div class="career-form-grid"><div class="career-field"><label for="extraction-document">{{ noun }}</label><select id="extraction-document" :value="documentId" :disabled="documentsLoading" @change="changeDocument"><option value="">请选择已保存的私有{{ noun }}</option><option v-if="detail && !documents.some(item => item.id === detail!.document.id)" :value="detail.document.id">{{ detail.document.title }}</option><option v-for="item in documents" :key="item.id" :value="item.id">{{ item.title }}</option></select><small v-if="documentsLoading" role="status">正在读取{{ noun }}列表…</small><small v-else-if="!documentsError && !documentsTotal">还没有私有{{ noun }}，请先上传原件。</small><p v-if="documentsError" class="career-error" role="alert">{{ documentsError }}</p><div class="extraction-inline"><button class="career-link-button" :disabled="documentsLoading" @click="loadDocuments()">刷新列表</button><button v-if="documentsOffset > 0" class="career-link-button" :disabled="documentsLoading" @click="loadDocuments(Math.max(0, documentsOffset - 50))">上一页原件</button><button v-if="documentsOffset + documents.length < documentsTotal" class="career-link-button" :disabled="documentsLoading" @click="loadDocuments(documentsOffset + 50)">下一页原件</button></div></div><div class="career-field"><label for="extraction-version">来源版本</label><select id="extraction-version" :value="versionId" :disabled="detailLoading || !detail" @change="changeVersion"><option value="">请选择来源版本</option><option v-for="item in detail?.versions || []" :key="item.id" :value="item.id">版本 {{ item.version_number }} · {{ item.file_name }}</option></select><small v-if="detailLoading" role="status">正在核对原件版本…</small><p v-if="detailError" class="career-error" role="alert">{{ detailError }}</p><button v-if="documentId" class="career-link-button" :disabled="detailLoading" @click="selectDocument(documentId, versionId || undefined)">刷新原件（清除当前展示）</button></div></div><div v-if="version" class="extraction-source-summary"><p><strong>{{ version.title }}</strong> · {{ version.file_name }} · 版本 {{ version.version_number }}</p><details><summary>原件 SHA-256</summary><code>{{ version.sha256 }}</code></details><div class="career-form-actions"><span class="career-help">{{ version.source_kind === 'manual' ? '手动 JD 原文不需要文件解析。' : hasCurrentChain ? '当前原件与解析器版本已有任务链，请在历史中查看或重试失败尝试。' : '每个原件与解析器版本只建立一条初始任务链；成功后不重复解析。' }}</span><t-button theme="primary" :disabled="!canStart" :loading="operation === 'start'" @click="submitRun()">开始文本解析</t-button></div></div></section>
    <p v-if="feedback" class="career-notice career-success" role="status">{{ feedback }}</p><p v-if="actionError" class="career-notice career-error" role="alert">{{ actionError }}</p>
    <div v-if="version?.source_kind === 'file'" class="extraction-task-grid">
      <section class="career-card"><div class="career-card-heading"><div><h2>尝试历史</h2><p class="career-subtitle">{{ runsLoaded ? `${runsTotal} 个已持久化任务；失败不会覆盖旧记录` : '正在核对任务历史' }}</p></div><t-button size="small" variant="outline" :disabled="runsLoading || !!operation" @click="loadHistory()">刷新历史</t-button></div><div v-if="runsLoading" class="career-state" role="status"><t-loading size="small" /><p>正在读取任务历史…</p></div><div v-else-if="runsError" class="career-state" role="alert"><p>{{ runsError }}</p><t-button variant="outline" @click="loadHistory()">重试读取</t-button></div><div v-else-if="!runs.length" class="career-state"><h3>尚无解析任务</h3><p>服务就绪后可开始，未启动前不会生成任何文本或分数。</p></div><template v-else><ol class="extraction-history"><li v-for="run in runs" :key="run.id" :class="{ active: run.id === selectedRunId }"><button :disabled="!!operation" @click="selectRun(run)"><span class="extraction-inline"><strong>尝试 {{ run.attempt }}</strong><span class="career-badge" :class="{ 'is-planned': run.status !== 'succeeded' }">{{ extractionLabels[run.status] }}</span></span><span class="career-help">{{ documentTime(run.created_at) }}</span><span class="career-help">解析器 {{ run.parser_version }}{{ run.parent_run_id ? ' · 重试任务' : ' · 初始任务' }}</span></button></li></ol><div class="career-pagination"><t-button size="small" variant="text" :disabled="runsOffset === 0 || !!operation" @click="loadHistory(Math.max(0, runsOffset - 20))">上一页</t-button><span>{{ runsOffset + 1 }}–{{ runsOffset + runs.length }} / {{ runsTotal }}</span><t-button size="small" variant="text" :disabled="runsOffset + runs.length >= runsTotal || !!operation" @click="loadHistory(runsOffset + 20)">下一页</t-button></div></template></section>
      <section class="career-card"><div class="career-card-heading"><h2>任务状态</h2><t-button v-if="selectedRunId" size="small" variant="outline" :disabled="runLoading || !!operation" :loading="runLoading" @click="refreshRun">刷新状态</t-button></div><p v-if="runError" class="career-notice career-error" role="alert">{{ runError }}</p><template v-if="currentRun"><div class="extraction-inline"><t-loading v-if="extractionActive(currentRun.status) && !runError" size="small" /><span class="career-badge" :class="{ 'is-planned': currentRun.status !== 'succeeded' }">{{ extractionLabels[currentRun.status] }}</span><span class="career-help">尝试 {{ currentRun.attempt }} / 5</span></div><p class="career-help" role="status" aria-live="polite" aria-atomic="true">{{ currentRun.status === 'queued' ? '等待工作进程；不代表已经开始解析。' : currentRun.status === 'running' ? '原生 reader 正在读取，未完成前不发布中间文本。' : currentRun.status === 'succeeded' ? (kind === 'job' ? '岗位文本提取完成。可生成规则候选并人工审阅。' : '简历文本提取完成。可生成规则候选，或查看整份原文的规则检查。模型诊断需另行明确授权。') : extractionRunError(currentRun.error?.code) }}</p><dl class="extraction-facts"><dt>创建</dt><dd>{{ documentTime(currentRun.created_at) }}</dd><dt>开始</dt><dd>{{ currentRun.started_at ? documentTime(currentRun.started_at) : '尚未开始' }}</dd><dt>结束</dt><dd>{{ currentRun.finished_at ? documentTime(currentRun.finished_at) : '尚未结束' }}</dd><dt>{{ currentRun.status === 'queued' ? '排队截止' : '服务端截止' }}</dt><dd>{{ documentTime(currentRun.deadline_at) }}</dd></dl><ol class="extraction-events" aria-label="任务状态事件"><li v-for="(event, index) in currentRun.events" :key="index"><span>{{ extractionLabels[event.state] || '状态事件' }}</span><time>{{ documentTime(event.at) }}</time></li></ol><p class="career-help">活动任务每 2 秒串行刷新；网络异常时停止自动刷新，页面时钟不会擅自判定超时。</p><div class="career-form-actions"><t-button v-if="canCancel" theme="danger" variant="outline" @click="askCancel">取消任务</t-button><t-button v-if="currentRun && extractionRetryable(currentRun)" theme="primary" variant="outline" :disabled="!canRetry" :loading="operation === 'retry'" @click="submitRun(true)">创建重试尝试</t-button></div><p v-if="hasRetryChild" class="career-help">这次尝试已有后续记录，请从历史中选择后续尝试；不会重复启动。</p><p v-if="currentRun.parser_version !== capabilities?.parser_version" class="career-help">此历史任务使用不同解析器版本；不会悄悄用新解析器重放旧尝试。</p><p v-if="currentRun.attempt >= 5 && currentRun.status !== 'succeeded'" class="career-help">本任务链已达到 5 次尝试上限。</p></template><div v-else class="career-state"><h3>选择一条任务</h3><p>查看服务端真实状态、错误与时间记录。</p></div></section>
    </div>
    <section v-if="currentRun?.status === 'succeeded'" class="career-card extraction-results" aria-labelledby="extraction-results-title"><div class="career-card-heading"><div><h2 id="extraction-results-title">文本与位置证据</h2><p class="career-subtitle">只展示本任务绑定的私有原件版本；不是结构化简历或模型诊断。</p></div><t-button v-if="currentRun.has_output" size="small" variant="outline" :disabled="outputLoading" @click="loadOutput">重新读取结果</t-button></div><div class="career-form-actions"><t-button variant="outline" :disabled="!canDownloadText" :loading="textDownloading" @click="downloadSourceText">完整提取文本DOCX（原顺序）</t-button></div><p class="career-help">仅导出本次提取结果的全部文本，不代表原件、原布局或图片还原；未经事实验证，不是已批准优化稿。保持字面文本顺序，最大 1 MiB UTF-8；不支持的字符或 CR 换行会明确失败，不截断。</p><p v-if="textDownloadError" class="career-notice career-error" role="alert">{{ textDownloadError }}</p><div v-if="outputLoading" class="career-state" role="status"><t-loading size="small" /><p>正在读取不可变解析结果…</p></div><p v-else-if="outputError" class="career-notice career-error" role="alert">{{ outputError }}</p><p v-else-if="!currentRun.has_output" class="career-notice">任务标记成功但尚无可用输出，无法展示文本。请刷新状态并检查服务，不生成替代结果。</p><div v-else-if="output" class="extraction-output-grid"><div><div class="career-card-heading"><h3>{{ output.metadata?.coverage === 'text_with_local_ocr' ? '提取与扫描识别文本' : '原生提取文本' }}</h3><span class="career-help">{{ outputRunes.length }} 个 Unicode 字符</span></div><p v-if="output.metadata?.coverage === 'text_with_local_ocr'" class="career-notice">本地 OCR 识别了 {{ output.metadata.ocr_page_count }} 个扫描页。请对照原件核对识别文字，尤其是公司、日期、数字和否定词。</p><p class="career-help">Markdown 仅作为文字；链接、HTML 与图片不会被执行或加载。</p><pre class="extraction-original" tabindex="0">{{ segments.before }}<mark v-if="activeBlock" ref="evidenceMark" tabindex="-1">{{ segments.selected }}</mark>{{ segments.after }}</pre></div><div><h3>位置证据 <span class="career-badge">{{ output.source_blocks.length }} 段</span></h3><p class="career-help">点击片段在提取文本中高亮。PDF 使用原生页码；DOCX 正文块由服务端对不可变原件重新对齐，不推算 Word 页码或原文件视觉坐标。</p><p v-if="!output.source_blocks.length" class="career-notice">当前解析结果没有可用的来源位置；粒度未知，不制造引用或页码。</p><ol v-else class="extraction-evidence"><li v-for="item in visibleEvidence" :key="item.index"><button :class="{ selected: selectedEvidence === item.index }" @click="locateEvidence(item.index)"><strong>{{ extractionLocator(item.block) }}</strong><span>{{ item.snippet }}</span><small>提取文本字符区间 [{{ item.block.start }}, {{ item.block.end }})</small></button></li></ol><div v-if="output.source_blocks.length > 25" class="career-pagination"><t-button size="small" variant="text" :disabled="evidenceOffset === 0" @click="evidenceOffset = Math.max(0, evidenceOffset - 25)">上一页证据</t-button><span>{{ evidenceOffset + 1 }}–{{ Math.min(evidenceOffset + 25, output.source_blocks.length) }} / {{ output.source_blocks.length }}</span><t-button size="small" variant="text" :disabled="evidenceOffset + 25 >= output.source_blocks.length" @click="evidenceOffset += 25">下一页证据</t-button></div></div></div></section>
    <section v-if="kind === 'job' && version?.source_kind === 'manual'" class="career-card"><h2>手动 JD 原文（不运行文件解析）</h2><pre class="extraction-original">{{ version.extracted_text }}</pre><CareerStructureReview v-if="version.extracted_text !== null" ref="structureReview" :key="`${documentId}/${versionId}/manual`" :document-id="documentId" :version-id="versionId" kind="job" :source-sha256="version.sha256" :source-text="version.extracted_text" /></section>
    <CareerStructureReview v-if="output && currentRun?.status === 'succeeded' && version" ref="structureReview" :key="`${documentId}/${versionId}/${currentRun.id}`" :document-id="documentId" :version-id="versionId" :kind="kind" :source-sha256="version.sha256" :source-text="output.markdown" :extraction-run-id="currentRun.id" @source-unavailable="diagnosisSourceUnavailable" />
  </template>
  <t-dialog :visible="!scopeChanged && confirmCancel" header="确认取消本次解析？" :close-btn="operation !== 'cancel'" :close-on-esc-keydown="operation !== 'cancel'" :close-on-overlay-click="false" :confirm-btn="{ content: operation === 'cancel' ? '正在确认取消' : '取消本次解析', theme: 'danger', loading: operation === 'cancel', disabled: operation === 'cancel' }" :cancel-btn="{ content: '继续任务', disabled: operation === 'cancel' }" @confirm="cancelRun" @cancel="closeCancel" @close="closeCancel"><p>取消不会删除原件。只有服务端确认后才显示“已取消”；远端进程是否立即终止取决于自托管服务。需要重试时会创建新的尝试，不覆盖本次历史。</p></t-dialog>
</template>

<style scoped>
.extraction-service, .extraction-source, .extraction-results { margin-bottom: 22px; }
.extraction-inline { display: flex; gap: 10px; flex-wrap: wrap; align-items: center; }
.extraction-service .career-notice { margin-top: 16px; }
.extraction-source-summary { margin-top: 20px; font-size: var(--app-text-sm); overflow-wrap: anywhere; }
.extraction-source-summary details { color: var(--c-muted); }
.extraction-source-summary summary { cursor: pointer; }
.extraction-task-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 22px; margin-bottom: 22px; align-items: start; }
.extraction-history { list-style: none; margin: 0; padding: 0; }
.extraction-history li + li { margin-top: 10px; }
.extraction-history button { display: flex; flex-direction: column; gap: 4px; text-align: left; width: 100%; border: 1px solid var(--c-line); background: var(--c-soft); border-radius: var(--app-radius-md); color: var(--c-text); padding: 14px; overflow-wrap: anywhere; }
.extraction-history .active button { border-color: var(--c-brand); background: var(--c-brand-soft); }
.extraction-facts { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 7px 15px; font-size: var(--app-text-sm); margin-top: 20px; }
.extraction-facts dt { color: var(--c-muted); }
.extraction-facts dd { margin: 0; overflow-wrap: anywhere; }
.extraction-events { list-style: none; margin: 20px 0; padding: 0; font-size: var(--app-text-xs); color: var(--c-muted); }
.extraction-events li { display: flex; gap: 15px; justify-content: space-between; border-left: 2px solid var(--c-line); padding: 5px 0 5px 12px; }
.extraction-output-grid { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); gap: 24px; }
.extraction-original { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; font-size: var(--app-text-sm); background: var(--c-soft); border: 1px solid var(--c-line); border-radius: var(--app-radius-md); padding: 18px; max-height: 720px; overflow: auto; line-height: 1.8; }
.extraction-original mark { background: var(--c-brand-soft); color: var(--c-text); outline: 2px solid var(--c-brand); }
.extraction-evidence { list-style: none; margin: 18px 0; padding: 0; }
.extraction-evidence li { margin-bottom: 10px; }
.extraction-evidence button { display: flex; flex-direction: column; gap: 8px; text-align: left; width: 100%; padding: 12px; background: var(--c-surface); color: var(--c-text); border: 1px solid var(--c-line); border-radius: var(--app-radius-md); font-size: var(--app-text-sm); overflow-wrap: anywhere; }
.extraction-evidence button.selected { border-color: var(--c-brand); background: var(--c-brand-soft); }
.extraction-evidence strong, .extraction-evidence small { font-size: var(--app-text-xs); color: var(--c-muted); }
@media (max-width: 1000px) { .extraction-task-grid, .extraction-output-grid { grid-template-columns: 1fr; } }
</style>
