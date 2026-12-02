import { get, post, del } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult, CareerListResult } from '@/types/career'
import type { InterviewCreate, InterviewAnswer, InterviewView, InterviewSession, InterviewMessage, InterviewMode, InterviewStatus } from '@/types/careerInterview'
const base = '/api/v1/career/interviews'
const path = (id: string) => `${base}/${encodeURIComponent(id)}`
export function careerInterviewClient(scope: CareerScopeGuard) {
 const read = <T>(url: string, signal?: AbortSignal) => careerScoped(scope, () => get<T>(url, careerRequestConfig(scope, signal)))
 const write = <T>(url: string, body: object) => careerScoped(scope, () => post<CareerResult<T>>(url, body, careerRequestConfig(scope)))
 return {
  list: (mode: InterviewMode | '', status: InterviewStatus | '', offset: number, signal?: AbortSignal) => read<CareerListResult<InterviewSession>>(`${base}?limit=20&offset=${offset}${mode ? `&mode=${mode}` : ''}${status ? `&status=${status}` : ''}`, signal),
  get: (id: string, signal?: AbortSignal) => read<CareerResult<InterviewView>>(path(id), signal),
  create: (body: InterviewCreate, key: string) => write<InterviewView>(base, { ...body, idempotency_key: key }),
  answer: (id: string, body: InterviewAnswer) => write<{session: InterviewSession; message: InterviewMessage}>(`${path(id)}/answers`, body),
  end: (id: string, revision: number) => write<InterviewSession>(`${path(id)}/end`, { expected_revision: revision }),
  cancel: (id: string, revision: number) => write<InterviewSession>(`${path(id)}/cancel`, { expected_revision: revision }),
  remove: (id: string, revision: number) => careerScoped(scope, () => del<CareerResult<null>>(path(id), { expected_revision: revision }, careerRequestConfig(scope))),
 }
}
