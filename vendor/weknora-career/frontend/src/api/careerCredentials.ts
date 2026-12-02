import{get,put}from '@/utils/request'
import{careerScoped,careerRequestConfig}from './career'
import type{CareerScopeGuard}from '../views/career/scope'
import type{CareerResult}from '../types/career'
import type{CredentialPage,CredentialState,CredentialWrite}from '../types/careerCredentials'
const base='/api/v1/career/model-credentials'
export function careerCredentialsClient(scope:CareerScopeGuard){return{
 get:(signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<CredentialPage>>(base,careerRequestConfig(scope,signal))),
 put:(id:string,body:CredentialWrite)=>careerScoped(scope,()=>put<CareerResult<CredentialState>>(`${base}/${encodeURIComponent(id)}`,body,careerRequestConfig(scope))),
}}
