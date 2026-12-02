import assert from 'node:assert/strict'
import test from 'node:test'
import {fixture,flush} from '../../test-utils/vueFixture'
import {createCareerScopeGuard} from './scope'
import * as state from './state'
import * as preferences from './preferences'
import type{PreferencePage,PreferenceWrite}from '../../types/careerPreferences'
const success=<T>(data:T)=>({success:true,data})
const initial=():PreferencePage=>({preferences:{revision:1,preferred_chat_model_id:'one',allow_model_transmission:false,allow_interview_memory:false,daily_model_call_limit:3,created_at:'',updated_at:''},usage:{utc_date:'2026-11-05',reserved_requests:0,remaining_requests:3},models:[{id:'one',model_name:'synthetic',provider:'synthetic',destination:'https://synthetic.invalid/v1'}],models_available:true})
function setup(t:Parameters<typeof fixture>[0],clientOverrides:Record<string,unknown>={}){
 const token='test.'+Buffer.from(JSON.stringify({user_id:'preferences-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature'
 const values=new Map([['weknora_user',JSON.stringify({id:'preferences-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(key:string)=>values.get(key)??null,setItem:(key:string,value:string)=>{values.set(key,value)},removeItem:(key:string)=>{values.delete(key)}}
 const f=fixture(t,storage);let clear=()=>{};const guard=createCareerScopeGuard(storage,()=>clear())
 let leave=()=>true
 const client={get:async()=>success(initial()),put:async(body:PreferenceWrite)=>success({...initial(),preferences:{...initial().preferences,...preferences.preferenceFields(body),revision:body.expected_revision+1}}),...clientOverrides}
 const c=f.component(new URL('./CareerPreferencesEditor.vue',import.meta.url),{'@/api/careerPreferences':{careerPreferencesClient:()=>client},'./preferences':preferences,'./state':state,'./useCareerScope':{useCareerScope:(cb:()=>void)=>{clear=cb;return{guard,changed:{value:false},reload:()=>{}}}},'vue-router':{onBeforeRouteLeave:(cb:()=>boolean)=>{leave=cb}}})
 return {...f,...c,guard,values,leave:()=>leave(),client}
}
test('personal settings mount reads only and save persists a complete revision-bound body',async t=>{
 const writes:PreferenceWrite[]=[],f=setup(t,{put:async(body:PreferenceWrite)=>{writes.push(JSON.parse(JSON.stringify(body)));return success({...initial(),preferences:{...initial().preferences,...body,revision:2}})}});await flush();assert.equal(writes.length,0)
 f.vm.draft.daily_model_call_limit=5;await f.vm.save();assert.equal(writes.length,1);assert.equal(writes[0].expected_revision,1);assert.equal(writes[0].daily_model_call_limit,5);assert.equal(f.vm.saved.preferences.revision,2);assert.equal(f.vm.dirty,false)
})
test('conflict retains draft and supports explicit rebase without silently replacing it',async t=>{
 let current=initial(),conflict=true
 const f=setup(t,{get:async()=>success(current),put:async(body:PreferenceWrite)=>{if(conflict)throw {status:409};return success({...current,preferences:{...current.preferences,...body,revision:3}})}});await flush()
 f.vm.draft.daily_model_call_limit=7;await f.vm.save();assert.equal(f.vm.draft.daily_model_call_limit,7)
 current={...initial(),preferences:{...initial().preferences,revision:2,daily_model_call_limit:4}}
 await f.vm.load();assert.equal(f.vm.fresh.preferences.revision,2);assert.equal(f.vm.draft.daily_model_call_limit,7)
 f.vm.rebase();assert.equal(f.vm.revision,1);assert.equal(f.vm.review.resolved,false)
 f.vm.conflictChoices.daily_model_call_limit='draft'
 f.vm.rebase();assert.equal(f.vm.revision,2);conflict=false;await f.vm.save();assert.equal(f.vm.saved.preferences.revision,3)
 assert.equal(f.vm.saved.preferences.daily_model_call_limit,7)
})
test('budget-only recovery does not revive model or memory permissions disabled in another client',async t=>{
 let current=initial()
 current.preferences.allow_model_transmission=true
 current.preferences.allow_interview_memory=true
 const writes:PreferenceWrite[]=[]
 const f=setup(t,{get:async()=>success(current),put:async(body:PreferenceWrite)=>{
  writes.push({...body})
  if(body.expected_revision!==current.preferences.revision)throw {status:409}
  current={...current,preferences:{...current.preferences,...preferences.preferenceFields(body),revision:body.expected_revision+1}}
  return success(current)
 }})
 await flush()
 f.vm.draft.daily_model_call_limit=7
 current={...current,preferences:{...current.preferences,revision:2,allow_model_transmission:false,allow_interview_memory:false}}
 await f.vm.save()
 await f.vm.load()
 f.vm.rebase()
 assert.equal(writes.length,1)
 assert.equal(f.vm.draft.allow_model_transmission,false)
 assert.equal(f.vm.draft.allow_interview_memory,false)
 assert.equal(f.vm.draft.daily_model_call_limit,7)
 await f.vm.save()
 assert.equal(writes.length,2)
 assert.equal(writes[1]?.allow_model_transmission,false)
 assert.equal(writes[1]?.allow_interview_memory,false)
})
test('a valid-looking success response with wrong accepted fields keeps the original request for read-back',async t=>{
 const f=setup(t,{put:async()=>success({...initial(),preferences:{...initial().preferences,revision:2,daily_model_call_limit:6}})})
 await flush()
 f.vm.draft.daily_model_call_limit=7
 await f.vm.save()
 assert.equal(f.vm.unknown,true)
 assert.equal(f.vm.saved.preferences.revision,1)
 assert.equal(f.vm.intent.daily_model_call_limit,7)
 assert.equal(f.vm.draft.daily_model_call_limit,7)
})
test('refreshing usage on the same revision preserves an immediately saveable draft',async t=>{
 const initialPage=initial()
 const f=setup(t,{get:async()=>success(initialPage)})
 await flush()
 f.vm.draft.daily_model_call_limit=9
 initialPage.usage.reserved_requests=2
 await f.vm.load()
 assert.equal(f.vm.saved.usage.reserved_requests,2)
 assert.equal(f.vm.fresh,null)
 assert.equal(f.vm.draft.daily_model_call_limit,9)
 await f.vm.save()
 assert.equal(f.vm.saved.preferences.daily_model_call_limit,9)
})
test('unknown save locks editing until a matching server read reconciles the original intent',async t=>{
 let current=initial()
 const f=setup(t,{get:async()=>success(current),put:async(body:PreferenceWrite)=>{current={...initial(),preferences:{...initial().preferences,...body,revision:2}};throw {status:503}}});await flush()
 f.vm.draft.daily_model_call_limit=8;await f.vm.save();assert.equal(f.vm.unknown,true);assert.ok(f.vm.intent)
 await f.vm.load();assert.equal(f.vm.unknown,false);assert.equal(f.vm.intent,null);assert.equal(f.vm.saved.preferences.daily_model_call_limit,8)
})
test('dirty settings block navigation and cancel restores the saved revision',async t=>{
 const f=setup(t);await flush();f.vm.draft.allow_model_transmission=true;assert.equal(f.leave(),false);f.vm.cancel();assert.equal(f.leave(),true);assert.equal(f.vm.draft.allow_model_transmission,false)
})
test('private denial clears preferences, draft and pending intent',async t=>{
 const f=setup(t,{put:async()=>{throw {response:{status:403}}}});await flush();f.vm.draft.allow_model_transmission=true;await f.vm.save();assert.equal(f.vm.saved,null);assert.equal(f.vm.draft.allow_model_transmission,false);assert.equal(f.vm.intent,null)
})
test('default model action is offered only within current allowed model IDs and respects personal budget',async t=>{
 const f=setup(t),events:boolean[]=[],choices:string[]=[]
 const c=f.component(new URL('../../components/career/CareerModelPreference.vue',import.meta.url),{'../../api/careerPreferences':{careerPreferencesClient:()=>({get:async()=>success({...initial(),preferences:{...initial().preferences,allow_model_transmission:true}})})},'../../views/career/preferences':preferences,'../../views/career/state':state},{scope:f.guard,modelIds:['one'],onBlocked:(v:boolean)=>events.push(v),onChoose:(id:string)=>choices.push(id)})
 await flush();assert.equal(c.vm.preferred,'one');assert.equal(c.vm.blocked,false);assert.equal(events[0],true)
 c.vm.choosePreferred();assert.deepEqual(choices,['one'])
 c.vm.$.props.modelIds=['another'];c.vm.choosePreferred();assert.deepEqual(choices,['one'])
 c.vm.$.props.modelIds=['one']
 c.vm.page={...initial(),usage:{...initial().usage,remaining_requests:0}};await flush();assert.equal(c.vm.blocked,true)
 c.vm.choosePreferred();assert.deepEqual(choices,['one'])
})
test('a confirmed-request refresh rereads budget and cannot be overwritten by an older pending read',async t=>{
 const f=setup(t);let reads=0,finish!: (value:unknown)=>void
 const c=f.component(new URL('../../components/career/CareerModelPreference.vue',import.meta.url),{'../../api/careerPreferences':{careerPreferencesClient:()=>({get:async()=>{reads++;if(reads===2)return new Promise(resolve=>{finish=resolve});return success({...initial(),preferences:{...initial().preferences,allow_model_transmission:true},usage:{...initial().usage,reserved_requests:reads===1?0:3,remaining_requests:reads===1?3:0}})}})},'../../views/career/preferences':preferences,'../../views/career/state':state},{scope:f.guard,modelIds:['one'],refreshKey:0})
 await flush();assert.equal(c.vm.page.usage.reserved_requests,0)
 c.vm.$.props.refreshKey=1;await flush();c.vm.$.props.refreshKey=2;await flush();assert.equal(c.vm.blocked,true);assert.equal(c.vm.page.usage.reserved_requests,3)
 finish(success({...initial(),usage:{...initial().usage,reserved_requests:1,remaining_requests:2}}));await flush();assert.equal(c.vm.page.usage.reserved_requests,3);assert.equal(reads,3)
})

test('the UTC answer summary accepts exact per-currency amounts and shows missing estimates',async t=>{
 const page=initial()
 page.usage={...page.usage,reserved_requests:6,remaining_requests:0,answers:{
  reserved_requests:5,reported_requests:4,reported_failures:1,prompt_tokens:111,completion_tokens:9,total_tokens:120,
  estimates:[{currency:'CNY',amount_picos:'0',requests:1},{currency:'USD',amount_picos:'2100000000302500000',requests:2}],
 }}
 const f=setup(t,{get:async()=>success(page)})
 await flush()
 assert.equal(f.vm.dailyAnswers.reported_failures,1)
 assert.equal(f.vm.estimatedRequests,3)
 assert.equal(preferences.formatAnswerCostAmount('USD',page.usage.answers!.estimates[1]!.amount_picos),'USD 2100000.0003025')
 assert.equal(preferences.validPreferences(initial()),true)
 const broken=structuredClone(page)
 broken.usage.answers!.estimates[1]!.amount_picos='1e3'
 assert.equal(preferences.validPreferences(broken),false)
})
