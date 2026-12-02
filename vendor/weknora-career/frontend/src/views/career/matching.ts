import type { CareerMatchAssessmentInput, CareerMatchPin, CareerMatchReport, CareerMatchSelection, CareerMatchStatus, CareerMatchTotals } from '../../types/career'
import type { MatchSource } from './matchSource'
import { responseStatus } from './applications'
import { mergeRevisionValue } from './state'
const confirmedForMatch = (source: MatchSource) => source.structure.claims.filter(claim => claim.status === 'confirmed' && (source.structure.basis.document_kind === 'resume' || claim.kind === 'jd_requirement'))
export const matchRubric = 'reviewed-evidence-coverage-v1'
export const matchLabels: Record<CareerMatchStatus, string> = { supported: '人工判断：有支持', partial: '人工判断：部分支持', gap: '人工判断：明确差距', unknown: '待核对 / 信息未知' }
export const exclusionLabels = { pending: '待审阅，未纳入', rejected: '该修订已拒绝，未纳入', confirmed_other: '已确认但非岗位要求，未纳入' }
export const assessmentDraft = (item: CareerMatchAssessmentInput): CareerMatchAssessmentInput => ({ requirement_id: item.requirement_id, weight: item.weight, status: item.status, evidence_claim_ids: [...item.evidence_claim_ids], reason: item.reason })
export const canonicalAssessments = (items: CareerMatchAssessmentInput[]) => JSON.stringify(items.map(assessmentDraft).sort((a, b) => a.requirement_id.localeCompare(b.requirement_id)).map(item => ({ ...item, evidence_claim_ids: [...item.evidence_claim_ids].sort() })))
export type MatchRevisionChoice = 'local' | 'latest'

export function mergeMatchRevision(base: CareerMatchAssessmentInput[], draft: CareerMatchAssessmentInput[], latest: CareerMatchAssessmentInput[], choices: Record<string, MatchRevisionChoice>) {
  const originalByID = new Map(base.map(item => [item.requirement_id, item]))
  const draftByID = new Map(draft.map(item => [item.requirement_id, item]))
  if (originalByID.size !== latest.length || draftByID.size !== latest.length || draft.length !== latest.length) return null

  const items: CareerMatchAssessmentInput[] = []
  const conflicts: { local: CareerMatchAssessmentInput; latest: CareerMatchAssessmentInput }[] = []
  const equal = (a: CareerMatchAssessmentInput, b: CareerMatchAssessmentInput) => canonicalAssessments([a]) === canonicalAssessments([b])
  for (const fresh of latest) {
    const original = originalByID.get(fresh.requirement_id), local = draftByID.get(fresh.requirement_id)
    if (!original || !local) return null
    // Keep an assessment together so a reason or citation cannot be assigned to a different decision.
    const merged = mergeRevisionValue(original, local, fresh, equal)
    if (!merged) conflicts.push({ local, latest: fresh })
    items.push(assessmentDraft(merged ? merged.value : choices[fresh.requirement_id] === 'local' ? local : fresh))
  }
  return { items, conflicts }
}

export function matchPinMatches(pin: CareerMatchPin, source: MatchSource) {
  return pin?.structure_id === source.structure.id && pin.revision === source.structure.revision && Object.keys(source.structure.basis).every(key => pin.source?.[key as keyof typeof pin.source] === source.structure.basis[key as keyof typeof pin.source])
}
export function validateAssessments(items: CareerMatchAssessmentInput[], resume: MatchSource, job: MatchSource): string | null {
  const requirements = new Set(confirmedForMatch(job).map(claim => claim.id)), evidence = new Set(confirmedForMatch(resume).map(claim => claim.id)), seen = new Set<string>()
  if (!requirements.size || !evidence.size) return '请先在两个固定来源修订中确认可用条目。'
  if (!Array.isArray(items) || items.length !== requirements.size || items.length > 200) return '必须完整提交全部已选岗位要求，不能省略未知条目。'
  for (const item of items) {
    if (!item || !requirements.has(item.requirement_id) || seen.has(item.requirement_id)) return '要求引用无效或重复；不能移植其他来源的条目。'
    seen.add(item.requirement_id)
    if (!Number.isInteger(item.weight) || item.weight < 1 || item.weight > 5 || !Object.hasOwn(matchLabels, item.status)) return '权重需为 1–5 的整数，并明确选择审阅状态。'
    if (typeof item.reason !== 'string' || Array.from(item.reason).length > 2000 || /[\x00-\x08\x0B\x0C\x0E-\x1F\x7F-\x9F]|[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/.test(item.reason)) return '理由最多 2000 个有效 Unicode 字符，不接受控制字符。'
    if (!Array.isArray(item.evidence_claim_ids) || item.evidence_claim_ids.length > 10 || new Set(item.evidence_claim_ids).size !== item.evidence_claim_ids.length || item.evidence_claim_ids.some(id => !evidence.has(id))) return '每项最多选择 10 个该固定简历修订中已确认的条目，不接受其他快照引用。'
    if (item.status === 'supported' || item.status === 'partial') { if (!item.evidence_claim_ids.length || !item.reason.trim()) return '有支持 / 部分支持必须选择简历依据并解释理由；部分支持还需说明未覆盖的部分。' }
    else if (item.evidence_claim_ids.length || (item.status === 'gap' && !item.reason.trim())) return '未知 / 明确差距不附支持引用；明确差距必须有判断理由，信息缺失请保持未知。'
  }
  if (new TextEncoder().encode(JSON.stringify({ expected_revision: 50, assessments: items.map(assessmentDraft) })).length > 1024 * 1024) return '整体审阅超过 1 MiB，不能静默截断。'
  return null
}
// Preview and response consistency checks only; domain authorization and stored totals remain server-owned.
export function matchArithmetic(items: CareerMatchAssessmentInput[]): CareerMatchTotals {
  const total_weight = items.reduce((sum, item) => sum + item.weight, 0), possible_half_units = total_weight * 2
  const unknown_weight = items.reduce((sum, item) => sum + (item.status === 'unknown' ? item.weight : 0), 0)
  const earned_half_units = items.reduce((sum, item) => sum + (item.status === 'supported' ? item.weight * 2 : item.status === 'partial' ? item.weight : 0), 0)
  const assessed_count = items.filter(item => item.status !== 'unknown').length
  const round = (n: number, d: number) => d ? Math.floor((n * 10000 + d / 2) / d) : 0
  return { requirement_count: items.length, assessed_count, total_weight, unknown_weight, earned_half_units, possible_half_units, score_basis_points: assessed_count ? round(earned_half_units, possible_half_units) : null, lower_basis_points: possible_half_units ? Math.floor(earned_half_units * 10000 / possible_half_units) : 0, upper_basis_points: possible_half_units ? Math.ceil((earned_half_units + unknown_weight * 2) * 10000 / possible_half_units) : 0, assessed_basis_points: round(total_weight - unknown_weight, total_weight) }
}
export function expectedSelection(job: MatchSource): CareerMatchSelection {
  const claims = job.structure.claims, eligible = confirmedForMatch(job)
  const excluded: CareerMatchSelection['excluded'] = claims.filter(claim => !eligible.some(value => value.id === claim.id)).map(claim => ({ claim_id: claim.id, reason: claim.status === 'proposed' ? 'pending' : claim.status === 'rejected' ? 'rejected' : 'confirmed_other' }))
  return { total_job_claims: claims.length, eligible_requirement_count: eligible.length, excluded_count: excluded.length, pending_count: excluded.filter(item => item.reason === 'pending').length, rejected_count: excluded.filter(item => item.reason === 'rejected').length, confirmed_other_count: excluded.filter(item => item.reason === 'confirmed_other').length, excluded }
}
export function validateMatchReport(report: CareerMatchReport, resume: MatchSource, job: MatchSource) {
  if (!report || report.rubric_version !== matchRubric || !Number.isInteger(report.revision) || report.revision < 1 || !matchPinMatches(report.basis?.resume, resume) || !matchPinMatches(report.basis?.job, job) || validateAssessments(report.assessments, resume, job)) return false
  const totals = matchArithmetic(report.assessments), selection = expectedSelection(job), state = report.review_state
  if (!state || !Number.isInteger(state.resume_current_revision) || state.resume_current_revision < report.basis.resume.revision || !Number.isInteger(state.job_current_revision) || state.job_current_revision < report.basis.job.revision || state.resume_changed !== (state.resume_current_revision !== report.basis.resume.revision) || state.job_changed !== (state.job_current_revision !== report.basis.job.revision)) return false
  if (Object.keys(totals).some(key => report.totals?.[key as keyof CareerMatchTotals] !== totals[key as keyof CareerMatchTotals])) return false
  if (Object.keys(selection).filter(key => key !== 'excluded').some(key => report.selection?.[key as keyof CareerMatchSelection] !== selection[key as keyof CareerMatchSelection])) return false
  if (!Array.isArray(report.selection.excluded) || report.selection.excluded.length !== selection.excluded.length || new Set(report.selection.excluded.map(item => item.claim_id)).size !== selection.excluded.length || report.selection.excluded.some(item => !selection.excluded.some(expected => expected.claim_id === item.claim_id && expected.reason === item.reason))) return false
  return report.assessments.every(item => item.possible_half_units === item.weight * 2 && item.earned_half_units === (item.status === 'supported' ? item.weight * 2 : item.status === 'partial' ? item.weight : 0))
}
export const formatBasisPoints = (value: number) => `${(value / 100).toFixed(2)}%`
export function coverageLabel(totals: CareerMatchTotals) { return totals.score_basis_points === null ? '待核对' : totals.unknown_weight ? `${formatBasisPoints(totals.lower_basis_points)}–${formatBasisPoints(totals.upper_basis_points)}` : formatBasisPoints(totals.score_basis_points) }
export function matchAccessLost(error: unknown): boolean {
  const e = error as { response?: { status?: number }; error?: { code?: number } } | null
  return [401, 403, 404].includes(e?.response?.status ?? responseStatus(error) ?? 0) || [1001, 1002, 1003].includes(e?.error?.code ?? 0)
}
export function matchError(error: unknown, write = false) {
  const e = error as { response?: { status?: number }; error?: { code?: number; details?: { reason?: string } } } | null, status = e?.response?.status ?? responseStatus(error)
  if (status === 409 || e?.error?.code === 1005) return '报告修订发生冲突。草稿已保留；先核对当前保存结果，再决定是否加载最新，绝不自动覆盖。'
  if (status === 413 || e?.error?.details?.reason === 'match_capacity_exceeded') return '达到报告、修订或容量边界：每账号 200 份报告、每份 50 修订、每项 10 个依据、理由 2000 字、请求 1 MiB。不会删除历史腾空间。'
  if (status === 404 || e?.error?.code === 1003) return '报告或固定来源不存在 / 已不可访问；删除后不会重建旧报告。'
  if (status === 401 || status === 403 || [1001, 1002].includes(e?.error?.code || 0)) return '当前登录或成员权限无法访问这份私人报告，请核对账号与工作空间。'
  if (status === 422 || status === 400 || e?.error?.code === 1010) return '审阅内容或固定来源不符合要求，请检查全部条目、确认状态与引用。'
  return write ? '写入结果尚未确认；草稿和创建意图已保留，请先核对服务端结果再重试。' : '无法读取真实报告或绑定来源，请重试；不使用模拟分数。'
}
