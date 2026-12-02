import { get, post } from '@/utils/request'
import { careerRequestConfig, careerScoped } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult } from '@/types/career'
import type { CareerGenerationIntent, CareerGenerationRun } from '@/types/careerGeneration'
import type { GenerationDisclosureClient } from '../components/career/generationDisclosure'
const base = '/api/v1/career'
export function careerGenerationDisclosureClient(scope: CareerScopeGuard): GenerationDisclosureClient {
  return {
    async issue(id, revision, model, parent) {
      const result = await careerScoped(scope, () => post<CareerResult<CareerGenerationIntent>>(`${base}/resume-compositions/${encodeURIComponent(id)}/generation-intents`, { expected_revision: revision, model_id: model, ...(parent ? { parent_run_id: parent } : {}) }, careerRequestConfig(scope)))
      return result.data
    },
    async get(id) {
      const result = await careerScoped(scope, () => get<CareerResult<CareerGenerationIntent>>(`${base}/generation-intents/${encodeURIComponent(id)}`, careerRequestConfig(scope)))
      return result.data
    },
    async confirm(id, key) {
      const result = await careerScoped(scope, () => post<CareerResult<CareerGenerationRun>>(`${base}/generation-intents/${encodeURIComponent(id)}/confirm`, { approved: true, idempotency_key: key }, careerRequestConfig(scope)))
      return result.data
    },
  }
}

export async function getCareerGenerationCapabilities(scope: CareerScopeGuard, signal?: AbortSignal) {
  return careerScoped(scope, () => get<CareerResult<import('@/types/careerGeneration').CareerGenerationCapabilities>>(`${base}/generation-capabilities`, careerRequestConfig(scope, signal)))
}

export function careerGenerationRunClient(scope: CareerScopeGuard): import('../components/career/generationRun').GenerationRunClient {
  return {
    async get(id) {
      const result = await careerScoped(scope, () => get<CareerResult<CareerGenerationRun>>(`${base}/composition-generations/${encodeURIComponent(id)}`, careerRequestConfig(scope)))
      if (!result.success) throw new Error('generation read failed')
      return result.data
    },
    async cancel(id) {
      const result = await careerScoped(scope, () => post<CareerResult<CareerGenerationRun>>(`${base}/composition-generations/${encodeURIComponent(id)}/cancel`, {}, careerRequestConfig(scope)))
      if (!result.success) throw new Error('generation cancel failed')
      return result.data
    },
  }
}
