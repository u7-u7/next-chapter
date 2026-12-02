import test from 'node:test'
import assert from 'node:assert/strict'
import {fixture,flush} from '../../../test-utils/vueFixture'
const state={changed:false,match_changed:false,interview_source_changed:false,roadmap_changed:false,checkin_revoked:false}
const row={id:'m',revision:2,status:'confirmed',kind:'profile',content:'合成用户确认',usage_policy:{purposes:['interview_practice'],use_until:new Date(Date.now()+3600000).toISOString()},source_state:state,confirmed_revision:2}
function deferred<T>(){let resolve!:(v:T)=>void;const promise=new Promise<T>(r=>resolve=r);return{promise,resolve}}
function setup(t:Parameters<typeof fixture>[0],overrides:Record<string,unknown>={}){const f=fixture(t);return {...f,...f.component(new URL('./InterviewMemoryPicker.vue',import.meta.url),{'../../../api/careerMemory':{careerMemoryClient:()=>({list:async()=>({success:true,data:{items:[row],total:24,limit:20,offset:0}}),get:async()=>({success:true,data:row}),...overrides})}},{scope:{assertCurrent(){}},sessionId:'s',disabled:false})}}
test('mounted picker reads current confirmation pin without authorizing send or treating page as all',async t=>{const {vm}=setup(t);await vm.list();assert.equal(vm.total,24);await vm.choose(row);assert.equal(vm.selected[0].expected_revision,2);vm.$.props.disabled=true;assert.equal(vm.rows.length,0);assert.equal(vm.selected.length,1)})
test('mounted picker rejects changed revision and revoked source instead of silently repinning',async t=>{const {vm}=setup(t,{get:async()=>({success:true,data:{...row,revision:3,confirmed_revision:3}})});await vm.choose(row);assert.equal(vm.selected.length,0);assert.ok(vm.error);await vm.choose({...row,source_state:{...state,checkin_revoked:true}});assert.equal(vm.selected.length,0)})
test('late memory detail after session switch cannot restore previous private selection',async t=>{const delayed=deferred<any>();const {vm}=setup(t,{get:()=>delayed.promise});const selecting=vm.choose(row);vm.$.props.sessionId='other';await flush();delayed.resolve({success:true,data:row});await selecting;assert.equal(vm.selected.length,0);assert.equal(vm.rows.length,0)})

test('manual detail finishing after a recall choice cannot duplicate the same memory or exceed the remaining combined capacity',async t=>{const delayed=deferred<unknown>();const {vm}=setup(t,{get:()=>delayed.promise});const pending=vm.choose(row);vm.$.props.excludedMemoryIds=['m'];delayed.resolve({success:true,data:row});await pending;assert.equal(vm.selected.length,0);assert.ok(vm.error)})

test('manual picker leaves storage-only, wrong-purpose and expired confirmed memories unselectable',async t=>{
 const {vm}=setup(t);for(const policy of [undefined,{purposes:['learning_plan'],use_until:new Date(Date.now()+3600000).toISOString()},{purposes:['interview_practice'],use_until:new Date(0).toISOString()}]){await vm.choose({...row,usage_policy:policy});assert.equal(vm.selected.length,0)}
})
test('fresh detail must retain an active interview usage policy and loss of scope cannot publish a stale pin',async t=>{
 const {vm}=setup(t,{get:async()=>({success:true,data:{...row,usage_policy:{purposes:['interview_practice'],use_until:new Date(0).toISOString()}}})});await vm.choose(row);assert.equal(vm.selected.length,0);assert.ok(vm.error)
 vm.$.props.scope={assertCurrent(){throw{status:403}}};await vm.list();assert.equal(vm.rows.length,0);assert.equal(vm.selected.length,0);assert.equal(Object.keys(vm.policies).length,0)
})
