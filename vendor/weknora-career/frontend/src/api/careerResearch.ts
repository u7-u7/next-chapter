import {get,post,del} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {CareerResult} from '../types/career'
import type {ResearchCapabilities,ResearchStart,ResearchSummary,ResearchView,ResearchStepView} from '../types/careerResearch'
const base='/api/v1/career/knowledge/research',id=encodeURIComponent
export function careerResearchClient(scope:CareerScopeGuard){
 const read=<T>(path:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<T>>(base+path,careerRequestConfig(scope,signal)))
 const write=(path:string,body:object,signal?:AbortSignal)=>careerScoped(scope,()=>post<CareerResult<ResearchView>>(base+path,body,{...careerRequestConfig(scope,signal),timeout:95000}))
 return{
  capabilities:(signal?:AbortSignal)=>read<ResearchCapabilities>('/capabilities',signal),recent:(signal?:AbortSignal)=>read<ResearchSummary[]>('',signal),
  view:(value:string,signal?:AbortSignal)=>read<ResearchView>(`/${id(value)}`,signal),step:(value:string,step:string,signal?:AbortSignal)=>read<ResearchStepView>(`/${id(value)}/steps/${id(step)}`,signal),
  create:(body:ResearchStart,signal?:AbortSignal)=>write('',body,signal),preview:(value:string,revision:number,signal?:AbortSignal)=>write(`/${id(value)}/preview`,{expected_revision:revision},signal),
  send:(value:string,step:string,revision:number,key:string,signal?:AbortSignal)=>write(`/${id(value)}/steps/${id(step)}/confirm`,{approved:true,expected_revision:revision,idempotency_key:key},signal),
  resume:(value:string,step:string,revision:number,signal?:AbortSignal)=>write(`/${id(value)}/steps/${id(step)}/resume`,{expected_revision:revision},signal),
  cancel:(value:string,revision:number,signal?:AbortSignal)=>write(`/${id(value)}/cancel`,{expected_revision:revision},signal),
  remove:(value:string,revision:number,signal?:AbortSignal)=>careerScoped(scope,()=>del<CareerResult<{deleted:boolean}>>(`${base}/${id(value)}`,{expected_revision:revision},careerRequestConfig(scope,signal))),
 }
}
