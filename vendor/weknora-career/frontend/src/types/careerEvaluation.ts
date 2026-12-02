import type { EvaluationRun } from './careerEvaluationRun'
import type { AnswerCostEstimate, AnswerTokenUsage } from './careerAnswers'

export interface EvaluationDocumentInput {id:string;source_kind?:'document';document_kind:'resume'|'job';document_id:string;version_id:string;extraction_run_id?:string;start:number;end:number;memory_ref?:never}
export interface EvaluationMemoryInput {id:string;source_kind:'memory';memory_ref:{memory_id:string;revision:number};document_kind?:never;document_id?:never;version_id?:never;extraction_run_id?:never;start?:never;end?:never}
export type EvaluationEvidenceInput=EvaluationDocumentInput|EvaluationMemoryInput
export interface EvaluationDocumentEvidence extends EvaluationDocumentInput {quote:string;quote_sha256:string;basis:unknown;locators:unknown[];memory_basis?:never}
export interface EvaluationMemoryEvidence extends EvaluationMemoryInput {quote:string;quote_sha256:string;memory_basis:{memory_id:string;revision:number;content_sha256:string};locators:[];basis?:never}
export type EvaluationEvidence=EvaluationDocumentEvidence|EvaluationMemoryEvidence
export interface EvaluationCase {id:string;question:string;annotation_state:'unlabeled'|'human_confirmed';relevant_evidence_ids:string[];reference_answer:string}
export interface EvaluationContent {title:string;evidence:EvaluationEvidenceInput[];cases:EvaluationCase[]}
export interface EvaluationDataset {id:string;revision:number;title:string;evidence:EvaluationEvidence[];cases:EvaluationCase[];created_at:string;updated_at:string;source_state:{changed:boolean}}
export interface EvaluationSummary {id:string;revision:number;title:string;evidence_count:number;case_count:number;updated_at:string}
export interface EvaluationRevision {revision:number;created_at:string}
export interface EvaluationCitation {answer_start:number;answer_end:number;evidence_id:string;support:'unreviewed'|'supported'|'unsupported';source_span?:{start:number;end:number;quote:string}}
export interface EvaluationGeneratedReview {answer_id:string;support:EvaluationCitation['support'][]}
export interface EvaluationGeneratedAnswer {answer_id:string;pair_id:string;model_id:string;model_name:string;output_digest:string;status:'succeeded'|'no_evidence';token_usage?:AnswerTokenUsage;estimated_cost?:AnswerCostEstimate}
export interface EvaluationCaseObservation {case_id:string;state:'observed'|'not_observed';reason:''|'not_attempted'|'output_unavailable'|'manually_omitted';retrieved_evidence_ids:string[];answer:string;citations:EvaluationCitation[];reported_latency_ms:number|null;generated_review?:EvaluationGeneratedReview;generated_answer?:EvaluationGeneratedAnswer}
export interface EvaluationObservationContent {dataset_revision:number;k:number;provider_label:string;cases:EvaluationCaseObservation[]}
export type EvaluationRetrievalArm = 'native' | 'openviking'
export interface EvaluationRetrievalRef {run_id:string;arm:EvaluationRetrievalArm}
export interface EvaluationRetrievalBinding extends EvaluationRetrievalRef {payload_digest:string}
export interface EvaluationBoundObservation {datasetId:string;ref:EvaluationRetrievalRef;content:EvaluationObservationContent}
export interface EvaluationRatio {numerator:number;denominator:number;value:number}
export interface EvaluationCitationMetrics {total:number;resolved:number;supported:number;unsupported:number;unreviewed:number;support_precision:EvaluationRatio|null;judgment_coverage:EvaluationRatio|null}
export interface EvaluationCaseMetrics {case_id:string;eligible:boolean;ineligible_reason:string;returned_count:number;evaluated_count:number;golden_count:number;hit_count:number;precision_at_k:EvaluationRatio|null;recall_at_k:EvaluationRatio|null;reciprocal_rank_at_k:EvaluationRatio|null;citations:EvaluationCitationMetrics}
export interface EvaluationReport {algorithm_version:string;k:number;total_cases:number;observed_cases:number;not_observed_cases:number;unlabeled_cases:number;confirmed_empty_cases:number;cases:EvaluationCaseMetrics[];macro:{eligible_cases:number;precision_at_k:number|null;recall_at_k:number|null;mrr_at_k:number|null};pooled_citations:EvaluationCitationMetrics;latency:{provenance:string;count:number;min_ms:number|null;max_ms:number|null;mean_ms:number|null}}
export interface EvaluationObservation extends EvaluationObservationContent {id:string;dataset_id:string;origin:'manual_observation';provider_verification:'user_reported_unverified';retrieval?:EvaluationRetrievalBinding;report:EvaluationReport;created_at:string;source_state:{changed:boolean}}
export interface EvaluationPairedReplay { dataset: EvaluationDataset; run: EvaluationRun; native: EvaluationObservation; openviking: EvaluationObservation }
export interface EvaluationObservationSummary {id:string;dataset_revision:number;origin:string;provider_label:string;provider_verification:string;retrieval?:EvaluationRetrievalBinding;algorithm_version:string;k:number;created_at:string}
export interface EvaluationPage<T>{items:T[];total:number;limit:number;offset:number}
export interface EvaluationResult<T>{success:boolean;data:T}
export interface EvaluationMutation {method:'post'|'put'|'delete';id:string;observationId?:string;action:''|'/observations';body:Record<string,unknown>}
export interface EvaluationWriteResult {success:boolean;data?:EvaluationDataset|EvaluationObservation}
