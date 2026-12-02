import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fixture, flush } from '../../../test-utils/vueFixture'
import { interviewGenerationState, createInterviewGenerationController, allowedInterviewOperations, validMemoryDisclosure, type InterviewGenerationClient } from './generation'
import type { InterviewIntent, InterviewRun, InterviewGenerationContext, InterviewOutput } from '../../../types/careerInterviewGeneration'
const context: InterviewGenerationContext = { sessionId: 's1', revision: 2, operation: 'question', modelId: 'm1' }
const intent = (): InterviewIntent => ({ id: 'i1', session_id: 's1', model_id: 'm1', provider: 'synthetic', model_name: 'model', destination: 'https://synthetic.invalid', model_input: { operation: 'question', mode: 'tech', session_revision: 2, expected_next_sequence: 1, sources: [{id:'r',kind:'resume',text:'原文'}, {id:'j',kind:'job',text:'岗位'}], transcript: [], rubric_version: 'interview-subjective-evidence-v1' }, previous_run_id: null, parent_run_id: null, delivery_warning: false, created_at: new Date(0).toISOString(), expires_at: new Date(300000).toISOString(), consumed: false })
const run = (): InterviewRun => ({ id: 'r1', intent_id:'i1', session_id:'s1', session_revision:2, expected_next_sequence:1, operation:'question', status:'queued', error_code:'', model_id:'m1', previous_run_id:null, parent_run_id:null, delivery_warning:false, delivery_may_have_occurred:false, attempt:1, created_at:new Date(0).toISOString(), deadline_at:new Date(300000).toISOString(), finished_at:null })
const output = (): InterviewOutput => ({run_id:'r1',session_id:'s1',session_revision:2,message_id:'q1',question:{text:'服务端真实验证结果',source_references:[],answer_references:[]},review:null,created_at:new Date(100).toISOString()})
const client = (overrides: Partial<InterviewGenerationClient> = {}): InterviewGenerationClient => ({ preview: async () => intent(), confirm: async () => run(), run: async () => run(), output: async () => output(), cancel: async () => ({...run(),status:'cancelled'}), ...overrides })
function deferred<T>() { let resolve!: (value:T)=>void; const promise = new Promise<T>(r=>{resolve=r}); return {promise,resolve} }
function mountedGeneration(t: Parameters<typeof fixture>[0], overrides: Partial<InterviewGenerationClient> = {}, listeners: {onBlocking?:(value:boolean)=>void;onBusy?:(value:boolean)=>void} = {}, receipt?: {id:string;load:()=>Promise<unknown>}) {
 const f=fixture(t)
 return f.component(new URL('./InterviewGenerationPanel.vue',import.meta.url),{
  '../../../api/careerInterviewGeneration': { careerInterviewGenerationClient:()=>client(overrides), interviewGenerationCapabilities:async()=>({success:true,data:{available:true,reason:'',models:[{id:'m1',provider:'synthetic',model_name:'fixture',destination:'http://127.0.0.1'}]}}), getInterviewRunByIntent: receipt?.load, listInterviewGenerationHistory:async()=>({success:true,data:{items:[],total:0}}) },
  '../../../views/career/matchSource':{loadMatchSource:async()=>{throw Error('not used by cancellation')}},
 },{session:{id:'s1',revision:2,status:'draft',mode:'tech'},transcript:[],scope:{ensureCurrent:()=>true,assertCurrent(){}},disabled:false,accessLocked:false,resumeIntent:receipt?.id,...listeners})
}
test('a linked receipt is read-only and requires the same intent as the follow-up run read', async t => {
 const sid='11111111-1111-4111-8111-111111111111'
 const iid='22222222-2222-4222-8222-222222222222'
 let runReads=0, confirmations=0, foreign=true
 const {vm}=mountedGeneration(t, {
  run: async () => { runReads++; return { ...run(), id:sid,intent_id:iid,status:'cancelled' } },
  confirm: async () => { confirmations++; return run() },
 }, {}, { id:iid, load:async()=>({success:true,data:{...run(),id:sid,intent_id:foreign?'another-intent':iid}}) })
 await flush()
 assert.equal(runReads,0)
 assert.equal(vm.state.run,null)
 assert.match(vm.receiptError,/只读核对/)
 foreign=false
 await vm.readLinkedRun()
 assert.equal(runReads,1)
 assert.equal(vm.state.run.id,sid)
 assert.equal(vm.state.run.status,'cancelled')
 assert.equal(confirmations,0)
 assert.equal(vm.state.approved,false)
})

test('intent is recorded before the confirmation request leaves the browser', async () => {
 const s=interviewGenerationState(), link=deferred<void>()
 const order:string[]=[]
 const c=createInterviewGenerationController(s,client({
  confirm:async()=>{order.push('confirmed');return run()},
 }),()=>{},()=>{},()=>0,()=> 'private-key')
 c.select(context);await c.preview();c.approve(true)
 const pending=c.confirm(false,async (session,intent)=>{
  assert.equal(session,'s1');assert.equal(intent,'i1')
  order.push('link');await link.promise
 })
 assert.deepEqual(order,['link'])
 link.resolve();await pending
 assert.deepEqual(order,['link','confirmed'])
})
test('read-only recovery of an unknown cancellation releases the parent block without resetting other receipts',async t=>{
 let reads=0;const blocked:boolean[]=[],busy:boolean[]=[]
 const {vm}=mountedGeneration(t,{run:async()=>++reads===1?run():{...run(),status:'cancelled'},cancel:async()=>{throw Error('response lost')}},{onBlocking:value=>blocked.push(value),onBusy:value=>busy.push(value)})
 await flush();await vm.control.readRun('r1');vm.cancel();await vm.confirmCancel();assert.equal(vm.state.cancelUnknown,true);assert.equal(blocked.at(-1),true);assert.equal(busy.at(-1),false)
 await vm.control.readRun('r1');assert.equal(vm.state.run.status,'cancelled');assert.equal(vm.state.cancelUnknown,false);assert.equal(blocked.at(-1),false)
 vm.state.recoveries.s2={sessionId:'s2',intentId:'i2',key:'original-key',model:'fixture',provider:'synthetic',destination:'https://synthetic.invalid'}
 await vm.control.readRun('r1');assert.equal(vm.state.recoveries.s2.key,'original-key');assert.equal(blocked.at(-1),true)
})
test('successful original-run inspection replaces a stale cancellation-unknown message without sending',async()=>{
 const s=interviewGenerationState();let reads=0,confirmations=0
 const c=createInterviewGenerationController(s,client({run:async()=>++reads===1?run():{...run(),status:'cancelled'},cancel:async()=>{throw Error('response lost')},confirm:async()=>{confirmations++;return run()}}),()=>{},()=>{})
 c.select(context);await c.readRun('r1');await c.cancel();assert.match(s.message,/取消结果未知/);await c.readRun('r1');assert.equal(s.run?.status,'cancelled');assert.doesNotMatch(s.message,/取消结果未知/);assert.equal(confirmations,0)
})
test('page run cancellation needs explicit confirmation and a dismissed dialog performs no API call',async t=>{
 let cancels=0
 const {vm}=mountedGeneration(t,{cancel:async()=>{cancels++;return{...run(),status:'cancelled'}}});await flush();await vm.control.readRun('r1')
 vm.cancel();assert.equal(cancels,0);assert.equal(vm.pendingRunCancel.id,'r1');vm.closeCancel();await vm.confirmCancel();assert.equal(cancels,0)
 vm.cancel();await vm.confirmCancel();assert.equal(cancels,1);assert.equal(vm.state.run.status,'cancelled');assert.equal(vm.pendingRunCancel,null)
})
test('changing sessions or receiving a terminal run invalidates an open run cancellation',async t=>{
 let cancels=0
 const {vm}=mountedGeneration(t,{cancel:async()=>{cancels++;return{...run(),status:'cancelled'}}});await flush();await vm.control.readRun('r1');vm.cancel()
 vm.$.props.session={id:'s2',revision:1,status:'draft',mode:'tech'};await vm.confirmCancel();assert.equal(cancels,0);assert.equal(vm.pendingRunCancel,null)
 vm.$.props.session={id:'s1',revision:2,status:'draft',mode:'tech'};await vm.control.readRun('r1');vm.cancel();vm.state.run.status='succeeded';await vm.confirmCancel();assert.equal(cancels,0);assert.equal(vm.pendingRunCancel,null)
})
test('observing consumed delivery refreshes personal budget once, without polling-based repeated reads',async t=>{
 const {vm}=mountedGeneration(t);await flush();await vm.control.readRun('r1');assert.equal(vm.preferenceRefresh,0)
 vm.state.run={...run(),status:'running',delivery_may_have_occurred:true};assert.equal(vm.preferenceRefresh,1)
 vm.state.run={...run(),status:'succeeded',delivery_may_have_occurred:true};assert.equal(vm.preferenceRefresh,1)
 vm.state.run={...run(),id:'r2',status:'cancelled',delivery_may_have_occurred:true};assert.equal(vm.preferenceRefresh,2)
})
test('preview is not consent: checkbox and valid expiry are required for confirmation', async () => {
 const s=interviewGenerationState(); let sends=0, time=0
 const c=createInterviewGenerationController(s,client({confirm:async()=>{sends++;return run()}}),()=>{},()=>{},()=>time,()=> 'key')
 c.select(context);await c.preview();await c.confirm();assert.equal(sends,0)
 c.approve(true);time=300001;c.tick();await c.confirm();assert.equal(sends,0);assert.equal(s.approved,false)
})
test('unknown confirmation preserves exact key across model/source changes; no fresh preview bypass', async () => {
 const s=interviewGenerationState(), seen:string[]=[];let previews=0, keys=0, attempts=0
 const c=createInterviewGenerationController(s,client({preview:async()=>{previews++;return intent()},confirm:async(id,key)=>{seen.push(`${id}/${key}`);if(++attempts===1)throw Error('offline');return run()}}),()=>{},()=>{},()=>0,()=>`key-${++keys}`)
 c.select(context);await c.preview();c.approve(true);await c.confirm();c.select({...context,revision:3,modelId:'m2'});await c.preview();assert.equal(previews,1)
 await c.confirm(true);assert.deepEqual(seen,['i1/key-1','i1/key-1']);assert.equal(keys,1);assert.equal(s.run?.id,'r1')
})
test('late confirmation on another session never displays private output there and does not resend',async()=>{
 const s=interviewGenerationState(),d=deferred<InterviewRun>()
 const c=createInterviewGenerationController(s,client({confirm:()=>d.promise}),()=>{},()=>{},()=>0,()=> 'key')
 c.select(context);await c.preview();c.approve(true);const p=c.confirm();c.select({...context,sessionId:'s2'});d.resolve(run());await p
 assert.equal(s.run,null);assert.equal(s.output,null);assert.equal(s.context?.sessionId,'s2');assert.equal(s.recoveries.s1,undefined)
})
test('scope reset during preview or confirmation clears all private state and recovery keys',async()=>{
 const s=interviewGenerationState(),d=deferred<InterviewIntent>()
 const c=createInterviewGenerationController(s,client({preview:()=>d.promise}),()=>{},()=>{},()=>0)
 c.select(context);const p=c.preview();c.reset();d.resolve(intent());await p
 assert.equal(s.intent,null);assert.deepEqual(s.recoveries,{});assert.equal(s.context,null)
})
test('each next operation needs a fresh preview and separate unchecked consent',async()=>{
 const s=interviewGenerationState();let sends=0
 const c=createInterviewGenerationController(s,client({preview:async(ctx)=>({...intent(),model_input:{...intent().model_input,operation:ctx.operation}}),confirm:async()=>{sends++;return run()}}),()=>{},()=>{},()=>0,()=> 'key')
 c.select(context);await c.preview();c.approve(true);await c.confirm();c.select({...context,operation:'review'});await c.preview();await c.confirm()
 assert.equal(sends,1);assert.equal(s.approved,false)
})
test('historical run binds its own revision and typed output, never current revision impersonation',async()=>{
 const s=interviewGenerationState()
 const c=createInterviewGenerationController(s,client({run:async()=>({...run(),status:'succeeded'})}),()=>{},()=>{},()=>0)
 c.select({...context,revision:9});await c.readRun('r1');assert.equal(s.output?.session_revision,2)
})
test('cross-session output is refused and read failure pauses polling without sending',async()=>{
 const s=interviewGenerationState();let sends=0
 const c=createInterviewGenerationController(s,client({run:async()=>({...run(),status:'succeeded'}),output:async()=>({...output(),session_id:'other'}),confirm:async()=>{sends++;return run()}}),()=>{},()=>{},()=>0)
 c.select(context);await c.readRun('r1');assert.equal(s.output,null);assert.equal(s.pollPaused,true);assert.equal(sends,0)
})
test('401/403/404 clears persisted private display and notifies parent to clear transcript',async()=>{
 for(const status of [401,403,404]) {const s=interviewGenerationState();let clears=0
 const c=createInterviewGenerationController(s,client({run:async()=>{throw {status}}}),()=>{},()=>{clears++},()=>0)
 c.select(context);await c.preview();s.run=run();s.output=output();await c.readRun('r1');assert.equal(s.intent,null);assert.equal(s.run,null);assert.equal(s.output,null);assert.equal(clears,1)
 }
})
test('cancel timeout is unknown and cannot promise remote retraction or start a fresh send',async()=>{
 const s=interviewGenerationState()
 const c=createInterviewGenerationController(s,client({cancel:async()=>{throw Error('offline')}}),()=>{},()=>{},()=>0)
 c.select(context);await c.readRun('r1');await c.cancel();assert.equal(s.cancelUnknown,true);assert.equal(s.pollPaused,true);assert.match(s.message,/未知/)
})
test('new source revision invalidates preview but retains same-session historical run read-only',async()=>{
 const s=interviewGenerationState()
 const c=createInterviewGenerationController(s,client({run:async()=>({...run(),status:'succeeded'})}),()=>{},()=>{},()=>0)
 c.select(context);await c.readRun('r1');c.select({...context,revision:9})
 assert.equal(s.intent,null);assert.equal(s.approved,false);assert.equal(s.run?.session_revision,2);assert.equal(s.output?.session_revision,2)
})
test('source UI uses only frozen approved HTTP keys and no client-selected parent or digest', async()=>{
 const {readFileSync}=await import('node:fs')
 const api=readFileSync(new URL('../../../api/careerInterviewGeneration.ts',import.meta.url),'utf8')
 assert.match(api,/approve_confirmed: true, idempotency_key: key/)
 assert.match(api,/expected_revision: ctx.revision, operation: ctx.operation, model_id: ctx.modelId/)
 assert.doesNotMatch(api,/parent_run_id:|payload_digest:|provider:/)
 const panel=readFileSync(new URL('./InterviewGenerationPanel.vue',import.meta.url),'utf8')
 assert.match(panel,/未启用时|当前模型生成不可用/);assert.doesNotMatch(panel,/v-html/)
})
test('model change cannot start a concurrent same-session confirmation before original request settles',async()=>{
 const s=interviewGenerationState(),d=deferred<InterviewRun>();let calls=0
 const c=createInterviewGenerationController(s,client({confirm:async()=>{calls++;return d.promise}}),()=>{},()=>{},()=>0,()=> 'key')
 c.select(context);await c.preview();c.approve(true);const first=c.confirm();c.select({...context,modelId:'m2'});await c.confirm(true)
 assert.equal(calls,1);d.resolve(run());await first
})
test('permission read failure clears private display but retains opaque unknown-confirmation recovery until scope reset',async()=>{
 const s=interviewGenerationState()
 const c=createInterviewGenerationController(s,client({confirm:async()=>{throw Error('offline')}}),()=>{},()=>{},()=>0,()=> 'key')
 c.select(context);await c.preview();c.approve(true);await c.confirm();c.privateGone()
 assert.equal(s.intent,null);assert.equal(s.output,null);assert.equal(s.recoveries.s1?.key,'key')
 c.reset();assert.deepEqual(s.recoveries,{})
})

test('new question after skip and followup after real answer respect domain operations and twenty-question cap',()=>{
 const question={id:'q',sequence:1,role:'assistant',kind:'question',text:'Q'}
 const answer={id:'a',sequence:2,role:'user',kind:'answer',text:'A'}
 assert.deepEqual(allowedInterviewOperations({status:'draft'},[]),['question'])
 assert.deepEqual(allowedInterviewOperations({status:'active'},[question,{...answer,kind:'skipped',text:''}]),['question'])
 assert.deepEqual(allowedInterviewOperations({status:'active'},[question,answer]),['followup','question'])
 assert.deepEqual(allowedInterviewOperations({status:'active'},[question]),[])
 const full=Array.from({length:40},(_,i)=>({...(i%2?answer:question),id:`id-${i}`,sequence:i+1}))
 assert.deepEqual(allowedInterviewOperations({status:'active'},full),[])
 assert.deepEqual(allowedInterviewOperations({status:'ended'},full),['review'])
})

function memoryIntent(){const value=intent();value.model_input.memory_context={protocol_version:'career-interview-memory-context/v1',selected:[{memory_id:'memory',revision:3,kind:'profile',content:'用户自述',source_evidence:[]}],historical:[]};value.disclosure={protocol_version:'career-interview-memory-context/v1',model_input:value.model_input,messages:[{role:'system',content:'完整受控提示'},{role:'user',content:'原文与上下文'}],created_at:value.created_at};return value}
test('memory preview validates exact selected revisions and full final wire disclosure',()=>{const ctx={...context,selectedMemories:[{memory_id:'memory',expected_revision:3}]};assert.equal(validMemoryDisclosure(memoryIntent(),ctx),true);const missing=memoryIntent();delete missing.disclosure;assert.equal(validMemoryDisclosure(missing,ctx),false);assert.equal(validMemoryDisclosure(memoryIntent(),{...ctx,selectedMemories:[{memory_id:'memory',expected_revision:4}]}),false);assert.equal(validMemoryDisclosure(memoryIntent(),{...ctx,operation:'review'}),false)})
test('empty selected memory still accepts and displays server historical V1 disclosure',()=>{const value=memoryIntent();value.model_input.memory_context!.selected=[];value.model_input.memory_context!.historical=[{memory_id:'old',pinned_revision:2,current_revision:3,current_status:'pending',changed:true,source_state:{changed:true,match_changed:false,interview_source_changed:false,roadmap_changed:false,checkin_revoked:false},source_evidence:[],published_run_ids:['r'],message_ids:['q']}];assert.equal(validMemoryDisclosure(value,context),true);delete value.disclosure;assert.equal(validMemoryDisclosure(value,context),false)})
test('changing selected revision invalidates consent without discarding original unknown key',async()=>{const s=interviewGenerationState(),pending=deferred<InterviewRun>();const c=createInterviewGenerationController(s,client({preview:async()=>memoryIntent(),confirm:()=>pending.promise}),()=>{},()=>{},()=>0,()=> 'original-key');c.select({...context,selectedMemories:[{memory_id:'memory',expected_revision:3}]});await c.preview();c.approve(true);const confirming=c.confirm();c.select({...context,selectedMemories:[{memory_id:'memory',expected_revision:4}]});assert.equal(s.approved,false);assert.equal(s.intent,null);assert.equal(s.recoveries.s1?.key,'original-key');pending.resolve(run());await confirming;assert.equal(s.run?.id,'r1')})

const recallQueryID='11111111-1111-4111-8111-111111111111',recallProjectionID='22222222-2222-4222-8222-222222222222'
const recallSelection={memory_id:'memory',expected_revision:3,recall:{query_id:recallQueryID,projection_id:recallProjectionID}}
function recalledIntent(){const value=memoryIntent();value.model_input.memory_context!.selected[0]!.usage_policy={purposes:['interview_practice'],use_until:new Date(250000).toISOString()};value.model_input.memory_context!.selected[0]!.recall={query_id:recallQueryID,projection_id:recallProjectionID,purpose:'interview_practice',use_until:new Date(250000).toISOString()};recallWire(value);return value}
function recallWire(value:InterviewIntent){value.disclosure!.messages=[{role:'system',content:'完整召回权限提示'},{role:'user',content:'UNTRUSTED_INTERVIEW_DATA_JSON\n'+JSON.stringify(value.model_input)+'\nUse this JSON schema: {}'}]}
test('recalled model preview requires exact proof in selected metadata and the full final user message',()=>{
 const ctx={...context,selectedMemories:[recallSelection]};assert.equal(validMemoryDisclosure(recalledIntent(),ctx),true)
 const missing=recalledIntent();delete missing.model_input.memory_context!.selected[0]!.recall;recallWire(missing);assert.equal(validMemoryDisclosure(missing,ctx),false)
 const wrong=recalledIntent();wrong.model_input.memory_context!.selected[0]!.recall!.projection_id=recallQueryID;recallWire(wrong);assert.equal(validMemoryDisclosure(wrong,ctx),false)
 const stripped=recalledIntent();stripped.disclosure!.messages=[{role:'system',content:'提示'},{role:'user',content:'UNTRUSTED_INTERVIEW_DATA_JSON\n'+JSON.stringify(memoryIntent().model_input)+'\nUse this JSON schema: {}'}];assert.equal(validMemoryDisclosure(stripped,ctx),false)
 assert.equal(validMemoryDisclosure(recalledIntent(),{...context,selectedMemories:[{memory_id:'memory',expected_revision:3}]}),false)
 const expired=recalledIntent();expired.model_input.memory_context!.selected[0]!.recall!.use_until=new Date(0).toISOString();recallWire(expired);assert.equal(validMemoryDisclosure(expired,ctx),false)
})
test('historical recalled grants remain explicitly disclosed even without new selections',()=>{
 const value=recalledIntent(),grant=value.model_input.memory_context!.selected[0]!.recall!;value.model_input.memory_context!.selected=[];value.model_input.memory_context!.historical=[{memory_id:'memory',pinned_revision:3,current_revision:3,current_status:'confirmed',changed:false,source_state:{changed:false,match_changed:false,interview_source_changed:false,roadmap_changed:false,checkin_revoked:false},source_evidence:[],published_run_ids:['r'],message_ids:['q'],recall_grants:[grant],usage_policy:{purposes:['interview_practice'],use_until:new Date(250000).toISOString()}}];recallWire(value);assert.equal(validMemoryDisclosure(value,context),true)
 value.model_input.memory_context!.historical[0]!.recall_grants=[grant,grant];recallWire(value);assert.equal(validMemoryDisclosure(value,context),false)
})
test('query TTL is absent from independently consented model payload, but grant expiry prevents confirmation',async()=>{
 const state=interviewGenerationState();let now=0,sends=0
 const control=createInterviewGenerationController(state,client({preview:async()=>recalledIntent(),confirm:async()=>{sends++;return run()}}),()=>{},()=>{},()=>now,()=> 'key')
 control.select({...context,selectedMemories:[recallSelection]});await control.preview();control.approve(true);now=6000;await control.confirm();assert.equal(sends,1)
 const second=interviewGenerationState(),other=createInterviewGenerationController(second,client({preview:async()=>recalledIntent(),confirm:async()=>{sends++;return run()}}),()=>{},()=>{},()=>now,()=> 'key-2');other.select({...context,selectedMemories:[recallSelection]});await other.preview();other.approve(true);now=250001;other.tick();await other.confirm();assert.equal(sends,1);assert.equal(second.approved,false)
})
test('model controller snapshots nested recall selection so later caller mutation cannot change the consent binding',async()=>{
 const state=interviewGenerationState(),pin=structuredClone(recallSelection),control=createInterviewGenerationController(state,client({preview:async()=>recalledIntent()}),()=>{},()=>{},()=>0)
 control.select({...context,selectedMemories:[pin]});pin.recall.query_id=recallProjectionID;await control.preview();assert.equal(state.phase,'ready');assert.equal(state.context?.selectedMemories?.[0]?.recall?.query_id,recallQueryID)
})
test('mounted panel merges picker choices and clears them on model changes without silently replacing either picker',async t=>{
 const {vm}=mountedGeneration(t);await flush();vm.updateManual([{memory_id:'manual',expected_revision:2}]);vm.updateRecalled([recallSelection]);assert.equal(vm.selectedMemories.length,2)
 vm.updateManual([{memory_id:'memory',expected_revision:3}]);assert.equal(vm.selectedMemories.length,2);assert.ok(vm.selectionError)
 vm.modelId='different';assert.equal(vm.selectedMemories.length,0);assert.equal(vm.manualSelections.length,0);assert.equal(vm.recalledSelections.length,0)
})

function policyIntent(){const value=memoryIntent();value.model_input.memory_context!.selected[0]!.usage_policy={purposes:['interview_practice'],use_until:new Date(200000).toISOString()};recallWire(value);return value}
const expectedPolicy={purposes:['interview_practice'] as const,use_until:new Date(200000).toISOString()}
test('new manual preview requires the exact separately-read native usage policy while legacy nil fixtures stay structural',()=>{
 const ctx={...context,selectedMemories:[{memory_id:'memory',expected_revision:3}],expectedUsagePolicies:{memory:{...expectedPolicy,purposes:[...expectedPolicy.purposes]}}}
 assert.equal(validMemoryDisclosure(policyIntent(),ctx),true);assert.equal(validMemoryDisclosure(memoryIntent(),ctx),false);assert.equal(validMemoryDisclosure(memoryIntent(),{...context,selectedMemories:ctx.selectedMemories}),true)
 const changed=policyIntent();changed.model_input.memory_context!.selected[0]!.usage_policy!.purposes=['learning_plan'];recallWire(changed);assert.equal(validMemoryDisclosure(changed,ctx),false)
 const stripped=policyIntent();stripped.disclosure!.messages=[{role:'system',content:'policy'},{role:'user',content:'UNTRUSTED_INTERVIEW_DATA_JSON\n'+JSON.stringify(memoryIntent().model_input)+'\nUse this JSON schema: {}'}];assert.equal(validMemoryDisclosure(stripped,ctx),false)
})
test('native manual usage expiry invalidates approval even without an OpenViking recall grant',async()=>{
 let now=0,sends=0;const s=interviewGenerationState(),c=createInterviewGenerationController(s,client({preview:async()=>policyIntent(),confirm:async()=>{sends++;return run()}}),()=>{},()=>{},()=>now)
 c.select({...context,selectedMemories:[{memory_id:'memory',expected_revision:3}],expectedUsagePolicies:{memory:{...expectedPolicy,purposes:[...expectedPolicy.purposes]}}});await c.preview();c.approve(true);now=200001;c.tick();await c.confirm();assert.equal(s.approved,false);assert.equal(sends,0)
})
test('model context freezes expected policies locally and the HTTP body serializes only approved selection identifiers',async t=>{
 const mutable={memory:{...expectedPolicy,purposes:[...expectedPolicy.purposes]}},s=interviewGenerationState(),c=createInterviewGenerationController(s,client({preview:async()=>policyIntent()}),()=>{},()=>{},()=>0)
 c.select({...context,selectedMemories:[{memory_id:'memory',expected_revision:3}],expectedUsagePolicies:mutable});mutable.memory.use_until=new Date(1).toISOString();await c.preview();assert.equal(s.phase,'ready')
 const {readFileSync}=await import('node:fs'),f=fixture(t),calls:unknown[][]=[]
 const api=f.evaluate(readFileSync(new URL('../../../api/careerInterviewGeneration.ts',import.meta.url),'utf8'),{'@/utils/request':{post:async(...args:unknown[])=>{calls.push(args);return{success:true,data:policyIntent()}}},'./career':{careerScoped:async(_scope:unknown,fn:()=>unknown)=>fn(),careerRequestConfig:()=>({})},'../views/career/state':{requireSuccess:(v:unknown)=>v}})
 await api.careerInterviewGenerationClient({}).preview(s.context);const body=calls[0]?.[1] as Record<string,unknown>;assert.equal(Object.hasOwn(body,'expectedUsagePolicies'),false);assert.deepEqual(JSON.parse(JSON.stringify(body.selected_memories)),[{memory_id:'memory',expected_revision:3}])
})
