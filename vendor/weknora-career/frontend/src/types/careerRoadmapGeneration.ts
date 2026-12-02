import type { RoadmapContent } from './careerRoadmap'
export interface RoadmapGenerationCapabilities { available:boolean;reason:string;models:{id:string;provider:string;model_name:string;destination:string}[] }
export interface RoadmapGenerationIntent { id:string;roadmap_id:string;base_revision:number;model_id:string;provider:string;model_name:string;destination:string;messages:{role:string;content:string}[];expires_at:string;consumed:boolean;run_id:string|null;delivery_warning:boolean;adjustment_task_ids?:string[] }
export interface RoadmapGenerationRun { id:string;intent_id:string;roadmap_id:string;base_revision:number;status:string;safe_code:string;delivery_unknown:boolean;deadline_at:string|null;created_at:string;updated_at:string;adjustment_task_ids?:string[] }
export interface RoadmapGenerationOutput { run_id:string;roadmap_id:string;base_revision:number;proposal:RoadmapContent;adjustment_task_ids?:string[] }
export interface RoadmapGenerationContext { roadmapId:string;revision:number;modelId:string;expectedContent?:RoadmapContent;adjustmentTaskIds?:string[] }
