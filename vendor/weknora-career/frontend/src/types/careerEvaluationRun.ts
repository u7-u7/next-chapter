import type {ProjectionPurpose} from './careerMemoryProjection'
import type {EvaluationReport,EvaluationPage,EvaluationResult} from './careerEvaluation'
import type { AnswerCostEstimate, AnswerRateQuote, AnswerTokenUsage } from './careerAnswers'
export interface EvaluationRunIssue {dataset_revision:number;purpose:ProjectionPurpose;k:number;projection_ids:string[]}
export interface EvaluationRunConfirmation {approve_confirmed:true;idempotency_key:string}
export interface EvaluationRunCapabilities {available:boolean;reason:string;destination:string;native_algorithm:string;native_engine_version:string}
export interface EvaluationRunManifest {evidence_id:string;memory_id:string;revision:number;content_sha256:string;projection_id:string;use_until:string;native_use_until:string}
export interface EvaluationRunRequest {method:'POST';path:'/api/v1/search/find';account:string;user:string;role:'user';body:{context_type:'memory';level:2;limit:number;query:string;read_content:false;tags:['app=weknora-career'];target_uri:string[]}}
export interface EvaluationRunQuery {case_id:string;query:string;request:EvaluationRunRequest}
export interface EvaluationRunDisclosure {protocol_version:'career-evaluation-live/v1';dataset_id:string;dataset_revision:number;purpose:ProjectionPurpose;k:number;native_algorithm:string;native_engine_version:string;destination:string;recipient_digest:string;manifest:EvaluationRunManifest[];cases:EvaluationRunQuery[]}
export interface EvaluationRankedHit {evidence_id:string;score:number}
export interface EvaluationRunCase {case_id:string;status:'pending'|'sending'|'succeeded'|'unknown'|'skipped';safe_code:string;delivery_may_have_occurred:boolean;hits:EvaluationRankedHit[];query_elapsed_ms:number|null}
export interface EvaluationNativeCase {case_id:string;hits:EvaluationRankedHit[];query_elapsed_ms:number}
export interface EvaluationNativeBatch {engine_version:string;algorithm:string;index_build_ms:number;cases:EvaluationNativeCase[]}
export interface EvaluationRunArm {provenance:'server_execution_record';engine_version:string;algorithm:string;index_build_ms:number|null;metrics:EvaluationReport|null}
export interface EvaluationRun {id:string;dataset_id:string;dataset_revision:number;status:'awaiting_consent'|'queued'|'running'|'succeeded'|'partial'|'cancelled'|'failed';safe_code:string;disclosure:EvaluationRunDisclosure;payload_digest:string;expires_at:string;deadline_at:string|null;confirmed_at:string|null;created_at:string;updated_at:string;native_status:'pending'|'succeeded'|'failed';native:EvaluationNativeBatch|null;cases:EvaluationRunCase[];native_report:EvaluationRunArm|null;openviking_report:EvaluationRunArm|null}
export type EvaluationRunResult<T>=EvaluationResult<T>
export type EvaluationRunPage=EvaluationPage<EvaluationRun>

export interface EvaluationAnswerInputArm {
  status: 'prepared' | 'no_evidence' | 'not_observed'
  retrieval_state: string
  messages: { role: 'system' | 'user'; content: string }[]
  candidates: { candidate_id: string; evidence_id: string }[]
  payload_digest?: string
  evidence_digest?: string
}

export interface EvaluationAnswerInputs {
  run_id: string
  case_id: string
  dataset_revision: number
  run_digest: string
  protocol_version: string
  protocol_digest: string
  temperature: number
  max_tokens: number
  cache_retention: string
  native: EvaluationAnswerInputArm
  openviking: EvaluationAnswerInputArm
}

export interface EvaluationAnswerAttempt {
  id: string
  mode: 'evaluation'
  status: 'awaiting_consent' | 'sending' | 'succeeded' | 'unknown' | 'cancelled' | 'no_evidence'
  error_code: string
  model_id: string
  provider: string
  model_name: string
  destination: string
  expires_at: string
  delivery_may_have_occurred: boolean
  messages: { role:string; content:string }[]
  output: unknown
  token_usage?: AnswerTokenUsage
  rate_quote?: AnswerRateQuote
  estimated_cost?: AnswerCostEstimate
  memory_evidence?: { evidence_id:string; text:string }[]
}

export interface EvaluationAnswerPair {
  id: string
  run_id: string
  case_id: string
  model_id: string
  native: EvaluationAnswerAttempt | null
  openviking: EvaluationAnswerAttempt | null
}

export interface EvaluationAnswerModels {
  available: boolean
  reason: string
  models: { id:string; provider:string; model_name:string; destination:string }[]
}
