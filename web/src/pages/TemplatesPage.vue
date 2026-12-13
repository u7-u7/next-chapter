<script setup lang="ts">
import PrepareApplication from '../components/PrepareApplication.vue'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { ArrowLeft, ArrowRight, Check, Download, FileText, LayoutTemplate, LoaderCircle, Search, X } from '@lucide/vue'
import type { TemplateDraft, TemplateDraftSummary } from '../../../shared/template-drafts'
import type { ApprovedVersion, RagDocument } from '../../../shared/contracts'
import { getResumeTemplate, layoutPresets, resumeTemplates, type ResumeTemplate } from '../../../shared/resume-templates'
import { api, ApiError, downloadFile, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
import { resumeSample } from '../lib/resumePreview'
import ResumePdfPreview from '../components/ResumePdfPreview.vue'
import ResumePreview from '../components/ResumePreview.vue'

const route = useRoute(), router = useRouter()
const initialTemplate = typeof route.query.template === 'string' ? getResumeTemplate(route.query.template) : undefined
const mode = ref<'catalog' | 'detail' | 'edit'>(initialTemplate ? 'detail' : 'catalog')
const selectedId = ref(initialTemplate?.id ?? ''), activeId = ref(layoutPresets[0].id)
const selected = computed(() => getResumeTemplate(selectedId.value))
const activeTemplate = computed(() => getResumeTemplate(activeId.value) ?? resumeTemplates[0])
const originals = resumeTemplates.filter(template => template.origin === 'original')
const directions = resumeTemplates.filter(template => template.origin === 'catalog-reference')
const byDirection = ref(initialTemplate?.origin === 'catalog-reference')
const keyword = ref(''), audience = ref('全部'), tag = ref(''), page = ref(1), pageSize = 12
const audiences = ['全部', '校招', '社招', '实习']
const audienceWords: Record<string, RegExp> = { 校招: /校招|应届|校园|毕业生/, 社招: /社招|跳槽|资深|工作经历/, 实习: /实习/ }
const tags = [...new Set(directions.flatMap(template => template.tags))].sort((a, b) => a.localeCompare(b, 'zh-CN'))
const filtered = computed(() => !byDirection.value ? originals : directions.filter(template => {
  const words = `${template.name} ${template.tags.join(' ')}`
  return (!keyword.value.trim() || words.toLocaleLowerCase().includes(keyword.value.trim().toLocaleLowerCase())) && (audience.value === '全部' || audienceWords[audience.value]?.test(words)) && (!tag.value || template.tags.includes(tag.value))
}))
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const visible = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize))
const catalogCount = directions.length
const draftTitle = ref('我的简历'), draftContent = ref(''), loadedFrom = ref(''), draftInitialized = ref(false)
const baseline = ref({ title: '我的简历', content: '', templateId: activeId.value, resumeId: null as string | null, approvedId: null as string | null })
const detachedDraft = ref(false)
const dirty = computed(() => detachedDraft.value || JSON.stringify(draftSnapshot()) !== JSON.stringify(baseline.value))
const canExport = computed(() => !!draftTitle.value.trim() && draftTitle.value.trim().length <= 120 && !!draftContent.value.trim() && draftContent.value.length <= 100000)
const feedback = ref(''), exportError = ref(''), selectionError = ref(typeof route.query.template === 'string' && !initialTemplate ? '这个模板编号未收录，可以从目录重新选择。' : ''), downloading = ref('')
const savedDrafts = ref<TemplateDraftSummary[]>([]), draftId = ref(''), draftRevision = ref(0)
const originResume = ref<string|null>(null), originApproved = ref<string|null>(null)
const readingDraft = ref(false), writingDraft = ref(false), draftBusy = computed(() => readingDraft.value || writingDraft.value), conflictId = ref(''), draftError = ref(''), draftNotice = ref(''), listBusy = ref(false), listError = ref('')
let draftController: AbortController | undefined, writeController: AbortController | undefined, listController: AbortController | undefined
let draftEpoch = 0, allowedIntent = '', copyIntent = { signature: '', id: '' }
const retryStored = ref<{ id: string; kind: 'approved' | 'draft' } | null>(null)
const sourceOpen = ref(false), sourceLoading = ref(false), sourceError = ref(''), resumes = ref<RagDocument[]>([]), sourceResumeId = ref(''), approved = ref<ApprovedVersion[]>([]), approvedId = ref('')
let alive = true, sourceGeneration = 0, sourceController: AbortController | undefined, exportController: AbortController | undefined

watch([byDirection, keyword, audience, tag], () => { page.value = 1 })
watch(() => route.query.template, value => {
  const id = typeof value === 'string' ? value : ''
  if (id === selectedId.value) return
  closeSources(); cancelDraftRead()
  const template = getResumeTemplate(id)
  selectedId.value = template?.id ?? ''; mode.value = template ? 'detail' : 'catalog'
  selectionError.value = id && !template ? '这个模板编号未收录，可以从目录重新选择。' : ''
})
watch(sourceResumeId, () => { cancelSourceRead(); approved.value = []; approvedId.value = ''; sourceError.value = '' })
watch([draftTitle, draftContent, activeId], () => { exportError.value = ''; feedback.value = '' })
function syncSelection() {

  const query = { ...route.query }
  delete query.approved; delete query.draft
  if (selectedId.value) query.template = selectedId.value
  else delete query.template
  return router.replace({ query, hash: route.hash })
}
function preview(template: ResumeTemplate) { if (writingDraft.value || downloading.value) return; closeSources(); cancelDraftRead(); selectedId.value = template.id; mode.value = 'detail'; selectionError.value = ''; void syncSelection() }
function backToCatalog() { if (writingDraft.value || downloading.value) return; closeSources(); cancelDraftRead(); mode.value = 'catalog'; selectedId.value = ''; void syncSelection() }
function useTemplate(template: ResumeTemplate) {
  if (downloading.value || writingDraft.value) return
  closeSources(); cancelDraftRead(); activeId.value = template.id; selectedId.value = template.id
  if (!draftInitialized.value) {
    draftInitialized.value = true; draftContent.value = resumeSample; draftTitle.value = '我的简历'
    baseline.value = draftSnapshot(); detachedDraft.value = false
  }
  mode.value = 'edit'; void syncSelection()
}
function changeTemplate(event: Event) {
  const field = event.target as HTMLSelectElement, template = getResumeTemplate(field.value)
  if (template) useTemplate(template)
  field.value = activeId.value
}
function continueDraft() { if (!draftInitialized.value || writingDraft.value || downloading.value) return; cancelDraftRead(); closeSources(); selectedId.value = activeId.value; mode.value = 'edit'; void syncSelection() }
function canReplaceDraft() { return !dirty.value || window.confirm('载入内容会替换当前尚未保存的编辑内容，继续吗？') }
function loadOutline() {
  if (draftBusy.value || downloading.value || !canReplaceDraft()) return
  cancelSourceRead(); originResume.value = null; originApproved.value = null; draftContent.value = resumeSample; draftTitle.value = '我的简历'; loadedFrom.value = ''
}
function cancelSourceRead() { sourceGeneration++; sourceController?.abort(); sourceController = undefined; sourceLoading.value = false }
function closeSources() { cancelSourceRead(); sourceOpen.value = false; approved.value = []; approvedId.value = ''; sourceError.value = '' }
async function openSources() {
  if (draftBusy.value || downloading.value) return
  sourceOpen.value = true; sourceError.value = ''; cancelSourceRead(); approved.value = []; approvedId.value = ''
  const generation = sourceGeneration, controller = new AbortController(); sourceController = controller; sourceLoading.value = true
  try {
    const result = await api<{ documents: RagDocument[] }>('/api/documents?kind=resume', { signal: controller.signal })
    if (alive && generation === sourceGeneration && !controller.signal.aborted) { resumes.value = result.documents; if (!result.documents.some(document => document.id === sourceResumeId.value)) sourceResumeId.value = '' }
  } catch (cause) { if (alive && generation === sourceGeneration && !controller.signal.aborted) sourceError.value = isScopeError(cause) ? '' : errorMessage(cause) }
  finally { if (alive && generation === sourceGeneration) sourceLoading.value = false }
}
async function loadApproved() {
  if (!sourceResumeId.value || sourceLoading.value || draftBusy.value) return
  cancelSourceRead(); sourceError.value = ''; approved.value = []; approvedId.value = ''
  const generation = sourceGeneration, id = sourceResumeId.value, controller = new AbortController(); sourceController = controller; sourceLoading.value = true
  try {
    const result = await api<{ versions: ApprovedVersion[] }>(`/api/approved?resumeId=${encodeURIComponent(id)}`, { signal: controller.signal })
    if (alive && generation === sourceGeneration && !controller.signal.aborted) approved.value = result.versions
  } catch (cause) { if (alive && generation === sourceGeneration && !controller.signal.aborted) sourceError.value = isScopeError(cause) ? '' : errorMessage(cause) }
  finally { if (alive && generation === sourceGeneration) sourceLoading.value = false }
}
async function importResume() {
  if (!sourceResumeId.value || sourceLoading.value || draftBusy.value || !canReplaceDraft()) return
  cancelSourceRead(); sourceError.value = ''
  const generation = sourceGeneration, id = sourceResumeId.value, before = { title: draftTitle.value, content: draftContent.value, templateId: activeId.value }, controller = new AbortController()
  sourceController = controller; sourceLoading.value = true
  try {
    const result = await api<{ document: RagDocument; text: string; versionId: string }>(`/api/documents/${encodeURIComponent(id)}/text?kind=resume`, { signal: controller.signal })
    if (!alive || generation !== sourceGeneration || controller.signal.aborted) return
    if (before.title !== draftTitle.value || before.content !== draftContent.value || before.templateId !== activeId.value) { sourceError.value = '读取期间草稿已改变，原文没有覆盖你的输入。需要时可重新载入。'; return }
    originResume.value = result.document.id; originApproved.value = null; draftTitle.value = result.document.title; draftContent.value = result.text; loadedFrom.value = `简历原文 · ${result.document.title}`
  } catch (cause) { if (alive && generation === sourceGeneration && !controller.signal.aborted) sourceError.value = isScopeError(cause) ? '' : errorMessage(cause) }
  finally { if (alive && generation === sourceGeneration) sourceLoading.value = false }
}
function importApproved() {
  const version = approved.value.find(item => item.id === approvedId.value)
  if (!version || version.resumeId !== sourceResumeId.value || sourceLoading.value || draftBusy.value || !canReplaceDraft()) return
  cancelSourceRead(); originResume.value = version.resumeId; originApproved.value = version.id; draftTitle.value = version.title; draftContent.value = version.content; loadedFrom.value = `批准稿 · ${version.title}（第 ${version.version} 份）`
}
async function exportDraft(format: 'pdf' | 'docx' | 'md') {
  if (!canExport.value || downloading.value || draftBusy.value) return
  const snapshot = { title: draftTitle.value.trim(), content: draftContent.value, templateId: activeId.value }
  downloading.value = format; exportError.value = ''; feedback.value = ''; exportController = new AbortController()
  try {
    await downloadFile('/api/resume/export', `${snapshot.title}.${format}`, { method: 'POST', body: JSON.stringify({ ...snapshot, format }), signal: exportController.signal })
    if (alive) {
      feedback.value = `已导出 ${format.toUpperCase()}。原简历与批准稿保持原样。`
    }
  } catch (cause) { if (alive && !exportController.signal.aborted && !isScopeError(cause)) exportError.value = errorMessage(cause) }
  finally { if (alive) downloading.value = '' }
}
async function readDraftList() {
  listController?.abort()
  const request = new AbortController(); listController = request; listBusy.value = true; listError.value = ''
  try {
    const result = await api<{ drafts: TemplateDraftSummary[] }>('/api/template-drafts', { signal: request.signal })
    if (alive && !request.signal.aborted) savedDrafts.value = result.drafts
  } catch (cause) { if (alive && !request.signal.aborted && !isScopeError(cause)) listError.value = errorMessage(cause) }
  finally { if (alive && !request.signal.aborted) listBusy.value = false }
}
function draftSnapshot() { return { title: draftTitle.value.trim(), content: draftContent.value, templateId: activeId.value, resumeId: originResume.value, approvedId: originApproved.value } }
function cancelDraftRead() { draftEpoch++; draftController?.abort(); draftController = undefined; readingDraft.value = false }
function clearPrivateDraft() {
  cancelDraftRead(); closeSources(); writeController?.abort(); listController?.abort(); exportController?.abort()
  savedDrafts.value = []; resumes.value = []; sourceResumeId.value = ''; draftId.value = ''; draftRevision.value = 0
  draftTitle.value = '我的简历'; draftContent.value = ''; originResume.value = null; originApproved.value = null; loadedFrom.value = ''
  draftInitialized.value = false; detachedDraft.value = false; baseline.value = draftSnapshot(); copyIntent = { signature: '', id: '' }; conflictId.value = ''; retryStored.value = null
  draftError.value = ''; draftNotice.value = ''; feedback.value = ''; exportError.value = ''; listError.value = ''; writingDraft.value = false
}
function isScopeError(cause: unknown) {
  if (cause instanceof ApiError && (cause.status === 401 || cause.code === 'scope_changed')) { clearPrivateDraft(); return true }
  return false
}
async function saveDraft(asNew = false) {
  if (draftBusy.value || downloading.value || !draftTitle.value.trim() || draftTitle.value.trim().length > 120 || draftContent.value.length > 100000) return
  cancelSourceRead()
  const snapshot = draftSnapshot(), signature = JSON.stringify(snapshot)
  if (asNew && copyIntent.signature !== signature) copyIntent = { signature, id: crypto.randomUUID() }
  if (!asNew && !draftId.value) draftId.value = crypto.randomUUID()
  const id = asNew ? copyIntent.id : draftId.value, revision = asNew ? 0 : draftRevision.value
  const request = new AbortController(); writeController = request
  writingDraft.value = true; draftError.value = ''; draftNotice.value = ''; conflictId.value = ''
  try {
    const saved = await api<TemplateDraft>('/api/template-drafts/' + id, { method: 'PUT', signal: request.signal, body: JSON.stringify({ ...snapshot, expectedRevision: revision }) })
    if (!alive || request.signal.aborted) return
    draftId.value = saved.id; draftRevision.value = saved.revision; detachedDraft.value = false
    baseline.value = { ...snapshot, title: saved.title }
    if (JSON.stringify(draftSnapshot()) === signature) draftTitle.value = saved.title
    copyIntent = { signature: '', id: '' }; draftNotice.value = asNew ? '已另存为新草稿。' : '草稿已保存。'
    void readDraftList()
  } catch (cause) {
    if (!alive || request.signal.aborted || isScopeError(cause)) return
    draftError.value = errorMessage(cause)
    if (cause instanceof ApiError && cause.status === 409) { conflictId.value = id; void readDraftList() }
  } finally { if (alive && !request.signal.aborted) writingDraft.value = false }
}
async function openStored(id: string, kind: 'approved' | 'draft', permitted = false) {
  if (writingDraft.value || downloading.value || (!permitted && !canReplaceDraft())) return
  closeSources(); cancelDraftRead()
  const generation = draftEpoch, before = JSON.stringify(draftSnapshot()), request = new AbortController(); draftController = request
  readingDraft.value = true; draftError.value = ''; draftNotice.value = ''; retryStored.value = { id, kind }
  try {
    const item = kind === 'draft'
      ? await api<TemplateDraft>('/api/template-drafts/' + encodeURIComponent(id), { signal: request.signal })
      : await api<ApprovedVersion>('/api/approved/' + encodeURIComponent(id), { signal: request.signal })
    if (!alive || request.signal.aborted || generation !== draftEpoch) return
    if (JSON.stringify(draftSnapshot()) !== before) { draftError.value = '读取期间草稿已改变，载入结果没有覆盖你的编辑。请需要时重新载入。'; return }
    if (kind === 'draft') {
      const stored = item as TemplateDraft
      if (!getResumeTemplate(stored.templateId)) { draftError.value = '这份草稿的排版方向暂不可用，当前编辑已保留。'; return }
      draftId.value = stored.id; draftRevision.value = stored.revision; activeId.value = stored.templateId
      originResume.value = stored.resumeId; originApproved.value = stored.approvedId; loadedFrom.value = '已保存的排版草稿'
    } else {
      const approved = item as ApprovedVersion
      draftId.value = ''; draftRevision.value = 0; originResume.value = approved.resumeId; originApproved.value = approved.id
      loadedFrom.value = '批准稿 · 第 ' + approved.version + ' 份'
      if (selected.value) activeId.value = selected.value.id
    }
    draftTitle.value = item.title; draftContent.value = item.content; detachedDraft.value = false; baseline.value = draftSnapshot()
    conflictId.value = ''; retryStored.value = null; copyIntent = { signature: '', id: '' }; draftInitialized.value = true; selectedId.value = activeId.value; mode.value = 'edit'
    await syncSelection()
  } catch (cause) { if (alive && !request.signal.aborted && generation === draftEpoch && !isScopeError(cause)) draftError.value = errorMessage(cause) }
  finally { if (alive && generation === draftEpoch) readingDraft.value = false }
}
async function removeDraft(item: TemplateDraftSummary) {
  if (draftBusy.value || downloading.value || !window.confirm('删除已保存的排版草稿「' + item.title + '」？')) return
  cancelSourceRead(); const request = new AbortController(); writeController = request
  draftError.value = ''; writingDraft.value = true; draftNotice.value = ''
  try {
    await api('/api/template-drafts/' + item.id, { method: 'DELETE', signal: request.signal, body: JSON.stringify({ expectedRevision: item.revision }) })
    if (!alive || request.signal.aborted) return
    const current = draftId.value === item.id
    if (current) { draftId.value = ''; draftRevision.value = 0; detachedDraft.value = true }
    void readDraftList(); draftNotice.value = current ? '已删除保存的草稿，当前编辑仍保留，可重新保存。' : '草稿已删除。'
  } catch (cause) {
    if (!alive || request.signal.aborted || isScopeError(cause)) return
    draftError.value = errorMessage(cause); void readDraftList()
  } finally { if (alive && !request.signal.aborted) writingDraft.value = false }
}
function freshDraft() {
  if (draftBusy.value || downloading.value || !canReplaceDraft()) return
  closeSources(); cancelDraftRead(); draftId.value = ''; draftRevision.value = 0; draftInitialized.value = false; draftNotice.value = ''; draftError.value = ''; loadedFrom.value = ''
  originResume.value = null; originApproved.value = null; copyIntent = { signature: '', id: '' }; conflictId.value = ''; useTemplate(activeTemplate.value)
}
function beforeUnload(event: BeforeUnloadEvent) { if (dirty.value || writingDraft.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(to => to.name === 'auth' || ((!dirty.value && !writingDraft.value) || window.confirm('草稿尚未保存，离开会丢失本页修改。继续离开？')))
function storedIntent(query: typeof route.query) {
  if (typeof query.draft === 'string') return { kind: 'draft' as const, id: query.draft }
  if (typeof query.approved === 'string') return { kind: 'approved' as const, id: query.approved }
}
function loadIntent() {
  const intent = storedIntent(route.query)
  if (!intent) { if (readingDraft.value) cancelDraftRead(); return }
  const permitted = allowedIntent === intent.kind + intent.id; allowedIntent = ''
  if (!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(intent.id)) {
    cancelDraftRead(); retryStored.value = null; draftError.value = '链接中的资料编号无效，请重新选择。'; return
  }
  void openStored(intent.id, intent.kind, permitted)
}
onBeforeRouteUpdate((to, from) => {
  const next = storedIntent(to.query), before = storedIntent(from.query)
  if (!next || next.kind === before?.kind && next.id === before.id) return
  if (writingDraft.value || downloading.value || !canReplaceDraft()) return false
  allowedIntent = next.kind + next.id
})
watch([() => route.query.draft, () => route.query.approved], loadIntent)
onMounted(() => {
  window.addEventListener('beforeunload', beforeUnload); window.addEventListener('session-expired', clearPrivateDraft)
  void readDraftList()
  loadIntent()
})
onUnmounted(() => { alive = false; clearPrivateDraft(); window.removeEventListener('beforeunload', beforeUnload); window.removeEventListener('session-expired', clearPrivateDraft) })
</script>

<template>
  <div class="templates-page">
    <header class="page-header"><div><h1>简历模板</h1><p>直接选择原创版式，或按求职方向找到推荐排版。</p></div><button v-if="mode !== 'catalog'" type="button" class="button secondary" :disabled="writingDraft || !!downloading" @click="backToCatalog"><ArrowLeft :size="15"/>返回模板库</button></header>
    <details class="saved-drafts card" @toggle="($event.target as HTMLDetailsElement).open && readDraftList()"><summary>我的排版草稿<span v-if="savedDrafts.length"> · {{ savedDrafts.length }}</span></summary>
      <p v-if="listBusy" class="fine-print">正在读取…</p><p v-else-if="listError" class="error">{{ listError }} <button class="text-button" @click="readDraftList">重试</button></p>
      <p v-else-if="!savedDrafts.length" class="fine-print">在编辑页点击「保存草稿」，下次就能从这里继续。</p>
      <div v-for="entry in savedDrafts" :key="entry.id" class="saved-draft-row"><button type="button" class="text-button" :disabled="writingDraft || !!downloading" @click="openStored(entry.id,'draft')">{{ entry.title }}</button><span>{{ formatDate(entry.updatedAt) }}</span><button type="button" class="text-button" :disabled="draftBusy" :aria-label="'删除草稿 ' + entry.title" @click="removeDraft(entry)">删除</button></div>
    </details>
    <div v-if="draftError" class="draft-recovery" role="alert"><p class="error">{{ draftError }}</p><p v-if="conflictId">当前编辑仍保留。可以载入服务器版本，或将当前内容另存为新草稿。</p><div class="row"><button v-if="conflictId" type="button" class="button secondary small" :disabled="draftBusy" @click="openStored(conflictId, 'draft')">载入服务器版本</button><button v-if="conflictId" type="button" class="button secondary small" :disabled="draftBusy" @click="saveDraft(true)">另存为新草稿</button><button v-else-if="retryStored" type="button" class="button secondary small" :disabled="draftBusy" @click="openStored(retryStored.id, retryStored.kind)">重新载入</button></div></div>
    <p v-if="readingDraft" class="notice" role="status">正在载入内容… <button type="button" class="text-button" @click="draftInitialized ? continueDraft() : backToCatalog()">取消载入</button></p>
    <div v-if="draftInitialized && mode !== 'edit'" class="draft-return card"><div><strong>{{ draftTitle }}</strong><p>{{ dirty ? '编辑内容尚未保存，仍保留在本页。' : '可以继续编辑当前排版草稿。' }}</p></div><button type="button" class="button secondary" :disabled="writingDraft || !!downloading" @click="continueDraft">继续当前草稿</button></div>
    <p v-if="draftNotice" role="status" class="notice">{{ draftNotice }}</p>
    <p v-if="selectionError" class="notice" role="status">{{ selectionError }}</p>
    <template v-if="mode === 'catalog'">
      <div class="catalog-switch" role="group" aria-label="选择模板的方式">
        <button type="button" :aria-pressed="!byDirection" @click="byDirection = false">原创版式 · {{ layoutPresets.length }}</button>
        <button type="button" :aria-pressed="byDirection" @click="byDirection = true">按方向推荐 · {{ catalogCount }}</button>
      </div>
      <section v-if="byDirection" class="template-filters card" aria-label="筛选简历模板"><div class="template-audiences" role="group" aria-label="求职阶段"><button v-for="item in audiences" :key="item" type="button" :class="{ active: audience === item }" :aria-pressed="audience === item" @click="audience = item">{{ item }}</button></div><div class="template-filter-fields"><label class="template-search"><Search :size="16"/><input v-model="keyword" aria-label="搜索模板名称或方向" placeholder="搜索岗位方向，如前端、产品…" maxlength="100"/></label><label class="template-tag"><span>标签</span><select v-model="tag" aria-label="按岗位或风格标签筛选"><option value="">全部标签</option><option v-for="item in tags" :key="item" :value="item">{{ item }}</option></select></label></div></section>
      <div v-if="byDirection" class="template-results-heading"><p>找到 <strong>{{ filtered.length }}</strong> 项<span v-if="dirty"> · 编辑草稿仍暂留本页</span></p><span>目录方向可共用同一套原创排版</span></div>
      <section v-if="visible.length" class="template-grid" aria-label="简历模板目录">
        <article v-for="template in visible" :key="template.id" class="template-card">
          <button type="button" class="template-thumbnail" :aria-label="`预览${template.name}`" @click="preview(template)">
            <ResumePreview :content="resumeSample" title="填写提纲" :layout="template.layout" compact/>
          </button>
          <div class="template-card-body">
            <h2>{{ template.name }}</h2>
            <p>{{ byDirection ? '推荐版式 · ' + template.layout.name : template.layout.description }}</p>
            <div class="template-tags"><span v-for="label in template.tags.filter(value => value !== '原创版式').slice(0, 3)" :key="label">{{ label }}</span></div>
            <div class="template-card-open">
              <button class="text-button" type="button" @click="preview(template)">查看示例</button>
              <button class="button secondary small" type="button" :disabled="writingDraft || !!downloading" @click="useTemplate(template)">{{ draftInitialized ? '应用到当前草稿' : '使用版式' }} <ArrowRight :size="13"/></button>
            </div>
          </div>
        </article>
      </section>
      <section v-else class="card empty-state"><LayoutTemplate :size="36"/><h2>暂时没有匹配的模板</h2><p>换个岗位关键词，或减少筛选条件再看看。</p><button class="button secondary" @click="keyword = ''; audience = '全部'; tag = ''">清除筛选</button></section>
      <nav v-if="pages > 1" class="template-pagination" aria-label="模板目录分页"><button class="button secondary small" :disabled="page <= 1" @click="page--">上一页</button><span>第 {{ page }} / {{ pages }} 页 · 共 {{ filtered.length }} 项</span><button class="button secondary small" :disabled="page >= pages" @click="page++">下一页</button></nav>
      <p v-if="byDirection" class="fine-print">目录名称与标签参考 CodeCV 的公开目录；展示的排版和填写提纲由下一程独立制作。没有沿用对方的模板源码、缩略图或用户使用量。</p>
    </template>
    <template v-else-if="mode === 'detail' && selected">
      <section class="template-detail"><aside class="card template-detail-info"><span class="badge">{{ selected.origin === 'original' ? '下一程原创版式' : '目录方向 · 原创排版' }}</span><h2>{{ selected.name }}</h2><p>{{ selected.layout.description }}</p><div class="template-tags"><span v-for="label in selected.tags" :key="label">{{ label }}</span></div><dl><div><dt>实际排版</dt><dd>{{ selected.layout.name }}</dd></div><div><dt>纸张</dt><dd>A4 · 自动分页导出</dd></div><div><dt>可导出</dt><dd>PDF / Word / Markdown</dd></div></dl><button class="button" :disabled="writingDraft || !!downloading" @click="useTemplate(selected)">使用这个模板 <ArrowRight :size="15"/></button><a v-if="selected.sourceUrl" class="text-button template-reference" :href="selected.sourceUrl" target="_blank" rel="noopener noreferrer">查看目录参考来源 ↗</a><p class="fine-print">预览使用原创填写提纲，不代表你的真实经历。使用后可载入个人简历或批准稿。</p></aside><div><ResumePreview :content="resumeSample" title="填写提纲" :layout="selected.layout"/><p class="fine-print preview-note">连续内容预览，可滚动查看全文。字体与分页会随浏览器和导出格式变化，请以下载后的文件为准。</p></div></section>
    </template>
    <template v-else-if="mode === 'edit'">
      <section class="card template-editor-toolbar"><div><h2>编辑排版草稿</h2><p>可将排版草稿存入个人工作区，也可以直接导出。</p></div><div class="row"><button class="button" :disabled="draftBusy || !!downloading || !draftTitle.trim()" @click="saveDraft()">保存草稿</button><button type="button" class="button secondary" :disabled="draftBusy || !!downloading || !draftTitle.trim()" @click="saveDraft(true)">另存为新草稿</button><button class="text-button" :disabled="draftBusy || !!downloading" @click="freshDraft">新建草稿</button><button class="button secondary small" :disabled="draftBusy || !!downloading" @click="openSources"><FileText :size="14"/>载入我的简历 / 批准稿</button></div></section>
      <section v-if="sourceOpen" class="card template-source"><div class="card-heading"><div><h2>选择一份已有内容</h2><p>只有点击载入时才会替换编辑区，原件和批准稿不变。</p></div><button type="button" class="icon-button" aria-label="关闭内容载入" @click="closeSources"><X :size="18"/></button></div><fieldset :disabled="sourceLoading || draftBusy || !!downloading"><div class="field"><label for="template-source-resume">我的简历</label><select id="template-source-resume" v-model="sourceResumeId"><option value="">选择简历</option><option v-for="resume in resumes" :key="resume.id" :value="resume.id" :disabled="resume.status !== 'ready'">{{ resume.title }}{{ resume.status !== 'ready' ? ' · 尚未就绪' : '' }}</option></select></div><div class="row"><button type="button" class="button secondary small" :disabled="!sourceResumeId" @click="importResume">载入这份简历原文</button><button type="button" class="button secondary small" :disabled="!sourceResumeId" @click="loadApproved">读取它的批准稿列表</button><button type="button" class="text-button" @click="openSources">刷新简历列表</button></div><div v-if="approved.length" class="template-approved-choice"><div class="field"><label for="template-source-approved">已确认的批准稿</label><select id="template-source-approved" v-model="approvedId"><option value="">选择批准稿</option><option v-for="version in approved" :key="version.id" :value="version.id">{{ version.title }} · 第 {{ version.version }} 份 · {{ formatDate(version.createdAt) }}</option></select></div><button type="button" class="button secondary small" :disabled="!approvedId" @click="importApproved">载入这份批准稿</button></div></fieldset><p v-if="sourceLoading" class="fine-print"><LoaderCircle class="spin" :size="13"/> 正在读取你的资料…</p><p v-if="sourceError" class="error" role="alert">{{ sourceError }}</p><p v-if="!sourceLoading && !resumes.length && !sourceError" class="notice">还没有简历。可以先在编辑区填写，或前往“我的简历”导入文件。</p></section>
      <div class="template-editor-layout"><section class="card template-editor"><fieldset :disabled="!!downloading || draftBusy"><div class="field"><label for="template-title">文件标题</label><input id="template-title" v-model="draftTitle" maxlength="120" placeholder="例如：后端开发 · 我的简历"/></div><div class="field"><label for="template-choice">当前排版方向</label><select id="template-choice" :value="activeId" @change="changeTemplate"><optgroup label="原创版式"><option v-for="template in originals" :key="template.id" :value="template.id">{{ template.name }}</option></optgroup><optgroup label="按方向推荐"><option v-for="template in directions" :key="template.id" :value="template.id">{{ template.name }} · {{ template.layout.name }}</option></optgroup></select><small>更换排版保留正文；相近方向可能使用同一套排版。</small></div><p v-if="loadedFrom" class="fine-print">本页副本来源：{{ loadedFrom }}</p><div class="field"><label for="template-content">简历正文 · Markdown</label><textarea id="template-content" v-model="draftContent" maxlength="100000" spellcheck="false" rows="30"/><small>{{ draftContent.length.toLocaleString() }} / 100,000 字符 · 支持标题、列表和粗体，其余语法按文字保留。</small></div><button type="button" class="text-button" @click="loadOutline">重新载入填写提纲</button></fieldset><PrepareApplication v-if="canExport" :text="draftContent"/><div class="template-export"><p>核对经历、日期和联系方式，再导出当前内容。</p><div class="row"><button v-for="format in ['pdf', 'docx', 'md'] as const" :key="format" class="button small" :disabled="!canExport || draftBusy || !!downloading" @click="exportDraft(format)"><LoaderCircle v-if="downloading === format" class="spin" :size="13"/><Download v-else :size="13"/>{{ format === 'docx' ? 'Word' : format.toUpperCase() }}</button></div><p v-if="!canExport" class="fine-print">请填写 1–120 字符的标题，以及不超过 100,000 字符的正文。</p><p v-if="exportError" class="error" role="alert">{{ exportError }}</p><p v-if="feedback" class="success" role="status"><Check :size="13"/> {{ feedback }}</p></div></section><section class="template-live-preview"><div class="template-preview-heading"><span>当前内容预览</span><span>{{ activeTemplate.layout.name }} · A4</span></div>
        <ResumePdfPreview :title="draftTitle" :content="draftContent" :template-id="activeId" :disabled="!canExport || draftBusy || !!downloading">
          <ResumePreview :content="draftContent" :title="draftTitle" :layout="activeTemplate.layout"/>
          <p class="fine-print preview-note">连续预览随编辑更新。点击「预览实际 PDF」检查分页，Word 的分页可能不同。</p>
        </ResumePdfPreview>
      </section></div>
    </template>
  </div>
</template>

<style scoped>
.catalog-switch { display:flex; gap:1rem; flex-wrap:wrap; margin-bottom:1.25rem; border-bottom:1px solid var(--line); }
.catalog-switch button { color:var(--muted); background:none; padding:.65rem .1rem; min-height:44px; margin-bottom:-1px; border:0; border-bottom:2px solid transparent; font-size:var(--text-body); }
.catalog-switch button[aria-pressed="true"] { color:var(--primary); font-weight:550; border-color:var(--primary); }
.template-grid .template-card { display:flex; flex-direction:column; }
.template-thumbnail { display:block; text-align:left; width:100%; border:0; }
.template-card-body { display:flex; flex-direction:column; flex:1; width:100%; }
.template-card-body .template-tags { flex:1; }
.template-card-open { gap:.6rem; flex-wrap:wrap; }

.draft-return{display:flex;align-items:center;justify-content:space-between;gap:1rem;margin-bottom:1rem}.draft-return strong{font-size:var(--text-body);overflow-wrap:anywhere}.draft-return p,.draft-recovery>p{font-size:var(--text-secondary);margin:.4rem 0;color:var(--muted)}.draft-recovery{margin-bottom:1rem}.draft-recovery .row{flex-wrap:wrap}.saved-drafts{padding:.8rem 1.2rem;margin-bottom:1.25rem}.saved-drafts summary{cursor:pointer;font-size:var(--text-body)}.saved-draft-row{display:flex;align-items:center;gap:1rem;border-top:1px solid var(--line);padding:.6rem 0}.saved-draft-row span{margin-left:auto;color:var(--muted);font-size:var(--text-secondary)}.templates-page{min-width:0}.template-filters{padding:18px 22px}.template-audiences{display:flex;gap:7px;border-bottom:1px solid var(--line);padding-bottom:15px;margin-bottom:17px}.template-audiences button{border:0;background:transparent;padding:7px 18px;font-size:var(--text-control);color:var(--muted);min-height:2.75rem}.template-audiences button.active{background:#eaded0;color:var(--primary)}.template-filter-fields{display:grid;grid-template-columns:minmax(0,1fr) minmax(160px,230px);gap:16px}.template-search{display:flex;align-items:center;gap:9px;border:1px solid var(--line);border-radius:7px;background:var(--canvas);padding:0 12px;color:var(--muted)}.template-search input{width:100%;min-width:0;border:0;background:transparent;font-size:var(--text-body);min-height:var(--control-height);outline-offset:5px}.template-tag{display:flex;gap:9px;align-items:center;font-size:var(--text-secondary);color:var(--muted);min-width:0}.template-tag select{flex:1;min-width:0;max-width:100%;border:1px solid var(--line);border-radius:7px;background:var(--canvas);padding:10px;font-size:var(--text-body)}.template-results-heading{display:flex;justify-content:space-between;align-items:center;gap:16px;margin:22px 0 15px;color:var(--muted);font-size:var(--text-secondary)}.template-results-heading p{margin:0}.template-results-heading strong{font-weight:500;color:var(--ink)}.template-results-heading>span{font-size:var(--text-caption)}.template-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,20rem),1fr));gap:1.5rem}.template-card{display:block;width:100%;min-width:0;padding:0;overflow:hidden;border:1px solid var(--line);border-radius:11px;background:var(--surface);text-align:left;transition:border-color .15s,transform .15s}.template-card:hover{border-color:var(--accent);transform:translateY(-2px)}.template-thumbnail{position:relative;padding:15px 15px 0;background:#e9e5dc;border-bottom:1px solid var(--line)}.template-card-body{padding:17px}.template-card-body h2{font-size:var(--text-title-sm);line-height:1.7;font-weight:500;margin-bottom:5px}.template-card-body>p{font-size:var(--text-secondary);color:var(--muted);margin-bottom:10px}.template-tags{display:flex;flex-wrap:wrap;gap:5px}.template-tags>span{max-width:100%;overflow-wrap:anywhere;font-size:var(--text-caption);padding:3px 6px;background:var(--soft);border:1px solid var(--line);border-radius:4px;color:var(--muted)}.template-card-open{display:flex;align-items:center;justify-content:space-between;margin-top:17px;font-size:var(--text-control);color:var(--primary)}.template-pagination{display:flex;align-items:center;justify-content:center;gap:20px;margin-top:27px;font-size:var(--text-secondary);color:var(--muted)}.template-detail{display:grid;grid-template-columns:20rem minmax(0,1fr);gap:24px;align-items:start}.template-detail-info{position:sticky;top:20px;padding:23px}.template-detail-info>h2{font-family:var(--serif);font-size:var(--text-title-lg);font-weight:400;line-height:1.6;margin:17px 0 12px}.template-detail-info>p{font-size:var(--text-body);line-height:1.9;color:var(--muted)}.template-detail-info dl{border-top:1px solid var(--line);margin:21px 0;padding-top:12px}.template-detail-info dl>div{display:flex;justify-content:space-between;gap:12px;font-size:var(--text-secondary);padding:7px 0}.template-detail-info dt{color:var(--muted)}.template-detail-info dd{margin:0;text-align:right}.template-detail-info>.button{width:100%}.template-reference{display:block;font-size:var(--text-secondary);margin-top:10px}.preview-note{text-align:center}.template-editor-toolbar{display:flex;align-items:center;justify-content:space-between;gap:20px;margin-bottom:20px}.template-editor-toolbar .eyebrow{margin-bottom:7px}.template-editor-toolbar h2{font-family:var(--serif);font-size:var(--text-title-lg);font-weight:400;margin-bottom:7px}.template-editor-toolbar p:last-child{font-size:var(--text-secondary);color:var(--muted);margin:0}.template-source{margin-bottom:20px}.template-source fieldset,.template-editor fieldset{border:0;margin:0;padding:0;min-width:0}.template-source .card-heading{margin-bottom:16px}.template-source .card-heading p{font-size:var(--text-secondary)}.template-source .row{gap:15px}.template-approved-choice{margin-top:20px;padding-top:20px;border-top:1px solid var(--line)}.template-editor-layout{display:grid;grid-template-columns:minmax(290px,.85fr) minmax(0,1.15fr);gap:22px;align-items:start}.template-editor{padding:22px}.template-editor .field>input,.template-editor .field>select{font-size:var(--text-body)}.template-editor textarea{font-family:ui-monospace,'PingFang SC',monospace;font-size:var(--text-body);line-height:1.8;min-height:590px}.template-editor .fine-print{font-size:var(--text-secondary)}.template-export{margin-top:18px;padding-top:18px;border-top:1px solid var(--line)}.template-export>p:first-child{font-size:var(--text-secondary);color:var(--muted);line-height:1.8}.template-export .row{gap:8px}.template-live-preview{min-width:0;position:sticky;top:20px}.template-preview-heading{display:flex;justify-content:space-between;gap:15px;font-size:var(--text-secondary);color:var(--muted);padding:1px 2px 12px}.template-source select{font-size:var(--text-body)}@media(max-width:1100px){.template-grid{gap:15px}.template-detail{grid-template-columns:230px minmax(0,1fr);gap:18px}.template-editor-layout{grid-template-columns:1fr}.template-live-preview{position:static}.template-editor textarea{min-height:440px}}@media(max-width:760px){.draft-return{align-items:flex-start;flex-direction:column}.saved-draft-row{flex-wrap:wrap}.saved-draft-row span{margin-left:0}.template-grid{grid-template-columns:repeat(2,minmax(0,1fr))}.template-detail{grid-template-columns:1fr}.template-detail-info{position:static}.template-filter-fields{grid-template-columns:1fr}.template-editor-toolbar{align-items:flex-start;flex-direction:column}.template-results-heading>span{display:none}}@media(max-width:450px){.template-grid{grid-template-columns:1fr}.template-thumbnail{padding:20px 25px 0}.template-filters{padding:15px}.template-audiences{gap:1px}.template-audiences button{padding:7px 16px;font-size:var(--text-control);min-height:2.75rem}.template-pagination{gap:10px;font-size:var(--text-secondary)}.template-card-body{padding:18px}.template-card-body h2{font-size:var(--text-title-sm)}}
</style>
