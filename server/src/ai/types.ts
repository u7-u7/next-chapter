import type { AgentMessage } from '@earendil-works/pi-agent-core'
import type { RagClient } from '../rag/client.js'
import type { RagDocument, RagHit } from '../rag/types.js'
import type { Task } from '../../../shared/contracts.js'

export interface AiActor { owner: string; rag: RagClient }
export interface PreviewInput {
  kind: Task['kind']
  message: string
  documentIds: string[]
  sessionId?: string
  sourceMode?: 'excerpts' | 'full'
  maskContacts?: boolean
}
export interface AiInput extends PreviewInput {
  previewDigest?: string
  idempotencyKey: string
  expectedPreferencesRevision?: number
  expectedProviderRevision?: number
}
export interface SourcePin {
  id: string
  kind: RagDocument['kind']
  title: string
  versionId: string
  policyId: string
  generation: number
  textSha256: string
}
export interface PreparedSource { pin: SourcePin; text: string }
export interface TaskInput extends AiInput { sourcePins: SourcePin[]; modelId: string }
export interface AgentProgress {
  output: string
  citations: RagHit[]
  usage?: { input: number; output: number; total: number }
}
export interface AgentOutcome extends AgentProgress {
  status: 'succeeded' | 'failed' | 'cancelled' | 'interrupted'
  error: string | null
  messages: AgentMessage[]
}
export interface TaskRow {
  id: string
  owner: string
  request_key: string
  kind: Task['kind']
  session_id: string | null
  provider_id: string
  credential_revision: number
  status: Task['status']
  output: string
  error: string | null
  citations: RagHit[]
  usage: NonNullable<AgentProgress['usage']> | null
  input: TaskInput
  created_at: Date
  updated_at: Date
}
