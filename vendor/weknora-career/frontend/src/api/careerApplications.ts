import { get, post, put, del } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult } from '@/types/career'
import type { Application, ApplicationFields, ApplicationItem, ApplicationItemFields, ApplicationEvent, ApplicationPage, ApplicationStage } from '@/types/careerApplications'
const base = '/api/v1/career/applications'
const path = (id: string) => `${base}/${encodeURIComponent(id)}`
export function careerApplicationsClient(scope: CareerScopeGuard) {
 const read = <T>(url: string, signal?: AbortSignal) => careerScoped(scope, () => get<T>(url, careerRequestConfig(scope, signal)))
 const write = <T>(method: 'post' | 'put' | 'delete', url: string, body: object) => careerScoped(scope, () => ({ post, put, delete: del })[method]<CareerResult<T>>(url, body, careerRequestConfig(scope)))
 return {
  list: (stage: ApplicationStage | '', offset: number, signal?: AbortSignal) => read<ApplicationPage<Application>>(`${base}?limit=20&offset=${offset}${stage ? `&stage=${stage}` : ''}`, signal),
  get: (id: string, signal?: AbortSignal) => read<CareerResult<Application>>(path(id), signal),
  create: (fields: ApplicationFields, key: string) => write<Application>('post', base, { ...fields, idempotency_key: key }),
  update: (id: string, fields: ApplicationFields, revision: number) => write<Application>('put', path(id), { ...fields, expected_revision: revision }),
  remove: (id: string, revision: number) => write<null>('delete', path(id), { expected_revision: revision }),
  items: (id: string, offset: number, signal?: AbortSignal) => read<ApplicationPage<ApplicationItem>>(`${path(id)}/items?limit=20&offset=${offset}`, signal),
  item: (id: string, itemId: string, signal?: AbortSignal) => read<CareerResult<ApplicationItem>>(`${path(id)}/items/${encodeURIComponent(itemId)}`, signal),
  createItem: (id: string, fields: ApplicationItemFields, key: string) => write<ApplicationItem>('post', `${path(id)}/items`, { ...fields, idempotency_key: key }),
  updateItem: (id: string, itemId: string, fields: ApplicationItemFields, revision: number) => write<ApplicationItem>('put', `${path(id)}/items/${encodeURIComponent(itemId)}`, { ...fields, expected_revision: revision }),
  removeItem: (id: string, itemId: string, revision: number) => write<null>('delete', `${path(id)}/items/${encodeURIComponent(itemId)}`, { expected_revision: revision }),
  history: (id: string, offset: number, signal?: AbortSignal) => read<ApplicationPage<ApplicationEvent>>(`${path(id)}/history?limit=20&offset=${offset}`, signal),
 }
}
