import {roadmapContent,validRoadmapProposal,validRoadmapSeed,validRoadmapAdjustmentSelection,validSelectedRoadmapProposal} from './roadmap'
import type { RoadmapGenerationCapabilities, RoadmapGenerationContext, RoadmapGenerationIntent, RoadmapGenerationRun, RoadmapGenerationOutput } from '../../types/careerRoadmapGeneration'
export interface RoadmapGenerationClient {
 capabilities(signal?:AbortSignal):Promise<RoadmapGenerationCapabilities>
 preview(ctx:RoadmapGenerationContext,signal?:AbortSignal):Promise<RoadmapGenerationIntent>
 intent(id:string,signal?:AbortSignal):Promise<RoadmapGenerationIntent>
 confirm(id:string,key:string):Promise<RoadmapGenerationRun>
 run(id:string,signal?:AbortSignal):Promise<RoadmapGenerationRun>
 output(id:string,signal?:AbortSignal):Promise<RoadmapGenerationOutput>
 cancel(id:string):Promise<RoadmapGenerationRun>
}
export const roadmapGenerationState=()=>({intent:null as RoadmapGenerationIntent|null,run:null as RoadmapGenerationRun|null,output:null as RoadmapGenerationOutput|null,context:null as RoadmapGenerationContext|null,approved:false,busy:false,cancelling:false,reading:false,unknown:false,locked:false,message:'',receipt:null as {intentId:string;key:string;runId:string|null}|null})
export type RoadmapGenerationState=ReturnType<typeof roadmapGenerationState>
export const generationPending=(s:RoadmapGenerationState)=>s.busy||s.cancelling||s.reading||s.unknown||s.run?.status==='running'
export const generationBlocking=(s:RoadmapGenerationState)=>generationPending(s)||!!s.intent||!!s.output||!!s.receipt
const clone=<T>(value:T):T=>JSON.parse(JSON.stringify(value))
export function roadmapGenerationController(s:RoadmapGenerationState,client:RoadmapGenerationClient,current:()=>boolean,privateGone:()=>void=()=>{},uuid:()=>string=()=>crypto.randomUUID()){
 let epoch=0,abort=new AbortController()
 const valid=(e:number)=>e===epoch&&!s.locked&&current()
 const expired=()=>!s.intent||!Number.isFinite(Date.parse(s.intent.expires_at))||Date.parse(s.intent.expires_at)<=Date.now()
 const bound=(v:{roadmap_id:string;base_revision:number;adjustment_task_ids?:string[]})=>!!s.context&&v.roadmap_id===s.context.roadmapId&&v.base_revision===s.context.revision&&sameSelection(v.adjustment_task_ids,s.context.adjustmentTaskIds)
 function clear(privateLoss=false){epoch++;abort.abort();abort=new AbortController();const receipt=privateLoss?s.receipt:null;Object.assign(s,roadmapGenerationState(),{locked:privateLoss,receipt})}
 function fail(error:unknown){const status=roadmapGenerationStatus(error);if([401,403,404].includes(status)){clear(true);privateGone();return} s.message=status===409?'计划、来源或授权已变化；请核对当前计划。不会自动重试。':'请求未能确认完成；不会自动重试或再次发送模型。'}
 function checkIntent(v:RoadmapGenerationIntent,recovery=false){if(!v||!bound(v)||v.model_id!==s.context?.modelId||!v.id||!Array.isArray(v.messages)||(!v.messages.length&&!(recovery&&v.consumed&&v.run_id))||typeof v.consumed!=='boolean'||(v.consumed?typeof v.run_id!=='string'||!v.run_id:v.run_id!==null)||v.messages.some(m=>typeof m.role!=='string'||typeof m.content!=='string')||typeof v.provider!=='string'||typeof v.destination!=='string')throw new Error('invalid intent');if(s.context&&(s.context.expectedContent?.generation_seed||s.context.adjustmentTaskIds!==undefined)&&!(recovery&&v.consumed&&v.run_id&&!v.messages.length)&&!fixedDisclosureMatches(v,s.context))throw new Error('invalid seed disclosure')}
 function receiveRun(v:RoadmapGenerationRun){if(!v||!bound(v)||v.intent_id!==s.receipt?.intentId||!v.id||!['running','succeeded','failed','cancelled','unknown'].includes(v.status))throw new Error('invalid run');if(s.receipt?.runId&&v.id!==s.receipt.runId)throw new Error('run mismatch');s.run=clone(v);if(s.receipt)s.receipt.runId=v.id;s.unknown=false;s.output=null}
 async function output(e:number){if(s.run?.status!=='succeeded')return;const run=s.run;const value=await client.output(run.id,abort.signal);if(!valid(e))return;if(!value||!bound(value)||value.run_id!==run.id||!value.proposal||!Array.isArray(value.proposal.tasks)||!value.proposal.tasks.length)throw new Error('invalid output');if(s.context?.expectedContent&&!(s.context.adjustmentTaskIds!==undefined?validSelectedRoadmapProposal(s.context.expectedContent,value.proposal,s.context.adjustmentTaskIds):validRoadmapProposal(s.context.expectedContent,value.proposal)))throw new Error('invalid proposal scope');s.output=clone(value)}
 return {expired,clear,
  async preview(ctx:RoadmapGenerationContext){if(s.locked||generationBlocking(s)||!current())return;clear();if(ctx.adjustmentTaskIds!==undefined&&(!ctx.expectedContent||!validRoadmapAdjustmentSelection(ctx.expectedContent,ctx.adjustmentTaskIds))){s.message='请选择当前计划中不重复的任务后重新预览。';return}s.context=clone(ctx);s.busy=true;const e=epoch;try{const value=await client.preview(ctx,abort.signal);if(!valid(e))return;checkIntent(value);if(value.consumed)throw new Error('already consumed');s.intent=clone(value);s.approved=false}catch(error){if(valid(e))fail(error)}finally{if(valid(e))s.busy=false}},
  async confirm(){if(s.locked||s.busy||s.cancelling||s.reading||s.receipt||!s.approved||expired()||!s.intent||s.intent.consumed||!current())return;const e=epoch;s.receipt={intentId:s.intent.id,key:uuid(),runId:null};s.busy=true;s.approved=false;s.message='';try{const value=await client.confirm(s.receipt.intentId,s.receipt.key);if(!valid(e))return;receiveRun(value);await output(e)}catch(error){if(valid(e)){s.unknown=true;fail(error)}}finally{if(valid(e))s.busy=false}},
  async refresh(){if(s.locked||s.busy||s.cancelling||s.reading||!s.receipt||!current())return;const e=epoch;s.reading=true;s.message='';try{if(!s.receipt.runId){const value=await client.intent(s.receipt.intentId,abort.signal);if(!valid(e))return;checkIntent(value,true);if(value.id!==s.receipt.intentId)throw new Error('intent mismatch');s.intent=clone(value);if(!value.consumed||!value.run_id){s.unknown=true;s.message='尚未读到已消费运行；原请求可能仍在处理中。只读核对不会重发。';return}s.receipt.runId=value.run_id}const value=await client.run(s.receipt.runId,abort.signal);if(!valid(e))return;receiveRun(value);await output(e)}catch(error){if(valid(e))fail(error)}finally{if(valid(e))s.reading=false}},
  async cancel(){if(s.locked||s.cancelling||s.reading||!s.receipt||(!s.busy&&s.run?.status!=='running')||!current())return;let e=epoch;s.cancelling=true;s.message='';try{
   // The API binds intent/run to the same durable ID, including before confirm returns.
   const value=await client.cancel(s.receipt.runId??s.receipt.intentId);if(!valid(e))return;receiveRun(value);
   // Cancellation is the newest acknowledged server state: fence late confirm/output responses.
   epoch++;e=epoch;abort.abort();abort=new AbortController();s.busy=false;s.cancelling=false;await output(e)
  }catch(error){if(valid(e)){s.unknown=true;fail(error)}}finally{if(e===epoch)s.cancelling=false}},
  proposal(){if(s.locked||generationPending(s)||!s.output||!bound(s.output)||!current())return null;return clone(s.output)},
 }
}

export function roadmapGenerationStatus(error:unknown):number {
 const value=error as {response?:{status?:number};status?:number;$httpStatus?:number;code?:number;error?:{code?:number}}|null
 return value?.response?.status??value?.status??value?.$httpStatus??({1001:401,1002:403,1003:404,1005:409} as Record<number,number>)[value?.code??value?.error?.code??0]??0
}
function fixedDisclosureMatches(intent:RoadmapGenerationIntent,ctx:RoadmapGenerationContext):boolean {
 const expected=ctx.expectedContent,prefix='UNTRUSTED_LEARNING_PLAN_DATA_JSON\n'
 if(!expected||(expected.generation_seed!==undefined&&!validRoadmapSeed(expected.generation_seed))||intent.messages.length!==2||intent.messages[0]?.role!=='system'||intent.messages[1]?.role!=='user'||!intent.messages[1].content.startsWith(prefix))return false
 try {
  const value:unknown=JSON.parse(intent.messages[1].content.slice(prefix.length))
  if(!roadmapRecord(value)||!roadmapRecord(value.snapshot)||!sameSelection(value.adjustment_task_ids,ctx.adjustmentTaskIds))return false
  const snapshot=value.snapshot
  if(!Array.isArray(snapshot.tasks)||snapshot.id!==ctx.roadmapId||snapshot.revision!==ctx.revision)return false
  const shown={confirmed_goal:snapshot.confirmed_goal,timezone:snapshot.timezone,window_start:snapshot.window_start,daily_capacity_minutes:snapshot.daily_capacity_minutes,tasks:snapshot.tasks,...('generation_seed' in snapshot?{generation_seed:snapshot.generation_seed}:{})}
  return JSON.stringify(shown)===JSON.stringify(roadmapContent(expected))
 }catch{return false}
}

function roadmapRecord(value:unknown):value is Record<string,unknown>{return !!value&&typeof value==='object'&&!Array.isArray(value)}

function sameSelection(a:unknown,b:string[]|undefined):boolean {
 if(a===undefined||b===undefined)return a===b
 return Array.isArray(a)&&Array.isArray(b)&&a.length===b.length&&a.every((id,index)=>typeof id==='string'&&id===b[index])
}
