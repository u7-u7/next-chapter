import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { fixture } from '../../test-utils/vueFixture'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { createGenerationHistory, initialGenerationHistory, type GenerationHistoryClient } from './generationHistory'
import type { CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
const composition = '00000000-0000-0000-0000-000000000001', id = '00000000-0000-0000-0000-000000000002'
const row = (boundary_revision = 2) => ({ id, composition_id: composition, boundary_revision, status: 'unknown', delivery_may_have_occurred: true } as CareerGenerationRun)
function setup() {
 let valid = true; const state = initialGenerationHistory(), offsets: number[] = []
 const scope = { ensureCurrent: () => valid } as CareerScopeGuard
 const client: GenerationHistoryClient = { list: async (_id, offset) => { offsets.push(offset); return { success: true, data: [row()], total: 21 } } }
 return { state, client, offsets, control: createGenerationHistory(state, scope, client), invalidate: () => { valid = false } }
}
test('history restores exact opaque run references with paging, never issues or retries', async () => {
 const f = setup(); await f.control.start(composition); assert.equal(f.state.total, 21); assert.equal(f.state.rows[0]?.boundary_revision, 2); assert.equal(f.control.selectable(id), true); await f.control.list(20); assert.deepEqual(f.offsets, [0, 20]); assert.equal(f.state.offset, 20)
})
test('history errors preserve annotated old metadata but cannot select it as authority', async () => {
 const f = setup(); await f.control.start(composition); f.client.list = async () => { throw Error('private input') }; await f.control.list(); assert.equal(f.state.rows.length, 1); assert.ok(f.state.error); assert.equal(f.control.selectable(id), false); assert.doesNotMatch(f.state.error, /private input/)
})
test('composition/scope change aborts pending reads and clears private results', async () => {
 const f = setup(); let finish!: (r: any) => void, signal!: AbortSignal; f.client.list = (_id, _offset, s) => { signal = s; return new Promise(r => { finish = r }) }; const pending = f.control.start(composition); f.control.clear(); assert.equal(signal.aborted, true); finish({ success: true, data: [row()], total: 1 }); await pending; assert.equal(f.state.rows.length, 0)
 const g = setup(); await g.control.start(composition); g.invalidate(); assert.equal(g.control.selectable(id), false); assert.equal(g.state.rows.length, 0)
})
test('foreign/malformed rows and invalid pagination fail closed', async () => {
 for (const changed of [{ ...row(), composition_id: 'foreign' }, { ...row(), id: 'invalid' }, { ...row(), status: 'unrecognized' }]) { const f = setup(); f.client.list = async () => ({ success: true, data: [changed as CareerGenerationRun], total: 1 }); await f.control.start(composition); assert.equal(f.state.rows.length, 0); assert.ok(f.state.error) }
 const f = setup(); await f.control.start(composition); await f.control.list(10001); await f.control.list(-1); assert.equal(f.offsets.length, 1)
})
test('history API uses only scoped GET with encoded composition and AbortSignal', async t => {
 const f = fixture(t), calls: any[] = [], signal = new AbortController().signal
 const api = f.evaluate(readFileSync(new URL('../../api/careerGenerationHistory.ts', import.meta.url), 'utf8'), { '@/utils/request': { get: async (...args: any[]) => { calls.push(args); return { success: true, data: [], total: 0 } } }, './career': { careerScoped: async (_s: unknown, fn: () => unknown) => fn(), careerRequestConfig: (_s: unknown, signal: AbortSignal) => ({ signal, guarded: true }) } })
 await api.listCareerGenerationHistory({}, 'a/b', 20, signal); assert.equal(calls[0][0], '/api/v1/career/resume-compositions/a%2Fb/generations?limit=20&offset=20'); assert.equal(calls[0][1].signal, signal)
})
test('history UI labels older boundaries and never offers a retry action or payload storage', () => {
 const source = readFileSync(new URL('./CareerGenerationHistory.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(source); assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'run-history' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerGenerationHistory.vue', id: 'run-history' }).errors, [])
 assert.match(source, /run.boundary_revision !== currentBoundaryRevision/); assert.match(source, /查看此运行（不创建新运行）/); assert.match(source, /state.total/); assert.match(source, /后台仍按原授权处理/); assert.doesNotMatch(source, /v-html|localStorage|sessionStorage|parentRunId|\.issue\(|\.confirm\(/)
})
test('explicit revoked/deleted/unauthenticated history erases cached private metadata even if client scope is unchanged', async () => {
 for (const status of [401, 403, 404]) {
  const f = setup(); await f.control.start(composition); assert.equal(f.state.rows.length, 1)
  f.client.list = async () => { throw { status, message: 'private server error' } }; await f.control.list()
  assert.equal(f.state.rows.length, 0); assert.equal(f.state.total, 0); assert.equal(f.state.offset, 0); assert.equal(f.control.selectable(id), false); assert.doesNotMatch(f.state.error, /private server error/)
 }
})

test('legacy and rewrite history regions reference distinct operation-specific headings',()=>{const source=readFileSync(new URL('./CareerGenerationHistory.vue',import.meta.url),'utf8');assert.match(source,/:aria-labelledby="operation===/);assert.match(source,/:id="operation===/);assert.match(source,/rewrite-generation-history-title/);assert.match(source,/generation-history-title/)})
