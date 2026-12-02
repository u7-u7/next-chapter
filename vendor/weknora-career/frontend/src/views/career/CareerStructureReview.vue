<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { generateCareerStructure, getCareerStructure, listCareerStructureRevisions, listCareerStructures, saveCareerStructure } from '@/api/career'
import type { CareerClaimField, CareerClaimInput, CareerClaimKind, CareerClaimStatus, CareerDocumentKind, CareerStructure, CareerStructureRevision, CareerStructureSummary } from '@/types/career'
import { canonicalClaims, claimDraft, claimFields, claimKinds, claimProvenance, claimStatuses, fieldsByKind, kindsForSource, newClaim, newGroupId, structureBasisMatches, structureDiagnostic, structureEditable, structureError, summaryMatches, textDigest, updateClaim, validateClaims, validateStructure, validRange } from './structure'
import { documentIntent, documentTime } from './documents'
import { evidenceSegments, extractionLocator } from './extraction'
import { latestRead, requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
import CareerResumeDiagnosis from './CareerResumeDiagnosis.vue'
import CareerResumeModelDiagnosis from './CareerResumeModelDiagnosis.vue'
const emit = defineEmits<{ 'source-unavailable': [status: number] }>()
const props = withDefaults(defineProps<{ documentId: string; versionId: string; kind: CareerDocumentKind; sourceSha256: string; sourceText: string; extractionRunId?: string | null; locked?: boolean }>(), { extractionRunId: null, locked: false })
const sourceHash = ref(''), sourceError = ref(''), sourceReady = ref(false)
const sets = ref<CareerStructureSummary[]>([]), setsTotal = ref(0), setsOffset = ref(0), setsLoading = ref(false), setsError = ref('')
const active = ref<CareerStructure | null>(null), opening = ref(false), openError = ref(''), historical = ref(false)
const draft = ref<CareerClaimInput[]>([]), baseline = ref(''), selectedClaimId = ref(''), statusFilter = ref('all')
const generated = ref<CareerStructure | null>(null), generating = ref(false), generationError = ref('')
const saving = ref(false), checking = ref(false), writeError = ref(''), feedback = ref('')
const revisions = ref<CareerStructureRevision[]>([]), revisionsTotal = ref(0), revisionsOffset = ref(0), revisionsLoading = ref(false), revisionsError = ref('')
const modelDiagnosis = ref<{ canLeave: () => boolean } | null>(null)
const selectedRange = ref(0), sourceMark = ref<HTMLElement | null>(null)
const setsRead = latestRead(), setRead = latestRead(), revisionsRead = latestRead(), checkRead = latestRead()
const generateIntent = documentIntent()
let generation = 0, mounted = true, generateCycle = 0
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(clearPrivateState)
const source = computed(() => ({ documentId: props.documentId, versionId: props.versionId, kind: props.kind, sourceSha256: props.sourceSha256, extractionRunId: props.extractionRunId, textSha256: sourceHash.value, sourceText: props.sourceText }))
const runes = computed(() => Array.from(scopeChanged.value ? '' : props.sourceText))
const dirty = computed(() => !!active.value && !historical.value && canonicalClaims(draft.value) !== baseline.value)
const busy = computed(() => saving.value || checking.value || opening.value || props.locked)
const selected = computed(() => draft.value.find(claim => claim.id === selectedClaimId.value) || null)
const visibleClaims = computed(() => draft.value.filter(claim => statusFilter.value === 'all' || claim.status === statusFilter.value))
const activeRange = computed(() => { const range = selected.value?.evidence[selectedRange.value]; return range && validRange(range, runes.value.length) ? { ...range, locator: { type: 'text' } } : null })
const segments = computed(() => evidenceSegments(runes.value, activeRange.value))
const provenance = computed(() => selected.value ? claimProvenance(selected.value, runes.value) : null)
const groups = computed(() => [...new Set(draft.value.map(claim => claim.group_id))].map((id, index) => ({ id, label: `分组 ${index + 1}`, kind: draft.value.find(claim => claim.group_id === id)!.kind })))
const savedSelected = computed(() => active.value?.claims.find(claim => claim.id === selectedClaimId.value) || null)
const unchangedAttribution = computed(() => selected.value && savedSelected.value && canonicalClaims([{ ...selected.value, status: savedSelected.value.status }]) === canonicalClaims([savedSelected.value]))
function clearPrivateState() {
  generation++; setsRead.cancel(); setRead.cancel(); revisionsRead.cancel(); checkRead.cancel(); generateIntent.reset()
  sourceHash.value = ''; sourceReady.value = false; sourceError.value = ''; sets.value = []; setsTotal.value = 0; setsOffset.value = 0; setsLoading.value = false; setsError.value = ''
  active.value = null; draft.value = []; baseline.value = ''; selectedClaimId.value = ''; historical.value = false; opening.value = false; openError.value = ''; statusFilter.value = 'all'; selectedRange.value = 0
  generated.value = null; generating.value = false; generationError.value = ''; saving.value = false; checking.value = false; writeError.value = ''; feedback.value = ''
  revisions.value = []; revisionsTotal.value = 0; revisionsOffset.value = 0; revisionsLoading.value = false; revisionsError.value = ''
}
function diagnosisSourceUnavailable(status: number) { clearPrivateState(); emit('source-unavailable', status) }
function canLeave() { if (!scope.ensureCurrent()) return true; if (modelDiagnosis.value && !modelDiagnosis.value.canLeave()) return false; if (saving.value || props.locked) return false; return !dirty.value || window.confirm('有未保存的结构化审阅草稿。确认离开并放弃这些修改？') }
defineExpose({ canLeave, dirty, busy })
async function initialize() {
  clearPrivateState(); if (!scope.ensureCurrent()) return
  const epoch = generation
  try {
    const digest = await textDigest(props.sourceText)
    if (mounted && epoch === generation && scope.ensureCurrent()) { sourceHash.value = digest; sourceReady.value = true; await loadSets(0) }
  } catch { if (mounted && epoch === generation && scope.ensureCurrent()) sourceError.value = '无法校验原文来源，请在支持安全上下文的浏览器中重试；不使用未经绑定的证据。' }
}
async function loadSets(nextOffset = setsOffset.value) {
  if (!scope.ensureCurrent() || !sourceReady.value || setsLoading.value) return
  const request = setsRead.start(), epoch = generation
  setsLoading.value = true; setsError.value = ''
  try {
    const result = requireSuccess(await listCareerStructures(scope, props.kind, props.documentId, props.versionId, nextOffset, request.signal))
    if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) {
      if (!result.data.every(row => row.basis.document_id === props.documentId && row.basis.version_id === props.versionId && row.basis.document_kind === props.kind && row.basis.source_sha256 === props.sourceSha256)) throw new Error('wrong basis')
      sets.value = result.data; setsTotal.value = result.total; setsOffset.value = nextOffset
    }
  } catch (cause) { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) setsError.value = structureError(cause) }
  finally { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) setsLoading.value = false }
}
function applyStructure(value: CareerStructure, readOnly = false) {
  active.value = value; historical.value = readOnly || !structureEditable(value.basis); draft.value = value.claims.map(claimDraft); baseline.value = canonicalClaims(draft.value)
  selectedClaimId.value = draft.value[0]?.id || ''; selectedRange.value = 0; statusFilter.value = 'all'; writeError.value = ''; openError.value = ''
}
async function openSet(id: string, revision?: number) {
  if (!scope.ensureCurrent() || !sourceReady.value || !canLeave()) return
  const request = setRead.start(), epoch = generation, basis = { ...source.value }
  opening.value = true; openError.value = ''; feedback.value = ''; checkRead.cancel(); checking.value = false; revisionsRead.cancel(); revisionsLoading.value = false
  try {
    const result = requireSuccess(await getCareerStructure(scope, id, revision, request.signal))
    const valid = result.data.id === id && (revision === undefined || result.data.revision === revision) && await validateStructure(result.data, basis)
    if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) {
      if (!valid) throw new Error('invalid evidence')
      applyStructure(result.data, revision !== undefined); revisions.value = []; await loadRevisions(0)
    }
  } catch (cause) { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) openError.value = '未能安全打开候选集，或其来源/证据与当前原文不一致。原有草稿仍保留，请重新核对来源并重试。' }
  finally { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) opening.value = false }
}
async function generateSet() {
  if (!scope.ensureCurrent() || !sourceReady.value || generating.value || busy.value) return
  const epoch = generation, basis = { ...source.value }
  const key = generateIntent.forInput(JSON.stringify([props.documentId, props.versionId, props.extractionRunId, sourceHash.value, generateCycle]))
  generating.value = true; generationError.value = ''; feedback.value = ''
  try {
    const result = requireSuccess(await generateCareerStructure(scope, props.kind, props.documentId, props.versionId, key, props.extractionRunId || undefined))
    const valid = await validateStructure(result.data, basis)
    if (mounted && epoch === generation && scope.ensureCurrent()) {
      if (!valid) throw new Error('invalid evidence')
      generated.value = result.data; generateCycle++; generateIntent.reset()
      feedback.value = '候选集请求已确认。原有审阅和未保存草稿均未被替换；请显式打开返回的候选集。重放会返回原候选集的当前修订，不重新生成。'
      setsRead.cancel(); setsLoading.value = false; await loadSets(0)
    }
  } catch (cause) { if (mounted && epoch === generation && scope.ensureCurrent()) generationError.value = structureError(cause, true) }
  finally { if (mounted && epoch === generation && scope.ensureCurrent()) generating.value = false }
}
async function loadRevisions(nextOffset = revisionsOffset.value) {
  if (!scope.ensureCurrent() || !active.value || revisionsLoading.value) return
  const id = active.value.id, request = revisionsRead.start(), epoch = generation
  revisionsLoading.value = true; revisionsError.value = ''
  try {
    const result = requireSuccess(await listCareerStructureRevisions(scope, id, nextOffset, request.signal))
    if (request.isCurrent() && epoch === generation && active.value?.id === id && scope.ensureCurrent()) { revisions.value = result.data; revisionsTotal.value = result.total; revisionsOffset.value = nextOffset }
  } catch (cause) { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) revisionsError.value = structureError(cause) }
  finally { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) revisionsLoading.value = false }
}
function editClaim(patch: Partial<CareerClaimInput>) {
  if (!scope.ensureCurrent() || historical.value || busy.value || !selected.value) return
  const original = selected.value, next = updateClaim(original, patch)
  draft.value = draft.value.map(claim => claim.id === original.id ? next : claim)
  if (original.status === 'confirmed' && next.status === 'proposed') feedback.value = '已修改的确认条目已回到待审阅；需明确重新确认，并保存修订。'
  writeError.value = ''
}
function changeKind(kind: CareerClaimKind) { if (kindsForSource(props.kind).includes(kind) && selected.value && kind !== selected.value.kind) editClaim({ kind, field: fieldsByKind[kind].includes(selected.value.field) ? selected.value.field : 'statement', group_id: newGroupId() }) }
function changeGroup(id: string) { if (selected.value) editClaim({ group_id: id === 'new' ? newGroupId() : id }) }
function markClaim(status: CareerClaimStatus) {
  if (!scope.ensureCurrent() || historical.value || busy.value || !selected.value) return
  draft.value = draft.value.map(claim => claim.id === selectedClaimId.value ? { ...claimDraft(claim), status } : claim)
}
function addClaim() { if (!scope.ensureCurrent() || !active.value || historical.value || busy.value || draft.value.length >= 200) return; const claim = newClaim(); draft.value = [...draft.value, claim]; selectedClaimId.value = claim.id; statusFilter.value = 'all'; selectedRange.value = 0 }
function removeClaim() { if (!scope.ensureCurrent() || historical.value || busy.value || !selected.value || !window.confirm('仅从当前草稿移除此条目？已保存的历史修订不会被改写。')) return; draft.value = draft.value.filter(claim => claim.id !== selectedClaimId.value); selectedClaimId.value = draft.value[0]?.id || ''; selectedRange.value = 0 }
function addRange() { if (selected.value && selected.value.evidence.length < 5) editClaim({ evidence: [...selected.value.evidence.map(e => ({ ...e })), { start: 0, end: Math.min(1, runes.value.length) }] }) }
function editRange(index: number, field: 'start' | 'end', text: string) { if (selected.value) editClaim({ evidence: selected.value.evidence.map((range, i) => i === index ? { ...range, [field]: text === '' ? NaN : Number(text) } : { ...range }) }) }
function removeRange(index: number) { if (selected.value) { editClaim({ evidence: selected.value.evidence.filter((_, i) => i !== index).map(e => ({ ...e })) }); selectedRange.value = 0 } }
function literalValue() { if (selected.value?.evidence.length === 1 && activeRange.value) editClaim({ value: runes.value.slice(activeRange.value.start, activeRange.value.end).join('') }) }
function selectClaim(id: string) { if (!scope.ensureCurrent()) return; selectedClaimId.value = id; selectedRange.value = 0 }
function locateRange(index: number) { if (!scope.ensureCurrent()) return; selectedRange.value = index; nextTick(() => { sourceMark.value?.scrollIntoView({ block: 'center', behavior: 'auto' }); sourceMark.value?.focus() }) }
function cancelDraft() { if (!scope.ensureCurrent() || busy.value || !active.value || !canLeave()) return; applyStructure(active.value, historical.value); feedback.value = '已取消未保存修改，恢复当前已打开的修订。' }
async function saveDraft() {
  if (!scope.ensureCurrent() || busy.value || historical.value || !active.value || !dirty.value) return
  writeError.value = validateClaims(draft.value, props.sourceText, props.kind) || ''; feedback.value = ''; if (writeError.value) return
  const epoch = generation, id = active.value.id, revision = active.value.revision, claims = draft.value.map(claimDraft), basis = { ...source.value }
  saving.value = true
  try {
    const result = requireSuccess(await saveCareerStructure(scope, id, revision, claims))
    const valid = result.data.id === id && result.data.revision === revision + 1 && await validateStructure(result.data, basis)
    if (mounted && epoch === generation && scope.ensureCurrent() && active.value?.id === id) {
      if (!valid) throw new Error('invalid saved response')
      applyStructure(result.data); feedback.value = `修订 ${result.data.revision} 已保存。确认仅代表你的审阅决定，不是资历真实性核验。`; setsRead.cancel(); setsLoading.value = false; await Promise.all([loadSets(), loadRevisions(0)])
    }
  } catch (cause) { if (mounted && epoch === generation && scope.ensureCurrent()) writeError.value = structureError(cause, true) }
  finally { if (mounted && epoch === generation && scope.ensureCurrent()) saving.value = false }
}
async function reconcileSave() {
  if (!scope.ensureCurrent() || busy.value || historical.value || !active.value) return
  const request = checkRead.start(), epoch = generation, id = active.value.id, expected = active.value.revision, intent = canonicalClaims(draft.value), basis = { ...source.value }
  checking.value = true; feedback.value = ''
  try {
    const result = requireSuccess(await getCareerStructure(scope, id, undefined, request.signal))
    const valid = result.data.id === id && await validateStructure(result.data, basis)
    if (request.isCurrent() && epoch === generation && scope.ensureCurrent() && active.value?.id === id) {
      if (!valid) throw new Error('invalid source')
      if (result.data.revision >= expected && canonicalClaims(result.data.claims) === intent) { applyStructure(result.data); feedback.value = `服务端当前修订 ${result.data.revision} 与此草稿一致，已同步确认结果；未再次写入。`; await loadRevisions(0) }
      else writeError.value = `服务端当前为修订 ${result.data.revision}，内容与此草稿不同。草稿仍保留；请核对后显式加载最新修订，或继续保留草稿。`
    }
  } catch (cause) { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) writeError.value = structureError(cause) }
  finally { if (request.isCurrent() && epoch === generation && scope.ensureCurrent()) checking.value = false }
}
function beforeUnload(event: BeforeUnloadEvent) { if (dirty.value || busy.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(canLeave); onBeforeRouteUpdate(canLeave)
watch(() => [props.documentId, props.versionId, props.extractionRunId, props.sourceSha256, props.sourceText], initialize)
onMounted(() => { initialize(); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { mounted = false; generation++; setsRead.cancel(); setRead.cancel(); revisionsRead.cancel(); checkRead.cancel(); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<template>
  <section class="career-card structure-review" aria-labelledby="structure-review-title">
    <div class="career-card-heading"><div><h2 id="structure-review-title">有来源的结构化审阅</h2><p class="career-subtitle">规则候选 + 你的逐项决定；不是 AI 准确率、完整诊断或独立事实核验。</p></div><span class="career-badge">人工审阅</span></div>
    <CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" />
    <template v-else>
      <div class="career-notice"><span>ⓘ</span><span><strong>出现于原文 ≠ 资历真实；确认 ≠ 独立核验。</strong> “原文逐字支持”只证明值等于一个精确原文片段，不保证分类或真实性。改写与无依据新增属于手工陈述；引用只作上下文。规则审阅不写入普通知识库，也不调用模型；独立模型诊断只在另行配置并逐次明确确认后发送。</span></div>
      <p v-if="sourceError" class="career-error" role="alert">{{ sourceError }}</p><p v-else-if="!sourceReady" role="status" class="career-help">正在校验不可变原文…</p>
      <template v-else>
        <CareerResumeDiagnosis v-if="kind === 'resume'" :scope="scope" :source="source" :structure="dirty ? null : active" :locked="busy || generating" @source-unavailable="diagnosisSourceUnavailable" />
        <CareerResumeModelDiagnosis v-if="kind === 'resume'" ref="modelDiagnosis" :scope="scope" :source="source" :structure="dirty ? null : active" :locked="busy || generating" @source-unavailable="diagnosisSourceUnavailable" />
        <details class="structure-hashes"><summary>查看原件与文本的独立校验值</summary><dl><dt>原件 SHA-256</dt><dd>{{ sourceSha256 }}</dd><dt>当前{{ kind === 'resume' ? '提取' : '岗位原文' }}文本 SHA-256</dt><dd>{{ sourceHash }}</dd></dl><p>两者来源不同，不要求相等；所有证据都绑定当前文本与版本。切换原件不会自动继承旧证据。</p></details>
        <div class="structure-toolbar"><div><t-button theme="primary" variant="outline" :disabled="generating || busy || setsTotal >= 20" :loading="generating" @click="generateSet">{{ setsTotal ? '生成独立新候选集' : '生成规则候选集' }}</t-button><t-button variant="text" :disabled="setsLoading || busy" @click="loadSets()">刷新候选集</t-button></div><span class="career-help">每个来源版本最多 20 集；新生成不会覆盖或自动打开已有确认内容。</span></div>
        <p v-if="generationError" class="career-notice career-error" role="alert">{{ generationError }}</p><p v-if="feedback" class="career-notice career-success" role="status">{{ feedback }}</p><div v-if="generated" class="career-notice structure-generated"><span>返回候选集 {{ generated.id.slice(0, 8) }} · 修订 {{ generated.revision }}。原草稿保持不变。</span><t-button size="small" variant="outline" :disabled="busy" @click="openSet(generated.id)">打开此候选集</t-button></div>
        <div v-if="setsLoading" class="career-help" role="status">正在读取候选集…</div><p v-else-if="setsError" class="career-error" role="alert">{{ setsError }}</p><p v-else-if="!sets.length" class="career-help">当前没有已保存的候选集。生成会使用真实原文，不会预填资格或技能。</p><div v-else class="structure-set-list"><button v-for="item in sets" :key="item.id" class="structure-set" :class="{ active: active?.id === item.id }" :disabled="busy || !summaryMatches(item, source)" @click="openSet(item.id)"><strong>候选集 {{ item.id.slice(0, 8) }} · r{{ item.revision }}</strong><span>{{ item.claim_count }} 项 / {{ item.confirmed_count }} 项确认 · {{ documentTime(item.updated_at) }}</span><small v-if="!summaryMatches(item, source)">{{ item.basis.schema_version !== 'career-structure-v1' ? '此结构版本暂不支持读取；不会套用当前编辑器。' : '原文或解析尝试不同；请先切换对应来源，不移植旧锚点。' }}</small></button></div>
        <p v-if="openError" class="career-notice career-error" role="alert">{{ openError }}</p><p v-if="opening" role="status" class="career-help">正在核对来源并打开修订；原草稿在成功前不会丢失…</p>
        <template v-if="active"><div class="structure-active-title"><div><h3>候选集 {{ active.id.slice(0, 8) }} · 修订 {{ active.revision }}</h3><p class="career-help">{{ historical ? '历史修订，只读；原有证据不会被移植到新原件' : dirty ? '有未保存的审阅决定 / 修改' : '当前显示已保存修订' }}</p></div><span class="career-badge" :class="{ 'is-planned': historical || dirty }">{{ historical ? '历史只读' : dirty ? '草稿未保存' : '已保存' }}</span></div>
          <div v-if="historical" class="career-notice"><span>历史 / 非当前规则只读，不能覆盖原始快照或静默升级规则。</span><t-button size="small" variant="outline" :disabled="busy" @click="openSet(active.id)">返回最新修订</t-button></div>
          <p class="career-help">结构 {{ active.basis.schema_version }} · 规则 {{ active.basis.ruleset_version }} · 解析器 {{ active.basis.parser_version || '手工岗位原文' }}。按原版本展示；旧解析器位置覆盖可能不完整，历史不会静默重算。</p><div class="structure-columns"><section class="structure-source"><h3>绑定原文与范围高亮</h3><p class="career-help">共 {{ runes.length }} 个 Unicode 字符；[start,end) 区间，不是 UTF-16 位置。原文空白和换行保持不变。</p><pre class="structure-original" tabindex="0">{{ segments.before }}<mark v-if="activeRange" ref="sourceMark" tabindex="-1">{{ segments.selected }}</mark>{{ segments.after }}</pre></section><section><div class="structure-toolbar"><div class="career-field"><label for="claim-status-filter">筛选条目</label><select id="claim-status-filter" v-model="statusFilter"><option value="all">全部 {{ draft.length }} 项</option><option value="proposed">待审阅</option><option value="confirmed">已确认（不代表核验）</option><option value="rejected">已拒绝</option></select></div><t-button size="small" variant="outline" :disabled="historical || busy || draft.length >= 200" @click="addClaim">＋ 手工条目</t-button></div><ol class="structure-claim-list"><li v-for="claim in visibleClaims" :key="claim.id"><button :class="{ selected: claim.id === selectedClaimId }" @click="selectClaim(claim.id)"><span><strong>{{ claimKinds[claim.kind] }} / {{ claimFields[claim.field] }}</strong><small>{{ claimStatuses[claim.status] }}</small></span><span>{{ Array.from(claim.value).slice(0, 140).join('') || '尚未填写的草稿' }}</span></button></li></ol><p v-if="!visibleClaims.length" class="career-help">此筛选下没有条目；不会补入猜测内容。</p></section></div>
          <section v-if="selected" class="structure-editor"><div class="career-card-heading"><h3>逐项审阅</h3><span class="career-badge">{{ claimStatuses[selected.status] }}{{ dirty && !historical ? ' · 待保存' : '' }}</span></div><fieldset class="structure-fields" :disabled="historical || busy"><div class="career-form-grid"><div class="career-field"><label for="claim-kind">分类</label><select id="claim-kind" :value="selected.kind" @change="changeKind(($event.target as HTMLSelectElement).value as CareerClaimKind)"><option v-for="key in kindsForSource(kind)" :key="key" :value="key">{{ claimKinds[key] }}</option></select><small>更改分类会分到独立新组，并取消旧规则归因</small></div><div class="career-field"><label for="claim-field">字段</label><select id="claim-field" :value="selected.field" @change="editClaim({ field: ($event.target as HTMLSelectElement).value as CareerClaimField })"><option v-for="field in fieldsByKind[selected.kind]" :key="field" :value="field">{{ claimFields[field] }}</option></select></div><div class="career-field career-field-full"><label for="claim-group">分组（仅组织信息，不证明关系真实）</label><select id="claim-group" :value="selected.group_id" @change="changeGroup(($event.target as HTMLSelectElement).value)"><option v-for="group in groups.filter(g => g.kind === selected!.kind)" :key="group.id" :value="group.id">{{ group.label }}</option><option value="new">建立独立新组</option></select></div><div class="career-field career-field-full"><label for="claim-value">条目值</label><textarea id="claim-value" :value="selected.value" rows="5" @input="editClaim({ value: ($event.target as HTMLTextAreaElement).value })" /><small>{{ Array.from(selected.value).length }} / 4000 字符 · 不自动 trim、拼接或改写；编辑已确认条目会重回待审阅</small></div></div></fieldset>
            <div class="career-notice structure-provenance"><strong>{{ provenance?.origin === 'source_literal' ? '原文逐字支持（不等于资历真实）' : '手工陈述（需自行核实）' }}</strong><span>{{ provenance?.use === 'support' ? '值与一段精确原文一致；只证明文本出现，不验证分类或事实。' : provenance?.use === 'context' ? '引用仅提供上下文，不是这段改写的事实证明。' : '没有原文证据。确认也不会把它变成已核验事实。' }}</span><span v-if="savedSelected?.rule_id && unchangedAttribution" class="career-help">分组规则：{{ savedSelected.rule_id === 'section_literal' ? '显式标题下的原文行' : savedSelected.rule_id === 'explicit_field' ? '显式字段标签' : savedSelected.rule_id === 'unclassified_line' ? '未分类原文行' : '规则归因' }}；不是置信度。</span><span v-else class="career-help">无可沿用的自动规则归因；保存时由服务端重新计算来源性质。</span></div>
            <div class="structure-toolbar"><h4>证据范围（最多 5 段）</h4><t-button size="small" variant="outline" :disabled="historical || busy || selected.evidence.length >= 5" @click="addRange">添加范围</t-button></div><div v-for="(range, index) in selected.evidence" :key="index" class="structure-range"><div class="career-field"><label :for="`evidence-start-${index}`">起点 start</label><input :id="`evidence-start-${index}`" type="number" min="0" :max="runes.length" :value="range.start" :disabled="historical || busy" @input="editRange(index, 'start', ($event.target as HTMLInputElement).value)" /></div><div class="career-field"><label :for="`evidence-end-${index}`">终点 end（不含）</label><input :id="`evidence-end-${index}`" type="number" min="1" :max="runes.length" :value="range.end" :disabled="historical || busy" @input="editRange(index, 'end', ($event.target as HTMLInputElement).value)" /></div><div class="structure-range-actions"><button class="career-link-button" :disabled="!validRange(range, runes.length)" @click="locateRange(index)">在原文中定位</button><button class="career-link-button danger" :disabled="historical || busy" @click="removeRange(index)">移除此范围</button></div><pre v-if="validRange(range, runes.length)" class="structure-quote">{{ runes.slice(range.start, range.end).join('') }}</pre><p v-else class="career-error">范围无效；不会保存或生成替代引用。</p><p v-if="unchangedAttribution && savedSelected?.evidence[index]" class="career-help">位置覆盖：{{ savedSelected.evidence[index]!.coverage === 'full' ? '完整映射' : savedSelected.evidence[index]!.coverage === 'partial' ? '部分映射' : '位置未知' }}（不是语义准确率）<span v-for="(locator, i) in savedSelected.evidence[index]!.locators" :key="i"> · {{ extractionLocator({ start: range.start, end: range.end, locator }) }}</span></p></div><p v-if="!selected.evidence.length" class="career-help">没有来源范围。可保留为手工陈述，但不能标成已经被原文验证。</p><div class="structure-toolbar"><t-button size="small" variant="outline" :disabled="historical || busy || selected.evidence.length !== 1 || !activeRange" @click="literalValue">用这一段原文填充值</t-button><button class="career-link-button danger" :disabled="historical || busy" @click="removeClaim">从当前草稿移除此条目</button></div><div class="career-form-actions"><span class="career-help">确认 / 拒绝先记录在草稿，需保存整个修订才生效。</span><t-button variant="outline" :disabled="historical || busy" @click="markClaim('proposed')">恢复待审阅</t-button><t-button theme="danger" variant="outline" :disabled="historical || busy" @click="markClaim('rejected')">标记拒绝</t-button><t-button theme="primary" variant="outline" :disabled="historical || busy" @click="markClaim('confirmed')">我已审阅，标记确认</t-button></div></section>
          <div v-if="active.diagnostics.length" class="structure-diagnostics"><h4>规则审阅提示（不是完整诊断）</h4><ul><li v-for="(diagnostic, index) in active.diagnostics" :key="index">{{ structureDiagnostic(diagnostic.code) }}</li></ul><p v-if="dirty" class="career-help">以上基于已保存修订；保存后按新内容重新计算，不把旧提示当作草稿结论。</p></div>
          <p v-if="writeError" class="career-notice career-error" role="alert">{{ writeError }}</p><div v-if="!historical" class="career-form-actions"><span class="career-help">{{ saving ? '正在保存整个修订…' : dirty ? '当前审阅草稿尚未保存' : '已同步保存版本' }}</span><t-button variant="outline" :disabled="busy || !dirty" @click="cancelDraft">取消草稿</t-button><t-button variant="outline" :disabled="busy" :loading="checking" @click="reconcileSave">核对保存结果</t-button><t-button variant="text" :disabled="busy" @click="openSet(active.id)">加载最新（放弃草稿）</t-button><t-button theme="primary" :disabled="busy || !dirty || active.revision >= 50" :loading="saving" @click="saveDraft">保存整个修订</t-button></div>
          <details class="structure-history"><summary>不可变修订历史（{{ revisionsTotal }}）</summary><p v-if="revisionsLoading" role="status">正在读取历史…</p><p v-if="revisionsError" class="career-error" role="alert">{{ revisionsError }}</p><t-button size="small" variant="text" :disabled="revisionsLoading || busy" @click="loadRevisions()">刷新历史</t-button><ol><li v-for="item in revisions" :key="item.revision"><button class="career-link-button" :disabled="busy" @click="openSet(active.id, item.revision)">只读查看修订 {{ item.revision }} · {{ item.claim_count }} 项 / {{ item.confirmed_count }} 确认 · {{ documentTime(item.created_at) }}</button></li></ol><div class="career-pagination"><t-button size="small" variant="text" :disabled="revisionsOffset === 0 || revisionsLoading || busy" @click="loadRevisions(Math.max(0, revisionsOffset - 20))">上一页</t-button><span>{{ revisionsTotal }} 个修订</span><t-button size="small" variant="text" :disabled="revisionsOffset + revisions.length >= revisionsTotal || revisionsLoading || busy" @click="loadRevisions(revisionsOffset + 20)">下一页</t-button></div></details>
        </template>
      </template>
    </template>
  </section>
</template>

<style scoped>
.structure-review { margin-top: 22px; }
.structure-hashes, .structure-history { margin: 18px 0; font-size: var(--app-text-sm); color: var(--c-muted); }
.structure-hashes summary, .structure-history summary { cursor: pointer; }
.structure-hashes dd { margin: 4px 0 12px; overflow-wrap: anywhere; }
.structure-toolbar, .structure-active-title { display: flex; gap: 16px; justify-content: space-between; align-items: center; flex-wrap: wrap; margin: 18px 0; }
.structure-generated { align-items: center; justify-content: space-between; flex-wrap: wrap; }
.structure-set-list { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; margin: 16px 0; }
.structure-set { display: flex; flex-direction: column; gap: 6px; text-align: left; border: 1px solid var(--c-line); border-radius: var(--app-radius-md); background: var(--c-soft); color: var(--c-text); padding: 12px; font-size: var(--app-text-sm); overflow-wrap: anywhere; }
.structure-set span, .structure-set small { color: var(--c-muted); font-size: var(--app-text-xs); }
.structure-set.active { border-color: var(--c-brand); }
.structure-columns { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 22px; }
.structure-original, .structure-quote { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; font-size: var(--app-text-sm); background: var(--c-soft); border: 1px solid var(--c-line); border-radius: var(--app-radius-md); padding: 16px; line-height: 1.8; }
.structure-original { max-height: 500px; overflow: auto; }
.structure-original mark { background: var(--c-brand-soft); color: var(--c-text); outline: 2px solid var(--c-brand); }
.structure-claim-list { list-style: none; padding: 0; margin: 0; max-height: 500px; overflow: auto; }
.structure-claim-list li { margin-bottom: 10px; }
.structure-claim-list button { display: flex; flex-direction: column; gap: 8px; width: 100%; text-align: left; padding: 12px; border: 1px solid var(--c-line); border-radius: var(--app-radius-md); background: var(--c-surface); color: var(--c-text); font-size: var(--app-text-sm); overflow-wrap: anywhere; }
.structure-claim-list button.selected { border-color: var(--c-brand); background: var(--c-brand-soft); }
.structure-claim-list button > span:first-child { display: flex; gap: 10px; justify-content: space-between; }
.structure-claim-list small { color: var(--c-muted); white-space: nowrap; }
.structure-editor { margin-top: 22px; padding-top: 22px; border-top: 1px solid var(--c-line); }
.structure-fields { border: 0; padding: 0; margin: 0; min-width: 0; }
.structure-provenance { display: flex; flex-direction: column; margin-top: 18px; }
.structure-range { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; padding: 16px; margin: 14px 0; border: 1px solid var(--c-line); border-radius: var(--app-radius-md); }
.structure-range-actions, .structure-range > pre, .structure-range > p { grid-column: 1 / -1; margin: 0; }
.structure-range-actions { display: flex; gap: 18px; flex-wrap: wrap; }
.structure-diagnostics { padding: 16px; background: var(--c-soft); border-radius: var(--app-radius-md); font-size: var(--app-text-sm); color: var(--c-muted); }
.structure-history li { margin: 8px 0; }
@media (max-width: 1000px) { .structure-columns, .structure-set-list { grid-template-columns: 1fr; } }
</style>
