<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { getCareerDocument, listCareerDocuments, listCareerStructures } from '@/api/career'
import type { CareerDocument, CareerDocumentDetail, CareerDocumentKind, CareerStructureSummary } from '@/types/career'
import { confirmedForMatch, loadMatchSource, type MatchSource } from './matchSource'
import { latestRead, requireSuccess } from './state'
import { structureError } from './structure'
import { useCareerScope } from './useCareerScope'
const props = defineProps<{ kind: CareerDocumentKind; locked?: boolean; allowUnconfirmed?: boolean }>()
const emit = defineEmits<{ selected: [source: MatchSource | null] }>()
const documents = ref<CareerDocument[]>([]), total = ref(0), offset = ref(0), loading = ref(false), listError = ref('')
const detail = ref<CareerDocumentDetail | null>(null), documentId = ref(''), versionId = ref(''), detailLoading = ref(false), detailError = ref('')
const setsTotal = ref(0), setsOffset = ref(0)
const sets = ref<CareerStructureSummary[]>([]), setsLoading = ref(false), setsError = ref(''), setId = ref(''), revision = ref(1)
const selection = ref<MatchSource | null>(null), selectionLoading = ref(false), selectionError = ref('')
const docsRead = latestRead(), detailRead = latestRead(), setsRead = latestRead(), selectionRead = latestRead()
const { guard: scope, changed: scopeChanged } = useCareerScope(clearPrivate)
const noun = computed(() => props.kind === 'resume' ? '简历' : '岗位')
const set = computed(() => sets.value.find(item => item.id === setId.value) || null)
const revisions = computed(() => Array.from({ length: Math.min(50, set.value?.revision || 0) }, (_, i) => i + 1).reverse())
function clearSelection() { selectionRead.cancel(); selection.value = null; selectionLoading.value = false; selectionError.value = ''; emit('selected', null) }
function clearPrivate() { docsRead.cancel(); detailRead.cancel(); setsRead.cancel(); clearSelection(); documents.value = []; total.value = 0; offset.value = 0; loading.value = false; listError.value = ''; detail.value = null; documentId.value = ''; versionId.value = ''; detailLoading.value = false; detailError.value = ''; sets.value = []; setsTotal.value = 0; setsOffset.value = 0; setsLoading.value = false; setsError.value = ''; setId.value = ''; revision.value = 1 }
async function loadDocuments(nextOffset = offset.value) {
  if (!scope.ensureCurrent() || loading.value || props.locked) return
  const request = docsRead.start(); loading.value = true; listError.value = ''
  try { const result = requireSuccess(await listCareerDocuments(scope, props.kind, nextOffset, request.signal)); if (request.isCurrent() && scope.ensureCurrent()) { documents.value = result.data; total.value = result.total; offset.value = nextOffset } }
  catch (error) { if (request.isCurrent() && scope.ensureCurrent()) listError.value = structureError(error) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) loading.value = false }
}
async function chooseDocument(id: string) {
  if (!scope.ensureCurrent() || props.locked) return
  detailRead.cancel(); setsRead.cancel(); clearSelection(); documentId.value = id; detail.value = null; versionId.value = ''; setId.value = ''; sets.value = []; setsError.value = ''; detailError.value = ''; detailLoading.value = false; setsLoading.value = false
  if (!id) return
  const request = detailRead.start(); detailLoading.value = true
  try { const result = requireSuccess(await getCareerDocument(scope, props.kind, id, request.signal)); if (request.isCurrent() && scope.ensureCurrent()) { if (result.data.document.id !== id || result.data.document.kind !== props.kind) throw new Error('wrong source'); detail.value = result.data; await chooseVersion(result.data.document.current_version_id) } }
  catch (error) { if (request.isCurrent() && scope.ensureCurrent()) detailError.value = structureError(error) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) detailLoading.value = false }
}
async function chooseVersion(id: string, nextOffset = 0) {
  if (!scope.ensureCurrent() || props.locked) return
  setsRead.cancel(); clearSelection(); versionId.value = id; setId.value = ''; sets.value = []; setsTotal.value = 0; setsOffset.value = 0; setsLoading.value = false; setsError.value = ''
  if (!detail.value?.versions.some(item => item.id === id)) return
  const request = setsRead.start(); setsLoading.value = true
  try { const result = requireSuccess(await listCareerStructures(scope, props.kind, documentId.value, id, nextOffset, request.signal)); if (request.isCurrent() && scope.ensureCurrent()) { if (result.data.some(item => item.basis.document_id !== documentId.value || item.basis.version_id !== id || item.basis.document_kind !== props.kind)) throw new Error('wrong source'); sets.value = result.data; setsTotal.value = result.total; setsOffset.value = nextOffset } }
  catch (error) { if (request.isCurrent() && scope.ensureCurrent()) setsError.value = structureError(error) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) setsLoading.value = false }
}
async function chooseSet(id: string) { if (!scope.ensureCurrent() || props.locked) return; clearSelection(); setId.value = id; revision.value = set.value?.revision || 1; if (set.value) await readSelection() }
async function readSelection() {
  if (!scope.ensureCurrent() || props.locked || !set.value || !revisions.value.includes(revision.value)) return
  clearSelection(); const request = selectionRead.start(); selectionLoading.value = true
  try { const value = await loadMatchSource(scope, props.kind, setId.value, revision.value, request.signal); if (request.isCurrent() && scope.ensureCurrent()) { if (value.structure.basis.document_id !== documentId.value || value.structure.basis.version_id !== versionId.value) throw new Error('wrong selection'); if (!props.allowUnconfirmed && !confirmedForMatch(value).length) { selectionError.value = `此修订没有已确认的${props.kind === 'job' ? '岗位要求' : '简历条目'}。请回到来源审阅后重新选择；不猜测或补入内容。`; return }; selection.value = value; emit('selected', value) } }
  catch (error) { if (request.isCurrent() && scope.ensureCurrent()) selectionError.value = structureError(error) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) selectionLoading.value = false }
}
function changeRevision(value: string) { if (!scope.ensureCurrent() || props.locked) return; revision.value = Number(value); void readSelection() }
onMounted(loadDocuments)
onUnmounted(() => { docsRead.cancel(); detailRead.cancel(); setsRead.cancel(); selectionRead.cancel() })
</script>
<template>
  <section class="match-picker"><h3>{{ noun }}：选择确切结构化修订</h3><p v-if="scopeChanged" class="career-error">账号或空间已变化，请重新加载。</p><template v-else>
    <div class="career-field"><label :for="`match-${kind}-document`">私有{{ noun }}</label><select :id="`match-${kind}-document`" :value="documentId" :disabled="locked || loading" @change="chooseDocument(($event.target as HTMLSelectElement).value)"><option value="">请选择</option><option v-if="detail && !documents.some(item => item.id === documentId)" :value="documentId">{{ detail.document.title }}</option><option v-for="item in documents" :key="item.id" :value="item.id">{{ item.title }}</option></select><small v-if="loading" role="status">正在读取…</small><p v-if="listError" class="career-error" role="alert">{{ listError }}</p><div class="match-picker-actions"><button class="career-link-button" :disabled="locked || loading" @click="loadDocuments()">刷新列表</button><button v-if="offset" class="career-link-button" :disabled="locked || loading" @click="loadDocuments(Math.max(0, offset - 50))">上一页</button><button v-if="offset + documents.length < total" class="career-link-button" :disabled="locked || loading" @click="loadDocuments(offset + 50)">下一页</button></div></div>
    <p v-if="detailLoading || setsLoading" role="status" class="career-help">正在核对原件 / 候选集…</p><p v-if="detailError || setsError" class="career-error" role="alert">{{ detailError || setsError }}</p>
    <template v-if="detail"><div class="career-field"><label :for="`match-${kind}-version`">不可变原件版本</label><select :id="`match-${kind}-version`" :value="versionId" :disabled="locked || detailLoading" @change="chooseVersion(($event.target as HTMLSelectElement).value)"><option v-for="item in detail.versions" :key="item.id" :value="item.id">版本 {{ item.version_number }} · {{ item.title }}</option></select></div><div class="career-field"><label :for="`match-${kind}-structure`">独立候选集</label><select :id="`match-${kind}-structure`" :value="setId" :disabled="locked || setsLoading" @change="chooseSet(($event.target as HTMLSelectElement).value)"><option value="">请选择已审阅的候选集</option><option v-for="item in sets" :key="item.id" :value="item.id">{{ item.id.slice(0, 8) }} · 当前 r{{ item.revision }} · {{ item.confirmed_count }} 确认</option></select><small v-if="!setsLoading && !setsError && !sets.length">暂无候选集；请先生成并审阅来源。</small><div class="match-picker-actions"><button v-if="setsOffset" class="career-link-button" :disabled="locked || setsLoading" @click="chooseVersion(versionId, Math.max(0, setsOffset - 20))">上一页候选集</button><button v-if="setsOffset + sets.length < setsTotal" class="career-link-button" :disabled="locked || setsLoading" @click="chooseVersion(versionId, setsOffset + 20)">下一页候选集</button></div></div></template>
    <div v-if="set" class="career-field"><label :for="`match-${kind}-revision`">固定审阅修订（不会追随最新）</label><select :id="`match-${kind}-revision`" :value="revision" :disabled="locked || selectionLoading" @change="changeRevision(($event.target as HTMLSelectElement).value)"><option v-for="number in revisions" :key="number" :value="number">修订 {{ number }}{{ number === set.revision ? ' · 列表所见最新' : ' · 历史快照' }}</option></select><button class="career-link-button" :disabled="locked || selectionLoading" @click="readSelection">重新核对所选快照</button></div>
    <p v-if="selectionLoading" role="status" class="career-help">正在读取并校验原文、提取任务与引用…</p><p v-if="selectionError" class="career-error" role="alert">{{ selectionError }}</p><p v-if="selection" class="career-notice career-success">已绑定 r{{ selection.structure.revision }}；有 {{ confirmedForMatch(selection).length }} 项符合条件的确认条目。确认不代表资历核验。</p>
    <RouterLink class="career-text-link" :to="kind === 'resume' ? '/career/resume-analysis' : '/career/jobs'">前往{{ noun }}来源审阅 →</RouterLink>
  </template></section>
</template>
<style scoped>
.match-picker { min-width: 0; padding: 18px; border: 1px solid var(--c-line); border-radius: var(--app-radius-md); }
.match-picker h3 { font-size: var(--app-text-base); margin: 0 0 16px; }
.match-picker .career-field { margin-bottom: 16px; }
.match-picker-actions { display: flex; gap: 16px; flex-wrap: wrap; }
</style>
