<script setup lang="ts">
import CareerDeletionImpact from '../../components/career/CareerDeletionImpact.vue'
import { computed, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue'
import { onBeforeRouteLeave, useRoute } from 'vue-router'
import { createCareerJob, deleteCareerDocument, downloadCareerResume, getCareerDocument, listCareerDocuments, updateCareerJob, uploadCareerResume, uploadCareerJobFile, downloadCareerJobFile } from '@/api/career'
import type { CareerDocument, CareerDocumentDetail, CareerDocumentKind, CareerDocumentVersion } from '@/types/career'
import { documentDownloads, documentError, documentIntent, documentTime, emptyDocumentDraft, fileSize, resumeUploadBody, validateDocumentDraft, fileUploadIntent, fileUploadBody, knownDocumentFailure } from './documents'
import { latestRead, requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
import CareerStructureReview from './CareerStructureReview.vue'

// CareerLayout keys RouterView by route ID, so each kind gets a new private state lifetime.
const route = useRoute()
const structureReview = ref<{ canLeave: () => boolean; dirty: boolean; busy: boolean } | null>(null)
function canLeaveReview() { return structureReview.value?.canLeave() ?? true }
function changeSourceVersion(event: Event) { const target = event.target as HTMLSelectElement; if (!scope.ensureCurrent() || busy.value || !canLeaveReview()) { target.value = selectedVersionId.value; return }; selectedVersionId.value = target.value }
const kind: CareerDocumentKind = route.meta.careerId === 'jobs' ? 'job' : 'resume'
const isJob = kind === 'job'
const noun = isJob ? '岗位' : '简历'
const items = ref<CareerDocument[]>([])
const total = ref(0)
const offset = ref(0)
const loading = ref(true)
const listError = ref('')
const selectedId = ref('')
const detail = ref<CareerDocumentDetail | null>(null)
const detailLoading = ref(false)
const detailError = ref('')
const selectedVersionId = ref('')
const selectedVersion = computed(() => detail.value?.versions.find(v => v.id === selectedVersionId.value) || null)
const feedback = ref('')
const editorOpen = ref(false)
const editingDocument = ref<CareerDocument | null>(null)
const draft = reactive(emptyDocumentDraft())
const draftBaseline = ref('')
const uploadMode = ref<'manual'|'file'>(isJob ? 'manual' : 'file')
const uploadUnknown = ref(false), uploadPrivateLocked = ref(false)
const uploadOpaque = ref<{key:string;documentId:string;kind:CareerDocumentKind}|null>(null)
const frozenUpload = fileUploadIntent()
const chosenFile = ref<File | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
const titleInput = ref<HTMLInputElement | null>(null)
const addButton = ref<{ $el?: HTMLElement } | null>(null)
const saving = ref(false)
const saveError = ref('')
const deleting = ref(false)
const pendingDelete = ref<CareerDocument | null>(null)
const deleteError = ref('')
const downloading = ref('')
const downloadError = ref('')
const listRead = latestRead()
const detailRead = latestRead()
const downloadRead = latestRead()
const intent = documentIntent()
const downloads = documentDownloads()
let fileSelection = 0
let mounted = true
let privacyGeneration = 0
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(clearScopeState)
const dirty = computed(() => deletionBlocking.value || uploadUnknown.value || !!uploadOpaque.value || editorOpen.value && (JSON.stringify(draft) !== draftBaseline.value || chosenFile.value !== null))
const busy = computed(() => saving.value || deleting.value)
function resetEditor() {
  editorOpen.value = false; editingDocument.value = null; Object.assign(draft, emptyDocumentDraft())
  draftBaseline.value = ''; chosenFile.value = null; fileSelection++; intent.reset(); saveError.value = ''
  if (fileInput.value) fileInput.value.value = ''
}
function clearScopeState() {
  privacyGeneration++
  uploadOpaque.value = frozenUpload.privateGone(); uploadUnknown.value = false; uploadPrivateLocked.value = true
  listRead.cancel(); detailRead.cancel(); downloadRead.cancel(); downloads.clear()
  items.value = []; total.value = 0; offset.value = 0; loading.value = false; listError.value = ''
  selectedId.value = ''; detail.value = null; detailError.value = ''; detailLoading.value = false; selectedVersionId.value = ''
  resetEditor(); saving.value = false; deleting.value = false; pendingDelete.value = null; deleteError.value = ''; downloading.value = ''; downloadError.value = ''; feedback.value = ''
}
function documentAccessLoss(cause: unknown) { const e=cause as {status?:number;$httpStatus?:number;response?:{status?:number}};if ([401,403,404].includes(e?.response?.status??e?.status??e?.$httpStatus??0)){clearScopeState();saveError.value='来源或登录访问已失效，已清除私人文件、字段与缓存。';return true};return false }
async function loadList(nextOffset = offset.value) {
  if (!scope.ensureCurrent()) return
  const request = listRead.start(); loading.value = true; listError.value = ''
  try {
    const result = requireSuccess(await listCareerDocuments(scope, kind, nextOffset, request.signal))
    if (request.isCurrent() && scope.ensureCurrent()) { items.value = result.data; total.value = result.total; offset.value = nextOffset }
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) { listError.value = documentError(cause, 'read'); documentAccessLoss(cause) } }
  finally { if (request.isCurrent() && scope.ensureCurrent()) loading.value = false }
}
async function loadDetail(id = selectedId.value, skipReviewGuard = false) {
  if (!scope.ensureCurrent() || !id || (!skipReviewGuard && (busy.value || !canLeaveReview()))) return
  downloadRead.cancel(); downloads.clear(); downloading.value = ''; downloadError.value = ''
  const request = detailRead.start(); selectedId.value = id; detail.value = null; detailLoading.value = true; detailError.value = ''; selectedVersionId.value = ''; downloadError.value = ''
  try {
    const result = requireSuccess(await getCareerDocument(scope, kind, id, request.signal))
    if (request.isCurrent() && scope.ensureCurrent()) { detail.value = result.data; selectedVersionId.value = result.data.document.current_version_id }
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) { detailError.value = documentError(cause, 'read'); documentAccessLoss(cause) } }
  finally { if (request.isCurrent() && scope.ensureCurrent()) detailLoading.value = false }
}
async function selectDocument(item: CareerDocument) {
  if (!scope.ensureCurrent() || busy.value) return
  if (uploadUnknown.value || uploadOpaque.value) { saveError.value = '请先核对原上传结果，不能丢弃请求后改用新内容。'; return }
  if (dirty.value && !window.confirm('切换记录会放弃尚未保存的草稿，是否继续？')) return
  if (!canLeaveReview()) return
  resetEditor(); await loadDetail(item.id, true)
}
function closeDetail() {
  if (!scope.ensureCurrent() || busy.value || !canLeaveReview()) return
  if (uploadUnknown.value || uploadOpaque.value) return
  if (dirty.value && !window.confirm('关闭详情会放弃尚未保存的草稿，是否继续？')) return
  resetEditor(); detailRead.cancel(); downloadRead.cancel(); downloads.clear(); detail.value = null; selectedId.value = ''; selectedVersionId.value = ''; detailLoading.value = false; detailError.value = ''; downloadError.value = ''; downloading.value = ''
}
function openEditor(existing?: CareerDocumentDetail) {
  if (!scope.ensureCurrent() || busy.value) return
  if (uploadUnknown.value || uploadOpaque.value) { saveError.value = '请先核对原上传结果，不能丢弃请求后改用新内容。'; return }
  if (dirty.value && !window.confirm('放弃当前未保存草稿并重新打开？')) return
  resetEditor(); feedback.value = ''
  if (existing) {
    const current = existing.versions.find(v => v.id === existing.document.current_version_id)
    if (!current) { detailError.value = '来源版本不可用，请刷新。'; return }
    uploadMode.value = isJob && current.source_kind === 'manual' ? 'manual' : 'file'
    editingDocument.value = { ...existing.document }
    Object.assign(draft, { title: existing.document.title, company: existing.document.company, location: existing.document.location, text: current?.extracted_text || '' })
  }
  if (!existing) uploadMode.value = isJob ? 'manual' : 'file'
  draftBaseline.value = JSON.stringify(draft); editorOpen.value = true
  nextTick(() => titleInput.value?.focus())
}
function cancelEditor() {
  if (!scope.ensureCurrent() || saving.value || uploadUnknown.value || uploadOpaque.value) return
  if (dirty.value && !window.confirm('放弃尚未保存的草稿？')) return
  resetEditor(); nextTick(() => addButton.value?.$el?.focus())
}
function chooseFile(event: Event) {
  if (!scope.ensureCurrent() || saving.value || uploadUnknown.value || uploadOpaque.value) return
  chosenFile.value = (event.target as HTMLInputElement).files?.[0] || null
  fileSelection++; saveError.value = ''
  if (chosenFile.value && !draft.title.trim()) draft.title = chosenFile.value.name.replace(/\.(pdf|docx)$/i, '')
}
function changeUploadMode(event: Event) {
  const element = event.target as HTMLSelectElement
  if (saving.value || uploadUnknown.value || uploadOpaque.value) { element.value = uploadMode.value; return }
  uploadMode.value = element.value === 'file' ? 'file' : 'manual'; chosenFile.value = null; fileSelection++; intent.reset(); saveError.value = ''
  if (fileInput.value) fileInput.value.value = ''
}
async function reconcileUpload() {
  if (!scope.ensureCurrent() || saving.value) return
  const generation = privacyGeneration
  try { const result = requireSuccess(await listCareerDocuments(scope, kind, offset.value)); if (!mounted || generation !== privacyGeneration || !scope.ensureCurrent()) return; items.value=result.data;total.value=result.total;uploadPrivateLocked.value=false }
  catch (cause) { if (mounted && generation === privacyGeneration && scope.ensureCurrent()) { saveError.value=documentError(cause,'read');documentAccessLoss(cause) };return }
  if (window.confirm('已核对原请求可能产生的记录与历史？列表未出现不证明没有保存。你决定结束原请求核对并允许后续独立上传？不会自动重发。')) { frozenUpload.settle();frozenUpload.acknowledge();uploadOpaque.value=null;uploadUnknown.value=false;resetEditor() }
}
async function saveDocument() {
  if (!scope.ensureCurrent() || busy.value || !editorOpen.value || uploadPrivateLocked.value || uploadOpaque.value) return
  const retained = frozenUpload.current()
  const fileMode = retained ? true : !isJob || uploadMode.value === 'file'
  saveError.value = retained ? '' : validateDocumentDraft(fileMode ? 'resume' : kind, draft, chosenFile.value) || ''; feedback.value = ''
  if (!retained && !saveError.value && isJob && (Array.from(draft.company).length > 120 || Array.from(draft.location).length > 120)) saveError.value='公司与地点最多 120 个字符。'
  if (saveError.value || !canLeaveReview()) return
  const edit = editingDocument.value
  const fields = { title: draft.title.trim(), company: draft.company.trim(), location: draft.location.trim(), text: draft.text.trim() }
  const frozen = fileMode ? frozenUpload.prepare({kind,documentId:edit?.id,expectedRevision:edit?.revision,title:fields.title,company:fields.company,location:fields.location},chosenFile.value!) : null
  const key = frozen?.key ?? intent.forInput(JSON.stringify({ kind, id: edit?.id || '', revision: edit?.revision, ...fields }))
  const generation = privacyGeneration
  saving.value = true
  try {
    const result = requireSuccess(frozen
      ? await (frozen.kind === 'job' ? uploadCareerJobFile : uploadCareerResume)(scope,fileUploadBody(frozen),frozen.documentId)
      : edit ? await updateCareerJob(scope,edit.id,{...fields,idempotency_key:key,expected_revision:edit.revision}) : await createCareerJob(scope,{...fields,idempotency_key:key}))
    if (mounted && generation === privacyGeneration && scope.ensureCurrent()) {
      frozenUpload.settle(); uploadUnknown.value=false;resetEditor()
      feedback.value = result.data.replayed ? '已确认原请求此前保存的版本；没有重复创建，不把回执当最新版本。' : `${noun}已保存为版本 ${result.data.version.version_number}；${fileMode ? '文件解析需另行显式启动。' : '手动原文可生成规则候选并人工审阅。'}`
      await Promise.all([loadList(0),loadDetail(result.data.document.id,true)])
    }
  } catch (cause) { if (mounted && generation === privacyGeneration && scope.ensureCurrent()) {
    const failure=cause as {status?:number;$httpStatus?:number;response?:{status?:number}}
    const status=failure?.response?.status??failure?.status??failure?.$httpStatus
    if ([401,403,404].includes(status??0)) {clearScopeState();saveError.value=documentError(cause)}
    else {uploadUnknown.value=!!frozen&&!knownDocumentFailure(cause);if(frozen&&!uploadUnknown.value)frozenUpload.settle();saveError.value=documentError(cause)}
  }} finally { if (mounted && generation === privacyGeneration && scope.ensureCurrent()) saving.value=false }
}

function askDelete(item: CareerDocument) {
  if (!scope.ensureCurrent() || busy.value) return
  pendingDelete.value = { ...item }; deleteError.value = ''; feedback.value = ''
}
function cancelDelete() { if (scope.ensureCurrent() && !deleting.value) { pendingDelete.value = null; deleteError.value = '' } }
async function removeDocument() {
  if (!scope.ensureCurrent() || !pendingDelete.value || busy.value) return
  if (pendingDelete.value.id === selectedId.value && !canLeaveReview()) return
  const item = pendingDelete.value; deleting.value = true; deleteError.value = ''
  try {
    const result = await deletionImpact.value?.request({kind,id:item.id,expected_revision:item.revision,operation:'delete'})
    if (!result) return
    if (mounted && scope.ensureCurrent()) {
      pendingDelete.value = null
      if (editingDocument.value?.id === item.id) resetEditor()
      if (selectedId.value === item.id) { detailRead.cancel(); downloadRead.cancel(); downloads.clear(); detail.value = null; selectedId.value = ''; selectedVersionId.value = ''; detailError.value = ''; detailLoading.value = false; downloading.value = ''; downloadError.value = '' }
      feedback.value = `${noun}原件及所有版本已从活动存储中删除。本地副本与数据库备份不在本次删除验证范围内。`
      await loadList(items.value.length === 1 ? Math.max(0, offset.value - 50) : offset.value)
    }
  } catch (cause) { if (mounted && scope.ensureCurrent()) { deleteError.value = documentError(cause, 'delete'); documentAccessLoss(cause) } }
  finally { if (mounted && scope.ensureCurrent()) deleting.value = false }
}
async function downloadVersion(version: CareerDocumentVersion) {
  if (!scope.ensureCurrent() || downloading.value || version.source_kind !== 'file' || !detail.value || version.document_id !== detail.value.document.id) return
  const request = downloadRead.start(); downloading.value = version.id; downloadError.value = ''
  try {
    const blob = await (isJob ? downloadCareerJobFile : downloadCareerResume)(scope, version.document_id, version.id, request.signal)
    if (request.isCurrent() && scope.ensureCurrent() && selectedVersionId.value === version.id) downloads.save(blob, version.file_name, scope.assertCurrent)
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) { downloadError.value = documentError(cause, 'download'); documentAccessLoss(cause) } }
  finally { if (request.isCurrent() && scope.ensureCurrent()) downloading.value = '' }
}
function beforeUnload(event: BeforeUnloadEvent) { if (dirty.value || busy.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(() => { if (!scope.ensureCurrent()) return true; if (busy.value) return false; return !dirty.value || window.confirm('有未保存草稿或未知上传结果；离开会丢失原文件与恢复键，列表缺席不代表未保存。确认离开？') })
onMounted(() => { loadList(); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { mounted = false; frozenUpload.clear(); listRead.cancel(); detailRead.cancel(); downloadRead.cancel(); downloads.clear(); window.removeEventListener('beforeunload', beforeUnload) })
const deletionImpact = ref<InstanceType<typeof CareerDeletionImpact> | null>(null)
const deletionBlocking = ref(false)
// The dependency preview must receive input instead of sitting behind the
// first dialog's overlay and focus trap. Preserve the target while it is open.
const showDeleteDialog = computed(() => !scopeChanged.value && !!pendingDelete.value && !deletionBlocking.value)
</script>

<template><CareerDeletionImpact ref="deletionImpact" :access-lost="uploadPrivateLocked" :scope="scope" :scope-changed="scopeChanged" @private-gone="clearScopeState()" @blocking="deletionBlocking = $event"/>
  <header class="career-page-header"><div><p class="career-eyebrow">PRIVATE SOURCES · REAL VERSIONS</p><h1>{{ isJob ? '岗位库' : '简历中心' }}</h1><p>{{ isJob ? '保存真实岗位原文，每次修改留下独立版本。' : '先保存真实原件，让未来每个建议都能回到依据。' }}</p></div><span class="career-badge">D2 · 私有来源基础</span></header>
  <div class="career-notice"><span aria-hidden="true">◈</span><span><strong>私有原件与版本；不会自动发布到知识检索。</strong> 仅当前账号在当前空间内可访问。{{ isJob ? 'JD 支持粘贴与 PDF/DOCX 文件。手动录入的是你提供的原文，不是 AI 提取结果；可生成规则候选并人工审阅；支持人工审阅后的证据覆盖匹配，不是语义匹配或录用概率。' : '支持 PDF / DOCX，每个文件最大 10 MiB；原件不可变；可在原文与证据页面按需启动已配置的原生文本解析，规则检查和模型诊断独立；模型诊断需单独配置与逐次授权，不是事实核验。' }} 不同步普通知识库，不自动外发给模型。</span></div>
  <CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" /><section v-if="uploadUnknown||uploadOpaque||uploadPrivateLocked"><p>原上传尚待核对。失权时清除私有文件与字段，只保留不透明请求标识；不以第一页列表缺席判定失败。</p><button :disabled="saving||scopeChanged" @click="reconcileUpload">只读核对后明确决定</button></section>
  <template v-if="!scopeChanged && !uploadPrivateLocked">
    <p v-if="feedback" class="career-notice career-success" role="status">{{ feedback }}</p>
    <p class="career-help career-document-quota">每个账号在当前空间最多保存 100 份简历与岗位记录、200 MiB 原件；每份记录最多 50 个版本。</p>
    <section v-if="editorOpen" class="career-card career-document-editor" aria-labelledby="document-editor-title">
      <div class="career-card-heading"><div><h2 id="document-editor-title">{{ editingDocument ? `为「${editingDocument.title}」新增版本` : isJob ? '录入岗位原文' : '上传简历原件' }}</h2><p class="career-subtitle">{{ editingDocument ? `以记录修订 ${editingDocument.revision} 保存；原有版本不会被覆盖` : '只保存你有权提供的资料，请避免不必要的敏感信息' }}</p></div><span class="career-badge is-planned">不调用模型</span></div>
      <form @submit.prevent="saveDocument" @keydown.esc.stop.prevent="cancelEditor">
        <p v-if="uploadUnknown" role="alert">上传结果未知：原始文件字节、文件名、字段、修订与幂等键已冻结；恢复按钮只发送原请求。不能切换模式后沿用旧键。</p><label v-if="isJob">新版本来源方式<select :value="uploadMode" :disabled="busy||uploadUnknown||!!uploadOpaque" @change="changeUploadMode"><option value="manual">粘贴真实 JD 原文</option><option value="file">上传 PDF / DOCX JD</option></select></label><fieldset :disabled="busy||uploadUnknown||!!uploadOpaque" class="career-document-fields"><div class="career-form-grid">
          <div class="career-field career-field-full"><label for="career-document-title">{{ noun }}名称 <span aria-hidden="true">*</span></label><input id="career-document-title" ref="titleInput" v-model="draft.title" required :placeholder="isJob ? '填写岗位名称' : '给这份原件一个清晰的名称'" /><small>最多 120 个字符</small></div>
          <template v-if="isJob"><div class="career-field"><label for="career-document-company">公司</label><input id="career-document-company" v-model="draft.company" placeholder="可留空，不推断公司" /></div><div class="career-field"><label for="career-document-location">工作地点</label><input id="career-document-location" v-model="draft.location" placeholder="可留空，不推断地点" /></div><div v-if="uploadMode === 'manual'" class="career-field career-field-full"><label for="career-document-text">岗位描述原文 <span aria-hidden="true">*</span></label><textarea id="career-document-text" v-model="draft.text" rows="10" required placeholder="粘贴真实 JD 原文；不会自动抓取职位、发送申请或生成要求" /><small>{{ Array.from(draft.text).length }} / 20000 个字符 · 纯文本保存，不执行原文中的指令</small></div></template>
          <div v-if="!isJob || uploadMode === 'file'" class="career-field career-field-full"><label for="career-document-file">原文件 <span aria-hidden="true">*</span></label><input id="career-document-file" ref="fileInput" type="file" accept=".pdf,.docx,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document" @change="chooseFile" /><small>{{ chosenFile ? `${chosenFile.name} · ${fileSize(chosenFile.size)}` : 'PDF / DOCX · 最大 10 MiB · 仅做格式与大小初检，是否可解析尚未验证' }}</small></div>
        </div></fieldset>
        <div v-if="saveError" class="career-notice career-error career-document-write-error" role="alert"><p>{{ saveError }}</p><button type="button" class="career-link-button" :disabled="loading" @click="loadList()">刷新列表（保留草稿）</button><button v-if="editingDocument" type="button" class="career-link-button" :disabled="detailLoading" @click="loadDetail(editingDocument.id)">刷新当前记录（保留草稿）</button><p class="career-help">发生版本冲突时，请核对刷新结果，取消草稿并重新打开；不会自动用旧草稿覆盖新版本。</p></div>
        <div class="career-form-actions"><span class="career-help">{{ saving ? '正在保存，请等待确认；重复点击不会重复提交' : dirty ? '草稿尚未保存' : '未修改的失败重试沿用同一请求标识' }}</span><t-button variant="outline" :disabled="busy" @click="cancelEditor">取消</t-button><t-button type="submit" theme="primary" :disabled="busy" :loading="saving">{{ uploadUnknown ? '使用原文件与原键恢复请求' : isJob && uploadMode === 'manual' ? '保存原文版本' : '保存原文件' }}</t-button></div>
      </form>
    </section>
    <div class="career-document-layout">
      <section class="career-card" aria-labelledby="document-list-title">
        <div class="career-card-heading"><div><h2 id="document-list-title">{{ noun }}列表</h2><p class="career-subtitle">{{ loading ? '正在读取…' : listError ? '状态暂不可用' : `共 ${total} 份私有记录` }}</p></div><div class="career-document-actions"><t-button size="small" variant="text" :disabled="loading || busy" @click="loadList()">刷新</t-button><t-button ref="addButton" size="small" theme="primary" :disabled="busy" @click="openEditor()">＋ {{ isJob ? '录入岗位' : '上传简历' }}</t-button></div></div>
        <div v-if="loading" class="career-state" role="status"><t-loading size="small" /><p>正在读取私有{{ noun }}…</p></div>
        <div v-else-if="listError" class="career-state" role="alert"><h3>列表加载失败</h3><p>{{ listError }}</p><t-button variant="outline" @click="loadList()">重试</t-button></div>
        <div v-else-if="!items.length" class="career-state"><span class="career-empty-symbol" aria-hidden="true">{{ isJob ? '▣' : '▤' }}</span><h3>{{ isJob ? '从一份真实 JD 开始' : '为真实经历保留原件' }}</h3><p>当前没有保存的{{ noun }}。不会用示例记录填充你的空间。</p><t-button v-if="!editorOpen" variant="outline" @click="openEditor()">{{ isJob ? '录入第一份岗位描述' : '上传第一份简历' }}</t-button></div>
        <template v-else><div class="career-document-table-wrap"><table class="career-document-table"><caption class="career-document-caption">当前账号的私有{{ noun }}记录</caption><thead><tr><th scope="col">名称 / 最新信息</th><th scope="col">版本</th><th scope="col">操作</th></tr></thead><tbody><tr v-for="item in items" :key="item.id" :class="{ 'is-selected': selectedId === item.id }"><td><button class="career-link-button career-document-name" :disabled="busy" @click="selectDocument(item)">{{ item.title }}</button><p v-if="isJob" class="career-help">{{ item.company || '未填写公司' }} · {{ item.location || '未填写地点' }}</p><p class="career-help">{{ documentTime(item.updated_at) }}</p></td><td><span class="career-badge">{{ item.version_count }} 个版本</span></td><td><div class="career-document-row-actions"><button class="career-link-button" :disabled="busy" @click="selectDocument(item)">详情</button><button class="career-link-button danger" :disabled="busy" @click="askDelete(item)">删除</button></div></td></tr></tbody></table></div><div class="career-pagination"><t-button size="small" variant="text" :disabled="offset === 0 || busy" @click="loadList(Math.max(0, offset - 50))">上一页</t-button><span>{{ offset + 1 }}–{{ offset + items.length }} / {{ total }}</span><t-button size="small" variant="text" :disabled="offset + items.length >= total || offset >= 10000 || busy" @click="loadList(offset + 50)">下一页</t-button></div></template>
      </section>
      <section class="career-card career-document-detail" aria-labelledby="document-detail-title">
        <div class="career-card-heading"><h2 id="document-detail-title">版本与来源</h2><div v-if="selectedId" class="career-document-actions"><t-button size="small" variant="text" :disabled="detailLoading || busy" @click="loadDetail()">刷新</t-button><t-button size="small" variant="text" :disabled="busy" @click="closeDetail">关闭</t-button></div></div>
        <div v-if="detailLoading" class="career-state" role="status"><t-loading size="small" /><p>正在读取版本…</p></div>
        <div v-else-if="detailError" class="career-state" role="alert"><h3>详情加载失败</h3><p>{{ detailError }}</p><t-button variant="outline" @click="loadDetail()">重试</t-button></div>
        <template v-else-if="detail"><div class="career-document-summary"><h3>{{ detail.document.title }}</h3><p class="career-help">记录修订 {{ detail.document.revision }} · {{ detail.document.version_count }} 个不可变来源版本</p><t-button size="small" variant="outline" :disabled="busy || detail.document.version_count >= 50" @click="openEditor(detail)">{{ isJob ? '新增粘贴 / 文件版本' : '上传新的原件版本' }}</t-button><p v-if="detail.document.version_count >= 50" class="career-help">已达到每份记录 50 个版本的限制。</p></div><div class="career-field"><label for="career-source-version">查看来源版本</label><select id="career-source-version" :value="selectedVersionId" @change="changeSourceVersion"><option v-for="version in detail.versions" :key="version.id" :value="version.id">版本 {{ version.version_number }} · {{ documentTime(version.created_at) }}{{ version.id === detail.document.current_version_id ? ' · 当前' : '' }}</option></select></div><article v-if="selectedVersion" class="career-document-source"><div class="career-goal-title"><h3>{{ selectedVersion.title }}</h3><span class="career-badge is-planned">{{ selectedVersion.extraction_status === 'provided' ? '用户提供原文' : '不可变原件' }}</span></div><template v-if="isJob && selectedVersion.source_kind === 'manual'"><p class="career-help">{{ selectedVersion.company || '未填写公司' }} · {{ selectedVersion.location || '未填写地点' }}</p><p class="career-help">以下是该版本的原文，不是模型提取或核验结果。</p><pre class="career-document-original">{{ selectedVersion.extracted_text ?? '此版本没有可用原文。' }}</pre></template><template v-else><p class="career-help career-document-filename">{{ selectedVersion.file_name }}</p><p class="career-help">{{ fileSize(selectedVersion.byte_size) }} · {{ selectedVersion.media_type }}</p><p class="career-notice">原件版本本身不记录任务状态。请在原文与证据页面查看解析任务；简历模型诊断需单独配置和逐次授权；来源也不会自动发布到知识检索。</p><RouterLink class="career-text-link extraction-entry" :to="{ path: '/career/resume-analysis', query: { ...(isJob ? { job: detail.document.id, kind: 'job' } : { resume: detail.document.id }), version: selectedVersion.id } }">查看解析任务与位置证据 →</RouterLink><t-button size="small" variant="outline" :loading="downloading === selectedVersion.id" :disabled="!!downloading || busy" @click="downloadVersion(selectedVersion)">下载原件</t-button><p class="career-help">下载会在本机产生副本，请注意本地文件安全。</p></template><details class="career-document-fingerprint"><summary>原件完整性与来源信息</summary><dl><dt>SHA-256</dt><dd>{{ selectedVersion.sha256 }}</dd><dt>保存时间</dt><dd>{{ documentTime(selectedVersion.created_at) }}</dd><dt>来源类型</dt><dd>{{ selectedVersion.source_kind === 'manual' ? '手动提供的岗位原文' : '上传的原文件' }}</dd></dl></details></article><p v-if="downloadError" class="career-notice career-error" role="alert">{{ downloadError }}</p></template>
        <div v-else class="career-state"><span class="career-empty-symbol" aria-hidden="true">⌕</span><h3>选择一份{{ noun }}</h3><p>查看真实来源与历史版本。原文按纯文本展示，不执行其中的指令。</p></div>
      </section>
    </div>
    <CareerStructureReview v-if="isJob && detail && selectedVersion && selectedVersion.source_kind === 'manual' && selectedVersion.extracted_text !== null" ref="structureReview" :key="`${detail.document.id}/${selectedVersion.id}`" :document-id="detail.document.id" :version-id="selectedVersion.id" kind="job" :source-sha256="selectedVersion.sha256" :source-text="selectedVersion.extracted_text" :locked="busy" />
  </template>
  <t-dialog :visible="showDeleteDialog" :header="`删除${noun}及全部版本？`" :close-btn="!deleting" :close-on-esc-keydown="!deleting" :close-on-overlay-click="false" :confirm-btn="{ content: deleting ? '正在删除' : '删除全部版本', theme: 'danger', loading: deleting, disabled: deleting }" :cancel-btn="{ content: '保留记录', disabled: deleting }" @confirm="removeDocument" @close="cancelDelete" @cancel="cancelDelete"><p>将从活动存储删除「{{ pendingDelete?.title }}」原件及全部 {{ pendingDelete?.version_count }} 个来源版本，以及关联的解析和结构化审阅历史。依赖这些私有来源的学习计划、版本及打卡记录也将连带删除；纯手工未关联来源的计划不受影响。依赖被删除来源或学习计划（含历史记录）的私有成长记忆及其全部修订也将连带删除；无关联的手写记忆不受影响。引用这些原始来源（包括历史修订）的私有评测数据集、全部修订和人工观测报告也将连带删除；无来源手工评测不受影响。此操作不能撤销；本地副本、数据库备份与 WAL 的物理擦除不在本次验证范围内。</p><p v-if="editingDocument?.id === pendingDelete?.id && dirty" class="career-help">当前记录还有未保存草稿；删除成功后也会清除该草稿。</p><p v-if="structureReview?.dirty" class="career-help">还有未保存的结构化审阅草稿；删除来源后也会清除，无法恢复。</p><p v-if="deleteError" class="career-error" role="alert">{{ deleteError }}</p></t-dialog>
</template>

<style scoped>
.career-document-layout { display: grid; grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr); gap: 22px; align-items: start; }
.extraction-entry { display: block; margin-bottom: 16px; }
.career-document-editor { margin-bottom: 22px; }
.career-document-quota { margin-bottom: 20px; }
.career-document-fields { border: 0; margin: 0; padding: 0; min-width: 0; }
.career-document-actions, .career-document-row-actions { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.career-document-write-error { display: block; margin-top: 18px; }
.career-document-write-error button { margin-right: 16px; }
.career-document-table-wrap { overflow-x: auto; }
.career-document-table { width: 100%; border-collapse: collapse; text-align: left; font-size: var(--app-text-sm); }
.career-document-table th { color: var(--c-muted); font-weight: 500; background: var(--c-soft); }
.career-document-table th, .career-document-table td { padding: 14px 10px; border-bottom: 1px solid var(--c-line); vertical-align: top; }
.career-document-table .is-selected { background: var(--c-brand-soft); }
.career-document-caption { text-align: left; color: var(--c-muted); padding-bottom: 12px; font-size: var(--app-text-xs); }
.career-document-name { text-align: left; overflow-wrap: anywhere; font-weight: 600; }
.career-document-row-actions { min-width: 64px; }
.career-document-summary { padding-bottom: 20px; margin-bottom: 20px; border-bottom: 1px solid var(--c-line); overflow-wrap: anywhere; }
.career-document-summary .t-button { margin-top: 14px; }
.career-document-source { margin-top: 24px; overflow-wrap: anywhere; }
.career-document-source .career-notice { margin-top: 18px; }
.career-document-original { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; font-size: var(--app-text-sm); background: var(--c-soft); border: 1px solid var(--c-line); border-radius: var(--app-radius-md); padding: 16px; max-height: 520px; overflow: auto; }
.career-document-filename { overflow-wrap: anywhere; }
.career-document-fingerprint { font-size: var(--app-text-xs); color: var(--c-muted); margin-top: 22px; }
.career-document-fingerprint summary { cursor: pointer; }
.career-document-fingerprint dt { margin-top: 12px; font-weight: 600; }
.career-document-fingerprint dd { margin: 2px 0 0; overflow-wrap: anywhere; }
@media (max-width: 1150px) { .career-document-layout { grid-template-columns: 1fr; } }
</style>
