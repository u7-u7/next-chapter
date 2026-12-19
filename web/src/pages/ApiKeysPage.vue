<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import type { Preferences, Provider, Settings } from '../../../shared/contracts'
import { api, ApiError } from '../lib/api'
import { providerApis, providerEndpoint } from '../../../shared/provider-endpoints'
import { connectionApi, customConnection } from '../lib/providerUi'
import ProviderEditor from '../components/ProviderEditor.vue'

interface PreferenceWrite { expectedRevision: number; providerId: string; modelId: string; allowAi: boolean; dailyLimit: number }
interface ConnectionTest { ok: boolean; modelId: string; message: string }

const router = useRouter()
const settings = ref<Settings | null>(null)
const draft = ref<Preferences | null>(null)
const freshPreferences = ref<Preferences | null>(null)
const preferenceIntent = ref<PreferenceWrite | null>(null)
const selected = ref('')
const keyInput = ref('')
const showKey = ref(false)
const loading = ref(false)
const busy = ref<'key' | 'delete' | 'preferences' | 'connection' | ''>('')
const testing = ref(false)
const keyUncertain = ref(false)
const keyConflict = ref(false)
const keyFresh = ref(false)
const preferenceUncertain = ref(false)
const preferenceConflict = ref(false)
const deletePending = ref(false)
const pendingSwitch = ref('')
const pendingLeave = ref('')
const loadError = ref('')
const keyError = ref('')
const preferenceError = ref('')
const feedback = ref('')
const testResult = ref<ConnectionTest | null>(null)
const testMetadataError = ref('')
const selectedTestModel = ref('')
const testBinding = ref<{ providerId: string; revision: number; modelId: string; endpoint: string } | null>(null)
const editor = ref<{ initial?: Provider; seed?: Provider } | null>(null)
const editorState = ref({ dirty: false, busy: false, uncertain: false })
const connectionToDelete = ref<Provider | null>(null)
const connectionDeleteUncertain = ref(false)
const connectionDeleteChecked = ref(false)
const connectionDeleteMissing = ref(false)
const connectionDeleteError = ref('')
const dialog = ref<HTMLElement | null>(null)
const keyField = ref<HTMLInputElement | null>(null)
let alive = true
let epoch = 0
let readGeneration = 0
let readController: AbortController | null = null
let writeController: AbortController | null = null
let testController: AbortController | null = null
let lastFocus: Element | null = null
let allowLeave = false

const provider = computed(() => settings.value?.providers.find(item => item.id === selected.value))
const preferenceProvider = computed(() => settings.value?.providers.find(item => item.id === draft.value?.providerId))
const configuredCount = computed(() => settings.value?.providers.filter(item => item.configured && item.enabled).length ?? 0)
const locked = computed(() => loading.value || !!busy.value || testing.value)
const keyValid = computed(() => keyInput.value.length > 0 && keyInput.value.length <= 4096 && /^[\x21-\x7e]+$/.test(keyInput.value))
const canSaveKey = computed(() => !!provider.value && keyValid.value && !locked.value && !keyUncertain.value && !keyConflict.value)
const canTest = computed(() => provider.value?.configured && provider.value.enabled && provider.value.models.some(model => model.id === selectedTestModel.value) && !locked.value && !keyInput.value && !keyUncertain.value && !keyConflict.value)
const preferencesDirty = computed(() => !!draft.value && !!settings.value && !samePreferences(draft.value, settings.value.preferences))
const modelValid = computed(() => !!draft.value && !!preferenceProvider.value?.models.some(model => model.id === draft.value?.modelId))
const canSavePreferences = computed(() => !!draft.value && preferencesDirty.value && modelValid.value && Number.isInteger(draft.value.dailyLimit) && draft.value.dailyLimit >= 0 && draft.value.dailyLimit <= 10000 && (!draft.value.allowAi || (preferenceProvider.value?.configured && preferenceProvider.value.enabled)) && !locked.value && !preferenceUncertain.value && !preferenceConflict.value && !freshPreferences.value)
const hasDraft = computed(() => !!keyInput.value || preferencesDirty.value || deletePending.value || keyUncertain.value || preferenceUncertain.value || editorState.value.dirty || editorState.value.uncertain || !!connectionToDelete.value)
const dialogOpen = computed(() => !!pendingSwitch.value || !!pendingLeave.value || !!connectionToDelete.value)
const testModel = computed(() => selectedTestModel.value)
const testStale = computed(() => !!testBinding.value && (provider.value?.id !== testBinding.value.providerId || provider.value.revision !== testBinding.value.revision))
const endpoint = computed(() => provider.value ? providerEndpoint(provider.value.baseUrl, connectionApi(provider.value), 'inference') : '')
const protocolName = computed(() => { const current = provider.value; return current ? providerApis.find(option => option.id === connectionApi(current))?.name : '' })
const officialTemplates = computed(() => settings.value?.providers.filter(item => !customConnection(item)) ?? [])
const defaultConnectionMissing = computed(() => !!settings.value && !settings.value.providers.some(item => item.id === settings.value?.preferences.providerId))
const draftConnectionMissing = computed(() => { const id = draft.value?.providerId; return !!id && !!settings.value && !settings.value.providers.some(item => item.id === id) })
const defaultModelMissing = computed(() => {
  const preferences = settings.value?.preferences, current = settings.value?.providers.find(item => item.id === preferences?.providerId)
  return !!current && !!preferences?.modelId && !current.models.some(model => model.id === preferences.modelId)
})
const defaultReady = computed(() => {
  const preferences = settings.value?.preferences
  return settings.value?.providers.some(p => p.id === preferences?.providerId && p.enabled && p.configured && p.models.some(m=>m.id === preferences.modelId))
})
const draftModelMissing = computed(() => { const id = draft.value?.modelId; return !!id && !!preferenceProvider.value && !preferenceProvider.value.models.some(model => model.id === id) })
watch(() => [provider.value?.id, provider.value?.revision, provider.value?.models.map(model => model.id).join('|')], () => {
  const current = provider.value, preferences = settings.value?.preferences
  if (current?.models.some(model => model.id === selectedTestModel.value)) return
  selectedTestModel.value = preferences && current?.id === preferences.providerId && current.models.some(model => model.id === preferences.modelId) ? preferences.modelId : current?.models[0]?.id ?? ''
}, { immediate: true })

function samePreferences(a: Pick<Preferences, 'providerId' | 'modelId' | 'allowAi' | 'dailyLimit'>, b: Pick<Preferences, 'providerId' | 'modelId' | 'allowAi' | 'dailyLimit'>) {
  return a.providerId === b.providerId && a.modelId === b.modelId && a.allowAi === b.allowAi && a.dailyLimit === b.dailyLimit
}
function errorMessage(cause: unknown, fallback: string) { return cause instanceof ApiError ? cause.message : fallback }
function applyPreferences(value: Preferences) {
  draft.value = { ...value }; freshPreferences.value = null; preferenceIntent.value = null
  preferenceUncertain.value = false; preferenceConflict.value = false; preferenceError.value = ''
}
function receiveSettings(value: Settings, reconcileKeyRead = true) {
  const wasDirty = preferencesDirty.value
  const previousProvider = provider.value
  const nextProvider = value.providers.find(item => item.id === selected.value)
  const providerChanged = !!previousProvider && !!nextProvider && previousProvider.revision !== nextProvider.revision
  const intent = preferenceIntent.value
  const confirmed = intent && value.preferences.revision >= intent.expectedRevision + 1 && samePreferences(value.preferences, intent)
  const preserveDraft = wasDirty || preferenceUncertain.value || preferenceConflict.value
  settings.value = value
  if (confirmed) { applyPreferences(value.preferences); feedback.value = '已核对，之前的模型偏好已经保存。' }
  else if (preserveDraft && draft.value && (draft.value.revision !== value.preferences.revision || preferenceUncertain.value || preferenceConflict.value)) freshPreferences.value = { ...value.preferences }
  else if (!preserveDraft) applyPreferences(value.preferences)
  if (!value.providers.some(item => item.id === selected.value)) selected.value = value.providers.find(item => item.id === 'deepseek')?.id ?? value.providers[0]?.id ?? ''
  if (providerChanged) {
    keyConflict.value = true; keyFresh.value = false
    keyError.value = keyInput.value ? '连接配置已在别处更新。未保存的 Key 草稿仍保留，请读取最新状态，核对后再继续。' : '连接配置已在别处更新。旧 Key 不会回显，请核对当前状态后再继续。'
  }
  if (reconcileKeyRead) keyFresh.value = keyUncertain.value || keyConflict.value
  if (connectionToDelete.value && reconcileKeyRead) {
    const current = value.providers.find(item => item.id === connectionToDelete.value?.id)
    connectionDeleteChecked.value = true; connectionDeleteMissing.value = !current
    if (current) connectionToDelete.value = current
  }
}
async function load() {
  if (busy.value || testing.value) return
  readController?.abort(); readController = new AbortController()
  const generation = ++readGeneration; loading.value = true; loadError.value = ''
  try {
    const value = await api<Settings>('/api/settings', { signal: readController.signal })
    if (alive && generation === readGeneration) { receiveSettings(value); testMetadataError.value = '' }
  } catch (cause) {
    if (alive && generation === readGeneration) loadError.value = errorMessage(cause, '暂时无法读取配置，请检查连接后重试。')
  } finally { if (alive && generation === readGeneration) loading.value = false }
}
async function selectProvider(id: string) {
  if (locked.value || keyUncertain.value || keyConflict.value || id === selected.value) return
  if (keyInput.value) { pendingSwitch.value = id; return }
  selected.value = id; showKey.value = false; deletePending.value = false; pendingSwitch.value = ''
  keyError.value = ''; feedback.value = ''; testResult.value = null; testMetadataError.value = ''
  await nextTick(); keyField.value?.focus()
}
function confirmSwitch() { const id = pendingSwitch.value; keyInput.value = ''; selectProvider(id) }
function updateProvider(value: Provider) {
  if (settings.value) settings.value = { ...settings.value, providers: settings.value.providers.map(item => item.id === value.id ? value : item) }
}
function acknowledgeKeyState() {
  if (!keyFresh.value || locked.value) return
  keyUncertain.value = false; keyConflict.value = false; keyFresh.value = false; keyError.value = ''
  feedback.value = keyInput.value ? '已按最新状态继续。保留的 Key 草稿尚未提交，请核对后再保存；旧 Key 不会回显。' : '已按最新状态继续。旧 Key 不会回显，替换时请重新输入。'
}
async function writeKey(remove = false) {
  if (!provider.value || locked.value || keyUncertain.value || keyConflict.value || (remove ? !deletePending.value : !canSaveKey.value)) return
  const id = provider.value.id, revision = provider.value.revision, cycle = epoch
  let body = JSON.stringify({ expectedRevision: revision, ...(!remove ? { apiKey: keyInput.value } : {}) })
  keyInput.value = ''; showKey.value = false; deletePending.value = false; keyError.value = ''; feedback.value = ''; testResult.value = null; testMetadataError.value = ''
  busy.value = remove ? 'delete' : 'key'; writeController = new AbortController()
  try {
    const value = await api<Provider>(`/api/settings/providers/${encodeURIComponent(id)}`, { method: remove ? 'DELETE' : 'PUT', body, signal: writeController.signal })
    if (!alive || cycle !== epoch) return
    if (value.id !== id || value.revision !== revision + 1 || value.configured === remove) throw new Error('Unconfirmed provider update')
    updateProvider(value)
    feedback.value = remove ? '个人 Key 已删除，这个服务商已停用，不会改用其他人的 Key。' : '个人 Key 已加密保存。保存没有调用模型，你可以主动测试连接。'
  } catch (cause) {
    if (!alive || cycle !== epoch) return
    const status = cause instanceof ApiError ? cause.status : 0
    keyConflict.value = status === 409
    keyUncertain.value = ![400, 401, 403, 404, 409, 422].includes(status)
    keyFresh.value = false
    keyError.value = keyConflict.value ? '配置已在别处更新，Key 输入已清空。请读取最新状态，再重新填写。' : keyUncertain.value ? '保存结果尚未确认，Key 输入已清空。请读取最新状态核对，不会自动重试。' : errorMessage(cause, '无法保存，请检查 Key 后重试。')
  } finally { body = ''; if (alive && cycle === epoch) busy.value = '' }
}
async function testConnection() {
  if (!canTest.value || !provider.value) return
  const id = provider.value.id, cycle = epoch, revision = provider.value.revision, modelId = selectedTestModel.value
  testBinding.value = { providerId: id, revision, modelId, endpoint: endpoint.value }
  testing.value = true; testResult.value = null; testMetadataError.value = ''; keyError.value = ''; testController = new AbortController()
  try {
    const result = await api<ConnectionTest>(`/api/settings/providers/${encodeURIComponent(id)}/test`, { method: 'POST', body: JSON.stringify({ modelId, expectedRevision: revision }), signal: testController.signal })
    if (alive && cycle === epoch && selected.value === id) testResult.value = result
  } catch (cause) {
    if (alive && cycle === epoch && selected.value === id) testResult.value = { ok: false, modelId: testModel.value ?? '', message: errorMessage(cause, '连接测试未完成，请稍后重试。') }
  } finally {
    if (alive && cycle === epoch && selected.value === id) await refreshTestMetadata(cycle)
    if (alive && cycle === epoch) testing.value = false
  }
}
function openEditor(kind: 'create' | 'edit' | 'copy') {
  if (locked.value || keyInput.value || keyUncertain.value || keyConflict.value) return
  if (kind === 'edit' && provider.value && customConnection(provider.value)) editor.value = { initial: provider.value }
  else if (kind === 'copy' && provider.value) editor.value = { seed: provider.value }
  else editor.value = {}
}
function closeEditor() { editor.value = null; editorState.value = { dirty: false, busy: false, uncertain: false } }
function editorSaved(value: Provider, reconciled: boolean) {
  if (settings.value) settings.value.providers = settings.value.providers.some(item => item.id === value.id) ? settings.value.providers.map(item => item.id === value.id ? value : item) : [...settings.value.providers, value]
  selected.value = value.id; keyInput.value = ''; testResult.value = null; testBinding.value = null; keyError.value = ''; keyUncertain.value = false; keyConflict.value = false
  feedback.value = reconciled ? '已按连接编号读取当前记录。Key 内容无法核实，可在这里重新填写替换；默认选择保持原样。' : '连接已保存，没有测试或自动设为默认。需要时可在下方单独选择默认连接。'
  closeEditor()
}
function cancelConnectionDelete() {
  if (busy.value) return
  if (connectionDeleteUncertain.value && !connectionDeleteChecked.value) { keyUncertain.value = true; keyFresh.value = false; keyError.value = '连接删除结果尚未确认，请读取最新状态核对。' }
  connectionToDelete.value = null; connectionDeleteError.value = ''; connectionDeleteUncertain.value = false
}
function confirmConnectionDeletion() {
  if (!provider.value || !customConnection(provider.value) || locked.value || keyInput.value || keyUncertain.value || keyConflict.value) return
  connectionToDelete.value = { ...provider.value }; connectionDeleteUncertain.value = false; connectionDeleteChecked.value = false; connectionDeleteMissing.value = false; connectionDeleteError.value = ''
}
async function deleteConnection() {
  const value = connectionToDelete.value
  if (!value || locked.value || (connectionDeleteUncertain.value && !connectionDeleteChecked.value)) return
  if (connectionDeleteChecked.value && connectionDeleteMissing.value) { connectionDeleteUncertain.value = false; cancelConnectionDelete(); feedback.value = '当前列表中已没有这条连接，默认选择不会自动切换。'; return }
  const cycle = epoch; busy.value = 'connection'; connectionDeleteError.value = ''; connectionDeleteChecked.value = false; writeController = new AbortController()
  try {
    await api<void>(`/api/settings/providers/${encodeURIComponent(value.id)}/config`, { method: 'DELETE', body: JSON.stringify({ expectedRevision: value.revision }), signal: writeController.signal })
    if (!alive || cycle !== epoch) return
    if (settings.value) settings.value.providers = settings.value.providers.filter(item => item.id !== value.id)
    if (selected.value === value.id) selected.value = settings.value?.providers[0]?.id ?? ''
    connectionToDelete.value = null; connectionDeleteUncertain.value = false
    feedback.value = '自定义连接已删除。默认选择保持原样；若它原本是默认连接，请在下方另行选择。'
  } catch (cause) {
    if (alive && cycle === epoch) { connectionDeleteUncertain.value = true; connectionDeleteError.value = `${errorMessage(cause, '删除结果尚未确认。')} 请读取最新列表核对，不会自动重试。` }
  } finally { if (alive && cycle === epoch) busy.value = '' }
}
async function refreshTestMetadata(cycle: number) {
  readController?.abort(); readController = new AbortController()
  const generation = ++readGeneration
  try {
    const value = await api<Settings>('/api/settings', { signal: readController.signal })
    if (alive && cycle === epoch && generation === readGeneration) receiveSettings(value, false)
  } catch {
    if (alive && cycle === epoch && generation === readGeneration) testMetadataError.value = '连接测试结果已保留，但最新用量读取失败。请刷新配置核对。'
  }
}
function changePreferenceProvider() {
  if (draft.value) draft.value.modelId = preferenceProvider.value?.models[0]?.id ?? ''
}
async function savePreferences() {
  if (!canSavePreferences.value || !draft.value) return
  const { providerId, modelId, allowAi, dailyLimit, revision } = draft.value
  const body: PreferenceWrite = { providerId, modelId, allowAi, dailyLimit, expectedRevision: revision }
  const cycle = epoch; preferenceIntent.value = body; busy.value = 'preferences'; preferenceError.value = ''; feedback.value = ''; writeController = new AbortController()
  try {
    const value = await api<Preferences>('/api/settings/preferences', { method: 'PUT', body: JSON.stringify(body), signal: writeController.signal })
    if (!alive || cycle !== epoch) return
    if (value.revision !== body.expectedRevision + 1 || !samePreferences(value, body)) throw new Error('Unconfirmed preference update')
    if (settings.value) settings.value = { ...settings.value, preferences: value, usage: { ...settings.value.usage, remaining: Math.max(0, value.dailyLimit - settings.value.usage.requests) } }
    applyPreferences(value); feedback.value = '默认模型与发送偏好已保存。每次发送资料前，仍由你确认。'
  } catch (cause) {
    if (!alive || cycle !== epoch) return
    const status = cause instanceof ApiError ? cause.status : 0
    preferenceConflict.value = status === 409; preferenceUncertain.value = ![400, 401, 403, 404, 409, 422].includes(status)
    if (!preferenceUncertain.value) preferenceIntent.value = null
    preferenceError.value = preferenceConflict.value ? '设置已在别处修改。请读取最新值，核对后再保存。' : preferenceUncertain.value ? '模型偏好的保存结果尚未确认，请读取服务器最新值核对。' : errorMessage(cause, '无法保存偏好，请检查模型和请求上限。')
  } finally { if (alive && cycle === epoch) busy.value = '' }
}
function useFreshPreferences(keepDraft = false) {
  if (!freshPreferences.value || locked.value) return
  const latest = freshPreferences.value
  if (settings.value) settings.value.preferences = { ...latest }
  if (keepDraft && draft.value) { draft.value.revision = latest.revision; freshPreferences.value = null; preferenceConflict.value = false; preferenceUncertain.value = false; preferenceIntent.value = null; preferenceError.value = '' }
  else applyPreferences(latest)
}
function discardPreferences() { if (settings.value && !locked.value && !preferenceUncertain.value) applyPreferences(settings.value.preferences) }
function clearSensitiveState() {
  epoch++; readGeneration++; readController?.abort(); writeController?.abort(); testController?.abort()
  keyInput.value = ''; showKey.value = false; deletePending.value = false; pendingSwitch.value = ''
  keyUncertain.value = false; keyConflict.value = false; preferenceUncertain.value = false
  draft.value = null; freshPreferences.value = null; preferenceIntent.value = null; busy.value = ''; testing.value = false
  closeEditor(); connectionToDelete.value = null
}
async function leaveWithoutDraft() {
  const destination = pendingLeave.value
  if (!destination) return
  allowLeave = true; clearSensitiveState(); pendingLeave.value = ''
  await router.push(destination)
}
function beforeUnload(event: BeforeUnloadEvent) { if (hasDraft.value || busy.value || testing.value || editorState.value.busy) { event.preventDefault(); event.returnValue = '' } }
function dialogKeys(event: KeyboardEvent) {
  if (!dialogOpen.value || !dialog.value) return
  if (event.key === 'Escape') { event.preventDefault(); if (pendingLeave.value) pendingLeave.value = ''; else if (pendingSwitch.value) pendingSwitch.value = ''; else cancelConnectionDelete(); return }
  if (event.key !== 'Tab') return
  const buttons = [...dialog.value.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')], first = buttons[0], last = buttons.at(-1)
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
}
watch(dialogOpen, async open => {
  if (open) { lastFocus = document.activeElement; await nextTick(); dialog.value?.querySelector<HTMLButtonElement>('button')?.focus() }
  else if (lastFocus && 'focus' in lastFocus && typeof lastFocus.focus === 'function') lastFocus.focus()
})
onBeforeRouteLeave(to => {
  if (to.name === 'auth') { clearSensitiveState(); return true }
  if (!allowLeave && (hasDraft.value || busy.value || testing.value || editorState.value.busy)) { pendingLeave.value = to.fullPath; return false }
  return true
})
onMounted(() => { load(); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { alive = false; clearSensitiveState(); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<template>
  <div class="keys-page" @keydown="dialogKeys">
    <div class="keys-page-content" :inert="dialogOpen || !!editor">
      <header class="keys-heading"><div><p class="keys-eyebrow">YOUR AI, YOUR CHOICE</p><h1>让 AI，按你的方式工作。</h1><p>连接自己的模型服务。一个 Key，接着写简历、练面试、准备下一步。</p></div><button class="keys-button secondary" type="button" :disabled="locked || !!keyInput" @click="load"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M20 8A8 8 0 1 0 21 14M20 3v5h-5" stroke-linecap="round" stroke-linejoin="round"/></svg>{{ loading ? '读取中…' : '刷新配置' }}</button></header>
      <nav v-if="settings" class="setup-steps" aria-label="模型设置进度">
        <a href="#keys-provider-title" :class="{done:configuredCount}">{{ configuredCount ? '✓' : '1' }}　保存个人 Key</a>
        <a href="#preferred-provider" :class="{done:defaultReady}">{{ defaultReady ? '✓' : '2' }}　选择默认模型</a>
        <a href="#ai-allow" :class="{done:settings.preferences.allowAi}">{{ settings.preferences.allowAi ? '✓' : '3' }}　确认发送许可与额度</a>
      </nav>
      <p v-if="loadError" class="keys-notice error" role="alert">{{ loadError }} <button type="button" :disabled="locked" @click="load">重试</button></p>
      <p v-if="feedback" class="keys-notice" role="status">{{ feedback }}</p>
      <div v-if="loading && !settings" class="keys-loading" role="status"><span />正在读取你的模型配置…</div>
      <div v-else-if="settings" class="keys-workspace">
        <aside class="keys-sidebar" aria-label="模型服务商"><div class="keys-section-caption"><span>我的服务商</span><span>{{ configuredCount }} 已连接</span></div><button class="keys-add-connection" type="button" :disabled="locked || !!keyInput || keyUncertain || keyConflict" @click="openEditor('create')"><span aria-hidden="true">＋</span> 添加服务商</button><button v-for="item in settings.providers" :key="item.id" type="button" class="keys-provider" :class="{ selected: selected === item.id }" :aria-pressed="selected === item.id" :disabled="locked || keyUncertain || keyConflict" @click="selectProvider(item.id)"><span class="keys-monogram" :class="item.id" aria-hidden="true">{{ item.name.slice(0, 1) }}</span><span class="keys-provider-copy"><strong>{{ item.name }}</strong><small>{{ customConnection(item) ? '自定义 · ' : '官方 · ' }}{{ item.configured && item.enabled ? 'Key 已保存' : '尚未填 Key' }}</small></span><span class="keys-dot" :class="{ connected: item.configured && item.enabled }" aria-hidden="true" /></button><p v-if="!settings.providers.length" class="keys-empty">当前没有可配置的服务商，请刷新重试。</p><div class="keys-side-note"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M12 3 4 6v6c0 5 8 9 8 9s8-4 8-9V6l-8-3Z"/><path d="m8.5 12 2.3 2.3 4.7-4.7"/></svg><p>只使用你自己的 Key。<br>模型费用由服务商向你结算。</p></div></aside>
        <div class="keys-main">
          <section v-if="provider" class="keys-card" aria-labelledby="keys-provider-title"><header class="keys-card-heading"><div class="keys-provider-lockup"><span class="keys-monogram large" :class="provider.id" aria-hidden="true">{{ provider.name.slice(0, 1) }}</span><div><h2 id="keys-provider-title">{{ provider.name }}</h2><p>{{ customConnection(provider) ? '自定义个人连接' : '官方个人连接' }} · {{ protocolName }}</p></div></div><span class="keys-status"><span class="keys-dot" :class="{ connected: provider.configured && provider.enabled }" aria-hidden="true" />{{ provider.configured && provider.enabled ? 'Key 已保存' : '尚未配置' }}</span></header>
            <div class="keys-connection-actions"><button v-if="customConnection(provider)" type="button" :disabled="locked || !!keyInput || keyUncertain || keyConflict" @click="openEditor('edit')">编辑连接</button><button type="button" :disabled="locked || !!keyInput || keyUncertain || keyConflict" @click="openEditor('copy')">复制配置</button><button v-if="customConnection(provider)" type="button" class="danger" :disabled="locked || !!keyInput || keyUncertain || keyConflict" @click="confirmConnectionDeletion">删除连接</button><small v-else>官方地址保持原样，复制后可自定义。</small></div>
            <p v-if="keyError" class="keys-notice error" role="alert">{{ keyError }}</p>
            <form @submit.prevent="writeKey()"><fieldset :disabled="locked || keyUncertain || keyConflict"><label>可用模型</label><div class="keys-model-list"><span v-for="model in provider.models" :key="model.id">{{ model.name }}</span></div><label>API 地址 <span class="keys-label-note">{{ customConnection(provider) ? '自定义配置' : '官方预设' }}</span></label><div class="keys-destination">{{ provider.baseUrl }}</div><p class="keys-help">实际生成地址</p><div class="keys-destination actual-endpoint">{{ endpoint }}</div><p class="keys-help">调用时，Key 和你确认发送的内容会交给此地址。</p><div class="keys-label-row"><label for="personal-api-key">{{ provider.configured ? '替换 API Key' : 'API Key' }}</label><span v-if="provider.configured" class="keys-label-note">旧 Key 不会回显</span></div><div class="keys-password"><input id="personal-api-key" ref="keyField" v-model="keyInput" :type="showKey ? 'text' : 'password'" :placeholder="provider.configured ? '输入新的 Key 以替换' : '粘贴你的 API Key'" autocomplete="new-password" autocapitalize="off" :spellcheck="false" maxlength="4096" /><button type="button" :aria-label="showKey ? '隐藏新输入的 Key' : '显示新输入的 Key'" :aria-pressed="showKey" @click="showKey = !showKey"><svg v-if="!showKey" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/></svg><span v-else>隐藏</span></button></div><p class="keys-help">服务端加密保存，不放进浏览器的长期存储。一个服务商的 Key 可用于上方的模型。</p><p v-if="keyInput && !keyValid" class="keys-input-error">请检查 Key，不能包含空格、换行或其他非英文字符。</p><div class="keys-actions"><button class="keys-button primary" type="submit" :disabled="!canSaveKey">{{ busy === 'key' ? '保存中…' : provider.configured ? '保存新的 Key' : '保存 API Key' }}<span aria-hidden="true">↗</span></button><button v-if="keyInput" class="keys-button text" type="button" @click="keyInput = ''; showKey = false">清空输入</button></div></fieldset></form>
            <div class="keys-test"><div><h3>确认连接是否可用</h3><p>将向 {{ provider.name }} 发送一条简短测试消息，可能产生少量费用，不含简历或岗位资料。</p><label class="keys-test-model" for="connection-test-model">本次测试模型</label><select id="connection-test-model" v-model="selectedTestModel" :disabled="locked"><option v-for="model in provider.models" :key="model.id" :value="model.id">{{ model.name }}</option></select></div><button class="keys-button secondary" type="button" :disabled="!canTest" @click="testConnection">{{ testing ? '正在测试…' : '测试连接' }}</button></div><p v-if="keyInput" class="keys-help">先保存 Key，再测试已保存的连接。</p><div v-if="testResult" class="keys-test-result" :class="{ failed: !testResult.ok }" :role="testResult.ok ? 'status' : 'alert'"><strong>{{ testResult.ok ? '连接测试成功' : '连接测试未通过' }}</strong><span>{{ testResult.message }}</span><small v-if="testResult.modelId">模型：{{ testResult.modelId }}</small><small v-if="testBinding">请求地址：{{ testBinding.endpoint }}</small><small v-if="testStale">这是连接更新前的测试结果，当前连接仍需重新测试。</small></div>
            <p v-if="testMetadataError" class="keys-notice" role="status">{{ testMetadataError }} <button type="button" :disabled="locked" @click="load">刷新用量</button></p>
            <div v-if="keyUncertain || keyConflict" class="keys-reconcile"><p>先读取最新状态，核对配置是否已经保存；Key 不会重新显示，也不会自动重发。</p><button class="keys-button secondary" type="button" :disabled="locked" @click="load">读取最新状态</button><button v-if="keyFresh" class="keys-button secondary" type="button" :disabled="locked" @click="acknowledgeKeyState">我已核对，继续配置</button></div>
            <div v-if="provider.configured && !deletePending" class="keys-delete-row"><p>不再使用这个连接？删除后会停用这个服务商。</p><button type="button" :disabled="locked || keyUncertain || keyConflict" @click="deletePending = true; keyInput = ''; showKey = false">删除 Key</button></div><div v-if="deletePending" class="keys-delete-confirm" role="alert"><strong>删除 {{ provider.name }} 的个人 Key？</strong><p>此连接将停用，不会切换到其他人的 Key。你可以随时重新填写；这不会在服务商处撤销 Key。</p><div><button class="keys-button danger" type="button" :disabled="locked" @click="writeKey(true)">确认删除</button><button class="keys-button secondary" type="button" :disabled="locked" @click="deletePending = false">保留 Key</button></div></div>
          </section>

          <section v-if="draft" class="keys-card keys-preferences" aria-labelledby="keys-preferences-title"><header><p class="keys-eyebrow">MAKE IT YOURS</p><h2 id="keys-preferences-title">接下来，用哪个模型？</h2><p>为求职助手、简历优化和面试练习选择一个默认连接。</p></header><p v-if="preferenceError" class="keys-notice error" role="alert">{{ preferenceError }}</p><p v-if="defaultConnectionMissing" class="keys-notice" role="alert">原默认连接已被删除。不会自动切换到其他连接，请在下面重新选择。</p><p v-else-if="defaultModelMissing" class="keys-notice" role="alert">原默认模型已从连接中移除，不会自动改选。请重新选择模型后保存。</p><form @submit.prevent="savePreferences"><fieldset :disabled="locked || preferenceUncertain || preferenceConflict || !!freshPreferences"><div class="keys-preference-selects"><div><label for="preferred-provider">默认服务商</label><select id="preferred-provider" v-model="draft.providerId" @change="changePreferenceProvider"><option v-if="draftConnectionMissing" :value="draft.providerId">已删除的默认连接（请重新选择）</option><option v-for="item in settings.providers" :key="item.id" :value="item.id">{{ item.name }}{{ item.configured && item.enabled ? '' : ' · 未配置 Key' }}</option></select></div><div><label for="preferred-model">默认模型</label><select id="preferred-model" v-model="draft.modelId"><option v-if="draftModelMissing" :value="draft.modelId">已移除的模型：{{ draft.modelId }}（请重新选择）</option><option v-for="model in preferenceProvider?.models" :key="model.id" :value="model.id">{{ model.name }}</option></select></div></div><label class="keys-check"><input id="ai-allow" v-model="draft.allowAi" type="checkbox" /><span><strong>允许 AI 处理我确认的资料</strong><small>每次发送前会列出选中的资料，由你确认。</small></span></label><p v-if="draft.allowAi && (!preferenceProvider?.configured || !preferenceProvider.enabled)" class="keys-input-error">先为选中的服务商保存个人 Key，再开启 AI。</p><label for="request-limit">每日请求上限</label><div class="keys-budget"><input id="request-limit" v-model.number="draft.dailyLimit" type="number" min="0" max="10000" step="1" required /><span>次 / 天</span></div><p class="keys-help">0 表示暂停新的 AI 请求。请求次数不等于 token 用量或服务商账单。</p><div class="keys-actions"><button class="keys-button secondary" type="submit" :disabled="!canSavePreferences">{{ busy === 'preferences' ? '保存中…' : '保存模型偏好' }}</button><button v-if="preferencesDirty && !preferenceUncertain" class="keys-button text" type="button" @click="discardPreferences">放弃偏好更改</button></div></fieldset></form><div v-if="preferenceUncertain || preferenceConflict || freshPreferences" class="keys-reconcile"><p>服务器上的偏好可能已变化。读取后可以载入最新值，或核对后保留你的更改。</p><button class="keys-button secondary" type="button" :disabled="locked" @click="load">读取最新偏好</button><button v-if="freshPreferences" class="keys-button secondary" type="button" :disabled="locked" @click="useFreshPreferences()">放弃草稿，载入最新值</button><button v-if="freshPreferences" class="keys-button secondary" type="button" :disabled="locked" @click="useFreshPreferences(true)">按最新版本保留我的更改</button></div><p class="keys-usage">今日已预留 {{ settings.usage.requests }} 次<span>·</span>按当前上限剩余 {{ settings.usage.remaining }} 次</p></section>
          <footer class="keys-footer"><svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3m-4 4v3"/></svg><p><strong>连接属于你，决定也属于你。</strong>保存不会调用模型。只有你主动读取模型、测试连接或发起 AI 任务时，才会使用自己的 Key。</p></footer>
        </div>
      </div>
    </div>
    <ProviderEditor v-if="editor" :key="editor.initial?.id ?? editor.seed?.id ?? 'new'" :initial="editor.initial" :seed="editor.seed" :presets="officialTemplates" :inert="!!pendingLeave" @close="closeEditor" @saved="editorSaved" @activity="editorState = $event" />
    <div v-if="connectionToDelete" class="keys-dialog-backdrop"><section ref="dialog" class="keys-dialog" role="dialog" aria-modal="true" aria-labelledby="keys-delete-connection-title"><h2 id="keys-delete-connection-title">删除这条自定义连接？</h2><p><strong>{{ connectionToDelete.name }}</strong><br>{{ connectionToDelete.baseUrl }}</p><p>连接配置和个人 Key 会一起删除，不能在这里恢复。若它是默认连接，不会自动改选其他服务商。</p><p v-if="connectionDeleteError" class="keys-notice error" role="alert">{{ connectionDeleteError }}</p><p v-if="connectionDeleteChecked" class="keys-help">{{ connectionDeleteMissing ? '当前列表中已没有这条连接，可以完成核对。' : '列表已读取，连接仍存在。再次确认将按当前版本删除。' }}</p><div><button class="keys-button secondary" type="button" :disabled="!!busy" @click="cancelConnectionDelete">{{ connectionDeleteUncertain ? '稍后核对并关闭' : '保留连接' }}</button><button v-if="connectionDeleteUncertain" class="keys-button secondary" type="button" :disabled="locked" @click="load">读取最新列表</button><button class="keys-button danger" type="button" :disabled="locked || (connectionDeleteUncertain && !connectionDeleteChecked)" @click="deleteConnection">{{ busy === 'connection' ? '删除中…' : connectionDeleteMissing ? '完成核对' : '确认删除连接' }}</button></div></section></div>
    <div v-if="pendingSwitch" class="keys-dialog-backdrop"><section ref="dialog" class="keys-dialog" role="dialog" aria-modal="true" aria-labelledby="keys-switch-title"><h2 id="keys-switch-title">切换到另一个服务商？</h2><p>当前尚未保存的 Key 输入会被清空，已保存的连接不受影响。</p><div><button class="keys-button secondary" type="button" @click="pendingSwitch = ''">继续填写</button><button class="keys-button primary" type="button" @click="confirmSwitch">清空并切换</button></div></section></div>
    <div v-if="pendingLeave" class="keys-dialog-backdrop"><section ref="dialog" class="keys-dialog" role="dialog" aria-modal="true" aria-labelledby="keys-leave-title"><h2 id="keys-leave-title">离开前，处理一下更改。</h2><p>{{ busy || testing || keyUncertain || preferenceUncertain ? '有请求可能已经送达。离开会停止等待，但不会撤销服务器可能已保存的配置或已发送的测试消息；稍后可重新读取。' : '尚未保存的 Key 和模型偏好会被丢弃，已保存的配置不受影响。' }}</p><div><button class="keys-button secondary" type="button" @click="pendingLeave = ''">继续配置</button><button class="keys-button primary" type="button" @click="leaveWithoutDraft">清空草稿并离开</button></div></section></div>
  </div>
</template>

<style scoped>
.keys-add-connection{display:flex;align-items:center;justify-content:center;gap:9px;width:100%;border:1px dashed var(--line,#e6dfd8);border-radius:9px;background:transparent;color:#a9583e;font:inherit;font-size:var(--text-control);min-height:var(--control-height);margin:0 0 15px;cursor:pointer}.keys-add-connection>span{font-size:var(--text-title-md)}.keys-connection-actions{display:flex;align-items:center;flex-wrap:wrap;gap:8px;margin:-7px 0 22px}.keys-connection-actions button{border:1px solid var(--line,#e6dfd8);border-radius:6px;background:transparent;color:var(--ink,#141413);font:inherit;font-size:var(--text-control);padding:6px 9px;min-height:2.75rem;cursor:pointer}.keys-connection-actions button.danger{color:#a43b36}.keys-connection-actions small{font-size:var(--text-caption);color:var(--muted,#6c6a64)}.keys-destination.actual-endpoint{margin-top:6px}.keys-test select{max-width:100%;margin-top:8px;font-size:var(--text-body)}.keys-provider-copy strong{overflow-wrap:anywhere;font-size:var(--text-body)}.keys-dialog p{overflow-wrap:anywhere;font-size:var(--text-body)}
.keys-page{max-width:none;margin:0;color:var(--ink,#141413)}.keys-heading{display:flex;align-items:flex-end;justify-content:space-between;gap:24px;margin:8px 0 35px}.keys-eyebrow{font-size:var(--text-micro);font-weight:600;letter-spacing:2px;color:var(--primary);margin:0 0 14px}.keys-heading h1{font-family:var(--serif,'Songti SC',serif);font-size:var(--text-page);font-weight:400;line-height:1.45;letter-spacing:0;margin:0 0 12px}.keys-heading>div>p:last-child{color:var(--muted,#6c6a64);font-size:var(--text-body);line-height:1.9;margin:0;max-width:var(--reading-max)}.keys-workspace{display:grid;grid-template-columns:17.5rem minmax(0,1fr);gap:2rem;align-items:start}.keys-section-caption{display:flex;justify-content:space-between;font-size:var(--text-secondary);color:var(--muted,#6c6a64);margin:0 4px 14px}.keys-sidebar{padding-top:4px;min-width:0}.keys-provider{display:flex;align-items:center;gap:12px;width:100%;text-align:left;color:var(--ink,#141413);background:transparent;border:1px solid transparent;border-radius:12px;padding:15px 13px;margin:0 0 9px;cursor:pointer}.keys-provider.selected{background:var(--surface,#faf9f5);border-color:var(--line,#e6dfd8);box-shadow:0 3px 10px #30251c04}.keys-monogram{width:35px;height:35px;display:grid;place-items:center;flex-shrink:0;border-radius:10px;background:var(--soft,#f5f0e8);font-family:Georgia,serif;font-size:var(--text-title-sm)}.keys-monogram.deepseek{background:#e9edf7;color:#4763a7}.keys-monogram.openai{background:#e6ece7;color:#3e6854}.keys-monogram.anthropic{background:#f0e0d4;color:#9b603e}.keys-monogram.large{width:45px;height:45px;border-radius:12px;font-size:var(--text-title-lg)}.keys-provider-copy{display:flex;flex-direction:column;flex:1;gap:4px;min-width:0}.keys-provider-copy strong{font-size:var(--text-body);font-weight:550}.keys-provider-copy small{font-size:var(--text-secondary);line-height:1.6;color:var(--muted,#6c6a64)}.keys-dot{width:6px;height:6px;border-radius:50%;background:var(--line,#e6dfd8);flex-shrink:0}.keys-dot.connected{background:#6b8668}.keys-side-note{display:flex;align-items:flex-start;gap:10px;color:var(--muted,#6c6a64);border-top:1px solid var(--line,#e6dfd8);padding-top:23px;margin:24px 4px 0}.keys-side-note svg{flex-shrink:0;margin-top:2px}.keys-side-note p{margin:0;font-size:var(--text-secondary);line-height:1.9}.keys-main{display:flex;flex-direction:column;gap:22px;min-width:0}.keys-card{padding:28px 30px;background:var(--surface,#faf9f5);border:1px solid var(--line,#e6dfd8);border-radius:15px}.keys-card-heading{display:flex;align-items:flex-start;justify-content:space-between;gap:16px;border-bottom:1px solid var(--line,#e6dfd8);padding-bottom:24px;margin-bottom:24px}.keys-provider-lockup{display:flex;align-items:center;gap:13px;min-width:0}.keys-provider-lockup h2{font-size:var(--text-title-md);font-weight:500;margin:0 0 4px}.keys-provider-lockup p{font-size:var(--text-secondary);color:var(--muted,#6c6a64);margin:0}.keys-status{display:inline-flex;align-items:center;gap:7px;border:1px solid var(--line,#e6dfd8);border-radius:99px;color:var(--muted,#6c6a64);font-size:var(--text-caption);white-space:nowrap;padding:5px 9px;margin-top:3px}.keys-page fieldset{border:0;padding:0;margin:0;min-width:0}.keys-page fieldset:disabled{opacity:.65}.keys-page label{display:block;font-size:var(--text-control);font-weight:500;margin:0 0 9px}.keys-page select,.keys-page input:not([type=checkbox]){box-sizing:border-box;width:100%;min-height:var(--control-height);background:var(--surface,#faf9f5);color:var(--ink,#141413);border:1px solid var(--line,#e6dfd8);border-radius:8px;padding:11px 13px;font:inherit;font-size:var(--text-body)}.keys-model-list{display:flex;flex-wrap:wrap;gap:7px;margin:0 0 23px}.keys-model-list span{border:1px solid var(--line,#e6dfd8);background:var(--soft,#f5f0e8);color:var(--muted,#6c6a64);border-radius:6px;font-size:var(--text-caption);padding:5px 9px;overflow-wrap:anywhere}.keys-label-note{color:var(--muted,#6c6a64);font-size:var(--text-secondary);font-weight:400;margin-left:5px}.keys-label-row{display:flex;align-items:baseline;justify-content:space-between;gap:12px;margin-top:23px;flex-wrap:wrap}.keys-destination{padding:11px 13px;border:1px solid var(--line,#e6dfd8);border-radius:8px;background:var(--soft,#f5f0e8);color:var(--muted,#6c6a64);font:var(--text-secondary)/1.7 ui-monospace,SFMono-Regular,monospace;overflow-wrap:anywhere}.keys-help{font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64);margin:8px 0 0;max-inline-size:var(--reading-max)}.keys-password{display:flex;border:1px solid var(--line,#e6dfd8);border-radius:8px;overflow:hidden;background:var(--surface,#faf9f5)}.keys-password:focus-within{border-color:#a9583e;box-shadow:0 0 0 3px #cc785c18}.keys-page .keys-password input{border:0;border-radius:0;background:transparent;min-width:0;flex:1;font-family:ui-monospace,SFMono-Regular,monospace}.keys-password input:focus{outline:none}.keys-password button{display:grid;place-items:center;min-width:3.5rem;min-height:44px;padding:0 10px;border:0;background:transparent;color:var(--muted,#6c6a64);font-size:var(--text-control);cursor:pointer}.keys-actions{display:flex;align-items:center;gap:10px;flex-wrap:wrap;margin-top:23px}.keys-button{display:inline-flex;align-items:center;justify-content:center;gap:12px;border:1px solid var(--line,#e6dfd8);border-radius:8px;padding:10px 15px;min-height:2.75rem;font:inherit;font-size:var(--text-control);line-height:1.4;font-weight:500;cursor:pointer;flex-shrink:0}.keys-button.primary{background:#a9583e;border-color:#a9583e;color:#fff}.keys-button.secondary{background:var(--surface,#faf9f5);color:var(--ink,#141413)}.keys-button.text{border-color:transparent;background:transparent;color:var(--muted,#6c6a64)}.keys-button.danger{background:#a43b36;border-color:#a43b36;color:#fff}.keys-page button:disabled{opacity:.5;cursor:not-allowed}.keys-page button:focus-visible,.keys-page select:focus-visible,.keys-page input:focus-visible{outline:2px solid #a9583e;outline-offset:3px}.keys-test{display:flex;align-items:center;justify-content:space-between;gap:20px;border-top:1px solid var(--line,#e6dfd8);padding-top:23px;margin-top:25px}.keys-test h3{font-size:var(--text-body);font-weight:500;margin:0 0 7px}.keys-test p{font-size:var(--text-secondary);color:var(--muted,#6c6a64);line-height:1.9;margin:0;max-width:var(--reading-max)}.keys-test .keys-test-model{font-family:ui-monospace,SFMono-Regular,monospace;font-size:var(--text-caption);margin-top:6px}.keys-test-result{display:flex;flex-direction:column;gap:5px;border:1px solid #647f5b33;background:#647f5b08;border-radius:9px;padding:14px;margin-top:16px;font-size:var(--text-secondary);line-height:1.8;color:var(--ink,#141413)}.keys-test-result strong{font-weight:500}.keys-test-result span{overflow-wrap:anywhere}.keys-test-result small{font-size:var(--text-secondary);color:var(--muted,#6c6a64)}.keys-test-result.failed{border-color:#a43b3633;background:#a43b3607}.keys-delete-row{display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;border-top:1px solid var(--line,#e6dfd8);padding-top:14px;margin-top:23px}.keys-delete-row p{font-size:var(--text-secondary);color:var(--muted,#6c6a64);line-height:1.9;margin:0}.keys-delete-row button{background:transparent;border:0;color:#a43b36;font:inherit;font-size:var(--text-control);min-height:40px;padding:8px 0 8px 12px;cursor:pointer}.keys-delete-confirm{margin-top:20px;padding:17px;border:1px solid #a43b3633;border-radius:10px;background:#a43b3607}.keys-delete-confirm strong{font-size:var(--text-control);font-weight:500}.keys-delete-confirm p{font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64);margin:9px 0 14px}.keys-delete-confirm>div{display:flex;gap:10px;flex-wrap:wrap}.keys-preferences header{margin-bottom:22px}.keys-preferences .keys-eyebrow{margin-bottom:9px}.keys-preferences h2{font-family:var(--serif,'Songti SC',serif);font-size:var(--text-title-lg);line-height:1.5;font-weight:400;margin:0 0 8px}.keys-preferences header>p:last-child{font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64);margin:0}.keys-preference-selects{display:grid;grid-template-columns:1fr 1fr;gap:13px;margin-bottom:23px}.keys-page .keys-check{display:flex;align-items:flex-start;gap:11px;margin:0 0 23px;cursor:pointer}.keys-check input{flex-shrink:0;accent-color:#a9583e;width:16px;height:16px;margin:3px 0 0}.keys-check strong{display:block;font-size:var(--text-body);line-height:1.8;font-weight:500}.keys-check small{display:block;font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64);font-weight:400;margin-top:2px}.keys-budget{display:flex;align-items:center;gap:12px;color:var(--muted,#6c6a64);font-size:var(--text-control)}.keys-page .keys-budget input{width:120px}.keys-usage{font-size:var(--text-secondary);color:var(--muted,#6c6a64);line-height:1.9;border-top:1px solid var(--line,#e6dfd8);padding-top:17px;margin:23px 0 0}.keys-usage span{margin:0 9px}.keys-footer{display:flex;align-items:flex-start;gap:11px;color:var(--muted,#6c6a64);padding:0 7px}.keys-footer svg{flex-shrink:0;margin-top:4px}.keys-footer p{font-size:var(--text-secondary);line-height:1.9;margin:0}.keys-footer strong{display:block;color:var(--ink,#141413);font-weight:500;margin-bottom:3px}.keys-notice{padding:13px 16px;font-size:var(--text-secondary);line-height:1.9;border:1px solid var(--line,#e6dfd8);border-radius:10px;background:var(--soft,#f5f0e8);color:var(--ink,#141413);margin:0 0 20px;overflow-wrap:anywhere}.keys-notice.error{border-color:#a43b3633;background:#a43b3607}.keys-notice button{background:transparent;border:0;text-decoration:underline;color:var(--primary);font:inherit;margin-left:8px;cursor:pointer;font-size:var(--text-control);min-height:2.75rem}.keys-input-error{color:#a43b36;font-size:var(--text-secondary);line-height:1.8;margin-top:9px}.keys-reconcile{padding:16px;border-radius:10px;background:var(--soft,#f5f0e8);margin-top:18px}.keys-reconcile p{color:var(--muted,#6c6a64);font-size:var(--text-secondary);line-height:1.9;margin:0 0 12px}.keys-reconcile button{margin:0 7px 7px 0}.keys-empty{padding:25px 0;font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64)}.keys-loading{padding:60px 24px;display:flex;align-items:center;justify-content:center;gap:14px;color:var(--muted,#6c6a64);font-size:var(--text-control)}.keys-loading>span{width:30px;height:2px;background:#cc785c}.keys-dialog-backdrop{position:fixed;inset:0;z-index:130;display:grid;place-items:center;padding:20px;background:#18171545}.keys-dialog{width:min(100%,32rem);box-sizing:border-box;border:1px solid var(--line,#e6dfd8);border-radius:16px;background:var(--surface,#faf9f5);padding:28px;box-shadow:0 20px 70px #18171525}.keys-dialog h2{font-family:var(--serif,'Songti SC',serif);font-size:var(--text-title-lg);font-weight:400;line-height:1.5;margin:0 0 12px}.keys-dialog p{font-size:var(--text-body);line-height:1.9;color:var(--muted,#6c6a64);margin:0 0 23px}.keys-dialog>div{display:flex;flex-wrap:wrap;gap:10px}@media(max-width:1100px){.keys-workspace{grid-template-columns:210px minmax(0,1fr);gap:20px}.keys-card{padding:24px}.keys-card-heading{flex-wrap:wrap}}@media(max-width:760px){.keys-heading{align-items:flex-start;flex-direction:column;gap:18px;margin:0 0 27px}.keys-heading h1{font-size:var(--text-page)}.keys-heading>div>p:last-child{font-size:var(--text-body);max-width:var(--reading-max)}.keys-workspace{grid-template-columns:1fr;gap:22px}.keys-sidebar{display:flex;flex-wrap:wrap;gap:8px}.keys-section-caption{width:100%;margin-bottom:4px}.keys-provider{width:auto;flex:1;min-width:min(100%,210px);margin:0;padding:12px}.keys-side-note{display:none}.keys-card{padding:22px 18px}.keys-card-heading{gap:14px}.keys-test{align-items:flex-start;flex-direction:column;gap:14px}.keys-preference-selects{grid-template-columns:1fr}.keys-footer{padding:0 3px}.keys-usage span{margin:0 6px}}@media(prefers-reduced-motion:reduce){.keys-page *{animation:none!important;transition:none!important}}
</style>

<style scoped>
.setup-steps{display:flex;gap:10px;flex-wrap:wrap;margin:10px 0 20px}.setup-steps a{color:var(--muted);background:var(--soft);border-radius:8px;padding:7px 14px;font-size:var(--text-secondary)}.setup-steps .done{background:#eaf1e9;color:#376454}
</style>
