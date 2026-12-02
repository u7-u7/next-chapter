import { get, post, put, del } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult } from '@/types/career'
import type { RoadmapView, RoadmapSummary, RoadmapRevision, RoadmapPreview, RoadmapMutation, RoadmapPage } from '@/types/careerRoadmap'
const base='/api/v1/career/roadmaps'
const path=(id:string)=>`${base}/${encodeURIComponent(id)}`
export function careerRoadmapClient(scope:CareerScopeGuard) {
 const read=<T>(url:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<T>(url,careerRequestConfig(scope,signal)))
 return {
  list:(offset:number,signal?:AbortSignal)=>read<RoadmapPage<RoadmapSummary>>(`${base}?limit=20&offset=${offset}`,signal),
  get:(id:string,revision?:number,signal?:AbortSignal)=>read<CareerResult<RoadmapView>>(`${path(id)}${revision===undefined?'':`?revision=${revision}`}`,signal),
  revisions:(id:string,offset:number,signal?:AbortSignal)=>read<RoadmapPage<RoadmapRevision>>(`${path(id)}/revisions?limit=20&offset=${offset}`,signal),
  preview:(id:string,body:{expected_revision:number;window_start:string;daily_capacity_minutes:number},signal?:AbortSignal)=>careerScoped(scope,()=>post<CareerResult<RoadmapPreview>>(`${path(id)}/reschedule-preview`,body,careerRequestConfig(scope,signal))),
  mutate:(request:RoadmapMutation)=>careerScoped(scope,()=>({post,put,delete:del})[request.method]<CareerResult<RoadmapView|null>>(`${request.id?path(request.id):base}${request.action}`,request.body,careerRequestConfig(scope))),
 }
}
