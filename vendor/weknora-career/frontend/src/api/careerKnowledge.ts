import {get,post,del} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {CareerResult,CareerListResult} from '@/types/career'
import type {KnowledgeCapabilities,KnowledgeSource,KnowledgeHit,KnowledgePublish,KnowledgeSearch} from '@/types/careerKnowledge'
const base='/api/v1/career/knowledge'
export function careerKnowledgeClient(scope:CareerScopeGuard){return {
 capabilities:(signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<KnowledgeCapabilities>>(`${base}/capabilities`,careerRequestConfig(scope,signal))),
 sources:(offset=0,signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerListResult<KnowledgeSource>>(`${base}/sources?limit=20&offset=${offset}`,careerRequestConfig(scope,signal))),
 source:(id:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<KnowledgeSource>>(`${base}/sources/${encodeURIComponent(id)}`,careerRequestConfig(scope,signal))),
 publish:(body:KnowledgePublish)=>careerScoped(scope,()=>post<CareerResult<KnowledgeSource>>(`${base}/sources`,body,{...careerRequestConfig(scope),timeout:35000})),
 revoke:(id:string,generation:number)=>careerScoped(scope,()=>del<CareerResult<KnowledgeSource>>(`${base}/sources/${encodeURIComponent(id)}?expected_generation=${generation}`,undefined,careerRequestConfig(scope))),
 search:(body:KnowledgeSearch,signal?:AbortSignal)=>careerScoped(scope,()=>post<CareerResult<KnowledgeHit[]>>(`${base}/search`,body,careerRequestConfig(scope,signal))),
}}
