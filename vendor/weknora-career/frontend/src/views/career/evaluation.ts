import type {EvaluationDataset,EvaluationSummary,EvaluationRevision,EvaluationObservation,EvaluationObservationSummary,EvaluationPage,EvaluationResult,EvaluationMutation,EvaluationWriteResult,EvaluationContent,EvaluationEvidenceInput,EvaluationObservationContent,EvaluationRatio} from '../../types/careerEvaluation'
import {requireSuccess,jsonSnapshot,mergeRevisionValue} from './state'
export function evaluationStatus(e:unknown){const v=e as {status?:number;$httpStatus?:number;response?:{status?:number}};return v?.response?.status??v?.status??v?.$httpStatus??0}
export function evaluationError(e:unknown){const s=evaluationStatus(e);return [401,403,404].includes(s)?'私有数据或来源已不可访问，缓存已清除。':s===409?'修订、证据身份或幂等冲突；请核对最新版本，不会自动迁移观测。':s===400||s===422?'字段、完整案例集合、码点范围或容量不符合规则；不自动截断、补齐或删掉结果。':'请求结果未确认，请保留原请求并显式核对；不会自动重新导入。'}
export const codepoints=(value:string)=>Array.from(value).length
export function exactSpan(text:string,start:number,end:number){return Number.isInteger(start)&&Number.isInteger(end)&&start>=0&&end>start&&end<=codepoints(text)?Array.from(text).slice(start,end).join(''):null}
export function evidenceInput(e:EvaluationEvidenceInput):EvaluationEvidenceInput{
 if(e.source_kind==='memory')return{id:e.id,source_kind:'memory',memory_ref:{memory_id:e.memory_ref.memory_id,revision:e.memory_ref.revision}}
 if(e.source_kind!==undefined&&e.source_kind!=='document')throw Error('Unsupported evaluation source family')
 return{id:e.id,...(e.source_kind==='document'?{source_kind:'document' as const}:{}),document_kind:e.document_kind,document_id:e.document_id,version_id:e.version_id,...(e.extraction_run_id?{extraction_run_id:e.extraction_run_id}:{}),start:e.start,end:e.end}
}
export function evaluationEvidenceLabel(e:EvaluationEvidenceInput):string{return e.source_kind==='memory'?`成长记忆 ${e.memory_ref.memory_id} / 修订 ${e.memory_ref.revision}（整条用户确认表述）`:`${e.document_kind} / ${e.document_id} / ${e.version_id} · 码点 [${e.start},${e.end})`}
export function datasetContent(d:EvaluationDataset):EvaluationContent{return {title:d.title,evidence:d.evidence.map(evidenceInput),cases:jsonSnapshot(d.cases)}}
function reconcileRows<T extends {id: string}>(base: T[], draft: T[], latest: T[], label: string, conflicts: string[]) {
 const ids = (rows: T[]) => rows.map(row => row.id)
 const order = mergeRevisionValue(ids(base), ids(draft), ids(latest))
 if (!order) {
  conflicts.push(`双方都增删或调整了${label}顺序。`)
  return null
 }
 const map = (rows: T[]) => new Map(rows.map(row => [row.id, row]))
 const original = map(base), local = map(draft), fresh = map(latest)
 const values = new Map<string, T>()
 for (const id of new Set([...original.keys(), ...local.keys(), ...fresh.keys()])) {
  const value = mergeRevisionValue(original.get(id), local.get(id), fresh.get(id))
  if (!value) conflicts.push(`${label} ${id} 有重叠修改，或一边删除、另一边修改。`)
  else if (value.value) values.set(id, value.value)
 }
 const rows = order.value.flatMap(id => values.get(id) ?? [])
 if (rows.length !== order.value.length || values.size !== order.value.length) return null
 return rows
}

export function rebaseEvaluationDraft(base: EvaluationDataset, draft: EvaluationContent, latest: EvaluationDataset): {content: EvaluationContent | null; conflicts: string[]} {
 if (base.id !== latest.id || latest.revision <= base.revision) {
  return { content: null, conflicts: ['没有同一数据集的更新修订。'] }
 }
 const original = datasetContent(base)
 const fresh = datasetContent(latest)
 const conflicts: string[] = []
 const title = mergeRevisionValue(original.title, draft.title, fresh.title)
 if (!title) conflicts.push('双方都修改了数据集名称。')
 const evidence = reconcileRows(original.evidence, draft.evidence.map(evidenceInput), fresh.evidence, '证据', conflicts)
 // A case and its human judgment form one unit. Do not splice labels from
 // one version of a question into a different version.
 const cases = reconcileRows(original.cases, draft.cases, fresh.cases, '案例', conflicts)
 if (!evidence || !cases) {
  if (!conflicts.length) conflicts.push('双方的目录或案例结构不一致。')
  return { content: null, conflicts }
 }
 const available = new Set(evidence.map(row => row.id))
 for (const row of cases) {
  if (row.relevant_evidence_ids.some(id => !available.has(id))) {
   conflicts.push(`案例 ${row.id} 的人工标注引用了将被移除的证据。`)
  }
 }
 if (!title || conflicts.length) return { content: null, conflicts }
 return { content: jsonSnapshot({ title: title.value, evidence, cases }), conflicts }
}
export function emptyObservation(d:EvaluationDataset):EvaluationObservationContent{return {dataset_revision:d.revision,k:3,provider_label:'',cases:d.cases.map(c=>({case_id:c.id,state:'not_observed',reason:'not_attempted',retrieved_evidence_ids:[],answer:'',citations:[],reported_latency_ms:null}))}}
export function ratioText(r:EvaluationRatio|null){return r===null?'不适用 / 未计算':`${r.numerator}/${r.denominator}（${(r.value*100).toFixed(2)}%）`}
export function metricText(v:number|null){return v===null?'不适用 / 未计算':`${(v*100).toFixed(2)}%`}
export function comparable(a:EvaluationObservation,b:EvaluationObservation){
 if(a.dataset_id!==b.dataset_id||a.dataset_revision!==b.dataset_revision||a.k!==b.k||a.report.algorithm_version!==b.report.algorithm_version||a.origin!==b.origin)return false
 if(!a.retrieval&&!b.retrieval)return true
 if(!a.retrieval||!b.retrieval||a.retrieval.run_id!==b.retrieval.run_id||a.retrieval.payload_digest!==b.retrieval.payload_digest||a.retrieval.arm===b.retrieval.arm)return false
 const generated=(o:EvaluationObservation)=>o.cases.flatMap(c=>c.generated_answer?
  [[c.case_id,c.generated_answer.pair_id,c.generated_answer.model_id]]:[])
 const left=generated(a),right=generated(b)
 const hasManualAnswers=(o:EvaluationObservation)=>o.cases.some(c=>!c.generated_answer&&
  (c.answer!==''||c.citations.length>0||c.reported_latency_ms!==null))
 if((left.length||right.length)&&(hasManualAnswers(a)||hasManualAnswers(b)))return false
 return left.length===right.length&&left.every(([id,pair,model])=>right.some(x=>x[0]===id&&x[1]===pair&&x[2]===model))
}
export interface EvaluationState {rows:EvaluationSummary[];total:number;offset:number;dataset:EvaluationDataset|null;historical:boolean;history:EvaluationRevision[];historyTotal:number;historyOffset:number;observations:EvaluationObservationSummary[];observationTotal:number;observationOffset:number;observation:EvaluationObservation|null;comparison:EvaluationObservation|null;fresh:EvaluationDataset|null;busy:boolean;loading:boolean;locked:boolean;error:string;message:string;pending:EvaluationMutation|null;unknown:boolean;conflict:boolean;receiptHint:{id:string;key:string;operation:string}|null}
export function evaluationState():EvaluationState{return {rows:[],total:0,offset:0,dataset:null,historical:false,history:[],historyTotal:0,historyOffset:0,observations:[],observationTotal:0,observationOffset:0,observation:null,comparison:null,fresh:null,busy:false,loading:false,locked:false,error:'',message:'',pending:null,unknown:false,conflict:false,receiptHint:null}}
interface Client {list(offset:number,signal?:AbortSignal):Promise<EvaluationResult<EvaluationPage<EvaluationSummary>>>;get(id:string,revision?:number,signal?:AbortSignal):Promise<EvaluationResult<EvaluationDataset>>;revisions(id:string,offset:number,signal?:AbortSignal):Promise<EvaluationResult<EvaluationPage<EvaluationRevision>>>;observations(id:string,offset:number,signal?:AbortSignal):Promise<EvaluationResult<EvaluationPage<EvaluationObservationSummary>>>;observation(id:string,observationId:string,signal?:AbortSignal):Promise<EvaluationResult<EvaluationObservation>>;mutate(r:EvaluationMutation):Promise<EvaluationWriteResult>}
export function evaluationController(s:EvaluationState,client:Client,current:()=>boolean,onPrivateGone:()=>void=()=>{}){
 let epoch=0;const versions={list:0,detail:0,history:0,observations:0,observation:0,fresh:0},reads=new Set<AbortController>()
 function token(){const e=epoch,c=new AbortController();reads.add(c);return {signal:c.signal,valid:()=>e===epoch&&!c.signal.aborted&&current(),done:()=>reads.delete(c)}}
 function cancel(){epoch++;for(const r of reads)r.abort();reads.clear();s.loading=false;s.busy=false}
 function purge(){s.rows=[];s.total=0;s.dataset=null;s.history=[];s.historyTotal=0;s.observations=[];s.observationTotal=0;s.observation=null;s.comparison=null;s.fresh=null;s.message=''}
 function clear(){cancel();Object.assign(s,evaluationState())}
 function fail(e:unknown){s.error=evaluationError(e);if([401,403,404].includes(evaluationStatus(e))){cancel();purge();if(s.pending)s.receiptHint={id:s.pending.id,key:String(s.pending.body.idempotency_key??''),operation:s.pending.method+s.pending.action};s.pending=null;s.unknown=false;s.locked=true;onPrivateGone()}}
 async function list(offset=0,recover=false){if(!current()||s.busy||s.locked&&!recover)return;const t=token(),v=++versions.list;s.loading=true;s.error='';try{const r=requireSuccess(await client.list(offset,t.signal)).data;if(t.valid()&&v===versions.list){s.error='';s.rows=r.items;s.total=r.total;s.offset=r.offset;if(recover)s.locked=false}}catch(e){if(t.valid()&&v===versions.list)fail(e)}finally{if(t.valid()&&v===versions.list)s.loading=false;t.done()}}
 async function select(id:string,revision?:number){if(!current()||s.busy||s.pending||s.locked)return;cancel();const t=token(),v=++versions.detail;s.dataset=null;s.observation=null;s.comparison=null;s.observations=[];s.observationTotal=0;s.history=[];s.historyTotal=0;s.fresh=null;s.loading=true;try{const r=requireSuccess(await client.get(id,revision,t.signal));if(t.valid()&&v===versions.detail){s.dataset=jsonSnapshot(r.data);s.historical=revision!==undefined;s.conflict=false;s.error=''}}catch(e){if(t.valid()&&v===versions.detail)fail(e)}finally{if(t.valid()&&v===versions.detail)s.loading=false;t.done()}}
 async function history(offset=0){if(!s.dataset||!current()||s.locked)return;const id=s.dataset.id,t=token(),v=++versions.history;try{const r=requireSuccess(await client.revisions(id,offset,t.signal)).data;if(t.valid()&&v===versions.history&&s.dataset?.id===id){s.history=r.items;s.historyTotal=r.total;s.historyOffset=r.offset}}catch(e){if(t.valid())fail(e)}finally{t.done()}}
 async function observations(offset=0){if(!s.dataset||!current()||s.locked)return;const id=s.dataset.id,t=token(),v=++versions.observations;try{const r=requireSuccess(await client.observations(id,offset,t.signal)).data;if(t.valid()&&v===versions.observations&&s.dataset?.id===id){s.observations=r.items;s.observationTotal=r.total;s.observationOffset=r.offset}}catch(e){if(t.valid())fail(e)}finally{t.done()}}
 async function observation(id:string,compare=false){if(!s.dataset||!current()||s.locked||s.busy||s.pending)return;const datasetId=s.dataset.id,t=token(),v=++versions.observation;try{const r=requireSuccess(await client.observation(datasetId,id,t.signal)).data;if(t.valid()&&v===versions.observation&&s.dataset?.id===datasetId){if(r.dataset_id!==datasetId||r.id!==id)throw new Error('Observation binding mismatch');if(compare){if(!s.observation||!comparable(s.observation,r)){s.error='请选相同数据集修订、K 和观测来源。已保存模型回答还须使用相同案例与配对。其余案例可保留检索排名。';return}s.comparison=jsonSnapshot(r)}else{s.observation=jsonSnapshot(r);s.comparison=null}}}catch(e){if(t.valid())fail(e)}finally{t.done()}}
 async function latestConflict(){
  if(!s.dataset||!s.conflict||s.busy||s.locked||!current())return
  const {id,revision}=s.dataset,t=token(),v=++versions.fresh
  const isCurrent=()=>t.valid()&&v===versions.fresh&&s.conflict&&s.dataset?.id===id&&s.dataset.revision===revision
  s.fresh=null
  try{const r=requireSuccess(await client.get(id,undefined,t.signal));if(isCurrent())s.fresh=jsonSnapshot(r.data)}
  catch(e){if(isCurrent())fail(e)}
  finally{t.done()}
 }
 async function write(request?:EvaluationMutation){if(!current()||s.busy||s.locked)return;if(s.receiptHint){s.error='旧请求结果未核对，不能自动换键重新导入。';return}if(request&&s.pending)return;if(request&&request.id&&request.action===''&&s.historical){s.error='历史数据集或回执只读，请显式读取最新版本后再修改。';return}if(request)s.pending=jsonSnapshot(request);if(!s.pending)return;cancel();const r=jsonSnapshot(s.pending),e=epoch;s.busy=true;s.error='';s.conflict=false;try{const result=requireSuccess(await client.mutate(r));if(e!==epoch||!current())return;if(r.method==='delete'){cancel();purge();onPrivateGone();s.message='服务器已确认删除目标及其规定关联数据；不等于清除备份、WAL 或已下载副本。'}else if(r.action==='/observations'){if(!result.data||!('dataset_id' in result.data)||result.data.dataset_id!==r.id||result.data.dataset_revision!==r.body.dataset_revision)throw new Error('Invalid observation receipt');const ref=r.body.retrieval_ref as {run_id:string;arm:string}|undefined
if(ref?result.data.retrieval?.run_id!==ref.run_id||result.data.retrieval.arm!==ref.arm:!!result.data.retrieval)throw new Error('Invalid retrieval receipt')
const submitted=r.body.cases as EvaluationObservationContent['cases']|undefined
const saved=result.data
if(submitted?.some(row=>row.generated_review?.answer_id!==saved.cases.find(c=>c.case_id===row.case_id)?.generated_answer?.answer_id))throw new Error('Invalid saved answer receipt')
s.observation=jsonSnapshot(result.data);s.comparison=null;s.message='已保存人工观测与服务器计算报告，未执行检索或模型。回执可能来自原始导入，请按固定修订查看。'}else{if(!result.data||!('evidence' in result.data)||r.method==='put'&&result.data.id!==r.id)throw new Error('Invalid dataset receipt');s.dataset=jsonSnapshot(result.data);s.historical=true;s.observation=null;s.comparison=null;s.history=[];s.message='已保存数据集修订回执。读取最新版本后才能继续编辑；回执不是当前最新状态的证明。'}s.pending=null;s.unknown=false}catch(err){if(e===epoch&&current()){const status=evaluationStatus(err);s.unknown=![400,401,403,404,409,422].includes(status);s.conflict=status===409;if(!s.unknown&&![401,403,404].includes(status))s.pending=null;fail(err)}}finally{if(e===epoch)s.busy=false}}
 function acceptFresh(){
  if(!current()||s.locked||s.busy||!s.conflict||!s.fresh||!s.dataset||
     s.fresh.id!==s.dataset.id||s.fresh.revision<=s.dataset.revision)return false
  cancel()
  s.dataset=s.fresh;s.fresh=null;s.historical=false;s.conflict=false;s.error=''
  s.history=[];s.historyTotal=0;s.historyOffset=0
  s.observations=[];s.observationTotal=0;s.observationOffset=0;s.observation=null;s.comparison=null
  return true
 }
 return {clear,list,select,history,observations,observation,latestConflict,write,privateLost:()=>fail({status:403}),acceptFresh,acknowledgeLostReceipt:()=>{if(!s.locked&&!s.busy)s.receiptHint=null}}
}
