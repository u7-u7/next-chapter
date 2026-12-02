import { get, post } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult, CareerListResult } from '@/types/career'
import type { InterviewGenerationCapabilities, InterviewIntent, InterviewRun, InterviewOutput, InterviewGenerationContext } from '@/types/careerInterviewGeneration'
import type { InterviewGenerationClient } from '../components/career/interview/generation'
import { requireSuccess } from '../views/career/state'
const base = '/api/v1/career'
export function careerInterviewGenerationClient(scope: CareerScopeGuard): InterviewGenerationClient {
 const read = async <T>(path: string, signal?: AbortSignal) => requireSuccess(await careerScoped(scope, () => get<CareerResult<T>>(`${base}/${path}`, careerRequestConfig(scope, signal)))).data
 const write = async <T>(path: string, body: object) => requireSuccess(await careerScoped(scope, () => post<CareerResult<T>>(`${base}/${path}`, body, careerRequestConfig(scope)))).data
 return {
  preview: (ctx: InterviewGenerationContext, signal?: AbortSignal) => careerScoped(scope, async () => requireSuccess(await post<CareerResult<InterviewIntent>>(`${base}/interviews/${encodeURIComponent(ctx.sessionId)}/generation-intents`, { expected_revision: ctx.revision, operation: ctx.operation, model_id: ctx.modelId, ...(ctx.selectedMemories?.length ? {selected_memories:ctx.selectedMemories.map(item=>({...item}))} : {}) }, careerRequestConfig(scope, signal))).data),
  confirm: (intent, key) => write<InterviewRun>(`interview-generation-intents/${encodeURIComponent(intent)}/confirm`, { approve_confirmed: true, idempotency_key: key }),
  run: (id, signal) => read<InterviewRun>(`interview-generations/${encodeURIComponent(id)}`, signal),
  output: (id, signal) => read<InterviewOutput>(`interview-generations/${encodeURIComponent(id)}/output`, signal),
  cancel: id => write<InterviewRun>(`interview-generations/${encodeURIComponent(id)}/cancel`, {}),
 }
}
export const interviewGenerationCapabilities = (scope: CareerScopeGuard, signal?: AbortSignal) => careerScoped(scope, () => get<CareerResult<InterviewGenerationCapabilities>>(`${base}/interview-generation-capabilities`, careerRequestConfig(scope, signal)))
export function getInterviewRunByIntent(scope: CareerScopeGuard, session: string, intent: string, signal?: AbortSignal) {
 return careerScoped(scope, () => get<CareerResult<InterviewRun>>(
  `${base}/interviews/${encodeURIComponent(session)}/generation-intents/${encodeURIComponent(intent)}/run`, careerRequestConfig(scope, signal)))
}
export const listInterviewGenerations = (scope: CareerScopeGuard, session: string, offset: number, signal?: AbortSignal) => careerScoped(scope, () => get<CareerListResult<InterviewRun>>(`${base}/interviews/${encodeURIComponent(session)}/generations?limit=20&offset=${offset}`, careerRequestConfig(scope, signal)))

export const listInterviewGenerationHistory = (scope: CareerScopeGuard, session: string, offset: number, signal?: AbortSignal) => careerScoped(scope, () => get<CareerResult<{items:import('../types/careerMemoryContext').InterviewHistoryItem[];total:number;limit:number;offset:number}>>(`${base}/interviews/${encodeURIComponent(session)}/generation-history?limit=20&offset=${offset}`, careerRequestConfig(scope, signal)))
