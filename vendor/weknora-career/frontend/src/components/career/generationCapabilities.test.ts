import assert from 'node:assert/strict'
import test from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture'
import { usableGenerationCapabilities } from './generationCapabilities'
const ready = { available: true, reason: '', models: [{ id: 'model1', provider: 'provider', model_name: 'model', destination: 'https://example.invalid' }] }
function setup(t: Parameters<typeof fixture>[0], get = async () => ({ success: true, data: ready })) {
 const f = fixture(t); Object.assign(f.window, { AbortController }); let valid = true, calls = 0
 const scope = { ensureCurrent: () => valid }
 const mounted = f.component(new URL('./CareerGenerationPanel.vue', import.meta.url), {
  '../../api/careerGeneration': { getCareerGenerationCapabilities: async () => { calls++; return get() }, careerGenerationDisclosureClient: () => ({}) },
  './generationCapabilities': { usableGenerationCapabilities },
 }, { scope, scopeKey: 'one', sourceKey: 'source', compositionId: 'c', revision: 2, disabled: false })
 return { ...mounted, calls: () => calls, invalidate: () => { valid = false } }
}
test('capabilities deny disabled, missing, malformed and duplicate models', () => {
 assert.equal(usableGenerationCapabilities(ready), true)
 for(const value of [null, {}, { ...ready, available: false }, { ...ready, models: [] }, { ...ready, models: [...ready.models, ...ready.models] }, { ...ready, models: [{ ...ready.models[0], destination: '' }] }]) assert.equal(usableGenerationCapabilities(value), false)
})
test('mounted capabilities require explicit model selection, refresh clears prior selection', async t => {
 const f = setup(t); await flush(); assert.equal(f.vm.available, true); assert.equal(f.vm.modelId, ''); assert.equal(f.vm.selected, false)
 f.vm.modelId = 'model1'; assert.equal(f.vm.selected, true); await f.vm.refresh(); assert.equal(f.vm.modelId, ''); assert.equal(f.calls(), 2)
 f.vm.modelId = 'unknown'; assert.equal(f.vm.selected, false)
})
test('disabled backend or read errors never enable generation', async t => {
 const f = setup(t, async () => { throw Error('sensitive provider') }); await flush(); assert.equal(f.vm.available, false); assert.equal(f.vm.capabilities, null)
})
test('scope invalidation clears selection and ignores late capabilities; pending submission blocks refresh', async t => {
 let resolve!: (v: any) => void
 const f = setup(t, () => new Promise(r => { resolve = r })); f.vm.$.props.scopeKey = 'different'; resolve({ success: true, data: ready }); await flush(); assert.equal(f.vm.capabilities, null)
 f.vm.block(true); await f.vm.refresh(); assert.equal(f.calls(), 1)
 f.vm.block(false); f.invalidate(); await f.vm.refresh(); assert.equal(f.calls(), 1)
})
test('source revision change clears model selection without issuing a new intent', async t => {
 const f = setup(t); await flush(); f.vm.modelId = 'model1'; f.vm.$.props.sourceKey = 'new-revision'; assert.equal(f.vm.modelId, ''); assert.equal(f.calls(), 1)
})
