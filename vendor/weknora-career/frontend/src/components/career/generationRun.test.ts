import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { fixture } from '../../test-utils/vueFixture'
import { activeGenerationRun, createGenerationRunMonitor, initialGenerationRunState, opaqueRunID, type GenerationRunClient } from './generationRun'
import type { CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
const id = '00000000-0000-0000-0000-000000000001'
const run = (status: CareerGenerationRun['status'] = 'queued') => ({ id, status, composition_id: 'c1', boundary_revision: 2, delivery_may_have_occurred: status !== 'queued' } as CareerGenerationRun)
function setup() {
 let valid = true, gets = 0, cancels = 0
 const scope = { ensureCurrent: () => valid } as CareerScopeGuard
 const state = initialGenerationRunState()
 const client: GenerationRunClient = { get: async () => { gets++; return run() }, cancel: async () => { cancels++; return run('cancelled') } }
 const control = createGenerationRunMonitor(state, client, scope)
 return { state, client, control, invalidate: () => { valid = false }, gets: () => gets, cancels: () => cancels }
}
test('poll active runs only, stop on terminal, never dispatch model work', async () => {
 const f = setup(); await f.control.start(id); assert.equal(f.gets(), 1); await f.control.tick(); assert.equal(f.gets(), 2)
 f.client.get = async () => run('succeeded'); await f.control.tick(); assert.equal(f.state.run?.status, 'succeeded'); f.client.get = async () => { throw Error('must not poll terminal') }; await f.control.tick(); assert.equal(f.state.paused, false)
 assert.equal(activeGenerationRun(run('unknown')), false)
})
test('read errors pause automatic polling, explicit refresh can recover', async () => {
 const f = setup(); await f.control.start(id); let calls = 0; f.client.get = async () => { calls++; throw Error('secret') }
 await f.control.tick(); await f.control.tick(); assert.equal(calls, 1); assert.equal(f.state.paused, true); assert.doesNotMatch(f.state.message, /secret/)
 f.client.get = async () => run('running'); await f.control.read(); assert.equal(f.state.paused, false)
})
test('explicit cancellation deduplicates, unknown outcome requires read before another cancellation', async () => {
 const f = setup(); await f.control.start(id); let reject!: (e: Error) => void, cancels = 0
 f.client.cancel = () => { cancels++; return new Promise((_, r) => { reject = r }) }
 const pending = f.control.cancel(); await f.control.cancel(); assert.equal(cancels, 1); reject(Error('private')); await pending; await f.control.cancel(); await f.control.tick(); assert.equal(cancels, 1); assert.equal(f.state.cancelUncertain, true)
 f.client.get = async () => run('cancelled'); await f.control.read(); assert.equal(f.state.cancelUncertain, false); await f.control.cancel(); assert.equal(cancels, 1)
})
test('late reads and cancellations cannot cross account/run changes', async () => {
 const f = setup(); let finish!: (value: CareerGenerationRun) => void
 f.client.get = () => new Promise(r => { finish = r }); const read = f.control.start(id); f.invalidate(); finish(run()); await read; assert.equal(f.state.run, null)
 const g = setup(); await g.control.start(id); g.client.cancel = () => new Promise(r => { finish = r }); const cancel = g.control.cancel(); g.control.invalidate(); finish(run('cancelled')); await cancel; assert.equal(g.state.run, null)
})
test('opaque URL id validation; invalid/foreign response cannot become accepted state', async () => {
 for (const value of [null, [], 'javascript:x', '<script>', 'short']) assert.equal(opaqueRunID(value), '')
 const f = setup(); await f.control.start('bad'); assert.equal(f.gets(), 0); f.client.get = async () => ({ ...run(), id: 'foreign' }); await f.control.start(id); assert.equal(f.state.run, null); assert.equal(f.state.paused, true)
})
test('run API maps existing scoped read and explicit empty cancellation body', async t => {
 const f = fixture(t), calls: any[] = []
 const api = f.evaluate(readFileSync(new URL('../../api/careerGeneration.ts', import.meta.url), 'utf8'), {
  '@/utils/request': { get: async (...args: any[]) => { calls.push(['GET', ...args]); return { success: true, data: run() } }, post: async (...args: any[]) => { calls.push(['POST', ...args]); return { success: true, data: run('cancelled') } } },
  './career': { careerRequestConfig: () => ({ scoped: true }), careerScoped: async (_scope: unknown, fn: () => unknown) => fn() },
 })
 const client = api.careerGenerationRunClient({}); await client.get('a/b'); await client.cancel('a/b')
 assert.equal(calls[0][1], '/api/v1/career/composition-generations/a%2Fb'); assert.equal(calls[1][1], '/api/v1/career/composition-generations/a%2Fb/cancel'); assert.equal(JSON.stringify(calls[1][2]), '{}')
})
test('run UI compiles and includes explicit cancellation and safe text-only warnings', () => {
 const source = readFileSync(new URL('./CareerGenerationRun.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(source)
 assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'run' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerGenerationRun.vue', id: 'run' }).errors, [])
 assert.match(source, /window.confirm/); assert.match(source, /不能保证远端撤回或退费/); assert.doesNotMatch(source, /v-html|localStorage|sessionStorage/)
})
test('mounted monitor reads existing run, clears on scope invalidation, and asks before cancelling', async t => {
 const f = fixture(t); Object.assign(f.window, { confirm: () => false }); let cancels = 0, reads = 0, valid = true
 const { vm } = f.component(new URL('./CareerGenerationRun.vue', import.meta.url), {
  '../../api/careerGeneration': { careerGenerationRunClient: () => ({ get: async () => { reads++; return run() }, cancel: async () => { cancels++; return run('cancelled') } }) },
  './generationRun': { activeGenerationRun, createGenerationRunMonitor, initialGenerationRunState },
 }, { runId: id, scopeKey: 'one', scope: { ensureCurrent: () => valid } })
 await new Promise<void>(resolve => setImmediate(resolve)); assert.equal(reads, 1); assert.equal(vm.state.run.id, id); vm.cancel(); assert.equal(cancels, 0)
 valid = false; vm.$.props.scopeKey = 'other'; assert.equal(vm.state.run, null); assert.equal(reads, 1)
})
