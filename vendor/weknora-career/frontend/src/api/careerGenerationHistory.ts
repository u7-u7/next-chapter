import { get } from '@/utils/request'
import { careerRequestConfig, careerScoped } from './career'
import type { CareerListResult } from '@/types/career'
import type { CareerGenerationRun } from '@/types/careerGeneration'
import type { CareerScopeGuard } from '../views/career/scope'
export function listCareerGenerationHistory(scope: CareerScopeGuard, compositionId: string, offset = 0, signal?: AbortSignal, operation?:'rewrite') {
 return careerScoped(scope, () => get<CareerListResult<CareerGenerationRun>>(`/api/v1/career/resume-compositions/${encodeURIComponent(compositionId)}/generations?limit=20&offset=${offset}${operation==='rewrite'?'&operation=rewrite':''}`, careerRequestConfig(scope, signal)))
}
