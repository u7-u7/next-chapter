import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fixture } from '../../test-utils/vueFixture'
import { requireSuccess } from './state'
test('generation API preserves scope/request config and only approved payloads; no roadmap save',async t=>{
 const f=fixture(t),scope={},signal=new AbortController().signal,calls:{method:string;url:string;body?:unknown;config:unknown}[]=[]
 const api=f.evaluate(readFileSync(new URL('../../api/careerRoadmapGeneration.ts',import.meta.url),'utf8'),{
  '@/utils/request':{get:async(url:string,config:unknown)=>{calls.push({method:'get',url,config});return {success:true,data:{}}},post:async(url:string,body:unknown,config:unknown)=>{calls.push({method:'post',url,body,config});return {success:true,data:{}}}},
  './career':{careerScoped:async(s:unknown,fn:()=>unknown)=>{assert.equal(s,scope);return fn()},careerRequestConfig:(s:unknown,signal:unknown)=>({scope:s,signal})},
  '../views/career/state':{requireSuccess},
 }).careerRoadmapGenerationClient(scope)
 await api.capabilities(signal);await api.preview({roadmapId:'plan/a',revision:3,modelId:'model',owner:'ignored',expectedContent:{generation_seed:{source_refs:[],resources:[]}}},signal);await api.intent('intent/a',signal);await api.confirm('intent/a','stable');await api.run('run/a',signal);await api.output('run/a',signal);await api.cancel('run/a')
 assert.deepEqual(calls.map(c=>[c.method,c.url]),[['get','/api/v1/career/roadmap-generation-capabilities'],['post','/api/v1/career/roadmaps/plan%2Fa/generation-intents'],['get','/api/v1/career/roadmap-generation-intents/intent%2Fa'],['post','/api/v1/career/roadmap-generation-intents/intent%2Fa/confirm'],['get','/api/v1/career/roadmap-generations/run%2Fa'],['get','/api/v1/career/roadmap-generations/run%2Fa/output'],['post','/api/v1/career/roadmap-generations/run%2Fa/cancel']])
 assert.equal(JSON.stringify(calls[1]?.body),JSON.stringify({expected_revision:3,model_id:'model'}));assert.equal(JSON.stringify(calls[3]?.body),JSON.stringify({approve_confirmed:true,idempotency_key:'stable'}));assert.ok(calls.every(c=>(c.config as any).scope===scope))
})

test('generation API sends an independent copy of selected task IDs, without client snapshot fields',async t=>{
 const f=fixture(t),ids=['11111111-1111-4111-8111-111111111111'];let body:unknown
 const api=f.evaluate(readFileSync(new URL('../../api/careerRoadmapGeneration.ts',import.meta.url),'utf8'),{'@/utils/request':{get:async()=>({success:true,data:{}}),post:async(_u:string,b:unknown)=>{body=b;return{success:true,data:{}}}},'./career':{careerScoped:async(_s:unknown,fn:()=>unknown)=>fn(),careerRequestConfig:()=>({})},'../views/career/state':{requireSuccess}}).careerRoadmapGenerationClient({})
 await api.preview({roadmapId:'plan',revision:2,modelId:'model',adjustmentTaskIds:ids,expectedContent:{private:'not submitted directly'}});ids.push('22222222-2222-4222-8222-222222222222');assert.equal(JSON.stringify(body),JSON.stringify({expected_revision:2,model_id:'model',adjustment_task_ids:['11111111-1111-4111-8111-111111111111']}))
})
