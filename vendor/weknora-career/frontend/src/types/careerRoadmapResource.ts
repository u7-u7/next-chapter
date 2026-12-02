export type RoadmapResourceSelection={kind:'task';task_id:string;resource_index:number}|{kind:'generation_seed';resource_index:number}
export interface RoadmapResourceCapabilities{roadmap_id:string;revision:number;available:boolean;reason:string;timeout_seconds:8;max_redirects:3;scope:'reachability_only'}
export type RoadmapResourceStatus='reachable'|'not_found'|'access_restricted'|'rate_limited'|'server_error'|'http_error'|'blocked'|'redirect_limit'|'timeout'|'network_error'|'tls_error'|'cancelled'
export interface RoadmapResourceCheckWrite{expected_revision:number;selection:RoadmapResourceSelection;explicit_confirm:true}
export interface RoadmapResourceCheck{roadmap_id:string;revision:number;selection:RoadmapResourceSelection;resource:{title:string;url:string};status:RoadmapResourceStatus;method:'none'|'HEAD'|'GET';http_status?:number;redirect_count:number;final_origin?:string;checked_at:string;scope:'reachability_only'}
export interface RoadmapResourceResponse<T>{success:boolean;data:T}
