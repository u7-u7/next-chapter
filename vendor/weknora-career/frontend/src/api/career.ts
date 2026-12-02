import axios from 'axios'
import type { AxiosRequestTransformer } from 'axios'
import { get, post, put, del } from '@/utils/request'
import type { CareerCapabilities, CareerDashboard, CareerGoal, CareerGoalCreate, CareerGoalUpdate, CareerListResult, CareerProfile, CareerProfileWrite, CareerResult, CareerDocument, CareerDocumentDetail, CareerDocumentKind, CareerDocumentMutation, CareerJobWrite, CareerJobUpdate, CareerExtractionCapabilities, CareerExtractionRun, CareerExtractionOutput, CareerStructure, CareerStructureSummary, CareerStructureRevision, CareerClaimInput, CareerMatchCreate, CareerMatchAssessmentInput, CareerMatchReport, CareerMatchSummary, CareerMatchRevision, CareerComposition, CareerCompositionSummary, CareerCompositionRevision, CareerCompositionBlock } from '@/types/career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResumeDiagnosis, CareerResumeDiagnosisWrite } from '@/types/career'

const base = '/api/v1/career'
function requestConfig(scope: CareerScopeGuard, signal?: AbortSignal) {
  scope.assertCurrent()
  const checkScope: AxiosRequestTransformer = (data, headers) => {
    scope.assertRequest(headers.get('Authorization'), headers.get('X-Tenant-ID'))
    return data
  }
  const defaults = axios.defaults.transformRequest
  return { signal, timeout: 15000, assertCurrentContext: scope.assertCurrent, transformRequest: [checkScope, ...(Array.isArray(defaults) ? defaults : defaults ? [defaults] : [])] }
}
async function scoped<T>(scope: CareerScopeGuard, request: () => Promise<T>): Promise<T> {
  scope.assertCurrent()
  try {
    const result = await request()
    scope.assertCurrent()
    return result
  } catch (cause) { scope.assertCurrent(); throw cause }
}
export const getCareerCapabilities = (scope: CareerScopeGuard, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerCapabilities>>(`${base}/capabilities`, requestConfig(scope, signal)))
export const getCareerDashboard = (scope: CareerScopeGuard, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerDashboard>>(`${base}/dashboard`, requestConfig(scope, signal)))
export const getCareerProfile = (scope: CareerScopeGuard, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerProfile | null>>(`${base}/profile`, requestConfig(scope, signal)))
export const saveCareerProfile = (scope: CareerScopeGuard, body: CareerProfileWrite) => scoped(scope, () => put<CareerResult<CareerProfile>>(`${base}/profile`, body, requestConfig(scope)))
export const listCareerGoals = (scope: CareerScopeGuard, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerGoal>>(`${base}/goals?limit=50&offset=${offset}`, requestConfig(scope, signal)))
export const createCareerGoal = (scope: CareerScopeGuard, body: CareerGoalCreate) => scoped(scope, () => post<CareerResult<CareerGoal>>(`${base}/goals`, body, requestConfig(scope)))
export const updateCareerGoal = (scope: CareerScopeGuard, id: string, body: CareerGoalUpdate) => scoped(scope, () => put<CareerResult<CareerGoal>>(`${base}/goals/${encodeURIComponent(id)}`, body, requestConfig(scope)))
export const deleteCareerGoal = (scope: CareerScopeGuard, id: string, revision: number) => scoped(scope, () => del<{ success: boolean }>(`${base}/goals/${encodeURIComponent(id)}?expected_revision=${revision}`, undefined, requestConfig(scope)))

const documentPath = (kind: CareerDocumentKind) => `${base}/${kind === 'resume' ? 'resumes' : 'jobs'}`
export const diagnoseCareerResume = (scope: CareerScopeGuard, documentId: string, versionId: string, body: CareerResumeDiagnosisWrite, signal?: AbortSignal) => scoped(scope, () => post<CareerResult<CareerResumeDiagnosis>>(`${documentPath('resume')}/${encodeURIComponent(documentId)}/versions/${encodeURIComponent(versionId)}/diagnosis`, body, requestConfig(scope, signal)))
export const listCareerDocuments = (scope: CareerScopeGuard, kind: CareerDocumentKind, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerDocument>>(`${documentPath(kind)}?limit=50&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerDocument = (scope: CareerScopeGuard, kind: CareerDocumentKind, id: string, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerDocumentDetail>>(`${documentPath(kind)}/${encodeURIComponent(id)}`, requestConfig(scope, signal)))
export const deleteCareerDocument = (scope: CareerScopeGuard, kind: CareerDocumentKind, id: string, revision: number) => scoped(scope, () => del<{ success: boolean }>(`${documentPath(kind)}/${encodeURIComponent(id)}?expected_revision=${revision}`, undefined, requestConfig(scope)))
export const createCareerJob = (scope: CareerScopeGuard, body: CareerJobWrite) => scoped(scope, () => post<CareerResult<CareerDocumentMutation>>(`${base}/jobs`, body, requestConfig(scope)))
export const updateCareerJob = (scope: CareerScopeGuard, id: string, body: CareerJobUpdate) => scoped(scope, () => put<CareerResult<CareerDocumentMutation>>(`${base}/jobs/${encodeURIComponent(id)}`, body, requestConfig(scope)))
export const uploadCareerResume = (scope: CareerScopeGuard, body: FormData, id?: string) => scoped(scope, () => post<CareerResult<CareerDocumentMutation>>(`${base}/resumes${id ? `/${encodeURIComponent(id)}/versions` : ''}`, body, {
  ...requestConfig(scope), timeout: 120000,
  // Let Axios/browser supply the boundary; never serialize FormData as JSON.
  headers: { 'Content-Type': undefined },
}))
export const uploadCareerJobFile = (scope: CareerScopeGuard, body: FormData, id?: string) => scoped(scope, () => post<CareerResult<CareerDocumentMutation>>(`${base}/jobs/${id ? `${encodeURIComponent(id)}/file-versions` : 'files'}`, body, { ...requestConfig(scope), timeout: 120000, headers: { 'Content-Type': undefined } }))
export const downloadCareerJobFile = (scope: CareerScopeGuard, id: string, versionId: string, signal?: AbortSignal) => scoped(scope, () => get<Blob>(`${base}/jobs/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/download`, { ...requestConfig(scope, signal), responseType: 'blob', timeout: 120000 }))
export const downloadCareerResume = (scope: CareerScopeGuard, id: string, versionId: string, signal?: AbortSignal) => scoped(scope, () => get<Blob>(`${base}/resumes/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/download`, { ...requestConfig(scope, signal), responseType: 'blob', timeout: 120000 }))

const extractionPath = (id: string, versionId: string, kind: CareerDocumentKind = 'resume') => `${base}/${kind === 'resume' ? 'resumes' : 'jobs'}/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/extractions`
export const getCareerExtractionCapabilities = (scope: CareerScopeGuard, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerExtractionCapabilities>>(`${base}/extraction-capabilities`, requestConfig(scope, signal)))
export const startCareerExtraction = (scope: CareerScopeGuard, id: string, versionId: string, idempotencyKey: string) => scoped(scope, () => post<CareerResult<CareerExtractionRun>>(extractionPath(id, versionId), { idempotency_key: idempotencyKey }, requestConfig(scope)))
export const listCareerExtractions = (scope: CareerScopeGuard, id: string, versionId: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerExtractionRun>>(`${extractionPath(id, versionId)}?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const startCareerJobExtraction = (scope: CareerScopeGuard, id: string, versionId: string, key: string) => scoped(scope, () => post<CareerResult<CareerExtractionRun>>(extractionPath(id, versionId, 'job'), { idempotency_key: key }, requestConfig(scope)))
export const listCareerJobExtractions = (scope: CareerScopeGuard, id: string, versionId: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerExtractionRun>>(`${extractionPath(id, versionId, 'job')}?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerExtraction = (scope: CareerScopeGuard, id: string, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerExtractionRun>>(`${base}/extractions/${encodeURIComponent(id)}`, requestConfig(scope, signal)))
export const getCareerExtractionOutput = (scope: CareerScopeGuard, id: string, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerExtractionOutput>>(`${base}/extractions/${encodeURIComponent(id)}/output`, requestConfig(scope, signal)))
export const cancelCareerExtraction = (scope: CareerScopeGuard, id: string) => scoped(scope, () => post<CareerResult<CareerExtractionRun>>(`${base}/extractions/${encodeURIComponent(id)}/cancel`, {}, requestConfig(scope)))
export const retryCareerExtraction = (scope: CareerScopeGuard, id: string, idempotencyKey: string) => scoped(scope, () => post<CareerResult<CareerExtractionRun>>(`${base}/extractions/${encodeURIComponent(id)}/retry`, { idempotency_key: idempotencyKey }, requestConfig(scope)))

const structuresPath = (kind: CareerDocumentKind, id: string, versionId: string) => `${documentPath(kind)}/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/structures`
export const generateCareerStructure = (scope: CareerScopeGuard, kind: CareerDocumentKind, id: string, versionId: string, idempotencyKey: string, extractionRunId?: string) => scoped(scope, () => post<CareerResult<CareerStructure>>(structuresPath(kind, id, versionId), { idempotency_key: idempotencyKey, ...(extractionRunId ? { extraction_run_id: extractionRunId } : {}) }, requestConfig(scope)))
export const listCareerStructures = (scope: CareerScopeGuard, kind: CareerDocumentKind, id: string, versionId: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerStructureSummary>>(`${structuresPath(kind, id, versionId)}?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerStructure = (scope: CareerScopeGuard, id: string, revision?: number, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerStructure>>(`${base}/structures/${encodeURIComponent(id)}${revision === undefined ? '' : `?revision=${revision}`}`, requestConfig(scope, signal)))
export const saveCareerStructure = (scope: CareerScopeGuard, id: string, revision: number, claims: CareerClaimInput[]) => scoped(scope, () => put<CareerResult<CareerStructure>>(`${base}/structures/${encodeURIComponent(id)}`, { expected_revision: revision, claims }, requestConfig(scope)))
export const listCareerStructureRevisions = (scope: CareerScopeGuard, id: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerStructureRevision>>(`${base}/structures/${encodeURIComponent(id)}/revisions?limit=20&offset=${offset}`, requestConfig(scope, signal)))


export const createCareerMatch = (scope: CareerScopeGuard, body: CareerMatchCreate) => scoped(scope, () => post<CareerResult<CareerMatchReport>>(`${base}/matches`, body, requestConfig(scope)))
export const listCareerMatches = (scope: CareerScopeGuard, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerMatchSummary>>(`${base}/matches?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerMatch = (scope: CareerScopeGuard, id: string, revision?: number, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerMatchReport>>(`${base}/matches/${encodeURIComponent(id)}${revision === undefined ? '' : `?revision=${revision}`}`, requestConfig(scope, signal)))
export const saveCareerMatch = (scope: CareerScopeGuard, id: string, revision: number, assessments: CareerMatchAssessmentInput[]) => scoped(scope, () => put<CareerResult<CareerMatchReport>>(`${base}/matches/${encodeURIComponent(id)}`, { expected_revision: revision, assessments }, requestConfig(scope)))
export const listCareerMatchRevisions = (scope: CareerScopeGuard, id: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerMatchRevision>>(`${base}/matches/${encodeURIComponent(id)}/revisions?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const deleteCareerMatch = (scope: CareerScopeGuard, id: string, revision: number) => scoped(scope, () => del<{ success: boolean }>(`${base}/matches/${encodeURIComponent(id)}?expected_revision=${revision}`, undefined, requestConfig(scope)))

export const createCareerComposition = (scope: CareerScopeGuard, body: CareerMatchCreate) => scoped(scope, () => post<CareerResult<CareerComposition>>(`${base}/resume-compositions`, body, requestConfig(scope)))
export const listCareerCompositions = (scope: CareerScopeGuard, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerCompositionSummary>>(`${base}/resume-compositions?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerComposition = (scope: CareerScopeGuard, id: string, revision?: number, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerComposition>>(`${base}/resume-compositions/${encodeURIComponent(id)}${revision === undefined ? '' : `?revision=${revision}`}`, requestConfig(scope, signal)))
export const saveCareerComposition = (scope: CareerScopeGuard, id: string, revision: number, blocks: CareerCompositionBlock[]) => scoped(scope, () => put<CareerResult<CareerComposition>>(`${base}/resume-compositions/${encodeURIComponent(id)}`, { expected_revision: revision, blocks }, requestConfig(scope)))
export const listCareerCompositionRevisions = (scope: CareerScopeGuard, id: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerCompositionRevision>>(`${base}/resume-compositions/${encodeURIComponent(id)}/revisions?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const deleteCareerComposition = (scope: CareerScopeGuard, id: string, revision: number) => scoped(scope, () => del<{ success: boolean }>(`${base}/resume-compositions/${encodeURIComponent(id)}?expected_revision=${revision}`, undefined, requestConfig(scope)))

// Reused by private Career submodules; both dispatch headers and responses stay scope-bound.
export { requestConfig as careerRequestConfig, scoped as careerScoped }

// Full literal extraction text, not an approved composition or original-layout export.
export const downloadCareerExtractionText = (scope: CareerScopeGuard, runId: string, signal?: AbortSignal) => scoped(scope, () => get<Blob>(`${base}/extractions/${encodeURIComponent(runId)}/text.docx`, { ...requestConfig(scope, signal), responseType: 'blob', timeout: 120000 }))

import type { CareerDiagnosisCapabilities, CareerDiagnosisCreateWrite, CareerDiagnosisReport, CareerDiagnosisIntentView, CareerDiagnosisFinding, CareerDiagnosisReview, CareerDiagnosisDecision } from '@/types/career'
const modelDiagnosesPath = (id: string, versionId: string) => `${documentPath('resume')}/${encodeURIComponent(id)}/versions/${encodeURIComponent(versionId)}/model-diagnoses`
const modelDiagnosisPath = (id: string) => `${base}/model-diagnoses/${encodeURIComponent(id)}`
export const getCareerDiagnosisCapabilities = (scope: CareerScopeGuard, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerDiagnosisCapabilities>>(`${base}/diagnosis-capabilities`, requestConfig(scope, signal)))
export const createCareerDiagnosis = (scope: CareerScopeGuard, id: string, versionId: string, body: CareerDiagnosisCreateWrite, signal?: AbortSignal) => scoped(scope, () => post<CareerResult<CareerDiagnosisReport>>(modelDiagnosesPath(id, versionId), body, requestConfig(scope, signal)))
export const listCareerDiagnoses = (scope: CareerScopeGuard, id: string, versionId: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerDiagnosisReport>>(`${modelDiagnosesPath(id, versionId)}?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerDiagnosis = (scope: CareerScopeGuard, id: string, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerDiagnosisReport>>(modelDiagnosisPath(id), requestConfig(scope, signal)))
export const issueCareerDiagnosisIntent = (scope: CareerScopeGuard, reportId: string, callId: string, signal?: AbortSignal) => scoped(scope, () => post<CareerResult<CareerDiagnosisIntentView>>(`${modelDiagnosisPath(reportId)}/calls/${encodeURIComponent(callId)}/intents`, {}, requestConfig(scope, signal)))
export const getCareerDiagnosisIntent = (scope: CareerScopeGuard, id: string, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerDiagnosisIntentView>>(`${base}/diagnosis-intents/${encodeURIComponent(id)}`, requestConfig(scope, signal)))
export const confirmCareerDiagnosisIntent = (scope: CareerScopeGuard, id: string, key: string, signal?: AbortSignal) => scoped(scope, () => post<CareerResult<CareerDiagnosisReport>>(`${base}/diagnosis-intents/${encodeURIComponent(id)}/confirm`, { approved: true, idempotency_key: key }, requestConfig(scope, signal)))
export const cancelCareerDiagnosis = (scope: CareerScopeGuard, id: string, signal?: AbortSignal) => scoped(scope, () => post<CareerResult<CareerDiagnosisReport>>(`${modelDiagnosisPath(id)}/cancel`, {}, requestConfig(scope, signal)))
export const listCareerDiagnosisFindings = (scope: CareerScopeGuard, id: string, offset = 0, signal?: AbortSignal) => scoped(scope, () => get<CareerListResult<CareerDiagnosisFinding>>(`${modelDiagnosisPath(id)}/findings?limit=20&offset=${offset}`, requestConfig(scope, signal)))
export const getCareerDiagnosisReview = (scope: CareerScopeGuard, id: string, revision?: number, signal?: AbortSignal) => scoped(scope, () => get<CareerResult<CareerDiagnosisReview>>(`${modelDiagnosisPath(id)}/review${revision === undefined ? '' : `?revision=${revision}`}`, requestConfig(scope, signal)))
export const saveCareerDiagnosisReview = (scope: CareerScopeGuard, id: string, revision: number, decisions: CareerDiagnosisDecision[], signal?: AbortSignal) => scoped(scope, () => put<CareerResult<CareerDiagnosisReview>>(`${modelDiagnosisPath(id)}/review`, { expected_review_revision: revision, decisions }, requestConfig(scope, signal)))
