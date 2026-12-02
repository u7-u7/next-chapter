import type { CareerResumeDiagnosis, CareerResumeDiagnosisReviewPin, CareerStructure, CareerSourceBlock } from '@/types/career'
import { structureBasisMatches, textDigest, validRange } from './structure'
import type { StructureSource } from './structure'

const hash = /^[0-9a-f]{64}$/
const codes = new Set(['placeholder_marker', 'vague_responsibility', 'year_marker_not_found', 'claims_awaiting_review', 'claim_needs_source_review', 'source_location_incomplete', ...['education', 'experience_or_project', 'skill'].flatMap(kind => ['heading_only', 'not_identified'].map(state => `section_${kind}_${state}`))])
export const diagnosisSectionLabels = { education: '教育信息', experience_or_project: '经历或项目', skill: '技能' }
export const diagnosisSectionStates = { identified: '识别到分节内容或审阅分类', heading_only: '只识别到标题', not_identified: '尚未识别' }
export function diagnosisPin(structure: CareerStructure | null): CareerResumeDiagnosisReviewPin | null {
  return structure ? { structure_id: structure.id, revision: structure.revision } : null
}
export function diagnosisSelectionKey(source: StructureSource, pin: CareerResumeDiagnosisReviewPin | null) {
  return JSON.stringify([source.documentId, source.versionId, source.extractionRunId, source.sourceSha256, source.textSha256, pin?.structure_id, pin?.revision])
}

function validLocator(l: CareerSourceBlock['locator'], sourceSha256: string) {
  if (!l || l.source_hash !== sourceSha256 || (l.partial !== undefined && typeof l.partial !== 'boolean')) return false
  if (l.type === 'docx') return Number.isInteger(l.block) && Number(l.block) > 0
  if (l.type !== 'pdf' || !Number.isInteger(l.page) || Number(l.page) < 1) return false
  return l.bbox === undefined || (Array.isArray(l.bbox) && l.bbox.length === 4 && l.bbox.every(n => Number.isFinite(n) && n >= 0 && n <= 1) && Number(l.bbox[0]) <= Number(l.bbox[2]) && Number(l.bbox[1]) <= Number(l.bbox[3]))
}

// Server findings are not authority for quote text, source identity or offsets.
// Validate every displayed quote against the exact loaded original before use.
export async function validateResumeDiagnosis(report: CareerResumeDiagnosis, source: StructureSource, saved: CareerStructure | null): Promise<boolean> {
  const pin = diagnosisPin(saved), runes = Array.from(source.sourceText)
  if (!report || source.kind !== 'resume' || report.protocol_version !== 'career-resume-diagnosis/v1' || report.ruleset_version !== 'resume-evidence-checks-v1' || report.mode !== 'local_rules' || !structureBasisMatches(report.basis, source) || report.basis.ruleset_version !== 'literal-sections-v1') return false
  if (pin ? !report.review || report.review.structure_id !== pin.structure_id || report.review.revision !== pin.revision : report.review !== null) return false
  if (report.text_runes !== runes.length || report.scanned_runes !== runes.length || !Number.isInteger(report.finding_count) || report.finding_count < 0 || !Array.isArray(report.findings) || report.findings.length !== Math.min(report.finding_count, 100) || report.truncated !== (report.finding_count > report.findings.length)) return false
  if (![report.proposed_count, report.confirmed_count, report.rejected_count].every(n => Number.isInteger(n) && n >= 0 && n <= 200)) return false
  if (saved ? report.proposed_count !== saved.claims.filter(c => c.status === 'proposed').length || report.confirmed_count !== saved.claims.filter(c => c.status === 'confirmed').length || report.rejected_count !== saved.claims.filter(c => c.status === 'rejected').length : report.proposed_count + report.confirmed_count + report.rejected_count !== 0) return false
  if (!Array.isArray(report.sections) || report.sections.length !== 3 || report.sections.some((s, i) => !s || s.kind !== ['education', 'experience_or_project', 'skill'][i] || !Object.hasOwn(diagnosisSectionStates, s.state))) return false
  const seen = new Set<string>(), hashes = new Map<string, Promise<string>>()
  for (const finding of report.findings) {
    if (!finding || !hash.test(finding.id) || seen.has(finding.id) || !codes.has(finding.code) || !['structure', 'clarity', 'evidence', 'review'].includes(finding.category) || typeof finding.message !== 'string' || !finding.message.trim() || Array.from(finding.message).length > 1000 || !Array.isArray(finding.evidence) || finding.evidence.length > 5) return false
    seen.add(finding.id)
    if (finding.claim_id !== null && (!saved || !saved.claims.some(c => c.id === finding.claim_id && c.status !== 'rejected'))) return false
    if (finding.category === 'evidence' && finding.claim_id === null) return false
    for (const evidence of finding.evidence) {
      if (!evidence || !validRange(evidence, runes.length) || !['full', 'partial', 'unknown'].includes(evidence.coverage) || !Array.isArray(evidence.locators)) return false
      const quote = runes.slice(evidence.start, evidence.end).join('')
      if (evidence.quote !== quote || !hash.test(evidence.quote_sha256)) return false
      if (!hashes.has(quote)) hashes.set(quote, textDigest(quote))
      if (evidence.quote_sha256 !== await hashes.get(quote) || evidence.locators.some(l => !validLocator(l, source.sourceSha256)) || (evidence.coverage === 'full' && (!evidence.locators.length || evidence.locators.some(l => l.partial)))) return false
    }
    if (['placeholder_marker', 'vague_responsibility'].includes(finding.code) && finding.evidence.length !== 1) return false
    if ((finding.code.endsWith('_not_identified') || ['year_marker_not_found', 'claims_awaiting_review'].includes(finding.code)) && finding.evidence.length) return false
  }
  return true
}
