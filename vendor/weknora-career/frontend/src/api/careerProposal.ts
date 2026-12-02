import { get, post, put } from '@/utils/request'
import { careerRequestConfig, careerScoped } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult } from '@/types/career'
import type { CareerProposalReviewView, CareerApprovedComposition } from '@/types/careerProposal'
import type { CareerProposalClient } from '../components/career/proposalReview'
const base = '/api/v1/career'
export function careerProposalClient(scope: CareerScopeGuard): CareerProposalClient {
 return {
  async get(id, revision) {
   const url = `${base}/composition-generations/${encodeURIComponent(id)}/review${revision === undefined ? '' : `?revision=${revision}`}`
   const result = await careerScoped(scope, () => get<CareerResult<CareerProposalReviewView>>(url, careerRequestConfig(scope)))
   if (!result.success) throw Error('review unavailable'); return result.data
  },
  async save(id, revision, decisions) {
   const result = await careerScoped(scope, () => put<CareerResult<CareerProposalReviewView>>(`${base}/composition-generations/${encodeURIComponent(id)}/review`, { expected_review_revision: revision, decisions: decisions.map(d => ({ block_id: d.block_id, status: d.status })) }, careerRequestConfig(scope)))
   if (!result.success) throw Error('review save failed'); return result.data
  },
  async approve(id, revision, key) {
   const result = await careerScoped(scope, () => post<CareerResult<CareerApprovedComposition>>(`${base}/composition-generations/${encodeURIComponent(id)}/approved-versions`, { review_revision: revision, explicit_confirm: true, idempotency_key: key }, careerRequestConfig(scope)))
   if (!result.success) throw Error('approval failed'); return result.data
  },
 }
}

/** Downloads an already-approved ordering artifact, never generates or approves one. */
export function downloadCareerApprovedDocx(scope: CareerScopeGuard, approvedId: string, signal?: AbortSignal,operation?:'rewrite') {
 return careerScoped(scope, () => get<Blob>(`${base}/approved-versions/${encodeURIComponent(approvedId)}/export.docx${operation==='rewrite'?'?expected_operation=rewrite':''}`, { ...careerRequestConfig(scope, signal), responseType: 'blob', timeout: 120000 }))
}

export function downloadCareerApprovedPdf(scope: CareerScopeGuard, approvedId: string, signal?: AbortSignal,operation?:'rewrite') {
 return careerScoped(scope, () => get<Blob>(`${base}/approved-versions/${encodeURIComponent(approvedId)}/export.pdf${operation==='rewrite'?'?expected_operation=rewrite':''}`, { ...careerRequestConfig(scope, signal), responseType: 'blob', timeout: 120000 }))
}

export function listCareerApprovedVersions(scope: CareerScopeGuard, compositionId: string, offset = 0, signal?: AbortSignal,operation?:'rewrite') {
 return careerScoped(scope, () => get<import('@/types/career').CareerListResult<CareerApprovedComposition>>(`${base}/resume-compositions/${encodeURIComponent(compositionId)}/approved-versions?limit=20&offset=${offset}${operation==='rewrite'?'&operation=rewrite':''}`, careerRequestConfig(scope, signal)))
}
export function getCareerApprovedVersion(scope: CareerScopeGuard, approvedId: string, signal?: AbortSignal,operation?:'rewrite') {
 return careerScoped(scope, () => get<CareerResult<CareerApprovedComposition>>(`${base}/approved-versions/${encodeURIComponent(approvedId)}${operation==='rewrite'?'?expected_operation=rewrite':''}`, careerRequestConfig(scope, signal)))
}
