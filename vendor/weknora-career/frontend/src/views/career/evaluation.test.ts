import test from 'node:test'
import assert from 'node:assert/strict'
import {evaluationState,evaluationController,evidenceInput,datasetContent,emptyObservation,exactSpan,ratioText,metricText,comparable,rebaseEvaluationDraft} from './evaluation'
import type {EvaluationDataset,EvaluationObservation,EvaluationMutation,EvaluationWriteResult,EvaluationResult,EvaluationPage,EvaluationSummary,EvaluationRevision,EvaluationObservationSummary} from '../../types/careerEvaluation'
const dataset=(revision=1):EvaluationDataset=>({id:'dataset',revision,title:'人工私有评测',evidence:[],cases:[{id:'case',question:'问题',annotation_state:'unlabeled',relevant_evidence_ids:[],reference_answer:''}],created_at:'',updated_at:'',source_state:{changed:false}})
const observation=():EvaluationObservation=>({id:'observation',dataset_id:'dataset',origin:'manual_observation',provider_verification:'user_reported_unverified',...emptyObservation(dataset()),report:{algorithm_version:'career-catalog-eval-v1',k:3,total_cases:1,observed_cases:0,not_observed_cases:1,unlabeled_cases:1,confirmed_empty_cases:0,cases:[],macro:{eligible_cases:0,precision_at_k:null,recall_at_k:null,mrr_at_k:null},pooled_citations:{total:0,resolved:0,supported:0,unsupported:0,unreviewed:0,support_precision:null,judgment_coverage:null},latency:{provenance:'reported_unverified',count:0,min_ms:null,max_ms:null,mean_ms:null}},created_at:'',source_state:{changed:false}})
const deferred=<T>()=>{let resolve!:(v:T)=>void;let reject!:(e:unknown)=>void;const promise=new Promise<T>((r,j)=>{resolve=r;reject=j});return {promise,resolve,reject}}
function fixture(){const calls:EvaluationMutation[]=[];const client={list:async():Promise<EvaluationResult<EvaluationPage<EvaluationSummary>>>=>({success:true,data:{items:[],total:0,limit:20,offset:0}}),get:async():Promise<EvaluationResult<EvaluationDataset>>=>({success:true,data:dataset()}),revisions:async():Promise<EvaluationResult<EvaluationPage<EvaluationRevision>>>=>({success:true,data:{items:[],total:0,limit:20,offset:0}}),observations:async():Promise<EvaluationResult<EvaluationPage<EvaluationObservationSummary>>>=>({success:true,data:{items:[],total:0,limit:20,offset:0}}),observation:async():Promise<EvaluationResult<EvaluationObservation>>=>({success:true,data:observation()}),mutate:async(r:EvaluationMutation):Promise<EvaluationWriteResult>=>{calls.push(r);return {success:true,data:dataset(2)}}};const state=evaluationState(),c=evaluationController(state,client,()=>true);return {state,c,client,calls}}
const request=():EvaluationMutation=>({method:'put',id:'dataset',action:'',body:{title:'私有标题',expected_revision:1,idempotency_key:'same'}})
test('source projection strips server quote/hash/owner/basis authority',()=>{const e={id:'e',document_kind:'job' as const,document_id:'d',version_id:'v',start:0,end:2,quote:'文本',quote_sha256:'hash',basis:{owner:'not authority'},locators:[],owner:'forbidden'};assert.deepEqual(evidenceInput(e),{id:'e',document_kind:'job',document_id:'d',version_id:'v',start:0,end:2});assert.equal('quote' in datasetContent({...dataset(),evidence:[e]}).evidence[0]!,false)})
test('span is codepoint based and never silently truncates invalid range',()=>{assert.equal(exactSpan('甲🙂乙',1,2),'🙂');assert.equal(exactSpan('甲🙂乙',1,4),null);assert.equal(exactSpan('甲',0,0),null);assert.equal(exactSpan('甲',.5,1),null)})
test('manual blank draft covers every case as explicitly not observed, not fabricated observed zero',()=>{const d=dataset();d.cases.push({...d.cases[0]!,id:'second'});const v=emptyObservation(d);assert.equal(v.cases.length,2);for(const c of v.cases){assert.equal(c.state,'not_observed');assert.equal(c.reported_latency_ms,null);assert.deepEqual(c.retrieved_evidence_ids,[])}})
test('ratio formatting preserves exact numerator denominator and null versus zero',()=>{assert.match(ratioText({numerator:1,denominator:3,value:1/3}),/^1\/3/);assert.match(ratioText({numerator:0,denominator:1,value:0}),/^0\/1/);assert.equal(ratioText(null),'不适用 / 未计算');assert.equal(metricText(null),'不适用 / 未计算')})
test('comparison requires same fixed dataset revision k algorithm and origin',()=>{const a=observation();assert.equal(comparable(a,{...a,id:'another'}),true);for(const b of [{...a,dataset_revision:2},{...a,k:4},{...a,dataset_id:'other'},{...a,report:{...a.report,algorithm_version:'other'}}])assert.equal(comparable(a,b),false)})
test('unknown write keeps frozen same request/key and no automatic retry',async()=>{const f=fixture();let n=0;f.client.mutate=async(r)=>{f.calls.push(r);if(++n===1)throw {status:503};return {success:true,data:dataset(2)}};const r=request();await f.c.write(r);r.body.title='later';assert.equal(f.calls.length,1);await f.c.write();assert.deepEqual(f.calls[1],f.calls[0]);assert.equal(f.state.historical,true)})
test('double click sends once while unresolved',async()=>{const f=fixture(),d=deferred<EvaluationWriteResult>();f.client.mutate=async(r)=>{f.calls.push(r);return d.promise};const p=f.c.write(request());await f.c.write(request());assert.equal(f.calls.length,1);d.resolve({success:true,data:dataset()});await p})
test('scope clear purges request and fences late result',async()=>{const f=fixture(),d=deferred<EvaluationWriteResult>();f.client.mutate=()=>d.promise;const p=f.c.write(request());f.c.clear();d.resolve({success:true,data:dataset()});await p;assert.equal(f.state.dataset,null);assert.equal(f.state.pending,null)})
test('401 403 404 clear datasets reports source content and preserve only opaque hint',async()=>{for(const status of [401,403,404]){const f=fixture();f.state.dataset=dataset();f.state.observation=observation();f.client.mutate=async()=>{throw {$httpStatus:status}};await f.c.write(request());assert.equal(f.state.dataset,null);assert.equal(f.state.observation,null);assert.equal(f.state.pending,null);assert.deepEqual(f.state.receiptHint,{id:'dataset',key:'same',operation:'put'});assert.equal(f.state.locked,true)}})
test('late read cannot revive report after privacy loss',async()=>{const f=fixture(),d=deferred<EvaluationResult<EvaluationObservation>>();f.state.dataset=dataset();f.client.observation=()=>d.promise;const p=f.c.observation('observation');f.c.privateLost();d.resolve({success:true,data:observation()});await p;assert.equal(f.state.observation,null)})
test('access recovery does not write or implicitly waive unknown result',async()=>{const f=fixture();f.state.pending=request();f.c.privateLost();await f.c.list(0,true);await f.c.write(request());assert.equal(f.calls.length,0);f.c.acknowledgeLostReceipt();await f.c.write(request());assert.equal(f.calls.length,1)})
test('409 latest read leaves original dataset untouched until explicit rebase',async()=>{const f=fixture();f.state.dataset=dataset();f.client.mutate=async()=>{throw {status:409}};await f.c.write(request());f.client.get=async()=>({success:true,data:dataset(3)});await f.c.latestConflict();assert.equal(f.state.dataset.revision,1);assert.equal(f.state.fresh?.revision,3);f.c.acceptFresh();assert.equal(f.state.dataset.revision,3)})
test('explicit evaluation rebase keeps independent human annotations as whole cases', () => {
 const base=dataset()
 base.cases.push({...base.cases[0]!,id:'second',question:'第二个问题'})
 const local=datasetContent(base)
 const latest=structuredClone({...base,revision:2})
 local.cases[0]!.annotation_state='human_confirmed'
 local.cases[0]!.reference_answer='本处人工参考'
 latest.cases[1]!.annotation_state='human_confirmed'
 latest.cases[1]!.reference_answer='另一处人工参考'
 const result=rebaseEvaluationDraft(base,local,latest)
 assert.deepEqual(result.conflicts,[])
 assert.deepEqual(result.content?.cases.map(c=>[c.annotation_state,c.reference_answer]),[
  ['human_confirmed','本处人工参考'],['human_confirmed','另一处人工参考'],
 ])
 assert.equal(local.cases[1]?.annotation_state,'unlabeled')
 assert.equal(base.cases[0]?.annotation_state,'unlabeled')
})
test('evaluation rebase blocks changes to a labeled question and a concurrent label relying on removed evidence', () => {
 const base=dataset()
 base.evidence=[{id:'evidence',document_kind:'job',document_id:'d',version_id:'v',start:0,end:1,
  quote:'甲',quote_sha256:'hash',basis:{},locators:[]}]
 const local=datasetContent(base)
 const latest=structuredClone({...base,revision:2})
 latest.cases[0]!.annotation_state='human_confirmed'
 latest.cases[0]!.relevant_evidence_ids=['evidence']
 local.cases[0]!.question='改成另一道问题'
 assert.match(rebaseEvaluationDraft(base,local,latest).conflicts.join(' '),/案例 case 有重叠修改/)
 local.cases[0]!.question=base.cases[0]!.question
 local.evidence=[]
 const blocked=rebaseEvaluationDraft(base,local,latest)
 assert.equal(blocked.content,null)
 assert.match(blocked.conflicts.join(' '),/人工标注引用了将被移除的证据/)
})
test('an older failed conflict read cannot clear the current review and opening the new basis clears old report state',async()=>{
 const f=fixture(),earlier=deferred<EvaluationResult<EvaluationDataset>>()
 f.state.dataset=dataset();f.state.conflict=true;f.state.observation=observation();f.state.comparison=observation()
 f.client.get=()=>earlier.promise;const waiting=f.c.latestConflict()
 f.client.get=async()=>({success:true,data:dataset(2)});await f.c.latestConflict()
 earlier.reject({status:403});await waiting
 assert.equal(f.state.locked,false);assert.equal(f.state.fresh?.revision,2)
 assert.equal(f.c.acceptFresh(),true)
 assert.equal(f.state.observation,null);assert.equal(f.state.comparison,null);assert.equal(f.state.dataset?.revision,2)
})
test('historical dataset cannot edit but may explicitly import its fixed revision',async()=>{const f=fixture();await f.c.select('dataset',1);await f.c.write(request());assert.equal(f.calls.length,0);f.client.mutate=async(r)=>{f.calls.push(r);return {success:true,data:observation()}};await f.c.write({...request(),method:'post',action:'/observations',body:{...emptyObservation(dataset()),idempotency_key:'import'}});assert.equal(f.calls.length,1);assert.equal(f.state.observation?.dataset_revision,1)})
test('delete clears cached dataset and all descendant reports, preserves no private receipt',async()=>{const f=fixture();f.state.dataset=dataset();f.state.observation=observation();f.client.mutate=async()=>({success:true});await f.c.write({...request(),method:'delete'});assert.equal(f.state.dataset,null);assert.equal(f.state.observation,null);assert.equal(f.state.pending,null);assert.equal(f.state.busy,false)})
test('invalid success envelope cannot claim imported observation',async()=>{const f=fixture();f.client.mutate=async()=>({success:true,data:dataset()});await f.c.write({...request(),method:'post',action:'/observations'});assert.equal(f.state.unknown,true);assert.equal(f.state.observation,null)})
test('incompatible comparison report is not displayed as a comparable result',async()=>{const f=fixture();f.state.dataset=dataset();f.state.observation=observation();f.client.observation=async()=>({success:true,data:{...observation(),id:'other',k:5}});await f.c.observation('other',true);assert.equal(f.state.comparison,null);assert.match(f.state.error,/相同数据集修订/)})
test('newer dataset selection fences earlier success',async()=>{const f=fixture(),d=deferred<EvaluationResult<EvaluationDataset>>();let n=0;f.client.get=()=>++n===1?d.promise:Promise.resolve({success:true,data:{...dataset(),id:'new'}});const p=f.c.select('old');await f.c.select('new');d.resolve({success:true,data:dataset()});await p;assert.equal(f.state.dataset?.id,'new')})

test('resume evidence reads exact successful owned version/run before exposing output',async()=>{const {readEvaluationResume}=await import('./evaluationSource');const version={id:'v',source_kind:'file',document_id:'d',sha256:'hash'} as import('../../types/career').CareerDocumentVersion;let outputCalls=0;const run={id:'run',document_kind:'resume',document_id:'d',version_id:'v',source_sha256:'hash',status:'succeeded',has_output:true} as import('../../types/career').CareerExtractionRun;const client={run:async()=>run,output:async()=>{outputCalls++;return {markdown:'甲🙂乙',source_blocks:[],metadata:{}}}};assert.equal(await readEvaluationResume(version,'run',client),'甲🙂乙');assert.equal(outputCalls,1);await assert.rejects(readEvaluationResume({...version,id:'other'},'run',client));assert.equal(outputCalls,1)})
test('aborted source output cannot be accepted as chosen evidence',async()=>{const {readEvaluationResume}=await import('./evaluationSource');const abort=new AbortController();const version={id:'v',source_kind:'file',document_id:'d',sha256:'h'} as import('../../types/career').CareerDocumentVersion;const d=deferred<import('../../types/career').CareerExtractionOutput>();const p=readEvaluationResume(version,'run',{run:async()=>({id:'run',document_kind:'resume',document_id:'d',version_id:'v',source_sha256:'h',status:'succeeded',has_output:true} as import('../../types/career').CareerExtractionRun),output:()=>d.promise},abort.signal);await Promise.resolve();abort.abort();d.resolve({markdown:'private',source_blocks:[],metadata:{}});await assert.rejects(p)})

test('file JD evaluation source requires job run and file version, leaves resume wrapper strict',async()=>{const {readEvaluationFile,readEvaluationResume}=await import('./evaluationSource');const version={id:'v',source_kind:'file',document_id:'d',sha256:'h'} as import('../../types/career').CareerDocumentVersion;let reads=0;const client={run:async()=>({id:'run',document_kind:'job',document_id:'d',version_id:'v',source_sha256:'h',status:'succeeded',has_output:true} as import('../../types/career').CareerExtractionRun),output:async()=>{reads++;return {markdown:'文件 JD',source_blocks:[],metadata:{}}}};assert.equal(await readEvaluationFile('job',version,'run',client),'文件 JD');await assert.rejects(readEvaluationResume(version,'run',client));await assert.rejects(readEvaluationFile('job',{...version,source_kind:'manual'},'run',client));assert.equal(reads,1)})

// Memory catalog sources stay separate from provider/context permissions.
import {reactive} from 'vue'
import {fixture as vueFixture,flush} from '../../test-utils/vueFixture'
import * as evalState from './state'
import * as evalLogic from './evaluation'
import * as evalSource from './evaluationSource'
import {memoryKindLabels} from '../../types/careerMemory'
import type {MemoryView,MemorySummary,MemoryResult,MemoryPage} from '../../types/careerMemory'
import type {EvaluationMemoryEvidence} from '../../types/careerEvaluation'
const memory=():MemoryView=>({id:'memory',revision:2,kind:'fact',content:'SYNTHETIC 用户确认表述🙂',status:'confirmed',confirmed_revision:2,source_state:{changed:false,match_changed:false,interview_source_changed:false,roadmap_changed:false,checkin_revoked:false},origin:'manual_candidate',source_refs:[],source_evidence:[],created_at:'',updated_at:'',storage:'private_db',context_use:'not_connected',index_state:'not_indexed',external_publication:'never_published'})
const memoryEvidence=():EvaluationMemoryEvidence=>({id:'e-memory',source_kind:'memory',memory_ref:{memory_id:'memory',revision:2},memory_basis:{memory_id:'memory',revision:2,content_sha256:'whole-content-hash'},quote:memory().content,quote_sha256:'quote-hash',locators:[]})
test('memory projection sends only identity and revision, never mixed document fields or server basis',()=>{
 const e=reactive(memoryEvidence());Reflect.set(e,'document_kind','job');Reflect.set(e,'start',0);Reflect.set(e,'end',0);Reflect.set(e,'basis',{private:'not input'});Reflect.set(e,'extraction_run_id','not input')
 assert.throws(()=>structuredClone(e),{name:'DataCloneError'})
 const projected=evidenceInput(e);assert.deepEqual(projected,{id:'e-memory',source_kind:'memory',memory_ref:{memory_id:'memory',revision:2}})
 const content=datasetContent(reactive({...dataset(),evidence:[e]}));e.memory_ref.revision=3;assert.equal(content.evidence[0]?.memory_ref?.revision,2);assert.equal(content.cases[0]?.annotation_state,'unlabeled')
 const legacy={id:'e',document_kind:'job' as const,document_id:'d',version_id:'v',start:0,end:1};assert.equal('source_kind' in evidenceInput(legacy),false);assert.equal(evidenceInput({...legacy,source_kind:'document'}).source_kind,'document')
})
test('local memory catalog accepts missing or expired usage policy but requires current confirmation and unchanged sources',async()=>{
 const value=reactive(memory());const result=await evalSource.readEvaluationMemory(value,{get:async()=>value});assert.deepEqual(evalSource.evaluationMemoryInput(result,'e'),{id:'e',source_kind:'memory',memory_ref:{memory_id:'memory',revision:2}});result.content='detached';assert.equal(value.content,memory().content)
 const expired={...memory(),usage_policy:{purposes:['interview_practice' as const],use_until:'2000-01-01T00:00:00Z'}};assert.equal(evalSource.evaluationMemoryEligible(expired),true);await evalSource.readEvaluationMemory(expired,{get:async()=>expired})
 for(const v of [{...memory(),status:'pending' as const},{...memory(),confirmed_revision:1},{...memory(),revision:3},...Object.keys(memory().source_state).map(key=>({...memory(),source_state:{...memory().source_state,[key]:true}}))])await assert.rejects(evalSource.readEvaluationMemory(memory(),{get:async()=>v}))
 const abort=new AbortController(),d=deferred<MemoryView>(),pending=evalSource.readEvaluationMemory(memory(),{get:()=>d.promise},abort.signal);abort.abort();d.resolve(memory());await assert.rejects(pending)
})
test('new write cancels earlier report reads and cannot restore older source state over the saved receipt',async()=>{
 const f=fixture(),d=deferred<EvaluationResult<EvaluationObservation>>();f.state.dataset=dataset();let aborted=false;f.client.observation=(_id?:string,_oid?:string,signal?:AbortSignal)=>{signal?.addEventListener('abort',()=>{aborted=true});return d.promise};const reading=f.c.observation('observation')
 f.client.mutate=async()=>({success:true,data:{...observation(),id:'new-receipt',source_state:{changed:true}}});await f.c.write({method:'post',id:'dataset',action:'/observations',body:{...emptyObservation(dataset()),idempotency_key:'fixed'}});d.resolve({success:true,data:observation()});await reading;assert.equal(aborted,true);assert.equal(f.state.observation?.id,'new-receipt');assert.equal(f.state.observation?.source_state.changed,true)
})
test('latest conflict reads cannot overwrite newer conflict metadata',async()=>{
 const f=fixture(),d=deferred<EvaluationResult<EvaluationDataset>>();f.state.dataset=dataset();f.state.conflict=true;let n=0;f.client.get=()=>++n===1?d.promise:Promise.resolve({success:true,data:dataset(4)});const first=f.c.latestConflict();await f.c.latestConflict();d.resolve({success:true,data:dataset(3)});await first;assert.equal(f.state.fresh?.revision,4);f.c.acceptFresh();assert.equal(f.state.dataset.revision,4)
})
function picker(t:Parameters<typeof vueFixture>[0],overrides:Partial<{list:(offset:number,signal?:AbortSignal)=>Promise<MemoryResult<MemoryPage<MemorySummary>>>;get:(id:string,revision?:number,signal?:AbortSignal)=>Promise<MemoryResult<MemoryView>>}>={}){
 const f=vueFixture(t),chosen:{value:unknown;preview:string}[]=[];let privateGone=0,current=true;const client={list:async(offset:number)=>({success:true,data:{items:[reactive(memory())],limit:20,total:21,offset}}),get:async()=>({success:true,data:reactive(memory())}),...overrides}
 const c=f.component(new URL('./EvaluationSourcePicker.vue',import.meta.url),{'@/api/career':{},'@/api/careerMemory':{careerMemoryClient:()=>client},'@/types/careerMemory':{memoryKindLabels},'./state':evalState,'./evaluationSource':evalSource,'./evaluation':evalLogic},{scope:{ensureCurrent:()=>current},disabled:false,onChoose:(value:unknown,preview:string)=>chosen.push({value,preview}),onPrivateGone:()=>{privateGone++}})
 return {...c,chosen,privateGone:()=>privateGone,setCurrent:(v:boolean)=>{current=v}}
}
test('mounted memory picker reads pages only on click, re-reads current revision, requires separate unchecked catalog confirmation',async t=>{
 const pages:number[]=[],f=picker(t,{list:async offset=>{pages.push(offset);return{success:true,data:{items:[memory()],total:21,limit:20,offset}}}});assert.equal(pages.length,0);f.vm.family='memory';await f.vm.listMemories(20);assert.deepEqual(pages,[20]);assert.equal(f.vm.memoryOffset,20);assert.equal(f.vm.memoryTotal,21)
 await f.vm.chooseMemory(f.vm.memoryRows[0]);assert.equal(f.vm.confirmed,false);f.vm.addMemory();assert.equal(f.chosen.length,0);f.vm.confirmed=true;f.vm.addMemory();assert.equal(f.chosen.length,1);const sent=f.chosen[0]!;assert.equal(sent.preview,memory().content);assert.deepEqual(Object.keys(sent.value as object).sort(),['id','memory_ref','source_kind']);assert.equal(f.vm.confirmed,false)
 f.vm.confirmed=true;f.vm.family='document';assert.equal(f.vm.memory,null);assert.equal(f.vm.confirmed,false);assert.equal(f.vm.raw,'');assert.equal(f.vm.memoryRows.length,0)
})
test('mounted memory picker aborts and fences late replies after family, disabled, scope or private-access changes',async t=>{
 const waiting:ReturnType<typeof deferred<MemoryResult<MemoryView>>>[]=[],signals:(AbortSignal|undefined)[]=[];const f=picker(t,{get:async(_id,_rev,signal)=>{signals.push(signal);const d=deferred<MemoryResult<MemoryView>>();waiting.push(d);return d.promise}})
 f.vm.family='memory';const first=f.vm.chooseMemory(memory());f.vm.family='document';assert.equal(signals[0]?.aborted,true);waiting[0]!.resolve({success:true,data:memory()});await first;assert.equal(f.vm.memory,null)
 f.vm.family='memory';const second=f.vm.chooseMemory(memory());f.vm.$.props.disabled=true;assert.equal(signals[1]?.aborted,true);waiting[1]!.resolve({success:true,data:memory()});await second;assert.equal(f.vm.memory,null);assert.equal(f.vm.confirmed,false)
 f.vm.$.props.disabled=false;const third=f.vm.chooseMemory(memory());f.setCurrent(false);waiting[2]!.resolve({success:true,data:memory()});await third;assert.equal(f.vm.memory,null);f.setCurrent(true);const fourth=f.vm.chooseMemory(memory());waiting[3]!.reject({status:403});await fourth;assert.equal(f.privateGone(),1);assert.equal(f.vm.memoryRows.length,0);assert.equal(f.vm.memory,null)
 await flush()
})

test('explicit list refresh clears a failed-read notice at start and after success without writing',async()=>{const f=fixture(),d=deferred<EvaluationResult<EvaluationPage<EvaluationSummary>>>();f.client.list=async()=>{throw {status:503}};await f.c.list();assert.notEqual(f.state.error,'');f.client.list=()=>d.promise;const refreshing=f.c.list();assert.equal(f.state.error,'');f.state.error='earlier read notice';d.resolve({success:true,data:{items:[],total:0,limit:20,offset:0}});await refreshing;assert.equal(f.state.error,'');assert.equal(f.calls.length,0)})

test('manual replay keeps the full ranking, missing annotated evidence and Unicode citation judgment', async () => {
  const { evaluationReplayReport } = await import('./evaluationReplay')
  const d = dataset()
  const base = memoryEvidence()
  d.evidence = [{ ...base, id: 'first' }, { ...base, id: 'gold' }]
  const [c] = d.cases
  c!.annotation_state = 'human_confirmed'
  c!.relevant_evidence_ids = ['gold']
  d.cases.push({ ...c!, id: 'missing' }, { ...c!, id: 'no-label', annotation_state: 'unlabeled', relevant_evidence_ids: [] })
  const o = { ...observation(), ...emptyObservation(d), k: 1, provider_label: 'SYNTHETIC' }
  o.cases[0] = {
    ...o.cases[0]!, state: 'observed', reason: '', retrieved_evidence_ids: ['first', 'gold'],
    answer: '甲🙂乙', citations: [{ answer_start: 1, answer_end: 2, evidence_id: 'first', support: 'unsupported' }],
  }
  o.cases[2] = { ...o.cases[2]!, state: 'observed', reason: '' }
  o.report.k = 1
  o.report.total_cases = d.cases.length
  o.report.cases = d.cases.map(data => ({
    case_id: data.id, eligible: data.id === 'case', ineligible_reason: '', returned_count: 0,
    evaluated_count: 0, golden_count: data.relevant_evidence_ids.length, hit_count: 0,
    precision_at_k: null, recall_at_k: null, reciprocal_rank_at_k: null, citations: o.report.pooled_citations,
  }))
  const report = await evaluationReplayReport(d, o)
  assert.equal(report.mode, 'manual_observation')
  if (report.mode !== 'manual_observation') assert.fail('wrong provenance')
  assert.equal(report.provider_verification, 'user_reported_unverified')
  assert.deepEqual(report.cases[0]!.rank, ['first', 'gold'])
  assert.deepEqual(report.cases[0]!.missing_relevant_ids, ['gold'])
  assert.equal(report.cases[0]!.citations[0]!.answer_quote, '🙂')
  assert.equal(report.cases[0]!.citations[0]!.support, 'unsupported')
  assert.equal(report.cases[1]!.rank, null)
  assert.equal(report.cases[1]!.missing_relevant_ids, null)
  assert.equal(report.cases[2]!.empty_successful_ranking, true)
  assert.equal(report.cases[2]!.missing_relevant_ids, null)
  await assert.rejects(evaluationReplayReport({ ...d, revision: 2 }, o))
})

test('evaluation download reauthorizes the record and discards a response after scope or selection changes', async t => {
  const ui = vueFixture(t)
  const { evaluationReplayReport, canReplayEvaluation } = await import('./evaluationReplay')
  let reads = 0, saved = 0, lost = 0, scopeCurrent = true
  const response = deferred<EvaluationResult<EvaluationObservation>>()
  const client = {
    get: async (id: string, rev: number) => {
      assert.equal(id, 'dataset')
      assert.equal(rev, 1)
      return { success: true, data: dataset() }
    },
    observation: () => {
      reads++
      return reads === 1 ? response.promise : Promise.reject({ status: 404 })
    },
  }
  const { vm } = ui.component(new URL('./EvaluationReplayExport.vue', import.meta.url), {
    '@/api/careerEvaluation': { careerEvaluationClient: () => client },
    '@/api/careerEvaluationRun': { careerEvaluationRunClient: () => assert.fail('wrong API') },
    './documents': { documentDownloads: () => ({ save: () => saved++, clear() {} }) },
    './evaluation': evalLogic,
    './evaluationReplay': { evaluationReplayReport, canReplayEvaluation },
    './state': evalState,
  }, {
    record: observation(), scope: { ensureCurrent: () => scopeCurrent }, disabled: false,
    onPrivateGone: () => lost++,
  })
  const pending = vm.download()
  await flush()
  assert.equal(reads, 1)
  scopeCurrent = false
  vm.$.props.disabled = true
  response.resolve({ success: true, data: observation() })
  await pending
  assert.equal(saved, 0)
  assert.equal(lost, 0)
  scopeCurrent = true
  vm.$.props.disabled = false
  await vm.download()
  assert.equal(reads, 2)
  assert.equal(saved, 0)
  assert.equal(lost, 1)
})

test('linked citation comparison pins the same run and digest and requires opposite arms',()=>{
 const a={...observation(),retrieval:{run_id:'r1',arm:'native' as const,payload_digest:'digest'}}
 const b={...a,retrieval:{...a.retrieval,arm:'openviking' as const}}
 assert.equal(comparable(a,b),true)
 assert.equal(comparable(a,observation()),false)
 assert.equal(comparable(a,{...b,retrieval:{...b.retrieval,run_id:'r2'}}),false)
 assert.equal(comparable(a,{...b,retrieval:{...b.retrieval,payload_digest:'other'}}),false)
 assert.equal(comparable(a,a),false)
})

test('saved model quote preview preserves codepoints and rejects changed evidence',async()=>{
 const {generatedReviewPreview}=await import('./evaluationGeneratedReview')
 const a={id:'answer',mode:'evaluation',status:'succeeded',model_id:'m',provider:'test',model_name:'test',destination:'',
  error_code:'',expires_at:'',delivery_may_have_occurred:true,messages:[],
  memory_evidence:[{evidence_id:'e',text:'甲🙂乙'}],
  output:{status:'answered',claims:[{text:'SYNTHETIC claim',citations:[{candidate_id:'c1',start:1,end:2,quote:'🙂'}]}]}
 } as const
 const input={...a,messages:[],memory_evidence:[...a.memory_evidence]}
 const v=generatedReviewPreview(input)
 assert.equal(v?.citations[0]?.quote,'🙂')
 assert.equal(v?.citations[0]?.evidenceId,'e')
 assert.equal(generatedReviewPreview({...input,memory_evidence:[{evidence_id:'e',text:'甲x乙'}]}),null)
 assert.equal(generatedReviewPreview({...input,status:'unknown'}),null)
})

test('generated review comparisons require the same paired attempt per reviewed case',()=>{
 const v={...observation(),retrieval:{run_id:'r',payload_digest:'hash',arm:'native' as const}}
 const generated={answer_id:'a',pair_id:'p',model_id:'m',model_name:'SYNTHETIC model',output_digest:'hash',status:'succeeded' as const}
 const base={...v,cases:[{...v.cases[0]!,generated_answer:generated}]}
 const second={...v,retrieval:{...v.retrieval,arm:'openviking' as const},cases:[{...base.cases[0]!,generated_answer:{...generated,answer_id:'b'}}]}
 assert.equal(comparable(base,second),true)
 assert.equal(comparable(base,{...second,cases:v.cases}),false)
 assert.equal(comparable(base,{...second,cases:[{...base.cases[0]!,generated_answer:{...generated,pair_id:'new'}}]}),false)
 const other={...v.cases[0]!,case_id:'unpaired',answer:''}
 assert.equal(comparable({...base,cases:[...base.cases,other]},
  {...second,cases:[...second.cases,{...other,answer:'SYNTHETIC manual answer'}]}),false)
})
