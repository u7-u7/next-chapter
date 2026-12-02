import type { RoadmapContent, RoadmapMutation, RoadmapPreview, RoadmapView, RoadmapSummary, RoadmapRevision, RoadmapPage, RoadmapReceipt, RoadmapGenerationSeed, RoadmapSource } from '../../types/careerRoadmap'
import { mergeRevisionValue, requireSuccess } from './state'
export const copy=<T>(value:T):T=>JSON.parse(JSON.stringify(value)) as T
export function roadmapContent(view:RoadmapContent):RoadmapContent {return copy({confirmed_goal:view.confirmed_goal,timezone:view.timezone,window_start:view.window_start,daily_capacity_minutes:view.daily_capacity_minutes,tasks:view.tasks,...(view.generation_seed!==undefined?{generation_seed:view.generation_seed}:{})})}
export function emptyRoadmap():RoadmapContent {return {confirmed_goal:{title:'',target_role:'',skills:[],user_confirmed:false},timezone:'Asia/Shanghai',window_start:'',daily_capacity_minutes:60,tasks:[]}}
export function emptyInitialRoadmap():RoadmapContent{return {...emptyRoadmap(),generation_seed:{source_refs:[],resources:[]}}}
export function completedTask(view:RoadmapView|null,id:string) {return !!view?.task_progress.some(p=>p.task_id===id&&p.completed_checkin_id!==null)}
export function safeResource(url:string):string|null {try {const u=new URL(url);return u.protocol==='https:'&&!u.username&&!u.password&&!/[\u0000-\u0020]/u.test(url)?url:null}catch{return null}}
export function civilDays(start:string):string[] {if(!/^\d{4}-\d{2}-\d{2}$/.test(start))return [];const d=new Date(`${start}T00:00:00Z`);if(!Number.isFinite(d.getTime())||d.toISOString().slice(0,10)!==start)return [];return Array.from({length:30},(_,i)=>new Date(d.getTime()+i*86400000).toISOString().slice(0,10))}
export function roadmapStatus(error:unknown):number {const e=error as {response?:{status?:number};status?:number;$httpStatus?:number};return e?.response?.status??e?.status??e?.$httpStatus??0}
export function roadmapError(error:unknown):string {const status=roadmapStatus(error);return [401,403,404].includes(status)?'访问已失效，私人记录已清除。请显式重新核对访问。':status===409?'修订或幂等冲突：请读取最新记录，核对后重新编辑；不会自动重放或转移打卡。':status===422||status===400?'日期、依赖、容量或字段不符合规则。请核对任务；未自动删除或缩短任务。':'请求结果未确认。若是写入，请保留原请求并核对，勿新建重复记录。'}
export interface RoadmapState {rows:RoadmapSummary[];total:number;offset:number;current:RoadmapView|null;historical:boolean;history:RoadmapRevision[];historyTotal:number;historyOffset:number;preview:RoadmapPreview|null;busy:boolean;loading:boolean;locked:boolean;error:string;message:string;pending:RoadmapMutation|null;unknown:boolean;conflict:boolean;receiptHint:{id:string;key:string;operation:string}|null;fresh:RoadmapView|null}
export function roadmapState():RoadmapState {return {rows:[],total:0,offset:0,current:null,historical:false,history:[],historyTotal:0,historyOffset:0,preview:null,busy:false,loading:false,locked:false,error:'',message:'',pending:null,unknown:false,conflict:false,receiptHint:null,fresh:null}}
interface Client {list(offset:number,signal?:AbortSignal):Promise<RoadmapPage<RoadmapSummary>>;get(id:string,revision?:number,signal?:AbortSignal):Promise<{success:boolean;data:RoadmapView}>;revisions(id:string,offset:number,signal?:AbortSignal):Promise<RoadmapPage<RoadmapRevision>>;preview(id:string,body:{expected_revision:number;window_start:string;daily_capacity_minutes:number},signal?:AbortSignal):Promise<{success:boolean;data:RoadmapPreview}>;mutate(request:RoadmapMutation):Promise<RoadmapReceipt>}
export function roadmapController(s:RoadmapState,client:Client,current:()=>boolean,onPrivateGone:()=>void=()=>{}) {
 let epoch=0;let reads=new Set<AbortController>();let selection=0;let previewVersion=0;let listVersion=0;let historyVersion=0
 let conflictReadVersion=0
 function token(){const version=epoch;const abort=new AbortController();reads.add(abort);return {signal:abort.signal,valid:()=>version===epoch&&!abort.signal.aborted&&current(),done:()=>reads.delete(abort)}}
 function cancel(){epoch++;selection++;for(const r of reads)r.abort();reads.clear();s.loading=false;s.busy=false}
 function clear(){cancel();Object.assign(s,roadmapState())}
 function fail(e:unknown){s.error=roadmapError(e);if([401,403,404].includes(roadmapStatus(e))){cancel();s.rows=[];s.total=0;s.current=null;s.fresh=null;s.history=[];s.historyTotal=0;s.preview=null;s.locked=true;if(s.pending){s.receiptHint={id:s.pending.id,key:String(s.pending.body.idempotency_key??''),operation:s.pending.action||s.pending.method};s.pending=null;s.unknown=false}onPrivateGone()}}
 async function list(offset=0,recover=false){if(!current()||s.busy||s.locked&&!recover)return;const t=token(),n=++listVersion;s.loading=true;try{const r=requireSuccess(await client.list(offset,t.signal));if(t.valid()&&n===listVersion){s.rows=r.data;s.total=r.total;s.offset=offset;if(recover)s.locked=false}}catch(e){if(t.valid())fail(e)}finally{if(t.valid())s.loading=false;t.done()}}
 async function select(id:string,revision?:number){if(!current()||s.busy||s.locked||s.unknown)return;const n=++selection,t=token();s.current=null;s.preview=null;s.history=[];s.loading=true;s.conflict=false;s.fresh=null;s.error='';try{const r=requireSuccess(await client.get(id,revision,t.signal));if(t.valid()&&n===selection){s.current=r.data;s.historical=revision!==undefined}}catch(e){if(t.valid()&&n===selection)fail(e)}finally{if(t.valid()&&n===selection)s.loading=false;t.done()}}
 async function history(offset=0){if(!s.current||s.locked||!current())return;const id=s.current.id,t=token(),n=++historyVersion;try{const r=requireSuccess(await client.revisions(id,offset,t.signal));if(t.valid()&&n===historyVersion&&s.current?.id===id){s.history=r.data;s.historyTotal=r.total;s.historyOffset=offset}}catch(e){if(t.valid())fail(e)}finally{t.done()}}
 async function preview(start:string,capacity:number){if(!s.current||!s.current.tasks.length||s.historical||s.busy||s.unknown||s.locked||!current())return;const v=s.current,t=token(),pv=++previewVersion;s.preview=null;s.loading=true;try{const r=requireSuccess(await client.preview(v.id,{expected_revision:v.revision,window_start:start,daily_capacity_minutes:capacity},t.signal));if(t.valid()&&pv===previewVersion&&s.current?.id===v.id&&s.current.revision===v.revision)s.preview=r.data}catch(e){if(t.valid())fail(e)}finally{if(t.valid())s.loading=false;t.done()}}
 async function write(request?:RoadmapMutation){if(!current()||s.busy||s.locked)return;if(s.receiptHint){s.error='旧请求结果尚未核对。仅保留标识不能证明旧操作未执行，请先明确核对决定。';return;}if(request&&s.pending)return;if(request&&s.current&&!s.current.tasks.length&&(request.action==='/checkins'||request.action==='/reschedules'||request.action.startsWith('/checkins/')))return;if(request&&request.id&&s.historical){s.error='这是请求回执或历史快照，请显式读取最新版本后再操作。';return;}if(request)s.pending=copy(request);if(!s.pending)return;const frozen=copy(s.pending),version=epoch;s.busy=true;s.error='';s.conflict=false;s.fresh=null;conflictReadVersion++;try{const r=requireSuccess(await client.mutate(frozen));if(version!==epoch||!current())return;s.current=r.data;s.historical=true;s.preview=null;s.pending=null;s.unknown=false;s.message='已保存原请求返回的修订；同 key 恢复可能是历史结果，请显式读取最新版本再开始下一操作。学习记录为用户自报。';s.history=[]}catch(e){if(version===epoch&&current()){const code=roadmapStatus(e);s.unknown=![400,401,403,404,409,422].includes(code);s.conflict=code===409;if(!s.unknown&&![401,403,404].includes(code))s.pending=null;fail(e)}}finally{if(version===epoch)s.busy=false}}
 async function latestConflict() {
  if (!s.conflict || !s.current || s.busy || s.locked || !current()) return
  const { id, revision } = s.current, selected = selection, readVersion = ++conflictReadVersion, t = token()
  const isCurrent = () => t.valid() && s.conflict && selection === selected && conflictReadVersion === readVersion &&
   s.current?.id === id && s.current.revision === revision
  s.fresh = null
  try {
   const response = requireSuccess(await client.get(id, undefined, t.signal))
   if (isCurrent()) s.fresh = response.data
  } catch (error) {
   if (isCurrent()) fail(error)
  } finally {
   t.done()
  }
 }
 function acceptFresh() {
  if (!s.conflict || !s.fresh || !s.current || !current() || s.locked || s.busy ||
      s.fresh.id !== s.current.id || s.fresh.revision <= s.current.revision) return false
  s.current = s.fresh
  s.fresh = null
  s.conflict = false
  s.preview = null
  s.error = ''
  return true
 }
 return {clear,list,select,history,preview,write,cancel,latestConflict,acknowledgeLostReceipt:()=>{if(!s.locked&&!s.busy)s.receiptHint=null},acceptFresh,dropPreview:()=>{previewVersion++;s.preview=null},privateLost:()=>fail({status:403})}
}

const roadmapID=(value:string)=>typeof value==='string'&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value)&&value!=='00000000-0000-0000-0000-000000000000'
export function roadmapSourceKey(ref:RoadmapSource):string{return ref.kind==='match_requirement'?JSON.stringify([ref.kind,ref.report_id,ref.revision,ref.requirement_id]):JSON.stringify([ref.kind,ref.run_id,ref.dimension_id])}
export function validRoadmapSource(value:unknown):value is RoadmapSource {
 if(!value||typeof value!=='object'||Array.isArray(value))return false
 const r=value as Partial<RoadmapSource>&{report_id?:string;revision?:number;requirement_id?:string;run_id?:string;dimension_id?:string}
 if(r.kind==='match_requirement')return Object.keys(r).length===4&&roadmapID(r.report_id??'')&&Number.isInteger(r.revision)&&!!r.revision&&r.revision>=1&&r.revision<=50&&roadmapID(r.requirement_id??'')
 return r.kind==='interview_review_dimension'&&Object.keys(r).length===3&&roadmapID(r.run_id??'')&&['relevance','reasoning','evidence_specificity','communication'].includes(r.dimension_id??'')
}
function validSeedResource(v:{title:string;url:string}):boolean {
 if(!v||Object.keys(v).length!==2||typeof v.title!=='string'||!v.title.trim()||Array.from(v.title).length>200||typeof v.url!=='string'||new TextEncoder().encode(v.url).length>2048||!safeResource(v.url))return false
 const sensitive=new Set(['token','access_token','api_key','apikey','password','secret','authorization','x-amz-signature','x-amz-credential'])
 return !Array.from(new URL(v.url).searchParams.keys()).some(k=>sensitive.has(k.toLowerCase()))
}
export function validRoadmapSeed(value:unknown):value is RoadmapGenerationSeed {
 if(!value||typeof value!=='object'||Array.isArray(value))return false
 const seed=value as Partial<RoadmapGenerationSeed>
 return Object.keys(seed).length===2&&Array.isArray(seed.source_refs)&&seed.source_refs.length>=1&&seed.source_refs.length<=5&&seed.source_refs.every(validRoadmapSource)&&new Set(seed.source_refs.map(roadmapSourceKey)).size===seed.source_refs.length&&Array.isArray(seed.resources)&&seed.resources.length<=5&&seed.resources.every(validSeedResource)
}
export function sameRoadmapSeed(a:RoadmapGenerationSeed|undefined,b:RoadmapGenerationSeed|undefined):boolean {
 if(a===undefined||b===undefined)return a===b
 if(!validRoadmapSeed(a)||!validRoadmapSeed(b))return false
 return JSON.stringify([a.source_refs.map(roadmapSourceKey),a.resources.map(r=>[r.title,r.url])])===JSON.stringify([b.source_refs.map(roadmapSourceKey),b.resources.map(r=>[r.title,r.url])])
}
export function canSaveRoadmap(draft:RoadmapContent,current:RoadmapView|null):boolean {
 if(!validRoadmapHeader(draft)||!Array.isArray(draft.tasks)||draft.tasks.length>100||(!draft.tasks.length&&!validRoadmapSeed(draft.generation_seed))||draft.generation_seed!==undefined&&!validRoadmapSeed(draft.generation_seed))return false
 if(current&&(!sameRoadmapSeed(current.generation_seed,draft.generation_seed)||current.tasks.length>0&&draft.tasks.length===0))return false
 return true
}

export function rebaseRoadmapDraft(base: RoadmapView, draft: RoadmapContent, latest: RoadmapView): { content: RoadmapContent | null; conflicts: string[] } {
 if (latest.id !== base.id || latest.revision <= base.revision) {
  return { content: null, conflicts: ['没有同一计划的较新修订，请核对最新版本。'] }
 }
 const goal = mergeRevisionValue(base.confirmed_goal, draft.confirmed_goal, latest.confirmed_goal)
 const schedule = (p: RoadmapContent) => ({ timezone: p.timezone, window_start: p.window_start, daily_capacity_minutes: p.daily_capacity_minutes })
 const calendar = mergeRevisionValue(schedule(base), schedule(draft), schedule(latest))
 const ids = (p: RoadmapContent) => p.tasks.map(task => task.id)
 const order = mergeRevisionValue(ids(base), ids(draft), ids(latest))
 const conflicts: string[] = []
 if (!goal) conflicts.push('双方都修改了学习目标。')
 if (!calendar) conflicts.push('双方都修改了日期、时区或每日预算。')
 if (!order) conflicts.push('双方都增删或调整了任务顺序。')
 if (!sameRoadmapSeed(base.generation_seed, draft.generation_seed) || !sameRoadmapSeed(base.generation_seed, latest.generation_seed)) {
  conflicts.push('固定的生成依据不一致。')
 }

 const taskMap = (p: RoadmapContent) => new Map(p.tasks.map(task => [task.id, task]))
 const baseTasks = taskMap(base), draftTasks = taskMap(draft), latestTasks = taskMap(latest)
 const allIds = new Set([...baseTasks.keys(), ...draftTasks.keys(), ...latestTasks.keys()])
 const equalTask = (a: RoadmapContent['tasks'][number] | undefined, b: typeof a) => a && b ? sameTask(a, b) : a === b
 const tasks = new Map<string, RoadmapContent['tasks'][number]>()
 for (const id of allIds) {
  const original = baseTasks.get(id), local = draftTasks.get(id), fresh = latestTasks.get(id)
  const title = fresh?.title || local?.title || original?.title || id
  if (fresh && completedTask(latest, id) && !equalTask(local, original) && !equalTask(local, fresh)) {
   conflicts.push(`「${title}」已打卡完成，保留服务器任务内容。`)
   continue
  }
  const merged = mergeRevisionValue(original, local, fresh, equalTask)
  if (!merged) conflicts.push(`「${title}」在两边都有修改，或一边删除、另一边修改。`)
  else if (merged.value) tasks.set(id, merged.value)
 }
 if (!goal || !calendar || !order || conflicts.length) return { content: null, conflicts }
 const mergedTasks = order.value.flatMap(id => tasks.get(id) ?? [])
 if (mergedTasks.length !== order.value.length || tasks.size !== order.value.length) {
  return { content: null, conflicts: ['两边的任务结构不一致。'] }
 }
 const content = roadmapContent({ ...latest, ...calendar.value, confirmed_goal: goal.value, tasks: mergedTasks })
 if (!canSaveRoadmap(content, latest)) return { content: null, conflicts: ['合并后需要重新核对计划字段。'] }
 return { content, conflicts }
}
// Server validation remains authoritative for the complete DAG and schedule. The
// client additionally refuses replaced goals/seeds and invented reference pools.
export function validRoadmapProposal(base:RoadmapContent,proposal:RoadmapContent):boolean {
 if(!proposal||!Array.isArray(proposal.tasks)||proposal.tasks.length<1||proposal.tasks.length>100||JSON.stringify(proposal.confirmed_goal)!==JSON.stringify(base.confirmed_goal)||proposal.timezone!==base.timezone||proposal.window_start!==base.window_start||proposal.daily_capacity_minutes!==base.daily_capacity_minutes||!sameRoadmapSeed(base.generation_seed,proposal.generation_seed))return false
 const refs=new Set([...base.tasks.flatMap(t=>t.source_refs),...(base.generation_seed?.source_refs??[])].map(roadmapSourceKey)),resources=new Set([...base.tasks.flatMap(t=>t.resources),...(base.generation_seed?.resources??[])].map(r=>JSON.stringify([r.title,r.url])))
 return proposal.tasks.every(t=>!!t&&Array.isArray(t.source_refs)&&t.source_refs.length<=5&&t.source_refs.every(r=>validRoadmapSource(r)&&refs.has(roadmapSourceKey(r)))&&Array.isArray(t.resources)&&t.resources.length<=5&&t.resources.every(r=>!!r&&resources.has(JSON.stringify([r.title,r.url]))))&&(base.generation_seed?.source_refs??[]).every(ref=>proposal.tasks.some(t=>t.source_refs.some(r=>roadmapSourceKey(r)===roadmapSourceKey(ref))))
}

function validRoadmapHeader(value:RoadmapContent):boolean {
 const goal=value.confirmed_goal
 if(!goal||goal.user_confirmed!==true||typeof goal.title!=='string'||!goal.title.trim()||Array.from(goal.title).length>200||typeof goal.target_role!=='string'||Array.from(goal.target_role).length>200||!Array.isArray(goal.skills)||goal.skills.length>30||new Set(goal.skills).size!==goal.skills.length||goal.skills.some(s=>typeof s!=='string'||!s.trim()||Array.from(s).length>200)||!Number.isInteger(value.daily_capacity_minutes)||value.daily_capacity_minutes<1||value.daily_capacity_minutes>720||civilDays(value.window_start).length!==30||value.window_start.startsWith('0000')||typeof value.timezone!=='string'||value.timezone.length>100||value.timezone.includes('..')||(value.timezone!=='UTC'&&!value.timezone.includes('/')))return false
 try{new Intl.DateTimeFormat('en',{timeZone:value.timezone}).format(new Date());return true}catch{return false}
}

// Selection constrains the proposal, not the private context sent to the model.
export function validRoadmapAdjustmentSelection(base:RoadmapContent,ids:string[]|undefined):boolean {
 if(ids===undefined)return true
 return Array.isArray(ids)&&ids.length>0&&ids.length<=100&&new Set(ids).size===ids.length&&ids.every(id=>roadmapID(id)&&base.tasks.some(task=>task.id===id))
}
export function validSelectedRoadmapProposal(base:RoadmapContent,proposal:RoadmapContent,ids:string[]):boolean {
 if(!validRoadmapAdjustmentSelection(base,ids)||!validRoadmapProposal(base,proposal)||proposal.tasks.length!==base.tasks.length)return false
 const selected=new Set(ids)
 return base.tasks.every((task,index)=>{const next=proposal.tasks[index];return !!next&&next.id===task.id&&(selected.has(task.id)||sameTask(task,next))})
}
function sameTask(a:RoadmapContent['tasks'][number],b:RoadmapContent['tasks'][number]):boolean {
 const shape=(t:RoadmapContent['tasks'][number])=>[Object.keys(t).sort(),t.id,t.title,t.description,t.skill_keys,t.estimate_minutes,t.scheduled_date,t.dependency_ids,t.resources.map(r=>[r.title,r.url]),t.source_refs.map(roadmapSourceKey)]
 return JSON.stringify(shape(a))===JSON.stringify(shape(b))
}
