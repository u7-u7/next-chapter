import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { createCareerScopeGuard } from './scope'
import { opaqueRunID } from '../../components/career/generationRun'
import { originalGroups, toEditorBlocks, toWireBlocks, validateComposition } from './composition'
import type { MatchSource } from './matchSource'
import type { CareerComposition, CareerCompositionBlock } from '../../types/career'
const success = <T>(data: T) => ({ success: true, data })
function source(kind: 'resume' | 'job'): MatchSource {
  return { title: kind, currentVersionNumber: 1, text: '真实原文', version: { id: `${kind}-version`, version_number: 1 } as any,
    structure: { id: kind, revision: 2, created_at: '', updated_at: '', diagnostics: [], basis: { document_id: `${kind}-doc`, version_id: `${kind}-version`, document_kind: kind, source_sha256: 'a'.repeat(64), text_sha256: 'b'.repeat(64), source_provenance: kind === 'resume' ? 'extracted_resume' : 'provided_job_text', extraction_run_id: kind === 'resume' ? 'run' : null, parser_version: kind === 'resume' ? 'native' : null, schema_version: 'career-structure-v1', ruleset_version: 'literal-sections-v1' }, claims: [{ id: kind, group_id: kind, kind: kind === 'resume' ? 'skill' : 'jd_requirement', field: 'statement', value: '证据', status: 'confirmed', origin: 'source_literal', evidence: [], evidence_use: 'none', rule_id: null }] } }
}
const resume = source('resume'), job = source('job')
function report(blocks?: CareerCompositionBlock[], revision = 1): CareerComposition {
 return { id:'composition',basis:{resume:{structure_id:resume.structure.id,revision:resume.structure.revision,source:resume.structure.basis},job:{structure_id:job.structure.id,revision:job.structure.revision,source:job.structure.basis}},revision,stage:blocks?'boundary_reviewed':'baseline',created_at:'',updated_at:'',review_state:{resume_current_revision:2,job_current_revision:2,resume_changed:false,job_changed:false},generation_available:false,export_available:false,groups:originalGroups(resume).map(g=>({id:g.id,kind:g.claims[0]!.kind,members:[...g.claims],eligible:false})),before_order:['resume'],after_order:['resume'],boundary_review:blocks?{resume_id:resume.structure.id,resume_revision:2,resume_basis:resume.structure.basis,job_id:job.structure.id,job_revision:2,job_basis:job.structure.basis,blocks}:null }
}
const block:CareerCompositionBlock={id:'reviewed-block',group_ids:['resume'],confirmed:true,movable:true}
const token='test.'+Buffer.from(JSON.stringify({user_id:'composition-user',tenant_id:1,type:'access'})).toString('base64url')+'.signature'
function setup(t:Parameters<typeof fixture>[0],overrides:Record<string,unknown>={}, query:Record<string,string>={}) {
 const values=new Map([['weknora_user',JSON.stringify({id:'composition-user',tenant_id:1})],['weknora_tenant',JSON.stringify({id:1})],['weknora_token',token]])
 const storage={getItem:(key:string)=>values.get(key)??null,setItem:(key:string,value:string)=>{values.set(key,value)},removeItem:(key:string)=>{values.delete(key)}}
 const f=fixture(t,storage);Object.assign(f.window,{confirm:()=>true})
 const auth=vue.reactive({currentUserId:'composition-user',effectiveTenantId:1,token})
 const composable=f.evaluate(readFileSync(new URL('./useCareerScope.ts',import.meta.url),'utf8'),{vue,'@/stores/auth':{useAuthStore:()=>auth},'./scope':{createCareerScopeGuard}})
 let leave:(()=>boolean)|undefined
 const api={listCareerCompositions:async()=>({success:true,data:[],total:0}),getCareerComposition:async()=>success(report()),listCareerCompositionRevisions:async()=>({success:true,data:[],total:0}),createCareerComposition:async()=>success(report()),saveCareerComposition:async(_scope:unknown,_id:string,rev:number,blocks:CareerCompositionBlock[])=>success(report(blocks,rev+1)),deleteCareerComposition:async()=>success(null),...overrides}
 const component=f.component(new URL('./CareerComposition.vue',import.meta.url),{'@/api/career':api,'./useCareerScope':composable,'./documents':{documentIntent:()=>({forInput:()=> 'stable-key',reset(){}}),documentTime:(v:string)=>v},'./matchSource':{loadMatchSource:async(_scope:unknown,kind:string)=>kind==='resume'?resume:job},'@/components/career/generationRun':{opaqueRunID},'vue-router':{useRoute:()=>({query,hash:''}),useRouter:()=>({replace:async()=>{}}),onBeforeRouteLeave:(cb:()=>boolean)=>{leave=cb},onBeforeRouteUpdate(){}}})
 return {...f,...component,auth,storage,leave:()=>leave?.()}
}
test('validates source pins, no-loss original order and honest foundation flags',()=>{
 assert.equal(validateComposition(report(),resume,job),true);assert.equal(validateComposition(report([block],2),resume,job),true)
 for(const change of [(r:CareerComposition)=>{r.basis.resume.revision++},(r:CareerComposition)=>{r.after_order=[]},(r:CareerComposition)=>{r.groups[0]!.members[0]!.value='invented'},(r:CareerComposition)=>{r.generation_available=true},(r:CareerComposition)=>{r.export_available=true},(r:CareerComposition)=>{r.review_state.job_changed=true}]) {const r=structuredClone(report());change(r);assert.equal(validateComposition(r,resume,job),false)}
 const altered=structuredClone(report([block],2));altered.boundary_review!.job_basis.text_sha256='wrong';assert.equal(validateComposition(altered,resume,job),false)
})
test('wire mapping sends only explicit boundary fields and preserves false',()=>{const b={...block,confirmed:false,movable:false};assert.deepEqual(toWireBlocks(toEditorBlocks([b])),[b]);assert.equal(validateComposition(report([{...b,group_ids:[]}],2),resume,job),false)})
test('mounted lifecycle creates baseline then saves real CAS boundary without model call',async t=>{
 const {vm}=setup(t);await flush();vm.selected('resume',resume);vm.selected('job',job);await vm.create();assert.equal(vm.current.revision,1);vm.changed({blocks:toEditorBlocks([block]),dirty:true,valid:true});await vm.save();assert.equal(vm.current.revision,2);assert.equal(vm.current.stage,'boundary_reviewed');assert.equal(vm.dirty,false)
})
test('conflict errors retain draft; historical and dirty route cannot mutate',async t=>{
 let saves=0;const {vm,window,leave}=setup(t,{saveCareerComposition:async()=>{saves++;throw {status:409}}});await flush();await vm.open('composition');vm.changed({blocks:toEditorBlocks([block]),dirty:true,valid:true});await vm.save();assert.equal(vm.dirty,true);assert.match(vm.error,/冲突/);Object.assign(window,{confirm:()=>false});assert.equal(leave(),false);Object.assign(window,{confirm:()=>true});await vm.open('composition',1);await vm.save();assert.equal(saves,1);assert.equal(vm.historical,true)
})
test('scope drift clears private state and rejects late response',async t=>{
 let resolve!:(value:unknown)=>void;const response=new Promise(r=>{resolve=r});const {vm,auth}=setup(t,{getCareerComposition:async()=>response});await flush();const pending=vm.open('composition');auth.currentUserId='different';await flush();resolve(success(report()));await pending;assert.equal(vm.current,null);assert.equal(vm.draft.length,0);assert.equal(vm.scopeChanged,true)
})
test('deletion clears source and never deletes original documents',async t=>{let deletes=0;const {vm}=setup(t,{deleteCareerComposition:async()=>{deletes++;return success(null)}});await flush();await vm.open('composition');await vm.remove();assert.equal(deletes,1);assert.equal(vm.current,null);assert.equal(vm.boundResume,null)})
test('real route and safe-only UI disclose missing model and export features',()=>{const s=readFileSync(new URL('./CareerComposition.vue',import.meta.url),'utf8');assert.match(s,/模型建议语义未核实/);assert.doesNotMatch(s,/v-html|innerHTML|startGeneration|\.export/);assert.match(s,/saveCareerComposition/);assert.match(s,/allow-unconfirmed/);const routes=readFileSync(new URL('../../router/career.ts',import.meta.url),'utf8');assert.match(routes,/CareerComposition.vue/)})
test('failed create keeps exact intent for explicit retry and does not fabricate a saved draft',async t=>{
 const keys:string[]=[];const {vm}=setup(t,{createCareerComposition:async(_s:unknown,b:{idempotency_key:string})=>{keys.push(b.idempotency_key);throw new Error('private provider text')}});await flush();vm.selected('resume',resume);vm.selected('job',job);await vm.create();assert.equal(vm.current,null);await vm.create();assert.equal(keys.length,2);assert.equal(keys[0],keys[1]);assert.doesNotMatch(vm.error,/private provider text/)
})
test('unknown save result keeps explicit boundary and never automatically retries',async t=>{
 let calls=0;const {vm}=setup(t,{saveCareerComposition:async()=>{calls++;throw new Error('private source')}});await flush();await vm.open('composition');vm.changed({blocks:toEditorBlocks([block]),dirty:true,valid:true});await vm.save();assert.equal(calls,1);assert.equal(vm.dirty,true);assert.equal(vm.draft[0].ID,block.id);assert.doesNotMatch(vm.error,/private source/)
})
test('wrong acknowledged decisions cannot silently replace the draft',async t=>{
 const {vm}=setup(t,{saveCareerComposition:async()=>success(report([{...block,movable:false}],2))});await flush();await vm.open('composition');vm.changed({blocks:toEditorBlocks([block]),dirty:true,valid:true});await vm.save();assert.equal(vm.current.revision,1);assert.equal(vm.dirty,true)
})
test('pending save blocks late edit events until its acknowledged revision is applied',async t=>{
 let finish!:(value:unknown)=>void;const promise=new Promise(r=>{finish=r});const {vm}=setup(t,{saveCareerComposition:async()=>promise});await flush();await vm.open('composition');vm.changed({blocks:toEditorBlocks([block]),dirty:true,valid:true});const saving=vm.save();vm.changed({blocks:toEditorBlocks([{...block,movable:false}]),dirty:true,valid:true});assert.equal(vm.draft[0].Movable,true);finish(success(report([block],2)));await saving;assert.equal(vm.current.revision,2)
})
test('pending generation prevents mutation, source switches and leaving the page',async t=>{
 let deletes=0;const f=setup(t,{deleteCareerComposition:async()=>{deletes++;return success(null)}});await flush();await f.vm.open('composition');f.vm.generationBlocking=true
 await f.vm.remove();await f.vm.open('other');f.vm.selected('resume',null);assert.equal(deletes,0);assert.equal(f.vm.current.id,'composition');assert.equal(f.leave(),false)
})

test('reload restores only opaque run ID, no generation dispatch; account change clears it',async t=>{
 const id='00000000-0000-0000-0000-000000000001',f=setup(t,{}, {generation_run:id});await flush();assert.equal(f.vm.knownRunId,id);assert.equal(f.vm.current,null);f.auth.currentUserId='other';await flush();assert.equal(f.vm.knownRunId,'')
})
test('submitted run stores only known ID for refresh; invalid identifiers are ignored',async t=>{
 const f=setup(t);await flush();f.vm.rememberRun('private payload');assert.equal(f.vm.knownRunId,'');const id='00000000-0000-0000-0000-000000000001';f.vm.rememberRun(id);assert.equal(f.vm.knownRunId,id)
})
test('only matching observed run is retained for proposal display and scope drift clears it',async t=>{
 const id='00000000-0000-0000-0000-000000000001',f=setup(t,{}, {generation_run:id});await flush();f.vm.observeRun({id:'foreign',status:'succeeded',has_proposal:true});assert.equal(f.vm.observedRun,null)
 f.vm.observeRun({id,status:'succeeded',has_proposal:true});assert.equal(f.vm.observedRun.id,id);f.auth.currentUserId='other';await flush();assert.equal(f.vm.observedRun,null)
})
test('uncertain approval blocks navigation and mutations; dirty proposal prompts on leave',async t=>{
 let deletes=0;const f=setup(t,{deleteCareerComposition:async()=>{deletes++;return success(null)}});await flush();await f.vm.open('composition');f.vm.proposalBlocking=true;assert.equal(f.leave(),false);await f.vm.remove();await f.vm.open('other');assert.equal(deletes,0);assert.equal(f.vm.current.id,'composition')
 f.vm.proposalBlocking=false;f.vm.proposalDirty=true;Object.assign(f.window,{confirm:()=>false});assert.equal(f.leave(),false);Object.assign(f.window,{confirm:()=>true});assert.equal(f.leave(),true)
})
test('proposal page requires succeeded run and explicit has_proposal; does not expose fake export',()=>{
 const source=readFileSync(new URL('./CareerComposition.vue',import.meta.url),'utf8');assert.match(source,/observedRun\?\.status === 'succeeded' && observedRun.has_proposal && observedRun.id === knownRunId/);assert.match(source,/@blocking="proposalBlocking = \$event"/);assert.doesNotMatch(source,/下载完整简历|导出 PDF<\/button>/)
})
test('historical run selection restores only an opaque reference and cannot replace unknown/dirty work',async t=>{
 const f=setup(t);await flush();const id='00000000-0000-0000-0000-000000000002';f.vm.generationBlocking=true;f.vm.selectHistoricalRun(id);assert.equal(f.vm.knownRunId,'');f.vm.generationBlocking=false;f.vm.dirty=true;f.vm.selectHistoricalRun(id);assert.equal(f.vm.knownRunId,'');f.vm.dirty=false;f.vm.selectHistoricalRun(id);assert.equal(f.vm.knownRunId,id);assert.equal(f.vm.observedRun,null)
})

test('observed source loss erases source, proposal and approved scope and fences an in-flight composition read', async t => {
 const id='00000000-0000-0000-0000-000000000001'; let finish!: (value: unknown) => void
 const f=setup(t, { getCareerComposition: async () => new Promise(resolve => { finish=resolve }) }, {generation_run:id})
 await flush(); f.vm.selected('resume',resume); f.vm.selected('job',job); f.vm.observeRun({id,status:'succeeded',has_proposal:true})
 const pending=f.vm.open('composition'); const epoch=f.vm.epoch; f.vm.sourceUnavailable(); finish(success(report())); await pending
 assert.equal(f.vm.current,null); assert.equal(f.vm.boundResume,null); assert.equal(f.vm.boundJob,null)
 assert.equal(f.vm.resume,null); assert.equal(f.vm.job,null); assert.equal(f.vm.observedRun,null); assert.equal(f.vm.knownRunId,'')
 assert.equal(f.vm.rows.length,0); assert.equal(f.vm.revisions.length,0); assert.equal(f.vm.dirty,false); assert.ok(f.vm.epoch>epoch)
 assert.match(f.vm.error,/已清除本页原文/); assert.equal(f.vm.busy,false)
})
