import {get,post,put} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {CareerListResult,CareerResult} from '@/types/career'
import type {CareerGenerationCapabilities,CareerGenerationRun} from '@/types/careerGeneration'
import type {CareerApprovedComposition} from '@/types/careerProposal'
import type {RewriteIntent,RewriteReview,RewriteDecision,ApprovedRewriteText} from '@/types/careerRewrite'
const base='/api/v1/career',part=(id:string)=>encodeURIComponent(id)
export function careerRewriteClient(scope:CareerScopeGuard){
 const read=<T>(url:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<T>>(`${base}/${url}`,careerRequestConfig(scope,signal))).then(r=>{if(!r.success)throw Error('private rewrite read unavailable');return r.data})
 return{
  capabilities:(signal?:AbortSignal)=>read<CareerGenerationCapabilities>('generation-capabilities?operation=rewrite',signal),
  issue:(id:string,revision:number,model:string,targets:string[],baseID:string|null,parent?:string,signal?:AbortSignal,includeReason=false)=>careerScoped(scope,()=>post<CareerResult<RewriteIntent>>(`${base}/resume-compositions/${part(id)}/generation-intents`,{expected_revision:revision,model_id:model,operation:'rewrite',rewrite_target_ids:[...targets],...(baseID?{base_approved_id:baseID}:{}),...(parent?{parent_run_id:parent}:{}),...(includeReason?{include_rewrite_reason:true}:{})},careerRequestConfig(scope,signal))).then(r=>{if(!r.success)throw Error('rewrite issue unavailable');return r.data}),
  intent:(id:string,signal?:AbortSignal)=>read<RewriteIntent>(`generation-intents/${part(id)}`,signal),
  confirm:(id:string,key:string)=>careerScoped(scope,()=>post<CareerResult<CareerGenerationRun>>(`${base}/generation-intents/${part(id)}/confirm`,{approved:true,idempotency_key:key},careerRequestConfig(scope))).then(r=>{if(!r.success)throw Error('rewrite confirm unavailable');return r.data}),
  run:(id:string,signal?:AbortSignal)=>read<CareerGenerationRun>(`composition-generations/${part(id)}`,signal),
  review:(id:string,revision?:number,signal?:AbortSignal)=>read<RewriteReview>(`composition-generations/${part(id)}/review?expected_operation=rewrite${revision===undefined?'':`&revision=${revision}`}`,signal),
  save:(id:string,revision:number,decisions:RewriteDecision[])=>careerScoped(scope,()=>put<CareerResult<RewriteReview>>(`${base}/composition-generations/${part(id)}/review`,{expected_operation:'rewrite',expected_review_revision:revision,decisions:decisions.map(d=>({block_id:d.block_id,claim_id:d.claim_id,status:d.status}))},careerRequestConfig(scope))).then(r=>{if(!r.success)throw Error('rewrite review unavailable');return r.data}),
  approve:(id:string,revision:number,key:string)=>careerScoped(scope,()=>post<CareerResult<CareerApprovedComposition>>(`${base}/composition-generations/${part(id)}/approved-versions`,{expected_operation:'rewrite',review_revision:revision,explicit_confirm:true,idempotency_key:key},careerRequestConfig(scope))).then(r=>{if(!r.success)throw Error('rewrite approval unavailable');return r.data}),
  versions:(id:string,offset:number,operation:'all'|'rewrite'='all',signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerListResult<CareerApprovedComposition>>(`${base}/resume-compositions/${part(id)}/approved-versions?operation=${operation}&limit=20&offset=${offset}`,careerRequestConfig(scope,signal))).then(r=>({success:r.success,data:r.data,total:r.total})),
  version:(id:string,operation:string,signal?:AbortSignal)=>read<CareerApprovedComposition>(`approved-versions/${part(id)}${operation==='rewrite'?'?expected_operation=rewrite':''}`,signal),
  text:(id:string,signal?:AbortSignal)=>read<ApprovedRewriteText>(`approved-versions/${part(id)}/text-preview?expected_operation=rewrite`,signal),
 }
}
