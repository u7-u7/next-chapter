import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { reactive } from 'vue'
import { fixture as vueFixture, flush } from '../../test-utils/vueFixture'
import { memoryRecallController, memoryRecallState, usableRecallGrants, validRecallQuery, type MemoryRecallClient } from './memoryRecall'
import type { CareerScopeGuard } from '../../views/career/scope'
import type { MemoryRecallApproval, MemoryRecallIssue, MemoryRecallResponse, MemoryRecallResult, MemoryRecallView } from '../../types/careerMemoryRecall'
import type { ProjectionView } from '../../types/careerMemoryProjection'
const memoryID = '11111111-1111-4111-8111-111111111111', projectionID = '22222222-2222-4222-8222-222222222222', recallID = '33333333-3333-4333-8333-333333333333', key = '44444444-4444-4444-8444-444444444444'
const now = Date.now(), until = new Date(now + 3600000).toISOString(), expires = new Date(now + 300000).toISOString(), created = new Date(now).toISOString(), destination = 'http://127.0.0.1:18105'
const grant = (): ProjectionView => ({ id: projectionID, memory_id: memoryID, memory_revision: 2, purpose: 'interview_practice', destination, use_until: until, created_at: created, retired_at: null, send_started: true, acknowledged: true, ready: true, cleanup_state: 'none', error_code: '' })
const issue = (): MemoryRecallIssue => ({ projection_ids: [projectionID], purpose: 'interview_practice', query: 'SYNTHETIC_PRIVATE<b>如何练习</b>😀é', top_k: 3 })
const view = (input = issue()): MemoryRecallView => ({ id: recallID, query: input.query, purpose: input.purpose, destination, top_k: input.top_k, status: 'awaiting_consent', error_code: '', delivery_may_have_occurred: false, created_at: created, expires_at: expires, selected: [{ projection_id: projectionID, memory_id: memoryID, memory_revision: 2, kind: 'preference', content: 'SYNTHETIC_PRIVATE一次一个问题 <b>😀é</b>', use_until: until }] })
const result = (): MemoryRecallResult => { const q = view(); return { query: { ...q, status: 'succeeded', delivery_may_have_occurred: true }, available: true, reason: 'ready', hits: [{ ...q.selected[0]!, score: 3.45 }] } }
function setup() {
 let valid = true, lost = 0
 const state = memoryRecallState(), calls: { id: string; body: MemoryRecallApproval }[] = [], issued: MemoryRecallIssue[] = [], deleted: string[] = []
 const api: MemoryRecallClient = {
  capabilities: async () => ({ success: true, data: { available: true, reason: 'ready', destination, max_use_hours: 720, recall_available: true } }),
  grants: async () => ({ success: true, data: { items: [grant()], total: 1, limit: 20, offset: 0 } }),
  history: async () => ({ success: true, data: { items: [view()] } }),
  get: async id => ({ success: true, data: { ...result(), query: { ...result().query, id } } }),
  issue: async input => { issued.push(structuredClone(input)); return { success: true, data: view(input) } },
  send: async (id, body) => { calls.push({ id, body: { ...body } }); return { success: true, data: result() } },
  remove: async id => { deleted.push(id); return { success: true, data: { deleted: true } } },
 }
 const scope = { ensureCurrent: () => valid } as CareerScopeGuard
 const control = memoryRecallController(state, scope, api, () => lost++, () => key)
 return { state, api, control, calls, issued, deleted, invalidate: () => { valid = false }, lost: () => lost }
}
function deferred<T>() { let resolve!: (v: T) => void; const promise = new Promise<T>(r => { resolve = r }); return { promise, resolve } }
test('query limits count Unicode codepoints and bytes without trimming or rewriting valid content', () => {
 assert.equal(validRecallQuery('😀'.repeat(1000)), true); assert.equal(validRecallQuery('😀'.repeat(1001)), false); assert.equal(validRecallQuery(' '.repeat(10)), false); assert.equal(validRecallQuery(' <b>abc</b> '), true)
})
test('manual metadata refresh and accurate preview never send; a separate unchecked consent is required', async () => {
 const f = setup(); await f.control.refresh(); assert.equal(f.calls.length, 0); await f.control.issue(issue()); assert.equal(f.state.preview?.query, issue().query); assert.equal(f.state.approved, false); assert.equal(f.calls.length, 0)
 await f.control.send(); assert.equal(f.calls.length, 0); f.state.approved = true; await f.control.send(); assert.deepEqual(f.calls, [{ id: recallID, body: { explicit_confirm: true, idempotency_key: key } }]); assert.equal(f.state.result?.hits[0]?.score, 3.45); assert.equal(f.state.preview, null)
})
test('only current ready unretired same-purpose same-recipient grants are eligible', async () => {
 const base = grant(); for (const changed of [{ ...base, ready: false }, { ...base, retired_at: created }, { ...base, destination: 'https://foreign.invalid' }, { ...base, purpose: 'learning_plan' as const }, { ...base, use_until: created }]) assert.equal(usableRecallGrants([changed], 'interview_practice', destination).length, 0)
 const f = setup(); await f.control.refresh(); f.state.grants[0]!.ready = false; await f.control.issue(issue()); assert.equal(f.issued.length, 0); assert.equal(f.state.preview, null)
})
test('query or grant changes abort and fence a late preview even if the old request ignores cancellation', async () => {
 const f = setup(); await f.control.refresh(); const late = deferred<MemoryRecallResponse<MemoryRecallView>>(); let signal: AbortSignal | undefined
 f.api.issue = (_input, s) => { signal = s; return late.promise }; const pending = f.control.issue(issue()); f.control.invalidatePreview(); assert.equal(signal?.aborted, true); late.resolve({ success: true, data: view() }); await pending; assert.equal(f.state.preview, null); assert.equal(f.calls.length, 0)
 const g = setup(); await g.control.refresh(); await g.control.issue(issue()); g.state.approved = true; g.api.grants = async () => ({ success: true, data: { items: [{ ...grant(), ready: false }], total: 1, limit: 20, offset: 0 } }); await g.control.refresh(); assert.equal(g.state.preview, null); assert.equal(g.state.approved, false)
})
test('unknown sends keep the exact original ID and key; refresh/get do not send and explicit recovery consumes no new intent', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true; const original = f.api.send; let count = 0
 f.api.send = async (id, body) => { count++; if (count === 1) { f.calls.push({ id, body: { ...body } }); throw Error('private provider details') }; return original(id, body) }
 await f.control.send(); assert.equal(count, 1); assert.ok(f.state.pending); assert.doesNotMatch(f.state.error, /private provider/); await f.control.refresh(); await f.control.send(); assert.equal(count, 1)
 await f.control.send(true); assert.equal(count, 2); assert.equal(f.issued.length, 1); assert.deepEqual(f.calls[0], f.calls[1]); assert.equal(f.state.pending, null)
 const g = setup(); await g.control.refresh(); await g.control.issue(issue()); g.state.approved = true; g.api.send = async () => { throw Error('unknown') }; await g.control.send(); await g.control.inspect(recallID); assert.equal(g.state.pending, null); assert.equal(g.calls.length, 0); assert.equal(g.issued.length, 1)
})
test('explicit local acknowledgement releases unknown recovery without any server mutation or synthetic success', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true; f.api.send = async () => { throw Error('unknown') }; await f.control.send(); f.control.acknowledgeUnknown(false); assert.ok(f.state.pending); f.control.acknowledgeUnknown(true); assert.equal(f.state.pending, null); assert.equal(f.calls.length, 0); assert.equal(f.deleted.length, 0); assert.equal(f.state.result, null)
})
test('scope and explicit private access loss clear query/result bodies and fence late successful sends', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true; const late = deferred<MemoryRecallResponse<MemoryRecallResult>>(); f.api.send = () => late.promise; const pending = f.control.send(); f.invalidate(); late.resolve({ success: true, data: result() }); await pending; assert.equal(f.state.preview, null); assert.equal(f.state.result, null); assert.equal(f.state.history.length, 0); assert.equal(f.state.pending, null)
 for (const status of [401, 403, 404]) { const g = setup(); await g.control.refresh(); await g.control.issue(issue()); g.api.history = async () => { throw { status, message: 'private error body' } }; await g.control.refresh(); assert.equal(g.state.locked, true); assert.equal(g.state.preview, null); assert.equal(g.state.grants.length, 0); assert.equal(g.state.history.length, 0); assert.equal(g.lost(), 1); assert.doesNotMatch(g.state.error, /private error body/) }
})
test('expired results clear locally without queries and changed canonical result bodies never enter available hits', async () => {
 const f = setup(); await f.control.refresh(); await f.control.inspect(recallID); assert.ok(f.state.result); f.control.expire(now + 300001); assert.equal(f.state.result, null); assert.equal(f.state.history.length, 0); assert.equal(f.calls.length, 0)
 const g = setup(); g.api.get = async () => ({ success: true, data: { ...result(), hits: [{ ...result().hits[0]!, content: 'foreign snippet' }] } }); await g.control.inspect(recallID); assert.equal(g.state.result, null); assert.ok(g.state.error)
})
test('metadata dependency failure invalidates old grants, consent and result bodies without sending', async () => {
 const f = setup(); await f.control.refresh(); await f.control.inspect(recallID); await f.control.issue(issue()); f.state.approved = true; f.api.grants = async () => { throw Error('private database error') }; await f.control.refresh(); assert.equal(f.state.preview, null); assert.equal(f.state.result, null); assert.equal(f.state.grants.length, 0); assert.equal(f.state.history.length, 0); assert.equal(f.calls.length, 0); assert.doesNotMatch(f.state.error, /private database/)
})
test('a sibling authorization change clears cached authority and fences late metadata until an explicit refresh', async () => {
 const f = setup(); await f.control.refresh(); await f.control.inspect(recallID)
 const late = deferred<Awaited<ReturnType<MemoryRecallClient['grants']>>>(); let signal: AbortSignal | undefined
 f.api.grants = s => { signal = s; return late.promise }; const reading = f.control.refresh()
 f.control.invalidateAuthorization(); assert.equal(signal?.aborted, true); assert.equal(f.state.result, null); assert.deepEqual(f.state.grants, []); assert.deepEqual(f.state.history, []); assert.equal(f.state.loading, false)
 late.resolve({ success: true, data: { items: [grant()], total: 1, limit: 20, offset: 0 } }); await reading
 assert.deepEqual(f.state.grants, []); await f.control.issue(issue()); assert.equal(f.issued.length, 0); assert.equal(f.calls.length, 0)
 f.api.grants = async () => ({ success: true, data: { items: [{ ...grant(), retired_at: created, ready: false }], total: 1, limit: 20, offset: 0 } })
 await f.control.refresh(); assert.equal(usableRecallGrants(f.state.grants, 'interview_practice', destination).length, 0)
})
test('authorization invalidation fences late sends without losing the original unknown receipt or issuing another query', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true
 const late = deferred<MemoryRecallResponse<MemoryRecallResult>>(); f.api.send = (id, body) => { f.calls.push({ id, body: { ...body } }); return late.promise }
 const sending = f.control.send(); const pending = structuredClone(f.state.pending); f.control.invalidateAuthorization()
 assert.equal(f.state.preview, null); assert.equal(f.state.approved, false); assert.equal(f.state.busy, false); assert.deepEqual(f.state.pending, pending)
 late.resolve({ success: true, data: result() }); await sending; assert.equal(f.state.result, null); assert.deepEqual(f.state.pending, pending)
 await f.control.send(); assert.equal(f.calls.length, 1); assert.equal(f.issued.length, 1)
 await f.control.inspect(recallID); assert.equal(f.state.pending, null); assert.equal(f.calls.length, 1)
})
test('Vue reactive recall state retains an unknown deletion while clearing cached private bodies', async () => {
 const f = setup(), state = reactive(memoryRecallState()), control = memoryRecallController(state, { ensureCurrent: () => true } as CareerScopeGuard, f.api)
 await control.refresh(); await control.inspect(recallID); f.api.remove = async () => { throw Error('unknown') }; await control.remove(recallID)
 assert.equal(state.pendingDelete, recallID); control.invalidateAuthorization(); assert.equal(state.pendingDelete, recallID); assert.equal(state.result, null); assert.deepEqual(state.history, []); assert.deepEqual(state.grants, [])
})
test('mounted recall clears old candidates for both sibling mutations and changed read-only authorization snapshots', async t => {
 const f = setup(), browser = vueFixture(t)
 const { vm } = browser.component(new URL('./CareerMemoryRecall.vue', import.meta.url), { '../../api/careerMemoryRecall': { careerMemoryRecallClient: () => f.api } }, { scope: { ensureCurrent: () => true }, disabled: false, scopeChanged: false, accessLost: false, authorizationChanging: false, authorizationRevision: 0 })
 await flush(); await vm.control.inspect(recallID); assert.ok(vm.state.result)
 vm.$.props.authorizationChanging = true; assert.equal(vm.state.result, null); assert.equal(vm.state.grants.length, 0)
 vm.$.props.authorizationChanging = false; await vm.control.refresh(); await vm.control.inspect(recallID); assert.ok(vm.state.result)
 vm.$.props.authorizationRevision = 1; assert.equal(vm.state.result, null); assert.equal(vm.state.history.length, 0); assert.equal(f.calls.length, 0)
})
test('foreground recheck removes recall content revoked elsewhere without issuing or sending a query', async t => {
 const f = setup(), browser = vueFixture(t)
 let grantReads = 0
 const original = f.api.grants
 f.api.grants = signal => { grantReads++; return original(signal) }
 const { vm, close } = browser.component(new URL('./CareerMemoryRecall.vue', import.meta.url), { '../../api/careerMemoryRecall': { careerMemoryRecallClient: () => f.api } }, { scope: { ensureCurrent: () => true }, disabled: false, scopeChanged: false, accessLost: false })
 await flush()
 await vm.control.inspect(recallID)
 assert.ok(vm.state.result)
 f.api.grants = async () => { grantReads++; return { success: true, data: { items: [{ ...grant(), retired_at: created, ready: false }], total: 1, limit: 20, offset: 0 } } }
 f.api.history = async () => ({ success: true, data: { items: [] } })
 browser.window.dispatchEvent(new Event('focus'))
 await flush()
 assert.equal(vm.state.result, null)
 assert.equal(vm.state.history.length, 0)
 assert.match(vm.state.message, /已清除旧召回内容/)
 assert.equal(grantReads, 2)
 browser.window.dispatchEvent(new Event('focus'))
 await flush()
 assert.equal(grantReads, 2, 'do not poll after displayed recall data are cleared')
 assert.equal(f.calls.length, 0)
 assert.equal(f.issued.length, 0)
 close()
 browser.window.dispatchEvent(new Event('focus'))
 assert.equal(grantReads, 2)
})

test('deleting only local query records is explicit and unknown deletion reuses the same ID', async () => {
 const f = setup(); await f.control.refresh(); const original = f.api.remove; let count = 0; f.api.remove = async id => { count++; if (count === 1) { f.deleted.push(id); throw Error('unknown') }; return original(id) }
 await f.control.remove(recallID); assert.equal(f.state.pendingDelete, recallID); await f.control.remove(); assert.deepEqual(f.deleted, [recallID, recallID]); assert.equal(f.state.pendingDelete, ''); assert.equal(f.state.history.length, 0); assert.equal(f.calls.length, 0)
})
test('recall component compiles and renders query/body as inert text without persistence or automatic model use', () => {
 const source = readFileSync(new URL('./CareerMemoryRecall.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(source); assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'memory-recall' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerMemoryRecall.vue', id: 'memory-recall' }).errors, [])
 assert.doesNotMatch(source, /v-html|localStorage|sessionStorage/); assert.match(source, /召回结果不会自动进入模型上下文/)
})
