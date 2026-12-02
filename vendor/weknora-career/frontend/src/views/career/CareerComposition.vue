<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import * as api from '@/api/career'
import type { CareerComposition, CareerCompositionSummary, CareerCompositionRevision } from '@/types/career'
import type { ConfirmedBlock } from '@/components/career/compositionBlocks'
import CareerGenerationHistory from '@/components/career/CareerGenerationHistory.vue'
import CareerApprovedHistory from '@/components/career/CareerApprovedHistory.vue'
import CareerProposalReview from '@/components/career/CareerProposalReview.vue'
import type { CareerGenerationRun as GenerationRun } from '@/types/careerGeneration'
import CareerGenerationRun from '@/components/career/CareerGenerationRun.vue'
import { opaqueRunID } from '@/components/career/generationRun'
import CareerGenerationPanel from '@/components/career/CareerGenerationPanel.vue'
import CareerRewritePanel from '@/components/career/CareerRewritePanel.vue'
import CareerRewriteReview from '@/components/career/CareerRewriteReview.vue'
import type {RewriteOpaqueReceipt,RewriteApprovalReceipt} from '@/types/careerRewrite'
import type {LegacyGenerationRecovery} from '@/components/career/generationDisclosure'
import CareerCompositionBlocks from '@/components/career/CareerCompositionBlocks.vue'
import CareerMatchSourcePicker from './CareerMatchSourcePicker.vue'
import CareerScopeNotice from './CareerScopeNotice.vue'
import { useCareerScope } from './useCareerScope'
import { latestRead, requireSuccess } from './state'
import { documentIntent, documentTime } from './documents'
import { loadMatchSource, type MatchSource } from './matchSource'
import { compositionError, originalGroups, toEditorBlocks, toWireBlocks, validateComposition } from './composition'
const resume = ref<MatchSource | null>(null), job = ref<MatchSource | null>(null)
const rows = ref<CareerCompositionSummary[]>([]), total = ref(0), offset = ref(0), loading = ref(false), listError = ref('')
const current = ref<CareerComposition | null>(null), boundResume = ref<MatchSource | null>(null), boundJob = ref<MatchSource | null>(null)
const revisions = ref<CareerCompositionRevision[]>([]), historyTotal = ref(0), historyOffset = ref(0), historyLoading = ref(false), historyError = ref('')
const route = useRoute(), router = useRouter()
const observedRun = ref<GenerationRun | null>(null), proposalBlocking = ref(false), proposalDirty = ref(false)
const rewriteGenerationBlocking=ref(false),rewriteReviewBlocking=ref(false),rewriteDirty=ref(false),rewriteReceipt=ref<RewriteOpaqueReceipt|null>(null),rewriteApprovalReceipt=ref<RewriteApprovalReceipt|null>(null),legacyRecovery=ref<LegacyGenerationRecovery|null>(null),legacyApprovalRecovery=ref<{run_id:string;revision:number;key:string}|null>(null)
const rewritePending=computed(()=>rewriteGenerationBlocking.value||rewriteReviewBlocking.value)
const rewriteBlocked=computed(()=>rewritePending.value||rewriteDirty.value||!!rewriteReceipt.value||!!rewriteApprovalReceipt.value||!!legacyRecovery.value||!!legacyApprovalRecovery.value)
function discardRewriteRecovery(){if(busy.value||generationBlocking.value||proposalBlocking.value||rewritePending.value)return;if(window.confirm('原发送或批准可能已执行。这里只放弃本页恢复标识，不撤回服务器操作；后续必须独立预览和确认。继续？')){rewriteReceipt.value=null;rewriteApprovalReceipt.value=null;legacyRecovery.value=null;legacyApprovalRecovery.value=null;clearPrivate()}}
function observeRun(run: GenerationRun | null) { if (scope.ensureCurrent()) observedRun.value = run && run.id === knownRunId.value ? run : null }
const knownRunId = ref(opaqueRunID(route.query.generation_run)), runLinkError = ref('')
watch(() => route.query.generation_run, value => { if (scope.ensureCurrent()) { observedRun.value = null; knownRunId.value = opaqueRunID(value) } })
function selectHistoricalRun(id: string) { if (!dirty.value && !proposalDirty.value && canLeave()) rememberRun(id) }
function rememberRun(id: string) {
  if (!scope.ensureCurrent() || !opaqueRunID(id)) return
  observedRun.value = null; knownRunId.value = id; runLinkError.value = ''
  void router.replace({ query: { ...route.query, generation_run: id }, hash: route.hash }).catch(() => { if (scope.ensureCurrent()) runLinkError.value = '已知任务编号已保留，但地址栏恢复链接未更新。请保留本页显示的编号；不要重复提交。' })
}
const generationBlocking = ref(false)
const busy = ref(false), historical = ref(false), error = ref(''), feedback = ref(''), dirty = ref(false), valid = ref(false), draft = ref<ConfirmedBlock[]>([])
const listRead = latestRead(), itemRead = latestRead(), historyRead = latestRead(), intent = documentIntent()
let epoch = 0, mounted = true
const { guard: scope, changed: scopeChanged, reload } = useCareerScope(clearPrivate)
const groups = computed(() => boundResume.value ? originalGroups(boundResume.value) : [])
const savedBlocks = computed(() => current.value?.boundary_review ? toEditorBlocks(current.value.boundary_review.blocks) : undefined)
const sourceKey = computed(() => current.value ? JSON.stringify([current.value.id, current.value.revision, current.value.basis]) : '')
function clearPrivate() { rewriteGenerationBlocking.value=false;rewriteReviewBlocking.value=false;rewriteDirty.value=false;observedRun.value = null; proposalBlocking.value = false; proposalDirty.value = false; knownRunId.value = ''; runLinkError.value = ''; epoch++; listRead.cancel(); itemRead.cancel(); historyRead.cancel(); intent.reset(); resume.value = null; job.value = null; current.value = null; boundResume.value = null; boundJob.value = null; rows.value = []; total.value = 0; offset.value = 0; revisions.value = []; historyTotal.value = 0; historyOffset.value = 0; loading.value = false; historyLoading.value = false; busy.value = false; generationBlocking.value = false; dirty.value = false; valid.value = false; draft.value = []; historical.value = false; error.value = ''; listError.value = ''; historyError.value = ''; feedback.value = '' }
// epoch 同时重建两个来源选择器，清除它们各自缓存的原文和在途读取。
function sourceUnavailable() { clearPrivate(); error.value = '来源或访问身份已不可用，已清除本页原文、审阅、批准历史及下载状态。请重新核对来源与登录状态后刷新。' }
function canLeave() { if (!scope.ensureCurrent()) return true; if (busy.value || rewritePending.value || generationBlocking.value || proposalBlocking.value) return false; return (!(dirty.value || proposalDirty.value || rewriteDirty.value || !!rewriteReceipt.value || !!rewriteApprovalReceipt.value || !!legacyRecovery.value || !!legacyApprovalRecovery.value) || window.confirm('有未保存的边界或建议选择，确认放弃？')) }
function selected(kind: 'resume' | 'job', value: MatchSource | null) { if (!scope.ensureCurrent() || busy.value || rewriteBlocked.value || generationBlocking.value || proposalBlocking.value || proposalDirty.value) return; if (kind === 'resume') resume.value = value; else job.value = value }
function changed(value: { blocks: ConfirmedBlock[]; dirty: boolean; valid: boolean }) { if (!scope.ensureCurrent() || busy.value || rewriteBlocked.value || generationBlocking.value || proposalBlocking.value || proposalDirty.value || historical.value) return; draft.value = value.blocks; dirty.value = value.dirty; valid.value = value.valid }
function apply(value: CareerComposition, r: MatchSource, j: MatchSource, history = false) { current.value = value; boundResume.value = r; boundJob.value = j; historical.value = history; dirty.value = false; valid.value = false; draft.value = []; error.value = '' }
async function loadList(next = offset.value) {
  if (!scope.ensureCurrent() || loading.value) return
  const req = listRead.start(); loading.value = true; listError.value = ''
  try { const result = requireSuccess(await api.listCareerCompositions(scope, next, req.signal)); if (req.isCurrent() && scope.ensureCurrent()) { rows.value = result.data; total.value = result.total; offset.value = next } }
  catch (e) { if (req.isCurrent() && scope.ensureCurrent()) listError.value = compositionError(e) }
  finally { if (req.isCurrent() && scope.ensureCurrent()) loading.value = false }
}
async function loadHistory(next = historyOffset.value) {
  if (!scope.ensureCurrent() || !current.value || historyLoading.value) return
  const id = current.value.id, req = historyRead.start(); historyLoading.value = true; historyError.value = ''
  try { const result = requireSuccess(await api.listCareerCompositionRevisions(scope, id, next, req.signal)); if (req.isCurrent() && scope.ensureCurrent() && current.value?.id === id) { revisions.value = result.data; historyTotal.value = result.total; historyOffset.value = next } }
  catch (e) { if (req.isCurrent() && scope.ensureCurrent()) historyError.value = compositionError(e) }
  finally { if (req.isCurrent() && scope.ensureCurrent()) historyLoading.value = false }
}
async function open(id: string, revision?: number) {
  if (!scope.ensureCurrent() || !canLeave()) return
  historyRead.cancel(); historyLoading.value = false; revisions.value = []; historyError.value = ''; historyTotal.value = 0; historyOffset.value = 0
  const req = itemRead.start(), cycle = epoch; busy.value = true; error.value = ''; feedback.value = ''
  try {
    const value = requireSuccess(await api.getCareerComposition(scope, id, revision, req.signal)).data
    if (value.id !== id || (revision !== undefined && value.revision !== revision)) throw new Error('wrong composition')
    const [r, j] = await Promise.all([loadMatchSource(scope, 'resume', value.basis.resume.structure_id, value.basis.resume.revision, req.signal), loadMatchSource(scope, 'job', value.basis.job.structure_id, value.basis.job.revision, req.signal)])
    if (!validateComposition(value, r, j)) throw new Error('invalid pinned composition')
    if (mounted && cycle === epoch && req.isCurrent() && scope.ensureCurrent()) { apply(value, r, j, revision !== undefined); await loadHistory(0) }
  } catch (e) { if (mounted && cycle === epoch && req.isCurrent() && scope.ensureCurrent()) error.value = compositionError(e) }
  finally { if (mounted && cycle === epoch && req.isCurrent() && scope.ensureCurrent()) busy.value = false }
}
async function create() {
  if (!scope.ensureCurrent() || !resume.value || !job.value || !canLeave()) return
  const r = resume.value, j = job.value, cycle = epoch
  const body = { resume_structure_id: r.structure.id, resume_revision: r.structure.revision, job_structure_id: j.structure.id, job_revision: j.structure.revision }
  const key = intent.forInput(JSON.stringify(body)); busy.value = true; error.value = ''; feedback.value = ''
  try { const value = requireSuccess(await api.createCareerComposition(scope, { ...body, idempotency_key: key })).data
    if (!validateComposition(value, r, j)) throw new Error('invalid composition')
    if (mounted && cycle === epoch && scope.ensureCurrent()) { historyRead.cancel(); historyLoading.value = false; apply(value, r, j); intent.reset(); feedback.value = '已保存固定来源基线；没有调用模型或优化原文。'; await loadList(0); await loadHistory(0) }
  } catch (e) { if (mounted && cycle === epoch && scope.ensureCurrent()) error.value = compositionError(e, true) }
  finally { if (mounted && cycle === epoch && scope.ensureCurrent()) busy.value = false }
}
async function save() {
  if (!scope.ensureCurrent() || busy.value || rewriteBlocked.value || generationBlocking.value || proposalBlocking.value || proposalDirty.value || historical.value || !current.value || !boundResume.value || !boundJob.value || !valid.value || !dirty.value) return
  const previous = current.value, r = boundResume.value, j = boundJob.value, cycle = epoch, submitted = toWireBlocks(draft.value)
  busy.value = true; error.value = ''; feedback.value = ''
  try { const value = requireSuccess(await api.saveCareerComposition(scope, previous.id, previous.revision, submitted)).data
    if (value.id !== previous.id || value.revision !== previous.revision + 1 || !validateComposition(value, r, j) || JSON.stringify(toWireBlocks(toEditorBlocks(value.boundary_review?.blocks || []))) !== JSON.stringify(submitted)) throw new Error('invalid saved boundary')
    if (mounted && cycle === epoch && scope.ensureCurrent()) { apply(value, r, j); feedback.value = '边界已保存为不可变新修订；并非事实验证或模型发送授权。'; await loadList(); await loadHistory(0) }
  } catch (e) { if (mounted && cycle === epoch && scope.ensureCurrent()) error.value = compositionError(e, true) }
  finally { if (mounted && cycle === epoch && scope.ensureCurrent()) busy.value = false }
}
async function remove() {
  if (!scope.ensureCurrent() || busy.value || rewriteBlocked.value || generationBlocking.value || proposalBlocking.value || proposalDirty.value || historical.value || !current.value || !window.confirm('删除此编排草稿及历史？简历与 JD 原件保留；这不清除备份或已下载副本。')) return
  const value = current.value, cycle = epoch; busy.value = true; error.value = ''
  try { requireSuccess(await api.deleteCareerComposition(scope, value.id, value.revision)); if (mounted && cycle === epoch && scope.ensureCurrent()) { itemRead.cancel(); historyRead.cancel(); current.value = null; boundResume.value = null; boundJob.value = null; dirty.value = false; draft.value = []; revisions.value = []; feedback.value = '编排草稿已删除，原件保留。'; await loadList(0) } }
  catch (e) { if (mounted && cycle === epoch && scope.ensureCurrent()) error.value = compositionError(e, true) }
  finally { if (mounted && cycle === epoch && scope.ensureCurrent()) busy.value = false }
}
function beforeUnload(event: BeforeUnloadEvent) { if (scope.ensureCurrent() && (dirty.value || busy.value || rewriteBlocked.value || generationBlocking.value || proposalBlocking.value || proposalDirty.value)) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(canLeave); onBeforeRouteUpdate(canLeave)
onMounted(() => { void loadList(0); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { mounted = false; clearPrivate(); window.removeEventListener('beforeunload', beforeUnload) })
</script>
<template>
  <template v-if="scopeChanged"><CareerScopeNotice @reload="reload"/><p v-if="rewriteReceipt||rewriteApprovalReceipt||legacyRecovery||legacyApprovalRecovery">私人正文已清除；仅保留原意向 / 运行 {{ rewriteReceipt?.intentID||rewriteApprovalReceipt?.runID||legacyRecovery?.intent_id||legacyApprovalRecovery?.run_id }}，不跨身份重新提交。重新加载会丢弃本地恢复标识。</p></template>
  <div v-else class="composition-page">
    <header><p class="career-eyebrow">固定来源 · 人工边界审阅</p><h1>简历优化准备</h1><p>保存个人编排基线，确认公司、职位、日期和成果属于同一个完整块。</p></header>
    <p class="career-notice">来源基线与边界审阅可独立使用。AI 编排受服务端能力与单次明确同意控制；成功生成的完整块排序建议可逐块接受 / 拒绝并保存批准版本；可下载人工确认内容编排稿的 DOCX 或新排版 PDF，不是完整简历。PDF 不还原原文件版式；文字改写是下方独立操作，需另选目标、基线和单次发送同意；模型建议语义未核实，接受不证明事实或资格。边界确认不是事实核验或发送授权。</p>
    <p v-if="runLinkError" role="status">{{ runLinkError }}</p>
    <CareerGenerationRun v-if="knownRunId" :run-id="knownRunId" :scope="scope" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" @state="observeRun" @source-unavailable="sourceUnavailable" />
    <CareerProposalReview v-if="observedRun?.status === 'succeeded' && observedRun.has_proposal && observedRun.id === knownRunId && observedRun.operation!=='rewrite'" :key="knownRunId" :run-id="knownRunId" :scope="scope" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" @blocking="proposalBlocking = $event" @dirty="proposalDirty = $event" @recovery="legacyApprovalRecovery=$event" @source-unavailable="sourceUnavailable" />
    <CareerRewriteReview v-if="observedRun?.operation==='rewrite'&&observedRun.status==='succeeded'&&observedRun.has_proposal&&observedRun.id===knownRunId" :key="`rewrite-review-${knownRunId}`" :run="observedRun" :scope="scope" :scope-key="scopeChanged?'':'current-guarded-scope'" :recovery="rewriteApprovalReceipt" @blocking="rewriteReviewBlocking=$event" @dirty="rewriteDirty=$event" @receipt="rewriteApprovalReceipt=$event" @source-unavailable="sourceUnavailable"/>
    <p v-if="rewriteReceipt||rewriteApprovalReceipt||legacyRecovery||legacyApprovalRecovery" role="alert">本页保留原请求恢复标识：{{ rewriteReceipt?.intentID||rewriteApprovalReceipt?.runID||legacyRecovery?.intent_id||legacyApprovalRecovery?.run_id }}。结果未知不表示未执行，不自动重新发送或批准。<button :disabled="rewritePending||generationBlocking||proposalBlocking||busy" @click="discardRewriteRecovery">核对后明确放弃本页恢复标识（不改服务器）</button></p>
    <p v-if="proposalBlocking" role="status">建议审阅正在保存或批准结果未知，暂不能切换资料或离开；请先核对原请求结果，避免重复批准。</p>
    <p class="career-help">刷新后只能通过地址栏的任务编号恢复状态读取。如果提交结果未知且没有任务编号，请勿将刷新当成重试或重新授权发送。</p>
    <div :key="epoch" class="composition-sources"><CareerMatchSourcePicker kind="resume" :locked="busy || rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty" allow-unconfirmed @selected="selected('resume', $event)" /><CareerMatchSourcePicker kind="job" :locked="busy || rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty" allow-unconfirmed @selected="selected('job', $event)" /></div>
    <button class="career-button" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy || !resume || !job" @click="create">创建固定来源基线（不生成内容）</button>
    <p v-if="error" class="career-error" role="alert">{{ error }}</p><p v-if="feedback" class="career-notice" role="status">{{ feedback }}</p>
    <section class="career-panel"><h2>我的编排草稿</h2><button class="career-link-button" :disabled="loading" @click="loadList()">刷新列表</button><p v-if="loading" role="status">读取中…</p><p v-if="listError" class="career-error">{{ listError }}</p><p v-if="!loading && !listError && !error && !rows.length">暂无草稿，可选择已有私有结构化材料创建。未确认材料也可保存基线，但不能允许移动。</p>
      <ul><li v-for="row in rows" :key="row.id"><button class="career-link-button" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy" @click="open(row.id)">{{ row.id.slice(0, 8) }} · r{{ row.revision }} · {{ row.stage === 'baseline' ? '原序基线' : '人工边界已保存' }} · {{ documentTime(row.updated_at) }}</button></li></ul>
      <button v-if="offset" class="career-link-button" :disabled="loading" @click="loadList(Math.max(0, offset - 20))">上一页</button><button v-if="offset + rows.length < total" class="career-link-button" :disabled="loading" @click="loadList(offset + 20)">下一页</button>
    </section>
    <section v-if="current && boundResume && boundJob" class="career-panel">
      <h2>编排 r{{ current.revision }}{{ historical ? ' · 历史只读' : '' }}</h2>
      <p>简历 {{ boundResume.title }} · 结构 r{{ current.basis.resume.revision }}；岗位 {{ boundJob.title }} · 结构 r{{ current.basis.job.revision }}</p>
      <p v-if="current.review_state.resume_changed || current.review_state.job_changed" class="career-notice">来源已出现新修订。本草稿保留原固定快照，不自动迁移边界；如需新来源，请另建基线。</p>
      <details><summary>固定来源与原文（文字显示，不执行 HTML）</summary><p class="composition-evidence">{{ JSON.stringify(current.basis, null, 2) }}</p><h3>简历提取全文</h3><pre>{{ boundResume.text }}</pre><h3>JD 全文</h3><pre>{{ boundJob.text }}</pre><p>提取可能不完整；完整原件请到简历管理核对。人工提供或改写的条目不是原文事实证明。</p></details>
      <CareerCompositionBlocks :key="sourceKey" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" :source-key="sourceKey" :groups="groups" :saved-blocks="savedBlocks" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy || historical" @change="changed" />
      <div class="composition-actions"><button class="career-button" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy || historical || !dirty || !valid" @click="save">保存边界新修订</button><button class="career-link-button" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy" @click="open(current.id)">重新加载最新（确认放弃草稿）</button><button class="career-link-button" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy || historical" @click="remove">删除草稿及历史</button></div>
      <p class="career-help">保存冲突或结果未知时保留本地草稿；请核对最新修订，不自动重发写入。保存边界不改变原文顺序。</p>
      <CareerRewritePanel :scope="scope" :scope-key="scopeChanged?'':'current-guarded-scope'" :composition="current" :resume-text="boundResume.text" :requirements="boundJob.structure.claims" :observed-run="observedRun" :recovery="rewriteReceipt" :disabled="generationBlocking||proposalBlocking||proposalDirty||rewriteReviewBlocking||rewriteDirty||busy||historical||dirty||!current.boundary_review||current.review_state.resume_changed||current.review_state.job_changed" @blocking="rewriteGenerationBlocking=$event" @run-known="rememberRun" @receipt="rewriteReceipt=$event" @source-unavailable="sourceUnavailable"/>
      <CareerGenerationPanel :scope="scope" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" :source-key="sourceKey" :composition-id="current.id" :revision="current.revision" :disabled="rewriteBlocked || proposalBlocking || proposalDirty || busy || historical || dirty || !current.boundary_review || current.review_state.resume_changed || current.review_state.job_changed" @blocking="generationBlocking = $event" @recovery="legacyRecovery=$event" @run-known="rememberRun" />
      <CareerGenerationHistory :composition-id="current.id" :current-boundary-revision="current.revision" :scope="scope" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" :disabled="dirty || busy || rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty" @selected="selectHistoricalRun" />
      <CareerApprovedHistory operation="rewrite" :composition-id="current.id" :scope="scope" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" @source-unavailable="sourceUnavailable" />
      <CareerApprovedHistory :composition-id="current.id" :scope="scope" :scope-key="scopeChanged ? '' : 'current-guarded-scope'" @source-unavailable="sourceUnavailable" />
      <h3>不可变修订历史</h3><button class="career-link-button" :disabled="historyLoading || busy || rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty" @click="loadHistory()">刷新历史</button><p v-if="historyLoading" role="status">读取历史中…</p><p v-if="historyError" class="career-error">{{ historyError }}</p><ul><li v-for="revision in revisions" :key="revision.revision"><button class="career-link-button" :disabled="rewriteBlocked || generationBlocking || proposalBlocking || proposalDirty || busy" @click="open(current.id, revision.revision)">r{{ revision.revision }} · {{ documentTime(revision.created_at) }} · {{ revision.stage === 'baseline' ? '基线' : '边界审阅' }}</button></li></ul>
      <button v-if="historyOffset" class="career-link-button" :disabled="historyLoading" @click="loadHistory(Math.max(0, historyOffset - 20))">上一页历史</button><button v-if="historyOffset + revisions.length < historyTotal" class="career-link-button" :disabled="historyLoading" @click="loadHistory(historyOffset + 20)">下一页历史</button>
    </section>
  </div>
</template>
<style scoped>
.composition-page { display: grid; gap: 24px; min-width: 0; }
.career-panel { background: var(--c-surface); border: 1px solid var(--c-line); border-radius: var(--app-radius-lg); padding: 24px; min-width: 0; }
.career-button { background: var(--c-brand); color: var(--c-bg); border: 0; border-radius: var(--app-radius-md); padding: 12px 18px; cursor: pointer; font: inherit; }
.career-button:disabled { opacity: .55; cursor: not-allowed; }
.composition-sources { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 24px; }
.composition-actions { display: flex; gap: 16px; flex-wrap: wrap; }
pre, .composition-evidence { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; }
@media (max-width: 760px) { .composition-sources { grid-template-columns: 1fr; } }
</style>
