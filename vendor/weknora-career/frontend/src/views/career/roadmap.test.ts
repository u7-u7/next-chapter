import test from 'node:test'
import assert from 'node:assert/strict'
import { roadmapController,roadmapState,emptyRoadmap,emptyInitialRoadmap,roadmapContent,civilDays,safeResource,validRoadmapSeed,sameRoadmapSeed,canSaveRoadmap,validRoadmapProposal,rebaseRoadmapDraft } from './roadmap'
import type { RoadmapMutation,RoadmapView } from '../../types/careerRoadmap'
const view=(revision=1):RoadmapView=>({...emptyRoadmap(),tasks:[{id:'task',title:'Study',description:'',skill_keys:[],estimate_minutes:30,scheduled_date:'2026-10-30',dependency_ids:[],resources:[],source_refs:[]}],id:'plan',revision,origin:'manual_confirmed',window_days:30,resource_verification:'unverified',original_window_start:'2026-10-30',task_progress:[],checkins:[],revocations:[],created_at:'',updated_at:'',source_state:{changed:false,match_changed:false,interview_source_changed:false}})
const deferred=<T>()=>{let resolve!:(value:T)=>void;let reject!:(error:unknown)=>void;const promise=new Promise<T>((r,j)=>{resolve=r;reject=j});return {promise,resolve,reject}}
function fixture(){const calls:RoadmapMutation[]=[];const client={list:async()=>({success:true,data:[],total:0}),get:async()=>({success:true,data:view()}),revisions:async()=>({success:true,data:[],total:0}),preview:async()=>({success:true,data:{algorithm_version:'v',base_revision:1,window_start:'2026-10-30',daily_capacity_minutes:60,assignments:[],digest:'d'}}),mutate:async(r:RoadmapMutation)=>{calls.push(r);return {success:true,data:view(2)}}};const state=roadmapState();const c=roadmapController(state,client,()=>true);return {state,client,c,calls}}
const request=():RoadmapMutation=>({method:'post',id:'plan',action:'/checkins',body:{idempotency_key:'stable',note:'draft',expected_revision:1}})
test('civil days use exact calendar dates across DST, reject rollover',()=>{const days=civilDays('2026-10-25');assert.equal(days.length,30);assert.equal(days[29],'2026-11-23');assert.deepEqual(civilDays('2026-02-30'),[])})
test('resources reject active schemes/userinfo and remain HTTPS only',()=>{assert.equal(safeResource('https://example.com/learn'),'https://example.com/learn');for(const url of ['javascript:alert(1)','http://example.com','https://u:p@example.com','https://example.com/\n'])assert.equal(safeResource(url),null)})
test('unknown write keeps exact body and original key; explicit retry only',async()=>{const f=fixture();let n=0;f.client.mutate=async(r)=>{f.calls.push(r);if(++n===1)throw {response:{status:503}};return {success:true,data:view(2)}};const body=request();await f.c.write(body);body.body.note='changed';assert.equal(f.state.unknown,true);assert.equal(f.calls.length,1);await f.c.write();assert.deepEqual(f.calls[1],f.calls[0]);assert.equal(f.state.pending,null)})
test('duplicate clicks while first write pending do not send twice',async()=>{const f=fixture(),d=deferred<{success:boolean;data:RoadmapView}>();f.client.mutate=async(r)=>{f.calls.push(r);return d.promise};const a=f.c.write(request());await f.c.write(request());assert.equal(f.calls.length,1);d.resolve({success:true,data:view()});await a})
test('409 clears rejected request, preserves existing view, never rebases automatically',async()=>{const f=fixture();f.state.current=view();f.client.mutate=async()=>{throw {response:{status:409}}};await f.c.write(request());assert.equal(f.state.conflict,true);assert.equal(f.state.pending,null);assert.equal(f.state.current?.revision,1)})
test('scope clear prevents late successful write restoring state',async()=>{const f=fixture(),d=deferred<{success:boolean;data:RoadmapView}>();f.client.mutate=()=>d.promise;const p=f.c.write(request());f.c.clear();d.resolve({success:true,data:view()});await p;assert.equal(f.state.current,null);assert.equal(f.state.pending,null)})
test('newer selected plan wins over a late earlier read',async()=>{const f=fixture(),d=deferred<{success:boolean;data:RoadmapView}>();let n=0;f.client.get=()=>++n===1?d.promise:Promise.resolve({success:true,data:{...view(),id:'new'}});const p=f.c.select('old');await f.c.select('new');d.resolve({success:true,data:view()});await p;assert.equal(f.state.current?.id,'new')})
test('private loss cancels outstanding reads and strips private pending body',async()=>{const f=fixture(),d=deferred<{success:boolean;data:RoadmapView}>();f.client.get=()=>d.promise;const p=f.c.select('plan');f.state.pending=request();f.c.privateLost();d.resolve({success:true,data:view()});await p;assert.equal(f.state.current,null);assert.equal(f.state.pending,null);assert.deepEqual(f.state.receiptHint,{id:'plan',key:'stable',operation:'/checkins'});assert.equal(f.state.locked,true)})
test('401 403 404 clear persistent content and preserve only opaque receipt hint',async()=>{for(const status of [401,403,404]){const f=fixture();f.state.current=view();f.client.mutate=async()=>{throw {response:{status}}};await f.c.write(request());assert.equal(f.state.current,null);assert.equal(f.state.locked,true);assert.equal(f.state.pending,null);assert.equal(f.state.receiptHint?.key,'stable')}})
test('explicit access recheck is read-only, never replays lost write',async()=>{const f=fixture();f.state.pending=request();f.c.privateLost();await f.c.list(0,true);assert.equal(f.state.locked,false);assert.equal(f.calls.length,0);assert.equal(f.state.receiptHint?.key,'stable')})
test('invalidated preview response cannot re-enable apply',async()=>{const f=fixture(),d=deferred<Awaited<ReturnType<typeof f.client.preview>>>();f.state.current=view();f.client.preview=()=>d.promise;const p=f.c.preview('2026-10-30',60);f.c.dropPreview();d.resolve({success:true,data:{algorithm_version:'v',base_revision:1,window_start:'2026-10-30',daily_capacity_minutes:60,assignments:[],digest:'d'}});await p;assert.equal(f.state.preview,null)})
test('historical snapshot cannot request replan',async()=>{const f=fixture();f.state.current=view();f.state.historical=true;await f.c.preview('2026-10-30',60);assert.equal(f.state.preview,null)})
test('conflict reads latest without auto replacing draft basis, explicit accept required',async()=>{const f=fixture();f.state.current=view(1);f.state.conflict=true;f.client.get=async()=>({success:true,data:view(3)});await f.c.latestConflict();assert.equal(f.state.current.revision,1);assert.equal(f.state.fresh?.revision,3);f.c.acceptFresh();assert.equal(f.state.current.revision,3)})

test('late conflict reads cannot restore an old review or deny access on a newer selection', async () => {
 const f = fixture()
 f.state.current = view(1)
 f.state.conflict = true
 const older = deferred<Awaited<ReturnType<typeof f.client.get>>>()
 f.client.get = () => older.promise
 const reading = f.c.latestConflict()
 f.client.get = async () => ({ success: true, data: view(3) })
 await f.c.latestConflict()
 assert.equal(f.state.fresh?.revision, 3)
 await f.c.select('plan')
 older.reject({ status: 404 })
 await reading
 assert.equal(f.state.current?.revision, 3)
 assert.equal(f.state.locked, false)
 assert.equal(f.state.conflict, false)
 assert.equal(f.state.fresh, null)
})

function mergePlan(): RoadmapView {
 const result = view()
 result.confirmed_goal = { title: 'Synthetic learning plan', target_role: '', skills: [], user_confirmed: true }
 result.window_start = '2026-10-30'
 result.tasks = ['A', 'B', 'C'].map(id => ({ ...result.tasks[0]!, id, title: id }))
 return result
}

test('rebase preserves distinct local edits and concurrent server tasks, without copying progress into the draft', () => {
 const base = mergePlan()
 const local = roadmapContent(base)
 local.tasks[0]!.description = 'local change'
 const latest: RoadmapView = { ...base, ...roadmapContent(base), revision: 4 }
 latest.tasks[2]!.description = 'other writer'
 latest.task_progress = [{ task_id: 'B', status: 'completed', completed_checkin_id: 'event', completed_at: '2026-10-31T06:00:00Z' }]
 const merged = rebaseRoadmapDraft(base, local, latest)
 assert.deepEqual(merged.conflicts, [])
 assert.deepEqual(merged.content?.tasks.map(t => [t.id, t.description]), [['A', 'local change'], ['B', ''], ['C', 'other writer']])
 assert.equal(Object.hasOwn(merged.content!, 'task_progress'), false)
 assert.equal(local.tasks[2]?.description, '')
 assert.equal(base.tasks[0]?.description, '')
})

test('rebase refuses newly completed task edits, overlapping edits and deletion against a server edit', () => {
 const base = mergePlan()
 const draft = roadmapContent(base)
 draft.tasks[0]!.description = 'local completed change'
 const completed: RoadmapView = { ...base, revision: 2, task_progress: [{ task_id: 'A', status: 'completed', completed_checkin_id: 'event', completed_at: '2026-10-31T06:00:00Z' }] }
 const finished = rebaseRoadmapDraft(base, draft, completed)
 assert.equal(finished.content, null)
 assert.match(finished.conflicts.join(' '), /A.*已打卡完成/)
 const latest: RoadmapView = { ...base, ...roadmapContent(base), revision: 2 }
 latest.tasks[0]!.description = 'remote text'
 assert.match(rebaseRoadmapDraft(base, draft, latest).conflicts.join(' '), /A.*两边都有修改/)
 draft.tasks.shift()
 assert.equal(rebaseRoadmapDraft(base, draft, latest).content, null)
})

test('lost-body receipt prevents new writes until explicit decision after access recovery',async()=>{const f=fixture();f.state.pending=request();f.c.privateLost();await f.c.list(0,true);await f.c.write(request());assert.equal(f.calls.length,0);f.c.acknowledgeLostReceipt();await f.c.write(request());assert.equal(f.calls.length,1)})
test('successful receipt is read-only until explicitly refreshed, not claimed newest',async()=>{const f=fixture();await f.c.write(request());assert.equal(f.state.historical,true);await f.c.select('plan');assert.equal(f.state.historical,false)})

const seedRef={kind:'match_requirement' as const,report_id:'11111111-1111-4111-8111-111111111111',revision:1,requirement_id:'22222222-2222-4222-8222-222222222222'}
const goalDraft=()=>({...emptyInitialRoadmap(),confirmed_goal:{title:'SYNTHETIC learning goal',target_role:'Developer',skills:['Go'],user_confirmed:true},timezone:'UTC',window_start:'2026-11-06',generation_seed:{source_refs:[{...seedRef}],resources:[]}})
test('goal-only drafts preserve an explicit seed without injecting one into legacy manual content',()=>{
 const draft=goalDraft();assert.equal(draft.tasks.length,0);assert.equal(canSaveRoadmap(draft,null),true);assert.deepEqual(roadmapContent(draft).generation_seed,draft.generation_seed);assert.equal(Object.hasOwn(roadmapContent(emptyRoadmap()),'generation_seed'),false)
 const plain:import('../../types/careerRoadmap').RoadmapContent={...draft};delete plain.generation_seed;assert.equal(canSaveRoadmap(plain,null),false);assert.equal(canSaveRoadmap({...draft,daily_capacity_minutes:0},null),false);assert.equal(canSaveRoadmap({...draft,window_start:'2026-02-30'},null),false);assert.equal(canSaveRoadmap({...draft,timezone:'invalid'},null),false)
})
test('initial seeds require unique valid fixed references and only optional unverified HTTPS resources',()=>{
 const seed=goalDraft().generation_seed;assert.equal(validRoadmapSeed(seed),true);assert.equal(validRoadmapSeed({...seed,source_refs:[]}),false);assert.equal(validRoadmapSeed({...seed,source_refs:[seedRef,{requirement_id:seedRef.requirement_id,revision:1,report_id:seedRef.report_id,kind:'match_requirement'}]}),false)
 for(const url of ['http://example.invalid','https://u:p@example.invalid','https://example.invalid/?api_key=private'])assert.equal(validRoadmapSeed({...seed,resources:[{title:'Unverified',url}]}),false)
 assert.equal(validRoadmapSeed({...seed,resources:[{title:'Unverified',url:'https://example.invalid/resource'}]}),true);assert.equal(validRoadmapSeed({...seed,resources:Array.from({length:6},()=>({title:'Unverified',url:'https://example.invalid/resource'}))}),false)
})
test('seed identity cannot change after creation or be added to legacy plans, and active plans cannot clear all tasks',()=>{
 const draft=goalDraft(),current={...view(),...draft};assert.equal(canSaveRoadmap(draft,current),true);assert.equal(sameRoadmapSeed(draft.generation_seed,{source_refs:[{...seedRef,revision:2}],resources:[]}),false);assert.equal(canSaveRoadmap({...draft,generation_seed:{source_refs:[{...seedRef,revision:2}],resources:[]}},current),false)
 const legacy=view();assert.equal(canSaveRoadmap({...draft,tasks:legacy.tasks},legacy),false);assert.equal(canSaveRoadmap(draft,{...current,tasks:legacy.tasks}),false)
})
test('generated proposals preserve the exact goal header and seed and may not invent source/resource pools',()=>{
 const base=goalDraft(),task={...view().tasks[0]!,source_refs:[seedRef]},proposal={...roadmapContent(base),tasks:[task]};assert.equal(validRoadmapProposal(base,proposal),true);assert.equal(validRoadmapProposal(base,{...proposal,tasks:[{...task,source_refs:[]}]}),false)
 const missing={...proposal};delete missing.generation_seed;assert.equal(validRoadmapProposal(base,missing),false);assert.equal(validRoadmapProposal(base,{...proposal,timezone:'Asia/Shanghai'}),false);assert.equal(validRoadmapProposal(base,{...proposal,generation_seed:{...base.generation_seed,resources:[{title:'Invented',url:'https://invented.invalid'}]}}),false)
 assert.equal(validRoadmapProposal(base,{...proposal,tasks:[{...task,source_refs:[{...seedRef,revision:2}]}]}),false);assert.equal(validRoadmapProposal(base,{...proposal,tasks:[{...task,resources:[{title:'Invented',url:'https://invented.invalid'}]}]}),false)
})
test('goal-only records cannot request replan or write checkins before tasks exist',async()=>{
 const f=fixture();f.state.current={...view(),...goalDraft()};let previews=0;f.client.preview=async()=>{previews++;return{success:true,data:{algorithm_version:'v',base_revision:1,window_start:'2026-11-06',daily_capacity_minutes:60,assignments:[],digest:'d'}}}
 await f.c.preview('2026-11-06',60);await f.c.write(request());assert.equal(previews,0);assert.equal(f.calls.length,0);assert.equal(f.state.pending,null)
})
test('unknown goal draft creation recovers the exact source seed and original key without adopting later edits',async()=>{
 const f=fixture(),draft=goalDraft();let writes=0;f.client.mutate=async r=>{f.calls.push(r);if(++writes===1)throw{status:503};return{success:true,data:{...view(),...draft}}}
 const command:RoadmapMutation={method:'post',id:'',action:'',body:{...roadmapContent(draft),explicit_confirm:true,idempotency_key:'goal-original'}};await f.c.write(command);draft.generation_seed.source_refs[0]!.revision=2;command.body.generation_seed=draft.generation_seed;await f.c.write();assert.deepEqual(f.calls[0],f.calls[1]);assert.equal(f.calls[1]?.body.idempotency_key,'goal-original')
})
