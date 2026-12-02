import assert from 'node:assert/strict'
import test from 'node:test'
import {reactive} from 'vue'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { fixture } from '../../test-utils/vueFixture'
import { createProposalReview, initialProposalState, validProposalView, type CareerProposalClient } from './proposalReview'
import type { CareerProposalReviewView, CareerApprovedComposition, CareerProposalDecision } from '../../types/careerProposal'
import type { CareerScopeGuard } from '../../views/career/scope'
const view = (revision = 0, status: CareerProposalDecision['status'] = 'pending'): CareerProposalReviewView => ({ review: { run_id: 'run', revision, created_at: '', decisions: [{ block_id: 'block1', status }] }, composition_id: 'composition', boundary_revision: 2, groups: [{ id: 'block1', kind: 'experience', members: [{ id: 'claim', field: 'statement', value: '<script>not HTML</script>' } as any], eligible: true }], before_order: ['block1'], after_order: ['block1'], can_approve: status !== 'pending', stale: false })
const approved = (revision = 1): CareerApprovedComposition => ({ id: 'approved', run_id: 'run', review_revision: revision, composition_id: 'composition', boundary_revision: 2, basis: {} as any, block_order: ['block1'], created_at: '' })
function setup() {
 let valid = true, saves = 0; const keys: string[] = [], state = initialProposalState()
 const client: CareerProposalClient = { get: async () => view(), save: async (_id, rev, decisions) => { saves++; return { ...view(rev + 1, decisions[0]!.status), review: { ...view(rev + 1).review, decisions } } }, approve: async (_id, rev, key) => { keys.push(key); return approved(rev) } }
 const scope = { ensureCurrent: () => valid } as CareerScopeGuard
 const control = createProposalReview(state, client, scope, () => 'stable-approval-key')
 return { state, client, control, keys, saves: () => saves, invalidate: () => { valid = false } }
}
test('pending cannot approve; accepted single block can keep same actual order; separate confirmation required', async () => {
 const f = setup(); await f.control.load('run'); f.control.confirm(true); await f.control.approve(); assert.equal(f.keys.length, 0)
 f.control.decide('block1', 'accepted'); assert.equal(f.state.dirty, true); assert.equal(f.control.canApprove(), false); await f.control.save(); assert.equal(f.state.view?.review.revision, 1); assert.deepEqual(f.state.view?.before_order, f.state.view?.after_order)
 await f.control.approve(); assert.equal(f.keys.length, 0); f.control.confirm(true); await f.control.approve(); assert.equal(f.state.approved?.id, 'approved'); assert.deepEqual(f.keys, ['stable-approval-key'])
})
test('stale, historical, malformed or unsaved decisions cannot approve', async () => {
 for(const altered of [{ stale: true }, { can_approve: false }]) { const f = setup(); f.client.get = async () => ({ ...view(1, 'accepted'), ...altered }); await f.control.load('run'); f.control.confirm(true); await f.control.approve(); assert.equal(f.keys.length, 0) }
 const f = setup(); f.client.get = async () => view(1, 'accepted'); await f.control.load('run', 1); assert.equal(f.control.editable(), false)
 assert.equal(validProposalView({ ...view(), after_order: ['foreign'] }, 'run'), false); assert.equal(validProposalView(view(), 'foreign'), false)
})
test('CAS/unknown save preserves choices and requires refresh, never automatically overwrites', async () => {
 const f = setup(); await f.control.load('run'); f.control.decide('block1', 'rejected'); let calls = 0; f.client.save = async () => { calls++; throw Error('secret source') }; await f.control.save(); await f.control.save(); assert.equal(calls, 1); assert.equal(f.state.decisions[0]?.status, 'rejected'); assert.equal(f.state.needsRefresh, true); assert.doesNotMatch(f.state.message, /secret/); assert.equal(f.control.canApprove(), false)
 await f.control.load('run'); assert.equal(f.state.needsRefresh, false); assert.equal(f.state.decisions[0]?.status, 'pending')
})
test('approval unknown preserves original key and freezes edits until explicit same-request recovery', async () => {
 const f = setup(); f.client.get = async () => view(1, 'accepted'); await f.control.load('run'); f.control.confirm(true)
 let calls = 0; const keys: string[] = []; f.client.approve = async (_id, rev, key) => { keys.push(key); if (++calls === 1) throw Error('network'); return approved(rev) }
 await f.control.approve(); f.control.decide('block1', 'rejected'); await f.control.load('other'); await f.control.approve(); assert.equal(calls, 1); assert.equal(f.state.decisions[0]?.status, 'accepted'); assert.equal(f.state.view?.review.run_id, 'run')
 await f.control.recover(); assert.deepEqual(keys, ['stable-approval-key', 'stable-approval-key']); assert.equal(f.state.approvalUncertain, false)
})
test('double-click cannot approve twice; scope change drops late approval response', async () => {
 const f = setup(); f.client.get = async () => view(1, 'accepted'); await f.control.load('run'); f.control.confirm(true)
 let finish!: (v: CareerApprovedComposition) => void, calls = 0; f.client.approve = () => { calls++; return new Promise(r => { finish = r }) }
 const pending = f.control.approve(); await f.control.approve(); assert.equal(calls, 1); f.invalidate(); finish(approved()); await pending; assert.equal(f.state.view, null); assert.equal(f.state.approved, null)
})
test('wrong approval content becomes uncertain instead of accepted', async () => {
 const f = setup(); f.client.get = async () => view(1, 'accepted'); f.client.approve = async () => ({ ...approved(), block_order: ['invented'] }); await f.control.load('run'); f.control.confirm(true); await f.control.approve(); assert.equal(f.state.approved, null); assert.equal(f.state.approvalUncertain, true)
})
test('review API uses existing routes, strips extra decision fields, and sends explicit confirmation with stable key', async t => {
 const f = fixture(t), calls: any[] = [], response = { success: true, data: view() }
 const api = f.evaluate(readFileSync(new URL('../../api/careerProposal.ts', import.meta.url), 'utf8'), { '@/utils/request': { get: async (...a: any[]) => { calls.push(['GET', ...a]); return response }, put: async (...a: any[]) => { calls.push(['PUT', ...a]); return response }, post: async (...a: any[]) => { calls.push(['POST', ...a]); return { success: true, data: approved() } } }, './career': { careerRequestConfig: () => ({ guarded: true }), careerScoped: async (_s: unknown, fn: () => unknown) => fn() } })
 const client = api.careerProposalClient({}); await client.get('a/b'); await client.get('a/b', 2); await client.save('a/b', 0, [{ block_id: 'block1', status: 'accepted', owner: 'must not send' }]); await client.approve('a/b', 1, 'key')
 assert.equal(calls[0][1], '/api/v1/career/composition-generations/a%2Fb/review'); assert.equal(calls[1][1].endsWith('?revision=2'), true)
 assert.equal(JSON.stringify(calls[2][2]), JSON.stringify({ expected_review_revision: 0, decisions: [{ block_id: 'block1', status: 'accepted' }] })); assert.equal(JSON.stringify(calls[3][2]), JSON.stringify({ review_revision: 1, explicit_confirm: true, idempotency_key: 'key' }))
})
test('component compiles, compares actual full-block content, and never renders HTML', () => {
 const s = readFileSync(new URL('./CareerProposalReview.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(s); assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'proposal' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerProposalReview.vue', id: 'proposal' }).errors, [])
 assert.doesNotMatch(s, /v-html|localStorage|sessionStorage/); assert.match(s, /不是完整简历/); assert.match(s, /接受单个块可能没有实际移动/); assert.match(s, /member.value/)
})
test('mounted review loads real client fixture, clears confirmation after edits and clears private state on scope change', async t => {
 const f = fixture(t); let valid = true
 const client: CareerProposalClient = { get: async () => view(1, 'accepted'), save: async (_id, revision, decisions) => ({ ...view(revision + 1, decisions[0]!.status), review: { ...view(revision + 1).review, decisions } }), approve: async (_id, revision) => approved(revision) }
 const { vm } = f.component(new URL('./CareerProposalReview.vue', import.meta.url), { '../../api/careerProposal': { careerProposalClient: () => client }, './proposalReview': { createProposalReview, initialProposalState } }, { runId: 'run', scopeKey: 'one', scope: { ensureCurrent: () => valid } })
 await new Promise<void>(resolve => setImmediate(resolve)); assert.equal(vm.state.view.review.revision, 1)
 vm.confirm({ target: { checked: true } }); assert.equal(vm.state.confirmed, true); vm.change('block1', { target: { value: 'rejected' } }); assert.equal(vm.state.confirmed, false); assert.equal(vm.state.dirty, true)
 valid = false; vm.$.props.scopeKey = 'other'; assert.equal(vm.state.view, null); assert.equal(vm.state.decisions.length, 0)
})

test('known review access loss erases cached source text without requiring a visible scope change',async()=>{
 for(const status of [401,403,404]){const f=setup();await f.control.load('run');f.control.decide('block1','accepted');f.client.save=async()=>{throw{status}};await f.control.save();assert.equal(f.state.view,null);assert.equal(f.state.decisions.length,0);assert.equal(f.state.confirmed,false)}
})

test('legacy proposal save and approval snapshot real reactive review DTOs',async()=>{
 const native=globalThis.structuredClone,state=reactive(initialProposalState()),scope:CareerScopeGuard={ensureCurrent:()=>true,assertCurrent(){},assertRequest(){},observeStorage(){},invalidate(){},dispose(){}}
 const client:CareerProposalClient={get:async()=>reactive(view()),save:async(_id,rev,decisions)=>reactive({...view(rev+1,decisions[0]!.status),review:{...view(rev+1).review,decisions}}),approve:async()=>reactive(approved())},control=createProposalReview(state,client,scope,()=> 'reactive-sort-approval')
 assert.throws(()=>native(reactive(view())),{name:'DataCloneError'});await control.load('run');control.decide('block1','accepted');await control.save();control.confirm(true);await control.approve();assert.equal(state.approved?.id,'approved');assert.equal(globalThis.structuredClone,native)
})
