import * as careerApi from '../../api/career'
import type { CareerDocumentKind, CareerDocumentVersion, CareerStructure } from '../../types/career'
import type { CareerScopeGuard } from './scope'
import { requireSuccess } from './state'
import { runMatchesSource, validateExtractionOutput } from './extraction'
import { textDigest, validateStructure } from './structure'

export interface MatchSource { structure: CareerStructure; version: CareerDocumentVersion; currentVersionNumber: number; title: string; text: string }
// Claim identity always includes this source's structure ID + pinned revision.
export async function loadMatchSource(scope: CareerScopeGuard, kind: CareerDocumentKind, id: string, revision: number, signal?: AbortSignal, api = careerApi): Promise<MatchSource> {
  scope.assertCurrent()
  const structure = requireSuccess(await api.getCareerStructure(scope, id, revision, signal)).data
  if (structure.id !== id || structure.revision !== revision || structure.basis.document_kind !== kind) throw new Error('invalid pinned structure')
  const basis = structure.basis
  const detail = requireSuccess(await api.getCareerDocument(scope, kind, basis.document_id, signal)).data
  const version = detail.versions.find(value => value.id === basis.version_id)
  const current = detail.versions.find(value => value.id === detail.document.current_version_id)
  if (detail.document.id !== basis.document_id || detail.document.kind !== kind || !version || version.document_id !== basis.document_id || version.sha256 !== basis.source_sha256 || !Number.isInteger(version.version_number) || version.version_number < 1) throw new Error('invalid pinned source')
  if (!current || current.document_id !== basis.document_id || !Number.isInteger(current.version_number) || (current.id !== version.id && current.version_number <= version.version_number)) throw new Error('invalid current source version')
  let text: string
  if (kind === 'job' && version.source_kind === 'manual') {
    if (version.source_kind !== 'manual' || version.extracted_text === null || basis.extraction_run_id !== null || basis.parser_version !== null) throw new Error('invalid JD text')
    text = version.extracted_text
  } else {
    if (version.source_kind !== 'file' || !basis.extraction_run_id) throw new Error('missing extraction')
    const run = requireSuccess(await api.getCareerExtraction(scope, basis.extraction_run_id, signal)).data
    if (run.id !== basis.extraction_run_id || !runMatchesSource(run, basis.document_id, version, kind) || run.status !== 'succeeded' || !run.has_output || run.parser_version !== basis.parser_version) throw new Error('invalid pinned extraction')
    const output = requireSuccess(await api.getCareerExtractionOutput(scope, run.id, signal)).data
    if (!validateExtractionOutput(output, basis.source_sha256)) throw new Error('invalid extraction output')
    text = output.markdown
  }
  const digest = await textDigest(text)
  if (!await validateStructure(structure, { documentId: basis.document_id, versionId: basis.version_id, kind, sourceSha256: version.sha256, extractionRunId: basis.extraction_run_id, textSha256: digest, sourceText: text })) throw new Error('invalid evidence binding')
  scope.assertCurrent()
  return { structure, version, currentVersionNumber: current.version_number, title: version.title, text }
}
export function confirmedForMatch(source: MatchSource) { return source.structure.claims.filter(claim => claim.status === 'confirmed' && (source.structure.basis.document_kind === 'resume' || claim.kind === 'jd_requirement')) }
