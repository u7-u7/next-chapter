<script setup lang="ts">
import PrepareApplication from './PrepareApplication.vue'
import { computed, onUnmounted, ref, watch } from 'vue'
import { Download, History, LoaderCircle, RefreshCw, Upload, PencilLine, X } from '@lucide/vue'
import type { RagDocument } from '../../../shared/contracts'
import type { DocumentVersion } from '../../../shared/document-versions'
import { api, downloadFile, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'

const props = defineProps<{ document: RagDocument; kind: 'resume' | 'job'; currentText: string; requestedVersion?: string }>()
const emit = defineEmits<{ changed: []; versionViewed: [versionId: string] }>()
const versions = ref<DocumentVersion[]>([]), loading = ref(false), error = ref(''), feedback = ref(''), busy = ref(false)
const versionId = ref(''), historyText = ref(''), textLoading = ref(false), textError = ref(''), downloading = ref('')
const editor = ref<'' | 'file' | 'text'>(''), draft = ref(''), file = ref<File | null>(null), consent = ref(false), requestKey = ref(''), expectedRevision = ref(0)
const selected = computed(() => versions.value.find(version => version.id === versionId.value)), current = computed(() => versions.value.find(version => version.isCurrent))
const canReprocess = computed(() => current.value && (!current.value.extraction || !['queued', 'running'].includes(current.value.extraction.status)) && (!current.value.extraction || current.value.extraction.status === 'succeeded' || current.value.extraction.retryable))
let alive = true, historyController: AbortController | undefined, textController: AbortController | undefined, retryKey = '', retryBasis = ''
const endpoint = (suffix = '') => `/api/documents/${encodeURIComponent(props.document.id)}${suffix}?kind=${props.kind}`
async function load() {
  historyController?.abort(); const controller = new AbortController(); historyController = controller; loading.value = true; error.value = ''
  try {
    const result = await api<{ document: RagDocument; versions: DocumentVersion[] }>(endpoint('/versions'), { signal: controller.signal })
    if (!alive || controller.signal.aborted) return
    versions.value = result.versions
    if (result.document.versionId !== props.document.versionId || result.document.revision !== props.document.revision) emit('changed')
    if (props.requestedVersion) versionId.value = props.requestedVersion
    else if (!versions.value.some(version => version.id === versionId.value)) versionId.value = result.document.versionId
  } catch (cause) { if (alive && !controller.signal.aborted) error.value = errorMessage(cause) }
  finally { if (alive && !controller.signal.aborted) loading.value = false }
}
async function readVersion() {
  textController?.abort(); historyText.value = ''; textError.value = ''; textLoading.value = false
  if (!versionId.value) return
  const controller = new AbortController(); textController = controller; textLoading.value = true
  try {
    const result = await api<{ text: string; versionId: string }>(endpoint(`/versions/${encodeURIComponent(versionId.value)}/text`), { signal: controller.signal })
    if (alive && !controller.signal.aborted) historyText.value = result.text
  } catch (cause) { if (alive && !controller.signal.aborted) textError.value = errorMessage(cause) }
  finally { if (alive && !controller.signal.aborted) textLoading.value = false }
}
function begin(mode: 'file' | 'text') {
  editor.value = mode; draft.value = historyText.value || props.currentText; file.value = null; consent.value = false; requestKey.value = crypto.randomUUID(); expectedRevision.value = props.document.revision; error.value = ''; feedback.value = ''
}
function close() { if (busy.value || !window.confirm('放弃尚未保存的新版本？')) return; editor.value = ''; file.value = null; draft.value = ''; consent.value = false }
async function save() {
  if (busy.value || !consent.value) return
  if (editor.value === 'file' && (!file.value || !file.value.size || file.value.size > 10 * 1024 * 1024 || !/\.(pdf|docx)$/i.test(file.value.name))) { error.value = '请选择非空、最大 10 MiB 的 PDF / DOCX。'; return }
  if (editor.value === 'text' && (!draft.value.trim() || draft.value.length > (props.kind === 'job' ? 20000 : 100000) || draft.value.split('\n').length > 2000)) { error.value = '请填写非空的校正文字，并控制在允许长度及 2000 行以内。'; return }
  busy.value = true; error.value = ''; feedback.value = ''
  try {
    let result: RagDocument
    const fields = { title: props.document.title, company: props.document.company, expectedRevision: expectedRevision.value, requestKey: requestKey.value, confirmIndex: true }
    if (editor.value === 'file' && file.value) {
      const body = new FormData(); body.set('file', file.value); for (const [key, value] of Object.entries(fields)) body.set(key, String(value))
      result = await api<RagDocument>(endpoint('/versions'), { method: 'POST', body })
    } else result = await api<RagDocument>(endpoint('/text-versions'), { method: 'POST', body: JSON.stringify({ ...fields, text: draft.value }) })
    if (!alive) return
    feedback.value = result.status === 'ready' ? '新版本已保存并建立个人索引，旧版本仍可回看。' : `新版本原件已保存，处理尚未完成。${result.error || '请读取版本记录核对。'}`
    editor.value = ''; file.value = null; draft.value = ''; consent.value = false; versionId.value = ''; emit('changed'); await load()
  } catch (cause) { if (alive) { const message = `${errorMessage(cause)} 输入与本次操作编号仍保留；网络结果不确定时可先刷新历史核对。`; await load(); if (alive) error.value = message } }
  finally { if (alive) busy.value = false }
}
async function reprocess() {
  const version = current.value
  if (!version || busy.value || !window.confirm('重新处理这个版本，并在成功后建立其个人检索索引？不会调用生成模型。')) return
  const basis = JSON.stringify([props.document.id, props.document.revision, version.id, version.extraction?.id])
  if (retryBasis !== basis) { retryBasis = basis; retryKey = crypto.randomUUID() }
  busy.value = true; error.value = ''; feedback.value = ''
  try {
    const body = { versionId: version.id, expectedRevision: props.document.revision, requestKey: retryKey, confirmIndex: true, ...(version.extraction?.retryable ? { extractionRunId: version.extraction.id } : {}) }
    const result = await api<RagDocument>(endpoint('/reprocess'), { method: 'POST', body: JSON.stringify(body) })
    if (!alive) return
    feedback.value = result.status === 'ready' ? '处理和个人索引已就绪。' : '处理仍未就绪，请核对版本状态。'; emit('changed'); await load()
  } catch (cause) { if (alive) { const message = errorMessage(cause); await load(); if (alive) { error.value = message; emit('changed') } } }
  finally { if (alive) busy.value = false }
}
async function download(version: DocumentVersion) {
  downloading.value = version.id; error.value = ''
  try { await downloadFile(endpoint(`/versions/${encodeURIComponent(version.id)}/download`), version.fileName || `version-${version.number}.txt`) }
  catch (cause) { if (alive) error.value = errorMessage(cause) }
  finally { if (alive) downloading.value = '' }
}
watch(() => [props.document.id, props.document.versionId, props.document.status], load, { immediate: true })
watch(() => props.requestedVersion, value => { versionId.value = value || props.document.versionId })
watch(versionId, readVersion)
onUnmounted(() => { alive = false; historyController?.abort(); textController?.abort(); versions.value = []; historyText.value = ''; draft.value = ''; file.value = null })
</script>

<template>
  <section class="document-versions"><div class="card-heading"><div><h3><History :size="17"/>版本与恢复</h3><p>旧原件不覆盖。后续优化使用当前版本，历史文字在这里单独核对。</p></div><button class="icon-button" aria-label="刷新版本记录" :disabled="loading || busy" @click="load"><RefreshCw :size="16" :class="{ spin: loading }"/></button></div>
    <p v-if="error" class="error" role="alert">{{ error }}</p><p v-if="feedback" class="success" role="status">{{ feedback }}</p>
    <div class="version-actions"><button class="button secondary small" :disabled="busy || !!editor" @click="begin('file')"><Upload :size="14"/>上传新版本</button><button class="button secondary small" :disabled="busy || !!editor" @click="begin('text')"><PencilLine :size="14"/>人工校正为新版本</button><button class="button secondary small" :disabled="busy || !canReprocess" @click="reprocess"><RefreshCw :size="14"/>重试处理 / 索引</button></div>
    <p v-if="busy" class="notice" role="status">正在保存或处理。离开页面不会撤销已发出的操作，之后可回版本记录核对。</p>
    <form v-if="editor" class="version-editor" @submit.prevent="save"><div class="card-heading"><strong>{{ editor === 'file' ? '追加新原件' : '校正文字，形成新版本' }}</strong><button type="button" class="icon-button" aria-label="关闭新版本表单" :disabled="busy" @click="close"><X :size="16"/></button></div>
      <template v-if="editor === 'file'"><label>新原件（PDF / DOCX，最大 10 MiB）<input type="file" accept=".pdf,.docx" :disabled="busy" @change="file = ($event.target as HTMLInputElement).files?.[0] || null; consent = false"/></label></template>
      <template v-else><p class="fine-print">{{ selected ? `以第 ${selected.number} 版文字作为草稿，保存将追加为新的当前版本。` : '' }}{{ kind === 'resume' ? '简历校正文字会生成一个新的 DOCX 原件，再真实提取并建立索引；原 PDF / DOCX 保留。' : '保存为新的岗位文字版本，旧文字与文件仍保留。' }}这是人工提供内容，请逐项核实。</p><textarea v-model="draft" :maxlength="kind === 'job' ? 20000 : 100000" rows="12" :disabled="busy" aria-label="人工校正文字" @input="consent = false"/></template>
      <label class="consent"><input v-model="consent" type="checkbox" :disabled="busy"/><span>已核对新内容，同意保存新版本并建立仅个人可用的检索索引。不发送给 AI。</span></label><button class="button" type="submit" :disabled="busy || !consent"><LoaderCircle v-if="busy" class="spin" :size="14"/>保存新版本</button>
    </form>
    <p v-if="loading && !versions.length" class="fine-print">正在读取版本记录…</p>
    <label v-if="versions.length" class="field">查看版本<select v-model="versionId" :disabled="busy" @change="emit('versionViewed', versionId)"><option v-if="versionId && !selected" :value="versionId">指定历史版本（暂不可核对）</option><option v-for="version in versions" :key="version.id" :value="version.id">第 {{ version.number }} 版{{ version.isCurrent ? ' · 当前' : ' · 历史' }} · {{ formatDate(version.createdAt) }}</option></select></label>
    <template v-if="selected"><strong>{{ selected.title }} · 第 {{ selected.number }} 版{{ selected.isCurrent ? '（当前）' : '（历史，只读核对）' }}</strong><div class="version-summary"><span>{{ selected.sourceKind === 'manual' ? '人工文字' : selected.fileName || '文件原件' }}</span><button class="text-button" :disabled="!!downloading" @click="download(selected)"><Download :size="14"/>{{ downloading === selected.id ? '核验与下载中…' : '下载这一版原件' }}</button></div><p v-if="selected.extraction?.error" class="notice">{{ selected.extraction.error }}{{ selected.extraction.retryable ? ' 可以明确重试。' : ' 可上传新原件或人工校正为新版本。' }}</p></template><p v-if="textLoading" class="fine-print">正在核对这一版文字…</p><p v-else-if="textError" class="notice">{{ textError }}</p><template v-else-if="selected"><PrepareApplication v-if="kind==='resume' && !selected.isCurrent" :text="historyText"/><pre class="version-text">{{ historyText }}</pre></template>
  </section>
</template>

<style scoped>
.document-versions{border-top:1px solid var(--line);margin-top:24px;padding-top:22px}.document-versions h3{display:flex;align-items:center;gap:8px;font-size:var(--text-title-sm)}.version-actions,.version-summary{display:flex;align-items:center;flex-wrap:wrap;gap:10px}.version-actions{margin:14px 0}.version-editor{margin:18px 0;padding:16px;background:var(--soft);border:1px solid var(--line);border-radius:8px}.version-editor textarea{width:100%;font:inherit}.version-summary{justify-content:space-between;font-size:var(--text-control);color:var(--muted)}.version-summary>span{overflow-wrap:anywhere}.version-summary button{display:flex;gap:5px;align-items:center}.version-text{font:inherit;font-size:var(--text-body);line-height:1.8;white-space:pre-wrap;overflow-wrap:anywhere;max-height:420px;overflow:auto;background:var(--soft);padding:14px;border-radius:8px;margin-top:12px}
</style>
