import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { createCareerScopeGuard } from './scope'
import { validDashboard, validCapabilities, validExtraction, validGeneration, capabilityReason, statusReadError } from './status'
const success = <T>(data: T) => ({ success: true, data })
const dashboard = { profile_exists: true, goal_count: 2, active_goal_count: 1, resume_count: 3, application_count: 4, completed_interview_count: 5, learning_checkin_count: 6 }
const capabilities = { api_version: 'v0.6', stage: 'prototype', native_context: true, openviking_context: false, modules: [{ id: 'profile', route: '/career/profile', status: 'foundation', reason: 'declaration' }] }
const extraction = { configured: true, ready: true, parser_version: 'native-test', timeout_seconds: 60, max_attempts: 3, max_active_runs: 1, reason: null }
const disabled = { available: false, reason: 'disabled', models: [] }
const available = { available: true, reason: '', models: [{ id: 'test-model', provider: 'synthetic', model_name: 'fixture', destination: 'https://example.invalid' }] }
function deferred<T>() { let resolve!: (v: T) => void; let reject!: (v: unknown) => void; const promise = new Promise<T>((a, b) => { resolve = a; reject = b }); return { promise, resolve, reject } }
function scoped(t: Parameters<typeof fixture>[0]) {
  const token = `test.${Buffer.from(JSON.stringify({ user_id: 'test-user', tenant_id: 1, type: 'access' })).toString('base64url')}.test`
  const values = new Map([['weknora_user', JSON.stringify({ id: 'test-user', tenant_id: 1 })], ['weknora_tenant', '{"id":1}'], ['weknora_token', token]])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const f = fixture(t, storage), auth = vue.reactive({ currentUserId: 'test-user', effectiveTenantId: 1, token })
  const scopeComposable = f.evaluate(readFileSync(new URL('./useCareerScope.ts', import.meta.url), 'utf8'), { vue, '@/stores/auth': { useAuthStore: () => auth }, './scope': { createCareerScopeGuard } })
  return { ...f, storage, auth, scopeComposable }
}
function setup(t: Parameters<typeof fixture>[0], overrides: Record<string, (...args: any[]) => any> = {}) {
  const f = scoped(t), calls: string[] = [], signals: AbortSignal[] = []
  function method(name: string, value: unknown) { return async (...args: any[]) => { calls.push(name); signals.push(args[1]); return overrides[name] ? overrides[name]!(...args) : success(value) } }
  const c = f.component(new URL('./CareerSettings.vue', import.meta.url), {
    './useCareerScope': f.scopeComposable,
    '@/api/career': { getCareerCapabilities: method('modules', capabilities), getCareerExtractionCapabilities: method('extraction', extraction) },
    '@/api/careerGeneration': { getCareerGenerationCapabilities: method('composition', disabled) },
    '@/api/careerInterviewGeneration': { interviewGenerationCapabilities: method('interview', available) },
    '@/api/careerResearch': { careerResearchClient: (scope: unknown) => ({ capabilities: (signal: AbortSignal) => method('research', { ...disabled, max_steps: 8 })(scope, signal) }) },
  })
  return { ...f, ...c, calls, signals }
}
test('dashboard validates counts without treating absent, unsafe or negative values as zero', () => {
  assert.equal(validDashboard(dashboard), true)
  for (const key of ['resume_count', 'application_count', 'completed_interview_count', 'learning_checkin_count']) {
    assert.equal(validDashboard({ ...dashboard, [key]: null }), true)
    for (const value of [undefined, -1, 0.2, Infinity, Number.MAX_SAFE_INTEGER + 1, '3']) assert.equal(validDashboard({ ...dashboard, [key]: value }), false)
  }
  assert.equal(validDashboard({ ...dashboard, active_goal_count: 3 }), false)
})
test('capability validation accepts explicit disabled and empty declarations, rejects malformed readiness and duplicates', () => {
  assert.equal(validCapabilities(capabilities), true); assert.equal(validCapabilities({ ...capabilities, modules: [] }), true)
  assert.equal(validCapabilities({ ...capabilities, modules: [...capabilities.modules, ...capabilities.modules] }), false)
  assert.equal(validCapabilities({ ...capabilities, modules: [{ ...capabilities.modules[0], route: 'https://example.invalid' }] }), false)
  assert.equal(validExtraction(extraction), true); assert.equal(validExtraction({ ...extraction, configured: false }), false)
  assert.equal(validGeneration(disabled), true); assert.equal(validGeneration(available), true)
  assert.equal(validGeneration({ ...available, models: [] }), false)
  assert.equal(validGeneration({ ...available, models: [...available.models, ...available.models] }), false)
  assert.equal(validGeneration({ ...available, available: 'true' }), false)
  assert.equal(capabilityReason('private raw reason').includes('private'), false)
  assert.match(capabilityReason('invalid_configuration'), /配置无效/)
  assert.match(capabilityReason('dispatcher_unavailable'), /派发器不可用/)
  assert.match(capabilityReason('memory_context_unavailable'), /记忆上下文依赖不可用/)
  assert.equal(statusReadError({ message: 'secret' }).includes('secret'), false)
})
test('settings reads independent deployment capabilities and distinguishes disabled, available and declared native context', async t => {
  const f = setup(t); await flush()
  assert.deepEqual(f.calls.sort(), ['composition', 'extraction', 'interview', 'modules', 'research'])
  assert.equal(f.vm.loading, false); assert.equal(f.vm.composition.available, false); assert.equal(f.vm.composition.models.length, 0)
  assert.equal(f.vm.interview.models[0].destination, 'https://example.invalid'); assert.equal(f.vm.extraction.ready, true)
  assert.equal(f.vm.capabilities.native_context, true); assert.ok(Object.values(f.vm.errors).every(value => value === ''))
})
test('research capability transitions distinguish missing retrieval and a usable model', async t => {
  const pending = { ...available, available: false, reason: 'retrieval_unavailable', max_steps: 8 }
  let result = pending
  const f = setup(t, { research: async () => success(result) })
  await flush()
  assert.equal(f.vm.research.available, false)
  assert.equal(f.vm.modelPanels.find((entry: { id: string }) => entry.id === 'research').route, '/career/knowledge')
  assert.match(capabilityReason(pending.reason), /私有检索/)
  result = { ...pending, available: true, reason: 'ready' }
  await f.vm.refresh()
  assert.equal(f.vm.research.available, true)
  assert.equal(f.vm.research.models[0].id, 'test-model')
  assert.equal(f.vm.composition.available, false)
})
test('partial failures leave successful panels usable, retry clears all previous data while pending', async t => {
  let fail = true
  const f = setup(t, { extraction: async () => { if (fail) throw { status: 503, message: 'private' }; return success(extraction) } }); await flush()
  assert.equal(f.vm.extraction, null); assert.match(f.vm.errors.extraction, /服务/); assert.equal(f.vm.errors.modules, ''); assert.notEqual(f.vm.interview, null)
  fail = false; const refresh = f.vm.refresh(); assert.equal(f.vm.interview, null); assert.equal(f.vm.loading, true)
  await refresh; assert.equal(f.vm.errors.extraction, ''); assert.equal(f.vm.extraction.ready, true)
})
test('unsuccessful envelopes and malformed data are errors, never empty-success capabilities', async t => {
  const f = setup(t, { modules: async () => ({ success: false, data: capabilities }), extraction: async () => success({}), composition: async () => success({ ...available, models: [] }) }); await flush()
  assert.equal(f.vm.capabilities, null); assert.equal(f.vm.extraction, null); assert.equal(f.vm.composition, null)
  for (const name of ['modules', 'extraction', 'composition']) assert.match(f.vm.errors[name], /服务/)
  assert.equal(f.vm.interview.available, true)
})
test('new refresh aborts older reads and old successes cannot overwrite latest disabled status', async t => {
  const old = deferred<any>(); let n = 0
  const f = setup(t, { interview: () => ++n === 1 ? old.promise : success(disabled) }); await flush()
  assert.equal(f.vm.pending.interview, true); await f.vm.refresh()
  assert.equal(f.signals[0]!.aborted, true); old.resolve(success(available)); await flush()
  assert.equal(f.vm.interview.available, false); assert.equal(f.vm.interview.models.length, 0)
})
test('older failed read cannot replace a newer success with an error', async t => {
  const old = deferred<any>(); let n = 0
  const f = setup(t, { extraction: () => ++n === 1 ? old.promise : success(extraction) }); await flush(); await f.vm.refresh()
  old.reject({ status: 503 }); await flush(); assert.equal(f.vm.extraction.ready, true); assert.equal(f.vm.errors.extraction, '')
})
test('scope transition erases model destinations and blocks late reads even after switching back', async t => {
  const pending = deferred<any>(); let n = 0
  const f = setup(t, { composition: () => ++n === 1 ? success(available) : pending.promise }); await flush()
  assert.equal(f.vm.composition.models.length, 1); const refreshing = f.vm.refresh()
  f.storage.setItem('weknora_selected_tenant_id', '2'); f.window.dispatchEvent(new Event('focus'))
  assert.equal(f.vm.scopeChanged, true); assert.equal(f.vm.composition, null); assert.equal(f.vm.interview, null); assert.equal(f.vm.loading, false)
  f.storage.removeItem('weknora_selected_tenant_id'); pending.resolve(success(available)); await refreshing; await f.vm.refresh()
  assert.equal(f.calls.length, 10); assert.equal(f.vm.composition, null)
})
test('unmount aborts all reads and suppresses late values and errors', async t => {
  const pending = deferred<any>(); const f = setup(t, { interview: () => pending.promise }); await flush(); f.close()
  assert.ok(f.signals.every(signal => signal.aborted)); pending.resolve(success(available)); await flush()
  assert.equal(f.vm.interview, null); assert.equal(f.vm.capabilities, null); assert.equal(f.vm.loading, false)
})
test('dashboard exposes all six real metrics, zero and unavailable remain distinct, malformed response clears counts', async t => {
  const f = scoped(t); let value: unknown = dashboard
  const c = f.component(new URL('./CareerDashboard.vue', import.meta.url), { './useCareerScope': f.scopeComposable, '@/api/career': { getCareerDashboard: async () => success(value) } }); await flush()
  assert.equal(c.vm.metrics.length, 6); assert.equal(c.vm.metrics[4].value, '5'); assert.equal(c.vm.metrics[5].value, '6')
  value = { ...dashboard, application_count: 0, completed_interview_count: null }; await c.vm.load()
  assert.equal(c.vm.metrics[3].value, '0'); assert.equal(c.vm.metrics[4].value, '待接入')
  value = { ...dashboard, application_count: -1 }; await c.vm.load(); assert.equal(c.vm.data, null); assert.equal(c.vm.metrics.length, 0); assert.match(c.vm.error, /服务/)
})
test('dashboard latest refresh wins and unmount aborts the active read', async t => {
  const f = scoped(t), old = deferred<any>(); let n = 0, signal: AbortSignal | undefined
  const c = f.component(new URL('./CareerDashboard.vue', import.meta.url), { './useCareerScope': f.scopeComposable, '@/api/career': { getCareerDashboard: (_scope: unknown, value: AbortSignal) => { signal = value; return ++n === 1 ? old.promise : success({ ...dashboard, application_count: 0 }) } } })
  await c.vm.load(); old.resolve(success(dashboard)); await flush(); assert.equal(c.vm.metrics[3].value, '0')
  c.close(); assert.equal(signal!.aborted, true)
})
test('settings route separates personal editor from read-only deployment panels and never renders server HTML', () => {
  const router = readFileSync(new URL('../../router/career.ts', import.meta.url), 'utf8'), settings = readFileSync(new URL('./CareerSettings.vue', import.meta.url), 'utf8')
  assert.match(router, /page.id === 'settings'[\s\S]*CareerSettings.vue/)
  assert.match(settings, /部署能力面板只读/); assert.match(settings, /CareerPreferencesEditor/); assert.match(settings, /可能短时探测就绪/)
  assert.doesNotMatch(settings, /v-html|:href|generation-intents|approve_confirmed|API Key.*<input/)
})
