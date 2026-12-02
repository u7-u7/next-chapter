import type {MemoryView,MemorySummary,MemoryRevision,MemoryDeletion,MemoryMutation,MemoryPage,MemoryResult,MemoryContent,MemoryUsagePolicy,MemoryUsagePurpose} from '../../types/careerMemory'
import {memoryUsagePurposeLabels} from '../../types/careerMemory'
import {requireSuccess} from './state'
export const memoryCodepoints=(value:string)=>Array.from(value).length
export function validMemoryContent(value:MemoryContent){return ['profile','preference','fact','task'].includes(value.kind)&&value.content.trim().length>0&&memoryCodepoints(value.content)<=300}
export function memoryStatus(error:unknown){const e=error as {status?:number;$httpStatus?:number;response?:{status?:number}};return e?.response?.status??e?.status??e?.$httpStatus??0}
export function memoryError(error:unknown){const status=memoryStatus(error);return [401,403,404].includes(status)?'访问已失效或记录不可访问，私人缓存已清除。':status===409?'修订、状态、幂等或容量冲突。请只读核对；不自动变更修订或清除历史。':status===400||status===422?'内容或来源不符合规则。不会自动删改你的文字；请核对长度、字段和来源。':'结果尚未确认。请保留原请求并显式核对，不自动重发或创建新键。'}
export function verifiedMemoryDeletion(value:unknown):value is MemoryDeletion {const v=value as MemoryDeletion|null;return !!v&&v.deleted===true&&v.database_state==='db_absence_verified'&&v.index_state==='not_indexed'&&((v.external_publication==='never_published'&&v.cache_state==='not_used')||(v.external_publication==='not_recalled'&&v.cache_state==='not_verified'))}
export interface MemoryState {rows:MemorySummary[];total:number;offset:number;current:MemoryView|null;historical:boolean;history:MemoryRevision[];historyTotal:number;historyOffset:number;fresh:MemoryView|null;loading:boolean;busy:boolean;locked:boolean;error:string;message:string;pending:MemoryMutation|null;unknown:boolean;conflict:boolean;deletion:MemoryDeletion|null;receiptHint:{id:string;key:string;operation:string}|null}
export function memoryState():MemoryState{return {rows:[],total:0,offset:0,current:null,historical:false,history:[],historyTotal:0,historyOffset:0,fresh:null,loading:false,busy:false,locked:false,error:'',message:'',pending:null,unknown:false,conflict:false,deletion:null,receiptHint:null}}
interface Client {list(offset:number,signal?:AbortSignal):Promise<MemoryResult<MemoryPage<MemorySummary>>>;get(id:string,revision?:number,signal?:AbortSignal):Promise<MemoryResult<MemoryView>>;revisions(id:string,offset:number,signal?:AbortSignal):Promise<MemoryResult<MemoryPage<MemoryRevision>>>;mutate(request:MemoryMutation):Promise<MemoryResult<MemoryView|MemoryDeletion>>}
export function memoryController(s:MemoryState,client:Client,current:()=>boolean,onPrivateGone:()=>void=()=>{}){
 let epoch=0,listVersion=0,detailVersion=0,historyVersion=0;const reads=new Set<AbortController>()
 function token(){const version=epoch,c=new AbortController();reads.add(c);return {signal:c.signal,valid:()=>version===epoch&&!c.signal.aborted&&current(),done:()=>reads.delete(c)}}
 function cancel(){epoch++;for(const c of reads)c.abort();reads.clear();s.loading=false;s.busy=false}
 function purge(){s.rows=[];s.total=0;s.current=null;s.history=[];s.historyTotal=0;s.fresh=null;s.message=''}
 function clear(){cancel();Object.assign(s,memoryState())}
 function fail(e:unknown){s.error=memoryError(e);if([401,403,404].includes(memoryStatus(e))){cancel();purge();if(s.pending)s.receiptHint={id:s.pending.id,key:String(s.pending.body.idempotency_key??''),operation:s.pending.action||s.pending.method};s.pending=null;s.unknown=false;s.locked=true;onPrivateGone()}}
 async function list(offset=0,recover=false){if(!current()||s.busy||s.locked&&!recover)return;const t=token(),n=++listVersion;s.loading=true;try{const r=requireSuccess(await client.list(offset,t.signal)).data;if(t.valid()&&n===listVersion){s.rows=r.items;s.total=r.total;s.offset=r.offset;if(recover)s.locked=false}}catch(e){if(t.valid()&&n===listVersion)fail(e)}finally{if(t.valid()&&n===listVersion)s.loading=false;t.done()}}
 async function select(id:string,revision?:number){if(!current()||s.busy||s.pending||s.locked)return;const t=token(),n=++detailVersion;s.current=null;s.history=[];s.historyTotal=0;s.fresh=null;s.deletion=null;s.loading=true;try{const r=requireSuccess(await client.get(id,revision,t.signal));if(t.valid()&&n===detailVersion){s.current=r.data;s.historical=revision!==undefined;s.conflict=false}}catch(e){if(t.valid()&&n===detailVersion)fail(e)}finally{if(t.valid()&&n===detailVersion)s.loading=false;t.done()}}
 async function history(offset=0){if(!s.current||!current()||s.locked)return;const id=s.current.id,t=token(),n=++historyVersion;try{const r=requireSuccess(await client.revisions(id,offset,t.signal)).data;if(t.valid()&&n===historyVersion&&s.current?.id===id){s.history=r.items;s.historyTotal=r.total;s.historyOffset=r.offset}}catch(e){if(t.valid())fail(e)}finally{t.done()}}
 async function latestConflict(){if(!s.current||!s.conflict||s.busy||s.locked||!current())return;const id=s.current.id,t=token();try{const r=requireSuccess(await client.get(id,undefined,t.signal));if(t.valid()&&s.current?.id===id)s.fresh=r.data}catch(e){if(t.valid())fail(e)}finally{t.done()}}
 async function write(request?:MemoryMutation){if(!current()||s.busy||s.locked)return;if(s.receiptHint){s.error='旧操作结果仍未知。先只读核对并作出明确决定，不自动创建新请求。';return}if(request&&s.pending)return;if(request&&request.id&&s.historical){s.error='这是历史快照或原请求回执，请显式读取最新版本。';return}if(request)s.pending=JSON.parse(JSON.stringify(request)) as MemoryMutation;if(!s.pending)return;const frozen=JSON.parse(JSON.stringify(s.pending)) as MemoryMutation,version=epoch;s.busy=true;s.error='';s.conflict=false;s.deletion=null
  try{const r=requireSuccess(await client.mutate(frozen));if(version!==epoch||!current())return;if(frozen.method==='delete'||frozen.action==='/reject'){if(!verifiedMemoryDeletion(r.data))throw new Error('Deletion result not verified');cancel();purge();onPrivateGone();s.deletion=r.data;s.pending=null;s.unknown=false;s.message='服务器确认当前记录、修订和来源关联在数据库中不存在。未建立索引、未向外部发布、未使用该模块缓存；这不是索引清除证明。'}else{if(!('id' in r.data)||!['pending','confirmed'].includes(r.data.status))throw new Error('Invalid memory receipt');s.current=r.data;s.historical=true;s.history=[];s.fresh=null;s.pending=null;s.unknown=false;s.message='已收到原请求修订回执。请显式读取最新版本后再操作；旧回执不代表当前确认状态。'}}catch(e){if(version===epoch&&current()){const status=memoryStatus(e);s.unknown=![400,401,403,404,409,422].includes(status);s.conflict=status===409;if(!s.unknown&&![401,403,404].includes(status))s.pending=null;fail(e)}}finally{if(version===epoch)s.busy=false}
 }
 return {clear,list,select,history,latestConflict,write,privateLost:()=>fail({status:403}),acceptFresh:()=>{if(s.conflict&&s.fresh){s.current=s.fresh;s.fresh=null;s.historical=false;s.conflict=false}},acknowledgeLostReceipt:()=>{if(!s.locked&&!s.busy)s.receiptHint=null}}
}

export function memoryContextLabel(value:string){return value==='explicit_interview_context'?'存在明确面试上下文关联（意向 / 运行 / 已发布依赖），不等于已发送；请核对逐次披露与运行记录。':value==='not_connected'?'当前服务端未记录面试上下文关联；这不是外部未发送的证明。':'上下文使用状态待核对，不推断是否已发送。'}
export function memoryExternalDeletionLabel(value:string){return value==='not_recalled'?'远端发送未撤回；不能据本地删除推断从未发送。':value==='never_published'?'旧回执报告此模块当时未发布；不推断其他发送路径。':'外部状态未验证。'}
export function memoryCacheDeletionLabel(value:string){return value==='not_verified'?'缓存清理未验证，不声称已清除。':value==='not_used'?'旧回执报告此模块当时未使用缓存。':'缓存状态待核对。'}

export function memoryDeliveryLabel(value:string){return value==='delivery_may_have_occurred'?'服务端记录发送已消费，外部可能已执行；不证明成功，也无法撤回。':value==='never_published'?'当前服务端未标记已消费发送；不将本字段当作远端从未收到的全局证明。':'发送状态未知，请核对运行历史。'}

export interface MemoryUsageDraft {enabled:boolean;purposes:MemoryUsagePurpose[];until:string}
export function memoryUsageDraft():MemoryUsageDraft{return {enabled:false,purposes:[],until:''}}
export function validMemoryUsagePolicy(value:unknown):value is MemoryUsagePolicy {
 if(!value||typeof value!=='object'||Array.isArray(value))return false
 const v=value as Partial<MemoryUsagePolicy>
 if(Object.keys(v).length!==2||!Array.isArray(v.purposes)||v.purposes.length<1||v.purposes.length>3||new Set(v.purposes).size!==v.purposes.length||v.purposes.some(p=>!Object.hasOwn(memoryUsagePurposeLabels,p))||typeof v.use_until!=='string'||!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(v.use_until))return false
 const time=Date.parse(v.use_until)
 return v.use_until.slice(0,4)!=='0000'&&Number.isFinite(time)&&new Date(time).toISOString().slice(0,19)===v.use_until.slice(0,19)
}
export function memoryUsageAllowed(memory:Pick<MemorySummary,'status'|'usage_policy'>,purpose:MemoryUsagePurpose,now=Date.now()):boolean{return memory.status==='confirmed'&&validMemoryUsagePolicy(memory.usage_policy)&&memory.usage_policy.purposes.includes(purpose)&&Date.parse(memory.usage_policy.use_until)>now}
export function memoryUsageLabel(policy:MemoryUsagePolicy|undefined,now=Date.now()):string {
 if(policy===undefined)return '仅私有保存，不允许上下文使用。旧确认不会自动取得用途许可。'
 if(!validMemoryUsagePolicy(policy))return '用途许可无法核对，不允许上下文使用。'
 return `用途：${policy.purposes.map(p=>memoryUsagePurposeLabels[p]).join('、')}；有效至 ${policy.use_until}${Date.parse(policy.use_until)<=now?'（已到期，不允许继续上下文使用）':''}。`
}
export function setMemoryUsageEnabled(draft:MemoryUsageDraft,enabled:boolean,now=Date.now()){
 Object.assign(draft,memoryUsageDraft());if(!enabled)return
 draft.enabled=true;const value=new Date(now+24*3600000);draft.until=new Date(value.getTime()-value.getTimezoneOffset()*60000).toISOString().slice(0,16)
}
export function memoryUsagePolicyFromDraft(draft:MemoryUsageDraft,now=Date.now()):MemoryUsagePolicy|undefined|null {
 if(!draft.enabled)return undefined
 if(!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?$/.test(draft.until))return null
 const date=new Date(draft.until),time=date.getTime();if(!Number.isFinite(time)||time<=now||time>now+720*3600000)return null
 const local=new Date(time-date.getTimezoneOffset()*60000).toISOString().slice(0,draft.until.length);if(local!==draft.until)return null
 const policy={purposes:[...draft.purposes],use_until:date.toISOString()};return validMemoryUsagePolicy(policy)?policy:null
}
export function memoryConfirmBody(revision:number,draft:MemoryUsageDraft,now=Date.now()) {
 const policy=memoryUsagePolicyFromDraft(draft,now);if(!Number.isSafeInteger(revision)||revision<1||revision>100||policy===null)return null
 return {expected_revision:revision,explicit_confirm:true,...(policy?{usage_policy:policy}:{})}
}
