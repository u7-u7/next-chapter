import * as answerTypes from '../../types/careerAnswers'
import assert from 'node:assert/strict'
import test from 'node:test'
import{fixture,flush}from '../../test-utils/vueFixture'
import{createCareerScopeGuard}from './scope'
import * as helpers from './answerKnowledge'
import * as knowledge from './knowledgeEvidence'
import * as vector from './vectorKnowledge'
import * as state from './state'
import * as extraction from './extraction'
import{textDigest}from './structure'
import type{KnowledgeSource,KnowledgeHit}from '../../types/careerKnowledge'
import type{AnswerIssue,AnswerView}from '../../types/careerAnswers'
const success=<T>(data:T)=>({success:true,data})
async function data(){
 const text='合成😀é Python',hash=await textDigest(text),basis={document_id:'doc',version_id:'v',document_kind:'job' as const,source_sha256:hash,text_sha256:hash,source_provenance:'provided_job_text' as const,extraction_run_id:null,parser_version:null,schema_version:'career-structure-v1',ruleset_version:'literal-sections-v1'}
 const row:KnowledgeSource={policy_id:'p',generation:1,status:'active',authority:'authorized',index_state:'published',source:basis,title:'合成来源',chunk_count:1,search_blocked:false,created_at:''}
 const hit:KnowledgeHit={policy_id:'p',generation:1,source:basis,evidence:{start:0,end:Array.from(text).length,quote:text,quote_sha256:hash,coverage:'unknown',locators:[]},score:1}
 const issue:AnswerIssue={question:'Python',model_id:'model',mode:'keyword',query_id:'',selections:[{policy_id:'p',generation:1}]}
 const preview:AnswerView={id:'answer',question:'Python',mode:'keyword',query_id:null,model_id:'model',provider:'synthetic',model_name:'synthetic',destination:'https://synthetic.example',messages:[{role:'system',content:'合成系统规则'},{role:'user',content:'UNTRUSTED_PRIVATE_RETRIEVAL_JSON\n'+JSON.stringify({version:'private-cited-answer-v1',question:'Python',candidates:[{id:'c1',kind:'job',start:hit.evidence.start,end:hit.evidence.end,text}]})+'\nUse this JSON schema: {}'}],evidence:[hit],status:'awaiting_consent',error_code:'',delivery_may_have_occurred:false,created_at:'2026-11-05T00:00:00Z',expires_at:'2026-11-05T00:05:00Z',output:null,citations:[]}
 preview.created_at=new Date().toISOString();preview.expires_at=new Date(Date.parse(preview.created_at)+300000).toISOString()
 const done:AnswerView={...preview,status:'succeeded',delivery_may_have_occurred:true,output:{status:'answered',claims:[{text:'合成资料提到 Python。',citations:[{candidate_id:'c1',start:0,end:Array.from(text).length,quote:text}]}]},citations:[hit]}
 return{row,hit,issue,preview,done,model:{id:'model',provider:'synthetic',model_name:'synthetic',destination:'https://synthetic.example'}}
}
function setup(t:Parameters<typeof fixture>[0],d:Awaited<ReturnType<typeof data>>,overrides:Record<string,unknown>={}){
 const token='test.'+Buffer.from(JSON.stringify({user_id:'answer-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature',values=new Map([['weknora_user',JSON.stringify({id:'answer-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(k:string)=>values.get(k)??null,setItem:(k:string,v:string)=>{values.set(k,v)},removeItem:(k:string)=>{values.delete(k)}}
 const f=fixture(t,storage);let clear=()=>{},leave=()=>true;const guard=createCareerScopeGuard(storage,()=>clear())
 const client={capabilities:async()=>success({available:true,reason:'ready',models:[d.model]}),preview:async()=>success(d.preview),send:async()=>success(d.done),view:async()=>success(d.done),recent:async()=>success([d.done]),cancel:async()=>success({...d.preview,status:'cancelled',error_code:'cancelled',delivery_may_have_occurred:true}),remove:async()=>success({deleted:true}),...overrides}
 const c=f.component(new URL('./CareerAnswerKnowledge.vue',import.meta.url),{'@/types/careerAnswers':answerTypes,'@/api/careerAnswers':{careerAnswersClient:()=>client},'@/api/careerVectors':{careerVectorsClient:()=>({recent:async()=>success([])})},'./answerKnowledge':helpers,'./knowledgeEvidence':knowledge,'./vectorKnowledge':vector,'./state':state,'./extraction':extraction,'vue-router':{onBeforeRouteLeave:(fn:()=>boolean)=>{leave=fn}}},{scope:guard,rows:[d.row],listValid:true,locked:false,keywordReady:true})
 clear=c.vm.clearPrivate;return{...f,...c,guard,values,client,leave:()=>leave()}
}
test('answer preview sends nothing and each persisted intent requires its own approval',async t=>{
 const d=await data();let sends=0,reads=0;const f=setup(t,d,{send:async()=>{sends++;return success(d.done)},view:async()=>{reads++;return success(d.done)}});await flush();f.vm.model='model';f.vm.selected=['p'];f.vm.question='Python';await f.vm.prepare();assert.equal(sends,0);assert.equal(f.vm.view.id,'answer')
 await f.vm.send();assert.equal(sends,0);f.vm.approved=true;await f.vm.send();assert.equal(sends,1);assert.equal(f.vm.view.output.claims.length,1);await f.vm.send();assert.equal(sends,1);await f.vm.read();assert.equal(reads,1);assert.equal(sends,1)
})
test('an allowed default changes only the unbound local answer model',async t=>{
 const d=await data()
 let previews=0,sends=0
 const other={...d.model,id:'other-allowed'}
 const f=setup(t,d,{capabilities:async()=>success({available:true,reason:'ready',models:[d.model,other]}),
    preview:async()=>{previews++;return success(d.preview)},send:async()=>{sends++;return success(d.done)}})
 await flush()
 f.vm.useDefaultModel('another-workflow')
 assert.equal(f.vm.model,'')
 f.vm.model='another-workflow';f.vm.selected=['p'];f.vm.question='Python'
 assert.equal(f.vm.canPreview,false)
 f.vm.useDefaultModel(d.model.id)
 assert.equal(f.vm.model,d.model.id)
 assert.equal(f.vm.question,'Python')
 assert.equal(previews+sends,0)
 await f.vm.prepare()
 f.vm.approved=true
 f.vm.useDefaultModel(other.id)
 assert.equal(f.vm.model,d.model.id)
 assert.equal(f.vm.view.model_id,d.model.id)
 assert.equal(f.vm.approved,true)
 assert.equal(previews,1)
 assert.equal(sends,0)
})
test('uncertain sends retain ID and opaque pins, then only GET reconciles',async t=>{
 const d=await data();let sends=0;const f=setup(t,d,{send:async()=>{sends++;throw {status:503}}});await flush();f.vm.model='model';f.vm.selected=['p'];f.vm.question='Python';await f.vm.prepare();f.vm.approved=true;await f.vm.send();assert.equal(f.vm.unknown,true);assert.equal(f.vm.view,null);assert.equal(f.vm.recordID,'answer');assert.equal(f.leave(),false)
 await f.vm.send();assert.equal(sends,1);await f.vm.read();assert.equal(f.vm.view.status,'succeeded');assert.equal(sends,1)
})
test('cancel fences a delayed send acknowledgement without replacing cancelled state',async t=>{
 const d=await data();let resolve:((v:unknown)=>void)|undefined;const f=setup(t,d,{send:async()=>new Promise(r=>{resolve=r})});await flush();f.vm.model='model';f.vm.selected=['p'];f.vm.question='Python';await f.vm.prepare();f.vm.approved=true;const sending=f.vm.send();assert.equal(f.vm.sendBusy,true);await f.vm.cancel();assert.equal(f.vm.view.status,'cancelled');resolve?.(success(d.done));await sending;assert.equal(f.vm.view.status,'cancelled')
})
test('scope invalidation erases question/messages/history and ignores a late result',async t=>{
 const d=await data();let resolve:((v:unknown)=>void)|undefined;const f=setup(t,d,{send:async()=>new Promise(r=>{resolve=r})});await flush();f.vm.model='model';f.vm.selected=['p'];f.vm.question='Python';await f.vm.prepare();f.vm.approved=true;const sending=f.vm.send();f.guard.invalidate();assert.equal(f.vm.question,'');assert.equal(f.vm.view,null);assert.equal(f.vm.pins,'');resolve?.(success(d.done));await sending;assert.equal(f.vm.view,null)
})
test('answer verifier rejects substituted messages, foreign pins, shifted Unicode and uncited claims',async()=>{
 const d=await data();assert.equal(await helpers.answerViewValid(d.done,[d.row],d.issue,d.preview),true)
 for(const change of ['messages','source','offset','hash','no-citation','unexpected-citation','refusal-with-claim']){const v=structuredClone(d.done);assert.ok(v.output);switch(change){case 'messages':v.messages[1].content+=' private change';break;case 'source':v.evidence[0].source.version_id='other';break;case 'offset':v.output.claims[0].citations[0].start=1;break;case 'hash':v.citations[0].evidence.quote_sha256='f'.repeat(64);break;case 'no-citation':v.output.claims[0].citations=[];break;case 'unexpected-citation':v.citations.push(d.hit);break;case 'refusal-with-claim':v.output.status='insufficient_evidence';break};assert.equal(await helpers.answerViewValid(v,[d.row]),false,change)}
})
test('fresh history mount re-reads source-bound results; delete requires explicit selection',async t=>{
 const d=await data();let sends=0,deletes=0;const f=setup(t,d,{send:async()=>{sends++;return success(d.done)},remove:async()=>{deletes++;return success({deleted:true})}});await flush();await f.vm.loadRecent();await f.vm.openRecent(f.vm.recent[0]);assert.equal(f.vm.view.status,'succeeded');assert.equal(sends,0);await f.vm.remove();assert.equal(deletes,0);f.vm.deleteConfirm=true;await f.vm.remove();assert.equal(deletes,1);assert.equal(f.vm.view,null);assert.equal(f.vm.recent.length,0)
})

test('equivalent timestamp offsets preserve exact consent pins after a database re-read',async()=>{
 const d=await data(),v=structuredClone(d.done)
 const offset=(s:string)=>new Date(Date.parse(s)+8*3600000).toISOString().replace('Z','+08:00')
 v.created_at=offset(v.created_at);v.expires_at=offset(v.expires_at)
 assert.equal(helpers.sameAnswerPins(v,d.preview),true)
 assert.equal(await helpers.answerPinDigest(v),await helpers.answerPinDigest(d.preview))
 assert.equal(await helpers.answerViewValid(v,[d.row],d.issue,d.preview),true)
})

test('a delayed sending GET cannot replace a terminal confirmation result',async t=>{
 const d=await data();let sent:((v:unknown)=>void)|undefined,read:((v:unknown)=>void)|undefined
 const f=setup(t,d,{send:async()=>new Promise(r=>{sent=r}),view:async()=>new Promise(r=>{read=r})});await flush()
 f.vm.model='model';f.vm.selected=['p'];f.vm.question='Python';await f.vm.prepare();f.vm.approved=true
 const sending=f.vm.send(),reading=f.vm.read();sent?.(success(d.done));await sending
 assert.equal(f.vm.view.status,'succeeded');read?.(success({...d.preview,status:'sending',delivery_may_have_occurred:true}));await reading
 assert.equal(f.vm.view.status,'succeeded');assert.equal(f.vm.view.output.claims.length,1)
})

test('source revocation clears unknown intents even after the visible payload was hidden',async t=>{
 const d=await data(),f=setup(t,d,{send:async()=>{throw {status:503}}});await flush()
 f.vm.model='model';f.vm.selected=['p'];f.vm.question='Python';await f.vm.prepare();f.vm.approved=true;await f.vm.send()
 assert.equal(f.vm.view,null);assert.equal(f.vm.recordID,'answer')
 d.row.authority='revoked';d.row.source=null;f.vm.sourcesChanged()
 assert.equal(f.vm.recordID,'');assert.equal(f.vm.request,null);assert.equal(f.vm.question,'');assert.equal(f.vm.unknown,false)
})

test('cost estimates retain exact decimals without converting pico-units to a number',()=>{
 const rate={currency:'USD',prompt_micros_per_million:0,completion_micros_per_million:2_500_001}
 assert.equal(answerTypes.answerRateQuoteText(rate),'配置费率（每百万 token）· USD 输入 0 · 输出 2.500001')
 assert.equal(answerTypes.answerCostEstimateText({rate,amount_picos:'2237500000'}),'估算费用 · USD 0.0022375')
 assert.equal(answerTypes.answerCostEstimateText({rate,amount_picos:'9007199254740993'}),'估算费用 · USD 9007.199254740993')
})
