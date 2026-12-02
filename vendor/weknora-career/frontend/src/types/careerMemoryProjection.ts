export type ProjectionPurpose = 'interview_practice' | 'learning_plan' | 'career_coaching'
export const projectionPurposeLabels: Record<ProjectionPurpose, string> = { interview_practice: '模拟面试练习', learning_plan: '学习路线', career_coaching: '职业成长辅导' }
export interface ProjectionCapabilities { available: boolean; reason: string; destination: string; max_use_hours: number; recall_available: boolean }
export interface ProjectionIssue { memory_id: string; expected_revision: number; purpose: ProjectionPurpose; use_until: string }
export interface ProjectionPreview { id: string; memory_id: string; memory_revision: number; content: string; purpose: ProjectionPurpose; destination: string; use_until: string; expires_at: string }
export interface ProjectionView { id: string; memory_id: string; memory_revision: number; purpose: ProjectionPurpose; destination: string; use_until: string; created_at: string; retired_at: string | null; send_started: boolean; acknowledged: boolean; ready: boolean; cleanup_state: 'none' | 'pending' | 'observed_absent' | 'verified'; error_code: string }
export interface ProjectionApproval { explicit_confirm: true; idempotency_key: string }
export interface ProjectionResult<T> { success: boolean; data: T }
export interface ProjectionPage { items: ProjectionView[]; total: number; limit: number; offset: number }
