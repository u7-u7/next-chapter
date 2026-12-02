import { del, get, post } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import { careerMemoryProjectionClient } from './careerMemoryProjection'
import type { CareerScopeGuard } from '../views/career/scope'
import type { MemoryRecallApproval, MemoryRecallCapabilities, MemoryRecallIssue, MemoryRecallResponse, MemoryRecallResult, MemoryRecallView } from '@/types/careerMemoryRecall'
const base = '/api/v1/career/memory-recalls'
export function careerMemoryRecallClient(scope: CareerScopeGuard) {
 const read = <T>(url: string, signal?: AbortSignal) => careerScoped(scope, () => get<MemoryRecallResponse<T>>(url, careerRequestConfig(scope, signal)))
 return {
  capabilities: (signal?: AbortSignal) => read<MemoryRecallCapabilities>(`${base}/capabilities`, signal),
  grants: (signal?: AbortSignal) => careerMemoryProjectionClient(scope).list(0, signal),
  history: (signal?: AbortSignal) => read<{ items: MemoryRecallView[] }>(base, signal),
  get: (id: string, signal?: AbortSignal) => read<MemoryRecallResult>(`${base}/${encodeURIComponent(id)}`, signal),
  issue: (body: MemoryRecallIssue, signal?: AbortSignal) => careerScoped(scope, () => post<MemoryRecallResponse<MemoryRecallView>>(`${base}/intents`, body, careerRequestConfig(scope, signal))),
  send: (id: string, body: MemoryRecallApproval, signal?: AbortSignal) => careerScoped(scope, () => post<MemoryRecallResponse<MemoryRecallResult>>(`${base}/${encodeURIComponent(id)}/send`, body, careerRequestConfig(scope, signal))),
  remove: (id: string, signal?: AbortSignal) => careerScoped(scope, () => del<MemoryRecallResponse<{ deleted: boolean }>>(`${base}/${encodeURIComponent(id)}`, {}, careerRequestConfig(scope, signal))),
 }
}
