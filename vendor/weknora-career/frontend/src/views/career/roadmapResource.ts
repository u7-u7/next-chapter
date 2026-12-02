import type {RoadmapView} from '../../types/careerRoadmap'
import type {CareerScopeGuard} from './scope'
import {roadmapStatus} from './roadmap'
import type {RoadmapResourceCapabilities,RoadmapResourceCheck,RoadmapResourceCheckWrite,RoadmapResourceResponse,RoadmapResourceSelection,RoadmapResourceStatus} from '../../types/careerRoadmapResource'
export interface RoadmapResourceChoice{key:string;label:string;selection:RoadmapResourceSelection;resource:{title:string;url:string}}
export interface RoadmapResourceClient{
 capabilities(id:string,revision:number,signal?:AbortSignal):Promise<RoadmapResourceResponse<RoadmapResourceCapabilities>>
 check(id:string,body:RoadmapResourceCheckWrite,signal?:AbortSignal):Promise<RoadmapResourceResponse<RoadmapResourceCheck>>
}
export const resourceStatusLabels:Record<RoadmapResourceStatus,string>={reachable:'检查时地址可达',not_found:'资源不存在或已移除',access_restricted:'访问受限，可能需要登录或授权',rate_limited:'站点限流，可达性未确认',server_error:'站点服务异常',http_error:'其他 HTTP 响应，不能确认可用',blocked:'安全规则阻止访问',redirect_limit:'超过允许的跳转次数',timeout:'检查超时，可达性未确认',network_error:'网络失败，可达性未确认',tls_error:'TLS 校验失败，可达性未确认',cancelled:'检查已取消，不保证远端未收到请求'}
const record=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const exact=(v:Record<string,unknown>,keys:string[])=>Object.keys(v).length===keys.length&&Object.keys(v).every(k=>keys.includes(k))
const id=(v:unknown):v is string=>typeof v==='string'&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=='00000000-0000-0000-0000-000000000000'
export function resourceSelectionKey(v:RoadmapResourceSelection){return v.kind==='task'?`task:${v.task_id}:${v.resource_index}`:`seed:${v.resource_index}`}
function validSelection(v:unknown):v is RoadmapResourceSelection{return record(v)&&Number.isInteger(v.resource_index)&&typeof v.resource_index==='number'&&v.resource_index>=0&&v.resource_index<5&&(v.kind==='task'?exact(v,['kind','task_id','resource_index'])&&id(v.task_id):v.kind==='generation_seed'&&exact(v,['kind','resource_index']))}
function validResource(v:unknown):v is {title:string;url:string}{return record(v)&&exact(v,['title','url'])&&typeof v.title==='string'&&Array.from(v.title).length<=200&&typeof v.url==='string'&&new TextEncoder().encode(v.url).length<=2048}
export function roadmapResourceChoices(view:RoadmapView):RoadmapResourceChoice[]{
 if(!Array.isArray(view.tasks)||view.tasks.length>100)return[]
 const rows:RoadmapResourceChoice[]=[]
 for(const task of view.tasks){if(!id(task.id)||!Array.isArray(task.resources)||task.resources.length>5)continue;for(const [index,resource] of task.resources.entries()){if(!validResource(resource))continue;const selection:RoadmapResourceSelection={kind:'task',task_id:task.id,resource_index:index};rows.push({key:resourceSelectionKey(selection),label:`任务：${task.title} · 资源 ${index+1}`,selection,resource:{...resource}})}}
 const seed=view.generation_seed?.resources
 if(Array.isArray(seed)&&seed.length<=5)for(const [index,resource] of seed.entries()){if(!validResource(resource))continue;const selection:RoadmapResourceSelection={kind:'generation_seed',resource_index:index};rows.push({key:resourceSelectionKey(selection),label:`初始固定资源 ${index+1}`,selection,resource:{...resource}})}
 return rows
}
function validCapabilities(v:unknown,roadmap:string,revision:number):v is RoadmapResourceCapabilities{return record(v)&&exact(v,['roadmap_id','revision','available','reason','timeout_seconds','max_redirects','scope'])&&v.roadmap_id===roadmap&&v.revision===revision&&typeof v.available==='boolean'&&typeof v.reason==='string'&&v.reason.length<=200&&v.timeout_seconds===8&&v.max_redirects===3&&v.scope==='reachability_only'}
function validOrigin(value:unknown):value is string{
 if(typeof value!=='string'||value.length>2048||/[\s\u0000-\u001f\u007f]/u.test(value))return false
 try{const u=new URL(value);return u.protocol==='https:'&&!u.port&&!u.username&&!u.password&&!u.search&&!u.hash&&value.replace(/:443$/,'')===u.origin}catch{return false}
}
export function validResourceCheck(v:unknown,roadmap:string,revision:number,choice:RoadmapResourceChoice):v is RoadmapResourceCheck{
 if(!record(v)||Object.keys(v).some(k=>!['roadmap_id','revision','selection','resource','status','method','http_status','redirect_count','final_origin','checked_at','scope'].includes(k))||v.roadmap_id!==roadmap||v.revision!==revision||!validSelection(v.selection)||resourceSelectionKey(v.selection)!==choice.key||!validResource(v.resource)||v.resource.title!==choice.resource.title||v.resource.url!==choice.resource.url||typeof v.status!=='string'||!Object.hasOwn(resourceStatusLabels,v.status)||(typeof v.method!=='string'||!['none','HEAD','GET'].includes(v.method))||!Number.isInteger(v.redirect_count)||typeof v.redirect_count!=='number'||v.redirect_count<0||v.redirect_count>3||v.scope!=='reachability_only'||typeof v.checked_at!=='string'||!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(v.checked_at)||!Number.isFinite(Date.parse(v.checked_at)))return false
 if(!(v.http_status===undefined||Number.isInteger(v.http_status)&&typeof v.http_status==='number'&&v.http_status>=100&&v.http_status<=599)||!(v.final_origin===undefined||validOrigin(v.final_origin))||v.http_status!==undefined&&!v.final_origin||v.method==='none'&&(v.http_status!==undefined||v.redirect_count!==0||v.final_origin!==undefined))return false
 return v.status!=='reachable'||typeof v.http_status==='number'&&v.http_status>=200&&v.http_status<=299
}
export function roadmapResourceState(){return{roadmapId:'',revision:0,choices:[] as RoadmapResourceChoice[],selected:'',capabilities:null as RoadmapResourceCapabilities|null,result:null as RoadmapResourceCheck|null,approved:false,loading:false,busy:false,locked:false,unknown:false,error:'',message:''}}
function data<T>(value:RoadmapResourceResponse<T>):T{if(value?.success!==true||!value.data)throw Error('invalid resource reply');return value.data}
export function roadmapResourceController(s:ReturnType<typeof roadmapResourceState>,scope:CareerScopeGuard,client:RoadmapResourceClient,onPrivateGone:()=>void=()=>{}){
 let planEpoch=0,probeEpoch=0,capRead=0,capAbort:AbortController|undefined,probeAbort:AbortController|undefined
 function clear(){planEpoch++;probeEpoch++;capRead++;capAbort?.abort();probeAbort?.abort();Object.assign(s,roadmapResourceState())}
 function privateLost(){clear();s.locked=true;s.error='登录或私人访问已失效；已清除资源地址、核验结果与同意。此前已开始的访问仍可能到达站点。';onPrivateGone()}
 function current(n:number){if(!scope.ensureCurrent()){clear();s.locked=true;return false};return n===planEpoch&&!s.locked}
 function fail(error:unknown,message:string){if([401,403,404].includes(roadmapStatus(error)))privateLost();else s.error=message}
 function choose(key:string){probeEpoch++;probeAbort?.abort();s.busy=false;s.result=null;s.approved=false;s.error='';s.message='';s.unknown=false;s.selected=s.choices.some(v=>v.key===key)?key:''}
 function pause(){capRead++;probeEpoch++;capAbort?.abort();probeAbort?.abort();s.capabilities=null;s.loading=false;s.approved=false;s.result=null;if(s.busy){s.unknown=true;s.message='核验已中断；站点可能已收到请求。再次主动核验会再访问地址。'}s.busy=false}
 async function refresh(){const n=planEpoch;if(!current(n)||!s.roadmapId||s.busy)return;const ticket=++capRead;capAbort?.abort();capAbort=new AbortController();s.loading=true;s.approved=false;s.error=''
  try{const value=data(await client.capabilities(s.roadmapId,s.revision,capAbort.signal));if(!current(n)||ticket!==capRead)return;if(!validCapabilities(value,s.roadmapId,s.revision))throw Error('invalid resource capabilities');s.capabilities={...value}}
  catch(error){if(current(n)&&ticket===capRead){s.capabilities=null;fail(error,'无法核对当前资源核验能力；未发起站点地址核验。请显式重新读取。')}}
  finally{if(current(n)&&ticket===capRead)s.loading=false}
 }
 async function start(view:RoadmapView,readCapabilities=true){clear();if(!current(planEpoch))return;if(!id(view.id)||!Number.isSafeInteger(view.revision)||view.revision<1){s.error='当前计划身份或修订无法核对，未发起核验。';return}s.roadmapId=view.id;s.revision=view.revision;s.choices=roadmapResourceChoices(view);if(readCapabilities)await refresh()}
 async function check(){const n=planEpoch,choice=s.choices.find(v=>v.key===s.selected);if(!current(n)||s.busy||s.loading||!s.approved||!choice||!s.capabilities?.available)return
  const frozen={...choice,selection:{...choice.selection},resource:{...choice.resource}},ticket=++probeEpoch;probeAbort?.abort();probeAbort=new AbortController();s.busy=true;s.approved=false;s.result=null;s.unknown=false;s.error='';s.message=''
  try{const value=data(await client.check(s.roadmapId,{expected_revision:s.revision,selection:frozen.selection,explicit_confirm:true},probeAbort.signal));if(!current(n)||ticket!==probeEpoch)return;if(!validResourceCheck(value,s.roadmapId,s.revision,frozen))throw Error('invalid resource check');s.result={...value,selection:{...value.selection},resource:{...value.resource}};s.message='已取得本次地址核验回执；只代表检查时的可达性，不改变资源的未验证标记。'}
  catch(error){if(current(n)&&ticket===probeEpoch){s.unknown=true;if(roadmapStatus(error)===409)s.capabilities=null;fail(error,'未取得有效核验回执，站点可能已收到请求。不会自动重试；再次主动核验会重新访问选中地址。')}}
  finally{if(current(n)&&ticket===probeEpoch)s.busy=false}
 }
 return{clear,privateLost,choose,pause,refresh,start,check}
}
