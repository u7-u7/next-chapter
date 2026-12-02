import type { CareerComposition, CareerMatchBasis } from './career'
export type CareerProposalStatus = 'pending' | 'accepted' | 'rejected'
export interface CareerProposalDecision { block_id: string; status: CareerProposalStatus }
export interface CareerProposalReviewView {
 review: { run_id: string; revision: number; decisions: CareerProposalDecision[]; created_at: string }
 composition_id: string
 boundary_revision: number
 groups: CareerComposition['groups']
 before_order: string[]
 after_order: string[]
 can_approve: boolean
 stale: boolean
}
export interface CareerApprovedComposition {
 operation?:'rewrite'|'';base_approved_id?:string|null;rewrite_digest?:string
 id: string; run_id: string; review_revision: number; composition_id: string; boundary_revision: number
 basis: CareerMatchBasis; block_order: string[]; created_at: string
}
