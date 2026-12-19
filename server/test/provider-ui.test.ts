import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import ts from 'typescript'
import type { Preferences, Provider, ProviderDefinition, Settings } from '../../shared/contracts.js'
import * as providerUi from '../../web/src/lib/providerUi.js'
import * as endpoints from '../../shared/provider-endpoints.js'

class ApiError extends Error { constructor(readonly code: string, readonly status: number, message: string) { super(message) } }
type LeaveGuard = (to: { name: string; fullPath: string }) => boolean
interface Controls {
  keyInput: string
  definition: ProviderDefinition; needsKey: boolean; canSave: boolean; urlValid: boolean
  settings: Settings; draft: Preferences; defaultModelMissing: boolean; draftModelMissing: boolean
  savePreferences(): Promise<void>
  editorSaved(provider: Provider, reconciled: boolean): void
  templates: Provider[]
  chooseTemplate(provider: Provider): void
  urlGuidance: ReturnType<typeof providerUi.connectionUrlGuidance>
}
async function mount(filename: string, props: Record<string, unknown>, api: (path: string, init?: RequestInit) => Promise<unknown>) {
  const { descriptor } = parse(readFileSync(new URL(filename, import.meta.url), 'utf8'), { filename })
  const source = compileScript(descriptor, { id: 'provider-ui-regression' }).content.replace('__expose();', '').replace('return __returned__', '__expose(__returned__); return __returned__')
  let leave!: LeaveGuard
  const dependencies: Record<string, unknown> = { vue, '../lib/providerUi': providerUi, '../../../shared/provider-endpoints': endpoints, '../lib/api': { api, ApiError }, 'vue-router': { useRouter: () => ({ push: async () => {} }), onBeforeRouteLeave(guard: LeaveGuard) { leave = guard } } }
  const exports: { default?: vue.Component & { render?: () => null } } = {}
  runInNewContext(ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2023 } }).outputText, {
    exports, console, AbortController, URL, crypto: { randomUUID }, document: { activeElement: null }, window: new EventTarget(),
    require(name: string) { if (name in dependencies) return dependencies[name]; if (name.endsWith('.vue')) return { default: {} }; throw new Error(`Unexpected component dependency: ${name}`) },
  })
  assert.ok(exports.default)
  exports.default.render = () => null
  const renderer = vue.createRenderer<object, object>({ createElement: () => ({}), createText: () => ({}), createComment: () => ({}), insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null })
  const app = renderer.createApp(exports.default, props)
  // compileScript setup bindings are intentionally exposed to this non-DOM control fixture.
  const vm = app.mount({}) as vue.ComponentPublicInstance & Controls
  await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick()
  return { vm, leave, close: () => app.unmount() }
}
const provider = (): Provider => ({ id: 'custom-84f7cc5c-d2bf-40b9-b652-7b909576f668', name: '合成测试连接', api: 'openai-completions', baseUrl: 'https://relay.example.com/v1', custom: true, configured: true, enabled: true, revision: 1, updatedAt: null, models: [{ id: 'model-a', name: 'Model A' }, { id: 'model-b', name: 'Model B' }] })
const settings = (): Settings => ({ providers: [provider()], preferences: { providerId: provider().id, modelId: 'model-a', allowAi: true, dailyLimit: 20, revision: 1 }, usage: { requests: 4, remaining: 16 } })

test('API key drafts guard ordinary navigation but are cleared on logout or session expiry', async t => {
  const f = await mount('../../web/src/pages/ApiKeysPage.vue', {}, async () => settings()); t.after(f.close)
  f.vm.keyInput = 'synthetic-draft'
  assert.equal(f.leave({ name: 'home', fullPath: '/' }), false)
  assert.equal(f.leave({ name: 'auth', fullPath: '/login' }), true)
  assert.equal(f.vm.keyInput, '')
})

test('the GLM template fills the general API address, protocol and model in one selection', async t => {
  const f = await mount('../../web/src/components/ProviderEditor.vue', { presets: [] }, async () => { throw new Error('No request expected') }); t.after(f.close)
  const glm = f.vm.templates.find(template => template.id === 'zhipu-api-template')
  assert.ok(glm)
  f.vm.chooseTemplate(glm)
  assert.equal(f.vm.definition.baseUrl, 'https://open.bigmodel.cn/api/paas/v4')
  assert.equal(f.vm.definition.api, 'openai-completions')
  assert.equal(f.vm.definition.models[0]?.id, 'glm-5.3-flash')
  assert.equal(f.vm.canSave, true)
  assert.match(f.vm.urlGuidance?.message ?? '', /独立的 API 额度/)
  assert.equal(f.vm.urlGuidance?.suggestedBaseUrl, undefined)
  f.vm.definition.baseUrl = 'https://open.bigmodel.cn/'
  assert.match(f.vm.urlGuidance?.message ?? '', /根地址/)
  assert.equal(f.vm.urlGuidance?.suggestedBaseUrl, 'https://open.bigmodel.cn/api/paas/v4')
})

test('GLM guidance explains Coding Plan endpoints and incorrect protocols without changing another provider', () => {
  for (const path of ['/api/coding/paas/v4', '/api/anthropic', '/api/v1']) {
    const guidance = providerUi.connectionUrlGuidance(`https://open.bigmodel.cn${path}`, 'openai-completions')
    assert.match(guidance?.message ?? '', /Coding Plan.*编码工具/)
    assert.equal(guidance?.suggestedBaseUrl, 'https://open.bigmodel.cn/api/paas/v4')
  }
  const anthropic = providerUi.connectionUrlGuidance('https://open.bigmodel.cn/api/anthropic', 'anthropic-messages')
  assert.match(anthropic?.message ?? '', /Coding Plan/)
  assert.equal(anthropic?.suggestedBaseUrl, undefined)
  assert.match(providerUi.connectionUrlGuidance('https://open.bigmodel.cn/api/paas/v4', 'openai-responses')?.message ?? '', /Chat Completions/)
  assert.equal(providerUi.connectionUrlGuidance('https://other.example.com/api/coding/paas/v4', 'openai-completions'), null)
})

test('editing only URL spelling or a trailing slash does not require re-entering a saved Key', async t => {
  const f = await mount('../../web/src/components/ProviderEditor.vue', { initial: provider(), presets: [] }, async () => { throw new Error('No request expected') }); t.after(f.close)
  f.vm.definition.baseUrl = 'https://RELAY.example.com/v1/'
  assert.equal(f.vm.needsKey, false)
  assert.equal(f.vm.canSave, true)
  f.vm.definition.baseUrl = 'https://different.example.com/v1'
  assert.equal(f.vm.needsKey, true)
  assert.equal(f.vm.canSave, false)
})

test('ambiguous backslashes are rejected before the displayed endpoint can differ from the saved URL', async t => {
  const f = await mount('../../web/src/components/ProviderEditor.vue', { seed: provider(), presets: [] }, async () => { throw new Error('No request expected') }); t.after(f.close)
  f.vm.definition.baseUrl = 'https://relay.example.com\\v1'
  assert.equal(f.vm.urlValid, false)
  assert.equal(f.vm.canSave, false)
})

test('saving a different daily request limit immediately recomputes remaining requests', async t => {
  const f = await mount('../../web/src/pages/ApiKeysPage.vue', {}, async (path, init) => init?.method === 'PUT' ? { ...JSON.parse(String(init.body)), revision: 2 } : settings()); t.after(f.close)
  f.vm.draft.dailyLimit = 6
  await f.vm.savePreferences()
  assert.equal(f.vm.settings.preferences.dailyLimit, 6)
  assert.equal(f.vm.settings.usage.requests, 4)
  assert.equal(f.vm.settings.usage.remaining, 2)
})

test('removing the saved default model does not silently change it and exposes an explicit reselection state', async t => {
  const f = await mount('../../web/src/pages/ApiKeysPage.vue', {}, async () => settings()); t.after(f.close)
  f.vm.editorSaved({ ...provider(), revision: 2, models: [{ id: 'model-b', name: 'Model B' }] }, false)
  assert.equal(f.vm.settings.preferences.modelId, 'model-a')
  assert.equal(f.vm.defaultModelMissing, true)
  assert.equal(f.vm.draftModelMissing, true)
})
