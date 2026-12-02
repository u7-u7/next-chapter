import assert from 'node:assert/strict'
import test from 'node:test'
import {fixture,flush} from '../../test-utils/vueFixture'
import {createCareerScopeGuard} from './scope'
import * as research from './researchKnowledge'
import * as knowledge from './knowledgeEvidence'
import * as vector from './vectorKnowledge'
import * as state from './state'
import * as extraction from './extraction'
import {textDigest} from './structure'
import type {KnowledgeSource,KnowledgeHit} from '../../types/careerKnowledge'
import type {ResearchAction,ResearchCandidate,ResearchInput,ResearchStart,ResearchStepView,ResearchView,ResearchSummary} from '../../types/careerResearch'
import type {PreferencePage} from '../../types/careerPreferences'
import type {VectorQueryPreview} from '../../types/careerVectors'
const success=<T>(data:T)=>({success:true,data})
const ids=['11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444','55555555-5555-4555-8555-555555555555','66666666-6666-4666-8666-666666666666','77777777-7777-4777-8777-777777777777']
async function data(queryIDs:string[]=[]){
 const original='合成 quasar 未负责上线。😀é',hash=await textDigest(original),basis={document_id:ids[1],version_id:ids[2],document_kind:'job' as const,source_sha256:hash,text_sha256:hash,source_provenance:'provided_job_text' as const,extraction_run_id:null,parser_version:null,schema_version:'career-structure-v1',ruleset_version:'literal-sections-v1'}
 const row:KnowledgeSource={policy_id:ids[0],generation:1,status:'active',authority:'authorized',index_state:'published',source:basis,title:'合成研究材料',chunk_count:1,search_blocked:false,created_at:''}
 const full:KnowledgeHit={policy_id:ids[0],generation:1,source:basis,score:1,evidence:{start:0,end:Array.from(original).length,quote:original,quote_sha256:hash,coverage:'unknown',locators:[]}}
 const sub:KnowledgeHit={...full,evidence:{start:3,end:9,quote:'quasar',quote_sha256:await textDigest('quasar'),coverage:'unknown',locators:[]}}
 const start:ResearchStart={question:'合成 quasar 的资料是什么？',model_id:'model',selections:[{policy_id:ids[0],generation:1}],query_ids:[...queryIDs]}
 const now=Date.now(),created:ResearchView={...start,id:ids[3],status:'open',revision:1,head_step_id:null,created_at:new Date(now).toISOString(),updated_at:new Date(now).toISOString(),steps:[],head:null,citations:[]}
 const candidates:ResearchCandidate[]=[{id:'c1',source:1,kind:'job',start:0,end:full.evidence.end,text:original},{id:'c2',source:1,kind:'job',start:3,end:9,text:'quasar'}]
 const tools=[{name:'career_read_private_range',description:'合成原文读取',parameters:{}},{name:'career_search_private_sources',description:'合成私有检索',parameters:{}}]
 if(queryIDs.length)tools.push({name:'career_read_confirmed_query',description:'合成已有查询重读',parameters:{}})
 const previews:ResearchView[]=[],done:ResearchView[]=[]
 let previous=created
 for(let number=1;number<=3;number++){
  const observations:ResearchInput['observations']=number===1?[]:[{step:1,tool:'career_search_private_sources',arguments:{query:'quasar',limit:2},outcome:'success',candidate_ids:['c1']}]
  if(number===3)observations.push({step:2,tool:'career_read_private_range',arguments:{source:1,start:3,end:9},outcome:'success',candidate_ids:['c2']})
  const input:ResearchInput={version:'private-knowledge-research-v1',question:start.question,step:number,max_steps:8,sources:[{source:1,kind:'job',runes:Array.from(original).length}],query_count:queryIDs.length,tools,observations,candidates:candidates.slice(0,number-1)}
  const raw=JSON.stringify(input),time=new Date(now+number*2000).toISOString()
  const head:ResearchStepView={id:ids[number+3],number,session_revision:previous.revision+1,status:'awaiting_consent',error_code:'',outcome:'',delivery_may_have_occurred:false,created_at:time,expires_at:new Date(Date.parse(time)+300000).toISOString(),completed_at:null,output:null,observed:null,model_id:'model',provider:'synthetic',model_name:'synthetic',destination:'https://synthetic.example',messages:[{role:'system',content:'合成系统规则，不代表真实模型质量。'},{role:'user',content:'UNTRUSTED_PRIVATE_RESEARCH_JSON\n'+raw+'\nUse this JSON schema: {}'}],payload_digest:await textDigest(raw),evidence_digest:'a'.repeat(64),protocol_digest:'b'.repeat(64)}
  const preview:ResearchView={...previous,revision:head.session_revision,updated_at:time,head_step_id:head.id,steps:[...previous.steps,head],head};previews.push(preview)
  const action:ResearchAction=number===1?{action:'tool',tool:'career_search_private_sources',arguments:{query:'quasar',limit:2}}:number===2?{action:'tool',tool:'career_read_private_range',arguments:{source:1,start:3,end:9}}:{action:'final',answer:{status:'answered',claims:[{text:'合成资料包含 quasar；未核验实际经历。',citations:[{candidate_id:'c2',start:3,end:9,quote:'quasar'}]}]}}
  const saved:ResearchStepView={...head,status:'succeeded',delivery_may_have_occurred:true,completed_at:new Date(Date.parse(time)+1000).toISOString(),output:action,outcome:number===3?'':'success',observed:number===3?null:[{source:1,citation:number===1?full:sub}]}
  previous={...preview,revision:preview.revision+1,status:number===3?'answered':'open',updated_at:saved.completed_at??time,head:saved,steps:[...previous.steps,saved],citations:number===3?[sub]:[]};done.push(previous)
 }
 const summary=(v:ResearchView):ResearchSummary=>({id:v.id,question:v.question,model_id:v.model_id,status:v.status,revision:v.revision,head_step_id:v.head_step_id,created_at:v.created_at,updated_at:v.updated_at})
 return{row,full,sub,start,created,previews,done,summary,model:{id:'model',provider:'synthetic',model_name:'synthetic',destination:'https://synthetic.example'}}
}
function savedPreferences(id=''):PreferencePage{return{preferences:{revision:1,preferred_chat_model_id:id,allow_model_transmission:false,allow_interview_memory:false,daily_model_call_limit:1,created_at:'',updated_at:''},usage:{utc_date:'2026-11-19',reserved_requests:0,remaining_requests:1},models:[],models_available:true}}
function setup(t:Parameters<typeof fixture>[0],d:Awaited<ReturnType<typeof data>>,overrides:Record<string,unknown>={},queryRows:VectorQueryPreview[]=[],preferenceGet=async(_signal:AbortSignal)=>success(savedPreferences())){
 const token='test.'+Buffer.from(JSON.stringify({user_id:'research-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature',values=new Map([['weknora_user',JSON.stringify({id:'research-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(k:string)=>values.get(k)??null,setItem:(k:string,v:string)=>values.set(k,v),removeItem:(k:string)=>{values.delete(k)}}
 const f=fixture(t,storage);let clear=()=>{},leave=()=>true;const scope=createCareerScopeGuard(storage,()=>clear())
 const client={capabilities:async()=>success({available:true,reason:'ready',models:[d.model],max_steps:8}),create:async()=>success(d.created),preview:async(_id:string,rev:number)=>success(d.previews[(rev-1)/2]),send:async(_id:string,id:string)=>success(d.done.find(v=>v.head?.id===id)),view:async()=>success(d.done[2]),resume:async()=>success(d.done[1]),recent:async()=>success([d.summary(d.done[2])]),step:async(_id:string,id:string)=>success(d.done.flatMap(v=>v.steps).find(s=>s.id===id)),cancel:async()=>success({...d.previews[0],status:'cancelled',revision:3,head:{...d.previews[0].head,status:'cancelled',error_code:'cancelled',delivery_may_have_occurred:true,completed_at:d.done[0].updated_at},steps:[{...d.previews[0].head,status:'cancelled',error_code:'cancelled',delivery_may_have_occurred:true,completed_at:d.done[0].updated_at}]}),remove:async()=>success({deleted:true}),...overrides}
 const c=f.component(new URL('./CareerResearchKnowledge.vue',import.meta.url),{'@/api/careerResearch':{careerResearchClient:()=>client},'@/api/careerPreferences':{careerPreferencesClient:()=>({get:preferenceGet})},'@/api/careerVectors':{careerVectorsClient:()=>({recent:async()=>success(queryRows)})},'./researchKnowledge':research,'./knowledgeEvidence':knowledge,'./vectorKnowledge':vector,'./state':state,'./extraction':extraction,'vue-router':{onBeforeRouteLeave:(fn:()=>boolean)=>{leave=fn}}},{scope,rows:[d.row],listValid:true,locked:false})
 clear=c.vm.clearPrivate;return{...f,...c,scope,values,client,leave:()=>leave()}
}
async function start(f:ReturnType<typeof setup>,d:Awaited<ReturnType<typeof data>>){await flush();f.vm.model='model';f.vm.question=d.start.question;f.vm.selected=[ids[0]];await f.vm.create();await f.vm.preview()}
test('research validates real ordered observations and a final c2 subquote without remapping it to c1',async()=>{
 const d=await data();assert.equal(await research.researchViewValid(d.created,[d.row],d.start),true)
 for(let i=0;i<3;i++){assert.equal(await research.researchViewValid(d.previews[i],[d.row],d.start,i?d.done[i-1]:d.created),true,`preview${i}`);assert.equal(await research.researchViewValid(d.done[i],[d.row],d.start,d.previews[i]),true,`done${i}`)}
})
test('research prefills only a saved default allowed by its own capability list',async t=>{
 const d=await data()
 let sends=0,creates=0
 const overrides={create:async()=>{creates++;return success(d.created)},send:async()=>{sends++;return success(d.done[0])}}
 let preferred=d.model.id
 const f=setup(t,d,overrides,[],async()=>success(savedPreferences(preferred)))
 await flush()
 assert.equal(f.vm.model,d.model.id)
 assert.equal(f.vm.canCreate,false)
 assert.equal(creates+sends,0)
 preferred='other-operation'
 f.vm.model=''
 await f.vm.loadCapabilities()
 await flush()
 assert.equal(f.vm.model,'')
})

test('explicitly clearing the research model wins over a delayed saved preference',async t=>{
 const d=await data()
 let finish:(value:ReturnType<typeof success<PreferencePage>>)=>void=()=>{}
 const f=setup(t,d,{},[],async()=>new Promise(resolve=>{finish=resolve}))
 await flush()
 f.vm.model=''
 f.vm.chooseModel()
 finish(success(savedPreferences(d.model.id)))
 await flush()
 assert.equal(f.vm.model,'')
})
test('research starts and previews without sending; every new evidence turn needs another approval',async t=>{
 const d=await data();let sends=0;const f=setup(t,d,{send:async(_id:string,id:string)=>{sends++;return success(d.done.find(v=>v.head?.id===id))}});await start(f,d);assert.equal(sends,0)
 for(let i=0;i<3;i++){await f.vm.send();assert.equal(sends,i);f.vm.approved=true;await f.vm.send();assert.equal(sends,i+1);assert.equal(f.vm.approved,false);assert.equal(f.vm.view.revision,d.done[i].revision);if(i<2)await f.vm.preview()}
 assert.equal(f.vm.view.status,'answered');assert.equal(f.vm.claimCitations(0)[0].evidence.quote,'quasar')
})
test('research rejects changed model messages, forged observations, unknown tool and Unicode-shifted final evidence',async()=>{
 const d=await data()
 for(const change of ['message','observation','tool','range','hash','extra-citation','foreign-source']){const v=structuredClone(d.done[2]);switch(change){case 'message':if(v.head)v.head.messages[1].content+=' changed';break;case 'observation':if(v.steps[0].observed)v.steps[0].observed[0].citation.evidence.quote='forged';break;case 'tool':if(v.steps[0].output?.action==='tool')v.steps[0].output.tool='shell';break;case 'range':if(v.head?.output?.action==='final')v.head.output.answer.claims[0].citations[0].start=4;break;case 'hash':v.citations[0].evidence.quote_sha256='f'.repeat(64);break;case 'extra-citation':v.citations.push(d.sub);break;case 'foreign-source':v.selections[0].policy_id=ids[2];break}assert.equal(await research.researchViewValid(v,[d.row]),false,change)}
})
test('uncertain creation cannot retry automatically and reconciles a matching recent record',async t=>{
 const d=await data();let creates=0;const f=setup(t,d,{create:async()=>{creates++;throw {status:503}},recent:async()=>success([d.summary(d.created)]),view:async()=>success(d.created)});await flush();f.vm.model='model';f.vm.selected=[ids[0]];f.vm.question=d.start.question;await f.vm.create();assert.equal(f.vm.createUnknown,true);await f.vm.create();assert.equal(creates,1);await f.vm.loadRecent();await f.vm.openRecent(f.vm.recent[0]);assert.equal(f.vm.view.id,d.created.id);assert.equal(creates,1)
})
test('uncertain send freezes confirmation and GET alone reconciles the original session',async t=>{
 const d=await data();let sends=0,reads=0;const f=setup(t,d,{send:async()=>{sends++;throw {status:503}},view:async()=>{reads++;return success(d.done[0])}});await start(f,d);f.vm.approved=true;await f.vm.send();assert.equal(f.vm.unknown,true);assert.equal(f.vm.sessionID,d.created.id);assert.equal(f.vm.view,null);await f.vm.send();assert.equal(sends,1);await f.vm.read();assert.equal(reads,1);assert.equal(f.vm.view.status,'open');assert.equal(sends,1)
})
test('cancelling while sending fences a delayed completion without restoring a live session',async t=>{
 const d=await data();let resolve:((v:unknown)=>void)|undefined;const f=setup(t,d,{send:async()=>new Promise(r=>{resolve=r})});await start(f,d);f.vm.approved=true;const sending=f.vm.send();assert.equal(f.vm.sending,true);await f.vm.cancel();assert.equal(f.vm.view.status,'cancelled');resolve?.(success(d.done[0]));await sending;assert.equal(f.vm.view.status,'cancelled')
})
test('scope invalidation erases private state and ignores delayed research results',async t=>{
 const d=await data();let resolve:((v:unknown)=>void)|undefined;const f=setup(t,d,{send:async()=>new Promise(r=>{resolve=r})});await start(f,d);f.vm.approved=true;const sending=f.vm.send();f.scope.invalidate();assert.equal(f.vm.question,'');assert.equal(f.vm.view,null);assert.equal(f.vm.sessionID,'');assert.equal(f.leave(),true);resolve?.(success(d.done[0]));await sending;assert.equal(f.vm.view,null)
})
test('local resume uses the existing action without sending and deletion needs a separate explicit choice',async t=>{
 const d=await data();let sends=0,resumes=0,deletes=0;const pending=structuredClone(d.previews[1]);pending.status='tool_pending';const h=pending.head;if(!h)throw Error('missing fixture head');h.status='tool_pending';h.delivery_may_have_occurred=true;h.output=d.done[1].head?.output??null
 const f=setup(t,d,{view:async()=>success(pending),resume:async()=>{resumes++;return success(d.done[1])},send:async()=>{sends++;return success(d.done[2])},remove:async()=>{deletes++;return success({deleted:true})}});await flush();await f.vm.loadRecent();await f.vm.openRecent(f.vm.recent[0]);await f.vm.resume();assert.equal(resumes,1);assert.equal(sends,0);await f.vm.remove();assert.equal(deletes,0);f.vm.deleteConfirm=true;await f.vm.remove();assert.equal(deletes,1);assert.equal(f.vm.view,null)
})
test('equivalent timestamp offsets keep immutable disclosure pins and an older read cannot revert a finished session',async()=>{
 const d=await data(),v=structuredClone(d.done[2]),offset=(s:string)=>new Date(Date.parse(s)+8*3600000).toISOString().replace('Z','+08:00')
 v.created_at=offset(v.created_at);v.updated_at=offset(v.updated_at);for(const s of v.steps){s.created_at=offset(s.created_at);s.expires_at=offset(s.expires_at);if(s.completed_at)s.completed_at=offset(s.completed_at)}
 if(v.head){v.head.created_at=offset(v.head.created_at);v.head.expires_at=offset(v.head.expires_at);if(v.head.completed_at)v.head.completed_at=offset(v.head.completed_at)}
 assert.equal(await research.researchPins(v,[d.row]),await research.researchPins(d.done[2],[d.row]));assert.equal(research.researchStale(d.previews[2],v),true)
})

test('research source invalidation clears messages, citations and the local question',async t=>{const d=await data(),f=setup(t,d);await start(f,d);d.row.authority='expired';f.vm.sourcesChanged();assert.equal(f.vm.view,null);assert.equal(f.vm.question,'');assert.equal(f.vm.sessionID,'')})
test('source authorization changes erase cached recent questions even without an open session',async t=>{const d=await data(),f=setup(t,d);await flush();await f.vm.loadRecent();assert.equal(f.vm.recent.length,1);d.row.authority='revoked';d.row.status='tombstoned';d.row.generation=2;f.vm.sourcesChanged();assert.equal(f.vm.recent.length,0)})
test('a history response started before source-list failure cannot reappear after a fresh session read',async t=>{
 const d=await data()
 let finish:(value:ReturnType<typeof success<ResearchStepView>>)=>void=()=>{}
 let firstSignal:AbortSignal|undefined
 let histories=0
 const h=d.done[2].head
 if(!h)throw Error('missing fixture head')
 const f=setup(t,d,{step:async(_session:string,_step:string,signal:AbortSignal)=>{
  if(++histories===1){firstSignal=signal;return new Promise(resolve=>{finish=resolve})}
  return success(h)
 }})
 await flush()
 await f.vm.loadRecent()
 await f.vm.openRecent(f.vm.recent[0])
 const pending=f.vm.showStep(h.id)
 f.vm.$.props.listValid=false
 await flush()
 assert.equal(f.vm.view,null)
 assert.equal(f.vm.history,null)

 f.vm.$.props.listValid=true
 await flush()
 await f.vm.read()
 assert.equal(f.vm.view.id,d.created.id)
 finish(success(h))
 await pending
 assert.equal(f.vm.history,null)
 assert.equal(firstSignal?.aborted,true)
 await f.vm.showStep(h.id)
 assert.equal(f.vm.history.id,h.id)
})

test('recovering from an uncertain send only reads the session under the latest source list',async t=>{
 const d=await data()
 let finish:(value:ReturnType<typeof success<ResearchView>>)=>void=()=>{}
 let firstSignal:AbortSignal|undefined
 let reads=0,sends=0
 const f=setup(t,d,{
  send:async()=>{sends++;throw {status:503}},
  view:async(_id:string,signal:AbortSignal)=>{
   if(++reads===1){firstSignal=signal;return new Promise(resolve=>{finish=resolve})}
   return success(d.done[0])
  },
 })
 await start(f,d)
 f.vm.approved=true
 await f.vm.send()
 assert.equal(f.vm.unknown,true)
 const pending=f.vm.read()
 f.vm.$.props.listValid=false
 await flush()
 assert.equal(firstSignal?.aborted,true)
 f.vm.$.props.listValid=true
 await flush()

 finish(success(d.done[0]))
 await pending
 assert.equal(f.vm.view,null)
 assert.equal(f.vm.unknown,true)
 assert.equal(f.vm.sessionID,d.created.id)
 await f.vm.read()
 assert.equal(f.vm.view.head.status,'succeeded')
 assert.equal(f.vm.unknown,false)
 assert.equal(sends,1)
})

test('a delayed recent list cannot restore cached private questions across source authorization changes',async t=>{
 const d=await data()
 let finish:(value:ReturnType<typeof success<ResearchSummary[]>>)=>void=()=>{}
 let firstSignal:AbortSignal|undefined
 let requests=0
 const f=setup(t,d,{recent:async(signal:AbortSignal)=>{
  if(++requests===1){firstSignal=signal;return new Promise(resolve=>{finish=resolve})}
  return success([])
 }})
 await flush()
 const pending=f.vm.loadRecent()
 f.vm.$.props.rows=[{...d.row,authority:'revoked',status:'tombstoned',generation:2,source:null}]
 await flush()
 finish(success([d.summary(d.done[2])]))
 await pending
 assert.equal(firstSignal?.aborted,true)
 assert.equal(f.vm.recent.length,0)

 f.vm.$.props.listValid=false
 await flush()
 await f.vm.loadRecent()
 assert.equal(requests,1)
 f.vm.$.props.listValid=true
 await flush()
 await f.vm.loadRecent()
 assert.equal(requests,2)
 assert.equal(f.vm.recent.length,0)
})

test('only already confirmed queries within selected sources enter the fixed research manifest',async t=>{
 const qid='88888888-8888-4888-8888-888888888888',d=await data([qid]);if(!d.row.source)throw Error('fixture source missing')
 const q:VectorQueryPreview={id:qid,provider:'synthetic',model_name:'synthetic',destination:'https://synthetic.example',dimensions:2,model_id:'embedding',query:'quasar',mode:'hybrid',top_k:2,selections:d.start.selections,sources:[d.row.source],status:'succeeded',error_code:'',delivery_may_have_occurred:true,created_at:d.created.created_at,expires_at:new Date(Date.parse(d.created.created_at)+300000).toISOString()}
 let requested:ResearchStart|null=null;const f=setup(t,d,{create:async(body:ResearchStart)=>{requested=body;return success(d.created)}},[q,{...q,id:ids[2],selections:[{policy_id:ids[1],generation:1}]}]);await flush();f.vm.model='model';f.vm.question=d.start.question;f.vm.selected=[ids[0]];await f.vm.loadQueries();assert.equal(f.vm.availableQueries.length,1);f.vm.queryIDs=[qid];await f.vm.create();assert.deepEqual(JSON.parse(JSON.stringify(requested)),d.start)
})
test('navigation protects drafts but allows leaving a saved final record; reload handler is removed on unmount',async t=>{
 const d=await data(),f=setup(t,d);await flush();f.vm.question='未保存草稿';assert.equal(f.leave(),false);const event=new Event('beforeunload',{cancelable:true});f.window.dispatchEvent(event);assert.equal(event.defaultPrevented,true);f.vm.closeLocal();assert.equal(f.leave(),true)
 await f.vm.loadRecent();await f.vm.openRecent(f.vm.recent[0]);assert.equal(f.vm.view.status,'answered');assert.equal(f.leave(),true);f.close();const after=new Event('beforeunload',{cancelable:true});f.window.dispatchEvent(after);assert.equal(after.defaultPrevented,false)
})

test('in-flight read prevents a new mutation and explicit local close aborts the stale read',async t=>{
 const d=await data();let resolve:((v:unknown)=>void)|undefined;const f=setup(t,d,{view:async()=>new Promise(r=>{resolve=r})});await start(f,d);const pending=f.vm.read();assert.equal(f.vm.reading,true);assert.equal(f.vm.canPreview,false);f.vm.closeLocal();assert.equal(f.vm.reading,false);assert.equal(f.vm.view,null);resolve?.(success(d.done[0]));await pending;assert.equal(f.vm.view,null);assert.equal(f.vm.sessionID,'')
})
