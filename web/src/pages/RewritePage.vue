<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { ArrowRight, ArrowUpRight, FileCheck2, PenLine, LoaderCircle, Download, RefreshCw, Check, KeyRound, Eye, History } from '@lucide/vue'
import type { ApprovedVersion, RagDocument, Settings, Task } from '../../../shared/contracts'
import { api, ApiError, downloadFile, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
import { useTask, type ConfirmedScope } from '../lib/useTask'
import { takeIntent } from '../lib/aiIntent'
import AiDisclosure from '../components/AiDisclosure.vue'
import { composeRewriteDraft, createRewriteDiff, validReviewContext } from '../lib/rewriteReview'
import type { RewriteDiff, RewriteReviewContext } from '../lib/rewriteReview'
import TaskPanel from '../components/TaskPanel.vue'
import RewriteReview from '../components/RewriteReview.vue'

const route = useRoute(), router = useRouter()
const resumes = ref<RagDocument[]>([]), jobs = ref<RagDocument[]>([]), settings = ref<Settings | null>(null)
const resumeId = ref(typeof route.query.resume === 'string' ? route.query.resume : ''), jobId = ref(typeof route.query.job === 'string' ? route.query.job : '')
const instructions = ref(''), sendConsent = ref<ConfirmedScope | null>(null), approveConsent = ref(false), edited = ref(''), approvedTitle = ref(''), boundResumeId = ref('')
const preparing = ref(false), draftNotice = ref('')
watch([() => route.query.intent, () => route.query.message], ([intent, message]) => {
  if (route.query.task) return
  const text = typeof intent === 'string' ? takeIntent(intent) : typeof message === 'string' ? message : undefined
  draftNotice.value = typeof intent === 'string' && !text ? '预填内容已失效，请从原页面重新进入或手动填写。' : ''
  if (text) instructions.value = text
}, { immediate: true })
const loading = ref(false), approving = ref(false), error = ref(''), approvalError = ref(''), feedback = ref(''), versions = ref<ApprovedVersion[]>([]), downloading = ref(''), historyLoading = ref(false)
const review = ref<RewriteReviewContext | null>(null), diff = ref<RewriteDiff | null>(null), adopted = ref(new Set<string>()), reviewLoading = ref(false), reviewError = ref('')
const historyPreview = ref<ApprovedVersion | null>(null), loadedHistory = ref<ApprovedVersion | null>(null), pendingRestore = ref<ApprovedVersion | null>(null)
const savedContent = ref<{ taskId: string; content: string; title: string } | null>(null)
const { task, backgroundTask, submitting, cancelling, reading, retryable, active, error: taskError, start, refresh, cancel, openBackgroundTask } = useTask(['rewrite'])
const provider = computed(() => settings.value?.providers.find(item => item.id === settings.value?.preferences.providerId))
const model = computed(() => provider.value?.models.find(item => item.id === settings.value?.preferences.modelId))
const connected = computed(() => !!provider.value?.configured && !!provider.value?.enabled && !!settings.value?.preferences.allowAi)
const locked = computed(() => active.value || submitting.value || approving.value || preparing.value)
const composed = computed(() => diff.value ? composeRewriteDraft(diff.value, adopted.value) : review.value?.resume.text || '')
const manuallyEdited = computed(() => !!review.value && edited.value !== composed.value)
const draftDirty = computed(() => !!review.value && (edited.value !== review.value.resume.text || adopted.value.size > 0 || !!loadedHistory.value || approvedTitle.value !== defaultTitle(review.value.resume.title)))
const hasUnsavedDraft = computed(() => {
  const saved = savedContent.value
  return draftDirty.value && !(saved && saved.taskId === review.value?.taskId && saved.content === edited.value && saved.title === approvedTitle.value)
})
const reviewMissingInCatalog = computed(() => !!review.value && !resumes.value.some(document => document.id === review.value?.resume.id))
const currentReview = computed(() => !!review.value && review.value.taskId === task.value?.id)
const canApprove = computed(() => currentReview.value && task.value?.status === 'succeeded' && review.value?.status === 'succeeded' && !locked.value && !reviewLoading.value && !reviewError.value && !!edited.value.trim() && edited.value.length <= 100000 && !!approvedTitle.value.trim() && !!boundResumeId.value)
let alive = true, controller: AbortController | undefined, reviewController: AbortController | undefined, historyController: AbortController | undefined
let reviewEpoch = 0, historyEpoch = 0, lastSelectorTask = '', startingReplacement = false
let approvalIntent = { signature: '', clientId: '' }
const allowedReplacements = new Set<string>()

function defaultTitle(value: string) { return Array.from(value).slice(0, 50).join('') + ' · 优化稿' }
function clearPrivateReview() {
  reviewEpoch++; historyEpoch++; reviewController?.abort(); historyController?.abort()
  review.value = null; diff.value = null; adopted.value = new Set(); edited.value = ''; approvedTitle.value = ''; boundResumeId.value = ''
  versions.value = []; historyPreview.value = null; loadedHistory.value = null; pendingRestore.value = null; approveConsent.value = false; savedContent.value = null; approvalIntent = { signature: '', clientId: '' }; allowedReplacements.clear()
}
function denied(cause: unknown) {
  if (cause instanceof ApiError && ([401, 403].includes(cause.status) || cause.code === 'scope_changed')) { clearPrivateReview(); resumes.value = []; jobs.value = []; return true }
  return false
}
function permitReplacement(target?: string): boolean {
  if (approving.value) return false
  if (hasUnsavedDraft.value && !window.confirm('切换会替换当前尚未确认保存的草稿。要先保留当前草稿吗？选择取消返回继续编辑。')) return false
  if (target) allowedReplacements.add(target)
  return true
}
function canLeave() { return !approving.value && (!hasUnsavedDraft.value || window.confirm('有尚未确认保存的简历草稿，离开会丢失本页修改。继续离开？')) }
onBeforeRouteLeave(to => to.name === 'auth' || canLeave())
onBeforeRouteUpdate((to, from) => {
  if (to.query.task === from.query.task) return
  const target = typeof to.query.task === 'string' ? to.query.task : undefined
  if (startingReplacement) { if (target) allowedReplacements.add(target); return true }
  return permitReplacement(target)
})
watch([resumeId, jobId, instructions], () => { sendConsent.value = null })
watch(() => [settings.value?.preferences.revision, provider.value?.revision], () => { sendConsent.value = null })
watch([edited, approvedTitle], () => { approveConsent.value = false; approvalIntent = { signature: '', clientId: '' } }, { flush: 'sync' })
watch(resumeId, () => { historyPreview.value = null; void loadVersions() })
watch(() => [route.query.resume, route.query.job], () => {
  resumeId.value = typeof route.query.resume === 'string' ? route.query.resume : ''
  jobId.value = typeof route.query.job === 'string' ? route.query.job : ''
  approveConsent.value = false
})
watch([() => task.value?.id, resumes, jobs], () => {
  const current = task.value
  if (!current || current.id === lastSelectorTask || startingReplacement) return
  const original = resumes.value.find(item => current.documentIds?.includes(item.id))
  if (original) { resumeId.value = original.id; jobId.value = jobs.value.find(item => current.documentIds?.includes(item.id))?.id || ''; lastSelectorTask = current.id }
})
watch(() => [task.value?.id, task.value?.status], () => {
  const current = task.value
  if (!current) { reviewEpoch++; reviewController?.abort(); reviewLoading.value = false; return }
  if (pendingRestore.value && pendingRestore.value.taskId !== current.id) pendingRestore.value = null
  if (startingReplacement) allowedReplacements.add(current.id)
  if (review.value?.taskId === current.id && current.status !== 'succeeded') { review.value = { ...review.value, status: current.status }; return }
  if (review.value?.taskId !== current.id || review.value.status !== current.status) void loadReview()
})

async function load() {
  controller?.abort(); controller = new AbortController(); const request = controller
  loading.value = true; error.value = ''
  try {
    const [r, j, s] = await Promise.all([api<{ documents: RagDocument[] }>('/api/documents?kind=resume', { signal: request.signal }), api<{ documents: RagDocument[] }>('/api/documents?kind=job', { signal: request.signal }), api<Settings>('/api/settings', { signal: request.signal })])
    if (alive && !request.signal.aborted) { resumes.value = r.documents; jobs.value = j.documents; settings.value = s; await loadVersions() }
  } catch (cause) { if (alive && !request.signal.aborted) { error.value = errorMessage(cause); denied(cause) } }
  finally { if (alive && !request.signal.aborted) loading.value = false }
}
async function loadVersions() {
  historyController?.abort(); historyController = new AbortController(); const request = historyController, epoch = ++historyEpoch, id = resumeId.value
  versions.value = []; approvalError.value = ''
  if (!id) { historyLoading.value = false; return }
  historyLoading.value = true
  try {
    const result = await api<{ versions: ApprovedVersion[] }>(`/api/approved?resumeId=${encodeURIComponent(id)}`, { signal: request.signal })
    if (alive && !request.signal.aborted && epoch === historyEpoch && id === resumeId.value) versions.value = result.versions.filter(version => version.resumeId === id)
  } catch (cause) { if (alive && !request.signal.aborted && epoch === historyEpoch) { approvalError.value = errorMessage(cause); denied(cause) } }
  finally { if (alive && !request.signal.aborted && epoch === historyEpoch) historyLoading.value = false }
}
function installReview(value: RewriteReviewContext): boolean {
  const previous = review.value, same = previous?.taskId === value.taskId && previous.resume.versionId === value.resume.versionId && previous.resume.textSha256 === value.resume.textSha256
  if (!same && hasUnsavedDraft.value && !allowedReplacements.has(value.taskId)) { reviewError.value = '新任务已读到，当前草稿仍保留。请明确载入新任务后再替换。'; return false }
  if (same && previous.proposal.text !== value.proposal.text && adopted.value.size > 0 && hasUnsavedDraft.value) { reviewError.value = '任务建议发生变化，当前手工草稿已保留。请先核对原始结果。'; return false }
  const changedProposal = !same || previous.proposal.text !== value.proposal.text
  const prepared = value.proposal.text === null ? null : createRewriteDiff(value.resume.text, value.proposal.text)
  review.value = value; diff.value = prepared; boundResumeId.value = value.resume.id
  if (lastSelectorTask !== value.taskId && !startingReplacement) {
    const queryResume = typeof route.query.resume === 'string' ? route.query.resume : ''
    if (!resumeId.value || resumeId.value === queryResume) resumeId.value = value.resume.id
    lastSelectorTask = value.taskId
  }
  if (!same) { adopted.value = new Set(); edited.value = value.resume.text; approvedTitle.value = defaultTitle(value.resume.title); loadedHistory.value = null; savedContent.value = null; approveConsent.value = false }
  else if (changedProposal) adopted.value = new Set()
  allowedReplacements.delete(value.taskId)
  if (pendingRestore.value?.taskId === value.taskId && pendingRestore.value.resumeId === value.resume.id) {
    const version = pendingRestore.value; pendingRestore.value = null; applyHistoricalDraft(version)
  }
  return true
}
async function loadReview(explicit = false) {
  const current = task.value
  if (!current || !alive) return
  if (explicit && review.value?.taskId !== current.id && !permitReplacement(current.id)) return
  reviewController?.abort(); reviewController = new AbortController(); const request = reviewController, epoch = ++reviewEpoch, id = current.id
  reviewLoading.value = true; reviewError.value = ''
  try {
    const value = await api<unknown>(`/api/ai/tasks/${encodeURIComponent(id)}/rewrite-review`, { signal: request.signal })
    if (!alive || request.signal.aborted || epoch !== reviewEpoch || task.value?.id !== id) return
    if (!validReviewContext(value, id)) throw new ApiError('invalid_review_source', 502, '冻结原文返回信息不完整，未创建对比草稿。')
    installReview(value)
  } catch (cause) { if (alive && !request.signal.aborted && epoch === reviewEpoch) { reviewError.value = errorMessage(cause); denied(cause) } }
  finally { if (alive && !request.signal.aborted && epoch === reviewEpoch) reviewLoading.value = false }
}
function chooseChange(id: string, adopt: boolean) {
  if (!currentReview.value || locked.value || task.value?.status !== 'succeeded' || !diff.value?.changes.some(change => change.id === id)) return
  if (manuallyEdited.value && !window.confirm('这会按逐项选择重新组成草稿，覆盖当前手工编辑或载入的旧稿。继续？')) return
  const next = new Set(adopted.value)
  if (adopt) next.add(id); else next.delete(id)
  adopted.value = next; loadedHistory.value = null; edited.value = composeRewriteDraft(diff.value, next)
}
const rewriteMessage = computed(() => {
  const requestInstructions = instructions.value.trim()
  return `请根据所选岗位优化简历表达，保留已提供的真实事实，不编造公司、学历、资格、数字或结果。只返回 JSON 对象 {"resumeMarkdown":"完整简历的 Markdown 正文","notes":["需要补充或核对的信息"]}，notes可为空。说明和问题只能放notes，不要混进resumeMarkdown；不要加代码围栏或开场说明。${requestInstructions ? `\n我的具体要求：${requestInstructions}` : ''}`
})
async function generate() {
  if (!sendConsent.value || !connected.value || !resumeId.value || !jobId.value || locked.value || !permitReplacement()) return
  const selectedResume = resumeId.value, selectedJob = jobId.value, scope = sendConsent.value, message = rewriteMessage.value
  const expectedPreferencesRevision = settings.value?.preferences.revision ?? 0, expectedProviderRevision = provider.value?.revision ?? 0
  startingReplacement = true; preparing.value = true; feedback.value = ''; approvalError.value = ''; approveConsent.value = false; pendingRestore.value = null
  try {
    await router.replace({ query: { ...route.query, resume: selectedResume, job: selectedJob } })
    const result = await start({ kind: 'rewrite', message, documentIds: [selectedResume, selectedJob], ...scope, expectedPreferencesRevision, expectedProviderRevision })
    if (result) { allowedReplacements.add(result.id); sendConsent.value = null; void loadReview() }
  } finally { startingReplacement = false; preparing.value = false }
}
async function approve() {
  if (!canApprove.value || !approveConsent.value || !review.value || !task.value) return
  const source = review.value
  const input = { resumeId: source.resume.id, taskId: source.taskId, title: approvedTitle.value.trim(), content: edited.value }
  const signature = JSON.stringify(input)
  if (signature !== approvalIntent.signature) approvalIntent = { signature, clientId: crypto.randomUUID() }
  const body = { ...input, clientId: approvalIntent.clientId }
  approving.value = true; approvalError.value = ''; feedback.value = ''
  try {
    const version = await api<ApprovedVersion>('/api/approved', { method: 'POST', body: JSON.stringify(body) })
    if (!alive || review.value?.taskId !== source.taskId || edited.value !== input.content) return
    approvalIntent = { signature: '', clientId: '' }; feedback.value = `已保存第 ${version.version} 版批准稿。`; approveConsent.value = false
    loadedHistory.value = null
    // Saved content is still editable; only unchanged saved state should be considered clean.
    review.value = { ...source }; historyPreview.value = version
    savedContent.value = { taskId: source.taskId, content: edited.value, title: approvedTitle.value }
    if (resumeId.value === source.resume.id) await loadVersions()
  } catch (cause) { if (alive) { approvalError.value = errorMessage(cause); denied(cause) } }
  finally { if (alive) approving.value = false }
}
function applyHistoricalDraft(version: ApprovedVersion) {
  adopted.value = new Set(); edited.value = version.content; approvedTitle.value = version.title; loadedHistory.value = version; approveConsent.value = false; savedContent.value = null
}
async function restoreVersion(version: ApprovedVersion) {
  if (locked.value || !permitReplacement(version.taskId)) return
  feedback.value = ''; approvalError.value = ''; pendingRestore.value = version
  if (review.value?.taskId === version.taskId && review.value.resume.id === version.resumeId && task.value?.id === version.taskId) { applyHistoricalDraft(version); pendingRestore.value = null; return }
  startingReplacement = true
  try {
    await router.replace({ query: { ...route.query, task: version.taskId, resume: version.resumeId } })
    if (task.value?.id === version.taskId) void loadReview()
  } finally { startingReplacement = false }
}
async function exportVersion(version: ApprovedVersion, format: 'md' | 'pdf' | 'docx') {
  if (downloading.value) return
  downloading.value = `${version.id}/${format}`; approvalError.value = ''
  try { await downloadFile(`/api/approved/${encodeURIComponent(version.id)}/export?format=${format}`, `${version.title}.${format}`) }
  catch (cause) { if (alive) approvalError.value = errorMessage(cause) }
  finally { if (alive) downloading.value = '' }
}
function beforeUnload(event: BeforeUnloadEvent) { if (hasUnsavedDraft.value || approving.value) { event.preventDefault(); event.returnValue = '' } }
onMounted(() => { void load(); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { alive = false; controller?.abort(); clearPrivateReview(); window.removeEventListener('beforeunload', beforeUnload) })
</script>
<template>
  <div class="rewrite-page"><header class="page-header"><div><h1>简历优化</h1><p>选择简历和岗位，逐项对照改写建议，再确认导出。</p></div><button class="button secondary small" :disabled="loading || approving" @click="load"><RefreshCw :size="16"/>刷新资料与连接</button></header>
    <section class="card"><div class="card-heading"><div><h2>这次，想打磨哪份简历？</h2><p>只选本次需要的资料。原件保留，AI 建议会单独生成。</p></div><PenLine :size="22" :stroke-width="1.3"/></div><div v-if="loading && !settings" class="loading-state"><LoaderCircle class="spin" :size="17"/>正在读取资料与个人配置…</div><form v-else @submit.prevent="generate"><div class="form-grid"><div class="field"><label for="rewrite-resume">简历</label><select id="rewrite-resume" v-model="resumeId" :disabled="locked" required><option value="">选择一份简历</option><option v-if="review && reviewMissingInCatalog" :value="review.resume.id">{{ review.resume.title }}（任务绑定来源）</option><option v-for="document in resumes" :key="document.id" :value="document.id" :disabled="document.status !== 'ready'">{{ document.title }}{{ document.status !== 'ready' ? '（处理中或未就绪）' : '' }}</option></select><small v-if="!resumes.length"><RouterLink to="/resumes?upload=1">先导入一份简历 →</RouterLink></small></div><div class="field"><label for="rewrite-job">目标岗位</label><select id="rewrite-job" v-model="jobId" :disabled="locked" required><option value="">选择目标岗位</option><option v-for="document in jobs" :key="document.id" :value="document.id" :disabled="document.status !== 'ready'">{{ document.title }}{{ document.company ? ` · ${document.company}` : '' }}{{ document.status !== 'ready' ? '（尚未就绪）' : '' }}</option></select><small v-if="!jobs.length"><RouterLink to="/jobs?new=1">先添加一个目标岗位 →</RouterLink></small></div></div><div class="field"><label for="rewrite-instructions">还有什么想特别强调的？（选填）</label><textarea id="rewrite-instructions" v-model="instructions" rows="3" :disabled="locked" maxlength="11600" placeholder="例如：突出项目里的个人贡献，表达更精炼；不增加没有依据的数据。"/></div><div v-if="!connected" class="notice"><KeyRound :size="15"/><span>先在 <RouterLink to="/settings/api-keys">API Key 设置</RouterLink>连接自己的模型，并开启 AI 发送许可。</span></div><div class="disclosure"><strong>本次发送给 {{ provider?.name || '尚未选择的服务商' }} · {{ model?.name || settings?.preferences.modelId || '未选择模型' }}</strong><span v-if="provider?.custom" class="provider-address">{{ provider.baseUrl }}</span><br/>资料：{{ resumes.find(item => item.id === resumeId)?.title || (review?.resume.id === resumeId ? review.resume.title : '未选择简历') }}；{{ jobs.find(item => item.id === jobId)?.title || '未选择岗位' }}。</div>
      <p v-if="draftNotice" class="notice">{{ draftNotice }}</p>
      <AiDisclosure :key="task?.id || 'new'" kind="rewrite" :document-ids="[resumeId, jobId].filter(Boolean)" :message="rewriteMessage"
        :disabled="locked || loading" :connected="connected" :preferences-revision="settings?.preferences.revision" :provider-revision="provider?.revision" @confirm="sendConsent = $event"/>
      <div class="form-actions"><span class="fine-print grow">建议不会覆盖原件，未确认的信息请自行核实。</span><button class="button" :disabled="locked || !connected || !sendConsent || !resumeId || !jobId"><LoaderCircle v-if="locked" class="spin" :size="15"/>{{ locked ? '正在生成' : '生成改写建议' }}<ArrowRight v-if="!locked" :size="15"/></button></div></form></section>

    <TaskPanel :task="task" :background-task="backgroundTask" :error="taskError" :retryable="retryable" :reading="reading" :cancelling="cancelling" :hide-output="currentReview && task?.status === 'succeeded'" @cancel="cancel" @refresh="refresh()" @open-background="openBackgroundTask"/>
    <p v-if="reviewLoading" class="loading-state" role="status"><LoaderCircle class="spin" :size="18"/>正在读取任务绑定的原文版本…</p><div v-if="reviewError" class="error" role="alert">{{ reviewError }} <button class="text-button" :disabled="reviewLoading" @click="loadReview(true)">重新读取冻结原文</button></div>
    <section v-if="review" class="card rewrite-editor">
      <p v-if="!currentReview" class="notice">当前草稿属于先前任务，已保留；载入当前任务的冻结原文后才能切换。</p>
      <RewriteReview :context="review" :diff="diff" :adopted="adopted" :disabled="locked || !currentReview || task?.status !== 'succeeded' || reviewLoading" @choose="chooseChange"/>
      <details v-if="currentReview && task?.output" class="rewrite-raw"><summary>查看原始模型结果（只读）</summary><pre>{{ task.output }}</pre></details>
      <div class="divider"/><div class="card-heading"><div><h2>确认草稿</h2><p>{{ manuallyEdited ? '包含手工编辑；再次改变逐项选择前会请你确认。' : '按当前选择组成，尚未采用的修改继续保留原文。' }}</p></div><FileCheck2 :size="22" :stroke-width="1.3"/></div>
      <p v-if="loadedHistory" class="notice">已载入「{{ loadedHistory.title }}」第 {{ loadedHistory.version }} 版。旧批准稿保持不变，确认保存会另存新版本。</p>
      <div class="field"><label for="approved-title">批准稿名称</label><input id="approved-title" v-model="approvedTitle" maxlength="120" :disabled="locked || !currentReview"/></div>
      <div class="field"><label for="approved-content">确认草稿（默认保留原文，可手动编辑）</label><textarea id="approved-content" v-model="edited" class="rewrite-content" rows="20" :disabled="locked || !currentReview || task?.status !== 'succeeded'"/><small>{{ edited.length.toLocaleString() }} / 100,000 字符</small></div>
      <p v-if="edited.length > 100000" class="error">草稿超过保存上限。原文未截断，请手工缩减后再确认。</p>
      <label class="consent"><input v-model="approveConsent" type="checkbox" :disabled="!canApprove"/><span>我已核对草稿中的经历、职责、数字与资格，确认保存这份内容。</span></label>
      <div class="form-actions"><button class="button" :disabled="!canApprove || !approveConsent" @click="approve"><LoaderCircle v-if="approving" class="spin" :size="16"/><Check v-else :size="16"/>确认并保存批准稿</button></div>
    </section>
    <p v-if="feedback" class="success" role="status">{{ feedback }}</p><p v-if="approvalError" class="error" role="alert">{{ approvalError }}</p>
    <section class="card approved-history"><div class="card-heading"><div><h2>已确认的稿件</h2><p>可以查看、载入旧稿，或打开模板排版。旧版本不会被覆盖。</p></div><button class="icon-button" aria-label="刷新批准稿列表" :disabled="historyLoading" @click="loadVersions"><RefreshCw :size="17" :class="{ spin: historyLoading }"/></button></div>
      <p v-if="historyLoading" class="loading-state" role="status"><LoaderCircle class="spin" :size="17"/>读取批准稿…</p><div v-else-if="!versions.length" class="approved-empty"><FileCheck2 :size="26" :stroke-width="1.2"/><p>{{ resumeId ? '这份简历还没有批准稿。' : '先选择简历，再查看已确认的稿件。' }}</p></div>
      <article v-for="version in versions" :key="version.id" class="approved-version"><div><h3>{{ version.title }}</h3><p>第 {{ version.version }} 版 · {{ formatDate(version.createdAt) }}</p></div><div class="row"><button class="button secondary small" @click="historyPreview = version"><Eye :size="15"/>查看</button><button class="button secondary small" :disabled="locked || reviewLoading" @click="restoreVersion(version)"><History :size="15"/>载入为草稿</button><RouterLink class="button secondary small" :to="{ path: '/templates', query: { approved: version.id } }">模板排版<ArrowUpRight :size="15"/></RouterLink><button v-for="format in ['md', 'docx', 'pdf'] as const" :key="format" class="button secondary small" :disabled="!!downloading" @click="exportVersion(version, format)"><LoaderCircle v-if="downloading === `${version.id}/${format}`" class="spin" :size="14"/><Download v-else :size="14"/>{{ format.toUpperCase() }}</button></div></article>
      <section v-if="historyPreview" class="approved-preview" aria-labelledby="approved-preview-title"><header><div><h3 id="approved-preview-title">{{ historyPreview.title }} · 第 {{ historyPreview.version }} 版</h3><p>已保存内容，只读查看</p></div><button class="text-button" @click="historyPreview = null">关闭查看</button></header><pre>{{ historyPreview.content }}</pre><div class="row"><button class="button secondary small" :disabled="locked || reviewLoading" @click="restoreVersion(historyPreview)">载入为草稿</button><RouterLink class="button secondary small" :to="{ path: '/templates', query: { approved: historyPreview.id } }">打开模板排版<ArrowUpRight :size="15"/></RouterLink></div></section>
    </section>
  </div>
</template>
<style scoped>
.rewrite-page{min-width:0}.rewrite-editor,.approved-history{margin-top:1.5rem}.rewrite-content{min-height:26rem;font-family:var(--sans);font-size:var(--text-body);line-height:1.85;max-inline-size:var(--reading-max)}.approved-empty{display:flex;gap:.875rem;align-items:center;padding:1rem 0;color:var(--muted)}.approved-empty>svg{color:var(--accent)}.approved-empty>p{font-size:var(--text-body);margin:0}.approved-version{display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:1rem;padding:1.25rem 0;border-top:1px solid var(--line)}.approved-version h3{font-size:var(--text-title-sm);margin-bottom:.25rem}.approved-version p{font-size:var(--text-secondary);color:var(--muted);margin:0}.approved-version .row{gap:.5rem}.approved-version .button{font-size:var(--text-control)}.rewrite-raw{font-size:var(--text-secondary);margin:1rem 0;color:var(--muted)}.rewrite-raw>summary{padding:.625rem 0;min-height:2.75rem}.rewrite-raw pre,.approved-preview>pre{font:inherit;font-size:var(--text-body);line-height:1.85;white-space:pre-wrap;overflow-wrap:anywhere;padding:1rem;background:var(--soft);border:1px solid var(--line);border-radius:8px;max-height:32rem;max-inline-size:var(--reading-max);overflow:auto}.approved-preview{border:1px solid var(--line);border-radius:10px;background:var(--canvas);padding:1.25rem;margin-top:1rem;min-width:0}.approved-preview>header{display:flex;justify-content:space-between;align-items:flex-start;gap:1rem}.approved-preview h3{font-size:var(--text-title-sm);margin:0 0 .375rem}.approved-preview p{font-size:var(--text-secondary);color:var(--muted);margin:0}.approved-preview .row{margin-top:1rem}
@media(max-width:650px){.approved-version>.row{width:100%}.approved-version .row .button{flex:1}.rewrite-content{min-height:23rem}.approved-preview{padding:1rem}.approved-preview>header{flex-wrap:wrap}}
</style>
