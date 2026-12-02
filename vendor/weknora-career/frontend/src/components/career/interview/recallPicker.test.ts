import assert from 'node:assert/strict'
import test from 'node:test'
import { fixture, flush } from '../../../test-utils/vueFixture'
import { recallPin, freshRecallPins, mergeInterviewMemories, type InterviewRecallChoice } from './recallPicker'
const memoryID='11111111-1111-4111-8111-111111111111',projectionID='22222222-2222-4222-8222-222222222222',queryID='33333333-3333-4333-8333-333333333333'
const expiresAt=new Date(Date.now()+300000).toISOString(),useUntil=new Date(Date.now()+3600000).toISOString()
const choice=():InterviewRecallChoice=>({queryId:queryID,expiresAt,memory:{projection_id:projectionID,memory_id:memoryID,memory_revision:2,kind:'preference',content:'SYNTHETIC_PRIVATE <b>逐步练习</b>',use_until:useUntil,usage_policy:{purposes:['interview_practice'],use_until:useUntil}}})
test('recall wire selection contains only exact identifiers and revision, never query/body/deadline metadata',()=>{
 const value=choice(),pin=recallPin(value,[],[]);assert.ok(pin);assert.deepEqual(pin.selection,{memory_id:memoryID,expected_revision:2,recall:{query_id:queryID,projection_id:projectionID}});assert.doesNotMatch(JSON.stringify(pin.selection),/content|queryExpiresAt|useUntil|use_until|逐步/)
})
test('manual and recalled choices merge deterministically without silently dropping duplicates or exceeding five',()=>{
 const pin=recallPin(choice(),[],[])!;const manual={memory_id:'other',expected_revision:3};assert.deepEqual(mergeInterviewMemories([manual],[pin.selection]),[manual,pin.selection]);assert.equal(mergeInterviewMemories([{memory_id:memoryID,expected_revision:2}],[pin.selection]),null)
 assert.equal(mergeInterviewMemories(Array.from({length:5},(_,i)=>({memory_id:`m${i}`,expected_revision:2})),[pin.selection]),null);assert.equal(mergeInterviewMemories([pin.selection],[]),null);assert.equal(mergeInterviewMemories([],[manual]),null)
})
test('expired, excluded, repeated or excess candidates cannot become newly selected memory pins',()=>{
 assert.equal(recallPin({...choice(),expiresAt:new Date(0).toISOString()},[],[]),null);assert.equal(recallPin({...choice(),memory:{...choice().memory,use_until:new Date(0).toISOString()}},[],[]),null);assert.equal(recallPin(choice(),[memoryID],[]),null)
 const pin=recallPin(choice(),[],[])!;assert.equal(recallPin(choice(),[],[pin]),null);assert.equal(recallPin(choice(),[],[],0),null);assert.equal(recallPin({...choice(),queryId:'invalid'},[],[]),null)
})
test('query TTL disables fresh selection without mutating pins used by an independently frozen model intent',()=>{
 const pin=recallPin(choice(),[],[])!,values=[pin],wire=JSON.stringify(pin.selection);assert.equal(freshRecallPins(values,Date.parse(expiresAt)-1),true);assert.equal(freshRecallPins(values,Date.parse(expiresAt)+1),false);assert.equal(values.length,1);assert.equal(JSON.stringify(values[0]!.selection),wire)
})
test('mounted session recall picker never auto-selects and clears old pins on session binding changes',async t=>{
 const f=fixture(t),seen:unknown[]=[]
 const {vm}=f.component(new URL('./InterviewRecallPicker.vue',import.meta.url),{},{scope:{ensureCurrent:()=>true},sessionKey:'session:model:question:r1',disabled:false,accessLocked:false,excludedMemoryIds:[],maxSelections:5,onChange:(v:unknown)=>seen.push(v)})
 assert.equal(vm.pins.length,0);vm.choose(choice());assert.equal(vm.pins.length,1);assert.equal(vm.pins[0].selection.recall.query_id,queryID)
 vm.$.props.sessionKey='other:model:question:r1';await flush();assert.equal(vm.pins.length,0);assert.ok(seen.length>=2)
 vm.$.props.excludedMemoryIds=[memoryID];vm.choose(choice());assert.equal(vm.pins.length,0);assert.ok(vm.error)
})
test('embedded recall results require an explicit live hit selection and emit no model or query send',async t=>{
 const f=fixture(t),chosen:unknown[]=[],counts={send:0,issue:0}
 const {vm}=f.component(new URL('../CareerMemoryRecall.vue',import.meta.url),{'../../api/careerMemoryRecall':{careerMemoryRecallClient:()=>({capabilities:async()=>({success:true,data:{available:true,recall_available:true,destination:'http://127.0.0.1:18105',max_use_hours:720}}),grants:async()=>({success:true,data:{items:[],total:0,limit:20,offset:0}}),history:async()=>({success:true,data:{items:[]}}),issue:async()=>{counts.issue++;throw Error('not allowed')},send:async()=>{counts.send++;throw Error('not allowed')}})}},{scope:{ensureCurrent:()=>true},disabled:false,scopeChanged:false,accessLost:false,fixedPurpose:'interview_practice',interviewSelection:true,onChoose:(v:unknown)=>chosen.push(v)})
 await flush();const candidate=choice();vm.state.result={query:{id:queryID,purpose:'interview_practice',expires_at:expiresAt},available:true,hits:[{...candidate.memory,score:4.2}]};assert.equal(chosen.length,0);vm.chooseHit(candidate.memory);assert.equal(chosen.length,1);assert.deepEqual(counts,{send:0,issue:0})
 vm.state.result.query.expires_at=new Date(0).toISOString();vm.chooseHit(candidate.memory);assert.equal(chosen.length,1)
})
