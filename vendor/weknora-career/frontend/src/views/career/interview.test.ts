import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'
import { reactive, ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { interviewModes, interviewStatuses } from '../../types/careerInterview'
import type { CareerMatchPin } from '../../types/career'
import type { InterviewView, InterviewCreate, InterviewMessage, InterviewAnswer } from '../../types/careerInterview'
import { interviewState, createInterviewController, pendingInterviewQuestion, canEndInterview, interviewMessageLabel, interviewAnswerLength, validInterviewAnswer, type InterviewClient } from './interview'
const pin: CareerMatchPin = { structure_id: 'structure', revision: 1, source: { document_id: 'doc', version_id: 'v1', document_kind: 'resume', source_sha256: 'hash', text_sha256: 'text', source_provenance: 'extracted_resume', extraction_run_id: 'run', parser_version: 'native', schema_version: 'v1', ruleset_version: 'v1' } }
const question: InterviewMessage = { id: 'q1', sequence: 1, role: 'assistant', kind: 'question', text: '<b>真实问题文本</b>' }
const answer: InterviewMessage = { id: 'a1', sequence: 2, role: 'user', kind: 'answer', text: '合成回答' }
const view = (messages: InterviewMessage[] = [question]): InterviewView => ({ session: { id: 's1', mode: 'tech', status: 'active', revision: 2, basis: { resume: pin, job: { ...pin, structure_id: 'job' } }, created_at: '2026-10-30T00:00:00Z', ended_at: null }, messages: structuredClone(messages) })
const createBody: InterviewCreate = { mode: 'tech', resume_structure_id: 'r', resume_revision: 1, job_structure_id: 'j', job_revision: 1 }
function client(overrides: Partial<InterviewClient> = {}): InterviewClient { return {
 list: async () => ({ success: true, data: [view().session], total: 1 }), get: async () => ({ success: true, data: view() }),
 create: async () => ({ success: true, data: { ...view([]), session: { ...view().session, status: 'draft', revision: 1 } } }),
 answer: async () => ({ success: true, data: { session: { ...view().session, revision: 3 }, message: answer } }),
 end: async () => ({ success: true, data: { ...view().session, status: 'ended' } }), cancel: async () => ({ success: true, data: { ...view().session, status: 'cancelled' } }), remove: async () => ({ success: true, data: null }), ...overrides,
} }
function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(r => { resolve = r }); return { promise, resolve } }
function mountedInterview(t: Parameters<typeof fixture>[0], overrides: Partial<InterviewClient> = {}, query: Record<string, unknown> = {}) {
 const f = fixture(t), changed = ref(false), route = reactive({ query, hash: '' })
 const guard = { ensureCurrent: () => !changed.value, assertCurrent: () => { if (changed.value) throw Error('scope changed') } }
 const component = f.component(new URL('./CareerInterview.vue', import.meta.url), {
  '@/api/careerInterview': { careerInterviewClient: () => client(overrides) }, '@/types/careerInterview': { interviewModes, interviewStatuses },
  './interview': { interviewState, createInterviewController, pendingInterviewQuestion, canEndInterview, interviewMessageLabel, interviewAnswerLength, validInterviewAnswer },
  './useCareerScope': { useCareerScope: () => ({ guard, changed, reload() {} }) }, './applications': { displayApplicationTime: (value: string) => value },
  'vue-router': { onBeforeRouteLeave() {}, useRoute: () => route,
   useRouter: () => ({ replace: async (location: { query: Record<string, unknown> }) => { route.query = location.query } }) },

 })
 return { ...component, changed, route }
}

test('reload opens the linked authorized session and saves only opaque IDs before a new confirmation', async t => {
 const sessionId='11111111-1111-4111-8111-111111111111'
 const intentId='22222222-2222-4222-8222-222222222222'
 const nextIntent='33333333-3333-4333-8333-333333333333'
 const reads: string[]=[]
 let creates=0
 const {vm,route}=mountedInterview(t, {
  get: async (id) => { reads.push(id); return { success:true,data:{...view(),session:{...view().session,id}} } },
  create: async () => { creates++; throw Error('unexpected create') },
 }, { interview_session:sessionId, interview_intent:intentId, notice:'keep' })
 await flush()
 assert.deepEqual(reads,[sessionId])
 assert.equal(vm.state.current.session.id,sessionId)
 assert.equal(vm.resumeIntent,intentId)
 assert.equal(creates,0)
 await vm.rememberReceipt(sessionId,nextIntent)
 assert.deepEqual({...route.query},{interview_session:sessionId,interview_intent:nextIntent,notice:'keep'})
})
test('page end confirmation can be dismissed and only the pinned explicit confirmation calls the API', async t => {
 let ends = 0
 const { vm } = mountedInterview(t, { end: async () => { ends++; return { success: true, data: { ...view().session, status: 'ended' } } } })
 await flush(); vm.state.current = view([question, answer]); await vm.act('end')
 assert.equal(ends, 0); assert.equal(vm.pendingSessionAction.id, 's1'); assert.equal(vm.leave(), false)
 vm.closeSessionAction(); await vm.confirmSessionAction(); assert.equal(ends, 0)
 await vm.act('end'); await vm.confirmSessionAction(); assert.equal(ends, 1); assert.equal(vm.state.current.session.status, 'ended'); assert.equal(vm.pendingSessionAction, null)
})
test('changed revision, selected session, draft or scope invalidates a pending page action', async t => {
 let calls = 0
 const { vm, changed } = mountedInterview(t, { cancel: async () => { calls++; return { success: true, data: view().session } } })
 await flush()
 for (const mutate of [() => { vm.state.current.session.revision++ }, () => { vm.state.current.session.id = 's2' }, () => { vm.state.answerText = 'new draft' }, () => { changed.value = true }]) {
  vm.state.current = view([question, answer]); vm.state.answerText = ''; await vm.act('cancel'); assert.ok(vm.pendingSessionAction)
  mutate(); await vm.confirmSessionAction(); assert.equal(vm.pendingSessionAction, null); assert.equal(calls, 0)
 }
})
test('skip page confirmation never sends until accepted and stores an explicit empty answer', async t => {
 const seen: InterviewAnswer[] = []
 const { vm } = mountedInterview(t, { answer: async (_id, body) => { seen.push(JSON.parse(JSON.stringify(body))); return { success: true, data: { session: { ...view().session, revision: 3 }, message: { ...answer, kind: 'skipped', text: '' } } } }, get: async () => ({ success: true, data: { ...view([question, { ...answer, kind: 'skipped', text: '' }]), session: { ...view().session, revision: 3 } } }) })
 await flush(); vm.state.current = view(); vm.state.answerText = 'not transmitted'; vm.skip(); assert.equal(seen.length, 0)
 await vm.confirmSessionAction(); assert.equal(seen.length, 1); assert.equal(seen[0]?.text, ''); assert.equal(seen[0]?.skipped, true)
})
test('no invented question or end eligibility in empty drafts; only server final question accepted', () => {
 const draft = view([]); draft.session.status = 'draft'
 assert.equal(pendingInterviewQuestion(draft), null); assert.equal(canEndInterview(draft), false)
 assert.equal(pendingInterviewQuestion(view())?.id, 'q1'); assert.equal(canEndInterview(view()), false)
 assert.equal(canEndInterview(view([question, answer])), true)
 assert.equal(pendingInterviewQuestion(view([{ ...question, sequence: 3 }])), null)
 assert.equal(interviewMessageLabel({ ...question, role: 'system' }), '未知消息类型（仅原文展示）')
})
test('declined dirty selection has no side effects or GET; accepted selection fences late response', async () => {
 const state = interviewState(); state.current = view(); state.answerText = '草稿'; let calls = 0
 const old = deferred<{success: boolean; data: InterviewView}>()
 const c = createInterviewController(state, client({ get: async id => { calls++; return id === 'old' ? old.promise : { success: true, data: { ...view(), session: { ...view().session, id } } } } }), () => {})
 assert.equal(await c.select('new', () => false), false); assert.equal(calls, 0); assert.equal(state.answerText, '草稿')
 const p = c.select('old', () => true); await c.select('new', () => true); old.resolve({ success: true, data: { ...view(), session: { ...view().session, id: 'old' } } }); await p
 assert.equal(state.current?.session.id, 'new')
})
test('create timeout retains frozen body and stable key; explicit retry creates no fake message', async () => {
 const state = interviewState(); const seen: {body: InterviewCreate; key: string}[] = []; let attempts = 0
 const base = client(); const c = createInterviewController(state, client({ create: async (body, key) => { seen.push({ body: structuredClone(body), key }); if (++attempts === 1) throw Error('timeout'); return base.create(body, key) } }), () => {}, () => 'stable-key')
 const input = { ...createBody }; await c.create(input); input.mode = 'hr'; await c.create(input)
 assert.deepEqual(seen[0], seen[1]); assert.equal(state.current?.session.status, 'draft'); assert.deepEqual(state.current?.messages, []); assert.equal(state.pendingCreate, null)
})
test('late create after scope clear cannot restore private session or list', async () => {
 const state = interviewState(), pending = deferred<{success: boolean; data: InterviewView}>(); let lists = 0
 const c = createInterviewController(state, client({ create: () => pending.promise, list: async () => { lists++; return { success: true, data: [], total: 0 } } }), () => {})
 const p = c.create(createBody); c.clear(); pending.resolve({ success: true, data: view() }); await p
 assert.equal(state.current, null); assert.equal(lists, 0); assert.equal(state.busy, false)
})
test('answer retries retain exact question/revision/text/key even if the input value changes', async () => {
 const state = interviewState(); state.current = view(); state.answerText = '原回答'; const seen: InterviewAnswer[] = []; let attempts = 0
 const c = createInterviewController(state, client({ answer: async (_id, body) => { seen.push(structuredClone(body)); if (++attempts === 1) throw Error('network'); return { success: true, data: { session: { ...view().session, revision: 3 }, message: { ...answer, text: body.text } } } }, get: async () => ({ success: true, data: view([question, answer]) }) }), () => {}, () => 'answer-key')
 await c.answer(false); state.answerText = '不可嫁接'; await c.answer(false)
 assert.deepEqual(seen[0], seen[1]); assert.equal(seen[1]?.text, '原回答'); assert.equal(state.pendingAnswer, null)
})
test('changed server question locks old answer; conflict reread never silently rebases it', async () => {
 const state = interviewState(); state.current = view(); state.answerText = '旧问题草稿'; let asks = 0, keys = 0
 const c = createInterviewController(state, client({ answer: async () => { throw { status: 409 } }, get: async () => ({ success: true, data: view([question, answer, { ...question, id: 'q2', sequence: 3 }]) }) }), () => {}, () => `key-${++keys}`)
 await c.answer(false); const frozen = structuredClone(state.pendingAnswer)
 await c.recheckAnswer(() => { asks++; return true })
 assert.equal(state.answerLocked, true); assert.equal(state.answerText, '旧问题草稿'); assert.deepEqual(state.pendingAnswer, frozen); assert.equal(asks, 0); assert.equal(keys, 1)
})
test('same question CAS rebind requires explicit consent and obtains new key only then', async () => {
 const state = interviewState(); state.current = view(); state.answerText = 'answer'; let keys = 0
 const c = createInterviewController(state, client({ answer: async () => { throw { status: 409 } }, get: async () => ({ success: true, data: { ...view(), session: { ...view().session, revision: 4 } } }) }), () => {}, () => `key-${++keys}`)
 await c.answer(false); await c.recheckAnswer(() => false); assert.equal(state.pendingAnswer?.body.expected_revision, 2); assert.equal(keys, 1)
 await c.recheckAnswer(() => true); assert.equal(state.pendingAnswer?.body.expected_revision, 4); assert.equal(keys, 2); assert.equal(state.pendingAnswer?.body.question_id, 'q1')
})
test('explicit skip sends exactly empty text without mutating the stored draft into a new question', async () => {
 const state = interviewState(); state.current = view(); state.answerText = 'not sent'; let sent: InterviewAnswer | undefined
 const c = createInterviewController(state, client({ answer: async (_id, body) => { sent = structuredClone(body); throw Error('offline') } }), () => {})
 await c.answer(true); assert.equal(sent?.skipped, true); assert.equal(sent?.text, ''); assert.equal(state.answerText, 'not sent')
})
test('cancel/end/delete require confirmation and do not pretend remote revocation or scores', async () => {
 const state = interviewState(); state.current = view([question, answer]); let calls = 0
 const c = createInterviewController(state, client({ cancel: async () => { calls++; return { success: true, data: { ...view().session, status: 'cancelled' } } } }), () => {})
 await c.action('cancel', () => false); assert.equal(calls, 0); await c.action('cancel', () => true)
 assert.equal(calls, 1); assert.equal(state.current?.session.status, 'cancelled'); assert.match(state.notice, /不保证撤回/)
})
test('unmount fences pending reads and prevents subsequent requests', async () => {
 const state = interviewState(), read = deferred<{success: boolean; data: InterviewView}>(); let calls = 0
 const c = createInterviewController(state, client({ get: () => read.promise, list: async () => { calls++; return { success: true, data: [], total: 0 } } }), () => {})
 const p = c.select('s1', () => true); c.dispose(); read.resolve({ success: true, data: view() }); await p; await c.list()
 assert.equal(state.current, null); assert.equal(calls, 0)
})
test('template uses escaped transcript, source warning and no fake generation controls', () => {
 const source = readFileSync(new URL('./CareerInterview.vue', import.meta.url), 'utf8')
 assert.match(source, /\{\{ message.text \}\}/); assert.doesNotMatch(source, /v-html|<Markdown/)
 assert.match(source, /不是人工更正后的条目/); assert.match(source, /仅创建空草稿（不生成问题）/)
 assert.match(source, /模型生成取决于下方服务端能力与每次明确同意/)
 const panel = readFileSync(new URL('../../components/career/interview/InterviewGenerationPanel.vue', import.meta.url), 'utf8')
 assert.match(panel, /!capability\?\.available/); assert.match(panel, /不使用假问题或假评分/)
})
test('acknowledged answer remains visible if subsequent refresh fails; no duplicate answer enabled', async () => {
 const state = interviewState(); state.current = view(); state.answerText = '合成回答'
 const c = createInterviewController(state, client({ get: async () => { throw Error('refresh offline') } }), () => {})
 await c.answer(false)
 assert.equal(state.pendingAnswer, null); assert.deepEqual(state.current?.messages, [question, answer]); assert.equal(pendingInterviewQuestion(state.current), null)
 assert.match(state.notice, /回答已保存/)
})
test('starting create cancels an older detail read so it cannot overwrite the created session', async () => {
 const state = interviewState(), old = deferred<{success: boolean; data: InterviewView}>()
 const c = createInterviewController(state, client({ get: () => old.promise }), () => {})
 const p = c.select('old', () => true); await c.create(createBody); old.resolve({ success: true, data: { ...view(), session: { ...view().session, id: 'old' } } }); await p
 assert.equal(state.current?.session.id, 's1'); assert.equal(state.current?.session.status, 'draft')
})

test('unknown network or 5xx outcome preserves original answer key and revision after same-question reread', async () => {
 for (const failure of [new Error('network'), { status: 503 }]) {
  const state = interviewState(); state.current = view(); state.answerText = '原文字'; let keys = 0, confirmations = 0
  const c = createInterviewController(state, client({ answer: async () => { throw failure }, get: async () => ({ success: true, data: { ...view(), session: { ...view().session, revision: 9 } } }) }), () => {}, () => `key-${++keys}`)
  await c.answer(false); const original = structuredClone(state.pendingAnswer)
  await c.recheckAnswer(() => { confirmations++; return true })
  assert.deepEqual(state.pendingAnswer, original); assert.equal(keys, 1); assert.equal(confirmations, 0); assert.equal(state.answerConflict, false)
 }
})
test('forbidden or missing recheck clears persistent transcript/history but preserves only local draft', async () => {
 for (const status of [403, 404]) {
  const state = interviewState(); state.current = view(); state.rows = [view().session]; state.total = 1; state.answerText = '尚未确认的本地输入'
  const c = createInterviewController(state, client({ answer: async () => { throw Error('network') }, get: async () => { throw { status } } }), () => {})
  await c.answer(false); await c.recheckAnswer(() => true)
  assert.equal(state.current, null); assert.deepEqual(state.rows, []); assert.equal(state.total, 0)
  assert.equal(state.answerText, '尚未确认的本地输入'); assert.equal(state.answerLocked, true)
  c.clear(); assert.equal(state.answerText, ''); assert.equal(state.pendingAnswer, null)
 }
})
test('answer validation counts Unicode code points without UTF16 emoji truncation', async () => {
 const valid = '😀'.repeat(8000), invalid = valid + '😀'
 assert.equal(valid.length, 16000); assert.equal(interviewAnswerLength(valid), 8000); assert.equal(validInterviewAnswer(valid), true); assert.equal(validInterviewAnswer(invalid), false)
 const state = interviewState(); state.current = view(); state.answerText = invalid; let calls = 0
 const c = createInterviewController(state, client({ answer: async () => { calls++; throw Error('unused') } }), () => {})
 await c.answer(false); assert.equal(calls, 0); assert.equal(state.answerText, invalid); assert.equal(state.pendingAnswer, null)
})

test('generation permission failure invalidates older session/list reads while preserving only local draft', async () => {
 const state = interviewState(), oldDetail = deferred<{success: boolean; data: InterviewView}>(), oldList = deferred<{success: boolean; data: InterviewView['session'][]; total: number}>()
 const c = createInterviewController(state, client({ get: () => oldDetail.promise, list: () => oldList.promise }), () => {})
 const detail = c.select('s1', () => true), list = c.list(); state.answerText = '本地草稿'
 c.invalidatePrivate(); oldDetail.resolve({ success: true, data: view() }); oldList.resolve({ success: true, data: [view().session], total: 1 }); await Promise.all([detail, list])
 assert.equal(state.current, null); assert.deepEqual(state.rows, []); assert.equal(state.answerText, '本地草稿'); assert.equal(state.answerLocked, true)
})
