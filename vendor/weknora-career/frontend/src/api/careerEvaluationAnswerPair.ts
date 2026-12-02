import { get, post } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { EvaluationRunResult, EvaluationAnswerPair, EvaluationAnswerAttempt, EvaluationAnswerModels } from '@/types/careerEvaluationRun'
import type { CareerScopeGuard } from '@/views/career/scope'

const base = '/api/v1/career/evaluation/answer-pairs'
const answers = '/api/v1/career/knowledge/answers'
const pairPath = (run: string, cid: string) => `${base}/${encodeURIComponent(run)}/cases/${encodeURIComponent(cid)}`

export function careerEvaluationAnswerPairClient(scope: CareerScopeGuard) {
  const read = <T>(url: string, signal?: AbortSignal) =>
    careerScoped(scope, () => get<EvaluationRunResult<T>>(url, careerRequestConfig(scope, signal)))
  const write = <T>(url: string, body: Record<string, unknown>, signal?: AbortSignal) =>
    careerScoped(scope, () => post<EvaluationRunResult<T>>(url, body, { ...careerRequestConfig(scope, signal), _retry: true }))
  return {
    models: (signal?: AbortSignal) => read<EvaluationAnswerModels>(`${base}/models`, signal),
    latest: (run: string, cid: string, signal?: AbortSignal) => read<EvaluationAnswerPair | null>(pairPath(run, cid), signal),
    issue: (run: string, cid: string, model: string, key: string, signal?: AbortSignal) =>
      write<EvaluationAnswerPair>(pairPath(run, cid), { model_id: model, idempotency_key: key }, signal),
    read: (id: string, signal?: AbortSignal) => read<EvaluationAnswerAttempt>(`${answers}/${encodeURIComponent(id)}`, signal),
    send: (id: string, key: string, signal?: AbortSignal) =>
      write<EvaluationAnswerAttempt>(`${answers}/${encodeURIComponent(id)}/confirm`, { approved: true, idempotency_key: key }, signal),
    cancel: (id: string, signal?: AbortSignal) => write<EvaluationAnswerAttempt>(`${answers}/${encodeURIComponent(id)}/cancel`, {}, signal),
  }
}
