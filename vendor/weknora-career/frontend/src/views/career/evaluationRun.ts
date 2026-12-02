import type {EvaluationDataset,EvaluationMemoryEvidence} from '../../types/careerEvaluation'
import type {ProjectionPurpose,ProjectionView} from '../../types/careerMemoryProjection'
import {usableRecallGrants,validRecallQuery} from '../../components/career/memoryRecall'
import {jsonSnapshot} from './state'
const uuid=(v:string)=>typeof v==='string'&&/^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(v)
const hash=(v:string)=>typeof v==='string'&&/^[0-9a-f]{64}$/.test(v)
/** Local eligibility only; the server re-resolves current source and use grants. */
export function evaluationRunDatasetIssue(d:EvaluationDataset):string{
 if(!uuid(d.id)||!Number.isSafeInteger(d.revision)||d.revision<1||typeof d.source_state?.changed!=='boolean')return '数据集来源状态或修订无效；请读取固定修订并重新核对。'
 if(!Array.isArray(d.evidence)||d.evidence.length<1||d.evidence.length>5||d.evidence.some(e=>e.source_kind!=='memory'))return '本轮实测要求已保存目录全部为 1–5 条完整记忆；不会自动缩减或替换语料。'
 const seen=new Set<string>(),ids=new Set<string>()
 for(const e of d.evidence){if(e.source_kind!=='memory')return '目录含不支持的来源。';const m=e.memory_ref,b=e.memory_basis;if(!uuid(e.id)||ids.has(e.id)||!m||!uuid(m.memory_id)||seen.has(m.memory_id)||!Number.isSafeInteger(m.revision)||m.revision<2||m.revision>100||!b||b.memory_id!==m.memory_id||b.revision!==m.revision||!hash(b.content_sha256)||b.content_sha256!==e.quote_sha256||typeof e.quote!=='string'||!e.quote.trim()||Array.from(e.quote).length>300||!Array.isArray(e.locators)||e.locators.length)return '记忆目录不是唯一完整固定修订；请核对来源、正文哈希和证据身份。';seen.add(m.memory_id);ids.add(e.id)}
 if(!Array.isArray(d.cases)||d.cases.length<1||d.cases.length>50||new Set(d.cases.map(c=>c.id)).size!==d.cases.length||d.cases.some(c=>!uuid(c.id)||typeof c.question!=='string'||!validRecallQuery(c.question)))return '所有 1–50 个案例问题都将原样查询；每条须非空且不超过 1000 码点 / 4096 字节。请编辑新数据集修订，不自动截断。'
 return ''
}
export function evaluationRunCorpus(d:EvaluationDataset):EvaluationMemoryEvidence[]{if(evaluationRunDatasetIssue(d))return[];return d.evidence.flatMap(e=>e.source_kind==='memory'?[jsonSnapshot(e)]:[])}
export function evaluationRunGrantChoices(d:EvaluationDataset,rows:ProjectionView[],purpose:ProjectionPurpose,destination:string,now=Date.now()):Record<string,ProjectionView[]>{
 const eligible=usableRecallGrants(rows,purpose,destination,now),out:Record<string,ProjectionView[]>={}
 for(const e of evaluationRunCorpus(d))out[e.memory_ref.memory_id]=eligible.filter(g=>g.memory_id===e.memory_ref.memory_id&&g.memory_revision===e.memory_ref.revision).map(jsonSnapshot)
 return out
}

import type {CareerScopeGuard} from './scope'
import type {EvaluationBoundObservation,EvaluationPage,EvaluationReport,EvaluationRatio,EvaluationRetrievalArm} from '../../types/careerEvaluation'
import type {ProjectionPage,ProjectionResult} from '../../types/careerMemoryProjection'
import {projectionPurposeLabels} from '../../types/careerMemoryProjection'
import type {EvaluationRun,EvaluationRunCapabilities,EvaluationRunConfirmation,EvaluationRunDisclosure,EvaluationRunIssue,EvaluationRunResult,EvaluationRankedHit} from '../../types/careerEvaluationRun'
import {emptyObservation,evaluationStatus} from './evaluation'
import {textDigest} from './structure'
export interface EvaluationRunClient{
 capabilities(signal?:AbortSignal):Promise<EvaluationRunResult<EvaluationRunCapabilities>>
 grants(offset:number,signal?:AbortSignal):Promise<ProjectionResult<ProjectionPage>>
 issue(id:string,body:EvaluationRunIssue,signal?:AbortSignal):Promise<EvaluationRunResult<EvaluationRun>>
 list(id:string,offset:number,signal?:AbortSignal):Promise<EvaluationRunResult<EvaluationPage<EvaluationRun>>>
 get(id:string,signal?:AbortSignal):Promise<EvaluationRunResult<EvaluationRun>>
 confirm(id:string,body:EvaluationRunConfirmation,signal?:AbortSignal):Promise<EvaluationRunResult<EvaluationRun>>
 cancel(id:string,signal?:AbortSignal):Promise<EvaluationRunResult<EvaluationRun>>
}
export const evaluationRunStatusLabels:Record<EvaluationRun['status'],string>={awaiting_consent:'待独立同意',queued:'已确认，等待执行',running:'正在执行',succeeded:'执行完成',partial:'部分完成，请查看各案例',cancelled:'已取消后续执行',failed:'执行失败'}
export const evaluationRunCaseLabels:Record<EvaluationRun['cases'][number]['status'],string>={pending:'尚未执行',sending:'可能正在发送',succeeded:'已完成',unknown:'发送结果未知，不自动重发',skipped:'未执行，已跳过'}
export function evaluationObservationFromRun(d:EvaluationDataset, run:EvaluationRun, arm:EvaluationRetrievalArm):EvaluationBoundObservation|null{
 if(d.id!==run.dataset_id||d.revision!==run.dataset_revision||!run.confirmed_at||!['succeeded','partial','failed','cancelled'].includes(run.status))return null
 const ranks=new Map<string,EvaluationRankedHit[]>()
 if(arm==='native'){
  if(run.native_status==='succeeded')for(const c of run.native?.cases??[])ranks.set(c.case_id,c.hits)
 }else{
  for(const c of run.cases)if(c.status==='succeeded')ranks.set(c.case_id,c.hits)
 }
 if(!ranks.size)return null
 const content=emptyObservation(d)
 content.k=run.disclosure.k
 for(const c of content.cases){
  const hits=ranks.get(c.case_id)
  c.state=hits===undefined?'not_observed':'observed'
  c.reason=hits===undefined?'output_unavailable':''
  c.retrieved_evidence_ids=hits?.map(hit=>hit.evidence_id)??[]
 }
 return {datasetId:d.id,ref:{run_id:run.id,arm},content}
}
const date=(v:unknown):v is string=>typeof v==='string'&&Number.isFinite(Date.parse(v))
const ms=(v:unknown):v is number=>typeof v==='number'&&Number.isFinite(v)&&v>=0
const label=(v:unknown):v is string=>typeof v==='string'&&v.length<=2048&&!/[\u0000-\u001f\u007f]/u.test(v)
const exactKeys=(v:unknown,keys:string[])=>!!v&&typeof v==='object'&&!Array.isArray(v)&&Object.keys(v).length===keys.length&&Object.keys(v).every(key=>keys.includes(key))
const nullableDate=(v:unknown)=>v===null||date(v)
const protocol='career-evaluation-live/v1',algorithm='memory-manifest-bm25-v1',engine='pg_search/0.25.11'
export function evaluationDisclosureJSON(d:EvaluationRunDisclosure):string{
 const ordered={protocol_version:d.protocol_version,dataset_id:d.dataset_id,dataset_revision:d.dataset_revision,purpose:d.purpose,k:d.k,native_algorithm:d.native_algorithm,native_engine_version:d.native_engine_version,destination:d.destination,recipient_digest:d.recipient_digest,manifest:d.manifest.map(m=>({evidence_id:m.evidence_id,memory_id:m.memory_id,revision:m.revision,content_sha256:m.content_sha256,projection_id:m.projection_id,use_until:m.use_until,native_use_until:m.native_use_until})),cases:d.cases.map(c=>({case_id:c.case_id,query:c.query,request:{method:c.request.method,path:c.request.path,account:c.request.account,user:c.request.user,role:c.request.role,body:{context_type:c.request.body.context_type,level:c.request.body.level,limit:c.request.body.limit,query:c.request.body.query,read_content:c.request.body.read_content,tags:c.request.body.tags,target_uri:c.request.body.target_uri}}}))}
 return JSON.stringify(ordered).replace(/[<>&\u2028\u2029]/g,c=>'\\u'+c.charCodeAt(0).toString(16).padStart(4,'0'))
}
function validDisclosure(d:EvaluationRunDisclosure):boolean{
 if(!d||!exactKeys(d,['protocol_version','dataset_id','dataset_revision','purpose','k','native_algorithm','native_engine_version','destination','recipient_digest','manifest','cases'])||d.protocol_version!==protocol||!uuid(d.dataset_id)||!Number.isSafeInteger(d.dataset_revision)||d.dataset_revision<1||!Object.hasOwn(projectionPurposeLabels,d.purpose)||d.native_algorithm!==algorithm||d.native_engine_version!==engine||!label(d.destination)||!d.destination||!hash(d.recipient_digest)||!Array.isArray(d.manifest)||d.manifest.length<1||d.manifest.length>5||!Number.isInteger(d.k)||d.k<1||d.k>d.manifest.length||new Set(d.manifest.map(m=>m.memory_id)).size!==d.manifest.length||new Set(d.manifest.map(m=>m.evidence_id)).size!==d.manifest.length||new Set(d.manifest.map(m=>m.projection_id)).size!==d.manifest.length)return false
 if(d.manifest.some(m=>!exactKeys(m,['evidence_id','memory_id','revision','content_sha256','projection_id','use_until','native_use_until'])||!uuid(m.memory_id)||!uuid(m.evidence_id)||!uuid(m.projection_id)||!Number.isSafeInteger(m.revision)||m.revision<2||m.revision>100||!hash(m.content_sha256)||!date(m.use_until)||!date(m.native_use_until)))return false
 if(!Array.isArray(d.cases)||d.cases.length<1||d.cases.length>50||new Set(d.cases.map(c=>c.case_id)).size!==d.cases.length)return false
 const namespace=d.cases[0]?.request
 return !!namespace&&label(namespace.account)&&!!namespace.account&&typeof namespace.user==='string'&&/^[A-Za-z0-9_-]{1,200}$/.test(namespace.user)&&d.cases.every(c=>{
  const r=c.request,b=r?.body
  return exactKeys(c,['case_id','query','request'])&&uuid(c.case_id)&&typeof c.query==='string'&&validRecallQuery(c.query)&&exactKeys(r,['method','path','account','user','role','body'])&&!!r&&r.method==='POST'&&r.path==='/api/v1/search/find'&&r.account===namespace.account&&r.user===namespace.user&&r.role==='user'&&exactKeys(b,['context_type','level','limit','query','read_content','tags','target_uri'])&&!!b&&b.context_type==='memory'&&b.level===2&&b.limit===d.k&&b.query===c.query&&b.read_content===false&&Array.isArray(b.tags)&&b.tags.length===1&&b.tags[0]==='app=weknora-career'&&Array.isArray(b.target_uri)&&b.target_uri.length===d.manifest.length&&b.target_uri.every((uri,i)=>{const m=d.manifest[i]!;return uri===`viking://user/${r.user}/memories/weknora-career/${m.memory_id}/${m.revision}-${m.projection_id}.md`})
 })
}
function validHits(h:EvaluationRankedHit[],d:EvaluationRunDisclosure):boolean{return Array.isArray(h)&&h.length<=d.k&&new Set(h.map(v=>v.evidence_id)).size===h.length&&h.every(v=>!!v&&d.manifest.some(m=>m.evidence_id===v.evidence_id)&&typeof v.score==='number'&&Number.isFinite(v.score))}
function validRatio(v:EvaluationRatio|null){return v===null||!!v&&Number.isSafeInteger(v.numerator)&&v.numerator>=0&&Number.isSafeInteger(v.denominator)&&v.denominator>0&&v.numerator<=v.denominator&&ms(v.value)&&v.value<=1}
function validMetrics(r:EvaluationReport|null,d:EvaluationRunDisclosure,unlabeled:boolean):boolean{
 if(r===null)return true
 return !!r&&typeof r.algorithm_version==='string'&&r.k===d.k&&r.total_cases===d.cases.length&&!!r.macro&&Number.isInteger(r.macro.eligible_cases)&&r.macro.eligible_cases>=0&&r.macro.eligible_cases<=d.cases.length&&[r.macro.precision_at_k,r.macro.recall_at_k,r.macro.mrr_at_k].every(v=>v===null||ms(v)&&v<=1)&&Array.isArray(r.cases)&&r.cases.length===d.cases.length&&r.cases.every((c,i)=>c.case_id===d.cases[i]?.case_id&&typeof c.eligible==='boolean'&&[c.precision_at_k,c.recall_at_k,c.reciprocal_rank_at_k].every(validRatio))&&(!unlabeled||r.macro.eligible_cases===0&&[r.macro.precision_at_k,r.macro.recall_at_k,r.macro.mrr_at_k].every(v=>v===null)&&r.cases.every(c=>!c.eligible&&c.precision_at_k===null&&c.recall_at_k===null&&c.reciprocal_rank_at_k===null))
}
export async function validEvaluationRun(v:EvaluationRun,dataset?:EvaluationDataset|null):Promise<boolean>{
 if(!v||!uuid(v.id)||!validDisclosure(v.disclosure)||v.dataset_id!==v.disclosure.dataset_id||v.dataset_revision!==v.disclosure.dataset_revision||!Object.hasOwn(evaluationRunStatusLabels,v.status)||!label(v.safe_code)||!hash(v.payload_digest)||!date(v.expires_at)||!nullableDate(v.deadline_at)||!nullableDate(v.confirmed_at)||!date(v.created_at)||!date(v.updated_at)||!['pending','succeeded','failed'].includes(v.native_status)||!Array.isArray(v.cases)||v.cases.length!==v.disclosure.cases.length)return false
 if(v.status==='awaiting_consent'&&(v.confirmed_at!==null||v.deadline_at!==null||v.native_status!=='pending'||v.native!==null||v.cases.some(c=>c.status!=='pending'||c.delivery_may_have_occurred)))return false
 if(['queued','running','succeeded','partial'].includes(v.status)&&(v.confirmed_at===null||v.deadline_at===null))return false
 if(v.confirmed_at!==null&&(v.deadline_at===null||Date.parse(v.deadline_at)<=Date.parse(v.confirmed_at)||Date.parse(v.deadline_at)-Date.parse(v.confirmed_at)>1800000||v.disclosure.manifest.some(m=>Date.parse(v.deadline_at!)>Math.min(Date.parse(m.use_until),Date.parse(m.native_use_until)))))return false
 if(v.status==='succeeded'&&(v.native_status!=='succeeded'||v.cases.some(c=>c.status!=='succeeded')))return false
 if(await textDigest(evaluationDisclosureJSON(v.disclosure))!==v.payload_digest)return false
 const same=dataset?.id===v.dataset_id&&dataset.revision===v.dataset_revision
 if(same){const corpus=evaluationRunCorpus(dataset);if(!(await Promise.all(corpus.map(async e=>await textDigest(e.quote)===e.memory_basis.content_sha256))).every(Boolean))return false;if(corpus.length!==v.disclosure.manifest.length||v.disclosure.manifest.some((m,i)=>{const e=corpus[i];return !e||m.evidence_id!==e.id||m.memory_id!==e.memory_ref.memory_id||m.revision!==e.memory_ref.revision||m.content_sha256!==e.memory_basis.content_sha256})||v.disclosure.cases.length!==dataset.cases.length||v.disclosure.cases.some((c,i)=>c.case_id!==dataset.cases[i]?.id||c.query!==dataset.cases[i]?.question))return false}
 if(v.cases.some((c,i)=>c.case_id!==v.disclosure.cases[i]?.case_id||!Object.hasOwn(evaluationRunCaseLabels,c.status)||!label(c.safe_code)||typeof c.delivery_may_have_occurred!=='boolean'||!validHits(c.hits,v.disclosure)||(c.status==='succeeded'?!ms(c.query_elapsed_ms):c.hits.length!==0||(c.status==='unknown'?c.query_elapsed_ms!==null&&!ms(c.query_elapsed_ms):c.query_elapsed_ms!==null))))return false
 if(v.native_status==='succeeded'&&!v.native)return false
 if(v.native&&(!(v.native.engine_version===v.disclosure.native_engine_version&&v.native.algorithm===v.disclosure.native_algorithm)||!ms(v.native.index_build_ms)||!Array.isArray(v.native.cases)||v.native.cases.length!==v.disclosure.cases.length||v.native.cases.some((c,i)=>c.case_id!==v.disclosure.cases[i]?.case_id||!ms(c.query_elapsed_ms)||!validHits(c.hits,v.disclosure))))return false
 const unlabeled=!!same&&dataset.cases.every(c=>c.annotation_state==='unlabeled')
 for(const arm of [v.native_report,v.openviking_report])if(arm!==null&&(!arm||arm.provenance!=='server_execution_record'||!label(arm.engine_version)||!label(arm.algorithm)||!(arm.index_build_ms===null||ms(arm.index_build_ms))||!validMetrics(arm.metrics,v.disclosure,unlabeled)))return false
 return true
}
export function evaluationRunState(){return{dataset:null as EvaluationDataset|null,capabilities:null as EvaluationRunCapabilities|null,grants:[] as ProjectionView[],grantPage:[] as string[],grantTotal:0,grantOffset:0,history:[] as EvaluationRun[],historyTotal:0,historyOffset:0,preview:null as EvaluationRun|null,result:null as EvaluationRun|null,approved:false,busy:false,loading:false,locked:false,error:'',message:'',pending:null as {runID:string;key:string}|null,pendingCancel:'',receiptHint:null as {runID:string;key:string}|null}}
function data<T>(r:EvaluationRunResult<T>):T{if(r?.success!==true||!r.data)throw Error('invalid live evaluation reply');return r.data}
export function evaluationRunController(s:ReturnType<typeof evaluationRunState>,scope:CareerScopeGuard,client:EvaluationRunClient,onPrivateGone:()=>void=()=>{},makeKey:()=>string=()=>crypto.randomUUID()){
 let epoch=0,previewEpoch=0,readVersion=0;const reads=new Set<AbortController>()
 function clear(preserveReceipt=false){const hint=preserveReceipt?(s.pending??s.receiptHint):null,cancelID=preserveReceipt?s.pendingCancel:'';epoch++;previewEpoch++;for(const c of reads)c.abort();reads.clear();Object.assign(s,evaluationRunState());s.receiptHint=hint?{...hint}:null;s.pendingCancel=cancelID}
 function privateLost(){clear(true);s.locked=true;s.error='私人来源或访问已不可用，查询、正文、预览和结果已清除。已开始的发送可能发生；不会自动重发。';onPrivateGone()}
 function current(n:number){if(!scope.ensureCurrent()){clear(true);s.locked=true;return false}return n===epoch&&!s.locked}
 function token(){const c=new AbortController();reads.add(c);return{signal:c.signal,done:()=>reads.delete(c)}}
 function invalidatePreview(){previewEpoch++;s.preview=null;s.approved=false}
 function fail(e:unknown,message:string){if([401,403,404].includes(evaluationStatus(e)))privateLost();else s.error=message}
 function expire(now=Date.now()){if(s.preview&&(Date.parse(s.preview.expires_at)<=now||s.preview.disclosure.manifest.some(m=>Date.parse(m.use_until)<=now||Date.parse(m.native_use_until)<=now))){invalidatePreview();s.message='批次预览或用途许可已到期，不能据此确认新执行。已有运行请只读查看。'}}
 async function refresh(offset=s.grantOffset,historyOffset=s.historyOffset){const n=epoch;if(!current(n)||!s.dataset||s.loading||s.busy)return;const id=s.dataset.id,t=token(),v=++readVersion;s.loading=true;s.error=''
  try{const [caps,grants,history]=await Promise.all([client.capabilities(t.signal),client.grants(offset,t.signal),client.list(id,historyOffset,t.signal)]);if(!current(n)||v!==readVersion)return;const c=data(caps),g=data(grants),h=data(history);if(typeof c.available!=='boolean'||!label(c.reason)||!label(c.destination)||c.native_algorithm!==algorithm||c.native_engine_version!==engine||!Array.isArray(g.items)||g.items.length>20||g.offset!==offset||g.limit!==20||!Number.isInteger(g.total)||g.total<0||!Array.isArray(h.items)||h.items.length>20||h.offset!==historyOffset||h.limit!==20||!Number.isInteger(h.total)||h.total<0||!await Promise.all(h.items.map(r=>validEvaluationRun(r,s.dataset))).then(values=>values.every(Boolean))||h.items.some(r=>r.dataset_id!==id))throw Error('invalid live history')
   if(!current(n)||v!==readVersion)return;const oldPage=new Set(offset===s.grantOffset?s.grantPage:[]),incoming=new Set(g.items.map(g=>g.id));s.grants=[...s.grants.filter(g=>!oldPage.has(g.id)&&!incoming.has(g.id)),...jsonSnapshot(g.items)];s.grantPage=g.items.map(g=>g.id);s.grantTotal=g.total;s.grantOffset=g.offset;s.history=jsonSnapshot(h.items);s.historyTotal=h.total;s.historyOffset=h.offset;s.capabilities=jsonSnapshot(c);if(s.preview&&(!c.available||s.preview.disclosure.destination!==c.destination||s.preview.disclosure.manifest.some(m=>!usableRecallGrants(s.grants,s.preview!.disclosure.purpose,c.destination).some(g=>g.id===m.projection_id&&g.memory_id===m.memory_id&&g.memory_revision===m.revision&&Date.parse(g.use_until)===Date.parse(m.use_until)))))invalidatePreview();expire()
  }catch(e){if(current(n)&&v===readVersion){s.capabilities=null;invalidatePreview();fail(e,'读取实测能力、投影或历史失败；没有执行检索。请主动重新读取。')}}finally{if(current(n)&&v===readVersion)s.loading=false;t.done()}
 }
 async function bind(dataset:EvaluationDataset|null){clear(true);if(!current(epoch))return;s.dataset=dataset?jsonSnapshot(dataset):null;if(dataset)await refresh(0,0)}
 function exactDataset(v:EvaluationRun){return !!s.dataset&&v.dataset_id===s.dataset.id&&v.dataset_revision===s.dataset.revision}
 async function issue(purpose:ProjectionPurpose,k:number,selection:Record<string,string>){const n=epoch;if(!current(n)||!s.dataset||s.busy||s.loading||s.pending||s.pendingCancel||s.receiptHint||!s.capabilities?.available||evaluationRunDatasetIssue(s.dataset)||!Number.isInteger(k)||k<1||k>s.dataset.evidence.length)return
  const choices=evaluationRunGrantChoices(s.dataset,s.grants,purpose,s.capabilities.destination),corpus=evaluationRunCorpus(s.dataset),ids=corpus.map(e=>selection[e.memory_ref.memory_id]);if(ids.some((id,i)=>!id||!choices[corpus[i]!.memory_ref.memory_id]?.some(g=>g.id===id)))return
  const input:EvaluationRunIssue={dataset_revision:s.dataset.revision,purpose,k,projection_ids:ids.filter((id):id is string=>typeof id==='string')},dataset=jsonSnapshot(s.dataset),caps=jsonSnapshot(s.capabilities);invalidatePreview();const p=previewEpoch,t=token();s.busy=true;s.error='';s.message='';s.result=null
  try{const value=data(await client.issue(dataset.id,input,t.signal));if(!current(n)||p!==previewEpoch)return;if(!await validEvaluationRun(value,dataset)||value.status!=='awaiting_consent'||value.confirmed_at!==null||value.disclosure.purpose!==purpose||value.disclosure.k!==k||value.disclosure.destination!==caps.destination||!exactDataset(value)||value.disclosure.manifest.some((m,i)=>m.projection_id!==input.projection_ids[i]||!choices[m.memory_id]?.some(g=>g.id===m.projection_id&&Date.parse(g.use_until)===Date.parse(m.use_until)))||Date.parse(value.expires_at)<=Date.now())throw Error('invalid live disclosure');if(current(n)&&p===previewEpoch){s.preview=jsonSnapshot(value);s.approved=false;expire()}}
  catch(e){if(current(n)&&p===previewEpoch)fail(e,'未取得完整且绑定当前输入的批次预览；没有确认执行。不会自动补齐、截断或发送。')}finally{if(current(n))s.busy=false;t.done()}
 }
 async function accept(value:EvaluationRun,id:string,n:number){if(value.id!==id||!await validEvaluationRun(value,s.dataset))throw Error('invalid live run receipt');if(!current(n))return false;s.result=jsonSnapshot(value);if(s.pending?.runID===id&&(value.confirmed_at!==null||value.status==='cancelled'))s.pending=null;if(s.receiptHint?.runID===id&&(value.confirmed_at!==null||value.status==='cancelled'))s.receiptHint=null;if(s.pendingCancel===id&&['succeeded','partial','cancelled','failed'].includes(value.status))s.pendingCancel='';s.message='已只读核对服务器批次状态；没有重新执行或补发未知案例。';return true}
 async function confirm(recover=false){const n=epoch;if(!current(n)||s.busy||s.loading||s.pendingCancel)return;if(!recover){expire();if(s.pending||s.receiptHint||!s.preview||!s.approved||!exactDataset(s.preview))return;s.pending={runID:s.preview.id,key:makeKey()};s.approved=false}if(!s.pending)return;const frozen={...s.pending},t=token();s.busy=true;s.error=''
  try{const value=data(await client.confirm(frozen.runID,{approve_confirmed:true,idempotency_key:frozen.key},t.signal));if(!current(n))return;if(!await accept(value,frozen.runID,n))return;if(current(n)){if(value.confirmed_at===null&&value.status!=='cancelled')throw Error('unconfirmed receipt');invalidatePreview();s.message='服务器已记录整批确认。后续只读刷新状态，不自动发起新的确认或检索。'}}catch(e){if(current(n)){if([400,409,422].includes(evaluationStatus(e))){s.pending=null;invalidatePreview()}fail(e,s.pending?'批次确认结果未知，保留原批次号与同一确认键。请只读核对或显式恢复原收据；不会新建或重发查询。':'未取得批次确认，请只读核对状态后重新预览。')}}finally{if(current(n))s.busy=false;t.done()}
 }
 async function inspect(id:string,restore=false){const n=epoch;if(!current(n)||s.busy||s.loading||!uuid(id)||restore&&(s.pending||s.receiptHint||s.pendingCancel))return;const t=token(),p=previewEpoch;s.busy=true;s.error=''
  try{const value=data(await client.get(id,t.signal));if(!current(n))return;if(!await accept(value,id,n))return;if(!current(n))return;if(restore){if(p!==previewEpoch||!exactDataset(value)||value.status!=='awaiting_consent'||value.confirmed_at!==null||!s.capabilities?.available||value.disclosure.destination!==s.capabilities.destination||Date.parse(value.expires_at)<=Date.now())throw Error('preview not restorable');s.preview=jsonSnapshot(value);s.approved=false;expire()}}
  catch(e){if(current(n))fail(e,'未取得可核对的批次状态或预览；没有自动确认、补发或改变原批次。请核对固定数据修订和期限。')}finally{if(current(n))s.busy=false;t.done()}
 }
 async function cancel(id?:string){const n=epoch;if(!current(n)||s.busy||s.loading)return;const target=id??s.pendingCancel;if(!uuid(target)||s.pendingCancel&&s.pendingCancel!==target||s.pending&&s.pending.runID!==target)return;const t=token();s.pendingCancel=target;s.busy=true;s.error='';invalidatePreview()
  try{const value=data(await client.cancel(target,t.signal));if(!current(n))return;if(!await accept(value,target,n))return;if(current(n)){s.pendingCancel='';s.message='已核对取消请求；不能撤回已发送的查询。请查看每个案例状态。'}}catch(e){if(current(n))fail(e,'取消结果未知；只读核对或明确恢复同一批次取消，不自动再确认。')}finally{if(current(n))s.busy=false;t.done()}
 }
 function acknowledge(approved:boolean){if(s.busy||!approved)return;s.pending=null;s.receiptHint=null;s.pendingCancel='';invalidatePreview();s.message='已结束本地收据恢复；未撤回服务器执行，也没有声明未知查询未发生。新实测仍需完整预览和独立同意。'}
 return{clear,bind,refresh,issue,confirm,inspect,cancel,expire,invalidatePreview,privateLost,acknowledge}
}
