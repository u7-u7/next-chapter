<script setup lang="ts">
import CareerDeletionImpact from '../../components/career/CareerDeletionImpact.vue'
import { ref, reactive, computed, watch, onMounted, onUnmounted } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { opaqueRunID } from '../../components/career/generationRun'
import { careerInterviewClient } from '@/api/careerInterview'
import { interviewModes, interviewStatuses, type InterviewMode } from '@/types/careerInterview'
import { interviewState, createInterviewController, pendingInterviewQuestion, canEndInterview, interviewMessageLabel, interviewAnswerLength, validInterviewAnswer } from './interview'
import type { MatchSource } from './matchSource'
import { createInterviewAccessGate } from './interviewAccess'
import { requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import InterviewGenerationPanel from '../../components/career/interview/InterviewGenerationPanel.vue'
import CareerScopeNotice from './CareerScopeNotice.vue'
import CareerMatchSourcePicker from './CareerMatchSourcePicker.vue'
import { displayApplicationTime } from './applications'
const state = reactive(interviewState()), mode = ref<InterviewMode>('tech'), resume = ref<MatchSource | null>(null), job = ref<MatchSource | null>(null), pickerKey = ref(0)
const access = reactive({ lost: false, checking: false, error: '' })
let accessGate: ReturnType<typeof createInterviewAccessGate> | undefined
const generationBlocking = ref(false), generationBusy = ref(false)
const pendingSessionAction = ref<{ kind: 'end' | 'cancel' | 'skip'; id: string; revision: number; answerText: string } | null>(null)
let controller: ReturnType<typeof createInterviewController> | undefined
const { guard: scope, changed, reload: reloadScope } = useCareerScope(() => { controller?.clear(); accessGate?.lose(); resume.value = null; job.value = null; pickerKey.value++ })
const route = useRoute(), router = useRouter()
const linkedSession = opaqueRunID(route.query.interview_session).toLowerCase()
const linkedIntent = opaqueRunID(route.query.interview_intent).toLowerCase()
const resumeIntent = ref(linkedSession && linkedIntent ? linkedIntent : '')
async function rememberReceipt(sessionId: string, intentId: string) {
 if (!scope.ensureCurrent() || state.current?.session.id !== sessionId || !opaqueRunID(intentId)) return
 try {
  await router.replace({ query: { ...route.query, interview_session: sessionId, interview_intent: intentId }, hash: route.hash })
 } catch {
  if (scope.ensureCurrent()) state.notice = '恢复链接未更新。刷新后可从会话历史核对。'
  return
 }
 if (scope.ensureCurrent() && (route.query.interview_session !== sessionId || route.query.interview_intent !== intentId)) {
  state.notice = '恢复链接未更新。刷新后请从该面试的真实历史核对运行。'
 }
}
function clearReceiptLink() {
 resumeIntent.value = ''
 if (!scope.ensureCurrent() || (!route.query.interview_session && !route.query.interview_intent)) return
 const query = { ...route.query }
 delete query.interview_session; delete query.interview_intent
 void router.replace({ query, hash: route.hash }).catch(() => {
  if (scope.ensureCurrent()) state.notice = '旧恢复链接未能清除。请核对地址栏当前会话。'
 })
}
watch(() => state.current?.session.id, id => {
 if (id && route.query.interview_session && opaqueRunID(route.query.interview_session).toLowerCase() !== id) clearReceiptLink()
})
const sessionClient = careerInterviewClient(scope)
controller = createInterviewController(state, sessionClient, scope.assertCurrent)
accessGate = createInterviewAccessGate(access, async signal => { requireSuccess(await sessionClient.list('', '', 0, signal)) }, scope.assertCurrent, () => { resume.value = null; job.value = null; pickerKey.value++ })
const question = computed(() => pendingInterviewQuestion(state.current))
const dirty = computed(() => !!pendingSessionAction.value || deletionBlocking.value || state.busy || generationBlocking.value || !!state.answerText || !!state.pendingAnswer || !!state.pendingCreate)
const leave = () => !pendingSessionAction.value && (!dirty.value || (!state.busy && !generationBusy.value && window.confirm('未保存回答或请求结果未确认。离开会丢失本地草稿 / 幂等恢复键，请先核对。仍离开吗？')))
onBeforeRouteLeave(leave)
const beforeUnload = (event: BeforeUnloadEvent) => { if (dirty.value) { event.preventDefault(); event.returnValue = '' } }
async function create() {
 if (access.lost) return
 if (state.pendingCreate) { await controller!.create(state.pendingCreate.body); return }
 if (!resume.value || !job.value || !leave()) return
 state.answerText = ''; state.pendingAnswer = null; state.answerLocked = false
 await controller!.create({ mode: mode.value, resume_structure_id: resume.value.structure.id, resume_revision: resume.value.structure.revision, job_structure_id: job.value.structure.id, job_revision: job.value.structure.revision })
}
function discard() {
 if (state.busy || !window.confirm('放弃本地恢复键及草稿？如果写入曾成功，服务器记录仍存在；请先读取会话核对，不要重复新建。')) return
 state.pendingCreate = null; state.pendingAnswer = null; state.answerText = ''; state.answerLocked = false; state.answerConflict = false
}
function skip() { requestSessionAction('skip') }
function recheck() { controller!.recheckAnswer(() => window.confirm('已核对仍为同一问题 ID 与序号，明确以最新修订重试原回答吗？')) }
function generationPrivateGone() { accessGate!.lose(); controller!.invalidatePrivate() }
function generationRefreshed() { state.notice = '已取得生成结果；可明确刷新当前会话查看最新问题。不会自动覆盖你的回答草稿。' }
function refreshCurrent() { if (state.current) controller!.select(state.current.session.id, leave) }
async function act(kind: 'end' | 'cancel' | 'remove') {
 if(kind==='remove'){if(!state.current||state.busy||deletionBlocking.value)return;state.busy=true;try{const result=await deletionImpact.value?.request({kind:'interview',id:state.current.session.id,expected_revision:state.current.session.revision,operation:'delete'});if(result){controller!.clear();clearReceiptLink();await controller!.list()}}finally{state.busy=false};return}
 requestSessionAction(kind)
}
function requestSessionAction(kind: 'end' | 'cancel' | 'skip') {
 if (!scope.ensureCurrent() || access.lost || state.busy || generationBlocking.value || generationBusy.value || deletionBlocking.value || state.pendingAnswer || state.pendingCreate || !state.current || pendingSessionAction.value) return
 if (kind === 'end' && !canEndInterview(state.current) || kind === 'skip' && !question.value || kind === 'cancel' && !['draft','active'].includes(state.current.session.status)) return
 pendingSessionAction.value = { kind, id: state.current.session.id, revision: state.current.session.revision, answerText: state.answerText }
}
function closeSessionAction() { if (!state.busy) pendingSessionAction.value = null }
async function confirmSessionAction() {
 const pending = pendingSessionAction.value
 if (!pending || state.busy || !scope.ensureCurrent() || access.lost || state.current?.session.id !== pending.id || state.current.session.revision !== pending.revision || state.answerText !== pending.answerText) { closeSessionAction(); return }
 // 页面确认只适用于眼前的会话修订和草稿，不能随后台刷新迁移到其他问题。
 if (pending.kind === 'skip') await controller!.answer(true)
 else await controller!.action(pending.kind, () => true)
 pendingSessionAction.value = null
}
watch(() => [state.current?.session.id, state.current?.session.revision, state.answerText, changed.value, access.lost], () => { pendingSessionAction.value = null }, { flush: 'sync' })
onMounted(() => {
 window.addEventListener('beforeunload', beforeUnload)
 void controller!.list()
 if (resumeIntent.value && scope.ensureCurrent()) void controller!.select(linkedSession, () => true)
})
onUnmounted(() => { window.removeEventListener('beforeunload', beforeUnload); controller!.dispose(); accessGate!.dispose() })
const deletionImpact = ref<InstanceType<typeof CareerDeletionImpact> | null>(null)
const deletionBlocking = ref(false)
</script>
<template><CareerDeletionImpact ref="deletionImpact" :access-lost="access.lost" :scope="scope" :scope-changed="changed" @private-gone="generationPrivateGone()" @blocking="deletionBlocking = $event"/>
 <header class="career-page-header"><div><p class="career-eyebrow">PRIVATE INTERVIEW SESSIONS</p><h1>面试会话</h1><p>私有会话与问答记录基础 · 模型生成取决于下方服务端能力与每次明确同意</p></div><span class="career-badge is-planned">未完成 AI 面试验收</span></header>
 <CareerScopeNotice v-if="changed" @reload="reloadScope"/>
 <template v-else>
 <div class="career-notice">新建后是没有问题的空草稿，不会自动发送资料。只有下方服务端声明可用、获取确切预览并单独同意后，才可能发送本次资料。未启用时不提供固定假题、模拟运行进度或虚构评分。</div>
 <p v-if="state.error" role="alert" class="career-error">{{ state.error }}</p><p v-if="state.notice" role="status">{{ state.notice }}</p>
 <section v-if="access.lost" class="career-notice"><p>访问失效，已卸载来源选择器并清除来源缓存；本地未提交回答与原未知请求标识保留。不会自动重新读取来源或发送模型请求。</p><p v-if="access.error" role="alert">{{ access.error }}</p><button :disabled="access.checking || state.busy" @click="accessGate!.recover()">{{ access.checking ? '只读核对访问中…' : '重新核对当前账号 / 空间访问（不发送）' }}</button></section>
 <details v-if="!access.lost" class="career-card"><summary>新建空会话草稿</summary><label>面试模式<select v-model="mode" :disabled="state.busy || !!state.pendingCreate"><option v-for="(label, value) in interviewModes" :key="value" :value="value">{{ label }}</option></select></label>
 <p class="career-notice">选择精确来源修订。未来模型披露应使用绑定版本的成功提取原文（简历 Markdown / JD 原文），不是人工更正后的条目。来源选择或条目确认不代表同意发送；本次仅创建草稿。</p>
 <div class="interview-sources"><CareerMatchSourcePicker :key="`resume-${pickerKey}`" kind="resume" :allow-unconfirmed="true" :locked="state.busy || !!state.pendingCreate" @selected="resume = $event"/><CareerMatchSourcePicker :key="`job-${pickerKey}`" kind="job" :allow-unconfirmed="true" :locked="state.busy || !!state.pendingCreate" @selected="job = $event"/></div>
 <button :disabled="state.busy || (!state.pendingCreate && (!resume || !job))" @click="create">{{ state.pendingCreate ? '用原请求核对 / 重试创建' : '仅创建空草稿（不生成问题）' }}</button>
 <p v-if="state.pendingCreate" role="alert">创建结果未确认。内容与幂等键已冻结；不会自动新建另一个会话。</p><button v-if="state.pendingCreate" :disabled="state.busy" @click="discard">核对后放弃本地创建恢复</button></details>
 <section class="career-card"><h2>历史会话</h2><div class="interview-actions"><label>模式<select v-model="state.mode" :disabled="access.lost" @change="state.offset = 0; controller!.list()"><option value="">全部</option><option v-for="(label,value) in interviewModes" :key="value" :value="value">{{ label }}</option></select></label><label>状态<select v-model="state.status" :disabled="access.lost" @change="state.offset = 0; controller!.list()"><option value="">全部</option><option v-for="(label,value) in interviewStatuses" :key="value" :value="value">{{ label }}</option></select></label><button :disabled="state.listing || access.lost" @click="controller!.list()">刷新列表</button></div>
 <p v-if="state.listing" role="status">读取会话列表…</p><p v-else-if="!state.rows.length && !state.error">当前页没有会话。</p><ul><li v-for="session in state.rows" :key="session.id"><button :disabled="state.busy || access.lost" @click="controller!.select(session.id, leave)">{{ interviewModes[session.mode] }} · {{ interviewStatuses[session.status] }} · {{ displayApplicationTime(session.created_at) }} · {{ session.id.slice(0,8) }}</button></li></ul><nav aria-label="会话分页">共 {{ state.total }} 条，当前 {{ state.offset + (state.rows.length ? 1 : 0) }}–{{ state.offset + state.rows.length }}<button :disabled="access.lost || state.listing || !state.offset" @click="state.offset -= 20; controller!.list()">上一页</button><button :disabled="access.lost || state.listing || state.offset + 20 >= state.total" @click="state.offset += 20; controller!.list()">下一页</button></nav></section>
 <section v-if="!state.current && state.answerLocked && state.answerText" class="career-card"><h2>本地回答草稿（会话已不可访问）</h2><p>持久问答已清除；以下仅为你尚未确认的输入，不能从此处提交。账号或空间变化将全部清除。</p><textarea :value="state.answerText" readonly rows="7" aria-label="仅供复制的本地回答草稿"/><button :disabled="state.busy" @click="discard">复制后清除草稿</button></section>
 <InterviewGenerationPanel :session="state.current?.session || null" :transcript="state.current?.messages || []" :scope="scope" :disabled="changed" :access-locked="access.lost" :resume-intent="state.current?.session.id===linkedSession ? resumeIntent : ''" :remember-receipt="rememberReceipt" @blocking="generationBlocking = $event" @busy="generationBusy = $event" @private-gone="generationPrivateGone" @refreshed="generationRefreshed"/>
 <p v-if="state.reading" role="status">读取私人会话…</p>
 <section v-if="state.current" class="career-card"><h2>{{ interviewModes[state.current.session.mode] }} · {{ interviewStatuses[state.current.session.status] }}</h2><p>修订 {{ state.current.session.revision }} · 会话 {{ state.current.session.id }}</p><details><summary>固定来源标识（不是发送许可）</summary><pre>{{ state.current.session.basis }}</pre></details>
 <p v-if="!state.current.messages.length">{{ state.current.session.status === 'draft' ? '这是空草稿。尚无服务器记录的问题，现在不能作答；请查看下方真实生成能力，不能用假题代替。' : '此会话没有已记录的问题；当前状态不能作答，也不会自动补题。' }}</p>
 <ol class="interview-transcript"><li v-for="message in state.current.messages" :key="message.id"><h3>{{ message.sequence }} · {{ interviewMessageLabel(message) }}</h3><p v-if="message.kind === 'skipped'">你明确选择跳过，空回答不会作为评分证据。</p><p v-else class="interview-text">{{ message.text }}</p></li></ol>
 <form v-if="question || state.pendingAnswer || state.answerLocked" @submit.prevent="controller!.answer(false)"><h3>回答当前问题</h3><p v-if="question">问题标识 {{ question.id }} · 序号 {{ question.sequence }}</p><textarea v-model="state.answerText" :readonly="!!state.pendingAnswer || state.answerLocked" :disabled="state.busy" rows="7" aria-label="面试回答"/><p>已输入 {{ interviewAnswerLength(state.answerText) }} / 8000 个 Unicode 字符，不截断。提交后不可编辑；不自动填充、润色或伪造回答。</p><button type="submit" :disabled="state.busy || !!state.pendingAnswer || state.answerLocked || !validInterviewAnswer(state.answerText)">提交回答</button><button type="button" :disabled="state.busy || !!state.pendingAnswer || state.answerLocked || !question" @click="skip">明确跳过</button></form>
 <div v-if="state.pendingAnswer"><p role="alert">上一回答请求尚待核对，原问题、文字与幂等键保持不变。不会把旧草稿提交给新问题。</p><button :disabled="state.busy" @click="controller!.answer(state.pendingAnswer.body.skipped)">用原请求核对 / 重试回答</button><button :disabled="state.busy" @click="recheck">冲突后读取并复核原问题</button><button :disabled="state.busy" @click="discard">核对后放弃本地回答恢复</button></div>
 <p v-if="state.answerLocked" role="alert">旧草稿已锁定。请自行复制留存；不会自动迁移到新问题。</p>
 <div class="interview-actions"><button :disabled="state.busy" @click="refreshCurrent">刷新当前会话</button><button :disabled="state.busy || !!state.pendingAnswer || !!state.pendingCreate || !canEndInterview(state.current)" @click="act('end')">结束会话（无评分）</button><button :disabled="state.busy || !!state.pendingAnswer || !!state.pendingCreate || !['draft','active'].includes(state.current.session.status)" @click="act('cancel')">取消会话</button><button :disabled="state.busy || !!state.pendingAnswer || !!state.pendingCreate" @click="act('remove')">删除会话</button></div>
 <p>结束需要至少一对完整问答且没有未回答问题。取消会话不保证远端调用撤回；实际运行状态见逐次生成区域。删除不会撤回你已另行保存的副本。</p>
 </section>
 <t-dialog v-if="pendingSessionAction" :visible="!changed && !access.lost" :header="pendingSessionAction?.kind === 'end' ? '结束当前面试会话？' : pendingSessionAction?.kind === 'skip' ? '跳过当前问题？' : '取消当前面试会话？'" :close-btn="!state.busy" :close-on-esc-keydown="!state.busy" :close-on-overlay-click="false" :confirm-btn="{ content: pendingSessionAction?.kind === 'end' ? '确认结束会话' : pendingSessionAction?.kind === 'skip' ? '确认跳过问题' : '确认取消会话', disabled: state.busy, loading: state.busy }" :cancel-btn="{ content: '继续面试', disabled: state.busy }" @confirm="confirmSessionAction" @cancel="closeSessionAction" @close="closeSessionAction">
  <p>会话 {{ pendingSessionAction?.id }} · 修订 {{ pendingSessionAction?.revision }}。只操作本次核对的版本。</p>
  <p v-if="pendingSessionAction?.kind === 'end'">仅保存结束状态，不会自动生成评分或复盘；后续复盘仍需独立预览和发送同意。</p>
  <p v-else-if="pendingSessionAction?.kind === 'skip'">将为当前问题保存明确跳过的空回答，未提交文字不会发送；跳过不作为评分证据。</p>
  <p v-else>取消会话并丢弃未提交回答；不保证撤回已发送的远端调用或费用。</p>
 </t-dialog></template>
</template>
<style scoped>
.interview-sources { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:var(--app-space-4); } .interview-actions { display:flex; flex-wrap:wrap; gap:var(--app-space-3); align-items:center; }
label { display:flex; flex-direction:column; gap:var(--app-space-1); margin:var(--app-space-3) 0; } select,textarea { background:var(--c-bg); color:var(--c-text); border:1px solid var(--c-line); padding:var(--app-space-2); border-radius:var(--app-radius-sm); } textarea { width:100%; } button { padding:var(--app-space-2); margin:var(--app-space-1); background:var(--c-surface); color:var(--c-text); border:1px solid var(--c-line); border-radius:var(--app-radius-sm); } .career-card { margin-bottom:var(--app-space-4); } pre,.interview-text { white-space:pre-wrap; overflow-wrap:anywhere; } .interview-transcript { padding-left:var(--app-space-5); } @media(max-width:760px) { .interview-sources { grid-template-columns:1fr; } }
</style>
