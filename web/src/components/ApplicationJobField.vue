<script setup lang="ts">
import { computed, onUnmounted, ref, useId, watch } from 'vue'
import { FileText, FolderOpen, Upload, Download, RefreshCw, ArrowUpRight, LoaderCircle, X, Link2 } from '@lucide/vue'
import type { ApplicationOrigin } from '../../../shared/application-tracker'
import type { RagDocument } from '../../../shared/contracts'
import { api, downloadFile, errorMessage, ApiError } from '../lib/api'

const props = defineProps<{ documentId: string | null; origin: ApplicationOrigin | null; file: File | null; added: RagDocument | null; disabled: boolean }>()
const emit = defineEmits<{ 'update:documentId': [value: string | null]; file: [value: File | null] }>()
const id = useId(), input = ref<HTMLInputElement | null>(null), expanded = ref(false)
const documents = ref<RagDocument[]>([]), records = ref<Record<string, RagDocument>>({}), lookupErrors = ref<Record<string, string>>({})
const listLoading = ref(false), listLoaded = ref(false), listError = ref(''), fileError = ref(''), downloadError = ref(''), downloading = ref('')
const reading = ref(new Set<string>()), originId = computed(() => props.origin?.documentId || null)
const selected = computed(() => props.documentId ? records.value[props.documentId] || (props.added?.id === props.documentId ? props.added : null) : null)
const source = computed(() => originId.value ? records.value[originId.value] : null)
const hasSelectedInList = computed(() => documents.value.some(item => item.id === props.documentId))
const statusLabels: Record<RagDocument['status'], string> = { stored: '原件已保存，索引尚未就绪', processing: '正在处理个人检索索引', ready: '个人资料已就绪', failed: '原件已保存，处理未完成' }
const inputBlocked = computed(() => props.disabled || !!downloading.value)
let alive = true, listController: AbortController | undefined, downloadController: AbortController | undefined
const lookups = new Map<string, AbortController>()

function jobLink(documentId: string) { return { path: '/jobs', query: { document: documentId } } }
function sizeLabel(value: number) { return value >= 1024 * 1024 ? `${(value / 1024 / 1024).toFixed(2)} MiB` : `${Math.max(1, Math.ceil(value / 1024))} KiB` }
async function readDocument(documentId: string, force = false) {
  if (!alive || !documentId || (!force && (lookups.has(documentId) || records.value[documentId]))) return
  lookups.get(documentId)?.abort(); const controller = new AbortController(); lookups.set(documentId, controller)
  reading.value.add(documentId); lookupErrors.value = { ...lookupErrors.value, [documentId]: '' }
  try {
    const result = await api<RagDocument>(`/api/documents/${encodeURIComponent(documentId)}?kind=job`, { signal: controller.signal })
    if (!alive || controller.signal.aborted) return
    if (result.id !== documentId || result.kind !== 'job') throw new ApiError('invalid_job_document', 502, '岗位资料返回内容未通过核对，请重新读取。')
    records.value = { ...records.value, [documentId]: result }
  } catch (cause) { if (alive && !controller.signal.aborted) lookupErrors.value = { ...lookupErrors.value, [documentId]: errorMessage(cause) } }
  finally {
    if (lookups.get(documentId) === controller) { lookups.delete(documentId); reading.value.delete(documentId) }
  }
}
async function loadList() {
  if (!alive || listLoading.value) return
  listController?.abort(); listController = new AbortController(); const controller = listController
  listLoading.value = true; listError.value = ''
  try {
    const result = await api<{ documents: RagDocument[] }>('/api/documents?kind=job', { signal: controller.signal })
    if (!alive || controller.signal.aborted) return
    documents.value = result.documents; listLoaded.value = true
    // A bounded list is not proof that an existing association is absent.
    if (props.documentId) void readDocument(props.documentId)
    if (originId.value) void readDocument(originId.value)
  } catch (cause) { if (alive && !controller.signal.aborted) listError.value = errorMessage(cause) }
  finally { if (alive && !controller.signal.aborted) listLoading.value = false }
}
function toggle(event: Event) {
  expanded.value = (event.currentTarget as HTMLDetailsElement).open
  if (!expanded.value) return
  if (!listLoaded.value && !listLoading.value) void loadList()
  if (originId.value) void readDocument(originId.value)
}
function clearFile() { if (inputBlocked.value) return; if (input.value) input.value.value = ''; fileError.value = ''; emit('file', null) }
function chooseDocument(event: Event) {
  const target = event.target as HTMLSelectElement
  if (inputBlocked.value) { target.value = props.documentId || ''; return }
  if (props.file) clearFile()
  emit('update:documentId', target.value || null)
}
function restoreSource() {
  if (inputBlocked.value || !source.value || !originId.value) return
  if (props.file) clearFile()
  emit('update:documentId', originId.value)
}
function chooseFile(event: Event) {
  const target = event.target as HTMLInputElement, file = target.files?.[0]
  if (inputBlocked.value || !file) return
  if (!/\.(pdf|docx)$/i.test(file.name) || file.size < 1 || file.size > 10 * 1024 * 1024) {
    fileError.value = '请选择非空、最大 10 MiB 的 PDF 或 DOCX 文件。已有的关联或文件选择没有被清除。'; target.value = ''; return
  }
  fileError.value = ''; emit('file', file)
}
async function download(document: RagDocument) {
  if (inputBlocked.value || !document.fileName) return
  downloadController?.abort(); downloadController = new AbortController(); const controller = downloadController
  downloading.value = document.id; downloadError.value = ''
  try { await downloadFile(`/api/jobs/${encodeURIComponent(document.id)}/attachment`, document.fileName, { signal: controller.signal }) }
  catch (cause) { if (alive && !controller.signal.aborted) downloadError.value = errorMessage(cause) }
  finally { if (alive && !controller.signal.aborted) downloading.value = '' }
}
watch(() => props.documentId, value => { downloadError.value = ''; if (value) void readDocument(value) }, { immediate: true })
watch(originId, value => { if (value && expanded.value) void readDocument(value) })
watch(() => props.added, value => { if (value && expanded.value) void readDocument(value.id, true) })
onUnmounted(() => {
  alive = false; listController?.abort(); downloadController?.abort(); for (const controller of lookups.values()) controller.abort(); lookups.clear()
  documents.value = []; records.value = {}; lookupErrors.value = {}; reading.value.clear(); fileError.value = ''; downloadError.value = ''
})
</script>

<template>
  <details class="application-job-field" @toggle="toggle"><summary><FileText :size="19"/><span>岗位原文与附件<small>关联个人目标岗位，或保存时上传文件</small></span><span v-if="file" class="job-field-state">有待保存文件</span><span v-else-if="documentId" class="job-field-state">已有关联</span></summary>
    <div class="job-field-content"><p class="job-field-intro">保存记录时，所选文件会存入你的目标岗位，并建立个人检索索引。</p>
      <div class="job-field-label-row"><label :for="`${id}-document`">关联已有的个人目标岗位</label><button type="button" class="text-button" :disabled="listLoading || inputBlocked" @click="loadList"><RefreshCw :size="15" :class="{ spin: listLoading }"/>{{ listLoading ? '正在读取' : '刷新列表' }}</button></div>
      <select :id="`${id}-document`" :value="documentId || ''" :disabled="inputBlocked || (listLoading && !listLoaded)" @change="chooseDocument"><option value="">不新增关联</option><option v-if="documentId && !hasSelectedInList" :value="documentId">{{ selected?.title || '当前已关联的岗位资料（单独核对中）' }}</option><option v-for="document in documents" :key="document.id" :value="document.id">{{ document.title }}{{ document.company ? ` · ${document.company}` : '' }}{{ document.status !== 'ready' ? '（索引尚未就绪）' : '' }}</option></select>
      <p v-if="listError" class="error" role="alert">{{ listError }} 已有关联保留，不会因列表未读取或未列出而自动清除。</p><p v-else class="job-field-help">列表可能没有列出全部历史资料，当前关联会按编号单独核对。<RouterLink to="/jobs" target="_blank" rel="noopener noreferrer">在个人目标岗位中查找 <ArrowUpRight :size="14"/></RouterLink></p>
      <section v-if="documentId" class="job-document-card" aria-label="当前关联的岗位资料"><header><span>当前关联</span><button type="button" class="icon-button" aria-label="重新读取关联岗位资料" :disabled="reading.has(documentId) || inputBlocked" @click="readDocument(documentId, true)"><RefreshCw :size="16" :class="{ spin: reading.has(documentId) }"/></button></header><div v-if="selected"><strong>{{ selected.title }}</strong><p class="job-document-status" :class="{ ready: selected.status === 'ready', failed: selected.status === 'failed' }">{{ statusLabels[selected.status] }}</p><p v-if="selected.error" class="error" role="alert">{{ selected.error }}</p><p v-if="selected.fileName" class="job-document-filename">{{ selected.fileName }}</p><div class="job-document-actions"><RouterLink :to="jobLink(documentId)" target="_blank" rel="noopener noreferrer">打开个人岗位资料<ArrowUpRight :size="15"/></RouterLink><button v-if="selected.fileName" type="button" class="button secondary small" :disabled="inputBlocked" @click="download(selected)"><LoaderCircle v-if="downloading === selected.id" class="spin" :size="16"/><Download v-else :size="16"/>下载岗位原件</button></div></div><p v-else-if="reading.has(documentId)" class="job-field-help" role="status">正在核对这份已关联资料…</p><p v-if="lookupErrors[documentId]" class="error" role="alert">{{ lookupErrors[documentId] }} 关联编号仍保留，请核对后决定是否更换。</p></section>
      <section v-if="originId && originId !== documentId" class="job-source-association"><div><Link2 :size="17"/><span>这条记录的来源个人岗位<strong>{{ source?.title || '来源资料待核对' }}</strong></span></div><div class="job-document-actions"><RouterLink v-if="source" :to="jobLink(originId)" target="_blank" rel="noopener noreferrer">打开来源 JD<ArrowUpRight :size="15"/></RouterLink><button type="button" class="button secondary small" :disabled="inputBlocked || !source || reading.has(originId)" @click="restoreSource">使用来源目标</button></div><p v-if="lookupErrors[originId]" class="error" role="alert">{{ lookupErrors[originId] }} <button type="button" class="text-button" :disabled="inputBlocked || reading.has(originId)" @click="readDocument(originId, true)">重新核对来源</button></p></section>
      <div class="job-file-choice"><label :for="`${id}-file`"><Upload :size="19"/>或者，选择岗位文件</label><input :id="`${id}-file`" ref="input" type="file" accept=".pdf,.docx,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document" :disabled="inputBlocked" @change="chooseFile"/><p class="job-field-help">PDF / DOCX，非空且最大 10 MiB。选择文件仅保存在当前表单内存；保存时会上传到你的个人目标岗位并建立私有检索索引，已有资料不被覆盖。</p><div v-if="file" class="job-pending-file"><FileText :size="21"/><div><strong>{{ file.name }}</strong><span>{{ sizeLabel(file.size) }} · {{ added ? '上传回执见下方，最终关联以保存记录为准' : '保留在当前表单，保存时处理' }}</span></div><button type="button" class="icon-button" aria-label="清除待保存的岗位文件" :disabled="inputBlocked" @click="clearFile"><X :size="17"/></button></div><p v-if="fileError" class="error" role="alert">{{ fileError }}</p></div>
      <section v-if="added" class="job-upload-result" :class="{ 'not-ready': added.status !== 'ready' }" aria-label="本次岗位文件上传结果"><header><FolderOpen :size="18"/><strong>本次上传已返回个人资料记录</strong></header><p>{{ added.title }}</p><p class="job-document-status" :class="{ ready: added.status === 'ready', failed: added.status === 'failed' }">{{ statusLabels[added.status] }}</p><p v-if="added.error" class="error" role="alert">{{ added.error }}</p><p v-if="added.status !== 'ready'" class="job-field-help">原件可以下载，文字检索尚未就绪。</p><div class="job-document-actions"><RouterLink :to="jobLink(added.id)" target="_blank" rel="noopener noreferrer">打开这份个人岗位资料<ArrowUpRight :size="15"/></RouterLink><button v-if="added.fileName" type="button" class="button secondary small" :disabled="inputBlocked" @click="download(added)"><LoaderCircle v-if="downloading === added.id" class="spin" :size="16"/><Download v-else :size="16"/>下载已保存的岗位原件</button></div></section>
      <p v-if="downloadError" class="error" role="alert">{{ downloadError }}</p><p class="job-field-privacy">资料保留在当前账号的个人空间。关联或上传资料不会自动调用模型，发送给 AI 前仍需你另行选择并确认。</p>
    </div>
  </details>
</template>

<style scoped>
.application-job-field{min-width:0;max-width:100%;border:1px solid var(--line);border-radius:9px;background:var(--canvas);margin:1.25rem 0}.application-job-field>summary{display:flex;align-items:center;gap:.75rem;padding:1rem;font-size:var(--text-body);color:var(--ink);min-height:3rem}.application-job-field>summary>svg{color:var(--accent)}.application-job-field>summary>span:first-of-type{min-width:0;flex:1}.application-job-field>summary small{display:block;font-size:var(--text-secondary);color:var(--muted);line-height:1.7;margin-top:.25rem}.job-field-state{font-size:var(--text-secondary);color:var(--primary);white-space:nowrap}.job-field-content{padding:0 1.125rem 1.125rem;min-width:0}.job-field-intro{color:var(--muted);font-size:var(--text-secondary);line-height:1.85;margin:0 0 1rem}.job-field-label-row{display:flex;align-items:center;justify-content:space-between;gap:1rem}.job-field-label-row>label{font-size:var(--text-control);font-weight:500}.job-field-label-row>.text-button{display:flex;gap:.5rem;align-items:center;font-size:var(--text-control);flex-shrink:0}.job-field-content>select{width:100%;min-width:0;max-width:100%;min-height:3rem;border:1px solid var(--line);border-radius:7px;background:var(--surface);padding:.625rem .75rem;font-size:var(--text-body);line-height:1.7}.job-field-help{color:var(--muted);font-size:var(--text-secondary);line-height:1.85;margin:.625rem 0 .875rem;overflow-wrap:anywhere}.job-field-help>a{display:inline-flex;align-items:center;gap:.25rem;color:var(--primary);padding:.25rem 0}.job-document-card{border:1px solid var(--line);border-radius:8px;background:var(--surface);padding:.875rem 1rem;margin:1rem 0;min-width:0}.job-document-card>header{display:flex;align-items:center;justify-content:space-between;gap:.75rem;color:var(--muted);font-size:var(--text-secondary);margin-bottom:.25rem}.job-document-card strong{display:block;font-size:var(--text-body);font-weight:500;line-height:1.75;overflow-wrap:anywhere}.job-document-status{font-size:var(--text-secondary);line-height:1.8;color:var(--muted);margin:.5rem 0}.job-document-status.ready{color:var(--success)}.job-document-status.failed{color:var(--danger)}.job-document-filename{font-size:var(--text-body);line-height:1.75;color:var(--ink);overflow-wrap:anywhere;margin:.5rem 0}.job-document-actions{display:flex;align-items:center;gap:1rem;justify-content:space-between;flex-wrap:wrap;margin-top:.75rem}.job-document-actions>a{display:flex;align-items:center;gap:.375rem;min-height:2.75rem;color:var(--primary);font-size:var(--text-control)}.job-source-association{display:flex;align-items:center;gap:.875rem;flex-wrap:wrap;border:1px dashed #cabdaa;border-radius:8px;padding:.875rem 1rem;margin:1rem 0}.job-source-association>div{display:flex;align-items:flex-start;gap:.625rem;flex:1;min-width:0;font-size:var(--text-secondary);color:var(--muted)}.job-source-association svg{color:var(--accent);margin-top:.125rem}.job-source-association strong{display:block;color:var(--ink);font-size:var(--text-body);font-weight:500;margin-top:.25rem;overflow-wrap:anywhere}.job-source-association>.error{width:100%;margin:.25rem 0 0}.job-file-choice{border-top:1px solid var(--line);padding-top:1.125rem;margin-top:1.25rem;min-width:0}.job-file-choice>label{display:flex;align-items:center;gap:.625rem;font-size:var(--text-control);font-weight:500;margin-bottom:.75rem}.job-file-choice>label>svg{color:var(--accent)}.job-file-choice>input{display:block;width:100%;max-width:100%;min-height:3rem;border:1px solid var(--line);border-radius:8px;background:var(--surface);padding:.625rem;font-size:var(--text-body);overflow:hidden}.job-pending-file{display:flex;align-items:flex-start;gap:.75rem;border:1px solid var(--line);border-radius:8px;padding:.875rem 1rem;background:var(--surface);margin:.75rem 0}.job-pending-file>svg{color:var(--accent);margin-top:.25rem}.job-pending-file>div{flex:1;min-width:0}.job-pending-file strong{display:block;font-size:var(--text-body);font-weight:500;overflow-wrap:anywhere}.job-pending-file span{display:block;font-size:var(--text-secondary);color:var(--muted);margin-top:.25rem;line-height:1.8}.job-upload-result{border:1px solid #d4dfcd;border-radius:8px;background:#f2f5ee;padding:1rem;margin:1rem 0}.job-upload-result.not-ready{border-color:var(--line);background:var(--soft)}.job-upload-result.not-ready>header{color:var(--ink)}.job-upload-result>header{display:flex;align-items:center;gap:.625rem;color:var(--success)}.job-upload-result>header>strong{font-size:var(--text-control);font-weight:500}.job-upload-result>p:first-of-type{font-size:var(--text-body);margin:.625rem 0 0;overflow-wrap:anywhere}.job-field-privacy{font-size:var(--text-secondary);color:var(--muted);line-height:1.85;margin:1rem 0 0}.application-job-field .error{font-size:var(--text-secondary);line-height:1.8}.application-job-field .error>.text-button{font-size:var(--text-control)}
@media(max-width:600px){.application-job-field>summary{padding:.875rem;gap:.625rem;flex-wrap:wrap}.job-field-state{margin-left:1.875rem}.job-field-content{padding:0 .875rem .875rem}.job-field-label-row{gap:.5rem;align-items:flex-start;flex-direction:column;margin-bottom:.625rem}.job-field-label-row>.text-button{min-height:2.5rem}.job-document-card,.job-upload-result{padding:.875rem}.job-document-actions{align-items:stretch;gap:.5rem;flex-direction:column}.job-document-actions>.button{width:100%}.job-source-association{padding:.875rem}.job-source-association>.button{width:100%}.job-pending-file{padding:.75rem;gap:.5rem}.job-pending-file>svg{display:none}.job-file-choice>input{font-size:var(--text-control)}}
</style>
