import type {MemoryView,MemorySourceState,MemoryUsagePolicy} from './careerMemory'
import type {InterviewModelInput,InterviewRun} from './careerInterviewGeneration'
export interface InterviewRecallSelection {query_id:string;projection_id:string}
export interface InterviewRecallContext extends InterviewRecallSelection {purpose:'interview_practice';use_until:string}
export interface InterviewMemorySelection {memory_id:string;expected_revision:number;recall?:InterviewRecallSelection}
export interface InterviewMemoryContext {protocol_version:'career-interview-memory-context/v1';selected:{memory_id:string;revision:number;kind:string;content:string;source_evidence:MemoryView['source_evidence'];recall?:InterviewRecallContext;usage_policy?:MemoryUsagePolicy}[];historical:{memory_id:string;pinned_revision:number;current_revision:number;current_status:string;changed:boolean;source_state:MemorySourceState;source_evidence:MemoryView['source_evidence'];published_run_ids:string[];message_ids:string[];recall_grants?:InterviewRecallContext[];usage_policy?:MemoryUsagePolicy}[]}
export interface InterviewDisclosure {protocol_version:string;model_input:InterviewModelInput;messages:{role:'system'|'user';content:string}[];created_at:string}
export type InterviewHistoryItem={kind:'run';run:InterviewRun;tombstone?:never}|{kind:'tombstone';run?:never;tombstone:{id:string;status:string;reason:string;delivery_may_have_occurred:boolean}}
export interface DeletionTarget {kind:'resume'|'job'|'match'|'roadmap'|'memory'|'interview';id:string;expected_revision:number;operation:'delete'|'reject'}
export interface DeletionPreview {id:string;target:DeletionTarget;digest:string;items:{created_at:string;kind:string;id:string;revision:number;action:'delete'|'erase_context'|'retain_opaque'|'retire_projection';delivery_may_have_occurred:boolean}[];counts:{published_sessions:number;messages:number;outputs:number;memories:number;roadmaps:number;pending_intents:number;pending_runs:number;unknown_runs:number;disclosure_snapshots:number};created_at:string;expires_at:string}
export interface DeletionApply {expected_digest:string;explicit_cascade_consent:true;idempotency_key:string}
export interface DeletionResult {deleted:true;database_state:'db_absence_verified';external_delivery_state:'not_recalled'}
