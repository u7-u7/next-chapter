import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { createCareerScopeGuard } from './scope'
import { requireSuccess } from './state'
import { textDigest, validateStructure } from './structure'
import { runMatchesSource, validateExtractionOutput } from './extraction'
import { assessmentDraft, canonicalAssessments, coverageLabel, expectedSelection, matchArithmetic, matchAccessLost, matchError, matchPinMatches, mergeMatchRevision, validateAssessments, validateMatchReport } from './matching'
import type { MatchSource } from './matchSource'
import type { CareerMatchAssessmentInput, CareerMatchReport } from '../../types/career'
const success = <T>(data: T) => ({ success: true, data })
function source(kind: 'resume' | 'job'): MatchSource {
  return { title: kind, currentVersionNumber: 1, text: '真实原文', version: { id: `${kind}-version`, version_number: 1 } as any,
    structure: { id: kind, revision: 2, created_at: '', updated_at: '', diagnostics: [], basis: { document_id: `${kind}-doc`, version_id: `${kind}-version`, document_kind: kind, source_sha256: 'a'.repeat(64), text_sha256: 'b'.repeat(64), source_provenance: kind === 'resume' ? 'extracted_resume' : 'provided_job_text', extraction_run_id: kind === 'resume' ? 'run' : null, parser_version: kind === 'resume' ? 'native' : null, schema_version: 'career-structure-v1', ruleset_version: 'literal-sections-v1' }, claims: [{ id: kind, group_id: kind, kind: kind === 'resume' ? 'skill' : 'jd_requirement', field: 'statement', value: '证据', status: 'confirmed', origin: 'source_literal', evidence: [], evidence_use: 'none', rule_id: null }] } }
}
const resume = source('resume'), job = source('job')
const initial: CareerMatchAssessmentInput = { requirement_id: 'job', weight: 1, status: 'unknown', evidence_claim_ids: [], reason: '' }
function report(items = [initial], revision = 1): CareerMatchReport {
  return { id: 'report', basis: { resume: { structure_id: 'resume', revision: 2, source: resume.structure.basis }, job: { structure_id: 'job', revision: 2, source: job.structure.basis } }, revision, created_at: '', updated_at: '', rubric_version: 'reviewed-evidence-coverage-v1', assessments: items.map(item => ({ ...item, possible_half_units: item.weight * 2, earned_half_units: item.status === 'supported' ? item.weight * 2 : item.status === 'partial' ? item.weight : 0 })), totals: matchArithmetic(items), selection: expectedSelection(job), review_state: { resume_current_revision: 2, job_current_revision: 2, resume_changed: false, job_changed: false } }
}
const token = 'test.' + Buffer.from(JSON.stringify({ user_id: 'match-user', tenant_id: 1, type: 'access' })).toString('base64url') + '.signature'
function setup(t: Parameters<typeof fixture>[0], overrides: Record<string, unknown> = {}, readSource = async (_scope: unknown, kind: string): Promise<MatchSource> => kind === 'resume' ? resume : job) {
  const values = new Map([['weknora_user', JSON.stringify({ id: 'match-user', tenant_id: 1 })], ['weknora_tenant', JSON.stringify({ id: 1 })], ['weknora_token', token]])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const f = fixture(t, storage); Object.assign(f.window, { confirm: () => true })
  const auth = vue.reactive({ currentUserId: 'match-user', effectiveTenantId: 1, token })
  const composable = f.evaluate(readFileSync(new URL('./useCareerScope.ts', import.meta.url), 'utf8'), { vue, '@/stores/auth': { useAuthStore: () => auth }, './scope': { createCareerScopeGuard } })
  let leave: (() => boolean) | undefined
  const api = { listCareerMatches: async () => ({ success: true, data: [], total: 0 }), getCareerMatch: async (_scope: unknown, _id: string, rev?: number) => success(report([initial], rev || 1)), listCareerMatchRevisions: async () => ({ success: true, data: [], total: 0 }), saveCareerMatch: async (_scope: unknown, _id: string, revision: number, items: CareerMatchAssessmentInput[]) => success(report(items, revision + 1)), deleteCareerMatch: async () => success(null), ...overrides }
  const component = f.component(new URL('./CareerMatch.vue', import.meta.url), { '@/api/career': api, './useCareerScope': composable, './documents': { documentIntent: () => ({ forInput: () => 'stable-key', reset() {} }), documentTime: (v: string) => v }, './matchSource': { confirmedForMatch: (s: MatchSource) => s.structure.claims.filter(c => c.status === 'confirmed'), loadMatchSource: readSource }, 'vue-router': { onBeforeRouteLeave: (cb: () => boolean) => { leave = cb }, onBeforeRouteUpdate() {} } })
  return { ...f, ...component, auth, storage, leave: () => leave?.() }
}
test('unknown remains unresolved; reviewed fraction is weighted and bounds round outwards', () => {
  assert.equal(matchArithmetic([initial]).score_basis_points, null)
  assert.equal(coverageLabel(matchArithmetic([initial])), '待核对')
  const result = matchArithmetic([{ ...initial, weight: 1, status: 'partial' }, { ...initial, requirement_id: 'b', weight: 2 }])
  assert.equal(result.lower_basis_points, 1666); assert.equal(result.upper_basis_points, 8334); assert.equal(result.assessed_basis_points, 3333)
  assert.equal(coverageLabel(matchArithmetic([{ ...initial, status: 'partial' }])), '50.00%')
})
test('all pinned requirements required, unconfirmed/forged evidence rejected, gap is not missing information', () => {
  assert.equal(validateAssessments([initial], resume, job), null)
  for (const items of [[], [initial, initial], [{ ...initial, weight: 6 }], [{ ...initial, status: 'gap' as const }], [{ ...initial, status: 'supported' as const, evidence_claim_ids: ['foreign'], reason: 'x' }], [{ ...initial, status: 'unknown' as const, evidence_claim_ids: ['resume'] }]]) assert.ok(validateAssessments(items, resume, job))
  assert.equal(validateAssessments([{ ...initial, status: 'partial', evidence_claim_ids: ['resume'], reason: '还有不足' }], resume, job), null)
  assert.ok(validateAssessments([{ ...initial, reason: '\ud800' }], resume, job))
  assert.ok(validateAssessments([{ ...initial, reason: '字'.repeat(2001) }], resume, job))
})
test('report binds exact revisions/hashes and verifies server totals and exclusion metadata', () => {
  assert.equal(validateMatchReport(report(), resume, job), true)
  assert.equal(matchPinMatches({ ...report().basis.resume, revision: 1 }, resume), false)
  const invalid = report(); invalid.totals.score_basis_points = 10000
  assert.equal(validateMatchReport(invalid, resume, job), false)
  const stale = report(); stale.review_state.resume_current_revision = 3
  assert.equal(validateMatchReport(stale, resume, job), false)
  stale.review_state.resume_changed = true; assert.equal(validateMatchReport(stale, resume, job), true)
  const exclusion = report(); exclusion.selection.excluded_count++
  assert.equal(validateMatchReport(exclusion, resume, job), false)
})
test('draft strips derived authority and canonical order changes do not dirty assessment', () => {
  assert.equal('earned_half_units' in assessmentDraft(report().assessments[0]!), false)
  assert.equal(canonicalAssessments([{ ...initial, evidence_claim_ids: ['a', 'b'] }]), canonicalAssessments([{ ...initial, evidence_claim_ids: ['b', 'a'] }]))
  assert.equal(matchError({ message: 'private source' }).includes('private source'), false)
})
test('component saves real CAS revision and new report after complete review', async t => {
  const { vm } = setup(t); await flush(); await vm.openReport('report')
  vm.draft[0].status = 'gap'; vm.draft[0].reason = '明确缺少该技能'; assert.equal(vm.dirty, true)
  await vm.save(); assert.equal(vm.report.revision, 2); assert.equal(vm.dirty, false); assert.equal(vm.report.totals.score_basis_points, 0)
})
test('409 and uncertain save keep draft; checking latest does not discard draft', async t => {
  const { vm } = setup(t, { saveCareerMatch: async () => { throw { status: 409 } } }); await flush(); await vm.openReport('report')
  vm.draft[0].reason = '保留我'; await vm.save(); assert.equal(vm.draft[0].reason, '保留我'); assert.match(vm.error, /冲突/)
  await vm.openReport('report', undefined, true); assert.equal(vm.draft[0].reason, '保留我'); assert.equal(vm.pendingLatest.revision, 1)
})
test('checks a newly uploaded JD version separately from the original and retains the draft', async t => {
  let currentVersionNumber = 1
  const { vm } = setup(t, {}, async (_scope, kind) => kind === 'resume' ? resume : { ...job, currentVersionNumber })
  await flush(); await vm.openReport('report')
  vm.draft[0].reason = '自己的理由'
  currentVersionNumber = 2
  await vm.openReport('report', undefined, true)
  assert.equal(vm.boundJob.currentVersionNumber, 2)
  assert.equal(vm.boundJob.version.version_number, 1)
  assert.equal(vm.report.review_state.job_changed, false)
  assert.equal(vm.draft[0].reason, '自己的理由')
  assert.equal(vm.rebase, null)
})

test('three-way review combines different requirements and keeps each conflicting decision intact', () => {
  const item = (requirement_id: string) => ({ ...initial, requirement_id })
  const base = ['same', 'local', 'latest', 'order'].map(item)
  base[3] = { ...base[3]!, status: 'supported', reason: '两个依据', evidence_claim_ids: ['one', 'two'] }
  const local = [{ ...base[0]!, status: 'gap' as const, reason: '本地缺口' }, { ...base[1]!, weight: 4 }, base[2]!, { ...base[3]!, evidence_claim_ids: ['two', 'one'] }]
  const latest = [{ ...base[0]!, status: 'supported' as const, reason: '服务端依据', evidence_claim_ids: ['one'] }, base[1]!, { ...base[2]!, weight: 5 }, base[3]!]
  const unsettled = mergeMatchRevision(base, local, latest, {})
  assert.deepEqual(unsettled?.conflicts.map(pair => pair.local.requirement_id), ['same'])
  assert.deepEqual(mergeMatchRevision(base, local, latest, { same: 'local' })?.items, [local[0], local[1], latest[2], latest[3]])
  assert.deepEqual(mergeMatchRevision(base, local, latest, { same: 'latest' })?.items[0], latest[0])
  assert.equal(mergeMatchRevision(base, local.slice(1), latest, {}), null)
})

test('an explicit revision comparison moves the draft baseline before a separate CAS save', async t => {
  const fresh = { ...initial, reason: '另一个页面的修改' }
  let current = report(), attempted: [number, string][] = []
  const { vm } = setup(t, {
    getCareerMatch: async (_scope: unknown, _id: string, revision?: number) => success(revision === 1 ? report() : current),
    saveCareerMatch: async (_scope: unknown, _id: string, revision: number, items: CareerMatchAssessmentInput[]) => {
      attempted.push([revision, items[0]!.reason])
      if (revision !== current.revision) throw { status: 409 }
      current = report(items, revision + 1)
      return success(current)
    },
  })
  await flush(); await vm.openReport('report')
  vm.draft[0].reason = '保留我的草稿'
  current = report([fresh], 2)
  await vm.save()
  assert.match(vm.error, /冲突/)
  await vm.openReport('report', undefined, true)
  assert.equal(vm.canUseLatest, false)
  vm.useComparedRevision()
  await vm.save()
  assert.equal(vm.report.revision, 1)
  assert.equal(attempted.length, 1)

  vm.mergeChoices.job = 'local'
  vm.clearComparison()
  await vm.openReport('report', undefined, true)
  assert.equal(vm.canUseLatest, false)
  vm.mergeChoices.job = 'local'
  vm.useComparedRevision()
  assert.equal(vm.report.revision, 2)
  assert.equal(vm.draft[0].reason, '保留我的草稿')
  assert.equal(vm.dirty, true)
  assert.equal(attempted.length, 1)
  await vm.save()
  assert.equal(vm.report.revision, 3)
  assert.equal(vm.dirty, false)
  assert.deepEqual(attempted, [[1, '保留我的草稿'], [2, '保留我的草稿']])
  await vm.openReport('report', 1)
  assert.equal(vm.draft[0].reason, '')
})

test('historical view cannot mutate and route guard protects dirty draft', async t => {
  let saves = 0; const { vm, window, leave } = setup(t, { saveCareerMatch: async () => { saves++; return success(report()) } }); await flush(); await vm.openReport('report', 1); await vm.save(); assert.equal(saves, 0)
  await vm.openReport('report'); vm.draft[0].reason = 'dirty'; Object.assign(window, { confirm: () => false }); assert.equal(leave(), false)
})
test('scope change while reading hides all private state and ignores late response', async t => {
  let resolve!: (value: unknown) => void; const pending = new Promise(r => { resolve = r })
  const { vm, auth } = setup(t, { getCareerMatch: () => pending }); await flush(); const opening = vm.openReport('report')
  auth.currentUserId = 'another'; await flush(); resolve(success(report())); await opening
  assert.equal(vm.scopeChanged, true); assert.equal(vm.report, null); assert.equal(vm.draft.length, 0)
})
test('delete respects cancel, successful delete removes report but never invokes source delete', async t => {
  let deletes = 0; const { vm, window } = setup(t, { deleteCareerMatch: async () => { throw Error('legacy delete must not bypass preview') } });vm.deletionImpact={request:async(target:any)=>{assert.equal(target.kind,'match');assert.equal(target.id,'report');assert.equal(target.operation,'delete');deletes++;return {deleted:true,database_state:'db_absence_verified',external_delivery_state:'not_recalled'}}}; await flush(); await vm.openReport('report')
  Object.assign(window, { confirm: () => false }); await vm.remove(); assert.equal(deletes, 0)
  Object.assign(window, { confirm: () => true }); await vm.remove(); assert.equal(deletes, 1); assert.equal(vm.report, null)
})
test('markup shows limitations, source provenance and plain-text evidence with accessible controls', () => {
  const page = readFileSync(new URL('./CareerMatch.vue', import.meta.url), 'utf8')
  assert.ok(page.includes('不是录用概率')); assert.ok(page.includes('不代表整个岗位')); assert.ok(page.includes('人工自述')); assert.ok(page.includes('role="alert"')); assert.equal(page.includes('v-html'), false)
})
test('creation with lost acknowledgment retains same intent and never substitutes fabricated result', async t => {
  const keys: string[] = []; let calls = 0
  const { vm } = setup(t, { createCareerMatch: async (_scope: unknown, body: { idempotency_key: string }) => { keys.push(body.idempotency_key); if (++calls === 1) throw new Error('lost acknowledgement'); return success(report()) } }); await flush()
  vm.selected('resume', resume); vm.selected('job', job); await vm.createReport(); assert.equal(vm.report, null); assert.match(vm.error, /尚未确认/)
  await vm.createReport(); assert.equal(vm.report.id, 'report'); assert.equal(keys.length, 2); assert.equal(keys[0], keys[1])
})
test('new report cancels old slow history and loads its own history; stale history does not overwrite', async t => {
  let resolve!: (value: unknown) => void; let calls = 0
  const pending = new Promise(r => { resolve = r })
  const { vm } = setup(t, { getCareerMatch: async (_scope: unknown, id: string) => success({ ...report(), id }), listCareerMatchRevisions: async () => { if (++calls === 2) return pending; return { ...success([{ revision: calls, totals: report().totals, created_at: '' }]), total: 1 } } })
  await flush(); await vm.openReport('A'); const oldHistory = vm.loadHistory(); await vm.openReport('B'); assert.equal(vm.report.id, 'B'); assert.equal(vm.revisions[0].revision, 3)
  resolve({ ...success([{ revision: 99 }]), total: 1 }); await oldHistory; assert.equal(vm.revisions[0].revision, 3)
})
test('malformed response identity and totals are rejected without replacing current draft', async t => {
  let bad = false; const { vm } = setup(t, { getCareerMatch: async () => success({ ...report(), id: bad ? 'other' : 'report' }) }); await flush(); await vm.openReport('report'); vm.draft[0].reason = 'keep'; bad = true
  await vm.openReport('report', undefined, true); assert.equal(vm.draft[0].reason, 'keep'); assert.equal(vm.pendingLatest, null); assert.ok(vm.error)
  vm.draft[0].weight = ''; assert.equal(vm.preview, null)
})

test('source loader checks immutable JD bytes/hash and exact pinned structure, not merely claim IDs', async t => {
  const f = fixture(t)
  const loader = f.evaluate(readFileSync(new URL('./matchSource.ts', import.meta.url), 'utf8'), { '../../api/career': {}, './state': { requireSuccess }, './structure': { textDigest, validateStructure }, './extraction': { runMatchesSource, validateExtractionOutput } })
  const sid = '11111111-1111-4111-8111-111111111111', cid = '22222222-2222-4222-8222-222222222222', gid = '33333333-3333-4333-8333-333333333333'
  const text = '岗位要求', digest = await textDigest(text)
  const structure = { ...job.structure, id: sid, basis: { ...job.structure.basis, text_sha256: digest }, claims: [{ ...job.structure.claims[0]!, id: cid, group_id: gid, origin: 'manual', value: text }] }
  let version = { id: 'job-version', version_number: 1, document_id: 'job-doc', sha256: 'a'.repeat(64), source_kind: 'manual', extracted_text: text, title: 'JD' }
  const api = { getCareerStructure: async () => success(structure), getCareerDocument: async () => success({ document: { id: 'job-doc', kind: 'job', current_version_id: version.id }, versions: [version] }) }
  const scope = { assertCurrent() {} }
  const loaded = await loader.loadMatchSource(scope, 'job', sid, 2, undefined, api); assert.equal(loaded.text, text)
  await assert.rejects(loader.loadMatchSource(scope, 'job', sid, 1, undefined, api), /pinned/)
  version = { ...version, extracted_text: '被替换' }; await assert.rejects(loader.loadMatchSource(scope, 'job', sid, 2, undefined, api), /binding/)
})

test('file JD source loader uses exact successful job run even when latest document version is manual',async t=>{
 const f=fixture(t);const loader=f.evaluate(readFileSync(new URL('./matchSource.ts',import.meta.url),'utf8'),{'../../api/career':{},'./state':{requireSuccess},'./structure':{textDigest,validateStructure},'./extraction':{runMatchesSource,validateExtractionOutput}})
 const text='真实文件岗位要求',hash=await textDigest(text),sid='11111111-1111-4111-8111-111111111111',cid='22222222-2222-4222-8222-222222222222',gid='33333333-3333-4333-8333-333333333333'
 const structure={...job.structure,id:sid,basis:{...job.structure.basis,text_sha256:hash,source_provenance:'extracted_job',extraction_run_id:'job-run',parser_version:'native'},claims:[{...job.structure.claims[0]!,id:cid,group_id:gid,origin:'manual',value:text}]}
 let run={id:'job-run',document_kind:'job',document_id:'job-doc',version_id:'job-version',source_sha256:'a'.repeat(64),parser_version:'native',status:'succeeded',has_output:true}
 let reads=0;const api={getCareerStructure:async()=>success(structure),getCareerDocument:async()=>success({document:{id:'job-doc',kind:'job',current_version_id:'manual-new'},versions:[{id:'job-version',version_number:1,document_id:'job-doc',sha256:'a'.repeat(64),source_kind:'file',extracted_text:null,title:'PDF JD'},{id:'manual-new',version_number:2,document_id:'job-doc',source_kind:'manual',extracted_text:'new manual'}]}),getCareerExtraction:async()=>success(run),getCareerExtractionOutput:async()=>{reads++;return success({markdown:text,source_blocks:[{start:0,end:Array.from(text).length,locator:{type:'pdf',page:2,source_hash:'a'.repeat(64)}}],metadata:{}})}}
 const scope={assertCurrent(){}};const loaded=await loader.loadMatchSource(scope,'job',sid,2,undefined,api);assert.equal(loaded.text,text);assert.equal(loaded.currentVersionNumber,2);assert.equal(loaded.version.version_number,1);assert.equal(loaded.structure.basis.source_provenance,'extracted_job');assert.equal(reads,1);run={...run,document_kind:'resume'};await assert.rejects(loader.loadMatchSource(scope,'job',sid,2,undefined,api),/extraction/);assert.equal(reads,1)
})

test('only definitive HTTP or API access denials invalidate cached evidence', () => {
 for (const status of [401,403,404]) for (const cause of [{status},{$httpStatus:status},{response:{status}}]) assert.equal(matchAccessLost(cause),true)
 for (const code of [1001,1002,1003]) assert.equal(matchAccessLost({error:{code}}),true)
 for (const cause of [{status:409},{response:{status:422}},{$httpStatus:503},new Error('network'),null]) assert.equal(matchAccessLost(cause),false)
 assert.match(matchError({response:{status:404}}),/已不可访问/)
})
test('definitive denials clear report, selected sources, drafts, history and picker instances on every entry point', async t => {
 const operations=['open','check','save','create','history','list','source','remove'] as const
 for (const [index,operation] of operations.entries()) await t.test(operation,async st=>{
  let lost=false
  const denial=[{status:401},{$httpStatus:403},{response:{status:404}},{error:{code:1003}}][index%4]
  const fail=(name:string)=>{if(lost&&operation===name)throw denial}
  const summary={id:'report',revision:1,created_at:'',updated_at:'',totals:report().totals,selection_counts:expectedSelection(job)}
  const {vm}=setup(st,{
   getCareerMatch:async()=>{fail(operation==='check'?'check':'open');return success(report())},
   saveCareerMatch:async()=>{fail('save');return success(report())},
   createCareerMatch:async()=>{fail('create');return success(report())},
   listCareerMatches:async()=>{fail('list');return {...success([summary]),total:1}},
   listCareerMatchRevisions:async()=>{fail('history');return {...success([{revision:1,totals:report().totals,created_at:''}]),total:1}},
  },async(_scope:unknown,kind:string)=>{fail('source');return kind==='resume'?resume:job})
  await flush();await vm.openReport('report');await vm.openReport('report',undefined,true)
  vm.selected('resume',resume);vm.selected('job',job);vm.draft[0].reason='private draft'
  assert.equal(vm.rows.length,1);assert.equal(vm.revisions.length,1);assert.ok(vm.pendingLatest)
  lost=true
  if(operation==='save')await vm.save()
  else if(operation==='create')await vm.createReport()
  else if(operation==='history')await vm.loadHistory()
  else if(operation==='list')await vm.loadList()
  else if(operation==='remove'){vm.deletionImpact={request:async()=>{throw denial}};await vm.remove()}
  else await vm.openReport('report',undefined,true)
  assert.equal(vm.report,null);assert.equal(vm.boundResume,null);assert.equal(vm.boundJob,null);assert.equal(vm.resume,null);assert.equal(vm.job,null)
  assert.equal(vm.pendingLatest,null);assert.equal(vm.draft.length,0);assert.equal(vm.rows.length,0);assert.equal(vm.revisions.length,0)
  assert.equal(vm.busy,false);assert.equal(vm.dirty,false);assert.ok(vm.sourcePickerKey>0);assert.match(vm.error,/已清除本页/);assert.match(vm.listError,/尚未重新核对/);assert.doesNotMatch(vm.error,/private draft/)
 })
})
test('late list and history cannot restore private rows after a report denial',async t=>{
 let lost=false,listCalls=0,historyCalls=0,resolveList!:(value:unknown)=>void,resolveHistory!:(value:unknown)=>void
 const list=new Promise(r=>{resolveList=r}),history=new Promise(r=>{resolveHistory=r})
 const {vm}=setup(t,{
  getCareerMatch:async()=>{if(lost)throw {status:404};return success(report())},
  listCareerMatches:async()=>++listCalls===1?{...success([]),total:0}:list,
  listCareerMatchRevisions:async()=>++historyCalls===1?{...success([]),total:0}:history,
 })
 await flush();await vm.openReport('report');const oldList=vm.loadList(),oldHistory=vm.loadHistory();lost=true;await vm.openReport('report',undefined,true)
 resolveList({...success([{id:'private-late-row'}]),total:1});resolveHistory({...success([{revision:99}]),total:1});await Promise.all([oldList,oldHistory])
 assert.equal(vm.report,null);assert.equal(vm.rows.length,0);assert.equal(vm.revisions.length,0);assert.equal(vm.loading,false);assert.equal(vm.revisionsLoading,false)
})
test('uncertain reads and saves preserve the current draft instead of treating them as access loss',async t=>{
 let lost=false
 const {vm}=setup(t,{getCareerMatch:async()=>{if(lost)throw {$httpStatus:503};return success(report())},saveCareerMatch:async()=>{throw {response:{status:503}}}})
 await flush();await vm.openReport('report');vm.draft[0].reason='keep uncertain draft';lost=true;await vm.save();await vm.openReport('report',undefined,true)
 assert.equal(vm.report.id,'report');assert.equal(vm.draft[0].reason,'keep uncertain draft');assert.equal(vm.sourcePickerKey,0);assert.ok(vm.error)
})
