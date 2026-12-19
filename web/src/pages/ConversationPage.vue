<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { MessagesSquare, AudioLines, Plus, Send, LoaderCircle, ArrowUpRight, ChevronDown, FileText, Sparkles, ClipboardCheck } from '@lucide/vue'
import type { RagDocument, Session, Settings } from '../../../shared/contracts'
import type { SessionSummary, HistoryPage } from '../../../shared/workspace-history'
import { api, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
import { useTask, type ConfirmedScope } from '../lib/useTask'
import { takeIntent } from '../lib/aiIntent'
import VoicePractice from '../components/VoicePractice.vue'
import AiDisclosure from '../components/AiDisclosure.vue'
import TaskPanel from '../components/TaskPanel.vue'
const props = defineProps<{ kind: 'chat' | 'interview' }>()
const isInterview = computed(() => props.kind === 'interview'), route = useRoute(), router = useRouter()
const sessions = ref<SessionSummary[]>([]), session = ref<Session | null>(null), sessionId = ref(typeof route.query.session === 'string' ? route.query.session : '')
const documents = ref<RagDocument[]>([]), selectedIds = ref<string[]>([]), settings = ref<Settings | null>(null), message = ref(''), consent = ref<ConfirmedScope | null>(null)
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
const reviewMode = ref(false), stage = ref('项目深挖'), difficulty = ref('循序渐进')
const interviewTurns = computed(() => session.value?.messages.filter(item => item.role === 'assistant') ?? [])
const latestQuestion = computed(() => interviewTurns.value.at(-1)?.content ?? '')
const mediaSession = ref(0)
watch(sessionId, (id, previous) => {
  // Keep the user's settings when the first question creates a session.
  if (previous || (id && !task.value)) mediaSession.value++
})
function dictate(text:string) {
  if(message.value.length+text.length<=12000) message.value+=text
  else error.value='回答已达到字数上限，请精简后继续听写。'
}
const reviewRequest = '请复盘本次模拟面试。先说一处优点，再逐项列出「你的原话」「缺少的证据」「下一次怎么答」，最后给一道针对最薄弱项的练习题。'
const requestText = computed(() => {
  if (reviewMode.value) return reviewRequest
  if (!isInterview.value || hasMessages.value) return message.value.trim()
  return `请开始模拟面试。方向为${stage.value}，追问方式为${difficulty.value}。结合我提供的材料，每次只问一个问题，不替我回答。
${message.value.trim()}`.trim()
})
const draftNotice = ref('')
let alive = true, controller: AbortController | undefined, sessionController: AbortController | undefined
watch(() => session.value?.updatedAt, () => { consent.value = null })
watch(sessionId, () => { reviewMode.value = false; consent.value = null })
function applyDraftIntent() {
  if (sessionId.value || route.query.task) return
  const { intent, message: text } = route.query
  const draft = typeof intent === 'string' ? takeIntent(intent) : typeof text === 'string' ? text : undefined
  draftNotice.value = typeof intent === 'string' && !draft ? '预填内容已失效。请从原页面再次进入，或在下方填入文字。' : ''
  if (draft) message.value = draft
}
function applyMaterialIntent() {
  if (!documents.value.length && loading.value) return
  if (sessionId.value || route.query.task) return
  for (const kind of ['job', 'resume'] as const) {
    if (typeof route.query[kind] !== 'string') continue
    const selected = documents.value.find(item => item.id === route.query[kind] && item.kind === kind && item.status === 'ready')
    selectedIds.value = selectedIds.value.filter(id => documents.value.some(item => item.id === id && item.kind !== kind))
    if (selected) selectedIds.value.push(selected.id)
    else draftNotice.value = '预选的资料未就绪或当前不可用。请重新选择，再确认发送范围。'
  }
}
watch(() => route.query.session, value => {
  const id = typeof value === 'string' ? value : ''
  if (id === sessionId.value) return
  sessionController?.abort(); sessionLoading.value = false; session.value = null; sessionId.value = id; selectedIds.value = []; message.value = ''; consent.value = null
  if (!route.query.task) clear()
  if (id) void loadSession(id)
})
watch([() => route.query.intent, () => route.query.message, () => route.query.session], applyDraftIntent, { immediate: true })
watch([() => route.query.job, () => route.query.resume, () => route.query.session], applyMaterialIntent)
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
    documents.value = [...r.documents, ...j.documents]; settings.value = s; applyMaterialIntent()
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
  clear(); message.value = ''; consent.value = null; session.value = null; sessionId.value = id; error.value = ''
  await router.replace({ query: { session: id } }); await loadSession(id)
}
async function newSession() {
  if (locked.value || (message.value.trim() && !window.confirm('新建对话会清除尚未发送的文字，继续吗？'))) return
  sessionController?.abort(); sessionLoading.value = false; clear(); session.value = null; sessionId.value = ''; selectedIds.value = []; message.value = ''; consent.value = null; error.value = ''
  await router.replace({ query: {} }); nextTick(() => textarea.value?.focus())
}
async function removeCurrent() {
  const current = session.value
  if (!current || unavailable.value || !window.confirm('删除这段会话及其问答和复盘记录？此操作无法撤销。')) return
  removing.value = true; error.value = ''
  try {
    await api('/api/sessions/' + encodeURIComponent(current.id), { method: 'DELETE', body: JSON.stringify({ expectedUpdatedAt: current.updatedAt }) })
    if (!alive) return
    clear(); session.value = null; sessionId.value = ''; message.value = ''; consent.value = null; selectedIds.value = []
    await router.replace({ query: {} }); await loadSessions()
  } catch (cause) { if (alive) error.value = errorMessage(cause) }
  finally { removing.value = false }
}
function practiseWeakness() {
  if (message.value.trim() && !window.confirm('替换还没有发送的文字，改练上次复盘里的薄弱项？')) return
  reviewMode.value = false
  prompt('请针对最近一次复盘中最缺少证据的回答，换个角度再问我一道题。等我回答后，追问我具体做了什么、如何验证结果。')
}
async function send() {
  const review = reviewMode.value, content = requestText.value
  if (unavailable.value || !connected.value || !consent.value || !content || (review && !canReview.value)) return
  const result = await start({
    kind: review ? 'review' : props.kind, message: content, documentIds: [...selectedIds.value],
    ...(sessionId.value ? { sessionId: sessionId.value } : {}), ...consent.value,
    expectedPreferencesRevision: settings.value?.preferences.revision ?? 0, expectedProviderRevision: provider.value?.revision ?? 0,
  })
  if (!result) return
  if (!review) message.value = ''
  reviewMode.value = false; consent.value = null
  if (result.sessionId) {
    sessionId.value = result.sessionId
    await router.replace({ query: { ...route.query, session: result.sessionId } })
    await loadSession(result.sessionId)
    await loadSessions()
  }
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
        <section class="conversation-compose card"><details class="attachment-picker"><summary><FileText :size="15"/>{{ selectedIds.length ? `已选 ${selectedIds.length} 份资料` : '选择本次参考资料（选填）' }}<ChevronDown :size="13"/></summary><div class="attachment-list"><p v-if="!documents.length" class="fine-print">还没有资料。可以先 <RouterLink to="/resumes?upload=1">导入简历</RouterLink>，也可以直接聊。</p><label v-for="document in documents" :key="document.id"><input v-model="selectedIds" type="checkbox" :value="document.id" :disabled="unavailable || !!session || document.status !== 'ready'"/><span>{{ document.title }}<small>{{ document.kind === 'resume' ? '简历' : '岗位' }}{{ document.status !== 'ready' ? ' · 尚未就绪' : '' }}</small></span></label><p v-if="session" class="fine-print">当前对话沿用开始时的资料。需要换资料时，请新建对话。</p></div></details><div v-if="!connected" class="notice">AI 连接尚未就绪。请前往 <RouterLink to="/settings/api-keys">API Key 设置</RouterLink>，配置个人密钥并开启发送许可。</div>
          <p v-if="draftNotice" class="notice">{{ draftNotice }}</p>
          <p v-if="session?.legacySession" class="notice">旧版会话可能混有资料全文，已保留为只读。请新建对话或练习后再发送。</p>
          <form v-else @submit.prevent="send()">
            <div v-if="isInterview && !hasMessages" class="form-grid">
              <div class="field"><label for="interview-stage">面试方向</label>
                <select id="interview-stage" v-model="stage" :disabled="unavailable">
                  <option v-for="option in ['项目深挖', '技术面', '业务面', '行为面试', 'HR 面', '管理岗面试']" :key="option">{{ option }}</option>
                </select>
              </div>
              <div class="field"><label for="interview-difficulty">追问方式</label>
                <select id="interview-difficulty" v-model="difficulty" :disabled="unavailable">
                  <option v-for="option in ['循序渐进', '严格核对数据和证据', '高压追问决策与取舍']" :key="option">{{ option }}</option>
                </select>
              </div>
            </div>
            <div v-if="canReview" class="row practice">
              <button type="button" class="button secondary small" :aria-pressed="reviewMode" :disabled="unavailable" @click="reviewMode = !reviewMode">
                <ClipboardCheck :size="14"/>{{ reviewMode ? '返回回答' : '复盘这场练习' }}
              </button>
              <button v-if="session?.messages.some(item => item.role === 'user' && item.content === reviewRequest)" type="button" class="text-button" :disabled="unavailable" @click="practiseWeakness">针对薄弱项再练一题</button>
            </div>
            <p v-if="reviewMode" class="notice">{{ reviewRequest }} 未发送的草稿会保留。</p>
            <template v-else>
              <VoicePractice v-if="isInterview" :key="mediaSession" :disabled="unavailable" :question="latestQuestion" :turn="interviewTurns.length" @transcript="dictate"/>
              <label class="sr-only" for="conversation-message">{{ isInterview ? '你的回答或练习要求' : '你想聊的问题' }}</label>
              <textarea id="conversation-message" ref="textarea" v-model="message" rows="4" :disabled="unavailable" maxlength="12000"
                :placeholder="isInterview ? hasMessages ? '慢慢来，把你的回答写在这里…' : '选填：你想练习的方向、岗位，或特别想被追问的项目…' : '把你想准备的问题写在这里…'"
                @keydown.ctrl.enter.prevent="send()" @keydown.meta.enter.prevent="send()"/>
            </template>
            <div class="compose-disclosure">
              <strong>{{ provider?.name || '未选择服务商' }} · {{ model?.name || settings?.preferences.modelId || '未选择模型' }}</strong>
              <span v-if="provider?.custom" class="provider-address">{{ provider.baseUrl }}</span>
              <span>{{ selectedNames.length ? `所选资料：${selectedNames.join('、')}` : '未选择资料' }}</span>
              <span v-if="session">本场累计 {{ (session.sessionTokens ?? 0).toLocaleString() }} tokens（仅统计服务商已返回的用量）</span>
            </div>
            <AiDisclosure :key="session?.updatedAt || task?.id || 'new'" :kind="reviewMode ? 'review' : kind" :document-ids="selectedIds" :message="requestText" :session-id="sessionId || undefined"
              :disabled="unavailable" :connected="connected" :preferences-revision="settings?.preferences.revision" :provider-revision="provider?.revision" @confirm="consent = $event"/>
            <p v-if="isInterview && hasMessages && !canReview" class="fine-print">回答至少一道问题后，可以复盘这场练习。</p>
            <div class="compose-bottom">
              <span class="fine-print">AI 也会出错，经历与建议请自己确认。</span>
              <button class="button" :disabled="unavailable || !connected || !consent || !requestText">
                <LoaderCircle v-if="locked" class="spin" :size="15"/><Send v-else :size="15"/>
                {{ locked ? '正在生成' : reviewMode ? '发送复盘要求' : isInterview && !hasMessages ? '开始模拟面试' : '发送' }}
              </button>
            </div>
          </form></section>
      </div>
    </div>
  </div>
</template>
<style scoped>
.practice{margin:.5rem 0 1rem}.conversation-layout{display:grid;grid-template-columns:16rem minmax(0,1fr);gap:1.5rem;align-items:start}.conversation-history{padding:19px 14px;position:sticky;top:20px}.conversation-history h2{font-size:var(--text-title-sm);margin:0 7px 15px}.conversation-history>.fine-print{padding:0 7px}.session-link{display:block;text-align:left;width:100%;border:0;background:transparent;padding:11px 10px;border-radius:7px;margin:3px 0}.session-link:hover,.session-link.selected{background:var(--soft)}.session-link strong{font-size:var(--text-control);font-weight:400;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;word-break:break-word}.session-link span{font-size:var(--text-caption);color:var(--muted);display:block;margin-top:5px}.history-key-link{display:flex;align-items:center;justify-content:space-between;gap:12px;color:var(--muted);border-top:1px solid var(--line);padding:17px 7px 0;margin-top:18px;font-size:var(--text-control)}.conversation-main{min-width:0}.conversation-thread{min-height:330px;padding:26px}.conversation-welcome{text-align:center;padding:34px 6px 20px}.conversation-welcome>svg{color:var(--accent);margin-bottom:18px}.conversation-welcome h2{font-family:var(--serif);font-size:var(--text-title-lg);font-weight:400;line-height:1.6}.conversation-welcome>p{font-size:var(--text-body);color:var(--muted);max-width:var(--reading-max);margin:12px auto 23px;line-height:1.9}.conversation-prompts{display:grid;grid-template-columns:1fr 1fr;gap:10px}.conversation-prompts button{display:flex;text-align:left;justify-content:space-between;align-items:center;gap:15px;border:1px solid var(--line);background:var(--canvas);padding:13px;font-size:var(--text-control);color:var(--muted);min-height:3rem}.chat-message{padding:22px 0;border-bottom:1px solid var(--line);max-width:var(--reading-max)}.chat-message:first-child{padding-top:0}.chat-message.user .response-text{background:var(--soft);border-radius:9px;padding:14px 17px}.message-role{display:flex;align-items:center;gap:10px;font-size:var(--text-secondary);color:var(--primary);margin-bottom:11px}.message-role small{font-size:var(--text-caption);color:var(--muted)}.message-citations{font-size:var(--text-secondary);color:var(--muted);margin-top:15px}.message-citations>div{margin-top:12px;border-top:1px solid var(--line);padding-top:12px}.message-citations pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit;max-height:180px;overflow:auto}.conversation-compose{margin-top:18px;padding:20px 23px}.attachment-picker{color:var(--muted);font-size:var(--text-secondary)}.attachment-picker summary{display:flex;gap:8px;align-items:center;padding:4px 0 11px}.attachment-picker summary>svg:last-child{margin-left:auto}.attachment-list{padding:10px 0 16px;border-top:1px solid var(--line)}.attachment-list label{display:flex;align-items:flex-start;gap:9px;font-size:var(--text-control);padding:7px 0}.attachment-list input{accent-color:var(--primary);margin-top:5px}.attachment-list small{font-size:var(--text-secondary);color:var(--muted);display:block}.conversation-compose textarea{width:100%;min-height:9rem;border:1px solid var(--line);border-radius:8px;background:var(--canvas);padding:13px 14px;font-size:var(--text-body);line-height:1.8}.compose-disclosure{display:flex;flex-direction:column;gap:4px;margin:12px 0;color:var(--muted);font-size:var(--text-secondary)}.compose-disclosure strong{font-weight:500;color:var(--ink)}.compose-bottom{display:flex;align-items:center;justify-content:space-between;gap:14px;flex-wrap:wrap;margin-top:15px}.compose-bottom .fine-print{margin:0}.compose-bottom .row{gap:8px}.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap}
@media(max-width:1200px){.conversation-layout{grid-template-columns:1fr}.conversation-history{position:static;max-height:16rem;overflow:auto}}
@media(max-width:1100px){.conversation-layout{grid-template-columns:175px minmax(0,1fr)}.conversation-thread{padding:22px}.conversation-prompts{grid-template-columns:1fr}}
@media(max-width:700px){.conversation-layout{grid-template-columns:1fr;gap:15px}.conversation-history{position:static;padding:15px;max-height:195px;overflow:auto}.conversation-history h2{font-size:var(--text-title-sm);margin-bottom:8px}.session-link{padding:8px 10px}.session-link strong{-webkit-line-clamp:1}.history-key-link{display:none}.conversation-welcome{padding:20px 0 12px}.conversation-welcome h2{font-size:var(--text-title-lg)}.conversation-thread{padding:19px;min-height:280px}.conversation-compose{padding:18px}.compose-bottom{align-items:stretch}.compose-bottom>.row{margin-left:auto}.conversation-compose .consent{font-size:var(--text-secondary)}}
</style>
