import * as answerTypes from '../../types/careerAnswers'
import test from 'node:test'
import assert from 'node:assert/strict'
import {reactive} from 'vue'
import {createHash} from 'node:crypto'
import type {EvaluationDataset,EvaluationMemoryEvidence,EvaluationObservation,EvaluationRetrievalArm} from '../../types/careerEvaluation'
import type {ProjectionView} from '../../types/careerMemoryProjection'
import {evaluationRunCorpus,evaluationRunDatasetIssue,evaluationRunGrantChoices} from './evaluationRun'
const id=(n:number)=>`00000000-0000-4000-8000-${String(n).padStart(12,'0')}`
const evidence=():EvaluationMemoryEvidence=>({id:id(2),source_kind:'memory',memory_ref:{memory_id:id(3),revision:2},memory_basis:{memory_id:id(3),revision:2,content_sha256:createHash('sha256').update('SYNTHETIC 完整用户表述🙂').digest('hex')},quote:'SYNTHETIC 完整用户表述🙂',quote_sha256:createHash('sha256').update('SYNTHETIC 完整用户表述🙂').digest('hex'),locators:[]})
const dataset=():EvaluationDataset=>({id:id(1),revision:1,title:'SYNTHETIC',evidence:[evidence()],cases:[{id:id(4),question:'准确查询 <b>🙂</b>',annotation_state:'unlabeled',relevant_evidence_ids:[],reference_answer:''}],created_at:'',updated_at:'',source_state:{changed:false}})
const grant=():ProjectionView=>({id:id(5),memory_id:id(3),memory_revision:2,purpose:'interview_practice',destination:'https://synthetic.invalid',use_until:'2030-01-01T00:00:00Z',created_at:'2026-01-01T00:00:00Z',retired_at:null,send_started:true,acknowledged:true,ready:true,cleanup_state:'none',error_code:''})
test('live manifest requires the complete saved unique memory corpus and all unchanged exact queries',()=>{
 assert.equal(evaluationRunDatasetIssue(dataset()),'')
 for(const value of [{...dataset(),evidence:[]},{...dataset(),evidence:[evidence(),{...evidence(),id:id(9)}]},{...dataset(),evidence:[{...evidence(),memory_basis:{...evidence().memory_basis,revision:3}}]},{...dataset(),evidence:[{...evidence(),quote_sha256:'b'.repeat(64)}]},{...dataset(),cases:[{...dataset().cases[0]!,question:'🙂'.repeat(1001)}]},{...dataset(),cases:[]}])assert.notEqual(evaluationRunDatasetIssue(value),'')
 const proxy=reactive(dataset());assert.throws(()=>structuredClone(proxy),{name:'DataCloneError'});const snapshot=evaluationRunCorpus(proxy);proxy.evidence[0]!.quote='changed';assert.equal(snapshot[0]?.quote,evidence().quote);assert.equal(proxy.cases[0]?.annotation_state,'unlabeled')
})
test('projection choices require every fixed memory revision, ready state, purpose, recipient and live deadline',()=>{
 const base=grant(),bad=[{...base,id:id(6),memory_revision:3},{...base,id:id(7),purpose:'career_coaching' as const},{...base,id:id(8),ready:false},{...base,id:id(9),retired_at:'2026-01-01T00:00:00Z'},{...base,id:id(10),destination:'https://other.invalid'},{...base,id:id(11),use_until:'2000-01-01T00:00:00Z'}]
 const choices=evaluationRunGrantChoices(dataset(),reactive([base,...bad]),'interview_practice',base.destination);assert.deepEqual(choices[id(3)]?.map(g=>g.id),[id(5)]);choices[id(3)]![0]!.ready=false;assert.equal(base.ready,true)
 assert.deepEqual(evaluationRunGrantChoices(dataset(),bad,'interview_practice',base.destination)[id(3)],[])
})

import {evaluationRunState,evaluationRunController,evaluationDisclosureJSON,validEvaluationRun,type EvaluationRunClient} from './evaluationRun'
import type {EvaluationRun,EvaluationRunDisclosure,EvaluationRunConfirmation,EvaluationRunIssue,EvaluationRunResult} from '../../types/careerEvaluationRun'
import type {CareerScopeGuard} from './scope'
import {fixture,flush} from '../../test-utils/vueFixture'
import * as live from './evaluationRun'
import {projectionPurposeLabels} from '../../types/careerMemoryProjection'
import * as manual from './evaluation'
const deferred=<T>()=>{let resolve!:(v:T)=>void,reject!:(e:unknown)=>void;const promise=new Promise<T>((a,b)=>{resolve=a;reject=b});return{promise,resolve,reject}}
const digest=(text:string)=>createHash('sha256').update(text).digest('hex')
async function run():Promise<EvaluationRun>{const d=dataset(),g=grant(),disclosure:EvaluationRunDisclosure={protocol_version:'career-evaluation-live/v1',dataset_id:d.id,dataset_revision:d.revision,purpose:g.purpose,k:1,native_algorithm:'memory-manifest-bm25-v1',native_engine_version:'pg_search/0.25.11',destination:g.destination,recipient_digest:'b'.repeat(64),manifest:[{evidence_id:d.evidence[0]!.id,memory_id:g.memory_id,revision:2,content_sha256:evidence().memory_basis.content_sha256,projection_id:g.id,use_until:g.use_until,native_use_until:g.use_until}],cases:d.cases.map(c=>({case_id:c.id,query:c.question,request:{method:'POST',path:'/api/v1/search/find',account:'synthetic-account',user:'synthetic-user',role:'user',body:{context_type:'memory',level:2,limit:1,query:c.question,read_content:false,tags:['app=weknora-career'],target_uri:[`viking://user/synthetic-user/memories/weknora-career/${g.memory_id}/2-${g.id}.md`]}}}))};return{id:id(20),dataset_id:d.id,dataset_revision:1,status:'awaiting_consent',safe_code:'',disclosure,payload_digest:digest(evaluationDisclosureJSON(disclosure)),expires_at:new Date(Date.now()+300000).toISOString(),deadline_at:null,confirmed_at:null,created_at:new Date().toISOString(),updated_at:new Date().toISOString(),native_status:'pending',native:null,cases:d.cases.map(c=>({case_id:c.id,status:'pending',safe_code:'',delivery_may_have_occurred:false,hits:[],query_elapsed_ms:null})),native_report:null,openviking_report:null}}
async function setup(){let valid=true,lost=0;const initial=await run(),confirmations:{id:string;body:EvaluationRunConfirmation}[]=[],issues:EvaluationRunIssue[]=[],cancellations:string[]=[]
 const client:EvaluationRunClient={capabilities:async()=>({success:true,data:{available:true,reason:'',destination:grant().destination,native_algorithm:'memory-manifest-bm25-v1',native_engine_version:'pg_search/0.25.11'}}),grants:async offset=>({success:true,data:{items:[reactive(grant())],total:1,limit:20,offset}}),list:async(_id,offset)=>({success:true,data:{items:[],total:0,limit:20,offset}}),get:async()=>({success:true,data:reactive(initial)}),issue:async(_id,body)=>{issues.push(body);return{success:true,data:reactive(initial)}},confirm:async(id,body)=>{confirmations.push({id,body});const confirmed=new Date();return{success:true,data:{...initial,status:'queued',confirmed_at:confirmed.toISOString(),deadline_at:new Date(confirmed.getTime()+1800000).toISOString()}}},cancel:async id=>{cancellations.push(id);return{success:true,data:{...initial,status:'cancelled'}}}}
 const scope={ensureCurrent:()=>valid} as CareerScopeGuard,state=reactive(evaluationRunState()),control=evaluationRunController(state,scope,client,()=>{lost++},()=>id(30));await control.bind(reactive(dataset()));return{client,state,control,scope,initial,confirmations,issues,cancellations,lost:()=>lost,invalidate:()=>{valid=false}}
}
const selection=()=>({[id(3)]:id(5)})
test('exact final disclosure binds all queries, current body hashes, ordered target refs and full request bytes',async()=>{
 const value=await run();assert.equal(await validEvaluationRun(value,dataset()),true);assert.match(evaluationDisclosureJSON(value.disclosure),/\\u003cb\\u003e/)
 for(const change of [(r:EvaluationRun)=>{r.disclosure.cases[0]!.request.body.query='changed'},(r:EvaluationRun)=>{r.disclosure.cases[0]!.request.body.target_uri.reverse();r.disclosure.cases[0]!.request.body.target_uri.push('foreign')},(r:EvaluationRun)=>{Reflect.set(r.disclosure.cases[0]!.request.body,'extra','not disclosed')},(r:EvaluationRun)=>{r.disclosure.manifest[0]!.revision=3},(r:EvaluationRun)=>{r.disclosure.cases[0]!.query='a different problem'}]){const altered=JSON.parse(JSON.stringify(value)) as EvaluationRun;change(altered);altered.payload_digest=digest(evaluationDisclosureJSON(altered.disclosure));assert.equal(await validEvaluationRun(altered,dataset()),false)}
 const changed=dataset();changed.evidence[0]!.quote='different local body';assert.equal(await validEvaluationRun(value,changed),false)
 const historical={...dataset(),source_state:{changed:true}};assert.equal(await validEvaluationRun(value,historical),true)
})
test('accurate whole batch preview defaults unchecked and cannot confirm until an explicit separate action',async()=>{
 const f=await setup();assert.equal(f.issues.length,0);assert.equal(f.confirmations.length,0);await f.control.issue('interview_practice',1,selection());assert.equal(f.state.approved,false);assert.equal(f.state.preview?.disclosure.cases.length,1);await f.control.confirm();assert.equal(f.confirmations.length,0)
 f.state.approved=true;await f.control.confirm();assert.deepEqual(f.confirmations,[{id:id(20),body:{approve_confirmed:true,idempotency_key:id(30)}}]);assert.equal(f.state.pending,null);assert.equal(f.state.result?.status,'queued');assert.equal(f.state.preview,null);assert.equal(f.issues.length,1)
})
test('whole batch rejects invalid K, missing grants or mismatched returned disclosure without auto shrinking',async()=>{
 const f=await setup();await f.control.issue('interview_practice',2,selection());await f.control.issue('interview_practice',1,{});assert.equal(f.issues.length,0);const altered=await run();altered.disclosure.purpose='career_coaching';altered.payload_digest=digest(evaluationDisclosureJSON(altered.disclosure));f.client.issue=async()=>({success:true,data:altered});await f.control.issue('interview_practice',1,selection());assert.equal(f.state.preview,null);assert.equal(f.confirmations.length,0)
})
test('unknown confirmation retains exactly the original run/key, GET and refresh never dispatch, explicit recovery creates no new batch',async()=>{
 const f=await setup();await f.control.issue('interview_practice',1,selection());f.state.approved=true;const original=f.client.confirm;let attempts=0;f.client.confirm=async(id,body)=>{if(++attempts===1){f.confirmations.push({id,body});throw Error('network lost')}return original(id,body)};await f.control.confirm();assert.ok(f.state.pending);await f.control.refresh();await f.control.inspect(id(20));assert.ok(f.state.pending);await f.control.confirm();assert.equal(attempts,1);assert.equal(f.issues.length,1);await f.control.confirm(true);assert.equal(attempts,2);assert.deepEqual(f.confirmations[0],f.confirmations[1]);assert.equal(f.state.pending,null)
})
test('duplicate confirmation while unresolved dispatches once and Vue proxy receipts are detached',async()=>{
 const f=await setup();await f.control.issue('interview_practice',1,selection());f.state.approved=true;const d=deferred<EvaluationRunResult<EvaluationRun>>();f.client.confirm=async(id,body)=>{f.confirmations.push({id,body});return d.promise};const confirming=f.control.confirm();await f.control.confirm(true);assert.equal(f.confirmations.length,1);const value=reactive({...await run(),status:'queued' as const,confirmed_at:new Date().toISOString(),deadline_at:new Date(Date.now()+100000).toISOString()});assert.throws(()=>structuredClone(value),{name:'DataCloneError'});d.resolve({success:true,data:value});await confirming;value.disclosure.cases[0]!.query='mutated later';assert.equal(f.state.result?.disclosure.cases[0]?.query,dataset().cases[0]?.question)
})
test('scope/private loss clears bodies, keeps only opaque receipts and fences a late confirmed result',async()=>{
 for(const status of [401,403,404]){const f=await setup();await f.control.issue('interview_practice',1,selection());f.state.approved=true;f.client.confirm=async()=>{throw {status}};await f.control.confirm();assert.equal(f.lost(),1);assert.equal(f.state.preview,null);assert.equal(f.state.dataset,null);assert.equal(f.state.grants.length,0);assert.equal(f.state.pending,null);assert.deepEqual(f.state.receiptHint,{runID:id(20),key:id(30)})}
 const f=await setup();await f.control.issue('interview_practice',1,selection());f.state.approved=true;const d=deferred<EvaluationRunResult<EvaluationRun>>();f.client.confirm=()=>d.promise;const confirming=f.control.confirm();f.invalidate();d.resolve({success:true,data:{...await run(),status:'queued',confirmed_at:new Date().toISOString()}});await confirming;assert.equal(f.state.preview,null);assert.equal(f.state.result,null);assert.equal(f.state.dataset,null);assert.equal(f.state.receiptHint?.key,id(30))
})
test('draft invalidation and refreshed retired grants clear consent while unknown keys survive disabled preview cleanup',async()=>{
 const f=await setup();const d=deferred<EvaluationRunResult<EvaluationRun>>();f.client.issue=()=>d.promise;const previewing=f.control.issue('interview_practice',1,selection());f.control.invalidatePreview();d.resolve({success:true,data:await run()});await previewing;assert.equal(f.state.preview,null)
 f.client.issue=async()=>({success:true,data:await run()});await f.control.issue('interview_practice',1,selection());f.state.approved=true;f.client.grants=async offset=>({success:true,data:{items:[{...grant(),ready:false}],total:1,limit:20,offset}});await f.control.refresh();assert.equal(f.state.preview,null);assert.equal(f.state.approved,false)
 f.state.pending={runID:id(20),key:id(30)};f.control.invalidatePreview();assert.equal(f.state.pending.key,id(30))
})
test('manual paged grant reads retain earlier explicit choices and expiry never relaunches an old batch',async()=>{
 const f=await setup();f.client.grants=async offset=>({success:true,data:{items:offset===0?[grant()]:[{...grant(),id:id(6),memory_id:id(7)}],total:21,limit:20,offset}});await f.control.refresh(20);assert.equal(f.state.grants.some(g=>g.id===id(5)),true);await f.control.issue('interview_practice',1,selection());assert.ok(f.state.preview);f.state.approved=true;f.control.expire(Date.now()+300001);assert.equal(f.state.preview,null);assert.equal(f.state.approved,false);assert.equal(f.confirmations.length,0)
})
test('read-only restore binds fixed saved revision and resets consent; mismatched revision cannot authorize',async()=>{
 const f=await setup();await f.control.inspect(id(20),true);assert.ok(f.state.preview);assert.equal(f.state.approved,false);assert.equal(f.confirmations.length,0);f.control.invalidatePreview();f.state.dataset={...dataset(),revision:2};await f.control.inspect(id(20),true);assert.equal(f.state.preview,null);assert.equal(f.state.result?.dataset_revision,1);assert.equal(f.confirmations.length,0)
})
test('unknown attempt duration can be real without being a successful empty result, native build duration stays separate',async()=>{
 const r=await run();r.status='partial';r.confirmed_at=new Date().toISOString();r.deadline_at=new Date(Date.now()+100000).toISOString();r.native_status='succeeded';r.native={engine_version:'pg_search/0.25.11',algorithm:'memory-manifest-bm25-v1',index_build_ms:12.5,cases:[{case_id:id(4),query_elapsed_ms:.3,hits:[{evidence_id:id(2),score:5.67}]}]};r.cases[0]={case_id:id(4),status:'unknown',safe_code:'transport_unknown',delivery_may_have_occurred:true,hits:[],query_elapsed_ms:3.4};assert.equal(await validEvaluationRun(r,dataset()),true);r.cases[0]!.hits=[{evidence_id:id(2),score:1}];assert.equal(await validEvaluationRun(r,dataset()),false)
})
test('explicit cancellation and same-ID recovery never call confirm or make unknown cases successful',async()=>{
 const f=await setup();let attempts=0;const original=f.client.cancel;f.client.cancel=async id=>{if(++attempts===1)throw Error('cancel unknown');return original(id)};await f.control.cancel(id(20));assert.equal(f.state.pendingCancel,id(20));assert.equal(f.confirmations.length,0);await f.control.cancel();assert.equal(f.state.pendingCancel,'');assert.equal(f.state.result?.status,'cancelled');assert.deepEqual(f.cancellations,[id(20)])
})
test('mounted panel metadata reads do not dispatch and parent disable preserves opaque recovery but clears preview consent',async t=>{
 const f=await setup(),ui=fixture(t),events:boolean[]=[];const {vm}=ui.component(new URL('./EvaluationLivePanel.vue',import.meta.url),{'../../api/careerEvaluationRun':{careerEvaluationRunClient:()=>f.client},'./evaluationRun':live,'../../types/careerMemoryProjection':{projectionPurposeLabels},'./evaluation':manual},{dataset:reactive(dataset()),scope:f.scope,disabled:false,scopeChanged:false,accessLost:false,onBlocking:(v:boolean)=>events.push(v)});await flush();assert.equal(f.issues.length,0);assert.equal(f.confirmations.length,0);vm.selected=selection();await vm.preview();assert.equal(vm.state.approved,false);vm.state.approved=true;vm.state.pending={runID:id(20),key:id(30)};vm.$.props.disabled=true;assert.equal(vm.state.preview,null);assert.equal(vm.state.approved,false);assert.equal(vm.state.pending.key,id(30));vm.$.props.accessLost=true;assert.equal(vm.state.dataset,null);assert.equal(vm.state.receiptHint.key,id(30));assert.equal(events.includes(true),true)
})

test('all fifty saved cases stay ordered in one batch, dropping even one rejects preview binding',async()=>{
 const f=await setup(),d=dataset();d.cases=Array.from({length:50},(_,i)=>({...d.cases[0]!,id:id(100+i),question:`准确问题 ${i}🙂`}));await f.control.bind(d);const value=await run(),template=value.disclosure.cases[0]!.request;value.disclosure.cases=d.cases.map(c=>({case_id:c.id,query:c.question,request:{...template,body:{...template.body,query:c.question}}}));value.cases=d.cases.map(c=>({case_id:c.id,status:'pending',safe_code:'',delivery_may_have_occurred:false,hits:[],query_elapsed_ms:null}));value.payload_digest=digest(evaluationDisclosureJSON(value.disclosure));f.client.issue=async()=>({success:true,data:value});await f.control.issue('interview_practice',1,selection());assert.equal(f.state.preview?.disclosure.cases.length,50);assert.deepEqual(f.state.preview?.disclosure.cases.map(c=>c.case_id),d.cases.map(c=>c.id));assert.equal(f.confirmations.length,0)
 value.disclosure.cases.pop();value.cases.pop();value.payload_digest=digest(evaluationDisclosureJSON(value.disclosure));assert.equal(await validEvaluationRun(value,d),false)
})
test('unlabeled quality metrics remain null even when real execution returns rankings and elapsed times',async()=>{
 const value=await run(),metrics:import('../../types/careerEvaluation').EvaluationReport={algorithm_version:'career-catalog-eval-v1',k:1,total_cases:1,observed_cases:1,not_observed_cases:0,unlabeled_cases:1,confirmed_empty_cases:0,cases:[{case_id:id(4),eligible:false,ineligible_reason:'unlabeled',returned_count:1,evaluated_count:1,golden_count:0,hit_count:0,precision_at_k:null,recall_at_k:null,reciprocal_rank_at_k:null,citations:{total:0,resolved:0,supported:0,unsupported:0,unreviewed:0,support_precision:null,judgment_coverage:null}}],macro:{eligible_cases:0,precision_at_k:null,recall_at_k:null,mrr_at_k:null},pooled_citations:{total:0,resolved:0,supported:0,unsupported:0,unreviewed:0,support_precision:null,judgment_coverage:null},latency:{provenance:'not_used',count:0,min_ms:null,max_ms:null,mean_ms:null}};value.native_report={provenance:'server_execution_record',engine_version:'pg_search/0.25.11',algorithm:'memory-manifest-bm25-v1',index_build_ms:null,metrics};assert.equal(await validEvaluationRun(value,dataset()),true);metrics.macro.precision_at_k=1;assert.equal(await validEvaluationRun(value,dataset()),false);assert.equal(dataset().cases[0]?.annotation_state,'unlabeled')
})
test('read-only successful cancellation recovery clears only that pending cancel, with no new confirm',async()=>{const f=await setup();f.state.pendingCancel=id(20);f.client.get=async()=>({success:true,data:{...await run(),status:'cancelled'}});await f.control.inspect(id(20));assert.equal(f.state.pendingCancel,'');assert.equal(f.confirmations.length,0);assert.equal(f.cancellations.length,0)})
test('a read already validating its digest cannot revive bodies after access loss',async()=>{const f=await setup(),d=deferred<EvaluationRunResult<EvaluationRun>>();f.client.get=()=>d.promise;const reading=f.control.inspect(id(20));d.resolve({success:true,data:await run()});await Promise.resolve();await Promise.resolve();f.control.privateLost();await reading;assert.equal(f.state.result,null);assert.equal(f.state.dataset,null);assert.equal(f.state.locked,true)})

import {readFileSync} from 'node:fs'
test('API exact issue/confirm/cancel bodies and read-only routes cannot borrow manual provider fields or auto replay POSTs',async t=>{
 const ui=fixture(t),calls:{method:string;url:string;body?:unknown;config?:Record<string,unknown>}[]=[]
 const api=ui.evaluate(readFileSync(new URL('../../api/careerEvaluationRun.ts',import.meta.url),'utf8'),{'@/utils/request':{get:async(url:string,config:Record<string,unknown>)=>{calls.push({method:'GET',url,config});return{success:true}},post:async(url:string,body:unknown,config:Record<string,unknown>)=>{calls.push({method:'POST',url,body,config});return{success:true}}},'./career':{careerScoped:(_scope:unknown,read:()=>unknown)=>read(),careerRequestConfig:()=>({scopeChecked:true})},'./careerMemoryProjection':{careerMemoryProjectionClient:()=>({list:async()=>({success:true})})}})
 const client=api.careerEvaluationRunClient({}),input:EvaluationRunIssue={dataset_revision:1,purpose:'interview_practice',k:1,projection_ids:[id(5)]};Reflect.set(input,'provider_label','not authoritative');Reflect.set(input,'query','not client supplied');await client.issue(id(1),input);const body:EvaluationRunConfirmation={approve_confirmed:true,idempotency_key:id(30)};Reflect.set(body,'owner','forbidden');await client.confirm(id(20),body);await client.cancel(id(20));await client.get(id(20));await client.list(id(1),20);await client.capabilities()
 assert.equal(JSON.stringify(calls[0]?.body),JSON.stringify({dataset_revision:1,purpose:'interview_practice',k:1,projection_ids:[id(5)]}));assert.equal(JSON.stringify(calls[1]?.body),JSON.stringify({approve_confirmed:true,idempotency_key:id(30)}));assert.equal(JSON.stringify(calls[2]?.body),'{}');assert.ok(calls.slice(0,3).every(c=>c.method==='POST'&&c.config?._retry===true));assert.ok(calls.slice(3).every(c=>c.method==='GET'));assert.match(calls[4]!.url,/\/datasets\/.*\/runs\?limit=20&offset=20$/);assert.equal(calls[5]!.url,'/api/v1/career/evaluation/runs/capabilities')
})

test('retired historical-source changes do not block an exact current ready manifest; unavailable selected grants still block issue',async()=>{const f=await setup(),historical={...dataset(),source_state:{changed:true}};assert.equal(evaluationRunDatasetIssue(historical),'');await f.control.bind(historical);await f.control.issue('interview_practice',1,selection());assert.equal(f.issues.length,1);assert.ok(f.state.preview);f.control.invalidatePreview();f.state.grants[0]!.ready=false;await f.control.issue('interview_practice',1,selection());assert.equal(f.issues.length,1);assert.equal(f.state.preview,null);assert.equal(f.confirmations.length,0)})

test('paired replay distinguishes an empty Native ranking from unknown OV and omits routing values', async () => {
  const { evaluationReplayReport } = await import('./evaluationReplay')
  const r = await run()
  const d = dataset()
  d.cases[0]!.annotation_state = 'human_confirmed'
  d.cases[0]!.relevant_evidence_ids = [d.evidence[0]!.id]
  r.status = 'partial'
  r.confirmed_at = r.created_at
  r.deadline_at = new Date(Date.parse(r.created_at) + 60_000).toISOString()
  r.native_status = 'succeeded'
  r.native = {
    engine_version: r.disclosure.native_engine_version, algorithm: r.disclosure.native_algorithm, index_build_ms: 0.2,
    cases: [{ case_id: d.cases[0]!.id, hits: [], query_elapsed_ms: 0 }],
  }
  r.cases[0] = { ...r.cases[0]!, status: 'unknown', delivery_may_have_occurred: true, safe_code: 'delivery_unknown' }
  const view = await evaluationReplayReport(d, r)
  if (view.mode !== 'server_retrieval') assert.fail('wrong provenance')
  assert.equal(view.answer_evaluation, 'not_generated')
  assert.deepEqual(view.cases[0]!.native.rank, [])
  assert.equal(view.cases[0]!.native.elapsed_ms, 0)
  assert.deepEqual(view.cases[0]!.native.missing_relevant_ids, [d.evidence[0]!.id])
  assert.equal(view.cases[0]!.openviking.rank, null)
  assert.equal(view.cases[0]!.openviking.missing_relevant_ids, null)
  assert.equal(view.cases[0]!.openviking.delivery_may_have_occurred, true)
  assert.doesNotMatch(JSON.stringify(view), /synthetic-(account|user)|viking:\/\//)
  assert.equal(view.execution.payload_digest, r.payload_digest)
  await assert.rejects(evaluationReplayReport({ ...d, revision: 2 }, r))
  const changed = dataset()
  changed.cases[0]!.question = 'other'
  await assert.rejects(evaluationReplayReport(changed, r))
})

test('answer review uses a fixed completed run and distinguishes empty rankings from unavailable ones', async () => {
 const r = await run()
 const d = dataset()
 assert.equal(live.evaluationObservationFromRun(d,r,'native'),null)
 r.status='partial'; r.confirmed_at=r.created_at; r.native_status='succeeded'
 r.native={engine_version:r.disclosure.native_engine_version,algorithm:r.disclosure.native_algorithm,index_build_ms:0,
    cases:[{case_id:d.cases[0]!.id,hits:[],query_elapsed_ms:0}]}
 r.cases[0]!.status='unknown'
 const draft=live.evaluationObservationFromRun(d,r,'native')
 assert.ok(draft)
 assert.deepEqual(draft.ref,{run_id:r.id,arm:'native'})
 assert.equal(draft.content.k,1)
 assert.equal(draft.content.cases[0]!.state,'observed')
 assert.deepEqual(draft.content.cases[0]!.retrieved_evidence_ids,[])
 assert.equal(draft.content.cases[0]!.reported_latency_ms,null)
 assert.equal(live.evaluationObservationFromRun(d,r,'openviking'),null)
 assert.equal(live.evaluationObservationFromRun({...d,revision:2},r,'native'),null)
})

test('paired answer preview fences late replies after a case change or selection lock', async t => {
 const ui=fixture(t)
 const value=await run()
 value.status='partial'
 value.confirmed_at=value.created_at
 const pending=deferred<{success:boolean;data:import('../../types/careerEvaluationRun').EvaluationAnswerInputs}>()
 let reads=0
 const {vm}=ui.component(new URL('./EvaluationAnswerInputPreview.vue',import.meta.url),{
  '@/api/careerEvaluationRun':{careerEvaluationRunClient:()=>({answerInputs:(runId:string,caseId:string)=>{
    reads++
    assert.equal(runId,value.id)
    assert.equal(caseId,value.disclosure.cases[0]!.case_id)
    return pending.promise
  }})},
 },{run:value,scope:{ensureCurrent:()=>true},disabled:false})
 vm.caseId=value.disclosure.cases[0]!.case_id
 const preview=vm.preview()
 await flush()
 assert.equal(reads,1)
 vm.caseId=''
 const arm={status:'not_observed' as const,retrieval_state:'unknown',messages:[],candidates:[]}
 pending.resolve({success:true,data:{run_id:value.id,case_id:value.disclosure.cases[0]!.case_id,dataset_revision:value.dataset_revision,
  run_digest:value.payload_digest,protocol_version:'career-private-cited-answer-v1',protocol_digest:'hash',temperature:0,max_tokens:4096,
  cache_retention:'none',native:arm,openviking:arm}})
 await preview
 assert.equal(vm.value,null)
 assert.equal(vm.busy,false)
})

test('paired controls read without sending and consume only the explicitly selected arm', async t => {
 const ui=fixture(t)
 const r=await run()
 const caseId=r.disclosure.cases[0]!.case_id
 const attempt=(answerId:string)=>({id:answerId,mode:'evaluation',model_id:'test-model',status:'awaiting_consent',
    provider:'openai',model_name:'SYNTHETIC model',destination:'https://synthetic.invalid',
    error_code:'',delivery_may_have_occurred:false,expires_at:new Date(Date.now()+60_000).toISOString(),
    messages:[{role:'system',content:'SYNTHETIC prompt'},{role:'user',content:'SYNTHETIC candidate'}],output:null})
 const native=attempt(id(44)),remote=attempt(id(45))
 const pair={id:id(46),run_id:r.id,case_id:caseId,model_id:'test-model',native,openviking:remote}
 const sent:string[]=[]
 const {vm}=ui.component(new URL('./EvaluationAnswerPairControls.vue',import.meta.url),{
  '@/types/careerAnswers':answerTypes,
  '@/api/careerEvaluationAnswerPair':{careerEvaluationAnswerPairClient:()=>({
   models:async()=>({success:true,data:{available:true,models:[{id:'test-model',provider:'openai',model_name:'SYNTHETIC',destination:'https://synthetic.invalid'}],reason:''}}),
   latest:async()=>({success:true,data:pair}),
   send:async(answerId:string,key:string)=>{sent.push(answerId);assert.equal(key,id(55));return {success:true,data:{...native,status:'succeeded'}}}
  })}
 },{runId:r.id,caseId,scope:{ensureCurrent:()=>true},disabled:false})
 await vm.load()
 assert.deepEqual(sent,[])
 await vm.act('native','send')
 assert.deepEqual(sent,[])
 vm.approved.native=true
 vm.sendKeys.set(native.id,id(55))
 await vm.act('native','send')
 assert.equal(vm.pair.native.status,'succeeded')
 assert.equal(vm.pair.openviking.status,'awaiting_consent')
 assert.deepEqual(sent,[native.id])
})

test('pair default follows the current catalog and leaves frozen pair or retry state alone', async t => {
 const ui=fixture(t)
 const validModel={id:'allowed',provider:'openai',model_name:'SYNTHETIC',destination:'https://synthetic.invalid'}
 const nextModel={...validModel,id:'another-allowed'}
 let models=[validModel,nextModel]
 let issues=0
 const {vm}=ui.component(new URL('./EvaluationAnswerPairControls.vue',import.meta.url),{
  '@/types/careerAnswers':answerTypes,
  '@/api/careerEvaluationAnswerPair':{careerEvaluationAnswerPairClient:()=>({
    models:async()=>({success:true,data:{available:true,models,reason:''}}),
    latest:async()=>({success:true,data:null}),
    issue:async()=>{issues++;throw new Error('unexpected issue')},
  })},
 },{runId:id(90),caseId:id(91),scope:{ensureCurrent:()=>true},disabled:false})
 await vm.load()
 vm.useDefaultModel('not-in-pair-catalog')
 assert.equal(vm.model,'')
 await vm.issue()
 vm.useDefaultModel(validModel.id)
 assert.equal(vm.model,validModel.id)
 assert.equal(issues,0)

 vm.issueIntent={model:validModel.id,key:id(92)}
 vm.useDefaultModel(nextModel.id)
 assert.equal(vm.model,validModel.id)
 assert.equal(vm.issueIntent.model,validModel.id)
 vm.clear()
 await vm.load()
 vm.useDefaultModel(validModel.id)
 vm.applyPair({id:id(94),run_id:id(90),case_id:id(91),model_id:validModel.id,native:null,openviking:null})
 vm.useDefaultModel(nextModel.id)
 assert.equal(vm.model,validModel.id)
 assert.equal(vm.pair.model_id,validModel.id)
 models=[nextModel]
 await vm.load()
 assert.equal(vm.model,'')
 assert.equal(vm.canIssue,false)
 vm.useDefaultModel(nextModel.id)
 vm.$.props.caseId=id(93)
 await flush()
 assert.equal(vm.model,'')
 assert.equal(vm.catalog,null)
 assert.equal(issues,0)
})

test('paired replay preserves rankings, unknown delivery and ordinal citation findings', async () => {
 const {evaluationPairedReplay, pairedReplaySelection}=await import('./evaluationReplay')
 const d=dataset(), r=await run()
 const first=d.cases[0]!
 first.annotation_state='human_confirmed'
 first.relevant_evidence_ids=[d.evidence[0]!.id]
 const second={...first,id:id(13),question:'SYNTHETIC second query'}
 d.cases.push(second)
 const request=r.disclosure.cases[0]!.request
 r.disclosure.cases.push({case_id:second.id,query:second.question,request:{...request,body:{...request.body,query:second.question}}})
 r.payload_digest=digest(evaluationDisclosureJSON(r.disclosure))
 r.status='partial'
 r.confirmed_at=r.created_at
 r.deadline_at=new Date(Date.parse(r.created_at)+60_000).toISOString()
 const hits=[{evidence_id:d.evidence[0]!.id,score:2}]
 r.native_status='succeeded'
 r.native={engine_version:r.disclosure.native_engine_version,algorithm:r.disclosure.native_algorithm,index_build_ms:0,
    cases:[{case_id:first.id,hits:[],query_elapsed_ms:0},{case_id:second.id,hits,query_elapsed_ms:1}]}
 r.cases=[
  {...r.cases[0]!,status:'unknown',delivery_may_have_occurred:true,safe_code:'delivery_unknown'},
  {case_id:second.id,hits,status:'succeeded',safe_code:'',query_elapsed_ms:3,delivery_may_have_occurred:true},
 ]
 const noCitations={total:0,resolved:0,supported:0,unsupported:0,unreviewed:0,support_precision:null,judgment_coverage:null}
 const makeReview=(arm:EvaluationRetrievalArm):EvaluationObservation=>{
  const bound=live.evaluationObservationFromRun(d,r,arm)
  assert.ok(bound)
  return {...bound.content,id:arm==='native'?id(14):id(15),dataset_id:d.id,origin:'manual_observation',provider_verification:'user_reported_unverified',
   retrieval:{...bound.ref,payload_digest:r.payload_digest},created_at:r.created_at,source_state:{changed:false},
   report:{algorithm_version:'career-catalog-eval-v1',k:1,total_cases:2,observed_cases:arm==='native'?2:1,not_observed_cases:arm==='native'?0:1,
    unlabeled_cases:0,confirmed_empty_cases:0,pooled_citations:noCitations, cases:d.cases.map(c=>({
      case_id:c.id,eligible:false,ineligible_reason:'',returned_count:0,evaluated_count:0,golden_count:1,hit_count:0,
      precision_at_k:null,recall_at_k:null,reciprocal_rank_at_k:null,citations:noCitations,
    })),macro:{eligible_cases:0,precision_at_k:null,recall_at_k:null,mrr_at_k:null},
    latency:{provenance:'reported_unverified',count:0,min_ms:null,max_ms:null,mean_ms:null}}}
 }
 const native=makeReview('native'), openviking=makeReview('openviking')
 native.cases[0]={...native.cases[0]!,answer:'甲🙂乙',citations:[
  {answer_start:1,answer_end:2,evidence_id:hits[0]!.evidence_id,support:'unsupported'},
  {answer_start:2,answer_end:3,evidence_id:hits[0]!.evidence_id,support:'unreviewed'},
 ]}
 const selected=pairedReplaySelection(openviking,native)
 assert.ok(selected)
 const report=await evaluationPairedReplay({dataset:d,run:r,native,openviking},selected)
 assert.equal(report.schema,'career-evaluation-comparison/v1')
 assert.equal(report.answer_comparison,'user_reported')
 assert.equal(report.observations.native.id,native.id)
 assert.deepEqual(report.cases[0]?.native.findings,{
  retrieval_unavailable:false,missing_relevant_ids:[hits[0]!.evidence_id],
  unsupported_citation_ordinals:[1],unreviewed_citation_ordinals:[2],outside_rank_citation_ordinals:[1,2],
 })
 assert.equal(report.cases[0]?.native.answer.citations[0]?.answer_quote,'🙂')
 assert.equal(report.cases[0]?.openviking.retrieval.rank,null)
 assert.equal(report.cases[0]?.openviking.retrieval.delivery_may_have_occurred,true)
 assert.equal(report.cases[0]?.openviking.findings.retrieval_unavailable,true)
 assert.equal(report.cases[0]?.openviking.findings.missing_relevant_ids,null)
 assert.doesNotMatch(JSON.stringify(report),/synthetic-(account|user)|viking:\/\//)
 const invalid={...native,cases:[{...native.cases[0]!,retrieved_evidence_ids:[hits[0]!.evidence_id]},native.cases[1]!]}
 await assert.rejects(evaluationPairedReplay({dataset:d,run:r,native:invalid,openviking},selected),/ranking changed/)
 await assert.rejects(evaluationPairedReplay({dataset:d,run:r,native:openviking,openviking:native},selected),/observations changed/)
})
