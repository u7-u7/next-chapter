import assert from 'node:assert/strict'
import test from 'node:test'
import {fixture as vueFixture,flush} from '../../test-utils/vueFixture'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { projectionController, projectionState, projectionStatus, type ProjectionClient } from './memoryProjection'
import type { ProjectionApproval, ProjectionIssue, ProjectionPreview, ProjectionResult, ProjectionView } from '../../types/careerMemoryProjection'
import type { CareerScopeGuard } from '../../views/career/scope'
const memoryID = '11111111-1111-4111-8111-111111111111', intentID = '22222222-2222-4222-8222-222222222222', projectionID = '33333333-3333-4333-8333-333333333333'
const issue = (): ProjectionIssue => ({ memory_id: memoryID, expected_revision: 2, purpose: 'interview_practice', use_until: new Date(Date.now() + 3600000).toISOString() })
const preview = (inValue: ProjectionIssue): ProjectionPreview => ({ id: intentID, memory_id: inValue.memory_id, memory_revision: inValue.expected_revision, content: '<b>SYNTHETIC_PRIVATE</b> 😀é', purpose: inValue.purpose, destination: 'http://127.0.0.1:18105', use_until: inValue.use_until, expires_at: new Date(Date.now() + 300000).toISOString() })
const row = (): ProjectionView => ({ id: projectionID, memory_id: memoryID, memory_revision: 2, purpose: 'interview_practice', destination: 'http://127.0.0.1:18105', use_until: new Date(Date.now() + 3600000).toISOString(), created_at: new Date().toISOString(), retired_at: null, send_started: false, acknowledged: false, ready: false, cleanup_state: 'none', error_code: '' })
function setup() {
 let valid = true, privateGone = 0, authorizationChanges = 0
 const state = projectionState(), confirmations: { id: string; body: ProjectionApproval }[] = [], revocations: string[] = []
 const scope = { ensureCurrent: () => valid } as CareerScopeGuard
 const api: ProjectionClient = {
  capabilities: async () => ({ success: true, data: { available: true, reason: 'ready', destination: 'http://127.0.0.1:18105', max_use_hours: 720, recall_available: false } }),
  get: async id => ({ success: true, data: { ...row(), id } }),
  list: async offset => ({ success: true, data: { items: [row()], total: 1, limit: 20, offset } }),
  issue: async input => ({ success: true, data: preview(input) }),
  confirm: async (id, body) => { confirmations.push({ id, body: { ...body } }); return { success: true, data: row() } },
  revoke: async id => { revocations.push(id); return { success: true, data: { ...row(), id, retired_at: new Date().toISOString(), cleanup_state: 'pending' } } },
 }
 const control = projectionController(state, scope, api, () => privateGone++, () => '44444444-4444-4444-8444-444444444444', () => authorizationChanges++)
 return { state, api, control, confirmations, revocations, invalidate: () => { valid = false }, privateGone: () => privateGone, authorizationChanges: () => authorizationChanges }
}
function deferred<T>() { let resolve!: (v: T) => void; const promise = new Promise<T>(r => { resolve = r }); return { promise, resolve } }
test('projection needs a fresh accurate preview and separate explicit checkbox before any confirmation', async () => {
 const f = setup(); await f.control.refresh(); await f.control.confirm(); assert.equal(f.confirmations.length, 0)
 const input = issue(); await f.control.issue(input); assert.equal(f.state.preview?.content, preview(input).content); assert.equal(f.state.approved, false)
 await f.control.confirm(); assert.equal(f.confirmations.length, 0); f.state.approved = true; await f.control.confirm()
 assert.equal(f.confirmations.length, 1); assert.deepEqual(f.confirmations[0], { id: intentID, body: { explicit_confirm: true, idempotency_key: '44444444-4444-4444-8444-444444444444' } }); assert.equal(f.state.preview, null)
})
test('unknown confirmation is retained and only explicit recovery reuses the exact intent and key', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true
 const original = f.api.confirm; let count = 0
 f.api.confirm = async (id, body) => { count++; if (count === 1) { f.confirmations.push({ id, body: { ...body } }); throw Error('private text and secret') }; return original(id, body) }
 await f.control.confirm(); assert.ok(f.state.pending); assert.equal(count, 1); assert.doesNotMatch(f.state.error, /private text|secret/)
 f.control.invalidatePreview(); await f.control.refresh(); await f.control.confirm(); assert.equal(count, 1)
 await f.control.confirm(true); assert.equal(count, 2); assert.deepEqual(f.confirmations[0], f.confirmations[1]); assert.equal(f.state.pending, null)
})
test('read-only inspection never resolves unknown confirmation without an explicit local acknowledgement', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true; f.api.confirm = async () => { throw Error('unknown') }; await f.control.confirm(); assert.ok(f.state.pending)
 await f.control.inspect(projectionID); assert.equal(f.state.detail?.id, projectionID); assert.ok(f.state.pending); f.control.acknowledgeUnknown(false); assert.ok(f.state.pending)
 f.control.acknowledgeUnknown(true); assert.equal(f.state.pending, null); assert.equal(f.confirmations.length, 0); assert.equal(f.revocations.length, 0)
})
test('selection/source changes abort preview and prevent late responses restoring authority', async () => {
 const f = setup(); await f.control.refresh(); const late = deferred<ProjectionResult<ProjectionPreview>>(); let signal: AbortSignal | undefined; const input = issue()
 f.api.issue = (_body, s) => { signal = s; return late.promise }; const pending = f.control.issue(input); f.control.invalidatePreview(); assert.equal(signal?.aborted, true)
 late.resolve({ success: true, data: preview(input) }); await pending; assert.equal(f.state.preview, null); assert.equal(f.state.approved, false); assert.equal(f.confirmations.length, 0)
})
test('read-only refresh notifies consumers when known authorization changes, without sending or treating cleanup metadata as permission', async () => {
 const f = setup(); let current = { ...row(), ready: true }
 f.api.list = async offset => ({ success: true, data: { items: [{ ...current }], total: 1, limit: 20, offset } })
 await f.control.refresh(); await f.control.refresh(); assert.equal(f.authorizationChanges(), 0)
 current = { ...current, retired_at: new Date().toISOString(), ready: false, cleanup_state: 'pending' }
 await f.control.refresh(); assert.equal(f.authorizationChanges(), 1)
 current = { ...current, cleanup_state: 'verified' }; await f.control.refresh(); assert.equal(f.authorizationChanges(), 1)
 f.api.list = async () => { throw Error('dependency unavailable') }; await f.control.refresh(); assert.equal(f.authorizationChanges(), 2)
 assert.equal(f.confirmations.length, 0); assert.equal(f.revocations.length, 0)
})
test('scope changes discard late private reads and full access loss clears body, rows and pending', async () => {
 const f = setup(); await f.control.refresh(); await f.control.issue(issue()); f.state.approved = true
 const late = deferred<ProjectionResult<ProjectionView>>(); f.api.confirm = () => late.promise; const pending = f.control.confirm(); f.invalidate(); late.resolve({ success: true, data: row() }); await pending
 assert.equal(f.state.preview, null); assert.equal(f.state.rows.length, 0); assert.equal(f.state.pending, null)
 for (const status of [401, 403, 404]) { const g = setup(); await g.control.refresh(); await g.control.issue(issue()); g.api.list = async () => { throw { status, message: 'private server body' } }; await g.control.refresh(); assert.equal(g.state.locked, true); assert.equal(g.state.rows.length, 0); assert.equal(g.state.preview, null); assert.equal(g.privateGone(), 1); assert.doesNotMatch(g.state.error, /private server body/) }
})
test('disabled capabilities prevent new preview but preserve history and explicit revoke with exact recovery', async () => {
 const f = setup(); f.api.capabilities = async () => ({ success: true, data: { available: false, reason: 'disabled', destination: '', max_use_hours: 720, recall_available: false } }); await f.control.refresh(); await f.control.issue(issue()); assert.equal(f.state.preview, null); assert.equal(f.state.rows.length, 1)
 const original = f.api.revoke; let count = 0; f.api.revoke = async id => { count++; if (count === 1) { f.revocations.push(id); throw Error('network') }; return original(id) }
 await f.control.revoke(projectionID); assert.equal(f.state.pendingRevoke, projectionID); await f.control.revoke(); assert.deepEqual(f.revocations, [projectionID, projectionID]); assert.equal(f.state.pendingRevoke, '')
})
test('foreign preview, known conflicts and expired preview never become implicit authorization', async () => {
 const f = setup(); await f.control.refresh(); f.api.issue = async input => ({ success: true, data: { ...preview(input), memory_revision: 3 } }); await f.control.issue(issue()); assert.equal(f.state.preview, null); assert.ok(f.state.error)
 f.api.issue = async input => ({ success: true, data: { ...preview(input), expires_at: new Date(Date.now() - 1000).toISOString() } }); await f.control.issue(issue()); f.state.approved = true; await f.control.confirm(); assert.equal(f.confirmations.length, 0)
 f.api.issue = async input => ({ success: true, data: preview(input) }); await f.control.issue(issue()); f.state.approved = true; f.api.confirm = async () => { throw { status: 409 } }; await f.control.confirm(); assert.equal(f.state.pending, null); assert.equal(f.state.preview, null)
})
test('absence with unknown write is not final erasure and exact-ref verification stays explicitly limited', () => {
 assert.match(projectionStatus({ ...row(), retired_at: new Date().toISOString(), cleanup_state: 'observed_absent' }), /晚到，继续清理/)
 assert.match(projectionStatus({ ...row(), retired_at: new Date().toISOString(), cleanup_state: 'verified' }), /不含父级摘要、缓存、备份或物理擦除/)
})
test('projection component compiles with literal text, unchecked independent consent and no HTML or storage persistence', () => {
 const source = readFileSync(new URL('./CareerMemoryProjection.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(source)
 assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'memory-projection' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerMemoryProjection.vue', id: 'memory-projection' }).errors, [])
 assert.doesNotMatch(source, /v-html|localStorage|sessionStorage/); assert.match(source, /state.preview.content/); assert.match(source, /单独明确同意此记忆投影发送/)
})

test('projection UI defaults within native permission and rejects purpose or deadline outside that permission',async t=>{
 const f=vueFixture(t),nativeUntil=new Date(Date.now()+3600000).toISOString();let issues=0
 const {vm}=f.component(new URL('./CareerMemoryProjection.vue',import.meta.url),{'../../api/careerMemoryProjection':{careerMemoryProjectionClient:()=>({capabilities:async()=>({success:true,data:{available:true,reason:'ready',destination:'http://127.0.0.1:18105',max_use_hours:720,recall_available:true}}),list:async()=>({success:true,data:{items:[],total:0,limit:20,offset:0}}),issue:async()=>{issues++;throw Error('unexpected')}})}},{scope:{ensureCurrent:()=>true},selected:{id:memoryID,revision:2,status:'confirmed',usage_policy:{purposes:['interview_practice'],use_until:nativeUntil}},eligible:true,disabled:false,scopeChanged:false,accessLost:false})
 await flush();assert.equal(vm.validUntil,true);assert.ok(Date.parse(vm.useUntil)<=Date.parse(nativeUntil));vm.purpose='learning_plan';assert.equal(vm.validUntil,false);await vm.preview();assert.equal(issues,0)
 vm.purpose='interview_practice';const tooLate=new Date(Date.parse(nativeUntil)+60000);vm.until=new Date(tooLate.getTime()-tooLate.getTimezoneOffset()*60000).toISOString().slice(0,16);assert.equal(vm.validUntil,false);await vm.preview();assert.equal(issues,0)
 vm.$.props.selected={id:memoryID,revision:3,status:'confirmed'};assert.equal(vm.nativeActive,false);assert.equal(vm.validUntil,false)
})
