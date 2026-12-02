import {get,post} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import {careerMemoryProjectionClient} from './careerMemoryProjection'
import type {CareerScopeGuard} from '../views/career/scope'
import type {EvaluationRun,EvaluationAnswerInputs,EvaluationRunCapabilities,EvaluationRunConfirmation,EvaluationRunIssue,EvaluationRunPage,EvaluationRunResult} from '@/types/careerEvaluationRun'
const base='/api/v1/career/evaluation',runPath=(id:string)=>`${base}/runs/${encodeURIComponent(id)}`
export function careerEvaluationRunClient(scope:CareerScopeGuard){
 const read=<T>(url:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<EvaluationRunResult<T>>(url,careerRequestConfig(scope,signal)))
 // Confirmation and cancellation are always explicit. Auth refresh must not
 // silently replay a POST; recovery uses the original run and confirmation key.
 const write=<T>(url:string,body:EvaluationRunIssue|EvaluationRunConfirmation|Record<string,never>,signal?:AbortSignal)=>careerScoped(scope,()=>post<EvaluationRunResult<T>>(url,body,{...careerRequestConfig(scope,signal),_retry:true}))
 return{
  capabilities:(signal?:AbortSignal)=>read<EvaluationRunCapabilities>(`${base}/runs/capabilities`,signal),
  grants:(offset:number,signal?:AbortSignal)=>careerMemoryProjectionClient(scope).list(offset,signal),
  issue:(id:string,body:EvaluationRunIssue,signal?:AbortSignal)=>write<EvaluationRun>(`${base}/datasets/${encodeURIComponent(id)}/runs`,{dataset_revision:body.dataset_revision,purpose:body.purpose,k:body.k,projection_ids:[...body.projection_ids]},signal),
  list:(id:string,offset:number,signal?:AbortSignal)=>read<EvaluationRunPage>(`${base}/datasets/${encodeURIComponent(id)}/runs?limit=20&offset=${offset}`,signal),
  get:(id:string,signal?:AbortSignal)=>read<EvaluationRun>(runPath(id),signal),
  answerInputs:(id:string,caseId:string,signal?:AbortSignal)=>read<EvaluationAnswerInputs>(`${runPath(id)}/cases/${encodeURIComponent(caseId)}/answer-inputs`,signal),
  confirm:(id:string,body:EvaluationRunConfirmation,signal?:AbortSignal)=>write<EvaluationRun>(`${runPath(id)}/confirm`,{approve_confirmed:true,idempotency_key:body.idempotency_key},signal),
  cancel:(id:string,signal?:AbortSignal)=>write<EvaluationRun>(`${runPath(id)}/cancel`,{},signal),
 }
}
