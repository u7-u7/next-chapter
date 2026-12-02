import{get,post,del}from '@/utils/request'
import{careerScoped,careerRequestConfig}from './career'
import type{CareerScopeGuard}from '../views/career/scope'
import type{CareerResult}from '../types/career'
import type{AnswerCapabilities,AnswerIssue,AnswerView}from '../types/careerAnswers'
const base='/api/v1/career/knowledge/answers',id=encodeURIComponent
export function careerAnswersClient(scope:CareerScopeGuard){
 const read=<T>(path:string,signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<T>>(base+path,careerRequestConfig(scope,signal)))
 const write=(path:string,body:object)=>careerScoped(scope,()=>post<CareerResult<AnswerView>>(base+path,body,{...careerRequestConfig(scope),timeout:35000}))
 return{capabilities:(signal?:AbortSignal)=>read<AnswerCapabilities>('/capabilities',signal),recent:(signal?:AbortSignal)=>read<AnswerView[]>('',signal),view:(value:string,signal?:AbortSignal)=>read<AnswerView>(`/${id(value)}`,signal),preview:(body:AnswerIssue)=>write('',body),send:(value:string,key:string)=>write(`/${id(value)}/confirm`,{approved:true,idempotency_key:key}),cancel:(value:string)=>write(`/${id(value)}/cancel`,{}),remove:(value:string)=>careerScoped(scope,()=>del<CareerResult<{deleted:boolean}>>(`${base}/${id(value)}`,undefined,careerRequestConfig(scope)))}
}
