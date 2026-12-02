import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { createGenerationDisclosure, initialDisclosureState, type GenerationDisclosureClient, type GenerationDisclosureState } from './generationDisclosure'
import type { CareerGenerationIntent, CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
const instant = 2_000_000
const intent = (): CareerGenerationIntent => ({ id:'i1', composition_id:'c1', boundary_revision:2, model_id:'m1',provider:'test',model_name:'synthetic', destination:'https://provider.invalid', exact_payload:{groups:[{id:'g1',kind:'experience',members:[{id:'v1',field:'statement',value:'<script>private</script>',origin:'source_literal'}]}],requirements:[{id:'q1',value:'JD',origin:'manual'}]},created_at:new Date(instant).toISOString(),expires_at:new Date(instant+300_000).toISOString(),consumed:false,parent_run_id:null,prior_delivery_may_have_occurred:false })
const run = (): CareerGenerationRun => ({id:'r1', composition_id:'c1',boundary_revision:2,model_id:'m1',status:'queued',attempt:1,parent_run_id:null,created_at:'now',started_at:null,finished_at:null,deadline_at:'later',consented_at:'now',delivery_may_have_occurred:false,error_code:'',has_proposal:false})
function setup() {
 let now=instant, live=true, issues=0;const confirmations:unknown[]=[]
 const scope: CareerScopeGuard={ensureCurrent:()=>live,assertCurrent(){if(!live)throw Error('scope')},assertRequest(){},observeStorage(){},invalidate(){live=false},dispose(){live=false}}
 const client:GenerationDisclosureClient={async issue(){issues++;return intent()},async get(){return intent()},async confirm(id,key){confirmations.push([id,key]);return run()}}
 const state=initialDisclosureState(), control=createGenerationDisclosure(state,client,scope,()=>now,()=> 'stable-request')
 return {state,control,client,scope,confirmations,issues:()=>issues,setTime:(n:number)=>{now=n}}
}
test('preview requires separate explicit consent and submits only a single stable intent/key',async()=>{
 const f=setup();await f.control.load('c1',2,'m1');assert.equal(f.state.approved,false)
 await f.control.submit();assert.equal(f.confirmations.length,0)
 f.control.approve(true);await f.control.submit();assert.deepEqual(f.confirmations,[['i1','stable-request']]);assert.equal(f.state.phase,'submitted');assert.equal(f.state.intent,null)
 await f.control.submit();await f.control.load('c1',2,'m1');assert.equal(f.issues(),1)
})
test('double clicks and uncertain outcome never auto issue or auto confirm again; explicit recover reuses same key',async()=>{
 const f=setup();let reject!:(e:Error)=>void;let calls=0
 f.client.confirm=async(id,key)=>{f.confirmations.push([id,key]);calls++; if(calls===1)return new Promise((_,r)=>{reject=r});return run()}
 await f.control.load('c1',2,'m1');f.control.approve(true);const pending=f.control.submit();await f.control.submit();assert.equal(calls,1)
 reject(Error('secret error must not be shown'));await pending;assert.equal(f.state.phase,'uncertain');assert.ok(!f.state.message.includes('secret'))
 await f.control.load('c1',2,'m1');assert.equal(f.issues(),1);f.control.dismiss();assert.equal(f.state.phase,'uncertain')
 await f.control.recover();assert.deepEqual(f.confirmations,[['i1','stable-request'],['i1','stable-request']]);assert.equal(f.state.phase,'submitted')
})
test('scope/source invalidation drops private preview and late load/confirm responses',async()=>{
 const f=setup();let resolve!:(v:CareerGenerationIntent)=>void
 f.client.issue=async()=>new Promise(r=>{resolve=r});const pending=f.control.load('c1',2,'m1');f.control.invalidate();resolve(intent());await pending;assert.equal(f.state.intent,null);assert.equal(f.state.phase,'invalidated')
 f.client.issue=async()=>intent();await f.control.load('c1',2,'m1');f.control.approve(true)
 let finish!:(r:CareerGenerationRun)=>void;f.client.confirm=async()=>new Promise(r=>{finish=r});const send=f.control.submit();f.scope.invalidate();finish(run());await send
 assert.equal(f.state.intent,null);assert.equal(f.state.run,null);assert.equal(f.state.phase,'invalidated')
})
test('expiry fails closed and clears private payload, with no confirmation or new intent',async()=>{
 const f=setup();await f.control.load('c1',2,'m1');f.control.approve(true);f.setTime(instant+300_001);await f.control.submit()
 assert.equal(f.state.phase,'expired');assert.equal(f.state.intent,null);assert.equal(f.confirmations.length,0);assert.equal(f.issues(),1)
})
test('malformed, foreign, consumed and expired previews fail closed',async()=>{
 for (const patch of [{composition_id:'foreign'},{model_id:'foreign'},{boundary_revision:3},{consumed:true},{expires_at:'invalid'},{expires_at:new Date(instant-1).toISOString()},{exact_payload:null},{parent_run_id:'unexpected'}]) {
  const f=setup();f.client.issue=async()=>Object.assign(intent(),patch) as CareerGenerationIntent;await f.control.load('c1',2,'m1');f.control.approve(true);await f.control.submit();assert.equal(f.state.phase,'error');assert.equal(f.state.intent,null);assert.equal(f.confirmations.length,0)
 }
})
test('closing preview does not send; new retry intent must be explicitly requested with prior run binding',async()=>{
 const f=setup();await f.control.load('c1',2,'m1');f.control.approve(true);f.control.dismiss();assert.equal(f.confirmations.length,0);assert.equal(f.state.intent,null)
 f.client.issue=async(_c,_r,_m,parent)=>({...intent(),id:'new',parent_run_id:parent||null,prior_delivery_may_have_occurred:true})
 await f.control.load('c1',2,'m1','old-run');assert.equal(f.state.approved,false);assert.equal((f.state.intent as CareerGenerationIntent | null)?.prior_delivery_may_have_occurred,true)
})
test('SFC compiles, safely renders exact text with separate checked consent and synchronous reset',()=>{
 const source=readFileSync(new URL('./CareerGenerationDisclosure.vue',import.meta.url),'utf8'),{descriptor,errors}=parse(source)
 assert.deepEqual(errors,[]);assert.ok(compileScript(descriptor,{id:'disclosure'}).content)
 assert.deepEqual(compileTemplate({source:descriptor.template!.content,filename:'CareerGenerationDisclosure.vue',id:'disclosure'}).errors,[])
 assert.doesNotMatch(source,/v-html|localStorage|sessionStorage/);assert.match(source,/<pre>\{\{ selectedJSON \}\}<\/pre>/);assert.match(source,/flush: 'sync'/)
 assert.match(source,/不是自动脱敏/);assert.match(source,/可能已被服务商执行或收费/);assert.match(source,/不含固定的系统约束和输出格式提示词/)
})
test('API only sends explicit approved/key; reuses existing scope guard and encodes identifiers',()=>{
 const s=readFileSync(new URL('../../api/careerGeneration.ts',import.meta.url),'utf8')
 assert.match(s,/careerScoped/);assert.match(s,/careerRequestConfig/);assert.match(s,/approved: true, idempotency_key: key/);assert.match(s,/encodeURIComponent\(id\)/)
 assert.doesNotMatch(s,/payload_digest|model_digest|tenant_id|subject_id|raw_prompt/)
})

import * as vue from 'vue'
import * as disclosure from './generationDisclosure'
import { fixture } from '../../test-utils/vueFixture'
test('mounted disclosure clears on revision change, ignores late response and emits plain submitted run', async t => {
 const f=fixture(t),setupState=setup(),emitted:CareerGenerationRun[]=[]
 const {vm}=f.component(new URL('./CareerGenerationDisclosure.vue',import.meta.url),{'./generationDisclosure':{...disclosure,createGenerationDisclosure:(s:GenerationDisclosureState,c:GenerationDisclosureClient,g:CareerScopeGuard)=>disclosure.createGenerationDisclosure(s,c,g,()=>instant,()=> 'stable')}},{scopeKey:'u1:t1',sourceKey:'s1',compositionId:'c1',revision:2,modelId:'m1',scope:setupState.scope,client:setupState.client,onSubmitted:(r:CareerGenerationRun)=>emitted.push(r)})
 await vm.load();vm.approve({target:{checked:true}});assert.equal(vm.state.approved,true)
 vm.$.props.sourceKey='s2';assert.equal(vm.state.intent,null);assert.equal(vm.state.approved,false)
 await vm.load();vm.approve({target:{checked:true}});await vm.send();assert.equal(emitted.length,1);assert.equal(emitted[0].id,'r1')
 vm.$.props.scopeKey='u2:t1';assert.equal(vm.state.run,null);assert.equal(vm.state.intent,null)
})
test('API client uses endpoint contract and no provider/config/payload input',async t=>{
 const f=fixture(t), source=readFileSync(new URL('../../api/careerGeneration.ts',import.meta.url),'utf8'),calls:any[]=[]
 const mod=f.evaluate(source,{'@/utils/request':{post:async(...args:any[])=>{calls.push(['POST',...args]);return {success:true,data:args[0].endsWith('/confirm')?run():intent()}},get:async(...args:any[])=>{calls.push(['GET',...args]);return {success:true,data:intent()}}},'./career':{careerRequestConfig:()=>({guard:true}),careerScoped:async(_scope:unknown,fn:()=>unknown)=>fn()}})
 const client=mod.careerGenerationDisclosureClient(setup().scope)
 await client.issue('c/1',2,'m1','old');await client.get('i/1');await client.confirm('i/1','stable')
 assert.equal(calls[0][1],'/api/v1/career/resume-compositions/c%2F1/generation-intents');assert.deepEqual(JSON.parse(JSON.stringify(calls[0][2])),{expected_revision:2,model_id:'m1',parent_run_id:'old'})
 assert.equal(calls[1][1],'/api/v1/career/generation-intents/i%2F1');assert.deepEqual(JSON.parse(JSON.stringify(calls[2][2])),{approved:true,idempotency_key:'stable'})
})
test('capability API is a scoped read and never falls back to native model list',async t=>{
 const f=fixture(t),calls:any[]=[]
 const mod=f.evaluate(readFileSync(new URL('../../api/careerGeneration.ts',import.meta.url),'utf8'),{'@/utils/request':{get:async(...args:any[])=>{calls.push(args);return {success:true,data:{available:false,reason:'disabled',models:[]}}},post:()=>{throw Error('unexpected write')}},'./career':{careerRequestConfig:()=>({guard:true}),careerScoped:async(_scope:unknown,fn:()=>unknown)=>fn()}})
 const result=await mod.getCareerGenerationCapabilities(setup().scope);assert.equal(result.data.available,false);assert.equal(calls.length,1);assert.equal(calls[0][0],'/api/v1/career/generation-capabilities');assert.equal(calls[0][1].guard,true)
})
test('unknown submit recovery never promises old-key recovery after source or model changes',()=>{
 const source=readFileSync(new URL('./CareerGenerationDisclosure.vue',import.meta.url),'utf8');assert.match(source,/若来源、边界或模型配置已变化，原请求核对也可能失败/);assert.match(source,/生成运行历史查看已存在的任务/);assert.match(source,/不要换新请求编号绕过限制/)
})

test('disabled state cannot erase an uncertain confirmation key and explicit recovery stays on the original intent',async t=>{
 const f=fixture(t),base=setup();let count=0;const keys:string[]=[];base.client.confirm=async(_id,key)=>{keys.push(key);count++;throw Error('network')}
 const {vm}=f.component(new URL('./CareerGenerationDisclosure.vue',import.meta.url),{'./generationDisclosure':{...disclosure,createGenerationDisclosure:(s:GenerationDisclosureState,c:GenerationDisclosureClient,g:CareerScopeGuard)=>createGenerationDisclosure(s,c,g,()=>instant,()=> 'original-key')}},{scopeKey:'one',sourceKey:'source',compositionId:'c1',revision:2,modelId:'m1',scope:base.scope,client:base.client,disabled:false})
 await vm.load();vm.approve({target:{checked:true}});await vm.send();assert.equal(vm.state.phase,'uncertain');vm.$.props.disabled=true;assert.equal(vm.state.intent.id,'i1');await vm.send(true);assert.deepEqual(keys,['original-key','original-key']);assert.equal(vm.state.phase,'uncertain')
})

test('legacy disclosure snapshots actual reactive intent and run DTOs without replacing native structuredClone',async()=>{
 const f=setup(),native=globalThis.structuredClone,state=vue.reactive(initialDisclosureState()),control=createGenerationDisclosure(state,f.client,f.scope,()=>instant,()=> 'reactive-legacy')
 f.client.issue=async()=>vue.reactive(intent());f.client.confirm=async()=>vue.reactive(run());assert.throws(()=>native(vue.reactive(intent())),{name:'DataCloneError'});await control.load('c1',2,'m1');control.approve(true);await control.submit();assert.equal(state.phase,'submitted');assert.equal(state.run?.id,'r1');assert.equal(globalThis.structuredClone,native)
})
