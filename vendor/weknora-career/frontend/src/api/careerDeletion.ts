import {get,post} from '@/utils/request'
import {careerScoped,careerRequestConfig} from './career'
import type {CareerScopeGuard} from '../views/career/scope'
import type {CareerResult} from '@/types/career'
import type {DeletionTarget,DeletionPreview,DeletionApply,DeletionResult} from '@/types/careerMemoryContext'
import {requireSuccess} from '../views/career/state'
const base='/api/v1/career/deletion-impact-previews'
export function careerDeletionClient(scope:CareerScopeGuard){return {
 preview:async(target:DeletionTarget,signal?:AbortSignal)=>requireSuccess(await careerScoped(scope,()=>post<CareerResult<DeletionPreview>>(base,{target},careerRequestConfig(scope,signal)))).data,
 read:async(id:string,signal?:AbortSignal)=>requireSuccess(await careerScoped(scope,()=>get<CareerResult<DeletionPreview>>(`${base}/${encodeURIComponent(id)}`,careerRequestConfig(scope,signal)))).data,
 apply:async(id:string,body:DeletionApply)=>requireSuccess(await careerScoped(scope,()=>post<CareerResult<DeletionResult>>(`${base}/${encodeURIComponent(id)}/apply`,body,careerRequestConfig(scope)))).data,
}}
