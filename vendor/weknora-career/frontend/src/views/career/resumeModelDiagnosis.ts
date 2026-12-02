import type { CareerDiagnosisChoice, CareerDiagnosisRange, CareerDiagnosisReport, CareerDiagnosisFinding, CareerDiagnosisIntentView, CareerDiagnosisReview } from '@/types/career'
import type { StructureSource } from './structure'
import { structureBasisMatches, textDigest, validRange } from './structure'

export const modelDiagnosisProtocol = 'career-whole-resume-diagnosis/v1'
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const hash = /^[0-9a-f]{64}$/
const statuses = new Set(['draft', 'awaiting_consent', 'queued', 'running', 'complete', 'partial', 'failed', 'cancelled', 'expired'])
const callStatuses = new Set(['pending', 'awaiting_consent', 'queued', 'leased', 'sending', 'succeeded', 'failed', 'unknown', 'cancelled', 'expired', 'skipped'])
const int = (n: number, min: number, max: number) => Number.isSafeInteger(n) && n >= min && n <= max
export const modelDiagnosisLabels: Record<string, string> = { draft: '计划已保存', pending: '待准备', awaiting_consent: '待明确同意', queued: '已排队', running: '正在检查', leased: '工作进程已领取', sending: '本次请求在途', succeeded: '此步骤已完成', complete: '整份提取文本检查及汇总完成', partial: '仅部分结果', failed: '未完成', cancelled: '已取消', expired: '已过期', unknown: '投递结果未知', skipped: '未执行' }
export function validDiagnosisChoice(c: CareerDiagnosisChoice): boolean {
  const p = c?.profile
  return !!c && [c.id, c.provider, c.model_name, c.destination].every(x => typeof x === 'string' && x.length > 0 && x.length <= 4096) && !!p && int(p.core_bytes, 4096, 16384) && int(p.max_input_bytes, 7 * p.core_bytes + 8192, 131072) && int(p.max_output_tokens, 512, 4096) && int(p.context_window, p.max_input_bytes + p.max_output_tokens + 1024, Number.MAX_SAFE_INTEGER)
}
function fullCoverage(cores: CareerDiagnosisRange[], total: number, max: number): boolean {
  if (!Array.isArray(cores) || cores.length > max || (total > 0 && !cores.length)) return false
  let end = 0
  for (const r of cores) { if (!r || !int(r.start, 0, total) || !int(r.end, r.start + 1, total) || r.start !== end) return false; end = r.end }
  return end === total
}
export async function validateModelDiagnosisReport(report: CareerDiagnosisReport, source: StructureSource): Promise<boolean> {
  if (!report || !uuid.test(report.id) || source.kind !== 'resume' || !structureBasisMatches(report.basis, source) || !validDiagnosisChoice(report.model) || !statuses.has(report.status)) return false
  const p = report.plan, total = Array.from(source.sourceText).length
  if (!p || p.protocol !== modelDiagnosisProtocol || p.text_sha256 !== source.textSha256 || p.text_runes !== total || p.text_bytes !== new TextEncoder().encode(source.sourceText).length || !fullCoverage(p.cores, total, 272)) return false
  if (typeof report.review_text !== 'string' || !int(p.review_runes, 0, 1 << 20) || !int(p.review_bytes, 0, 1 << 20)) return false
  if (report.review) {
    if (!uuid.test(report.review.structure_id) || !int(report.review.revision, 1, 50) || !report.review_text || p.review_runes !== Array.from(report.review_text).length || p.review_bytes !== new TextEncoder().encode(report.review_text).length || p.review_text_sha256 !== await textDigest(report.review_text) || !fullCoverage(p.review_cores, p.review_runes, 272)) return false
  } else if (report.review_text || p.review_runes || p.review_bytes || p.review_text_sha256 || !Array.isArray(p.review_cores) || p.review_cores.length) return false
  if (p.max_calls !== 2 * (p.cores.length + p.review_cores.length) - 1 || !int(p.max_calls, p.cores.length + p.review_cores.length, 1087) || !Array.isArray(report.calls) || report.calls.length < p.cores.length + p.review_cores.length || report.calls.length > p.max_calls || !int(report.completed_runes, 0, total) || !int(report.completed_review_runes, 0, p.review_runes) || !int(report.unknown_calls, 0, report.calls.length) || !int(report.review_revision, 0, 50)) return false
  const ids = new Set<string>(), ranges = new Set<string>(), positions = new Set<number>()
  for (const [ordinal, c] of report.calls.entries()) {
    if (!c || !uuid.test(c.id) || ids.has(c.id) || !callStatuses.has(c.status) || !['leaf', 'summary'].includes(c.kind) || !Array.isArray(c.children) || typeof c.delivery_may_have_occurred !== 'boolean') return false
    if (!int(c.position, 0, p.max_calls - 1) || positions.has(c.position) || c.position !== ordinal) return false
    positions.add(c.position); ids.add(c.id)
    if (c.kind === 'leaf') {
      const cores = c.channel === 'original' ? p.cores : c.channel === 'user_review' ? p.review_cores : null
      if (!cores || !c.core || c.children.length) return false
      const index = cores.findIndex(r => r.start === c.core?.start && r.end === c.core?.end)
      if (index < 0 || c.position !== index + (c.channel === 'user_review' ? p.cores.length : 0)) return false
      const key = `${c.channel}:${c.core.start}:${c.core.end}`
      if (ranges.has(key)) return false
      ranges.add(key)
    } else if (c.channel !== 'aggregate' || c.core !== null || c.children.length !== 2 || c.position < p.cores.length + p.review_cores.length || new Set(c.children).size !== c.children.length) return false
  }
  const used = new Set<string>()
  for (const c of report.calls) {
    if (!int(c.position, 0, 1087) || c.children.some(id => id === c.id || !ids.has(id) || (report.calls.find(child => child.id === id)?.position ?? c.position) >= c.position)) return false
    for (const child of c.children) { if (used.has(child)) return false; used.add(child) }
  }
  // A root result cannot upgrade a partial set of leaf requests to complete.
  if (report.status === 'complete' || report.coverage_complete) {
    if (report.status !== 'complete' || !report.coverage_complete || report.calls.length !== p.max_calls || report.unknown_calls || report.completed_runes !== total || report.completed_review_runes !== p.review_runes || ranges.size !== p.cores.length + p.review_cores.length || report.calls.some(c => c.status !== 'succeeded')) return false
    if (report.calls.filter(c => !used.has(c.id)).length !== 1 || (ranges.size > 1 && !report.calls.some(c => c.kind === 'summary'))) return false
  }
  return true
}
const choiceKey = (c: CareerDiagnosisChoice) => JSON.stringify([c.id, c.provider, c.model_name, c.destination, c.profile.context_window, c.profile.max_input_bytes, c.profile.core_bytes, c.profile.max_output_tokens])
function record(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : null
}
function onlyKeys(value: Record<string, unknown>, keys: string[]) { return Object.keys(value).every(key => keys.includes(key)) }
function sameBasis(value: unknown, report: CareerDiagnosisReport): boolean {
  const basis = record(value), keys = ['document_id', 'version_id', 'document_kind', 'source_sha256', 'text_sha256', 'source_provenance', 'extraction_run_id', 'parser_version', 'schema_version', 'ruleset_version']
  return !!basis && onlyKeys(basis, keys) && keys.every(key => basis[key] === report.basis[key as keyof typeof report.basis])
}
export async function validateModelDiagnosisIntent(intent: CareerDiagnosisIntentView, report: CareerDiagnosisReport, source: StructureSource): Promise<boolean> {
  if (source.kind !== 'resume' || !structureBasisMatches(report.basis, source) || !intent || !uuid.test(intent.id) || intent.report_id !== report.id || !validDiagnosisChoice(intent.model) || choiceKey(intent.model) !== choiceKey(report.model) || typeof intent.consumed !== 'boolean') return false
  const call = report.calls.find(c => c.id === intent.call_id)
  if (!call) return false
  if (intent.consumed) return true
  if (!['pending', 'awaiting_consent'].includes(call.status) || ['complete', 'cancelled', 'expired'].includes(report.status)) return false
  if (!Array.isArray(intent.messages) || intent.messages.length !== 2 || intent.messages[0]?.role !== 'system' || intent.messages[1]?.role !== 'user' || intent.messages.some(m => typeof m.content !== 'string' || !m.content)) return false
  const input = record(intent.exact_payload)
  if (!input || !onlyKeys(input, ['protocol', 'call_id', 'kind', 'channel', 'basis', 'core', 'text', 'review', 'children']) || input.protocol !== modelDiagnosisProtocol || input.call_id !== call.id || input.kind !== call.kind || input.channel !== call.channel || !sameBasis(input.basis, report) || !Array.isArray(input.children) || input.children.length !== call.children.length) return false
  if (report.review) {
    const pin = record(input.review)
    if (!pin || !onlyKeys(pin, ['structure_id', 'revision']) || pin.structure_id !== report.review.structure_id || pin.revision !== report.review.revision) return false
  } else if (input.review !== undefined) return false
  if (call.kind === 'leaf') {
    const core = record(input.core)
    if (!call.core || !core || !onlyKeys(core, ['start', 'end']) || core.start !== call.core.start || core.end !== call.core.end || input.children.length) return false
    const text = call.channel === 'original' ? source.sourceText : report.review_text
    return input.text === Array.from(text).slice(call.core.start, call.core.end).join('')
  }
  if (input.core !== null || input.text !== undefined) return false
  for (const [index, raw] of input.children.entries()) {
    const child = record(raw), expected = report.calls.find(c => c.id === call.children[index])
    if (!child || !onlyKeys(child, ['id', 'result']) || child.id !== call.children[index] || !expected || expected.status !== 'succeeded') return false
    const result = record(child.result)
    if (!result || !onlyKeys(result, ['protocol', 'complete', 'summary', 'findings']) || result.protocol !== modelDiagnosisProtocol || result.complete !== true || result.summary !== expected.summary || !Array.isArray(result.findings) || result.findings.length > 32 || result.findings.some(f => record(f)?.call_id !== child.id)) return false
    if (!await validateModelDiagnosisFindings(result.findings as CareerDiagnosisFinding[], report, source)) return false
  }
  return true
}
export async function validateModelDiagnosisFindings(rows: CareerDiagnosisFinding[], report: CareerDiagnosisReport, source: StructureSource): Promise<boolean> {
  if (!Array.isArray(rows) || rows.length > 50) return false
  const ids = new Set<string>()
  for (const f of rows) {
    if (!f || !hash.test(f.id) || ids.has(f.id) || !report.calls.some(c => c.id === f.call_id && c.status === 'succeeded') || !['structure', 'clarity', 'evidence', 'consistency'].includes(f.category) || !['source', 'document'].includes(f.scope) || f.semantic_support !== 'not_verified' || !Array.isArray(f.evidence) || typeof f.message !== 'string' || !f.message.trim() || typeof f.suggestion !== 'string') return false
    ids.add(f.id)
    const ownerCall = report.calls.find(c => c.id === f.call_id)
    const reachable = new Set<string>(), pending = ownerCall ? [ownerCall.id] : []
    while (pending.length) {
      const id = pending.pop()
      if (!id || reachable.has(id)) continue
      reachable.add(id)
      for (const child of report.calls.find(c => c.id === id)?.children ?? []) pending.push(child)
    }
    for (const e of f.evidence) {
      if (!e || !['original', 'user_review'].includes(e.kind) || !report.calls.some(c => reachable.has(c.id) && c.kind === 'leaf' && c.channel === e.kind && c.core && e.start >= c.core.start && e.end <= c.core.end)) return false
      const text = e.kind === 'original' ? source.sourceText : report.review_text, runes = Array.from(text)
      if (!validRange(e, runes.length) || e.quote !== runes.slice(e.start, e.end).join('') || e.quote_sha256 !== await textDigest(e.quote) || !Array.isArray(e.locators) || !['full', 'partial', 'unknown'].includes(e.coverage)) return false
      if (e.kind === 'user_review') {
        if (!report.review || e.review_id !== report.review.structure_id || e.review_revision !== report.review.revision || e.locators.length) return false
      } else {
        if (e.review_id || e.review_revision || e.locators.some(l => !l || l.source_hash !== source.sourceSha256 || (l.partial !== undefined && typeof l.partial !== 'boolean') || (l.type === 'pdf' ? !int(l.page ?? 0, 1, 10000) : l.type === 'docx' ? !int(l.block ?? 0, 1, 100000) : true) || (l.bbox !== undefined && (!Array.isArray(l.bbox) || l.bbox.length !== 4 || l.bbox.some(n => !Number.isFinite(n) || n < 0 || n > 1) || Number(l.bbox[0]) > Number(l.bbox[2]) || Number(l.bbox[1]) > Number(l.bbox[3]))))) return false
        if (e.coverage === 'full' && (!e.locators.length || e.locators.some(l => l.partial))) return false
      }
    }
    if (f.scope === 'source' && !f.evidence.length) return false
  }
  return true
}
export function validateModelDiagnosisReview(review: CareerDiagnosisReview, report: CareerDiagnosisReport): boolean {
  if (!review || review.report_id !== report.id || !int(review.revision, 0, 50) || !Array.isArray(review.decisions) || (review.revision === 0 && review.decisions.length > 0)) return false
  const ids = new Set<string>()
  return review.decisions.every(d => !!d && hash.test(d.finding_id) && !ids.has(d.finding_id) && !!ids.add(d.finding_id) && ['pending', 'accepted', 'dismissed'].includes(d.status))
}
