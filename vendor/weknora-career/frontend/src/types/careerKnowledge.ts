import type { CareerDocumentKind, CareerDocumentVersion, CareerEvidence, CareerStructureBasis } from './career'
export interface KnowledgeCapabilities { available: boolean; reason: string; keyword: boolean; vector: boolean; hybrid: boolean; question_answering: boolean }
export interface KnowledgeSource { policy_id: string; generation: number; status: 'active'|'tombstoned'; authority: 'authorized'|'expired'|'revoked'; index_state: string; source: CareerStructureBasis|null; title: string; chunk_count: number; search_blocked: boolean; created_at: string }
export interface KnowledgeHit { policy_id: string; generation: number; source: CareerStructureBasis; evidence: CareerEvidence; score: number }
export interface KnowledgePublish { document_kind: CareerDocumentKind; document_id: string; version_id: string; extraction_run_id?: string; explicit_confirm: true; idempotency_key: string }
export interface KnowledgeSearch { selections: {policy_id:string;generation:number}[]; query:string; top_k:number }
export interface KnowledgeOriginal { kind:CareerDocumentKind; documentId:string; version:CareerDocumentVersion; runId:string|null; parserVersion:string|null; text:string; textSha256:string }
