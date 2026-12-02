import assert from 'node:assert/strict'
import test from 'node:test'
import{fixture,flush}from '../../test-utils/vueFixture'
import{createCareerScopeGuard}from './scope'
import * as state from './state'
import * as extraction from './extraction'
import * as helpers from './vectorKnowledge'
import * as knowledge from './knowledgeEvidence'
import type{KnowledgeSource}from '../../types/careerKnowledge'
import type{EmbeddingIssue,EmbeddingPreview,EmbeddingProgress,EmbeddingRun,VectorQueryIssue,VectorQueryPreview,VectorResult}from '../../types/careerVectors'
import{ textDigest }from './structure'
const success=<T>(data:T)=>({success:true,data})
async function data(){
 const text='合成😀 Go',hash=await textDigest(text)
 const basis={document_id:'doc',version_id:'v',document_kind:'job' as const,source_sha256:hash,text_sha256:hash,source_provenance:'provided_job_text' as const,extraction_run_id:null,parser_version:null,schema_version:'career-structure-v1',ruleset_version:'literal-sections-v1'}
 const row:KnowledgeSource={policy_id:'p',generation:1,status:'active',authority:'authorized',index_state:'published',source:basis,title:'合成来源',chunk_count:1,search_blocked:false,created_at:''}
 const model={id:'model',provider:'synthetic',model_name:'synthetic',destination:'https://synthetic.example',dimensions:2,batch_size:20}
 const progress:EmbeddingProgress={available:true,reason:'ready',policy_id:'p',model_id:'model',batch_size:20,indexed_chunks:0,total_chunks:1,next_offset:0,runs:[]}
 const preview=(body:EmbeddingIssue):EmbeddingPreview=>({...body,id:'intent',provider:model.provider,model_name:model.model_name,destination:model.destination,dimensions:2,total_chunks:1,source:basis,exact_payload:[{start:0,end:Array.from(text).length,text}],created_at:new Date().toISOString(),expires_at:new Date(Date.now()+300000).toISOString(),consumed:false,run_id:null,prior_delivery_may_have_occurred:false})
 const run:EmbeddingRun={id:'run',intent_id:'intent',status:'succeeded',error_code:'',delivery_may_have_occurred:true,indexed_chunks:1,total_chunks:1,source_complete:true}
 const queryPreview=(body:VectorQueryIssue):VectorQueryPreview=>({...body,id:'query',provider:model.provider,model_name:model.model_name,destination:model.destination,dimensions:2,sources:[basis],status:'awaiting_consent',error_code:'',delivery_may_have_occurred:false,created_at:new Date().toISOString(),expires_at:new Date(Date.now()+300000).toISOString()})
 const result=(p:VectorQueryPreview):VectorResult=>({query:{...p,status:'succeeded',delivery_may_have_occurred:true},available:true,reason:'ready',ranking:'vector_cosine_v1',candidate_limit:20,hits:[{citation:{policy_id:'p',generation:1,source:basis,evidence:{start:0,end:Array.from(text).length,quote:text,quote_sha256:hash,coverage:'unknown',locators:[]},score:0.8},vector_rank:1,cosine_similarity:0.8,keyword_rank:null,keyword_score:null}]})
 return{row,model,progress,preview,run,queryPreview,result}
}
function setup(t:Parameters<typeof fixture>[0],d:Awaited<ReturnType<typeof data>>,overrides:Record<string,unknown>={}){
 const token='test.'+Buffer.from(JSON.stringify({user_id:'vector-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature'
 const values=new Map([['weknora_user',JSON.stringify({id:'vector-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(k:string)=>values.get(k)??null,setItem:(k:string,v:string)=>{values.set(k,v)},removeItem:(k:string)=>{values.delete(k)}}
 const f=fixture(t,storage);let clear=()=>{},leave=()=>true
 const guard=createCareerScopeGuard(storage,()=>clear())
 const client={publishing:async()=>success({available:true,reason:'ready',models:[d.model]}),querying:async()=>success({available:true,hybrid:true,reason:'ready',models:[d.model]}),progress:async()=>success(d.progress),preview:async(body:EmbeddingIssue)=>success(d.preview(body)),send:async()=>success(d.run),intent:async()=>success({...d.preview({policy_id:'p',generation:1,model_id:'model',offset:0}),consumed:true,run_id:'run'}),run:async()=>success(d.run),queryPreview:async(body:VectorQueryIssue)=>success(d.queryPreview(body)),querySend:async()=>success(d.result(d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5}))),queryIntent:async()=>success(d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5})),result:async()=>success(d.result(d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5}))),...overrides}
 const c=f.component(new URL('./CareerVectorKnowledge.vue',import.meta.url),{'@/api/careerVectors':{careerVectorsClient:()=>client},'./knowledgeEvidence':knowledge,'./vectorKnowledge':helpers,'./state':state,'./extraction':extraction,'vue-router':{onBeforeRouteLeave:(fn:()=>boolean)=>{leave=fn}}},{scope:guard,rows:[d.row],listValid:true,locked:false})
 clear=c.vm.clearPrivate
 return{...f,...c,guard,leave:()=>leave(),client}
}
test('vector publication preview never sends and unknown confirmation only reconciles',async t=>{
 const d=await data();let sends=0
 const f=setup(t,d,{send:async()=>{sends++;throw {status:503}}});await flush();f.vm.model='model';f.vm.policy='p';await f.vm.loadProgress();await f.vm.preparePublication()
 assert.equal(sends,0);assert.equal(f.vm.preview.exact_payload[0].text,d.preview({policy_id:'p',generation:1,model_id:'model',offset:0}).exact_payload[0].text)
 await f.vm.sendPublication();assert.equal(sends,0);f.vm.approved=true;await f.vm.sendPublication();assert.equal(sends,1);assert.equal(f.vm.pubUnknown,true);assert.equal(f.leave(),false)
 await f.vm.sendPublication();assert.equal(sends,1);await f.vm.reconcilePublication();assert.equal(f.vm.preview.consumed,true);assert.equal(f.vm.lastRun.status,'succeeded');assert.equal(sends,1)
})
test('query disclosure is separately approved and result reads do not call send',async t=>{
 const d=await data();let sends=0,reads=0
 const f=setup(t,d,{querySend:async()=>{sends++;return success(d.result(d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5})))},result:async()=>{reads++;return success(d.result(d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5})))}});await flush()
 f.vm.model='model';f.vm.selected=['p'];f.vm.query='合成查询';await f.vm.prepareQuery();assert.equal(sends,0);await f.vm.sendQuery();assert.equal(sends,0)
 f.vm.queryApproved=true;await f.vm.sendQuery();assert.equal(sends,1);assert.equal(f.vm.result.hits.length,1);await f.vm.sendQuery();assert.equal(sends,1);await f.vm.readResult();assert.equal(reads,1);assert.equal(sends,1)
})
test('scope invalidation erases payloads and rejects a late model response',async t=>{
 const d=await data();let finish:((v:unknown)=>void)|undefined
 const f=setup(t,d,{querySend:async()=>new Promise(resolve=>{finish=resolve})});await flush();f.vm.model='model';f.vm.selected=['p'];f.vm.query='合成查询';await f.vm.prepareQuery();f.vm.queryApproved=true
 const sending=f.vm.sendQuery();f.guard.invalidate();assert.equal(f.vm.queryPreview,null);assert.equal(f.vm.query,'')
 finish?.(success(d.result(d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5}))));await sending;assert.equal(f.vm.result,null)
})
test('vector result verification rejects foreign pins and fabricated fusion scores',async()=>{
 const d=await data(),p=d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5}),r=d.result(p)
 assert.equal(helpers.vectorResultValid(r,p,[d.row]),true)
 r.hits[0].citation.policy_id='other';assert.equal(helpers.vectorResultValid(r,p,[d.row]),false)
 const h=d.result({...p,mode:'hybrid'});h.ranking='hybrid_rrf_60_v1';h.query.mode='hybrid';h.hits[0].keyword_rank=2;h.hits[0].keyword_score=5;h.hits[0].citation.score=1/61+1/62
 assert.equal(helpers.vectorResultValid(h,{...p,mode:'hybrid'},[d.row]),true);h.hits[0].citation.score=0.99;assert.equal(helpers.vectorResultValid(h,{...p,mode:'hybrid'},[d.row]),false)
})
test('recent persisted queries restore after a fresh mount without another send',async t=>{
 const d=await data(),p={...d.queryPreview({selections:[{policy_id:'p',generation:1}],model_id:'model',query:'合成查询',mode:'vector',top_k:5}),status:'succeeded' as const,delivery_may_have_occurred:true};let sends=0
 const f=setup(t,d,{recent:async()=>success([p]),queryIntent:async()=>success(p),querySend:async()=>{sends++;return success(d.result(p))}});await flush()
 await f.vm.loadRecent();assert.equal(f.vm.recent.length,1);await f.vm.openRecent(f.vm.recent[0]);assert.equal(f.vm.result.available,true);assert.equal(f.vm.queryPreview.status,'succeeded');assert.equal(sends,0)
})
