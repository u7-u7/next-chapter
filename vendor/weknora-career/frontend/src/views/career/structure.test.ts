import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { setTimeout as pause } from 'node:timers/promises'
import axios from 'axios'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { CareerScopeChangedError, createCareerScopeGuard } from './scope'
import { canonicalClaims, claimDraft, claimProvenance, newClaim, structureBasisMatches, structureDiagnostic, structureError, textDigest, updateClaim, validateClaims, validateStructure } from './structure'
import type { CareerClaim, CareerClaimInput, CareerStructure, CareerStructureBasis, CareerStructureSummary } from '../../types/career'

const success = <T>(data: T) => ({ success: true, data })
const tokenFor = (user = 'review-user', tenant = 1) => `test.${Buffer.from(JSON.stringify({ user_id: user, tenant_id: tenant, type: 'access' })).toString('base64url')}.signature`
function deferred<T>() { let resolve!: (value: T) => void; let reject!: (value: unknown) => void; const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej }); return { promise, resolve, reject } }
const id = '11111111-1111-4111-8111-111111111111', claimId = '22222222-2222-4222-8222-222222222222', groupId = '33333333-3333-4333-8333-333333333333', secondId = '44444444-4444-4444-8444-444444444444'
const sourceText = '前😀证据\r\nJava or Python，不要求两者都有'
const sourceSha256 = 'a'.repeat(64)
const sourceProps = { documentId: 'resume-1', versionId: 'version-1', kind: 'resume' as const, extractionRunId: 'run-1', sourceSha256, sourceText }
const basis: CareerStructureBasis = { document_id: sourceProps.documentId, version_id: sourceProps.versionId, document_kind: 'resume', source_sha256: sourceSha256, text_sha256: await textDigest(sourceText), source_provenance: 'extracted_resume', extraction_run_id: sourceProps.extractionRunId, parser_version: 'native-test', schema_version: 'career-structure-v1', ruleset_version: 'literal-sections-v1' }
const literal: CareerClaim = { id: claimId, group_id: groupId, kind: 'skill', field: 'statement', value: '😀证据', status: 'proposed', evidence: [{ start: 1, end: 4, quote: '😀证据', quote_sha256: await textDigest('😀证据'), locators: [{ type: 'pdf', page: 1, mapping: 'exact', source_hash: sourceSha256 }], coverage: 'full' }], origin: 'source_literal', evidence_use: 'support', rule_id: 'section_literal' }
const initial: CareerStructure = { id, basis, revision: 1, created_at: '2026-10-29T00:00:00Z', updated_at: '2026-10-29T00:00:00Z', claims: [literal], diagnostics: [{ code: 'proposed_claims', claim_id: null, message: 'Do not echo outside diagnostic allowlist' }] }
const summary = (set = initial): CareerStructureSummary => ({ id: set.id, basis: set.basis, revision: set.revision, created_at: set.created_at, updated_at: set.updated_at, claim_count: set.claims.length, confirmed_count: set.claims.filter(c => c.status === 'confirmed').length })
const source = { ...sourceProps, textSha256: basis.text_sha256 }
async function saved(claims: CareerClaimInput[], revision = 2): Promise<CareerStructure> {
  const runes = Array.from(sourceText)
  return { ...initial, revision, claims: await Promise.all(claims.map(async claim => {
    const provenance = claimProvenance(claim, runes)
    return { ...claimDraft(claim), origin: provenance.origin as CareerClaim['origin'], evidence_use: provenance.use as CareerClaim['evidence_use'], rule_id: null, evidence: await Promise.all(claim.evidence.map(async range => { const quote = runes.slice(range.start, range.end).join(''); return { ...range, quote, quote_sha256: await textDigest(quote), locators: [], coverage: 'unknown' as const } })) }
  })) }
}
function setup(t: Parameters<typeof fixture>[0], overrides: Record<string, unknown> = {}, props = sourceProps) {
  const values = new Map<string, string>([['weknora_user', JSON.stringify({ id: 'review-user', tenant_id: 1 })], ['weknora_tenant', JSON.stringify({ id: 1 })], ['weknora_token', tokenFor()]])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const f = fixture(t, storage); Object.assign(f.window, { confirm: () => true })
  const auth = vue.reactive({ currentUserId: 'review-user', effectiveTenantId: 1, token: tokenFor() })
  const composable = f.evaluate(readFileSync(new URL('./useCareerScope.ts', import.meta.url), 'utf8'), { vue, '@/stores/auth': { useAuthStore: () => auth }, './scope': { createCareerScopeGuard } })
  let leave: (() => boolean) | undefined, routeUpdate: (() => boolean) | undefined
  const api = {
    listCareerStructures: async () => ({ ...success([summary()]), total: 1 }), getCareerStructure: async (_scope: unknown, _id: string, revision?: number) => success({ ...initial, id: _id, revision: revision || 1 }),
    listCareerStructureRevisions: async () => ({ ...success([{ revision: 1, created_at: initial.created_at, claim_count: 1, confirmed_count: 0 }]), total: 1 }),
    generateCareerStructure: async () => success({ ...initial, id: secondId }), saveCareerStructure: async (_scope: unknown, _id: string, revision: number, claims: CareerClaimInput[]) => success(await saved(claims, revision + 1)), ...overrides,
  }
  const component = f.component(new URL('./CareerStructureReview.vue', import.meta.url), { '@/api/career': api, './useCareerScope': composable, 'vue-router': { onBeforeRouteLeave: (callback: () => boolean) => { leave = callback }, onBeforeRouteUpdate: (callback: () => boolean) => { routeUpdate = callback } } }, props)
  return { ...f, ...component, storage, auth, leave: () => leave?.(), routeUpdate: () => routeUpdate?.() }
}
async function ready(vm: any) { for (let i = 0; i < 100 && (!vm.sourceReady || vm.setsLoading); i++) { await pause(2); await flush() }; assert.equal(vm.sourceReady, true) }
async function opened(vm: any) { await ready(vm); await vm.openSet(id) }

test('hashing and evidence use exact Unicode/rune slices, preserving CRLF and combining characters', async () => {
  assert.notEqual(await textDigest('e\u0301'), await textDigest('é')); assert.notEqual(await textDigest('a\r\nb'), await textDigest('a\nb'))
  assert.equal(await validateStructure(initial, source), true)
  assert.equal(await validateStructure({ ...initial, claims: [{ ...literal, evidence: [{ ...literal.evidence[0]!, quote: 'wrong' }] }] }, source), false)
  assert.equal(await validateStructure({ ...initial, claims: [{ ...literal, evidence: [{ ...literal.evidence[0]!, quote_sha256: 'wrong' }] }] }, source), false)
  assert.equal(structureBasisMatches({ ...basis, source_sha256: basis.text_sha256 }, source), false)
})
test('a new exact selected slice is literal with no fact-verification meaning; rewrites and merged spans remain manual', () => {
  assert.deepEqual(claimProvenance({ ...claimDraft(literal), id: secondId }, Array.from(sourceText)), { origin: 'source_literal', use: 'support' })
  assert.deepEqual(claimProvenance({ ...claimDraft(literal), value: 'expert' }, Array.from(sourceText)), { origin: 'manual', use: 'context' })
  assert.deepEqual(claimProvenance({ ...claimDraft(literal), evidence: [] }, Array.from(sourceText)), { origin: 'manual', use: 'none' })
  assert.deepEqual(claimProvenance({ ...claimDraft(literal), evidence: [{ start: 1, end: 2 }, { start: 2, end: 4 }] }, Array.from(sourceText)), { origin: 'manual', use: 'context' })
})
test('malformed ranges, mismatched fields/groups, duplicate IDs and over-limit values cannot be submitted', () => {
  assert.equal(validateClaims([claimDraft(literal)], sourceText), null)
  assert.ok(validateClaims([{ ...claimDraft(literal), evidence: [{ start: 0, end: 9999 }] }], sourceText))
  assert.ok(validateClaims([{ ...claimDraft(literal), evidence: [{ start: NaN, end: 2 }] }], sourceText))
  assert.ok(validateClaims([{ ...claimDraft(literal), field: 'degree' }], sourceText))
  assert.ok(validateClaims([claimDraft(literal), { ...claimDraft(literal), id: secondId, kind: 'experience' }], sourceText))
  assert.ok(validateClaims([claimDraft(literal), claimDraft(literal)], sourceText))
  assert.ok(validateClaims([{ ...claimDraft(literal), value: '字'.repeat(4001) }], sourceText))
  assert.ok(validateClaims([{ ...claimDraft(literal), value: '\ud800' }], sourceText))
  assert.equal(validateClaims([], sourceText), null)
})
test('claim drafts strip server authority and edited confirmed values downgrade to proposed', () => {
  const draft = claimDraft(literal); assert.deepEqual(Object.keys(draft.evidence[0]!), ['start', 'end']); assert.equal('origin' in draft, false); assert.equal('rule_id' in draft, false)
  const confirmed = { ...draft, status: 'confirmed' as const }
  assert.equal(updateClaim(confirmed, { value: '改写' }).status, 'proposed'); assert.equal(updateClaim(confirmed, { value: confirmed.value }).status, 'confirmed')
  assert.equal(newClaim().evidence.length, 0)
})
test('diagnostics and errors do not echo source text and distinguish quota from ordinary validation', () => {
  assert.equal(structureError({ message: 'private resume' }).includes('private'), false)
  assert.equal(structureDiagnostic('private resume').includes('private'), false)
  assert.match(structureDiagnostic('missing_recognized_section'), /不代表/)
  assert.match(structureError({ status: 422, error: { code: 1010 } }), /不符合/)
  assert.match(structureError({ status: 422, error: { details: { reason: 'structure_capacity_exceeded' } } }), /50 修订/)
})
test('source hash and actual set list load without auto-opening another confirmed set', async t => {
  const { vm } = setup(t); await ready(vm); assert.equal(vm.sourceHash, basis.text_sha256); assert.equal(vm.sets.length, 1); assert.equal(vm.active, null)
})
test('list failure remains distinct from empty success and retries actual server data', async t => {
  let fail = true
  const { vm } = setup(t, { listCareerStructures: async () => { if (fail) throw { status: 503 }; return { ...success([]), total: 0 } } })
  await ready(vm); assert.ok(vm.setsError); fail = false; await vm.loadSets(); assert.equal(vm.setsError, ''); assert.equal(vm.sets.length, 0)
})
test('generation is single flight and creates a separate unopened set without overwriting dirty review', async t => {
  const pending = deferred<ReturnType<typeof success<CareerStructure>>>(); let writes = 0
  const { vm } = setup(t, { generateCareerStructure: () => { writes++; return pending.promise } })
  await opened(vm); vm.markClaim('confirmed'); const before = canonicalClaims(vm.draft); const generating = vm.generateSet(); await vm.generateSet(); assert.equal(writes, 1)
  pending.resolve(success({ ...initial, id: secondId })); await generating
  assert.equal(vm.active.id, id); assert.equal(canonicalClaims(vm.draft), before); assert.equal(vm.dirty, true); assert.equal(vm.generated.id, secondId)
})
test('unknown generation retries use one intent, acknowledged next generation uses a new intent', async t => {
  const keys: string[] = []; let fail = true
  const { vm } = setup(t, { generateCareerStructure: async (_scope: unknown, _kind: unknown, _doc: string, _ver: string, key: string) => { keys.push(key); if (fail) throw { status: 504 }; return success(initial) } })
  await ready(vm); await vm.generateSet(); fail = false; await vm.generateSet(); await vm.generateSet()
  assert.equal(keys[0], keys[1]); assert.notEqual(keys[1], keys[2]); assert.equal(vm.active, null)
})
test('confirmation/rejection are draft decisions; explicit whole-set CAS save persists no client authority', async t => {
  const calls: any[] = []
  const { vm } = setup(t, { saveCareerStructure: async (_scope: unknown, setId: string, revision: number, claims: CareerClaimInput[]) => { calls.push({ setId, revision, claims }); return success(await saved(claims)) } })
  await opened(vm); vm.markClaim('confirmed'); assert.equal(calls.length, 0); assert.equal(vm.dirty, true)
  await vm.saveDraft(); assert.equal(calls[0].revision, 1); assert.equal(calls[0].claims[0].status, 'confirmed'); assert.equal('origin' in calls[0].claims[0], false)
  assert.equal(vm.active.revision, 2); assert.equal(vm.dirty, false); assert.match(vm.feedback, /不是资历真实性核验/)
})
test('editing a confirmed value, kind, field or evidence resets proposed and requires deliberate reconfirmation', async t => {
  const confirmed = { ...initial, claims: [{ ...literal, status: 'confirmed' as const }] }
  const { vm } = setup(t, { getCareerStructure: async () => success(confirmed) }); await opened(vm)
  vm.editClaim({ value: '手工改写' }); assert.equal(vm.selected.status, 'proposed'); assert.equal(vm.provenance.origin, 'manual'); assert.equal(vm.provenance.use, 'context')
  vm.markClaim('confirmed'); assert.equal(vm.selected.status, 'confirmed'); vm.editRange(0, 'end', '3'); assert.equal(vm.selected.status, 'proposed')
  vm.markClaim('confirmed'); vm.changeKind('experience'); assert.equal(vm.selected.status, 'proposed'); assert.equal(vm.selected.kind, 'experience'); assert.notEqual(vm.selected.group_id, groupId)
})
test('manual new entries have no fabricated evidence and literal fill uses exact raw selected slice', async t => {
  const { vm } = setup(t); await opened(vm); vm.addClaim(); assert.equal(vm.selected.evidence.length, 0); assert.equal(vm.provenance.use, 'none')
  vm.editClaim({ value: '手工陈述' }); vm.markClaim('confirmed'); assert.equal(vm.provenance.origin, 'manual'); vm.addRange(); vm.editRange(0, 'start', '1'); vm.editRange(0, 'end', '4'); vm.literalValue()
  assert.equal(vm.selected.value, '😀证据'); assert.equal(vm.selected.status, 'proposed'); assert.equal(vm.provenance.origin, 'source_literal')
})
test('malicious evidence and source/hash mismatch are rejected without overwriting existing draft', async t => {
  let bad = false
  const { vm } = setup(t, { getCareerStructure: async () => success(bad ? { ...initial, basis: { ...basis, extraction_run_id: 'other-run' } } : initial) })
  await opened(vm); vm.editClaim({ value: '保留草稿' }); bad = true; await vm.openSet(id)
  assert.equal(vm.selected.value, '保留草稿'); assert.ok(vm.openError)
})
test('save is single flight; in-flight mutation blocks leaving until resolved', async t => {
  const pending = deferred<ReturnType<typeof success<CareerStructure>>>(); let calls = 0
  const { vm, leave } = setup(t, { saveCareerStructure: () => { calls++; return pending.promise } })
  await opened(vm); vm.markClaim('confirmed'); const saving = vm.saveDraft(); await vm.saveDraft(); assert.equal(calls, 1); assert.equal(leave(), false)
  pending.resolve(success(await saved(vm.draft))); await saving; assert.equal(vm.dirty, false)
})
test('CAS409 preserves complete draft and never silently advances expected revision', async t => {
  const { vm } = setup(t, { saveCareerStructure: async () => { throw { status: 409 } } })
  await opened(vm); vm.markClaim('confirmed'); await vm.saveDraft(); assert.equal(vm.draft[0].status, 'confirmed'); assert.equal(vm.active.revision, 1); assert.equal(vm.dirty, true); assert.match(vm.writeError, /草稿仍保留/)
})
test('uncertain PUT reconciles exact current content by read, without writing twice', async t => {
  let remote = initial, writes = 0
  const { vm } = setup(t, { getCareerStructure: async () => success(remote), saveCareerStructure: async (_s: unknown, _id: string, _rev: number, claims: CareerClaimInput[]) => { writes++; remote = await saved(claims); throw { status: 504 } } })
  await opened(vm); vm.markClaim('confirmed'); await vm.saveDraft(); assert.equal(vm.dirty, true); await vm.reconcileSave()
  assert.equal(writes, 1); assert.equal(vm.active.revision, 2); assert.equal(vm.dirty, false); assert.match(vm.feedback, /未再次写入/)
})
test('reconciliation never discards a different local draft or silently accepts a newer differing revision', async t => {
  let remote = initial
  const { vm } = setup(t, { getCareerStructure: async () => success(remote) })
  await opened(vm); vm.editClaim({ value: '保留不同草稿' }); remote = await saved([{ ...claimDraft(literal), status: 'rejected' }]); await vm.reconcileSave()
  assert.equal(vm.selected.value, '保留不同草稿'); assert.equal(vm.active.revision, 1); assert.equal(vm.dirty, true); assert.match(vm.writeError, /内容与此草稿不同/)
})
test('dirty cancel, back and same-route navigation can be rejected without losing draft', async t => {
  const { vm, window, leave, routeUpdate } = setup(t); await opened(vm); vm.markClaim('confirmed'); Object.assign(window, { confirm: () => false })
  vm.cancelDraft(); await vm.openSet(secondId); assert.equal(vm.active.id, id); assert.equal(vm.dirty, true); assert.equal(leave(), false); assert.equal(routeUpdate(), false)
  Object.assign(window, { confirm: () => true }); vm.cancelDraft(); assert.equal(vm.dirty, false); assert.equal(vm.draft[0].status, 'proposed')
})
test('historical revisions are read-only; return to latest explicitly reopens current revision', async t => {
  let writes = 0
  const { vm } = setup(t, { getCareerStructure: async (_s: unknown, _id: string, revision?: number) => success({ ...initial, revision: revision || 3 }), saveCareerStructure: async () => { writes++; return success(initial) } })
  await ready(vm); await vm.openSet(id, 1); assert.equal(vm.historical, true); vm.markClaim('confirmed'); vm.editClaim({ value: 'forbidden' }); await vm.saveDraft()
  assert.equal(writes, 0); assert.equal(vm.selected.value, literal.value); assert.equal(vm.selected.status, 'proposed')
  await vm.openSet(id); assert.equal(vm.historical, false); assert.equal(vm.active.revision, 3)
})
test('later set navigation invalidates older pending reads, and read-only navigation is not frozen by GET', async t => {
  const pending = deferred<ReturnType<typeof success<CareerStructure>>>()
  const { vm, leave } = setup(t, { getCareerStructure: async (_s: unknown, setId: string) => setId === id ? pending.promise : success({ ...initial, id: secondId }) })
  await ready(vm); const first = vm.openSet(id); assert.equal(leave(), true); await vm.openSet(secondId); pending.resolve(success(initial)); await first
  assert.equal(vm.active.id, secondId); assert.equal(vm.opening, false)
})
test('own-account scope transition clears raw claims, quotes, pending set and private hashes', async t => {
  const { vm, storage, window } = setup(t); await opened(vm); vm.markClaim('confirmed'); storage.setItem('weknora_selected_tenant_id', '2'); window.dispatchEvent(new Event('focus'))
  assert.equal(vm.scopeChanged, true); assert.equal(vm.active, null); assert.equal(vm.draft.length, 0); assert.equal(vm.sourceHash, ''); assert.equal(vm.runes.length, 0); assert.equal(vm.canLeave(), true)
})
test('late save after account transition cannot acknowledge success or restore private claims', async t => {
  const pending = deferred<ReturnType<typeof success<CareerStructure>>>()
  const { vm, storage } = setup(t, { saveCareerStructure: () => pending.promise }); await opened(vm); vm.markClaim('confirmed'); const saving = vm.saveDraft()
  storage.setItem('weknora_token', tokenFor('other-user')); pending.resolve(success(await saved(vm.draft))); await saving
  assert.equal(vm.scopeChanged, true); assert.equal(vm.active, null); assert.equal(vm.feedback, ''); assert.equal(vm.draft.length, 0)
})
test('source prop change fences late generated candidate and cannot transplant old evidence into new version', async t => {
  const pending = deferred<ReturnType<typeof success<CareerStructure>>>()
  const { vm } = setup(t, { generateCareerStructure: () => pending.promise }); await ready(vm); const generating = vm.generateSet()
  vm.$.props.versionId = 'version-2'; await flush(); pending.resolve(success(initial)); await generating
  assert.equal(vm.generated, null); assert.equal(vm.active, null); assert.equal(vm.draft.length, 0)
})
test('unmount suppresses pending read/generation completions and does not fetch after disposal', async t => {
  const pending = deferred<ReturnType<typeof success<CareerStructure>>>(); let lists = 0
  const { vm, close } = setup(t, { generateCareerStructure: () => pending.promise, listCareerStructures: async () => { lists++; return { ...success([]), total: 0 } } })
  await ready(vm); const generating = vm.generateSet(); close(); pending.resolve(success(initial)); await generating
  assert.equal(vm.generated, null); assert.equal(lists, 1)
})
test('structure adapters strip provenance fields from wire schemas and retain final scope fences', async t => {
  const { storage, evaluate } = setup(t); const scope = createCareerScopeGuard(storage, () => {}); const calls: any[] = []
  const api = evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': { get: async (url: string, config: any) => { calls.push({ url, config }); return success(initial) }, post: async (url: string, body: any, config: any) => { calls.push({ url, body, config }); return success(initial) }, put: async (url: string, body: any, config: any) => { calls.push({ url, body, config }); return success(initial) } } })
  await api.generateCareerStructure(scope, 'resume', 'a/b', 'v/1', 'key', 'run-id'); await api.generateCareerStructure(scope, 'job', 'id', 'ver', 'job-key'); await api.getCareerStructure(scope, 's/1', 2); await api.saveCareerStructure(scope, id, 1, [claimDraft(literal)]); await api.listCareerStructureRevisions(scope, id, 20)
  assert.match(calls[0].url, /a%2Fb\/versions\/v%2F1\/structures/); assert.equal(calls[0].body.extraction_run_id, 'run-id'); assert.equal('extraction_run_id' in calls[1].body, false); assert.match(calls[2].url, /s%2F1\?revision=2/)
  assert.equal(calls[3].body.expected_revision, 1); assert.equal('quote' in calls[3].body.claims[0].evidence[0], false); assert.match(calls[4].url, /limit=20&offset=20/)
  storage.setItem('weknora_selected_tenant_id', '2'); for (const call of calls) assert.throws(call.config.assertCurrentContext, CareerScopeChangedError)
})
test('templates render escaped source text and distinguish literal, manual, confirmation and historical state', () => {
  const template = readFileSync(new URL('./CareerStructureReview.vue', import.meta.url), 'utf8')
  assert.doesNotMatch(template, /v-html|<iframe|<img/); assert.match(template, /出现于原文 ≠ 资历真实/); assert.match(template, /引用只作上下文/); assert.match(template, /历史只读/)
  assert.match(template, /segments.before/); assert.match(template, /segments.selected/)
})


test('old ruleset snapshots remain readable but cannot be edited or silently upgraded', async t => {
  const old = { ...initial, basis: { ...basis, ruleset_version: 'literal-sections-legacy', parser_version: 'native-reader-v1' } }
  assert.equal(await validateStructure(old, source), true)
  const { vm } = setup(t, { getCareerStructure: async () => success(old) }); await opened(vm)
  assert.equal(vm.active.basis.ruleset_version, 'literal-sections-legacy'); assert.equal(vm.historical, true)
  vm.editClaim({ value: 'change' }); vm.markClaim('confirmed'); await vm.saveDraft()
  assert.equal(vm.selected.value, literal.value); assert.equal(vm.selected.status, 'proposed')
  assert.equal(structureBasisMatches({ ...basis, schema_version: 'unknown-schema' }, source), false)
})
test('source-kind matrix, duplicate ranges, whitespace-only values and unsafe controls are rejected without normalization', () => {
  assert.ok(validateClaims([claimDraft(literal)], sourceText, 'job'))
  assert.ok(validateClaims([{ ...claimDraft(literal), kind: 'jd_requirement' }], sourceText, 'resume'))
  for (const value of ['   \t\r\n', 'bad\u0001control', 'bad\u0085control']) assert.ok(validateClaims([{ ...claimDraft(literal), value }], sourceText, 'resume'))
  assert.ok(validateClaims([{ ...claimDraft(literal), evidence: [{ start: 1, end: 4 }, { start: 1, end: 4 }] }], sourceText))
  assert.equal(validateClaims([{ ...claimDraft(literal), value: ' 保持\r\n空白 ' }], sourceText, 'resume'), null)
})
test('source operation lock prevents new draft edits while a confirmed parent navigation is pending', async t => {
  const { vm } = setup(t); await opened(vm); vm.$.props.locked = true; await flush()
  assert.equal(vm.canLeave(), false); vm.markClaim('confirmed'); vm.addClaim(); assert.equal(vm.draft.length, 1); assert.equal(vm.selected.status, 'proposed')
})

test('file JD provenance is distinct from manual JD and resume, without rewriting native evidence',()=>{
 const fileSource={...sourceProps,kind:'job' as const,textSha256:basis.text_sha256,sourceText,extractionRunId:'job-run'}
 const fileBasis={...basis,document_kind:'job' as const,source_provenance:'extracted_job' as const,extraction_run_id:'job-run'}
 assert.equal(structureBasisMatches(fileBasis,fileSource),true)
 assert.equal(structureBasisMatches({...fileBasis,source_provenance:'provided_job_text'},fileSource),false)
 assert.equal(structureBasisMatches({...fileBasis,source_provenance:'extracted_resume'},fileSource),false)
 assert.equal(structureBasisMatches({...fileBasis,parser_version:null},fileSource),false)
})
