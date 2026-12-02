import{get,post}from '@/utils/request'
import{careerScoped,careerRequestConfig}from './career'
import type{CareerScopeGuard}from '../views/career/scope'
import type{CareerResult}from '../types/career'
import type{EmbeddingCapabilities,EmbeddingIssue,EmbeddingPreview,EmbeddingProgress,EmbeddingRun,VectorCapabilities,VectorQueryIssue,VectorQueryPreview,VectorResult}from '../types/careerVectors'
const base='/api/v1/career/knowledge',id=encodeURIComponent
export function careerVectorsClient(scope:CareerScopeGuard){
 const read=<T>(url:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<T>>(base+url,careerRequestConfig(scope,signal)))
 const write=<T>(url:string,body:object)=>careerScoped(scope,()=>post<CareerResult<T>>(base+url,body,{...careerRequestConfig(scope),timeout:35000}))
 return{
  publishing:(signal?:AbortSignal)=>read<EmbeddingCapabilities>('/embedding/capabilities',signal),
  querying:(signal?:AbortSignal)=>read<VectorCapabilities>('/queries/capabilities',signal),
  progress:(policy:string,model:string,signal?:AbortSignal)=>read<EmbeddingProgress>(`/embedding/sources/${id(policy)}/progress?model_id=${id(model)}`,signal),
  preview:(body:EmbeddingIssue)=>write<EmbeddingPreview>('/embedding/intents',body),
  intent:(intent:string,signal?:AbortSignal)=>read<EmbeddingPreview>(`/embedding/intents/${id(intent)}`,signal),
  send:(intent:string,key:string)=>write<EmbeddingRun>(`/embedding/intents/${id(intent)}/confirm`,{approved:true,idempotency_key:key}),
  run:(run:string,signal?:AbortSignal)=>read<EmbeddingRun>(`/embedding/runs/${id(run)}`,signal),
  queryPreview:(body:VectorQueryIssue)=>write<VectorQueryPreview>('/queries',body),
  recent:(signal?:AbortSignal)=>read<VectorQueryPreview[]>('/queries',signal),
  queryIntent:(query:string,signal?:AbortSignal)=>read<VectorQueryPreview>(`/queries/${id(query)}`,signal),
  querySend:(query:string,key:string)=>write<VectorResult>(`/queries/${id(query)}/confirm`,{approved:true,idempotency_key:key}),
  result:(query:string,signal?:AbortSignal)=>read<VectorResult>(`/queries/${id(query)}/results`,signal),
 }
}
