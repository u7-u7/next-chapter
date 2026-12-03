<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { MessagesSquare, AudioLines, Plus, Send, LoaderCircle, ArrowUpRight, ChevronDown, FileText, Sparkles, ClipboardCheck } from '@lucide/vue'
import type { RagDocument, Session, Settings } from '../../../shared/contracts'
import type { SessionSummary, HistoryPage } from '../../../shared/workspace-history'
import { api, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
import { useTask } from '../lib/useTask'
import TaskPanel from '../components/TaskPanel.vue'
const props = defineProps<{ kind: 'chat' | 'interview' }>()
const isInterview = computed(() => props.kind === 'interview'), route = useRoute(), router = useRouter()
const sessions = ref<SessionSummary[]>([]), session = ref<Session | null>(null), sessionId = ref(typeof route.query.session === 'string' ? route.query.session : '')
const documents = ref<RagDocument[]>([]), selectedIds = ref<string[]>([]), settings = ref<Settings | null>(null), message = ref(''), consent = ref(false)
const loading = ref(false), error = ref(''), sessionLoading = ref(false), textarea = ref<HTMLTextAreaElement | null>(null)
const { task, backgroundTask, submitting, cancelling, reading, retryable, active, error: taskError, start, refresh, cancel, clear, openBackgroundTask } = useTask(isInterview.value ? ['interview', 'review'] : ['chat'])
const provider = computed(() => settings.value?.providers.find(item => item.id === settings.value?.preferences.providerId))
const model = computed(() => provider.value?.models.find(item => item.id === settings.value?.preferences.modelId))
const connected = computed(() => !!provider.value?.configured && !!provider.value?.enabled && !!settings.value?.preferences.allowAi)
const removing = ref(false), historyLoading = ref(false), historyCursor = ref<string|null>(null), historyError = ref('')
const locked = computed(() => submitting.value || active.value || removing.value)
const unavailable = computed(() => locked.value || loading.value || sessionLoading.value || (!!sessionId.value && session.value?.id !== sessionId.value) || (!!route.query.task && !task.value))
const canReview = computed(() => session.value?.kind === 'interview' && session.value.canReview === true)
let historyController: AbortController | undefined
const hasMessages = computed(() => !!session.value?.messages.length)
const taskAlreadyInMessages = computed(() => !!task.value?.output && session.value?.messages.some(item => item.role === 'assistant' && item.content === task.value?.output))
const selectedNames = computed(() => selectedIds.value.map(id => documents.value.find(item => item.id === id)?.title || '已关联的资料'))
const starter = '请根据我选中的简历和目标岗位开始一次模拟面试。先问一个开场问题，之后根据我的回答逐步追问。每次只问一个问题，不替我回答；未提供资料时，从通用项目表达问题开始。'
let alive = true, controller: AbortController | undefined, sessionController: AbortController | undefined
watch([message, selectedIds], () => { consent.value = false }, { deep: true })
watch(() => [settings.value?.preferences.revision, provider.value?.revision], () => { consent.value = false })
function applyJobIntent() {
  if (sessionId.value || typeof route.query.task === 'string' || typeof route.query.job !== 'string') return
  const job = documents.value.find(item => item.id === route.query.job && item.kind === 'job' && item.status === 'ready')
  if (job) selectedIds.value = [...selectedIds.value.filter(id => documents.value.some(item => item.id === id && item.kind === 'resume')), job.id]
}
watch(() => route.query.job, applyJobIntent)
watch(() => route.query.session, value => {
  const id = typeof value === 'string' ? value : ''
  if (id === sessionId.value) return
  sessionController?.abort(); sessionLoading.value = false; session.value = null; sessionId.value = id; selectedIds.value = []; message.value = ''; consent.value = false
  if (!route.query.task) clear()
  if (id) void loadSession(id)
})
watch(() => [task.value?.id, task.value?.status], async () => {
  const status = task.value?.status
  if (!task.value?.sessionId || !alive) return
  sessionId.value = task.value.sessionId
  if (status !== 'queued' && status !== 'running') { await loadSession(task.value.sessionId); await loadSessions() }
})
async function loadSessions(append = false) {
  if (append && (!historyCursor.value || historyLoading.value)) return
  historyController?.abort()
  const request = new AbortController(); historyController = request; historyLoading.value = true; historyError.value = ''
  const query = new URLSearchParams({ kind: props.kind })
  if (append && historyCursor.value) query.set('beforeId', historyCursor.value)
  try {
    const result = await api<HistoryPage<SessionSummary>>('/api/sessions/history?' + query, { signal: request.signal })
    if (!alive || request.signal.aborted) return
    const prior = append ? sessions.value : [], seen = new Set(prior.map(item => item.id))
    sessions.value = [...prior, ...result.items.filter(item => !seen.has(item.id))]; historyCursor.value = result.nextCursor
  } catch (cause) { if (alive && !request.signal.aborted) historyError.value = errorMessage(cause) }
  finally { if (!request.signal.aborted) historyLoading.value = false }
}
async function load() {
  controller?.abort(); controller = new AbortController(); const request = controller
  loading.value = true; error.value = ''
  try {
    const [r, j, s] = await Promise.all([api<{ documents: RagDocument[] }>('/api/documents?kind=resume', { signal: request.signal }), api<{ documents: RagDocument[] }>('/api/documents?kind=job', { signal: request.signal }), api<Settings>('/api/settings', { signal: request.signal })])
    if (!alive || request.signal.aborted) return
    documents.value = [...r.documents, ...j.documents]; settings.value = s; applyJobIntent()
    await loadSessions(); if (sessionId.value) await loadSession(sessionId.value)
  } catch (cause) { if (alive && !request.signal.aborted) error.value = errorMessage(cause) }
  finally { if (alive && !request.signal.aborted) loading.value = false }
}
async function loadSession(id: string) {
  sessionController?.abort(); sessionController = new AbortController(); const request = sessionController
  sessionLoading.value = true
  try {
    const value = await api<Session>(`/api/sessions/${encodeURIComponent(id)}`, { signal: request.signal })
    if (!alive || request.signal.aborted) return
    if (value.kind !== props.kind) { error.value = '这段记录属于另一种对话，请从对应页面打开。'; return }
    session.value = value; sessionId.value = value.id; selectedIds.value = value.documentIds; error.value = ''
    if (value.activeTaskId && !route.query.task) await router.replace({ query: { ...route.query, session: value.id, task: value.activeTaskId } })
  } catch (cause) { if (alive && !request.signal.aborted) error.value = errorMessage(cause) }
  finally { if (alive && !request.signal.aborted) sessionLoading.value = false }
}
async function chooseSession(id: string) {
  if (locked.value || (message.value.trim() && !window.confirm('切换对话会清除尚未发送的文字，继续吗？'))) return
  clear(); message.value = ''; consent.value = false; session.value = null; sessionId.value = id; error.value = ''
  await router.replace({ query: { session: id } }); await loadSession(id)
}
async function newSession() {
  if (locked.value || (message.value.trim() && !window.confirm('新建对话会清除尚未发送的文字，继续吗？'))) return
  sessionController?.abort(); sessionLoading.value = false; clear(); session.value = null; sessionId.value = ''; selectedIds.value = []; message.value = ''; consent.value = false; error.value = ''
  await router.replace({ query: {} }); nextTick(() => textarea.value?.focus())
}
async function removeCurrent() {
  const current = session.value
  if (!current || unavailable.value || !window.confirm('删除这段会话及其问答和复盘记录？此操作无法撤销。')) return
  removing.value = true; error.value = ''
  try {
    await api('/api/sessions/' + encodeURIComponent(current.id), { method: 'DELETE', body: JSON.stringify({ expectedUpdatedAt: current.updatedAt }) })
    if (!alive) return
    clear(); session.value = null; sessionId.value = ''; message.value = ''; consent.value = false; selectedIds.value = []
    await router.replace({ query: {} }); await loadSessions()
  } catch (cause) { if (alive) error.value = errorMessage(cause) }
  finally { removing.value = false }
}
async function send(review = false) {
  if (unavailable.value || !connected.value || !consent.value || (review && !canReview.value)) return
  const content = review ? '请根据本次完整模拟面试对话，复盘我的表达：列出回答中已经体现的优点、具体不足、可改进的回答结构和下一步练习。引用我的真实回答，不编造经历，不给出录用概率。' : message.value.trim() || (isInterview.value && !hasMessages.value ? starter : '')
  if (!content) return
  const result = await start({ kind: review ? 'review' : props.kind, message: content, documentIds: [...selectedIds.value], ...(sessionId.value ? { sessionId: sessionId.value } : {}), expectedPreferencesRevision: settings.value?.preferences.revision ?? 0, expectedProviderRevision: provider.value?.revision ?? 0 })
  if (result) { if (!review) message.value = ''; consent.value = false; if (result.sessionId) { sessionId.value = result.sessionId; await router.replace({ query: { ...route.query, session: result.sessionId } }); await loadSession(result.sessionId); await loadSessions() } }
}
function sourceLink(id?: string, version?: string) {
  const document = documents.value.find(item => item.id === id)
  if (!document || !version) return null
  return { path: document.kind === 'resume' ? '/resumes' : '/jobs', query: { document: id, version } }
}
function prompt(value: string) { message.value = value; nextTick(() => textarea.value?.focus()) }
onBeforeRouteLeave(to => !message.value.trim() || to.name === 'auth' || window.confirm('离开会丢失还没发送的文字，确定离开？'))
onMounted(load); onUnmounted(() => { alive = false; controller?.abort(); sessionController?.abort(); historyController?.abort() })
</script>
<template>
  <div><header class="page-header"><div><p class="eyebrow">{{ isInterview ? 'A LITTLE PRACTICE, MORE CONFIDENCE' : 'LET’S THINK THROUGH YOUR NEXT STEP' }}</p><h1>{{ isInterview ? '模拟面试' : '求职助手' }}</h1><p>{{ isInterview ? '从熟悉的经历出发，一次练好一个回答。' : '改简历、理思路、准备下一步。带着真实问题来聊聊。' }}</p></div><button class="button secondary" :disabled="locked" @click="newSession"><Plus :size="16"/>{{ isInterview ? '新一场练习' : '新建对话' }}</button></header><p v-if="error" class="error" role="alert">{{ error }}<button class="text-button" :disabled="loading" @click="load">重新读取</button></p>
    <div class="conversation-layout"><aside class="conversation-history card"><h2>{{ isInterview ? '练习记录' : '最近对话' }}</h2><p v-if="loading && !sessions.length" class="fine-print">正在读取…</p><p v-else-if="!sessions.length" class="fine-print">{{ isInterview ? '第一场练习结束后，也可以回来继续复盘。' : '还没有对话。从一个小问题开始吧。' }}</p><button v-for="item in sessions" :key="item.id" class="session-link" :class="{ selected: sessionId === item.id }" :disabled="locked" @click="chooseSession(item.id)"><strong>{{ item.title }}</strong><span>{{ formatDate(item.updatedAt) }}</span></button><p v-if="historyError" class="error" role="alert">{{ historyError }} <button class="text-button" @click="loadSessions()">重试</button></p><button v-if="historyCursor" class="text-button" :disabled="historyLoading" @click="loadSessions(true)">加载更早的记录</button><button v-if="session" class="text-button" :disabled="unavailable" @click="removeCurrent">删除当前{{ isInterview ? '练习' : '对话' }}</button><RouterLink class="history-key-link" to="/settings/api-keys">管理我的 AI 连接 <ArrowUpRight :size="12"/></RouterLink></aside>
      <div class="conversation-main"><section class="conversation-thread card"><div v-if="sessionLoading && !session" class="loading-state"><LoaderCircle class="spin" :size="18"/>读取对话中…</div><div v-else-if="!hasMessages && !task" class="conversation-welcome"><component :is="isInterview ? AudioLines : Sparkles" :size="38" :stroke-width="1.15"/><h2>{{ isInterview ? '给下一场面试，留一点练习时间。' : '今天，想先准备哪一件事？' }}</h2><p>{{ isInterview ? '可以选上简历和岗位，从项目介绍开始。每次一个问题，接着你的回答往下聊。' : '可以聊项目里的个人贡献、简历表达、岗位要求，或眼下最困扰你的求职问题。' }}</p><div v-if="!isInterview" class="conversation-prompts"><button @click="prompt('帮我梳理项目经历里的个人贡献，先问我几个具体问题。')">梳理项目里的个人贡献 <ArrowUpRight :size="12"/></button><button @click="prompt('我想为一个目标岗位准备面试，请帮我制定一份有重点的准备清单。')">准备一份面试清单 <ArrowUpRight :size="12"/></button></div><p v-else class="fine-print">没有选资料也可以练通用问题；练习与评价不代表真实面试结果。</p></div><article v-for="(item, index) in session?.messages || []" :key="`${session?.id}-${index}`" class="chat-message" :class="item.role"><div class="message-role"><span>{{ item.role === 'user' ? '你' : '下一程' }}</span><small>{{ formatDate(item.createdAt) }}</small></div><pre class="response-text">{{ item.content }}</pre><details v-if="item.citations?.length" class="message-citations"><summary>参考资料 · {{ item.citations.length }}</summary><div v-for="(citation, citationIndex) in item.citations" :key="citation.id || citationIndex"><strong>{{ citation.title || `资料 ${citationIndex + 1}` }}</strong><pre>{{ citation.text }}</pre><RouterLink v-if="sourceLink(citation.documentId,citation.source.versionId)" class="text-button" :to="sourceLink(citation.documentId,citation.source.versionId)!">查看引用时的原文</RouterLink></div></details></article><TaskPanel :task="task" :background-task="backgroundTask" :error="taskError" :retryable="retryable" :reading="reading" :cancelling="cancelling" :hide-output="taskAlreadyInMessages" @cancel="cancel" @refresh="refresh()" @open-background="openBackgroundTask"/></section>
        <section class="conversation-compose card"><details class="attachment-picker"><summary><FileText :size="15"/>{{ selectedIds.length ? `已选 ${selectedIds.length} 份资料` : '选择本次参考资料（选填）' }}<ChevronDown :size="13"/></summary><div class="attachment-list"><p v-if="!documents.length" class="fine-print">还没有资料。可以先 <RouterLink to="/resumes?upload=1">导入简历</RouterLink>，也可以直接聊。</p><label v-for="document in documents" :key="document.id"><input v-model="selectedIds" type="checkbox" :value="document.id" :disabled="unavailable || !!session || document.status !== 'ready'"/><span>{{ document.title }}<small>{{ document.kind === 'resume' ? '简历' : '岗位' }}{{ document.status !== 'ready' ? ' · 尚未就绪' : '' }}</small></span></label><p v-if="session" class="fine-print">当前对话沿用开始时的资料。需要换资料时，请新建对话。</p></div></details><div v-if="!connected" class="notice">AI 连接尚未就绪。请前往 <RouterLink to="/settings/api-keys">API Key 设置</RouterLink>，配置个人密钥并开启发送许可。</div><form @submit.prevent="send()"><label class="sr-only" for="conversation-message">{{ isInterview ? '你的回答或练习要求' : '你想聊的问题' }}</label><textarea id="conversation-message" ref="textarea" v-model="message" rows="4" :disabled="unavailable" maxlength="12000" :placeholder="isInterview ? hasMessages ? '慢慢来，把你的回答写在这里…' : '选填：你想练习的方向、岗位，或特别想被追问的项目…' : '把你想准备的问题写在这里…'" @keydown.ctrl.enter.prevent="send()" @keydown.meta.enter.prevent="send()"/><div class="compose-disclosure"><strong>{{ provider?.name || '未选择服务商' }} · {{ model?.name || settings?.preferences.modelId || '未选择模型' }}</strong><span v-if="provider?.custom" class="provider-address">{{ provider.baseUrl }}</span><span>{{ selectedNames.length ? `所选资料：${selectedNames.join('、')}` : '未选择资料，仅发送本次文字与当前对话记录' }}</span></div><label class="consent"><input v-model="consent" type="checkbox" :disabled="unavailable || !connected"/><span>同意将本次{{ isInterview ? '回答/练习要求' : '问题' }}、当前对话和所选资料的相关文字发送给上方服务商，使用我自己的 Key。</span></label><p v-if="isInterview && hasMessages && !canReview" class="fine-print">回答至少一道问题后，可以复盘这场练习。</p><div class="compose-bottom"><span class="fine-print">AI 也会出错，经历与建议请自己确认。</span><div class="row"><button v-if="canReview" type="button" class="button secondary small" :disabled="unavailable || !connected || !consent" @click="send(true)"><ClipboardCheck :size="14"/>复盘这场练习</button><button class="button" :disabled="unavailable || !connected || !consent || (!message.trim() && (!isInterview || hasMessages))"><LoaderCircle v-if="locked" class="spin" :size="15"/><Send v-else :size="15"/>{{ locked ? '正在生成' : isInterview && !hasMessages ? '开始文字面试' : '发送' }}</button></div></div></form></section>
      </div>
    </div>
  </div>
</template>
<style scoped>
.conversation-layout{display:grid;grid-template-columns:16rem minmax(0,1fr);gap:1.5rem;align-items:start}.conversation-history{padding:19px 14px;position:sticky;top:20px}.conversation-history h2{font-size:var(--text-title-sm);margin:0 7px 15px}.conversation-history>.fine-print{padding:0 7px}.session-link{display:block;text-align:left;width:100%;border:0;background:transparent;padding:11px 10px;border-radius:7px;margin:3px 0}.session-link:hover,.session-link.selected{background:var(--soft)}.session-link strong{font-size:var(--text-control);font-weight:400;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;word-break:break-word}.session-link span{font-size:var(--text-caption);color:var(--muted);display:block;margin-top:5px}.history-key-link{display:flex;align-items:center;justify-content:space-between;gap:12px;color:var(--muted);border-top:1px solid var(--line);padding:17px 7px 0;margin-top:18px;font-size:var(--text-control)}.conversation-main{min-width:0}.conversation-thread{min-height:330px;padding:26px}.conversation-welcome{text-align:center;padding:34px 6px 20px}.conversation-welcome>svg{color:var(--accent);margin-bottom:18px}.conversation-welcome h2{font-family:var(--serif);font-size:var(--text-title-lg);font-weight:400;line-height:1.6}.conversation-welcome>p{font-size:var(--text-body);color:var(--muted);max-width:var(--reading-max);margin:12px auto 23px;line-height:1.9}.conversation-prompts{display:grid;grid-template-columns:1fr 1fr;gap:10px}.conversation-prompts button{display:flex;text-align:left;justify-content:space-between;align-items:center;gap:15px;border:1px solid var(--line);background:var(--canvas);padding:13px;font-size:var(--text-control);color:var(--muted);min-height:3rem}.chat-message{padding:22px 0;border-bottom:1px solid var(--line);max-width:var(--reading-max)}.chat-message:first-child{padding-top:0}.chat-message.user .response-text{background:var(--soft);border-radius:9px;padding:14px 17px}.message-role{display:flex;align-items:center;gap:10px;font-size:var(--text-secondary);color:var(--primary);margin-bottom:11px}.message-role small{font-size:var(--text-caption);color:var(--muted)}.message-citations{font-size:var(--text-secondary);color:var(--muted);margin-top:15px}.message-citations>div{margin-top:12px;border-top:1px solid var(--line);padding-top:12px}.message-citations pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit;max-height:180px;overflow:auto}.conversation-compose{margin-top:18px;padding:20px 23px}.attachment-picker{color:var(--muted);font-size:var(--text-secondary)}.attachment-picker summary{display:flex;gap:8px;align-items:center;padding:4px 0 11px}.attachment-picker summary>svg:last-child{margin-left:auto}.attachment-list{padding:10px 0 16px;border-top:1px solid var(--line)}.attachment-list label{display:flex;align-items:flex-start;gap:9px;font-size:var(--text-control);padding:7px 0}.attachment-list input{accent-color:var(--primary);margin-top:5px}.attachment-list small{font-size:var(--text-secondary);color:var(--muted);display:block}.conversation-compose textarea{width:100%;min-height:9rem;border:1px solid var(--line);border-radius:8px;background:var(--canvas);padding:13px 14px;font-size:var(--text-body);line-height:1.8}.compose-disclosure{display:flex;flex-direction:column;gap:4px;margin:12px 0;color:var(--muted);font-size:var(--text-secondary)}.compose-disclosure strong{font-weight:500;color:var(--ink)}.compose-bottom{display:flex;align-items:center;justify-content:space-between;gap:14px;flex-wrap:wrap;margin-top:15px}.compose-bottom .fine-print{margin:0}.compose-bottom .row{gap:8px}.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap}
@media(max-width:1100px){.conversation-layout{grid-template-columns:175px minmax(0,1fr)}.conversation-thread{padding:22px}.conversation-prompts{grid-template-columns:1fr}}@media(max-width:700px){.conversation-layout{grid-template-columns:1fr;gap:15px}.conversation-history{position:static;padding:15px;max-height:195px;overflow:auto}.conversation-history h2{font-size:var(--text-title-sm);margin-bottom:8px}.session-link{padding:8px 10px}.session-link strong{-webkit-line-clamp:1}.history-key-link{display:none}.conversation-welcome{padding:20px 0 12px}.conversation-welcome h2{font-size:var(--text-title-lg)}.conversation-thread{padding:19px;min-height:280px}.conversation-compose{padding:18px}.compose-bottom{align-items:stretch}.compose-bottom>.row{margin-left:auto}.conversation-compose .consent{font-size:var(--text-secondary)}}@media(max-width:1200px){.conversation-layout{grid-template-columns:1fr}.conversation-history{position:static;max-height:16rem;overflow:auto}}
</style>
