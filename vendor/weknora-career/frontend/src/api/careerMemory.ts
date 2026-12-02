import {get,post,put,del} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {MemoryResult,MemoryPage,MemoryView,MemorySummary,MemoryRevision,MemoryDeletion,MemoryMutation} from '@/types/careerMemory'
const base='/api/v1/career/memories'
const path=(id:string)=>`${base}/${encodeURIComponent(id)}`
export function careerMemoryClient(scope:CareerScopeGuard){
 const read=<T>(url:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<MemoryResult<T>>(url,careerRequestConfig(scope,signal)))
 return {
  list:(offset:number,signal?:AbortSignal)=>read<MemoryPage<MemorySummary>>(`${base}?limit=20&offset=${offset}`,signal),
  get:(id:string,revision?:number,signal?:AbortSignal)=>read<MemoryView>(`${path(id)}${revision===undefined?'':`?revision=${revision}`}`,signal),
  revisions:(id:string,offset:number,signal?:AbortSignal)=>read<MemoryPage<MemoryRevision>>(`${path(id)}/revisions?limit=20&offset=${offset}`,signal),
  mutate:(request:MemoryMutation)=>careerScoped(scope,()=>({post,put,delete:del})[request.method]<MemoryResult<MemoryView|MemoryDeletion>>(`${request.id?path(request.id):base}${request.action}`,request.body,careerRequestConfig(scope))),
 }
}
