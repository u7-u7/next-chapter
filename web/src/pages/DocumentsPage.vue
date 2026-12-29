<script setup lang="ts">
import PrepareApplication from '../components/PrepareApplication.vue'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
import { FileText, BriefcaseBusiness, Plus, Upload, Trash2, ArrowRight, LoaderCircle, RefreshCw, X, Check, Search } from '@lucide/vue'
import type { RagDocument, RagHit } from '../../../shared/contracts'
import { api, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
import DeletionReview from '../components/DeletionReview.vue'
import DocumentVersions from '../components/DocumentVersions.vue'
const props = defineProps<{ kind: 'resume' | 'job' }>()
const route = useRoute(), router = useRouter(), isJob = computed(() => props.kind === 'job'), noun = computed(() => isJob.value ? '岗位' : '简历')
const documents = ref<RagDocument[]>([]), selected = ref<RagDocument | null>(null), text = ref(''), detailLoading = ref(false)
const loading = ref(true), saving = ref(false), deleting = ref(''), error = ref(''), feedback = ref(''), detailError = ref('')
const archived = ref(false), archivedCount = ref(0), pending = ref<string[]>([]), paste = ref(false)
const removal = ref<{ id: string; title: string }>()
const documentIntentError = ref('')
const requestedVersion = computed(() => route.query.version === undefined ? '' : typeof route.query.version === 'string' && route.query.version ? route.query.version : 'invalid-requested-version')
const editorOpen = ref(route.query.upload === '1' || route.query.new === '1'), title = ref(''), company = ref(''), jobText = ref(''), file = ref<File | null>(null), consent = ref(false)
const createKey = ref(crypto.randomUUID())
const searchModes = { hybrid: '混合检索', keyword: '关键词', vector: '向量检索' }
type SearchMode = keyof typeof searchModes
const searchMode = ref<SearchMode>('hybrid'), actualMode = ref<SearchMode>('hybrid')
const fileInput = ref<HTMLInputElement | null>(null), query = ref(''), hits = ref<RagHit[] | null>(null), searching = ref(false), searchError = ref('')
const statusLabels: Record<RagDocument['status'], string> = { stored: '已保存', processing: '正在解析与索引', ready: '已就绪', failed: '处理未完成' }
let alive = true, timer: ReturnType<typeof setTimeout> | undefined, readController: AbortController | undefined, detailController: AbortController | undefined
let searchController: AbortController | undefined, searchGeneration = 0
const readyDocuments = computed(() => documents.value.filter(document => document.kind === props.kind && document.status === 'ready'))
const searchContext = computed(() => JSON.stringify([props.kind, searchMode.value, query.value.trim(), readyDocuments.value.map(document => [document.id, document.revision, document.versionId, document.policyId, document.generation]).sort((a, b) => String(a[0]).localeCompare(String(b[0])))]))
watch(() => [route.query.upload, route.query.new], ([upload, create]) => {
  if (upload !== '1' && create !== '1') return
  editorOpen.value = true
  const nextQuery = { ...route.query }; delete nextQuery.upload; delete nextQuery.new
  void router.replace({ query: nextQuery, hash: route.hash })
}, { immediate: true })
watch(searchContext, () => resetSearch(), { flush: 'sync' })
watch(() => props.kind, () => { readController?.abort(); detailController?.abort(); resetSearch(); archived.value = false; removal.value = undefined; paste.value = false; pending.value = []; documents.value = []; selected.value = null; text.value = ''; detailError.value = ''; title.value = ''; company.value = ''; jobText.value = ''; file.value = null; consent.value = false; editorOpen.value = false; createKey.value = crypto.randomUUID(); void load() })
watch(() => [route.query.document, loading.value, documents.value.map(document => `${document.id}:${document.versionId}:${document.status}`).join('|')], () => {
  const id = typeof route.query.document === 'string' ? route.query.document : ''
  documentIntentError.value = ''
  if (loading.value) return
  if (!id) { detailController?.abort(); selected.value = null; text.value = ''; detailLoading.value = false; if (route.query.document !== undefined) documentIntentError.value = '资料链接无效，请重新选择。'; return }
  const document = documents.value.find(item => item.id === id)
  if (!document) { detailController?.abort(); selected.value = null; text.value = ''; detailLoading.value = false; documentIntentError.value = '这份资料已不存在或不在当前个人空间。'; return }
  if (selected.value?.id !== id || selected.value.versionId !== document.versionId || selected.value.status !== document.status) void open(document)
})
function resetSearch() {
  searchGeneration++; searchController?.abort(); searchController = undefined
  searching.value = false; hits.value = null; searchError.value = ''
}
function cancelSearch() { resetSearch(); searchError.value = '检索已停止，可以重新检索当前资料。' }
async function load(quiet = false) {
  if (timer) clearTimeout(timer)
  readController?.abort(); readController = new AbortController(); const controller = readController
  if (!quiet) loading.value = true
  error.value = ''
  try { const result = await api<{ documents: RagDocument[]; archivedCount: number; pending: string[] }>(`/api/documents?kind=${props.kind}${archived.value ? "&archived=1" : ""}`, { signal: controller.signal }); if (!alive || controller.signal.aborted) return; documents.value = result.documents; archivedCount.value = result.archivedCount; pending.value = result.pending; if (result.documents.some(item => item.status === 'processing')) timer = setTimeout(() => { void load(true) }, 1800) }
  catch (cause) { if (alive && !controller.signal.aborted) error.value = errorMessage(cause) }
  finally { if (alive && !controller.signal.aborted) loading.value = false }
}
function chooseFile(event: Event) {
  file.value = (event.target as HTMLInputElement).files?.[0] || null
  if (file.value && !title.value.trim()) title.value = file.value.name.replace(/\.(pdf|docx)$/i, '')
  consent.value = false
}
function closeEditor() { if (saving.value) return; if ((title.value || jobText.value || file.value) && !window.confirm('放弃这份尚未保存的资料？')) return; editorOpen.value = false; title.value = ''; company.value = ''; jobText.value = ''; file.value = null; consent.value = false; createKey.value = crypto.randomUUID() }
async function save() {
  if (saving.value || !consent.value || !title.value.trim()) return
  error.value = ''; feedback.value = ''
  if (!isJob.value && !paste.value && (!file.value || !/\.(pdf|docx)$/i.test(file.value.name) || file.value.size > 10 * 1024 * 1024)) { error.value = '请选择不超过 10 MiB 的 PDF 或 DOCX 文件。'; return }
  if (paste.value && !isJob.value && !jobText.value.trim()) { error.value = '请粘贴简历正文。'; return }
  if (isJob.value && !jobText.value.trim()) { error.value = '请粘贴真实的职位描述。'; return }
  const saveContext = JSON.stringify([props.kind, route.fullPath])
  saving.value = true
  try {
    let document: RagDocument
    if (isJob.value) document = await api<RagDocument>('/api/document-text?kind=job', { method: 'POST', body: JSON.stringify({ title: title.value.trim(), company: company.value.trim(), text: jobText.value.trim(), requestKey: createKey.value, confirmIndex: true }) })
    else if (paste.value) document = await api<RagDocument>('/api/document-text?kind=resume', { method: 'POST', body: JSON.stringify({ title: title.value.trim(), text: jobText.value, requestKey: createKey.value, confirmIndex: true }) })
    else { const body = new FormData(); body.append('file', file.value!); body.append('title', title.value.trim()); body.append('requestKey', createKey.value); body.append('confirmIndex', 'true'); document = await api<RagDocument>('/api/document-files?kind=resume', { method: 'POST', body }) }
    if (!alive) return
    if (saveContext !== JSON.stringify([props.kind, route.fullPath])) { if (props.kind === document.kind) { feedback.value = '刚才的资料已保存，当前选择已保留；可刷新列表查看。'; await load() }; return }
    archived.value = false; paste.value = false; editorOpen.value = false; title.value = ''; company.value = ''; jobText.value = ''; file.value = null; consent.value = false; createKey.value = crypto.randomUUID()
    feedback.value = `${noun.value}原件已保存。${document.status === 'ready' ? '个人检索资料已就绪。' : ''}`
    await load()
    if (!alive || saveContext !== JSON.stringify([props.kind, route.fullPath])) return
    // Open the saved version even when parsing failed so retry is immediately
    // available. Show the current status instead of retaining the upload error.
    const saved = documents.value.find(item => item.id === document.id)
    if (saved) await open(saved)
    else if (document.status === 'failed') error.value ||= document.error || '原件已保留，请刷新列表后重试处理。'
  } catch (cause) { if (alive) error.value = errorMessage(cause) }
  finally { if (alive) saving.value = false }
}
async function open(document: RagDocument) {
  if (deleting.value === document.id) return
  if (route.query.document !== document.id) { const nextQuery: LocationQueryRaw = { ...route.query, document: document.id }; delete nextQuery.version; void router.replace({ query: nextQuery, hash: route.hash }) }
  detailController?.abort(); detailController = new AbortController(); const controller = detailController
  selected.value = document; text.value = ''; detailError.value = ''; detailLoading.value = false
  if (document.status !== 'ready') return
  detailLoading.value = true
  try { const result = await api<{ document: RagDocument; text: string; versionId: string }>(`/api/documents/${encodeURIComponent(document.id)}/text?kind=${props.kind}`, { signal: controller.signal }); if (alive && !controller.signal.aborted) { selected.value = result.document; text.value = result.text } }
  catch (cause) { if (alive && !controller.signal.aborted) detailError.value = errorMessage(cause) }
  finally { if (alive && !controller.signal.aborted) detailLoading.value = false }
}
async function resetView() {
  detailController?.abort(); selected.value = null; text.value = ''; detailError.value = ''; detailLoading.value = false
  resetSearch()
  if (route.query.document) { const q = { ...route.query }; delete q.document; delete q.version; await router.replace({ query: q }) }
  await load()
}
async function archive(document: RagDocument) {
  if (deleting.value) return
  deleting.value = document.id
  const kind = props.kind, next = !archived.value
  try {
    await api('/api/documents/' + document.id + '/archive?kind=' + kind, { method: 'PUT', body: JSON.stringify({ archived: next }) })
    if (!alive || props.kind !== kind) return
    feedback.value = next ? '已归档，原件和关联稿件均保留。' : '已恢复到常用资料。'
    await resetView()
  } catch (cause) { error.value = errorMessage(cause) }
  finally { deleting.value = '' }
}
function removed() {
  removal.value = undefined; feedback.value = noun.value + '已删除。'; void resetView()
}
function viewVersion(value: string) { const next = { ...route.query }; if (value === selected.value?.versionId) delete next.version; else next.version = value; void router.replace({ query: next, hash: route.hash }) }
async function search() {
  const requestQuery = query.value.trim(), documentIds = readyDocuments.value.map(document => document.id)
  if (!requestQuery || searching.value || deleting.value) return
  resetSearch()
  if (requestQuery.length > 1000) { searchError.value = '检索内容最多 1000 个字符，请缩短后重试。'; return }
  if (!documentIds.length) { searchError.value = '当前没有已就绪的资料，请刷新资料后重试。'; return }
  const context = searchContext.value, generation = searchGeneration, controller = new AbortController()
  searchController = controller; searching.value = true
  try {
    const result = await api<{ hits: RagHit[]; mode?: SearchMode }>('/api/rag/search', {
      method: 'POST', body: JSON.stringify({ query: requestQuery, mode: searchMode.value, documentIds }), signal: controller.signal,
    })
    if (alive && !controller.signal.aborted && generation === searchGeneration && context === searchContext.value) {
      hits.value = result.hits
      actualMode.value = result.mode ?? 'keyword'
    }
  } catch (cause) {
    if (alive && !controller.signal.aborted && generation === searchGeneration) {
      searchError.value = `${errorMessage(cause)} 本次未显示不完整结果，可以重新检索。`; controller.abort()
    }
  } finally { if (alive && generation === searchGeneration) { searching.value = false; searchController = undefined } }
}
onMounted(load); onUnmounted(() => { alive = false; if (timer) clearTimeout(timer); readController?.abort(); detailController?.abort(); resetSearch() })
</script>
<template>
  <div><header class="page-header"><div><p class="eyebrow">{{ isJob ? 'YOUR NEXT OPPORTUNITY' : 'YOUR EXPERIENCE, IN YOUR WORDS' }}</p><h1>{{ isJob ? '目标岗位' : '我的简历' }}</h1><p>{{ isJob ? '收好心仪的职位，让每次准备都有具体方向。' : '留住真实经历，逐步打磨属于你的简历。' }}</p></div><button class="button" @click="editorOpen = true"><Plus :size="16"/>{{ isJob ? '添加岗位' : '导入简历' }}</button></header>
    <div class="document-journey"><span><b>01</b> 保存{{ noun }}原文</span><ArrowRight :size="14"/><span><b>02</b> 解析与个人索引</span><ArrowRight :size="14"/><RouterLink to="/rewrite"><b>03</b> 按岗位优化</RouterLink></div><p class="fine-print">{{ isJob ? '粘贴职位描述，保留原文便于核对。' : '支持 PDF / DOCX，单文件最大 10 MiB。扫描 PDF 会尝试本地识别，请核对姓名、日期和数字。' }}资料会进入当前账号的私有存储和个人检索索引；保存不调用 AI。</p>
    <p v-if="documentIntentError" class="error" role="alert">{{ documentIntentError }}</p><p v-if="feedback" class="success" role="status">{{ feedback }}</p><p v-if="error" class="error" role="alert">{{ error }}</p>
    <div class="archive-actions">
      <button class="text-button" :disabled="loading || !!deleting" @click="archived = !archived; resetView()">{{ archived ? '返回常用资料' : '查看归档（' + archivedCount + '）' }}</button>
      <RouterLink v-if="selected && !archived" class="text-button" :to="{ path:'/materials', query: { [kind]: selected.id } }">查看岗位匹配 →</RouterLink>
      <button v-for="(id,index) in pending" :key="id" class="text-button" @click="removal={ id, title: '未完成清理的资料 ' + (index+1) }">继续清理未完成的资料 {{ index+1 }}</button>
    </div>
    <DeletionReview v-if="removal" :key="removal.id" v-bind="removal" :kind="kind" @cancel="removal=undefined" @removed="removed"/>
    <section v-if="editorOpen" class="card document-editor"><div class="card-heading"><div><h2>{{ isJob ? '放入这份岗位描述' : '导入你的简历' }}</h2><p>只提供你有权使用的资料，避免不必要的敏感信息。</p></div><button class="icon-button" aria-label="关闭资料表单" :disabled="saving" @click="closeEditor"><X :size="18"/></button></div><form @submit.prevent="save"><div class="form-grid"><div class="field" :class="{ full: !isJob }"><label for="document-title">{{ noun }}名称</label><input id="document-title" v-model="title" required maxlength="120" :disabled="saving" :placeholder="isJob ? '例如：AI 应用开发工程师' : '例如：后端开发 · 我的简历'"/></div><div v-if="isJob" class="field"><label for="job-company">公司（选填）</label><input id="job-company" v-model="company" maxlength="120" :disabled="saving" placeholder="公司名称"/></div></div><button v-if="!isJob" type="button" class="text-button" :disabled="saving" @click="paste = !paste; consent = false">{{ paste ? '改用文件上传' : '改为粘贴简历文字' }}</button>
    <div v-if="!isJob && paste" class="field"><label for="resume-text">简历正文（将生成 Word 原件）</label><textarea id="resume-text" v-model="jobText" required maxlength="100000" rows="10" :disabled="saving"/></div>
    <div v-else-if="isJob" class="field"><label for="job-text">职位描述原文</label><textarea id="job-text" v-model="jobText" required maxlength="20000" rows="9" :disabled="saving" placeholder="粘贴招聘方提供的职位介绍与要求…"/><small>{{ jobText.length }} / 20000 字符</small></div><div v-else class="field"><label for="resume-file" class="upload-zone"><Upload :size="26" :stroke-width="1.2"/><strong>{{ file ? file.name : '选择 PDF 或 Word 文件' }}</strong><span>最大 10 MiB · 原件会被保留</span><input ref="fileInput" id="resume-file" type="file" accept=".pdf,.docx" :disabled="saving" @change="chooseFile"/></label></div><label class="consent"><input v-model="consent" type="checkbox" :disabled="saving"/><span>将这份资料保存到我的个人空间，并提取文字、建立仅供我使用的检索索引。之后发送给 AI 前仍需我确认。</span></label><div class="form-actions"><button type="button" class="button secondary" :disabled="saving" @click="closeEditor">取消</button><button type="submit" class="button" :disabled="saving || !consent || !title.trim()"><LoaderCircle v-if="saving" :size="15" class="spin"/>{{ saving ? '正在保存与处理' : isJob ? '保存岗位原文' : '保存简历原件' }}</button></div></form></section>
    <div class="document-grid"><section class="card"><div class="card-heading"><div><h2>{{ noun }}资料</h2><p>{{ loading ? '正在读取…' : error ? '记录暂不可用' : `${documents.length} 份记录` }}</p></div><button class="icon-button" aria-label="刷新资料列表" :disabled="loading" @click="load()"><RefreshCw :size="16" :class="{ spin: loading }"/></button></div><div v-if="loading && !documents.length" class="loading-state"><LoaderCircle class="spin" :size="17"/>读取中…</div><div v-else-if="!documents.length && archived && !error" class="empty-state">暂无归档资料。</div><div v-else-if="!documents.length && !error" class="empty-state"><component :is="isJob ? BriefcaseBusiness : FileText" :size="38" :stroke-width="1.1"/><h3>{{ isJob ? '从一个心仪的岗位开始' : '从你熟悉的经历开始' }}</h3><p>{{ isJob ? '把想申请的职位放在这里，随时回来准备。' : '导入现有简历，后续改写和面试会接着这些资料继续。' }}</p><button class="button secondary" @click="editorOpen = true">{{ isJob ? '添加第一份岗位' : '导入第一份简历' }}</button></div><div v-for="document in documents" :key="document.id" class="document-row" :class="{ selected: selected?.id === document.id }"><button class="document-open" :disabled="deleting === document.id" @click="open(document)"><component :is="isJob ? BriefcaseBusiness : FileText" :size="21" :stroke-width="1.25"/><span><strong>{{ document.title }}</strong><small>{{ document.company ? `${document.company} · ` : '' }}{{ formatDate(document.updatedAt) }}</small><span class="badge" :class="{ success: document.status === 'ready', failed: document.status === 'failed' }"><LoaderCircle v-if="document.status === 'processing'" :size="10" class="spin"/><Check v-else-if="document.status === 'ready'" :size="10"/>{{ statusLabels[document.status] }}</span></span></button><button class="text-button" :disabled="!!deleting" @click="archive(document)">{{ archived ? '恢复' : '归档' }}</button><button class="icon-button" :aria-label="`删除${document.title}`" :disabled="!!deleting" @click="removal = { id: document.id, title: document.title }"><LoaderCircle v-if="deleting === document.id" class="spin" :size="15"/><Trash2 v-else :size="15"/></button></div></section>
      <section class="card source-card"><div class="card-heading"><div><h2>{{ selected ? selected.title : '原文与来源' }}</h2><p>{{ selected ? requestedVersion ? '按链接指定的版本核对，下方明确区分当前与历史。' : `当前版本 · ${formatDate(selected.updatedAt)}` : '选择左侧记录，核对原文。' }}</p></div></div><div v-if="!selected" class="empty-state"><FileText :size="34" :stroke-width="1.1"/><h3>每条建议，都应该有依据。</h3><p>这里会显示你保存的原文。AI 不会悄悄改动你的原件。</p></div><div v-else-if="detailLoading" class="loading-state"><LoaderCircle class="spin" :size="17"/>正在读取文字…</div><p v-else-if="detailError" class="error" role="alert">{{ detailError }}</p><template v-else-if="selected.status === 'ready' && !requestedVersion"><PrepareApplication v-if="!isJob" :text="text"/><pre class="source-text">{{ text }}</pre><RouterLink class="button secondary gap-top" :to="{ path: '/rewrite', query: { [isJob ? 'job' : 'resume']: selected.id } }">用这份资料优化简历 <ArrowRight :size="15"/></RouterLink></template><p v-else-if="requestedVersion" class="notice">正在核对下方指定版本。历史文字不会替代当前版本用于后续优化。</p><p v-else class="notice">{{ selected.status === 'failed' ? selected.error || '文件处理未完成。可在下方重试处理、上传新版本或人工校正；旧原件仍保留。' : selected.status === 'processing' ? '已收到真实处理任务，请稍后刷新。' : '原件已保存，但个人索引尚未就绪。可在下方继续处理或校正，只有核验成功才显示已就绪。' }}</p><DocumentVersions v-if="selected" :key="`${props.kind}:${selected.id}`" :document="selected" :kind="props.kind" :current-text="text" :requested-version="requestedVersion" @changed="load()" @version-viewed="viewVersion"/></section></div>
    <section v-if="documents.some(document => document.status === 'ready')" class="card document-search"><div class="card-heading"><div><h2>从资料里找一找</h2><p>检索当前列表的全部已就绪资料，按相关度展示最多 20 条，不调用生成模型。</p></div><Search :size="20" :stroke-width="1.3"/></div><form class="search-form" @submit.prevent="search">
        <select v-model="searchMode" aria-label="检索方式">
          <option v-for="(label, mode) in searchModes" :key="mode" :value="mode">{{ label }}</option>
        </select>
        <input class="input" v-model="query" maxlength="1000" placeholder="例如：有哪些与检索或项目交付有关的经历？" required/><button class="button secondary" :disabled="searching || !!deleting"><LoaderCircle v-if="searching" class="spin" :size="14"/>{{ searching ? '检索中…' : '检索' }}</button><button v-if="searching" type="button" class="button secondary" @click="cancelSearch">停止检索</button></form>
      <p v-if="hits && actualMode !== searchMode" class="notice" role="status">当前服务未使用所选模式，本次结果来自{{ searchModes[actualMode] }}。</p>
      <p v-if="searchError" class="error" role="alert">{{ searchError }}</p><p v-if="hits && !hits.length" class="notice">这次没有找到相关片段，试着换一个具体的关键词。</p><article v-for="(hit, index) in hits || []" :key="hit.id || index" class="search-hit"><strong>{{ hit.title || '资料片段' }}</strong><pre>{{ hit.text }}</pre></article></section>
  </div>
</template>
<style scoped>
.archive-actions{display:flex;flex-wrap:wrap;gap:12px;align-items:center;margin:14px 0}.document-row .text-button{flex:none}
.document-journey{display:flex;align-items:center;flex-wrap:wrap;gap:18px;padding:16px 19px;background:var(--surface);border:1px solid var(--line);border-radius:9px;font-size:var(--text-control);color:var(--muted)}.document-journey>span,.document-journey>a{display:flex;gap:9px;align-items:center}.document-journey b{font-family:Georgia,serif;font-weight:400;color:var(--primary)}.document-journey>svg{color:#cfc5b6}.document-editor{margin:22px 0}.upload-zone{display:flex!important;flex-direction:column;align-items:center;justify-content:center;gap:10px;padding:28px 16px;border:1px dashed #c8bba7;border-radius:9px;background:var(--soft);cursor:pointer;color:var(--primary)!important}.upload-zone strong{font-size:var(--text-body);font-weight:400;overflow-wrap:anywhere;text-align:center}.upload-zone>span{font-size:var(--text-secondary);color:var(--muted)}.upload-zone input{background:transparent;border:0;font-size:var(--text-control);width:auto;max-width:100%;min-height:35px}.document-grid{display:grid;grid-template-columns:minmax(21rem,.85fr) minmax(0,1.15fr);gap:1.5rem;margin-top:24px;align-items:start}.document-row{display:flex;align-items:center;gap:10px;padding:16px 0;border-top:1px solid var(--line)}.document-row.selected{background:var(--soft);margin:0 -12px;padding-left:12px;padding-right:12px;border-radius:7px}.document-open{display:flex;align-items:flex-start;gap:13px;flex:1;min-width:0;text-align:left;border:0;background:transparent;padding:0}.document-open>svg{margin-top:4px;color:var(--accent)}.document-open>span{min-width:0}.document-open strong{font-size:var(--text-title-sm);font-weight:500;display:block;overflow-wrap:anywhere}.document-open small{display:block;font-size:var(--text-secondary);color:var(--muted);margin:4px 0 7px}.source-text{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit;font-size:var(--text-body);line-height:1.85;background:var(--soft);border-radius:8px;padding:18px;max-height:580px;overflow:auto;margin:0;max-inline-size:var(--reading-max)}.source-card{min-height:340px}.document-search{margin-top:24px}.search-form{display:flex;gap:10px}.search-form>.input{flex:1;min-width:0}.search-hit{margin-top:20px;border-top:1px solid var(--line);padding-top:16px}.search-hit>strong{font-weight:500;font-size:var(--text-body)}.search-hit pre{font:inherit;font-size:var(--text-body);line-height:1.8;white-space:pre-wrap;overflow-wrap:anywhere;color:var(--muted);max-height:240px;overflow:auto;max-inline-size:var(--reading-max)}
@media(max-width:1000px){.document-grid{grid-template-columns:1fr}}@media(max-width:600px){.document-journey{gap:9px;font-size:var(--text-control);padding:13px}.document-journey>span,.document-journey>a{gap:5px}.document-journey>svg{width:11px}.search-form{flex-direction:column}.document-grid{gap:15px}.source-card{min-height:250px}}@media(max-width:1180px){.document-grid{grid-template-columns:1fr}}
</style>
