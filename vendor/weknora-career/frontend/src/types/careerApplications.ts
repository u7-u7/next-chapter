export const applicationStages = ['saved', 'applied', 'interview', 'offer', 'accepted', 'rejected', 'withdrawn'] as const
export type ApplicationStage = typeof applicationStages[number]
export const stageLabels: Record<ApplicationStage, string> = { saved: '收藏', applied: '已投递', interview: '面试中', offer: 'Offer', accepted: '已接受', rejected: '未通过', withdrawn: '已撤回' }
export interface ApplicationFields { company: string; role: string; city: string; notes: string; stage: ApplicationStage; applied_at: string | null }
export interface Application extends ApplicationFields { id: string; revision: number; created_at: string; updated_at: string }
export type ItemKind = 'interview' | 'offer' | 'todo'
export interface ApplicationItemFields {
 kind: ItemKind; title: string; notes: string
 interview?: { starts_at: string; ends_at: string; timezone: string; location: string; status: 'scheduled' | 'completed' | 'cancelled' } | null
 offer?: { details: string; deadline: string | null; status: 'pending' | 'accepted' | 'declined' | 'expired' } | null
 todo?: { due_at: string | null; status: 'open' | 'done' | 'cancelled' } | null
}
export interface ApplicationItem extends ApplicationItemFields { id: string; application_id: string; revision: number; created_at: string; updated_at: string }
export interface ApplicationEvent { id: string; application_id: string; item_id: string | null; entity: string; action: string; kind: string; revision: number; from_state: string; to_state: string; created_at: string }
export interface ApplicationPage<T> { success: boolean; data: T[]; total: number }
