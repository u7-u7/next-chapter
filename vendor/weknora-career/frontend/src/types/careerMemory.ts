import type { RoadmapSource } from './careerRoadmap'
export type MemoryUsagePurpose='interview_practice'|'learning_plan'|'career_coaching'
export const memoryUsagePurposeLabels:Record<MemoryUsagePurpose,string>={interview_practice:'模拟面试练习',learning_plan:'学习路线',career_coaching:'职业成长辅导'}
export interface MemoryUsagePolicy {purposes:MemoryUsagePurpose[];use_until:string}
export type MemoryKind='profile'|'preference'|'fact'|'task'
export const memoryKindLabels:Record<MemoryKind,string>={profile:'个人档案',preference:'偏好',fact:'事实记录（用户自述）',task:'待办与目标'}
export type MemorySource=RoadmapSource|{kind:'roadmap_checkin';roadmap_id:string;revision:number;checkin_id:string}
export interface MemoryContent {kind:MemoryKind;content:string}
export interface MemorySourceState {changed:boolean;match_changed:boolean;interview_source_changed:boolean;roadmap_changed:boolean;checkin_revoked:boolean}
export interface MemorySummary extends MemoryContent {id:string;revision:number;status:'pending'|'confirmed';source_state:MemorySourceState;updated_at:string;usage_policy?:MemoryUsagePolicy}
export interface MemoryView extends MemorySummary {origin:'manual_candidate';source_refs:MemorySource[];confirmed_revision:number|null;created_at:string;source_evidence:{source:MemorySource;classification:'requirement_evidence'|'subjective_feedback'|'self_reported'}[];storage:'private_db';context_use:'not_connected'|'explicit_interview_context';index_state:'not_indexed';external_publication:'never_published'|'delivery_may_have_occurred'}
export interface MemoryRevision {revision:number;operation:string;status:'pending'|'confirmed';created_at:string}
export interface MemoryPage<T>{items:T[];total:number;limit:number;offset:number}
export interface MemoryDeletion {deleted:boolean;database_state:string;index_state:string;external_publication:string;cache_state:string}
export interface MemoryResult<T>{success:boolean;data:T}
export interface MemoryMutation {method:'post'|'put'|'delete';id:string;action:''|'/confirm'|'/reject';body:Record<string,unknown>}
