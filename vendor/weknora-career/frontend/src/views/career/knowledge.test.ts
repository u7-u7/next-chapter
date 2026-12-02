import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import test from 'node:test'
import * as vue from 'vue'
import {webcrypto} from 'node:crypto'
import {fixture,flush} from '../../test-utils/vueFixture'
import {createCareerScopeGuard} from './scope'
import * as state from './state'
import * as extraction from './extraction'
import * as knowledgeEvidence from './knowledgeEvidence'
import {textDigest} from './structure'
import {responseStatus} from './applications'
import type {KnowledgeHit,KnowledgeOriginal,KnowledgeSource,KnowledgePublish} from '../../types/careerKnowledge'
const success=<T>(data:T)=>({success:true,data})
async function data(){
 const text='合成😀Python',hash=await textDigest(text)
 const basis={document_id:'doc',version_id:'version',document_kind:'job' as const,source_sha256:hash,text_sha256:hash,source_provenance:'provided_job_text' as const,extraction_run_id:null,parser_version:null,schema_version:'career-structure-v1',ruleset_version:'literal-sections-v1'}
 const row:KnowledgeSource={policy_id:'policy',generation:1,status:'active',authority:'authorized',index_state:'published',source:basis,title:'合成',chunk_count:1,search_blocked:false,created_at:''}
 const original:KnowledgeOriginal={kind:'job',documentId:'doc',runId:null,parserVersion:null,text,textSha256:hash,version:{id:'version',document_id:'doc',version_number:1,title:'合成',company:'',location:'',source_kind:'manual',file_name:'',media_type:'text/plain',byte_size:20,sha256:hash,extraction_status:'provided',parser_id:null,extracted_text:text,error_code:null,created_at:''}}
 const hit:KnowledgeHit={policy_id:'policy',generation:1,source:basis,evidence:{start:0,end:Array.from(text).length,quote:text,quote_sha256:hash,coverage:'full',locators:[{type:'text',source_hash:hash,start:0,end:Array.from(text).length}]},score:1}
 return {row,original,hit}
}
function setup(t:Parameters<typeof fixture>[0],row:KnowledgeSource,overrides:Record<string,unknown>={},documents:Record<string,unknown>={}){
 const token='test.'+Buffer.from(JSON.stringify({user_id:'knowledge-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature'
 const values=new Map([['weknora_user',JSON.stringify({id:'knowledge-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(key:string)=>values.get(key)??null,setItem:(key:string,value:string)=>{values.set(key,value)},removeItem:(key:string)=>{values.delete(key)}}
 const f=fixture(t,storage)
 const helpers=f.evaluate('const {TextEncoder,crypto}=require("browser-primitives");\n'+readFileSync(new URL('./knowledge.ts',import.meta.url),'utf8'),{'browser-primitives':{TextEncoder,crypto:webcrypto},'../../api/career':documents,'./state':state,'./structure':{textDigest},'./extraction':extraction,'./applications':{responseStatus},'./knowledgeEvidence':knowledgeEvidence})
 let invalidate=()=>{};const changed=vue.ref(false),guard=createCareerScopeGuard(storage,()=>{changed.value=true;invalidate()})
 const client={capabilities:async()=>success({available:true,keyword:true,reason:'ready',vector:false,hybrid:false,question_answering:false}),sources:async()=>({...success([row]),total:1}),source:async()=>success(row),search:async()=>success([]),publish:async()=>success(row),revoke:async()=>success({...row,status:'tombstoned',authority:'revoked',source:null,title:''}),...overrides}
 const result=f.component(new URL('./CareerKnowledge.vue',import.meta.url),{'@/api/careerKnowledge':{careerKnowledgeClient:()=>client},'./useCareerScope':{useCareerScope:(clear:()=>void)=>{invalidate=clear;return {guard,changed,reload:()=>{}}}},'./state':state,'./knowledge':helpers,'./extraction':extraction,'vue-router':{onBeforeRouteLeave:()=>{}}})
 return {...f,...result,guard,values,helpers,client}
}
test('knowledge quotes use original code points and reject shifted ranges/hash/source pins',async t=>{
 const d=await data(),f=setup(t,d.row);await flush()
 assert.equal(await f.helpers.validateKnowledgeHit(d.hit,d.row,d.original),true)
 assert.equal(await f.helpers.validateKnowledgeHit({...d.hit,evidence:{...d.hit.evidence,start:1}},d.row,d.original),false)
 assert.equal(await f.helpers.validateKnowledgeHit({...d.hit,source:{...d.hit.source,version_id:'different'}},d.row,d.original),false)
 assert.equal(await f.helpers.validateKnowledgeHit(d.hit,{...d.row,authority:'revoked',source:null},d.original),false)
})
test('source revocation clears existing quotes, selection and open original on refresh',async t=>{
 const d=await data();let rows=[d.row]
 const f=setup(t,d.row,{sources:async()=>({...success(rows),total:rows.length}),search:async()=>success([d.hit])});await flush()
 f.vm.selected=['policy'];f.vm.query='Python';await f.vm.search();assert.equal(f.vm.hits.length,1)
 f.vm.preview={hit:d.hit,original:d.original}
 rows=[{...d.row,status:'tombstoned',authority:'revoked',source:null,title:'',index_state:'verified_online'}]
 await f.vm.load();assert.equal(f.vm.hits.length,0);assert.equal(f.vm.preview,null);assert.equal(f.vm.selected.length,0)
})
test('vector citation outside keyword hits is cleared when its source is revoked',async t=>{
 const d=await data();let rows=[d.row]
 const f=setup(t,d.row,{sources:async()=>({...success(rows),total:rows.length})});await flush()
 f.vm.hits=[];f.vm.selected=[];f.vm.preview={hit:d.hit,original:d.original}
 rows=[{...d.row,status:'tombstoned',authority:'revoked',source:null,title:'',index_state:'verified_online'}]
 await f.vm.load();assert.equal(f.vm.preview,null);assert.equal(f.vm.hits.length,0)
})
test('a citation publishes a preview only if the exact source is still authorized after reading the original',async t=>{
 const d=await data()
 let reads=0
 let latest=d.row
 const f=setup(t,d.row,{source:async()=>success(++reads%2===1?d.row:latest)},{
  getCareerDocument:async()=>success({document:{id:'doc',kind:'job'},versions:[d.original.version]}),
 })
 await flush()
 await f.vm.showCitation(d.hit)
 assert.equal(reads,2)
 assert.equal(f.vm.preview?.original.text,d.original.text)
 latest={...d.row,status:'tombstoned',authority:'revoked',source:null,title:''}
 await f.vm.showCitation(d.hit)
 assert.equal(reads,4)
 assert.equal(f.vm.preview,null)
 assert.match(f.vm.feedback,/私人原文与引用已清除/)
})
test('refresh revokes a pending citation from another panel and aborts late original delivery',async t=>{
 const d=await data()
 const original=success({document:{id:'doc',kind:'job'},versions:[d.original.version]})
 let complete!:(value:typeof original)=>void
 const waiting=new Promise<typeof original>(resolve=>{complete=resolve})
 let signal:AbortSignal|undefined
 let reads=0
 let rows=[d.row]
 const f=setup(t,d.row,{sources:async()=>({...success(rows),total:1}),source:async()=>{reads++;return success(d.row)}},{
  getCareerDocument:(_scope:unknown,_kind:string,_id:string,requestSignal:AbortSignal)=>{signal=requestSignal;return waiting},
 })
 await flush()
 const opening=f.vm.showCitation(d.hit)
 await flush()
 assert.ok(signal)
 assert.equal(f.vm.previewLoading,true)
 assert.equal(f.vm.selected.length,0)
 assert.equal(f.vm.hits.length,0)
 rows=[{...d.row,authority:'revoked',status:'tombstoned',source:null}]
 await f.vm.load()
 assert.equal(signal.aborted,true)
 complete(original)
 await opening
 assert.equal(reads,1)
 assert.equal(f.vm.preview,null)
 assert.equal(f.vm.previewLoading,false)
})
test('denial fences a late search response and clears private candidate text',async t=>{
 const d=await data();let resolve:(value:ReturnType<typeof success<KnowledgeHit[]>>)=>void=()=>{}
 const pending=new Promise<ReturnType<typeof success<KnowledgeHit[]>>>(r=>{resolve=r})
 const f=setup(t,d.row,{search:()=>pending});await flush();f.vm.selected=['policy'];f.vm.query='Python';f.vm.candidate=d.original
 const read=f.vm.search();f.vm.fail({response:{status:403}});resolve(success([d.hit]));await read
 assert.equal(f.vm.hits.length,0);assert.equal(f.vm.candidate,null);assert.equal(f.vm.preview,null);assert.equal(f.vm.selected.length,0)
})
test('uncertain publish reuses the exact confirmed request and idempotency key',async t=>{
 const d=await data(),calls:string[]=[]
 const f=setup(t,d.row,{publish:async(body:KnowledgePublish)=>{calls.push(JSON.stringify(body));if(calls.length===1)throw {status:503};return success(d.row)}});await flush()
 f.vm.choose(d.original);f.vm.confirmed=true;await f.vm.publish();assert.equal(f.vm.unknown,true);assert.ok(f.vm.intent)
 await f.vm.publish();assert.deepEqual(calls[0],calls[1]);assert.equal(f.vm.unknown,false);assert.equal(f.vm.candidate,null)
})
test('account change cancels reads and clears all private results and request intents',async t=>{
 const d=await data(),f=setup(t,d.row);await flush();f.vm.hits=[d.hit];f.vm.candidate=d.original;f.vm.query='private query'
 f.values.set('weknora_user',JSON.stringify({id:'different',tenant_id:1}));assert.equal(f.guard.ensureCurrent(),false)
 assert.equal(f.vm.hits.length,0);assert.equal(f.vm.query,'');assert.equal(f.vm.candidate,null);assert.equal(f.vm.intent,null)
})
test('unavailable refresh clears quotes and disables search instead of using cached readiness',async t=>{
 const d=await data();let unavailable=false
 const f=setup(t,d.row,{sources:async()=>{if(unavailable)throw {status:503};return {...success([d.row]),total:1}},search:async()=>success([d.hit])});await flush()
 f.vm.selected=['policy'];f.vm.query='Python';await f.vm.search();assert.equal(f.vm.hits.length,1)
 unavailable=true;await f.vm.load();assert.equal(f.vm.hits.length,0);assert.equal(f.vm.canSearch,false);assert.equal(f.vm.query,'Python');assert.match(f.vm.error,/暂不可用/)
})
