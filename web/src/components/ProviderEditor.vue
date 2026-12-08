<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import type { Provider, ProviderDefinition, Settings } from '../../../shared/contracts'
import { providerApis, providerEndpoint } from '../../../shared/provider-endpoints'
import { api, ApiError } from '../lib/api'
import { connectionApi, connectionBaseUrl, connectionTemplates, connectionUrlGuidance, publicDefinition, sameDefinition } from '../lib/providerUi'

const props = defineProps<{ initial?: Provider; seed?: Provider; presets: Provider[] }>()
const emit = defineEmits<{ close: []; saved: [provider: Provider, reconciled: boolean]; activity: [state: { dirty: boolean; busy: boolean; uncertain: boolean }] }>()
const emptyDefinition = (): ProviderDefinition => ({ name: '', baseUrl: '', api: 'openai-completions', models: [{ id: '', name: '' }] })
const initialDefinition = props.initial ? publicDefinition(props.initial) : emptyDefinition()
const source = props.initial ?? props.seed
const definition = ref<ProviderDefinition>(source ? { ...publicDefinition(source), name: props.seed ? `${source.name} 副本` : source.name } : emptyDefinition())
const baseline = ref<ProviderDefinition>({ ...initialDefinition, models: initialDefinition.models.map(model => ({ ...model })) })
const record = ref<Provider | null>(props.initial ?? null)
const clientId = ref(crypto.randomUUID())
const step = ref<1 | 2>(source ? 2 : 1)
const search = ref('')
const keyInput = ref('')
const showKey = ref(false)
const saving = ref(false)
const discovering = ref(false)
const uncertain = ref(false)
const conflict = ref(false)
const checking = ref(false)
const checked = ref(false)
const found = ref<Provider | null>(null)
const pendingIntent = ref<ProviderDefinition | null>(null)
const submittedWithKey = ref(false)
const requireKeyConfirmation = ref(false)
const discovered = ref<ProviderDefinition['models']>([])
const error = ref('')
const modelError = ref('')
const modelQuery = ref(''), visibleModelCount = ref(16)
const matchingModels = computed(() => {
  const query = modelQuery.value.trim().toLowerCase()
  return discovered.value.filter(model => (model.id + ' ' + model.name).toLowerCase().includes(query))
})
watch(modelQuery, () => { visibleModelCount.value = 16 })
watch([() => definition.value.baseUrl, () => definition.value.api, keyInput], () => { discovered.value = []; modelQuery.value = ''; visibleModelCount.value = 16 })
const feedback = ref('')
const pendingAction = ref<'close' | 'templates' | ''>('')
const root = ref<HTMLElement | null>(null)
let alive = true
let epoch = 0
let writeController: AbortController | null = null
let discoveryController: AbortController | null = null
let checkController: AbortController | null = null

const dirty = computed(() => !!keyInput.value || !sameDefinition(definition.value, baseline.value))
const baseUrl = computed(() => connectionBaseUrl(definition.value.baseUrl))
const needsKey = computed(() => !!record.value?.configured && (connectionBaseUrl(record.value.baseUrl) !== baseUrl.value || connectionApi(record.value) !== definition.value.api))
const keyValid = computed(() => !keyInput.value || /^[\x21-\x7e]{1,4096}$/.test(keyInput.value))
const urlValid = computed(() => baseUrl.value !== null)
const modelsValid = computed(() => definition.value.models.length > 0 && definition.value.models.length <= 32 && definition.value.models.every(model => model.id.trim().length > 0 && model.id.trim().length <= 200) && new Set(definition.value.models.map(model => model.id.trim())).size === definition.value.models.length)
const canSave = computed(() => definition.value.name.trim().length > 0 && definition.value.name.trim().length <= 80 && urlValid.value && modelsValid.value && keyValid.value && (!(needsKey.value || requireKeyConfirmation.value) || !!keyInput.value) && !saving.value && !discovering.value && !uncertain.value && !conflict.value && !checking.value)
const foundMatches = computed(() => !!found.value && !!pendingIntent.value && sameDefinition(publicDefinition(found.value), pendingIntent.value))
const templates = computed(() => [...props.presets, ...connectionTemplates].filter(provider => !search.value || `${provider.name} ${provider.baseUrl}`.toLowerCase().includes(search.value.toLowerCase())))
const urlGuidance = computed(() => connectionUrlGuidance(baseUrl.value ?? '', definition.value.api))
const inferenceUrl = computed(() => baseUrl.value ? providerEndpoint(baseUrl.value, definition.value.api, 'inference') : '')
const modelsUrl = computed(() => baseUrl.value ? providerEndpoint(baseUrl.value, definition.value.api, 'models') : '')
watch([dirty, saving, discovering, uncertain, conflict, checking], () => emit('activity', { dirty: dirty.value, busy: saving.value || discovering.value || checking.value, uncertain: uncertain.value || conflict.value }), { immediate: true })

function chooseTemplate(provider?: Provider) {
  definition.value = provider ? { ...publicDefinition(provider), name: `${provider.name} 连接` } : emptyDefinition()
  keyInput.value = ''; showKey.value = false; discovered.value = []; error.value = ''; modelError.value = ''; step.value = 2
  nextTick(() => root.value?.querySelector<HTMLInputElement>('#connection-name')?.focus())
}
function requestAction(action: 'close' | 'templates') {
  if (dirty.value || saving.value || uncertain.value || conflict.value) {
    pendingAction.value = action
    nextTick(() => { const confirmation = root.value?.querySelector<HTMLElement>('.connection-discard'); confirmation?.scrollIntoView({ block: 'nearest' }); confirmation?.querySelector<HTMLButtonElement>('button')?.focus() })
    return
  }
  finishAction(action)
}
function finishAction(action: 'close' | 'templates') {
  keyInput.value = ''; showKey.value = false; pendingAction.value = ''
  if (action === 'close') { emit('close'); return }
  epoch++; discoveryController?.abort(); discovering.value = false
  step.value = 1
}
function normalizedDefinition(): ProviderDefinition {
  return { name: definition.value.name.trim(), baseUrl: baseUrl.value ?? '', api: definition.value.api, models: definition.value.models.map(model => ({ id: model.id.trim(), name: model.name.trim() || model.id.trim() })), ...(definition.value.templateId ? { templateId: definition.value.templateId } : {}) }
}
async function save() {
  if (!canSave.value) return
  const current = record.value, value = normalizedDefinition(), cycle = epoch
  pendingIntent.value = value; submittedWithKey.value = !!keyInput.value
  let body = JSON.stringify({ ...value, ...(current ? { expectedRevision: current.revision } : { clientId: clientId.value }), ...(keyInput.value ? { apiKey: keyInput.value } : {}) })
  keyInput.value = ''; showKey.value = false; saving.value = true; error.value = ''; feedback.value = ''; checked.value = false
  writeController = new AbortController()
  try {
    const result = await api<Provider>(current ? `/api/settings/providers/${encodeURIComponent(current.id)}/config` : '/api/settings/providers', { method: current ? 'PUT' : 'POST', body, signal: writeController.signal })
    if (!alive || cycle !== epoch) return
    const expectedId = current?.id ?? `custom-${clientId.value}`
    if (result.id !== expectedId || (current && result.revision !== current.revision + 1) || !sameDefinition(publicDefinition(result), value)) throw new Error('Unconfirmed provider configuration')
    emit('saved', result, false)
  } catch (cause) {
    if (!alive || cycle !== epoch) return
    const status = cause instanceof ApiError ? cause.status : 0
    conflict.value = status === 409; uncertain.value = ![400, 401, 403, 404, 409, 422].includes(status)
    error.value = conflict.value ? '连接已在别处更新，或这个创建编号已有记录。请读取列表核对，Key 输入已清空。' : uncertain.value ? '保存结果尚未确认，Key 输入已清空。请保留当前创建编号，先读取列表核对，不会自动重试。' : cause instanceof ApiError ? cause.message : '连接暂时无法保存，请检查后重试。'
  } finally { body = ''; if (alive && cycle === epoch) saving.value = false }
}
async function checkSaved() {
  if (checking.value || saving.value) return
  checkController?.abort(); checkController = new AbortController(); checking.value = true; feedback.value = ''; const cycle = epoch
  try {
    const result = await api<Settings>('/api/settings', { signal: checkController.signal })
    if (!alive || cycle !== epoch) return
    found.value = result.providers.find(provider => provider.id === (record.value?.id ?? `custom-${clientId.value}`)) ?? null
    checked.value = true
    feedback.value = found.value ? '已按连接编号找到当前记录。这里只能核对公开配置，无法核实提交的 Key 内容。' : '当前列表还没有这个编号的连接，不能据此认定保存失败。继续填写时仍会保留同一个编号。'
  } catch (cause) { if (alive && cycle === epoch) error.value = cause instanceof ApiError ? cause.message : '读取失败，请稍后再核对。' }
  finally { if (alive && cycle === epoch) checking.value = false }
}
function continueAfterCheck() {
  if (!checked.value || checking.value || saving.value) return
  if (found.value) { record.value = found.value; baseline.value = publicDefinition(found.value) }
  requireKeyConfirmation.value = submittedWithKey.value
  uncertain.value = false; conflict.value = false; checked.value = false; error.value = ''
  feedback.value = submittedWithKey.value ? 'Key 不会恢复。请重新填写以明确保存；创建编号仍保留，不会自动增加另一条连接。' : '已按当前记录继续编辑。保存后也不会自动改成默认连接。'
}
function viewFound() { if (checked.value && found.value) emit('saved', found.value, true) }
function addModel(id = '', name = '') {
  if (id && definition.value.models.some(model => model.id.trim() === id)) return
  const empty = id ? definition.value.models.find(model => !model.id.trim() && !model.name.trim()) : undefined
  if (empty) { empty.id = id; empty.name = name; return }
  if (definition.value.models.length >= 32) return
  definition.value.models.push({ id, name })
}
async function discoverModels() {
  if (!urlValid.value || !keyValid.value || saving.value || checking.value || uncertain.value || conflict.value) return
  discoveryController?.abort(); discoveryController = new AbortController(); discovering.value = true; modelError.value = ''; feedback.value = ''
  const value = normalizedDefinition(), current = record.value, cycle = epoch, keyAtStart = keyInput.value
  const useStored = !keyInput.value && current?.configured && connectionBaseUrl(current.baseUrl) === value.baseUrl && connectionApi(current) === value.api
  let body = JSON.stringify({ baseUrl: value.baseUrl, api: value.api, ...(keyInput.value ? { apiKey: keyInput.value } : {}), ...(useStored && current ? { providerId: current.id, expectedRevision: current.revision } : {}) })
  try {
    const result = await api<{ models: ProviderDefinition['models'] }>('/api/settings/provider-models', { method: 'POST', body, signal: discoveryController.signal })
    if (!alive || cycle !== epoch) return
    if (baseUrl.value !== value.baseUrl || definition.value.api !== value.api || keyInput.value !== keyAtStart) { modelError.value = '连接信息已经改变。可按新地址重新获取，或继续手填模型。'; return }
    discovered.value = result.models; modelQuery.value = ''; visibleModelCount.value = 16
    feedback.value = result.models.length ? `读到 ${result.models.length} 个模型，点击下方条目加入列表。尚未保存连接。` : '服务商没有返回模型，你仍可手工填写。'
  } catch (cause) { if (alive && cycle === epoch) modelError.value = `${cause instanceof ApiError ? cause.message : '模型列表暂时读取失败。'} 你仍然可以手工填写模型 ID，Key 草稿仍保留。` }
  finally { body = ''; if (alive && cycle === epoch) discovering.value = false }
}
function handleKeys(event: KeyboardEvent) {
  if (event.key === 'Escape') { event.preventDefault(); requestAction('close'); return }
  if (event.key !== 'Tab' || !root.value) return
  const elements = [...root.value.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled),textarea:not(:disabled)')].filter(element => element.offsetParent !== null)
  const first = elements[0], last = elements.at(-1)
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
}
onMounted(() => nextTick(() => root.value?.querySelector<HTMLElement>('button,input')?.focus()))
onUnmounted(() => { alive = false; epoch++; writeController?.abort(); discoveryController?.abort(); checkController?.abort(); keyInput.value = '' })
</script>

<template>
  <div class="connection-editor-backdrop" @keydown="handleKeys">
    <section ref="root" class="connection-editor" role="dialog" aria-modal="true" aria-labelledby="connection-editor-title">
      <header class="connection-editor-header"><div><p class="connection-eyebrow">{{ record ? 'EDIT YOUR CONNECTION' : 'A NEW CONNECTION' }}</p><h2 id="connection-editor-title">{{ record ? '编辑服务商连接' : step === 1 ? '选择一个起点。' : '连接你的模型服务。' }}</h2></div><button type="button" class="connection-icon-button" aria-label="关闭连接编辑" @click="requestAction('close')">×</button></header>
      <template v-if="step === 1"><p class="connection-intro">预设只是模板。你可以为同一个服务商添加多个账号，也可以连接自己的中转或兼容服务。</p><label class="connection-search"><span class="sr-only">搜索模板</span><input v-model="search" type="search" placeholder="搜索服务商模板…" /></label><div class="connection-templates"><button type="button" class="connection-template custom" @click="chooseTemplate()"><span class="connection-template-mark">+</span><strong>自定义连接</strong><small>手动填写地址、协议与模型</small></button><button v-for="preset in templates" :key="preset.id" type="button" class="connection-template" @click="chooseTemplate(preset)"><span class="connection-template-mark">{{ preset.name.slice(0, 1) }}</span><strong>{{ preset.name }}</strong><small>{{ preset.baseUrl }}</small></button></div></template>
      <template v-else>
        <div class="connection-step-row"><span>连接配置</span><button v-if="!record" type="button" :disabled="saving || checking || uncertain || conflict" @click="requestAction('templates')">更换模板</button><span v-else class="connection-muted">只修改这条个人连接</span></div>
        <p v-if="error" class="connection-notice error" role="alert">{{ error }}</p><p v-if="feedback" class="connection-notice" role="status">{{ feedback }}</p>
        <form @submit.prevent="save"><fieldset :disabled="saving || checking || uncertain || conflict"><div class="connection-form-row"><div><label for="connection-name">连接名称</label><input id="connection-name" v-model="definition.name" placeholder="例如：DeepSeek 个人账号" maxlength="80" required /></div><div><label for="connection-api">API 协议</label><select id="connection-api" v-model="definition.api"><option v-for="option in providerApis" :key="option.id" :value="option.id">{{ option.name }}</option></select></div></div><label for="connection-url">Base URL</label><input id="connection-url" v-model="definition.baseUrl" :placeholder="definition.api === 'anthropic-messages' ? 'https://api.example.com' : 'https://api.example.com/v1'" maxlength="2048" required /><p class="connection-help">填写基础地址，不需要加 chat/completions、responses 或 messages。</p><div v-if="urlGuidance" class="connection-notice" role="status"><p>{{ urlGuidance.message }}</p><button v-if="urlGuidance.suggestedBaseUrl" type="button" class="connection-button secondary" @click="definition.baseUrl = urlGuidance.suggestedBaseUrl">使用通用 API 地址</button></div><p v-if="definition.baseUrl && !urlValid" class="connection-error-text">请填写完整的 HTTP(S) 基础地址，不含账号密码、查询参数、片段或反斜杠。</p><div v-if="inferenceUrl" class="connection-endpoints"><span>实际生成地址</span><code>{{ inferenceUrl }}</code><span>模型列表地址</span><code>{{ modelsUrl }}</code></div><div class="connection-label-row"><label for="connection-key">个人 API Key <small>{{ record?.configured ? '留空保留已保存的 Key' : '可稍后填写' }}</small></label></div><div class="connection-password"><input id="connection-key" v-model="keyInput" :type="showKey ? 'text' : 'password'" autocomplete="new-password" autocapitalize="off" :spellcheck="false" maxlength="4096" :placeholder="needsKey ? '目标或协议已改变，请填写新的 Key' : record?.configured ? '旧 Key 不会回显' : '粘贴你的 API Key'" /><button type="button" :aria-label="showKey ? '隐藏新 Key' : '显示新 Key'" @click="showKey = !showKey">{{ showKey ? '隐藏' : '显示' }}</button></div><p class="connection-help">Key 加密保存在服务端，不进入浏览器长期存储；未配置 Key 的连接可以保存，但不能使用 AI。</p><p v-if="needsKey" class="connection-notice">地址或协议已经改变，需要重新填写 Key，防止旧 Key 发往不同目标。</p><p v-if="!keyValid" class="connection-error-text">Key 不能包含空格、换行或非英文字符。</p>
          <div class="connection-model-heading"><div><label>模型列表 <small>{{ definition.models.length }} / 32</small></label><p class="connection-help">模型 ID 可以随时手填；显示名称留空时使用 ID。</p></div><button class="connection-button secondary" type="button" :disabled="!urlValid || !keyValid || discovering" @click="discoverModels">{{ discovering ? '读取中…' : '获取模型' }}</button></div><p class="connection-help">获取模型会主动访问上方列表地址，不生成回答。新 Key 仅保留在当前表单内存，保存或关闭时清空。</p><div class="connection-models"><div v-for="(model, index) in definition.models" :key="index" class="connection-model-row"><input v-model="model.id" :aria-label="`模型 ID ${index + 1}`" placeholder="模型 ID，例如 deepseek-chat" maxlength="200" required /><input v-model="model.name" :aria-label="`模型显示名称 ${index + 1}`" placeholder="显示名称（可选）" maxlength="120" /><button type="button" class="connection-icon-button" :aria-label="`移除模型 ${index + 1}`" :disabled="definition.models.length <= 1" @click="definition.models.splice(index, 1)">×</button></div></div><button type="button" class="connection-add-model" :disabled="definition.models.length >= 32" @click="addModel()">＋ 手工添加模型</button><p v-if="!modelsValid" class="connection-error-text">填写至少一个模型 ID，不能重复，最多 32 个。</p><p v-if="modelError" class="connection-notice error" role="alert">{{ modelError }}</p><div v-if="discovered.length" class="connection-discovered"><label>查找服务商模型<input v-model="modelQuery" type="search" placeholder="搜索模型名称或 ID"/></label><span>{{ matchingModels.length }} 个匹配模型 · 点击加入</span><div><button v-for="model in matchingModels.slice(0,visibleModelCount)" :key="model.id" type="button" :disabled="definition.models.length >= 32 || definition.models.some(item => item.id === model.id)" @click="addModel(model.id, model.name)">{{ model.name || model.id }}<small v-if="model.name && model.name !== model.id"> · {{ model.id }}</small></button></div><button v-if="matchingModels.length > visibleModelCount" type="button" class="connection-button secondary" @click="visibleModelCount += 32">显示更多模型</button></div><div class="connection-save-actions"><button class="connection-button primary" type="submit" :disabled="!canSave">{{ saving ? '保存中…' : '保存连接' }}</button><p>仅保存配置，不测试、不自动设为默认。</p></div></fieldset></form>
        <section v-if="uncertain || conflict" class="connection-reconcile"><h3>先核对这次保存</h3><p>创建编号会保留，读取记录或同名都不能证明 Key 内容一致。</p><button class="connection-button secondary" type="button" :disabled="checking || saving" @click="checkSaved">{{ checking ? '读取中…' : '读取连接列表核对' }}</button><template v-if="checked"><p v-if="found">当前记录：{{ found.name }}<br><code>{{ found.baseUrl }}</code><br>{{ foundMatches ? '公开配置与本次提交一致，Key 内容仍无法核实。' : '公开配置与提交草稿不同，请核对后继续。' }}</p><p v-else>列表暂未返回这个连接编号。</p><button v-if="found" class="connection-button secondary" type="button" @click="viewFound">关闭并查看这条连接</button><button class="connection-button secondary" type="button" @click="continueAfterCheck">保留编号，继续填写</button></template></section>
      </template>
      <section v-if="pendingAction" class="connection-discard" role="alert"><h3>{{ pendingAction === 'templates' ? '更换模板前，清空未保存内容？' : '关闭并丢弃这份草稿？' }}</h3><p>{{ saving || uncertain || conflict ? '请求可能已经送达。关闭不会撤销服务器可能已保存的记录，稍后可以重新读取；Key 输入会被清空。' : '尚未保存的连接配置与 Key 会被清空，已保存的连接不受影响。' }}</p><div><button class="connection-button secondary" type="button" @click="pendingAction = ''">继续编辑</button><button class="connection-button primary" type="button" @click="finishAction(pendingAction)">{{ pendingAction === 'templates' ? '清空并更换' : '丢弃并关闭' }}</button></div></section>
    </section>
  </div>
</template>

<style scoped>
.connection-editor-backdrop{position:fixed;inset:0;z-index:110;display:flex;justify-content:flex-end;background:#18171545;padding:14px}.connection-editor{width:min(100%,48rem);overflow:auto;background:var(--surface,#faf9f5);color:var(--ink,#141413);border:1px solid var(--line,#e6dfd8);border-radius:17px;padding:30px 32px;box-shadow:0 20px 70px #18171520;box-sizing:border-box}.connection-editor *{box-sizing:border-box}.connection-editor-header{display:flex;align-items:flex-start;justify-content:space-between;gap:20px;margin-bottom:24px}.connection-eyebrow{font-size:var(--text-micro);font-weight:600;letter-spacing:2px;color:var(--primary);margin:0 0 10px}.connection-editor h2{font-family:var(--serif,'Songti SC',serif);font-size:var(--text-stat);font-weight:400;line-height:1.5;margin:0}.connection-icon-button{width:2.75rem;min-height:2.75rem;display:grid;place-items:center;border:1px solid var(--line,#e6dfd8);border-radius:8px;background:transparent;color:var(--muted,#6c6a64);font-size:var(--text-title-lg);line-height:1;cursor:pointer;flex-shrink:0}.connection-intro{font-size:var(--text-body);line-height:1.9;color:var(--muted,#6c6a64);margin:0 0 24px}.connection-search input,.connection-editor input,.connection-editor select{display:block;width:100%;min-width:0;border:1px solid var(--line,#e6dfd8);border-radius:8px;padding:11px 12px;min-height:var(--control-height);background:var(--surface,#faf9f5);color:var(--ink,#141413);font:inherit;font-size:var(--text-body)}.connection-search{display:block;margin-bottom:20px}.connection-templates{display:grid;grid-template-columns:1fr 1fr;gap:12px}.connection-template{display:flex;align-items:flex-start;flex-direction:column;gap:9px;border:1px solid var(--line,#e6dfd8);border-radius:12px;background:var(--surface,#faf9f5);color:var(--ink,#141413);padding:20px;text-align:left;cursor:pointer;min-height:158px}.connection-template.custom{background:var(--soft,#f5f0e8)}.connection-template-mark{font-family:Georgia,serif;font-size:var(--text-title-lg);color:#a9583e;margin-bottom:5px}.connection-template strong{font-size:var(--text-body);font-weight:500}.connection-template small{font-size:var(--text-secondary);line-height:1.7;color:var(--muted,#6c6a64);overflow-wrap:anywhere}.connection-step-row{display:flex;align-items:center;justify-content:space-between;border-bottom:1px solid var(--line,#e6dfd8);padding-bottom:15px;margin-bottom:24px;font-size:var(--text-secondary)}.connection-step-row button{border:0;background:transparent;color:#a9583e;font:inherit;cursor:pointer;font-size:var(--text-control);min-height:2.75rem}.connection-muted{color:var(--muted,#6c6a64);font-size:var(--text-secondary)}.connection-editor fieldset{margin:0;padding:0;border:0;min-width:0}.connection-editor fieldset:disabled{opacity:.65}.connection-editor label{display:block;font-size:var(--text-control);font-weight:500;margin:0 0 8px}.connection-form-row{display:grid;grid-template-columns:1fr 1fr;gap:15px;margin-bottom:22px}.connection-help{font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64);margin:8px 0 0}.connection-endpoints{display:grid;gap:6px;background:var(--soft,#f5f0e8);border:1px solid var(--line,#e6dfd8);border-radius:8px;padding:13px;margin:13px 0 22px;font-size:var(--text-caption);color:var(--muted,#6c6a64)}.connection-endpoints code{font-size:var(--text-secondary);color:var(--ink,#141413);overflow-wrap:anywhere;line-height:1.7}.connection-endpoints code+span{margin-top:5px}.connection-label-row{display:flex;align-items:center;justify-content:space-between;margin:23px 0 0}.connection-editor label small{font-size:var(--text-secondary);color:var(--muted,#6c6a64);font-weight:400;margin-left:7px}.connection-password{display:flex;border:1px solid var(--line,#e6dfd8);border-radius:8px;overflow:hidden}.connection-password input{border:0;border-radius:0;font-family:ui-monospace,monospace}.connection-password button{border:0;background:transparent;color:var(--muted,#6c6a64);font:inherit;font-size:var(--text-control);min-width:48px;cursor:pointer}.connection-model-heading{display:flex;align-items:center;justify-content:space-between;gap:16px;margin-top:28px}.connection-model-heading label{margin:0}.connection-model-heading .connection-help{margin-top:5px}.connection-models{display:grid;gap:8px;margin-top:15px}.connection-model-row{display:grid;grid-template-columns:1fr 1fr auto;gap:8px;align-items:center}.connection-model-row input{font-size:var(--text-body)}.connection-model-row .connection-icon-button{min-height:44px}.connection-add-model{border:0;background:transparent;color:#a9583e;font:inherit;font-size:var(--text-control);padding:12px 0;cursor:pointer;min-height:2.75rem}.connection-button{display:inline-flex;align-items:center;justify-content:center;gap:8px;border:1px solid var(--line,#e6dfd8);border-radius:8px;min-height:2.75rem;padding:9px 14px;font:inherit;font-size:var(--text-control);font-weight:500;cursor:pointer;flex-shrink:0}.connection-button.primary{color:#fff;background:#a9583e;border-color:#a9583e}.connection-button.secondary{color:var(--ink,#141413);background:var(--surface,#faf9f5)}.connection-editor button:disabled{opacity:.5;cursor:not-allowed}.connection-editor input:focus-visible,.connection-editor select:focus-visible,.connection-editor button:focus-visible{outline:2px solid #a9583e;outline-offset:3px}.connection-notice{font-size:var(--text-secondary);line-height:1.9;padding:12px 14px;margin:14px 0;background:var(--soft,#f5f0e8);border:1px solid var(--line,#e6dfd8);border-radius:9px;overflow-wrap:anywhere}.connection-notice.error{border-color:#a43b3633;background:#a43b3607}.connection-error-text{font-size:var(--text-secondary);line-height:1.8;color:#a43b36;margin:8px 0}.connection-discovered{padding:13px;border:1px solid var(--line,#e6dfd8);border-radius:9px;margin:8px 0 18px;color:var(--muted,#6c6a64);font-size:var(--text-secondary)}.connection-discovered>div{display:flex;flex-wrap:wrap;gap:7px;margin-top:10px}.connection-discovered button{border:1px solid var(--line,#e6dfd8);border-radius:6px;padding:5px 8px;background:var(--surface,#faf9f5);color:var(--ink,#141413);font:inherit;cursor:pointer;overflow-wrap:anywhere;font-size:var(--text-control);min-height:2.75rem}.connection-save-actions{display:flex;align-items:center;gap:16px;border-top:1px solid var(--line,#e6dfd8);padding-top:22px;margin-top:20px}.connection-save-actions p{font-size:var(--text-secondary);line-height:1.8;color:var(--muted,#6c6a64);margin:0}.connection-reconcile,.connection-discard{background:var(--soft,#f5f0e8);border:1px solid var(--line,#e6dfd8);border-radius:12px;padding:18px;margin-top:20px}.connection-reconcile h3,.connection-discard h3{font-size:var(--text-body);font-weight:500;margin:0 0 10px}.connection-reconcile p,.connection-discard p{font-size:var(--text-secondary);line-height:1.9;color:var(--muted,#6c6a64);margin:8px 0 14px}.connection-reconcile code{overflow-wrap:anywhere}.connection-reconcile button{margin:0 7px 7px 0}.connection-discard>div{display:flex;gap:10px;flex-wrap:wrap}.sr-only{position:absolute;width:1px;height:1px;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap}@media(max-width:680px){.connection-editor-backdrop{padding:0}.connection-editor{border-radius:0;padding:24px 20px}.connection-editor h2{font-size:var(--text-dialog)}.connection-form-row{grid-template-columns:1fr}.connection-templates{gap:10px}.connection-template{padding:16px}.connection-model-row{grid-template-columns:minmax(0,1fr) 38px}.connection-model-row input:nth-child(2){grid-column:1;grid-row:2}.connection-model-row button{grid-column:2;grid-row:1 / 3}.connection-save-actions{align-items:flex-start;flex-direction:column;gap:9px}}
</style>
