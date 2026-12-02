import {get,post,put,del} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {EvaluationResult,EvaluationPage,EvaluationDataset,EvaluationSummary,EvaluationRevision,EvaluationObservation,EvaluationObservationSummary,EvaluationMutation,EvaluationWriteResult,EvaluationPairedReplay} from '@/types/careerEvaluation'
const base='/api/v1/career/evaluation/datasets'
const path=(id:string)=>`${base}/${encodeURIComponent(id)}`
export function careerEvaluationClient(scope:CareerScopeGuard){
 const read=<T>(url:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<EvaluationResult<T>>(url,careerRequestConfig(scope,signal)))
 return {
  list:(offset:number,signal?:AbortSignal)=>read<EvaluationPage<EvaluationSummary>>(`${base}?limit=20&offset=${offset}`,signal),
  get:(id:string,revision?:number,signal?:AbortSignal)=>read<EvaluationDataset>(`${path(id)}${revision===undefined?'':`?revision=${revision}`}`,signal),
  revisions:(id:string,offset:number,signal?:AbortSignal)=>read<EvaluationPage<EvaluationRevision>>(`${path(id)}/revisions?limit=20&offset=${offset}`,signal),
  observations:(id:string,offset:number,signal?:AbortSignal)=>read<EvaluationPage<EvaluationObservationSummary>>(`${path(id)}/observations?limit=20&offset=${offset}`,signal),
  observation:(id:string,observationId:string,signal?:AbortSignal)=>read<EvaluationObservation>(`${path(id)}/observations/${encodeURIComponent(observationId)}`,signal),
  pairedReplay:(id:string,nativeId:string,openVikingId:string,signal?:AbortSignal)=>
   read<EvaluationPairedReplay>(`${path(id)}/paired-replay/${encodeURIComponent(nativeId)}/${encodeURIComponent(openVikingId)}`,signal),
  mutate:(r:EvaluationMutation)=>careerScoped(scope,()=>({post,put,delete:del})[r.method]<EvaluationWriteResult>(`${r.id?path(r.id):base}${r.action}${r.observationId?`/${encodeURIComponent(r.observationId)}`:''}`,r.body,careerRequestConfig(scope))),
 }
}
