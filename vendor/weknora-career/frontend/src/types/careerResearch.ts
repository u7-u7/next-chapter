import type {AnswerModel, AnswerOutput} from './careerAnswers'
import type {KnowledgeHit} from './careerKnowledge'
export type ResearchStatus='open'|'sending'|'tool_pending'|'answered'|'insufficient_evidence'|'unknown'|'cancelled'
export type ResearchStepStatus='awaiting_consent'|'sending'|'tool_pending'|'succeeded'|'unknown'|'cancelled'
export interface ResearchStart{question:string;model_id:string;selections:{policy_id:string;generation:number}[];query_ids:string[]}
export interface ResearchCapabilities{available:boolean;reason:string;models:AnswerModel[];max_steps:number}
export interface ResearchSummary{id:string;question:string;model_id:string;status:ResearchStatus;revision:number;head_step_id:string|null;created_at:string;updated_at:string}
export type ResearchAction={action:'tool';tool:string;arguments:Record<string,unknown>}|{action:'final';answer:AnswerOutput}
export interface ResearchHit{source:number;citation:KnowledgeHit}
export interface ResearchStep{id:string;number:number;session_revision:number;status:ResearchStepStatus;error_code:string;outcome:''|'success'|'unavailable';delivery_may_have_occurred:boolean;created_at:string;expires_at:string;completed_at:string|null;output:ResearchAction|null;observed:ResearchHit[]|null}
export interface ResearchStepView extends ResearchStep{model_id:string;provider:string;model_name:string;destination:string;messages:{role:string;content:string}[];payload_digest:string;evidence_digest:string;protocol_digest:string}
export interface ResearchView extends ResearchSummary{selections:ResearchStart['selections'];query_ids:string[];steps:ResearchStep[];head:ResearchStepView|null;citations:KnowledgeHit[]}
export interface ResearchCandidate{id:string;source:number;kind:'job'|'resume';start:number;end:number;text:string}
export interface ResearchInput{version:string;question:string;step:number;max_steps:number;sources:{source:number;kind:'job'|'resume';runes:number}[];query_count:number;tools:{name:string;description:string;parameters:object}[];observations:{step:number;tool:string;arguments:Record<string,unknown>;outcome:string;candidate_ids:string[]}[];candidates:ResearchCandidate[]}
