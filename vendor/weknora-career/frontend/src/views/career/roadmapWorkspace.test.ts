import assert from 'node:assert/strict'
import test from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture'
import { ref } from 'vue'
import { emptyRoadmap } from './roadmap'

test('workspace resets save confirmation synchronously after nested draft edits and replacement', async t => {
  const f=fixture(t)
  const {vm}=f.component(new URL('./CareerRoadmapWorkspace.vue',import.meta.url),{
    'vue-router':{onBeforeRouteLeave(){}},
    './useCareerScope':{useCareerScope:()=>({guard:{ensureCurrent:()=>true},changed:ref(false),reload(){}})},
    '@/api/careerRoadmap':{careerRoadmapClient:()=>({list:async()=>({success:true,data:[],total:0})})},
  })
  await flush()
  vm.draft={...emptyRoadmap(),tasks:[{id:'task',title:'Before',description:'',skill_keys:[],estimate_minutes:30,scheduled_date:'2026-10-31',dependency_ids:[],resources:[{title:'Resource',url:''}],source_refs:[]}]}
  vm.confirmed=true
  vm.draft.tasks[0].title='After'
  assert.equal(vm.confirmed,false)
  vm.confirmed=true;vm.draft.tasks[0].resources[0].title='Changed'
  assert.equal(vm.confirmed,false)
  vm.confirmed=true;vm.draft=emptyRoadmap()
  assert.equal(vm.confirmed,false)
  vm.confirmed=true;assert.equal(vm.confirmed,true)
})

test('workspace blocks navigation during generation sending and asks before abandoning uncertain recovery', async t => {
  const f=fixture(t);let prompts=0;Object.assign(f.window,{confirm:()=>{prompts++;return false}})
  const {vm}=f.component(new URL('./CareerRoadmapWorkspace.vue',import.meta.url),{
    'vue-router':{onBeforeRouteLeave(){}},
    './useCareerScope':{useCareerScope:()=>({guard:{ensureCurrent:()=>true},changed:ref(false),reload(){}})},
    '@/api/careerRoadmap':{careerRoadmapClient:()=>({list:async()=>({success:true,data:[],total:0})})},
  });await flush()
  vm.generationBlocking=true;vm.generationBusy=true
  assert.equal(vm.leave(),false);assert.equal(prompts,0)
  vm.generationBusy=false;vm.generationReceipt={intentId:'intent',key:'key',runId:null}
  assert.equal(vm.leave(),false);assert.equal(prompts,1)
  assert.equal(vm.locked,true)
  vm.generationBlocking=false;assert.equal(vm.locked,true) // Orphaned receipt still blocks independent writes.
  vm.discardGenerationReceipt();assert.notEqual(vm.generationReceipt,null) // Declining does not release the lock.
})

test('generated proposal import rejects wrong revision and remains an unconfirmed editable draft without saving', async t => {
  const f=fixture(t);let writes=0
  const {vm}=f.component(new URL('./CareerRoadmapWorkspace.vue',import.meta.url),{
    'vue-router':{onBeforeRouteLeave(){}},
    './useCareerScope':{useCareerScope:()=>({guard:{ensureCurrent:()=>true},changed:ref(false),reload(){}})},
    '@/api/careerRoadmap':{careerRoadmapClient:()=>({list:async()=>({success:true,data:[],total:0}),mutate:async()=>{writes++;return {success:false}}})},
  });await flush()
  vm.state.current={...emptyRoadmap(),id:'plan',revision:1}
  vm.loadGenerated({run_id:'run',roadmap_id:'plan',base_revision:2,proposal:emptyRoadmap()})
  assert.equal(vm.draft,null)
  vm.loadGenerated({run_id:'run',roadmap_id:'plan',base_revision:1,proposal:{...emptyRoadmap(),tasks:[{id:'task',title:'Study',description:'',skill_keys:[],estimate_minutes:30,scheduled_date:'2026-10-30',dependency_ids:[],resources:[],source_refs:[]}]}})
  assert.notEqual(vm.draft,null);assert.equal(vm.confirmed,false);assert.equal(writes,0)
  await vm.save();assert.equal(writes,0)
})

const learningRef={kind:'match_requirement' as const,report_id:'11111111-1111-4111-8111-111111111111',revision:1,requirement_id:'22222222-2222-4222-8222-222222222222'}
function initialWorkspaceContent(){return {...emptyRoadmap(),confirmed_goal:{title:'SYNTHETIC initial roadmap',target_role:'Developer',skills:['Go'],user_confirmed:true},timezone:'UTC',window_start:'2026-11-06',generation_seed:{source_refs:[{...learningRef}],resources:[]}}}
test('initial workspace creates a goal-only draft and source selection never fabricates a task or authorizes generation',async t=>{
 const f=fixture(t),{vm}=f.component(new URL('./CareerRoadmapWorkspace.vue',import.meta.url),{'vue-router':{onBeforeRouteLeave(){}},'./useCareerScope':{useCareerScope:()=>({guard:{ensureCurrent:()=>true},changed:ref(false),reload(){}})},'@/api/careerRoadmap':{careerRoadmapClient:()=>({list:async()=>({success:true,data:[],total:0})})}});await flush()
 vm.edit(true,true);assert.equal(vm.draft.tasks.length,0);assert.equal(vm.draft.generation_seed.source_refs.length,0);assert.equal(vm.draftCanSave,false);Object.assign(vm.draft,initialWorkspaceContent());assert.equal(vm.draftCanSave,true);assert.equal(vm.confirmed,false)
 vm.addSeedSource({...learningRef});assert.equal(vm.draft.generation_seed.source_refs.length,1);vm.confirmed=true;vm.draft.generation_seed.resources.push({title:'Unverified resource',url:'https://example.invalid/learn'});assert.equal(vm.confirmed,false);assert.equal(vm.draft.tasks.length,0);assert.equal(vm.draftCanSave,true)
})
test('initial generated proposal preserves seed, rejects replacement, and only loads into an unchecked editor',async t=>{
 const f=fixture(t);let writes=0;const {vm}=f.component(new URL('./CareerRoadmapWorkspace.vue',import.meta.url),{'vue-router':{onBeforeRouteLeave(){}},'./useCareerScope':{useCareerScope:()=>({guard:{ensureCurrent:()=>true},changed:ref(false),reload(){}})},'@/api/careerRoadmap':{careerRoadmapClient:()=>({list:async()=>({success:true,data:[],total:0}),mutate:async()=>{writes++;return{success:false}}})}});await flush()
 const base=initialWorkspaceContent();vm.state.current={...base,id:'plan',revision:1};const tasks=[{id:'task',title:'Study',description:'',skill_keys:[],estimate_minutes:30,scheduled_date:'2026-11-06',dependency_ids:[],resources:[],source_refs:[learningRef]}]
 vm.loadGenerated({run_id:'run',roadmap_id:'plan',base_revision:1,proposal:{...base,generation_seed:{source_refs:[],resources:[]},tasks}});assert.equal(vm.draft,null)
 vm.loadGenerated({run_id:'run',roadmap_id:'plan',base_revision:1,proposal:{...base,tasks}});assert.equal(vm.draft.tasks.length,1);assert.equal(vm.draft.generation_seed.source_refs.length,1);assert.equal(vm.confirmed,false);assert.equal(writes,0);await vm.save();assert.equal(writes,0)
})
test('goal-only workspace rejects checkins and replan application before constructing any request',async t=>{
 const f=fixture(t);let writes=0;const {vm}=f.component(new URL('./CareerRoadmapWorkspace.vue',import.meta.url),{'vue-router':{onBeforeRouteLeave(){}},'./useCareerScope':{useCareerScope:()=>({guard:{ensureCurrent:()=>true},changed:ref(false),reload(){}})},'@/api/careerRoadmap':{careerRoadmapClient:()=>({list:async()=>({success:true,data:[],total:0}),mutate:async()=>{writes++;return{success:false}}})}});await flush()
 vm.state.current={...initialWorkspaceContent(),id:'plan',revision:1};vm.checkTask='unavailable';vm.checkDate='2026-11-06';await vm.checkin();vm.state.preview={base_revision:1};await vm.apply();assert.equal(writes,0)
})
test('seed source picker rejects supported facts as initial gap material, and disabled reads cannot restore stale source data',async t=>{
 const f=fixture(t),d={report:initialWorkspaceContent().generation_seed.source_refs[0]};let finish!:(v:{success:boolean;data:unknown})=>void;const pendingReport=new Promise<{success:boolean;data:unknown}>(resolve=>{finish=resolve})
 const {vm}=f.component(new URL('./RoadmapSourcePicker.vue',import.meta.url),{'@/api/career':{getCareerMatch:()=>pendingReport},'@/api/careerInterview':{careerInterviewClient:()=>({})},'@/api/careerInterviewGeneration':{careerInterviewGenerationClient:()=>({})},'@/components/career/interview/evidence':{rubricLabels:{},validInterviewReview:()=>false}},{scope:{ensureCurrent:()=>true},disabled:false,learningSeed:true})
 vm.report={id:learningRef.report_id,revision:1,assessments:[{requirement_id:learningRef.requirement_id,status:'supported'}]};vm.choose(d.report);assert.equal(vm.candidate,null);vm.report.assessments[0].status='unknown';vm.choose(d.report);assert.equal(vm.candidate.requirement_id,learningRef.requirement_id);assert.equal(vm.confirmed,false)
 const reading=vm.loadMatch(learningRef.report_id);vm.$.props.disabled=true;finish({success:true,data:{id:learningRef.report_id,revision:1,assessments:[]}});await reading;assert.equal(vm.report,null);assert.equal(vm.candidate,null)
})
