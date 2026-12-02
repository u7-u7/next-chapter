import type { CareerMatchBasis } from './career'
export type InterviewMode = 'tech' | 'project' | 'behavior' | 'hr'
export type InterviewStatus = 'draft' | 'active' | 'ended' | 'cancelled'
export const interviewModes: Record<InterviewMode, string> = { tech: '技术面试', project: '项目深挖', behavior: '行为面试', hr: 'HR 面试' }
export const interviewStatuses: Record<InterviewStatus, string> = { draft: '草稿（暂无问题）', active: '会话进行中', ended: '已结束', cancelled: '已取消' }
export interface InterviewSession { id: string; mode: InterviewMode; status: InterviewStatus; revision: number; basis: CareerMatchBasis; created_at: string; ended_at: string | null }
export interface InterviewMessage { id: string; sequence: number; role: string; kind: string; text: string }
export interface InterviewView { session: InterviewSession; messages: InterviewMessage[] }
export interface InterviewCreate { mode: InterviewMode; resume_structure_id: string; resume_revision: number; job_structure_id: string; job_revision: number }
export interface InterviewAnswer { expected_revision: number; question_id: string; question_sequence: number; text: string; skipped: boolean; idempotency_key: string }
