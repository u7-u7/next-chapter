import { get, post } from '@/utils/request'
import { careerScoped, careerRequestConfig } from './career'
import type { CareerScopeGuard } from '../views/career/scope'
import type { CareerResult } from '@/types/career'
import type { RoadmapGenerationCapabilities, RoadmapGenerationIntent, RoadmapGenerationRun, RoadmapGenerationOutput } from '@/types/careerRoadmapGeneration'
import type { RoadmapGenerationClient } from '../views/career/roadmapGeneration'
import { requireSuccess } from '../views/career/state'
const base='/api/v1/career'
export function careerRoadmapGenerationClient(scope:CareerScopeGuard):RoadmapGenerationClient {
 const read=async<T>(path:string,signal?:AbortSignal)=>requireSuccess(await careerScoped(scope,()=>get<CareerResult<T>>(`${base}/${path}`,careerRequestConfig(scope,signal)))).data
 const write=async<T>(path:string,body:object,signal?:AbortSignal)=>requireSuccess(await careerScoped(scope,()=>post<CareerResult<T>>(`${base}/${path}`,body,careerRequestConfig(scope,signal)))).data
 return {
  capabilities:signal=>read<RoadmapGenerationCapabilities>('roadmap-generation-capabilities',signal),
  preview:(ctx,signal)=>write<RoadmapGenerationIntent>(`roadmaps/${encodeURIComponent(ctx.roadmapId)}/generation-intents`,{expected_revision:ctx.revision,model_id:ctx.modelId,...(ctx.adjustmentTaskIds!==undefined?{adjustment_task_ids:[...ctx.adjustmentTaskIds]}:{})},signal),
  intent:(id,signal)=>read<RoadmapGenerationIntent>(`roadmap-generation-intents/${encodeURIComponent(id)}`,signal),
  confirm:(id,key)=>write<RoadmapGenerationRun>(`roadmap-generation-intents/${encodeURIComponent(id)}/confirm`,{approve_confirmed:true,idempotency_key:key}),
  run:(id,signal)=>read<RoadmapGenerationRun>(`roadmap-generations/${encodeURIComponent(id)}`,signal),
  output:(id,signal)=>read<RoadmapGenerationOutput>(`roadmap-generations/${encodeURIComponent(id)}/output`,signal),
  cancel:id=>write<RoadmapGenerationRun>(`roadmap-generations/${encodeURIComponent(id)}/cancel`,{}),
 }
}
