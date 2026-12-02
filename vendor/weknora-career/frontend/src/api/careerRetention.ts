import { get, post, put } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult } from '../types/career'
import type { RetentionPage, RetentionSettings, RetentionPreview, RetentionConfirm, RetentionConfirmation } from '../types/careerRetention'

const base = '/api/v1/career/retention-policy'
export function careerRetentionClient(scope: CareerScopeGuard) {
  const previewPath = (id: string) => `${base}/previews/${encodeURIComponent(id)}`
  return {
    get: (signal?: AbortSignal) => careerScoped(scope, () => get<CareerResult<RetentionPage>>(base, careerRequestConfig(scope, signal))),
    disable: (body: RetentionSettings) => careerScoped(scope, () => put<CareerResult<RetentionPage>>(base, body, careerRequestConfig(scope))),
    preview: (body: RetentionSettings) => careerScoped(scope, () => post<CareerResult<RetentionPreview>>(`${base}/previews`, body, careerRequestConfig(scope))),
    getPreview: (id: string, signal?: AbortSignal) => careerScoped(scope, () => get<CareerResult<RetentionPreview>>(previewPath(id), careerRequestConfig(scope, signal))),
    confirm: (id: string, body: RetentionConfirm) => careerScoped(scope, () => post<CareerResult<RetentionConfirmation>>(`${previewPath(id)}/confirm`, body, careerRequestConfig(scope))),
  }
}
