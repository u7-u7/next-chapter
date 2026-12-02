import type { MemoryKind, MemoryUsagePolicy } from './careerMemory'
import type { ProjectionCapabilities, ProjectionPurpose, ProjectionView } from './careerMemoryProjection'
export type MemoryRecallCapabilities = ProjectionCapabilities
export type MemoryRecallGrant = ProjectionView
export interface MemoryRecallMemory { projection_id: string; memory_id: string; memory_revision: number; kind: MemoryKind; content: string; use_until: string; usage_policy?: MemoryUsagePolicy }
export interface MemoryRecallIssue { projection_ids: string[]; purpose: ProjectionPurpose; query: string; top_k: number }
export interface MemoryRecallView { id: string; query: string; purpose: ProjectionPurpose; destination: string; top_k: number; status: 'awaiting_consent' | 'sending' | 'succeeded' | 'unknown'; error_code: string; delivery_may_have_occurred: boolean; created_at: string; expires_at: string; selected: MemoryRecallMemory[] }
export interface MemoryRecallResult { query: MemoryRecallView; available: boolean; reason: string; hits: (MemoryRecallMemory & { score: number })[] }
export interface MemoryRecallApproval { explicit_confirm: true; idempotency_key: string }
export interface MemoryRecallResponse<T> { success: boolean; data: T }
