import type{CareerStructureBasis}from './career'
import type{KnowledgeHit}from './careerKnowledge'
export interface EmbeddingModel{id:string;provider:string;model_name:string;destination:string;dimensions:number;batch_size:number}
export interface EmbeddingCapabilities{available:boolean;reason:string;models:EmbeddingModel[]}
export interface VectorCapabilities extends EmbeddingCapabilities{hybrid:boolean}
export interface EmbeddingIssue{policy_id:string;generation:number;model_id:string;offset:number}
export interface EmbeddingPreview extends EmbeddingIssue{id:string;provider:string;model_name:string;destination:string;dimensions:number;total_chunks:number;source:CareerStructureBasis;exact_payload:{start:number;end:number;text:string}[];created_at:string;expires_at:string;consumed:boolean;run_id:string|null;prior_delivery_may_have_occurred:boolean}
export interface EmbeddingRun{id:string;intent_id:string;status:'sending'|'succeeded'|'unknown';error_code:string;delivery_may_have_occurred:boolean;indexed_chunks:number;total_chunks:number;source_complete:boolean}
export interface EmbeddingProgress{available:boolean;reason:string;policy_id:string;model_id:string;batch_size:number;indexed_chunks:number;total_chunks:number;next_offset:number|null;runs:EmbeddingRun[]}
export interface VectorQueryIssue{selections:{policy_id:string;generation:number}[];model_id:string;query:string;mode:'vector'|'hybrid';top_k:number}
export interface VectorQueryPreview extends VectorQueryIssue{id:string;provider:string;model_name:string;destination:string;dimensions:number;sources:CareerStructureBasis[];status:'awaiting_consent'|'sending'|'succeeded'|'unknown';error_code:string;delivery_may_have_occurred:boolean;created_at:string;expires_at:string}
export interface VectorHit{citation:KnowledgeHit;vector_rank:number|null;cosine_similarity:number|null;keyword_rank:number|null;keyword_score:number|null}
export interface VectorResult{query:VectorQueryPreview;available:boolean;reason:string;ranking:string;candidate_limit:number;hits:VectorHit[]}
