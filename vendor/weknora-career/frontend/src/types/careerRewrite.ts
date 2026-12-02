import type {CareerComposition,CareerEvidence,CareerMatchBasis,CareerClaim} from './career'
import type {CareerApprovedComposition,CareerProposalStatus} from './careerProposal'
import type {CareerGenerationIntent,CareerGenerationRun} from './careerGeneration'
export type RewriteOrigin='source_literal'|'manual'|'user_accepted_model'
export interface RewriteSourceUnit{id:string;kind:'original_quote'|'user_confirmed_text'|'user_approved_rewrite';claim_id:string;text:string;original_evidence?:CareerEvidence}
export interface RewriteReference{unit_id:string;start:number;end:number;quote:string}
export interface RewriteEvidenceLink{start:number;end:number;references:RewriteReference[]}
export interface RewriteSuggestion{block_id:string;claim_id:string;before_text:string;before_sha256:string;proposed_text:string;evidence_links:RewriteEvidenceLink[];source_units:RewriteSourceUnit[];status:CareerProposalStatus;semantic_support:'not_verified';reason?:string}
export interface RewriteTextBlock{id:string;members:{claim_id:string;text:string;origin:RewriteOrigin}[]}
export interface RewritePayload{schema_version:'career-text-rewrite-input/v1'|'career-text-rewrite-input/v2';resume_id:string;resume_revision:number;job_id:string;job_revision:number;base_approved_id?:string;blocks:{id:string;kind:string;members:{id:string;kind:string;field:string;original_text:string;before_text:string;origin:RewriteOrigin}[];source_units:RewriteSourceUnit[]}[];targets:{block_id:string;claim_id:string;before_text:string;before_sha256:string}[];requirements:{id:string;value:string;origin:string}[];include_rewrite_reason?:boolean}
export interface RewriteIntent extends Omit<CareerGenerationIntent,'exact_payload'>{operation:'rewrite';rewrite_target_ids:string[];base_approved_id?:string|null;messages:{role:string;content:string}[];run_id?:string|null;exact_payload:RewritePayload;include_rewrite_reason?:boolean}
export interface RewriteDecision{block_id:string;claim_id:string;status:CareerProposalStatus}
export interface RewriteReview{operation:'rewrite';review:{run_id:string;revision:number;decisions:RewriteDecision[];created_at:string};composition_id:string;boundary_revision:number;groups:CareerComposition['groups'];before_order:string[];after_order:string[];can_approve:boolean;stale:boolean;rewrite_suggestions:RewriteSuggestion[];rendered_blocks:RewriteTextBlock[];rendered_digest:string}
export interface ApprovedRewriteText{version:CareerApprovedComposition;blocks:RewriteTextBlock[];content_sha256:string}
export interface RewriteTargetContext{composition:CareerComposition;resumeText:string;requirements:CareerClaim[];targetIDs:string[];base:CareerApprovedComposition|null;baseText:ApprovedRewriteText|null;modelID:string;parentRunID?:string;includeRewriteReason?:boolean}
export interface RewriteOpaqueReceipt{intentID:string;key:string;operation:'rewrite';runID:string|null;compositionID:string;boundaryRevision:number;modelID:string;targetIDs:string[];baseID:string|null;canPost:boolean;includeRewriteReason?:boolean}
export interface RewriteApprovalReceipt{runID:string;key:string;revision:number;compositionID:string;boundaryRevision:number;renderedDigest:string;basis:CareerMatchBasis|undefined}
export type RewriteRun=CareerGenerationRun&{operation:'rewrite';rewrite_target_ids:string[];base_approved_id?:string|null}
