<script setup lang="ts">
import CareerDeletionImpact from '../../components/career/CareerDeletionImpact.vue'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import * as api from '@/api/career'
import type { CareerMatchAssessmentInput, CareerMatchReport, CareerMatchRevision, CareerMatchSummary, CareerMatchStatus } from '@/types/career'
import { documentIntent, documentTime } from './documents'
import { latestRead, requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import { confirmedForMatch, loadMatchSource, type MatchSource } from './matchSource'
import { assessmentDraft, canonicalAssessments, coverageLabel, exclusionLabels, formatBasisPoints, matchArithmetic, matchAccessLost, matchError, matchLabels, matchPinMatches, mergeMatchRevision, validateAssessments, validateMatchReport, type MatchRevisionChoice } from './matching'
import CareerMatchSourcePicker from './CareerMatchSourcePicker.vue'
import CareerScopeNotice from './CareerScopeNotice.vue'
const resume = ref<MatchSource | null>(null), job = ref<MatchSource | null>(null)
const rows = ref<CareerMatchSummary[]>([]), total = ref(0), offset = ref(0), loading = ref(false), listError = ref('')
const report = ref<CareerMatchReport | null>(null), boundResume = ref<MatchSource | null>(null), boundJob = ref<MatchSource | null>(null)
const draft = ref<CareerMatchAssessmentInput[]>([]), baseline = ref(''), historical = ref(false), pendingLatest = ref<CareerMatchReport | null>(null)
const mergeChoices = ref<Record<string, MatchRevisionChoice>>({})
const revisions = ref<CareerMatchRevision[]>([]), revisionsTotal = ref(0), revisionsOffset = ref(0), revisionError = ref(''), revisionsLoading = ref(false)
const busy = ref(false), error = ref(''), feedback = ref('')
const sourcePickerKey = ref(0)
const listRead = latestRead(), reportRead = latestRead(), historyRead = latestRead(), intent = documentIntent()
let epoch = 0, mounted = true
const { guard: scope, changed: scopeChanged, reload } = useCareerScope(clearPrivate)
const dirty = computed(() => !!report.value && !historical.value && canonicalAssessments(draft.value) !== baseline.value)
const preview = computed(() => draft.value.length && draft.value.every(item => Number.isInteger(item.weight) && item.weight >= 1 && item.weight <= 5 && Object.hasOwn(matchLabels, item.status)) ? matchArithmetic(draft.value) : null)
const resumeClaims = computed(() => boundResume.value ? confirmedForMatch(boundResume.value) : [])
const rebase = computed(() => {
  const base = report.value, latest = pendingLatest.value
  if (!base || !latest || historical.value || latest.revision <= base.revision) return null
  return mergeMatchRevision(base.assessments, draft.value, latest.assessments, mergeChoices.value)
})
const canUseLatest = computed(() => !!rebase.value && rebase.value.conflicts.every(({ local }) => !!mergeChoices.value[local.requirement_id]))
function clearComparison() { pendingLatest.value = null; mergeChoices.value = {} }
function clearPrivate() { epoch++; sourcePickerKey.value++; listRead.cancel(); reportRead.cancel(); historyRead.cancel(); intent.reset(); resume.value = null; job.value = null; rows.value = []; total.value = 0; offset.value = 0; loading.value = false; listError.value = ''; report.value = null; boundResume.value = null; boundJob.value = null; draft.value = []; baseline.value = ''; historical.value = false; clearComparison(); revisions.value = []; revisionsTotal.value = 0; revisionsOffset.value = 0; revisionError.value = ''; revisionsLoading.value = false; busy.value = false; error.value = ''; feedback.value = '' }
function privateAccessLoss(cause: unknown) {
  if (!matchAccessLost(cause)) return false
  // A definitive denial invalidates already loaded evidence too. Cancelling
  // reads and remounting both pickers prevents late private data reappearing.
  clearPrivate()
  error.value = `${matchError(cause)} 已清除本页报告、来源、草稿与历史，请重新选择可访问的来源。`
  listError.value = '报告列表尚未重新核对，请核对访问后手动刷新。'
  return true
}
function canLeave() { if (!scope.ensureCurrent()) return true; return !busy.value && (!dirty.value || window.confirm('有未保存的匹配审阅草稿，确认放弃并离开？')) }
function selected(kind: 'resume' | 'job', value: MatchSource | null) { if (busy.value || !scope.ensureCurrent()) return; if (kind === 'resume') resume.value = value; else job.value = value }
async function loadList(next = offset.value) {
  if (!scope.ensureCurrent() || loading.value) return
  const req = listRead.start(); loading.value = true; listError.value = ''
  try { const result = requireSuccess(await api.listCareerMatches(scope, next, req.signal)); if (req.isCurrent() && scope.ensureCurrent()) { rows.value = result.data; total.value = result.total; offset.value = next } }
  catch (e) { if (req.isCurrent() && scope.ensureCurrent() && !privateAccessLoss(e)) listError.value = matchError(e) }
  finally { if (req.isCurrent() && scope.ensureCurrent()) loading.value = false }
}
async function bind(value: CareerMatchReport, signal?: AbortSignal) {
  const [r, j] = await Promise.all([loadMatchSource(scope, 'resume', value.basis.resume.structure_id, value.basis.resume.revision, signal), loadMatchSource(scope, 'job', value.basis.job.structure_id, value.basis.job.revision, signal)])
  if (!validateMatchReport(value, r, j)) throw new Error('invalid match evidence')
  return { r, j }
}
function apply(value: CareerMatchReport, r: MatchSource, j: MatchSource, old = false) { report.value = value; boundResume.value = r; boundJob.value = j; draft.value = value.assessments.map(assessmentDraft); baseline.value = canonicalAssessments(draft.value); historical.value = old; clearComparison(); error.value = '' }
async function openReport(id: string, revision?: number, checkOnly = false) {
  if (!scope.ensureCurrent() || busy.value || (!checkOnly && !canLeave())) return
  if (checkOnly) clearComparison()
  else { historyRead.cancel(); revisionsLoading.value = false; revisions.value = []; revisionsTotal.value = 0; revisionsOffset.value = 0; revisionError.value = '' }
  const req = reportRead.start(), cycle = epoch; busy.value = true; error.value = ''; feedback.value = ''
  try { const value = requireSuccess(await api.getCareerMatch(scope, id, revision, req.signal)).data; if (value.id !== id || (revision !== undefined && value.revision !== revision)) throw new Error('wrong report'); const { r, j } = await bind(value, req.signal)
    if (mounted && cycle === epoch && req.isCurrent() && scope.ensureCurrent()) {
      if (checkOnly) {
        const original = report.value
        if (!original || original.id !== value.id || value.revision < original.revision ||
            !matchPinMatches(original.basis.resume, r) || !matchPinMatches(original.basis.job, j)) throw new Error('invalid comparison')
        report.value = { ...original, review_state: value.review_state }
        boundResume.value = r; boundJob.value = j; pendingLatest.value = value
        feedback.value = `服务端当前为 r${value.revision}。你的草稿仍保留。`
      }
      else { apply(value, r, j, revision !== undefined); revisions.value = []; await loadHistory(0) }
    }
  } catch (e) { if (mounted && cycle === epoch && req.isCurrent() && scope.ensureCurrent() && !privateAccessLoss(e)) error.value = matchError(e) }
  finally { if (mounted && cycle === epoch && req.isCurrent() && scope.ensureCurrent()) busy.value = false }
}
function useComparedRevision() {
  const latest = pendingLatest.value, resume = boundResume.value, job = boundJob.value, merged = rebase.value
  if (!scope.ensureCurrent() || busy.value || !latest || !resume || !job || !merged || !canUseLatest.value) return
  // Move the saved baseline forward, keeping the combined edits local until the next explicit CAS save.
  apply(latest, resume, job)
  draft.value = merged.items
  feedback.value = dirty.value ? `已按 r${latest.revision} 重新应用草稿。请核对并保存新修订。` : `已采用服务端 r${latest.revision}。`
  void loadHistory(0)
}
async function createReport() {
  if (!scope.ensureCurrent() || busy.value || !resume.value || !job.value || !canLeave()) return
  const r = resume.value, j = job.value, cycle = epoch
  const body = { resume_structure_id: r.structure.id, resume_revision: r.structure.revision, job_structure_id: j.structure.id, job_revision: j.structure.revision }
  const key = intent.forInput(JSON.stringify(body)); busy.value = true; error.value = ''; feedback.value = ''
  try { const value = requireSuccess(await api.createCareerMatch(scope, { ...body, idempotency_key: key })).data
    if (!validateMatchReport(value, r, j)) throw new Error('invalid result')
    if (mounted && cycle === epoch && scope.ensureCurrent()) { apply(value, r, j); intent.reset(); feedback.value = '已保存待核对报告；未知不等于技能差距。'; await loadList(0); await loadHistory(0) }
  } catch (e) { if (mounted && cycle === epoch && scope.ensureCurrent() && !privateAccessLoss(e)) error.value = matchError(e, true) }
  finally { if (mounted && cycle === epoch && scope.ensureCurrent()) busy.value = false }
}
function changeStatus(item: CareerMatchAssessmentInput, value: string) { if (busy.value || historical.value || rebase.value || !scope.ensureCurrent()) return; item.status = value as CareerMatchStatus; if (value === 'gap' || value === 'unknown') item.evidence_claim_ids = [] }
async function save() {
  if (!scope.ensureCurrent() || busy.value || historical.value || rebase.value || !report.value || !boundResume.value || !boundJob.value) return
  const validation = validateAssessments(draft.value, boundResume.value, boundJob.value); if (validation) { error.value = validation; return }
  const original = report.value, r = boundResume.value, j = boundJob.value, cycle = epoch; busy.value = true; error.value = ''; feedback.value = ''
  try { const value = requireSuccess(await api.saveCareerMatch(scope, original.id, original.revision, draft.value.map(assessmentDraft))).data
    if (value.id !== original.id || value.revision !== original.revision + 1 || !validateMatchReport(value, r, j)) throw new Error('invalid revision')
    if (mounted && cycle === epoch && scope.ensureCurrent()) { apply(value, r, j); feedback.value = '审阅已保存为不可变新修订。'; await loadList(); await loadHistory(0) }
  } catch (e) { if (mounted && cycle === epoch && scope.ensureCurrent() && !privateAccessLoss(e)) error.value = matchError(e, true) }
  finally { if (mounted && cycle === epoch && scope.ensureCurrent()) busy.value = false }
}
async function loadHistory(next = revisionsOffset.value) {
  if (!scope.ensureCurrent() || !report.value || revisionsLoading.value) return
  const id = report.value.id, req = historyRead.start(); revisionsLoading.value = true; revisionError.value = ''
  try { const result = requireSuccess(await api.listCareerMatchRevisions(scope, id, next, req.signal)); if (req.isCurrent() && scope.ensureCurrent() && report.value?.id === id) { revisions.value = result.data; revisionsTotal.value = result.total; revisionsOffset.value = next } }
  catch (e) { if (req.isCurrent() && scope.ensureCurrent() && !privateAccessLoss(e)) revisionError.value = matchError(e) }
  finally { if (req.isCurrent() && scope.ensureCurrent()) revisionsLoading.value = false }
}
async function remove() {
  if (!scope.ensureCurrent() || busy.value || historical.value || rebase.value || !report.value || !window.confirm('删除这份报告及全部修订？依赖本报告（含历史修订）的学习计划、版本及打卡也将连带删除；未关联的人工计划不受影响。依赖被删除报告或计划（含历史）的私有成长记忆及全部修订也会删除；无关联手写记忆不受影响。原始简历和 JD 不会删除。此操作不等于清除备份或已下载副本。')) return
  const current = report.value, cycle = epoch; busy.value = true; error.value = ''
  try { const result = await deletionImpact.value?.request({kind:'match',id:current.id,expected_revision:current.revision,operation:'delete'}); if (!result) return; if (mounted && cycle === epoch && scope.ensureCurrent()) { reportRead.cancel(); historyRead.cancel(); report.value = null; boundResume.value = null; boundJob.value = null; draft.value = []; baseline.value = ''; revisions.value = []; clearComparison(); feedback.value = '报告已删除，原件保留。'; await loadList(0) } }
  catch (e) { if (mounted && cycle === epoch && scope.ensureCurrent() && !privateAccessLoss(e)) error.value = matchError(e, true) }
  finally { if (mounted && cycle === epoch && scope.ensureCurrent()) busy.value = false }
}
function beforeUnload(event: BeforeUnloadEvent) { if (scope.ensureCurrent() && (dirty.value || busy.value)) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(canLeave); onBeforeRouteUpdate(canLeave)
onMounted(() => { void loadList(0); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { mounted = false; clearPrivate(); window.removeEventListener('beforeunload', beforeUnload) })
const deletionImpact = ref<InstanceType<typeof CareerDeletionImpact> | null>(null)
const deletionBlocking = ref(false)
</script>
<template><CareerDeletionImpact ref="deletionImpact" :scope="scope" :scope-changed="scopeChanged" @private-gone="clearPrivate()" @blocking="deletionBlocking = $event"/>
  <CareerScopeNotice v-if="scopeChanged" @reload="reload" />
  <div v-else class="career-match">
    <header><p class="career-eyebrow">证据审阅 · 个人求职准备</p><h1>岗位匹配</h1><p>只比较你选定并确认的材料。先逐项核对，再查看透明的证据覆盖；这不是录用概率或客观能力准确率。</p></header>
    <p class="career-notice">当前为人工审阅工作流，不自动推断语义、资历或敏感属性。请先在 JD 审阅中移除不适合评分的要求；完整 AI 匹配和私有 RAG 尚未接入。</p>
    <div class="match-sources"><CareerMatchSourcePicker :key="`resume-${sourcePickerKey}`" kind="resume" :locked="busy" @selected="selected('resume', $event)" /><CareerMatchSourcePicker :key="`job-${sourcePickerKey}`" kind="job" :locked="busy" @selected="selected('job', $event)" /></div>
    <button class="career-button" :disabled="busy || !resume || !job" @click="createReport">{{ busy ? '正在处理…' : '用固定修订创建待核对报告' }}</button>
    <p v-if="error" class="career-error" role="alert">{{ error }}</p><p v-if="feedback" class="career-notice" role="status">{{ feedback }}</p>
    <section class="career-panel"><h2>已保存报告</h2><button class="career-link-button" :disabled="loading" @click="loadList()">刷新列表</button><p v-if="loading" role="status">读取中…</p><p v-if="listError" class="career-error" role="alert">{{ listError }}</p><p v-if="!loading && !listError && !rows.length">暂无报告。先完成简历与 JD 的来源审阅。</p>
      <ul class="match-list"><li v-for="row in rows" :key="row.id"><button class="career-link-button" :disabled="busy" @click="openReport(row.id)">{{ row.id.slice(0, 8) }} · r{{ row.revision }} · {{ documentTime(row.updated_at) }}</button><span>{{ coverageLabel(row.totals) }} · {{ row.selection_counts.eligible_requirement_count }} 项已选要求</span></li></ul>
      <button v-if="offset" class="career-link-button" :disabled="loading" @click="loadList(Math.max(0, offset - 20))">上一页</button><button v-if="offset + rows.length < total" class="career-link-button" :disabled="loading" @click="loadList(offset + 20)">下一页</button>
    </section>
    <section v-if="report && boundResume && boundJob" class="career-panel">
      <h2>报告 r{{ report.revision }}{{ historical ? ' · 历史只读' : '' }}</h2><p>简历：{{ boundResume.title }} · 原件 v{{ boundResume.version.version_number }} · 结构化 r{{ report.basis.resume.revision }}<br>JD：{{ boundJob.title }} · 原件 v{{ boundJob.version.version_number }} · 结构化 r{{ report.basis.job.revision }}</p>
      <details><summary>查看固定来源标识与摘要</summary><p class="match-identifiers">简历候选集 {{ report.basis.resume.structure_id }} / r{{ report.basis.resume.revision }}<br>原件 {{ report.basis.resume.source.version_id }} / SHA-256 {{ report.basis.resume.source.source_sha256 }}<br>文本 SHA-256 {{ report.basis.resume.source.text_sha256 }}<br>JD 候选集 {{ report.basis.job.structure_id }} / r{{ report.basis.job.revision }}<br>原件 {{ report.basis.job.source.version_id }} / SHA-256 {{ report.basis.job.source.source_sha256 }}<br>文本 SHA-256 {{ report.basis.job.source.text_sha256 }}</p></details>
      <p v-if="boundResume.currentVersionNumber > boundResume.version.version_number" class="career-notice">简历已有原件 v{{ boundResume.currentVersionNumber }}。本报告仍使用 v{{ boundResume.version.version_number }}。</p>
      <p v-if="boundJob.currentVersionNumber > boundJob.version.version_number" class="career-notice">JD 已有原件 v{{ boundJob.currentVersionNumber }}。本报告仍使用 v{{ boundJob.version.version_number }}。</p>
      <p v-if="report.review_state.resume_changed || report.review_state.job_changed" class="career-notice">来源已有新审阅修订（简历 r{{ report.review_state.resume_current_revision }} / JD r{{ report.review_state.job_current_revision }}），本报告仍绑定原快照，不自动迁移依据。</p>
      <p>已选 {{ report.selection.eligible_requirement_count }} / {{ report.selection.total_job_claims }} 条 JD 记录；排除 {{ report.selection.excluded_count }} 条，其中待审阅 {{ report.selection.pending_count }}、已拒绝 {{ report.selection.rejected_count }}、其他类型 {{ report.selection.confirmed_other_count }}。不代表整个岗位的完整覆盖。解析可能只覆盖部分原件，未出现的内容不能推断为不存在；引用定位的完整性不等于能力真实性。</p>
      <details v-if="report.selection.excluded.length"><summary>查看未纳入的条目</summary><ul><li v-for="item in report.selection.excluded" :key="item.claim_id">{{ boundJob.structure.claims.find(c => c.id === item.claim_id)?.value }}：{{ exclusionLabels[item.reason] }}</li></ul></details>
      <p v-if="!preview && draft.length" class="career-error">请先修正权重和状态，再查看覆盖预览。</p><p v-if="preview" class="career-notice">{{ dirty ? '未保存预览' : '已保存覆盖结果' }}：{{ coverageLabel(preview) }} · 加权已审阅 {{ formatBasisPoints(preview.assessed_basis_points) }} · 已核对 {{ preview.assessed_count }}/{{ preview.requirement_count }} 项。支持半单位 {{ preview.earned_half_units }}/{{ preview.possible_half_units }}。区间仅表示未知项的量表上下界。</p>
      <fieldset v-for="(item, index) in draft" :key="item.requirement_id" class="match-assessment" :disabled="busy || historical || !!rebase"><legend>要求 {{ index + 1 }}：{{ boundJob.structure.claims.find(c => c.id === item.requirement_id)?.value }}</legend>
        <p class="career-help">{{ boundJob.structure.claims.find(c => c.id === item.requirement_id)?.origin === 'manual' ? '人工提供 / 改写，不代表原文直接支持' : '原文字面条目，不代表资历已核验' }}</p>
        <details v-if="boundJob.structure.claims.find(c => c.id === item.requirement_id)?.evidence.length"><summary>岗位要求的原文依据</summary><p v-for="(evidence, n) in boundJob.structure.claims.find(c => c.id === item.requirement_id)?.evidence" :key="n" class="match-identifiers">字符 {{ evidence.start }}–{{ evidence.end }}（定位覆盖：{{ evidence.coverage === 'full' ? '完整' : evidence.coverage === 'partial' ? '部分' : '未知' }}）：{{ evidence.quote }}</p></details>
        <div class="career-field"><label :for="`weight-${index}`">重要性权重（1–5）</label><input :id="`weight-${index}`" v-model.number="item.weight" type="number" min="1" max="5" step="1"></div>
        <div class="career-field"><label :for="`status-${index}`">人工审阅状态</label><select :id="`status-${index}`" :value="item.status" @change="changeStatus(item, ($event.target as HTMLSelectElement).value)"><option v-for="(label, value) in matchLabels" :key="value" :value="value">{{ label }}</option></select></div>
        <fieldset v-if="item.status === 'supported' || item.status === 'partial'"><legend>固定简历修订的已确认依据（最多10项）</legend><label v-for="claim in resumeClaims" :key="claim.id" class="match-evidence"><input v-model="item.evidence_claim_ids" type="checkbox" :value="claim.id">{{ claim.value }} · {{ claim.origin === 'manual' ? '人工自述' : '原文字面' }}<small v-for="(evidence, n) in claim.evidence" :key="n">原文字符 {{ evidence.start }}–{{ evidence.end }}（定位覆盖：{{ evidence.coverage === 'full' ? '完整' : evidence.coverage === 'partial' ? '部分' : '未知' }}）：{{ evidence.quote }}</small></label></fieldset>
        <div class="career-field"><label :for="`reason-${index}`">理由（部分支持需说明未覆盖部分；明确差距不能仅因缺少信息）</label><textarea :id="`reason-${index}`" v-model="item.reason" rows="3" /></div>
        <p class="career-help">当前贡献 {{ item.status === 'supported' ? item.weight * 2 : item.status === 'partial' ? item.weight : 0 }} / {{ item.weight * 2 }} 半单位{{ item.status === 'unknown' ? '，此项仍待核对' : '' }}</p>
      </fieldset>
      <div class="match-actions"><button class="career-button" :disabled="busy || historical || !!rebase || !dirty" @click="save">保存新修订</button><button class="career-link-button" :disabled="busy" @click="openReport(report.id, undefined, true)">核对服务端当前结果（保留草稿）</button><button class="career-link-button" :disabled="busy" @click="openReport(report.id)">重新加载最新（确认放弃草稿）</button><button class="career-link-button" :disabled="busy || historical || !!rebase" @click="remove">删除报告及历史</button></div>
      <section v-if="pendingLatest" class="match-comparison" aria-labelledby="match-comparison-title">
        <h3 id="match-comparison-title">服务端 r{{ pendingLatest.revision }}</h3>
        <template v-if="rebase">
          <p>不同要求上的改动会一起保留。同一要求有不同改动时，请选择保留哪组权重、状态、证据和理由。</p>
          <fieldset v-for="({ local, latest }, index) in rebase.conflicts" :key="local.requirement_id" class="match-assessment" :disabled="busy">
            <legend>{{ boundJob.structure.claims.find(claim => claim.id === local.requirement_id)?.value }}</legend>
            <label class="match-evidence" v-for="option in ([{ key: 'local', label: '保留我的修改', item: local }, { key: 'latest', label: '采用服务端修改', item: latest }] as const)" :key="option.key">
              <input v-model="mergeChoices[local.requirement_id]" type="radio" :name="`match-choice-${index}`" :value="option.key">
              {{ option.label }} · {{ matchLabels[option.item.status] }} · 权重 {{ option.item.weight }}
              <small v-if="option.item.reason">{{ option.item.reason }}</small>
              <small v-for="id in option.item.evidence_claim_ids" :key="id">依据：{{ resumeClaims.find(claim => claim.id === id)?.value }}</small>
            </label>
          </fieldset>
          <button class="career-button" :disabled="busy || !canUseLatest" @click="useComparedRevision">将核对结果应用到草稿</button>
        </template>
        <details v-else><summary>查看服务端审阅</summary><ul><li v-for="item in pendingLatest.assessments" :key="item.requirement_id">{{ boundJob.structure.claims.find(c => c.id === item.requirement_id)?.value }} · {{ matchLabels[item.status] }} · 权重 {{ item.weight }} · {{ item.reason }}</li></ul></details>
        <button class="career-link-button" :disabled="busy" @click="clearComparison">关闭对比</button>
      </section>
      <h3>不可变修订历史</h3><p v-if="revisionsLoading" role="status">读取历史中…</p><p v-if="revisionError" class="career-error">{{ revisionError }}</p><button class="career-link-button" :disabled="busy || revisionsLoading" @click="loadHistory()">刷新历史</button><ul><li v-for="rev in revisions" :key="rev.revision"><button class="career-link-button" :disabled="busy" @click="openReport(report.id, rev.revision)">r{{ rev.revision }} · {{ documentTime(rev.created_at) }} · {{ coverageLabel(rev.totals) }}</button></li></ul><button v-if="revisionsOffset" class="career-link-button" :disabled="revisionsLoading" @click="loadHistory(Math.max(0, revisionsOffset - 20))">上一页历史</button><button v-if="revisionsOffset + revisions.length < revisionsTotal" class="career-link-button" :disabled="revisionsLoading" @click="loadHistory(revisionsOffset + 20)">下一页历史</button>
    </section>
  </div>
</template>
<style scoped>
.career-panel { background: var(--c-surface); border: 1px solid var(--c-line); border-radius: var(--app-radius-lg); padding: 24px; min-width: 0; }
.career-button { background: var(--c-brand); color: var(--c-bg); border: 0; border-radius: var(--app-radius-md); padding: 12px 18px; cursor: pointer; font: inherit; }
.career-button:disabled { opacity: .55; cursor: not-allowed; }
.career-match { display: grid; gap: 24px; min-width: 0; }
.match-sources { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 24px; }
.match-list { padding: 0; list-style: none; }
.match-list li, .match-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 16px; padding: 8px 0; }
.match-assessment { min-width: 0; margin: 24px 0; padding: 18px; border: 1px solid var(--c-line); border-radius: var(--app-radius-md); }
.match-assessment legend { overflow-wrap: anywhere; font-weight: 600; }
.match-evidence { display: block; padding: 8px 0; overflow-wrap: anywhere; }
.match-comparison { margin: 16px 0; overflow-wrap: anywhere; }
.match-comparison > button { margin: 8px 16px 0 0; }
.match-identifiers { overflow-wrap: anywhere; white-space: pre-wrap; }
.match-evidence small { display: block; color: var(--c-muted); white-space: pre-wrap; }
textarea { width: 100%; box-sizing: border-box; }
@media (max-width: 760px) { .match-sources { grid-template-columns: 1fr; } }
</style>
