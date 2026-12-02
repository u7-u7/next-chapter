import assert from 'node:assert/strict'
import test from 'node:test'
import{fixture,flush}from '../../test-utils/vueFixture'
import{createCareerScopeGuard}from './scope'
import * as state from './state'
import * as preferences from './preferences'
import * as credentials from './credentials'
import type{CredentialPage,CredentialWrite}from '../../types/careerCredentials'
const initial=():CredentialPage=>({encryption_available:true,stored:[],targets:[{model_id:'one',revision:0,mode:'deployment',updated_at:'',provider:'synthetic',model_name:'SYNTHETIC model',destination:'https://synthetic.invalid'}]})
const success=<T>(data:T)=>({success:true,data})
function setup(t:Parameters<typeof fixture>[0],overrides:Record<string,unknown>={}){
 const token='test.'+Buffer.from(JSON.stringify({user_id:'credential-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature'
 const values=new Map([['weknora_user',JSON.stringify({id:'credential-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(k:string)=>values.get(k)??null,setItem:(k:string,v:string)=>{values.set(k,v)},removeItem:(k:string)=>{values.delete(k)}}
 const f=fixture(t,storage);Object.assign(f.window,{location:{protocol:'https:',hostname:'synthetic.invalid'}})
 let clear=()=>{},leave=()=>true;const guard=createCareerScopeGuard(storage,()=>clear())
 const client={get:async()=>success(initial()),put:async(id:string,body:CredentialWrite)=>success({model_id:id,revision:body.expected_revision+1,mode:body.mode,updated_at:''}),...overrides}
 const c=f.component(new URL('./CareerCredentialEditor.vue',import.meta.url),{'@/api/careerCredentials':{careerCredentialsClient:()=>client},'./credentials':credentials,'./preferences':preferences,'./state':state,'./useCareerScope':{useCareerScope:(cb:()=>void)=>{clear=cb;return{guard,changed:{value:false},reload:()=>{}}}},'vue-router':{onBeforeRouteLeave:(cb:()=>boolean)=>{leave=cb}}})
 return {...f,...c,guard,values,leave:()=>leave()}
}
test('credential input requires encrypted storage and secure origin and rejects controls',()=>{
 assert.equal(credentials.credentialInputTransport('http:','public.example'),false);assert.equal(credentials.credentialInputTransport('https:','public.example'),true);assert.equal(credentials.credentialInputTransport('http:','127.0.0.1'),true)
 assert.equal(credentials.credentialKeyValid('SYNTHETIC-VISIBLE-KEY'),true);assert.equal(credentials.credentialKeyValid(' key'),false);assert.equal(credentials.credentialKeyValid('key\n'),false);assert.equal(credentials.credentialKeyValid('x'.repeat(4097)),false)
})
test('credential targets distinguish text embedding and reject unknown model purposes',()=>{
 const page=initial();page.targets[0].model_type='Embedding';assert.equal(credentials.credentialPageValid(page),true)
 page.targets[0].model_type='KnowledgeQA';assert.equal(credentials.credentialPageValid(page),true)
 Reflect.set(page.targets[0],'model_type','Rerank');assert.equal(credentials.credentialPageValid(page),false)
})
test('mount reads metadata only and dispatch clears secret input before response',async t=>{
 let finish:((v:unknown)=>void)|undefined;let sent:CredentialWrite|undefined
 const f=setup(t,{put:async(_id:string,body:CredentialWrite)=>{sent={...body};return new Promise(resolve=>{finish=resolve})}});await flush();f.vm.selected='one';f.vm.keyInput='SYNTHETIC-INPUT-KEY'
 const saving=f.vm.save('personal');assert.equal(f.vm.keyInput,'');assert.equal(f.vm.busy,true);assert.equal(sent?.api_key,'SYNTHETIC-INPUT-KEY')
 finish?.(success({model_id:'one',revision:1,mode:'personal',updated_at:''}));await saving;assert.equal(f.vm.state.mode,'personal');assert.equal(f.vm.keyInput,'');assert.equal([...f.values.values()].some(v=>v.includes('SYNTHETIC-INPUT-KEY')),false)
})
test('unknown write never retries a key and requires explicit acknowledgement of fresh metadata',async t=>{
 let writes=0
 const f=setup(t,{put:async()=>{writes++;throw {status:503}}});await flush();f.vm.selected='one';f.vm.keyInput='SYNTHETIC-INPUT-KEY';await f.vm.save('personal');assert.equal(f.vm.unknown,true);assert.equal(f.vm.keyInput,'');assert.equal(f.leave(),false)
 await f.vm.save('personal');assert.equal(writes,1);await f.vm.load();assert.equal(f.vm.unknown,true);assert.equal(f.vm.reconciled,true);f.vm.acknowledge();assert.equal(f.vm.unknown,false);assert.equal(f.vm.keyInput,'')
})
test('blocking and deployment fallback require explicit confirmation and send no key',async t=>{
 const writes:CredentialWrite[]=[];const f=setup(t,{put:async(id:string,body:CredentialWrite)=>{writes.push({...body});return success({model_id:id,revision:body.expected_revision+1,mode:body.mode,updated_at:''})}});await flush();f.vm.selected='one'
 await f.vm.save('deployment');assert.equal(writes.length,0);f.vm.pendingMode='blocked';await f.vm.save('blocked');assert.equal(writes[0].api_key,'');assert.equal(f.vm.state.mode,'blocked')
 f.vm.pendingMode='deployment';await f.vm.save('deployment');assert.equal(writes[1].expected_revision,1);assert.equal(writes[1].api_key,'');assert.equal(f.vm.state.mode,'deployment')
})
test('scope change clears password and late responses cannot restore old metadata',async t=>{
 let finish:((v:unknown)=>void)|undefined;const f=setup(t,{put:async()=>new Promise(resolve=>{finish=resolve})});await flush();f.vm.selected='one';f.vm.keyInput='SYNTHETIC-INPUT-KEY';const saving=f.vm.save('personal');f.guard.invalidate();assert.equal(f.vm.page,null);assert.equal(f.vm.keyInput,'')
 finish?.(success({model_id:'one',revision:1,mode:'personal',updated_at:''}));await saving;assert.equal(f.vm.page,null);assert.equal(f.vm.keyInput,'')
})
