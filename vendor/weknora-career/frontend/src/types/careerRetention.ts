import type { DeletionPreview } from './careerMemoryContext'

export interface RetentionFields { resume_days: number; job_days: number }
export interface RetentionSettings extends RetentionFields { expected_revision: number }
export interface RetentionPolicy extends RetentionFields { revision: number; enabled: boolean; created_at: string | null; updated_at: string | null }
export interface RetentionEvent { id: string; kind: 'resume' | 'job'; root_hash: string; policy_revision: number; deleted_at: string; impact_counts: DeletionPreview['counts']; delivery_may_have_occurred: boolean }
export interface RetentionPage {
  scope: 'sources/v1'; policy: RetentionPolicy; maintenance_available: boolean
  progress: { deleted_sources: number; last_run_at: string | null; last_safe_code: string; pending_native_cleanup: number; pending_projection_cleanup: number; recent: RetentionEvent[] }
}
export interface RetentionAsset {
  target: { kind: 'resume' | 'job'; id: string; expected_revision: number; operation: 'delete' }
  title: string; last_updated_at: string; due_at: string; impact_counts: DeletionPreview['counts']; items: DeletionPreview['items']; delivery_may_have_occurred: boolean
}
export interface RetentionPreview extends RetentionFields { id: string; scope: 'sources/v1'; expected_revision: number; digest: string; assets: RetentionAsset[]; created_at: string; expires_at: string }
export interface RetentionConfirm { expected_digest: string; explicit_automatic_cascade_consent: true; idempotency_key: string }
export interface RetentionConfirmation { applied_revision: number; page: RetentionPage }
