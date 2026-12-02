import {get,post} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {RoadmapResourceCapabilities,RoadmapResourceCheck,RoadmapResourceCheckWrite,RoadmapResourceResponse} from '@/types/careerRoadmapResource'
const path=(id:string)=>`/api/v1/career/roadmaps/${encodeURIComponent(id)}`
export function careerRoadmapResourceClient(scope:CareerScopeGuard){return{
 capabilities:(id:string,revision:number,signal?:AbortSignal)=>careerScoped(scope,()=>get<RoadmapResourceResponse<RoadmapResourceCapabilities>>(`${path(id)}/resource-check-capabilities?expected_revision=${revision}`,careerRequestConfig(scope,signal))),
 // Website visits have no durable idempotency receipt. Prevent the shared auth
 // interceptor from automatically replaying this explicitly authorized POST.
 check:(id:string,body:RoadmapResourceCheckWrite,signal?:AbortSignal)=>careerScoped(scope,()=>post<RoadmapResourceResponse<RoadmapResourceCheck>>(`${path(id)}/resource-checks`,{expected_revision:body.expected_revision,selection:body.selection.kind==='task'?{kind:body.selection.kind,task_id:body.selection.task_id,resource_index:body.selection.resource_index}:{kind:body.selection.kind,resource_index:body.selection.resource_index},explicit_confirm:body.explicit_confirm},{...careerRequestConfig(scope,signal),_retry:true})),
}}
