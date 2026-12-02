<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowRight, ArrowUpRight, FileCheck2, PenLine, LoaderCircle, Download, RefreshCw, Check, KeyRound } from '@lucide/vue'
import type { ApprovedVersion, RagDocument, Settings } from '../../../shared/contracts'
import { api, downloadFile, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
import { useTask } from '../lib/useTask'
import TaskPanel from '../components/TaskPanel.vue'
const route = useRoute(), router = useRouter()
const resumes = ref<RagDocument[]>([]), jobs = ref<RagDocument[]>([]), settings = ref<Settings | null>(null)
const resumeId = ref(typeof route.query.resume === 'string' ? route.query.resume : ''), jobId = ref(typeof route.query.job === 'string' ? route.query.job : '')
const instructions = ref(''), sendConsent = ref(false), approveConsent = ref(false), edited = ref(''), approvedTitle = ref(''), boundResumeId = ref(resumeId.value)
const loading = ref(false), approving = ref(false), error = ref(''), approvalError = ref(''), feedback = ref(''), versions = ref<ApprovedVersion[]>([]), downloading = ref('')
const { task, backgroundTask, submitting, cancelling, reading, retryable, active, error: taskError, start, refresh, cancel, openBackgroundTask } = useTask(['rewrite'])
const provider = computed(() => settings.value?.providers.find(item => item.id === settings.value?.preferences.providerId))
const model = computed(() => provider.value?.models.find(item => item.id === settings.value?.preferences.modelId))
const connected = computed(() => !!provider.value?.configured && !!provider.value?.enabled && !!settings.value?.preferences.allowAi)
const locked = computed(() => active.value || submitting.value)
let alive = true, controller: AbortController | undefined, lastEditableTask = '', lastBoundTask = ''
watch([resumeId, jobId, instructions], () => { sendConsent.value = false })
watch(() => [settings.value?.preferences.revision, provider.value?.revision], () => { sendConsent.value = false })
watch(resumeId, () => { void loadVersions() })
watch(() => [route.query.resume, route.query.job], () => {
  resumeId.value = typeof route.query.resume === 'string' ? route.query.resume : ''
  jobId.value = typeof route.query.job === 'string' ? route.query.job : ''
  approveConsent.value = false
})
watch([() => task.value?.id, resumes, jobs], () => {
  const current = task.value
  if (!current) { boundResumeId.value = ''; lastBoundTask = ''; return }
  const original = resumes.value.find(item => current.documentIds?.includes(item.id))
  if (original) {
    boundResumeId.value = original.id
    if (lastBoundTask !== current.id) {
      resumeId.value = original.id; jobId.value = jobs.value.find(item => current.documentIds?.includes(item.id))?.id ?? ''; lastBoundTask = current.id
    }
  } else if (!current.documentIds) boundResumeId.value = typeof route.query.resume === 'string' ? route.query.resume : ''
  else boundResumeId.value = ''
})
watch(() => [task.value?.id, task.value?.status], () => {
  if (task.value?.status === 'succeeded' && task.value.id !== lastEditableTask) {
    lastEditableTask = task.value.id; edited.value = task.value.output; approveConsent.value = false
    const original = resumes.value.find(item => item.id === boundResumeId.value)
    approvedTitle.value = `${original?.title || '我的简历'} · 优化稿`
  }
})
watch(edited, () => { approveConsent.value = false })
async function load() {
  controller?.abort(); controller = new AbortController(); const request = controller
  loading.value = true; error.value = ''
  try {
    const [r, j, s] = await Promise.all([api<{ documents: RagDocument[] }>('/api/documents?kind=resume', { signal: request.signal }), api<{ documents: RagDocument[] }>('/api/documents?kind=job', { signal: request.signal }), api<Settings>('/api/settings', { signal: request.signal })])
    if (alive && !request.signal.aborted) { resumes.value = r.documents; jobs.value = j.documents; settings.value = s; await loadVersions() }
  } catch (cause) { if (alive && !request.signal.aborted) error.value = errorMessage(cause) }
  finally { if (alive && !request.signal.aborted) loading.value = false }
}
async function loadVersions() {
  const id = resumeId.value
  if (!id) { versions.value = []; return }
  try { const result = await api<{ versions: ApprovedVersion[] }>(`/api/approved?resumeId=${encodeURIComponent(id)}`); if (alive && id === resumeId.value) versions.value = result.versions }
  catch (cause) { if (alive && id === resumeId.value) approvalError.value = errorMessage(cause) }
}
async function generate() {
  if (!sendConsent.value || !connected.value || !resumeId.value || !jobId.value || locked.value) return
  if (edited.value.trim() && !window.confirm('重新生成会替换这份尚未批准的编辑内容。需要先保存批准稿吗？选择取消可以返回继续保存。')) return
  boundResumeId.value = resumeId.value; feedback.value = ''; approvalError.value = ''; approveConsent.value = false
  await router.replace({ query: { ...route.query, resume: resumeId.value, job: jobId.value } })
  const message = `请根据所选岗位，优化所选简历的表达。保留真实经历、职责和已经提供的事实，不编造公司、学历、资格、数字或结果。信息不足时在文末列出待补充问题。请返回可编辑的完整 Markdown 简历内容，简洁清楚，适合后续由用户确认后导出。${instructions.value.trim() ? `\n我的具体要求：${instructions.value.trim()}` : ''}`
  const result = await start({ kind: 'rewrite', message, documentIds: [resumeId.value, jobId.value], expectedPreferencesRevision: settings.value?.preferences.revision ?? 0, expectedProviderRevision: provider.value?.revision ?? 0 })
  if (result) {
    sendConsent.value = false; approveConsent.value = false
    if (result.status === 'succeeded') { edited.value = result.output; lastEditableTask = result.id; approvedTitle.value = `${resumes.value.find(item => item.id === boundResumeId.value)?.title || '我的简历'} · 优化稿` }
    else { edited.value = ''; lastEditableTask = '' }
  }
}
async function approve() {
  if (!approveConsent.value || approving.value || locked.value || !task.value || task.value.status !== 'succeeded' || !edited.value.trim() || !approvedTitle.value.trim() || !boundResumeId.value) return
  approving.value = true; approvalError.value = ''; feedback.value = ''
  try {
    const version = await api<ApprovedVersion>('/api/approved', { method: 'POST', body: JSON.stringify({ resumeId: boundResumeId.value, taskId: task.value.id, title: approvedTitle.value.trim(), content: edited.value }) })
    if (alive) { feedback.value = `已保存为第 ${version.version} 份批准稿，原件未改动。`; approveConsent.value = false; await loadVersions() }
  } catch (cause) { if (alive) approvalError.value = errorMessage(cause) }
  finally { if (alive) approving.value = false }
}
async function exportVersion(version: ApprovedVersion, format: 'md' | 'pdf' | 'docx') {
  if (downloading.value) return
  downloading.value = `${version.id}/${format}`; approvalError.value = ''
  try { await downloadFile(`/api/approved/${encodeURIComponent(version.id)}/export?format=${format}`, `${version.title}.${format}`) }
  catch (cause) { if (alive) approvalError.value = errorMessage(cause) }
  finally { if (alive) downloading.value = '' }
}
onMounted(load); onUnmounted(() => { alive = false; controller?.abort() })
</script>
<template>
  <div><header class="page-header"><div><p class="eyebrow">YOUR WORDS, A LITTLE CLEARER</p><h1>简历优化</h1><p>对照目标岗位，把经历表达得更清楚。每条建议，都由你决定。</p></div><button class="button secondary small" :disabled="loading" @click="load"><RefreshCw :size="14"/>刷新资料与连接</button></header>
    <ol class="rewrite-steps"><li><b>01</b><span>选择简历与岗位</span></li><li><b>02</b><span>核对资料并生成</span></li><li><b>03</b><span>编辑、确认与导出</span></li></ol><p v-if="error" class="error" role="alert">{{ error }}</p>
    <section class="card"><div class="card-heading"><div><h2>这次，想打磨哪份简历？</h2><p>只选本次需要的资料。原件保留，AI 建议会单独生成。</p></div><PenLine :size="22" :stroke-width="1.3"/></div><div v-if="loading && !settings" class="loading-state"><LoaderCircle class="spin" :size="17"/>正在读取资料与个人配置…</div><form v-else @submit.prevent="generate"><div class="form-grid"><div class="field"><label for="rewrite-resume">简历</label><select id="rewrite-resume" v-model="resumeId" :disabled="locked" required><option value="">选择一份简历</option><option v-for="document in resumes" :key="document.id" :value="document.id" :disabled="document.status !== 'ready'">{{ document.title }}{{ document.status !== 'ready' ? '（处理中或未就绪）' : '' }}</option></select><small v-if="!resumes.length"><RouterLink to="/resumes?upload=1">先导入一份简历 →</RouterLink></small></div><div class="field"><label for="rewrite-job">目标岗位</label><select id="rewrite-job" v-model="jobId" :disabled="locked" required><option value="">选择目标岗位</option><option v-for="document in jobs" :key="document.id" :value="document.id" :disabled="document.status !== 'ready'">{{ document.title }}{{ document.company ? ` · ${document.company}` : '' }}{{ document.status !== 'ready' ? '（尚未就绪）' : '' }}</option></select><small v-if="!jobs.length"><RouterLink to="/jobs?new=1">先添加一个目标岗位 →</RouterLink></small></div></div><div class="field"><label for="rewrite-instructions">还有什么想特别强调的？（选填）</label><textarea id="rewrite-instructions" v-model="instructions" rows="3" :disabled="locked" maxlength="5000" placeholder="例如：突出项目里的个人贡献，表达更精炼；不增加没有依据的数据。"/></div><div v-if="!connected" class="notice"><KeyRound :size="15"/><span>先在 <RouterLink to="/settings/api-keys">API Key 设置</RouterLink>连接自己的模型，并开启 AI 发送许可。</span></div><div class="disclosure"><strong>本次发送给 {{ provider?.name || '尚未选择的服务商' }} · {{ model?.name || settings?.preferences.modelId || '未选择模型' }}</strong><span v-if="provider?.custom" class="provider-address">{{ provider.baseUrl }}</span><br/>资料：{{ resumes.find(item => item.id === resumeId)?.title || '未选择简历' }}；{{ jobs.find(item => item.id === jobId)?.title || '未选择岗位' }}。系统会读取所选资料的文字用于这次改写；调用使用你自己的 Key。</div><label class="consent"><input v-model="sendConsent" type="checkbox" :disabled="locked || !connected"/><span>我已核对所选资料，同意将本次问题及所需资料文字发送给上方服务商生成建议。费用由我的模型账户承担。</span></label><div class="form-actions"><span class="fine-print grow">建议不会覆盖原件，未确认的信息请自行核实。</span><button class="button" :disabled="locked || !connected || !sendConsent || !resumeId || !jobId"><LoaderCircle v-if="locked" class="spin" :size="15"/>{{ locked ? '正在生成' : '生成改写建议' }}<ArrowRight v-if="!locked" :size="15"/></button></div></form></section>
    <TaskPanel :task="task" :background-task="backgroundTask" :error="taskError" :retryable="retryable" :reading="reading" :cancelling="cancelling" :hide-output="task?.status === 'succeeded'" @cancel="cancel" @refresh="refresh()" @open-background="openBackgroundTask"/>
    <section v-if="task?.status === 'succeeded'" class="card rewrite-editor"><div class="card-heading"><div><h2>把建议改成你认可的表达</h2><p>下面的内容可以编辑。核对事实，再确认保存为批准稿。</p></div><FileCheck2 :size="22" :stroke-width="1.3"/></div><p v-if="!boundResumeId" class="notice">当前任务缺少原简历关联，请从上方重新选择简历并生成，再保存批准稿。</p><div class="field"><label for="approved-title">批准稿名称</label><input id="approved-title" v-model="approvedTitle" maxlength="120" :disabled="approving"/></div><div class="field"><label for="approved-content">建议内容（Markdown 纯文本）</label><textarea id="approved-content" v-model="edited" class="rewrite-content" rows="22" :disabled="approving"/></div><label class="consent"><input v-model="approveConsent" type="checkbox" :disabled="approving"/><span>我已核对这份内容中的经历、职责、数字与资格，确认保存为我的批准稿。</span></label><div class="form-actions"><button class="button" :disabled="approving || locked || !approveConsent || !edited.trim() || !approvedTitle.trim() || !boundResumeId" @click="approve"><LoaderCircle v-if="approving" class="spin" :size="15"/><Check v-else :size="15"/>确认并保存批准稿</button></div></section>
    <p v-if="feedback" class="success" role="status">{{ feedback }}</p><p v-if="approvalError" class="error" role="alert">{{ approvalError }}</p><section class="card approved-history"><div class="card-heading"><div><h2>已确认的稿件</h2><p>原件与批准稿分开保存。导出的是你确认的内容。</p></div><button class="icon-button" aria-label="刷新批准稿列表" @click="loadVersions"><RefreshCw :size="16"/></button></div><div v-if="!versions.length" class="approved-empty"><FileCheck2 :size="26" :stroke-width="1.2"/><p>确认一份改写内容后，就可以在这里下载。</p></div><article v-for="version in versions" :key="version.id" class="approved-version"><div><h3>{{ version.title }}</h3><p>第 {{ version.version }} 版 · {{ formatDate(version.createdAt) }}</p></div><div class="row"><button v-for="format in ['md', 'docx', 'pdf'] as const" :key="format" class="button secondary small" :disabled="!!downloading" @click="exportVersion(version, format)"><LoaderCircle v-if="downloading === `${version.id}/${format}`" class="spin" :size="12"/><Download v-else :size="12"/>{{ format.toUpperCase() }}</button></div></article><p class="fine-print">导出会重新排版，不能保证还原上传文件的视觉样式。请在投递前检查分页与内容。</p></section>
  </div>
</template>
<style scoped>
.rewrite-steps{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:15px;list-style:none;margin:0 0 24px;padding:15px 19px;border:1px solid var(--line);border-radius:9px;background:var(--surface);font-size:var(--text-control)}.rewrite-steps li{display:flex;align-items:center;gap:11px}.rewrite-steps b{font-family:Georgia,serif;font-size:var(--text-caption);font-weight:400;color:var(--primary)}.rewrite-steps span{color:var(--muted)}.rewrite-editor,.approved-history{margin-top:24px}.rewrite-content{min-height:430px;font-family:var(--sans);font-size:var(--text-body);line-height:1.85;max-inline-size:var(--reading-max)}.approved-empty{display:flex;gap:14px;align-items:center;padding:16px 0;color:var(--muted)}.approved-empty svg{color:var(--accent)}.approved-empty p{font-size:var(--text-body);margin:0}.approved-version{display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:15px;padding:19px 0;border-top:1px solid var(--line)}.approved-version h3{font-size:var(--text-title-sm);margin-bottom:4px}.approved-version p{font-size:var(--text-secondary);color:var(--muted);margin:0}.approved-version .row{gap:7px}.approved-version .button{font-size:var(--text-control)}
@media(max-width:650px){.rewrite-steps{gap:9px;font-size:var(--text-control);padding:13px}.rewrite-steps li{gap:7px;align-items:flex-start}.approved-version>.row{width:100%;justify-content:space-between}.approved-version .row .button{flex:1}.rewrite-content{min-height:370px}}
</style>
