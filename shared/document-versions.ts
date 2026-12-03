export type DocumentKind = 'resume' | 'job'
export interface DocumentExtraction {
  id: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'timed_out'
  attempt: number
  createdAt: string
  retryable: boolean
  error: string | null
}
export interface DocumentVersion {
  id: string
  number: number
  title: string
  sourceKind: 'file' | 'manual'
  fileName: string
  mediaType: string
  byteSize: number
  sha256: string
  createdAt: string
  isCurrent: boolean
  extraction: DocumentExtraction | null
}
