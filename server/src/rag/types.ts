export type RagDocumentKind = 'resume' | 'job'

export interface RagUser {
  id: string
  tenantId: number
  name: string
  email: string
}

export interface RagSession {
  token: string
  refreshToken?: string
  user: RagUser
}

export interface RagSelection {
  policyId: string
  generation: number
}

export interface RagDocument {
  id: string
  kind: RagDocumentKind
  title: string
  company: string
  revision: number
  versionId: string
  fileName?: string
  createdAt: string
  updatedAt: string
  status: 'stored' | 'processing' | 'ready' | 'failed'
  text?: string
  policyId?: string
  generation?: number
  error?: string
}

export interface RagHit {
  id: string
  documentId: string
  title: string
  text: string
  score: number
  source: RagSelection & {
    versionId?: string
    start?: number
    end?: number
    basis: Record<string, unknown>
    evidence: Record<string, unknown>
  }
}

export type RagSearchMode = 'keyword' | 'vector' | 'hybrid'
export interface RagSearchResult {
  mode: RagSearchMode
  query: string
  selections: RagSelection[]
  hits: RagHit[]
}

export interface RagDocumentText {
  document: RagDocument
  text: string
  versionId: string
  extractionRunId?: string
}

export interface RagJobInput {
  title: string
  text: string
  company?: string
}
export interface RagVersionWrite { title: string; company?: string; expectedRevision: number; requestKey: string }
