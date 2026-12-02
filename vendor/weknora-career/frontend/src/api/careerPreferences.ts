import{get,put}from '@/utils/request'
import{careerScoped,careerRequestConfig}from './career'
import type{CareerScopeGuard}from '../views/career/scope'
import type{CareerResult}from '@/types/career'
import type{PreferencePage,PreferenceWrite}from '@/types/careerPreferences'
const base='/api/v1/career/preferences'
export function careerPreferencesClient(scope:CareerScopeGuard){return{
 get:(signal?:AbortSignal)=>careerScoped(scope,()=>get<CareerResult<PreferencePage>>(base,careerRequestConfig(scope,signal))),
 put:(body:PreferenceWrite)=>careerScoped(scope,()=>put<CareerResult<PreferencePage>>(base,body,careerRequestConfig(scope))),
}}
