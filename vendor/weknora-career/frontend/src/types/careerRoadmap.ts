export interface RoadmapGoal { title: string; target_role: string; skills: string[]; user_confirmed: boolean }
export type RoadmapSource = {kind:'match_requirement';report_id:string;revision:number;requirement_id:string} | {kind:'interview_review_dimension';run_id:string;dimension_id:string}
export interface RoadmapTask { id:string; title:string; description:string; skill_keys:string[]; estimate_minutes:number; scheduled_date:string; dependency_ids:string[]; resources:{title:string;url:string}[]; source_refs:RoadmapSource[] }
export interface RoadmapGenerationSeed { source_refs:RoadmapSource[];resources:{title:string;url:string}[] }
export interface RoadmapContent { confirmed_goal:RoadmapGoal; timezone:string; window_start:string; daily_capacity_minutes:number; tasks:RoadmapTask[];generation_seed?:RoadmapGenerationSeed }
export interface RoadmapCheckin { id:string; task_id:string; kind:'progress'|'complete';note:string;reported_date:string;created_at:string }
export interface RoadmapView extends RoadmapContent {id:string;revision:number;origin:'manual_confirmed';window_days:30;resource_verification:'unverified';original_window_start:string;task_progress:{task_id:string;status:string;completed_checkin_id:string|null;completed_at:string|null}[];checkins:RoadmapCheckin[];revocations:{id:string;checkin_id:string;reason:string;created_at:string}[];created_at:string;updated_at:string;source_state:{changed:boolean;match_changed:boolean;interview_source_changed:boolean}}
export interface RoadmapSummary {id:string;revision:number;title:string;timezone:string;window_start:string;task_count:number;completed_task_count:number;updated_at:string}
export interface RoadmapRevision {revision:number;operation:string;created_at:string}
export interface RoadmapPreview {algorithm_version:string;base_revision:number;window_start:string;daily_capacity_minutes:number;assignments:{task_id:string;scheduled_date:string}[];digest:string}
export interface RoadmapPage<T> {success:boolean;data:T[];total:number}
export interface RoadmapReceipt {success:boolean;data:RoadmapView|null}
export interface RoadmapMutation {method:'post'|'put'|'delete';id:string;action:string;body:Record<string,unknown>}
