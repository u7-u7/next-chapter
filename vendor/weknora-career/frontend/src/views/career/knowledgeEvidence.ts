import type{CareerStructureBasis}from '../../types/career'
import type{KnowledgeHit,KnowledgeSource}from '../../types/careerKnowledge'
import{responseStatus}from './applications'
export function knowledgeStatus(error:unknown){const e=error as {response?:{status?:number}};return responseStatus(error)??e?.response?.status}
export function authorizedKnowledgeSource(s:KnowledgeSource){return s.status==='active'&&s.authority==='authorized'&&s.generation===1&&!!s.source}
export function searchableSource(s:KnowledgeSource){return authorizedKnowledgeSource(s)&&s.index_state==='published'&&!s.search_blocked}
export function knowledgeHitShape(h:KnowledgeHit){return !!h&&typeof h.policy_id==='string'&&h.generation===1&&!!h.source&&typeof h.source.version_id==='string'&&!!h.evidence&&typeof h.evidence.quote==='string'&&Number.isSafeInteger(h.evidence.start)&&Number.isSafeInteger(h.evidence.end)&&h.evidence.start>=0&&h.evidence.end>h.evidence.start&&h.evidence.end-h.evidence.start<=512&&Array.isArray(h.evidence.locators)&&Number.isFinite(h.score)}
export function sameKnowledgeBasis(a:CareerStructureBasis,b:CareerStructureBasis){return !!a&&!!b&&a.document_id===b.document_id&&a.version_id===b.version_id&&a.document_kind===b.document_kind&&a.source_sha256===b.source_sha256&&a.text_sha256===b.text_sha256&&a.source_provenance===b.source_provenance&&a.extraction_run_id===b.extraction_run_id&&a.parser_version===b.parser_version&&a.schema_version===b.schema_version&&a.ruleset_version===b.ruleset_version}
export function citationSourceMatches(hit: KnowledgeHit, source: KnowledgeSource) {
 return authorizedKnowledgeSource(source) && source.policy_id === hit.policy_id &&
  source.generation === hit.generation && !!source.source && sameKnowledgeBasis(hit.source, source.source)
}
