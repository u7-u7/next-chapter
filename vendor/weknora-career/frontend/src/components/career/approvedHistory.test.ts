import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fixture } from '../../test-utils/vueFixture'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { createApprovedHistory, initialApprovedHistory, type ApprovedHistoryClient } from './approvedHistory'
import type { CareerScopeGuard } from '../../views/career/scope'
import type { CareerApprovedComposition } from '../../types/careerProposal'
const row = (id = 'approved', composition_id = 'composition'): CareerApprovedComposition => ({ id, composition_id, run_id: 'run', review_revision: 1, boundary_revision: 2, basis: {} as any, block_order: ['human-block'], created_at: '' })
function setup() {
 let valid = true; const state = initialApprovedHistory(), offsets: number[] = [], reads: string[] = []
 const scope = { ensureCurrent: () => valid } as CareerScopeGuard
 const client: ApprovedHistoryClient = { list: async (_id, offset) => { offsets.push(offset); return { success: true, data: [row(offset ? 'older' : 'approved')], total: 21 } }, get: async id => { reads.push(id); return { success: true, data: row(id) } } }
 const control = createApprovedHistory(state, scope, client)
 return { state, client, control, offsets, reads, invalidate: () => { valid = false } }
}
test('real list pagination keeps server total and retrieves exact immutable selected ID', async () => {
 const f = setup(); await f.control.start('composition'); assert.equal(f.state.total, 21); assert.equal(f.state.rows.length, 1); await f.control.select('approved'); assert.equal(f.state.detail?.id, 'approved'); assert.equal(f.state.detailFresh, true)
 await f.control.list(20); assert.deepEqual(f.offsets, [0, 20]); assert.equal(f.state.offset, 20); assert.equal(f.state.detail, null); await f.control.select('older'); assert.deepEqual(f.reads, ['approved', 'older'])
})
test('list refresh failure preserves prior rows but marks them stale and disables cached export', async () => {
 const f = setup(); await f.control.start('composition'); await f.control.select('approved'); f.client.list = async () => { throw { status: 503, message: 'private' } }; await f.control.list(); assert.equal(f.state.rows[0]?.id, 'approved'); assert.equal(f.state.detail?.id, 'approved'); assert.equal(f.state.detailFresh, false); assert.ok(f.state.listError); assert.doesNotMatch(f.state.listError, /private/)
})
test('failed/new selection never presents an older detail as the selected version', async () => {
 const f = setup(); await f.control.start('composition'); await f.control.select('approved'); f.client.get = async () => { throw { status: 404 } }; await f.control.select('approved'); assert.equal(f.state.detail, null); assert.equal(f.state.detailFresh, false); assert.ok(f.state.detailError)
})
test('scope and composition changes abort and fence late private responses', async () => {
 const f = setup(); let finish!: (v: any) => void, signal!: AbortSignal; f.client.list = (_id, _offset, s) => { signal = s; return new Promise(r => { finish = r }) }; const pending = f.control.start('composition'); f.control.clear(); assert.equal(signal.aborted, true); finish({ success: true, data: [row()], total: 1 }); await pending; assert.equal(f.state.rows.length, 0)
 const g = setup(); await g.control.start('composition'); g.client.get = () => new Promise(r => { finish = r }); const detail = g.control.select('approved'); g.invalidate(); finish({ success: true, data: row() }); await detail; assert.equal(g.state.detail, null); assert.equal(g.state.rows.length, 0)
})
test('refresh cancels pending old selection so late detail cannot re-enable export', async () => {
 const f = setup(); await f.control.start('composition'); let finish!: (v: any) => void; f.client.get = () => new Promise(r => { finish = r }); const pending = f.control.select('approved'); await f.control.list(); finish({ success: true, data: row() }); await pending; assert.equal(f.state.detailFresh, false); assert.equal(f.state.detail, null)
})
test('invalid page or wrong composition/selected ID are rejected; offset bounds avoid requests', async () => {
 const f = setup(); f.client.list = async () => ({ success: true, data: [row('foreign', 'other')], total: 1 }); await f.control.start('composition'); assert.equal(f.state.rows.length, 0); assert.ok(f.state.listError)
 const g = setup(); await g.control.start('composition'); await g.control.list(-1); await g.control.list(10001); assert.equal(g.offsets.length, 1); g.client.get = async () => ({ success: true, data: row('wrong') }); await g.control.select('approved'); assert.equal(g.state.detail, null)
})
test('history API reads scoped list/detail routes without mutation or latest-version substitution', async t => {
 const f = fixture(t), calls: any[] = [], signal = new AbortController().signal
 const api = f.evaluate(readFileSync(new URL('../../api/careerProposal.ts', import.meta.url), 'utf8'), { '@/utils/request': { get: async (...args: any[]) => { calls.push(args); return { success: true, data: [] } } }, './career': { careerScoped: async (_scope: unknown, fn: () => unknown) => fn(), careerRequestConfig: (_scope: unknown, s: AbortSignal) => ({ signal: s, guarded: true }) } })
 await api.listCareerApprovedVersions({}, 'c/1', 20, signal); await api.getCareerApprovedVersion({}, 'a/1', signal); assert.equal(calls[0][0], '/api/v1/career/resume-compositions/c%2F1/approved-versions?limit=20&offset=20'); assert.equal(calls[1][0], '/api/v1/career/approved-versions/a%2F1'); assert.equal(calls[1][1].signal, signal)
})
test('mounted history reloads current composition only and clears on unmount', async t => {
 const f = fixture(t), ids: string[] = []
 const { vm, close } = f.component(new URL('./CareerApprovedHistory.vue', import.meta.url), { '../../api/careerProposal': { listCareerApprovedVersions: async (_scope: unknown, id: string) => { ids.push(id); return { success: true, data: [row('approved', id)], total: 1 } }, getCareerApprovedVersion: async () => ({ success: true, data: row() }) }, '../../views/career/documents': { documentTime: (v: string) => v }, './approvedHistory': { createApprovedHistory, initialApprovedHistory } }, { compositionId: 'composition', scopeKey: 'one', scope: { ensureCurrent: () => true } })
 await new Promise<void>(resolve => setImmediate(resolve)); assert.equal(vm.state.rows.length, 1); vm.$.props.compositionId = 'other'; assert.equal(vm.state.rows.length, 0); await new Promise<void>(resolve => setImmediate(resolve)); assert.deepEqual(ids, ['composition', 'other']); close(); assert.equal(vm.state.rows.length, 0)
})
test('history UI distinguishes metadata from text and first-page results from total', () => {
 const source = readFileSync(new URL('./CareerApprovedHistory.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(source); assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'history' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerApprovedHistory.vue', id: 'history' }).errors, [])
 assert.match(source, /元数据预览/); assert.match(source, /不是正文预览/); assert.match(source, /state.total/); assert.match(source, /state.detailFresh && !state.loading/); assert.doesNotMatch(source, /v-html|localStorage|sessionStorage/)
})
test('a successful refresh that no longer lists the selected version removes obsolete detail', async () => {
 const f = setup(); await f.control.start('composition'); await f.control.select('approved'); f.client.list = async () => ({ success: true, data: [], total: 0 }); await f.control.list(); assert.equal(f.state.selectedId, ''); assert.equal(f.state.detail, null); assert.equal(f.state.detailFresh, false)
})
test('confirmed access loss on list or detail erases all cached approved metadata without a visible scope change', async () => {
 for (const status of [401, 403, 404]) for (const operation of ['list', 'detail']) {
  const f = setup(); await f.control.start('composition'); await f.control.select('approved')
  if (operation === 'list') { f.client.list = async () => { throw { status } }; await f.control.list() }
  else { f.client.get = async () => { throw { status } }; await f.control.select('approved') }
  assert.equal(f.state.rows.length, 0); assert.equal(f.state.total, 0); assert.equal(f.state.selectedId, ''); assert.equal(f.state.detail, null); assert.equal(f.state.detailFresh, false); assert.equal(f.state.loading, false); assert.equal(f.state.detailLoading, false)
 }
})
test('unknown failures retain only disabled metadata; selection remains blocked until explicit successful list refresh', async () => {
 const f = setup(); await f.control.start('composition'); await f.control.select('approved'); const reads = f.reads.length
 f.client.list = async () => { throw Error('network unknown') }; await f.control.list(); await f.control.select('approved'); assert.equal(f.reads.length, reads); assert.equal(f.state.rows.length, 1); assert.equal(f.state.detailFresh, false)
 f.client.list = async () => ({ success: true, data: [row()], total: 1 }); await f.control.list(); assert.equal(f.reads.length, reads); await f.control.select('approved'); assert.equal(f.reads.length, reads + 1); assert.equal(f.state.detailFresh, true)
})

test('list and detail access denials notify the page only after approved metadata has been erased', async () => {
 for (const status of [401, 403, 404, 503]) for (const operation of ['list', 'detail']) {
  const f = setup(), denied: number[] = []
  const control = createApprovedHistory(f.state, { ensureCurrent: () => true } as CareerScopeGuard, f.client, value => {
   assert.equal(f.state.detail, null); assert.equal(f.state.rows.length, 0); denied.push(value)
  })
  await control.start('composition'); await control.select('approved')
  if (operation === 'list') { f.client.list = async () => { throw { status } }; await control.list() }
  else { f.client.get = async () => { throw { status } }; await control.select('approved') }
  assert.deepEqual(denied, status === 503 ? [] : [status])
 }
})
