import { get, post } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { ProjectionApproval, ProjectionCapabilities, ProjectionIssue, ProjectionPage, ProjectionPreview, ProjectionResult, ProjectionView } from '@/types/careerMemoryProjection'
const base = '/api/v1/career/memory-projections'
export function careerMemoryProjectionClient(scope: CareerScopeGuard) {
 const read = <T>(url: string, signal?: AbortSignal) => careerScoped(scope, () => get<ProjectionResult<T>>(url, careerRequestConfig(scope, signal)))
 const write = <T>(url: string, body: ProjectionIssue | ProjectionApproval | Record<string, never>, signal?: AbortSignal) => careerScoped(scope, () => post<ProjectionResult<T>>(url, body, careerRequestConfig(scope, signal)))
 return {
  capabilities: (signal?: AbortSignal) => read<ProjectionCapabilities>(`${base}/capabilities`, signal),
  list: (offset: number, signal?: AbortSignal) => read<ProjectionPage>(`${base}?limit=20&offset=${offset}`, signal),
  get: (id: string, signal?: AbortSignal) => read<ProjectionView>(`${base}/${encodeURIComponent(id)}`, signal),
  issue: (body: ProjectionIssue, signal?: AbortSignal) => write<ProjectionPreview>(`${base}/intents`, body, signal),
  confirm: (id: string, body: ProjectionApproval, signal?: AbortSignal) => write<ProjectionView>(`${base}/intents/${encodeURIComponent(id)}/confirm`, body, signal),
  revoke: (id: string, signal?: AbortSignal) => write<ProjectionView>(`${base}/${encodeURIComponent(id)}/revoke`, {}, signal),
 }
}
