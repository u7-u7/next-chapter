import assert from 'node:assert/strict'
import test from 'node:test'
import axios from 'axios'
import { readFileSync } from 'node:fs'
import type { CareerDiagnosisReport, CareerDiagnosisIntentView, CareerDiagnosisFinding } from '../../types/career'
import { fixture, flush } from '../../test-utils/vueFixture'
import { createCareerScopeGuard } from './scope'
import { textDigest } from './structure'
import { modelDiagnosisProtocol, validDiagnosisChoice, validateModelDiagnosisReport, validateModelDiagnosisFindings, validateModelDiagnosisIntent } from './resumeModelDiagnosis'
const doc = '11111111-1111-4111-8111-111111111111', version = '22222222-2222-4222-8222-222222222222', run = '33333333-3333-4333-8333-333333333333'
const id = '44444444-4444-4444-8444-444444444444', call = '55555555-5555-4555-8555-555555555555', consent = '66666666-6666-4666-8666-666666666666'
const text = '合成😀é\nTODO', size = Array.from(text).length, source = { kind: 'resume' as const, documentId: doc, versionId: version, extractionRunId: run, sourceSha256: 'a'.repeat(64), textSha256: await textDigest(text), sourceText: text }
const model = { id: 'synthetic-only', provider: 'synthetic', model_name: 'SYNTHETIC', destination: 'https://synthetic.invalid/v1', profile: { context_window: 65536, max_input_bytes: 60000, core_bytes: 4096, max_output_tokens: 2048 } }
const pending: CareerDiagnosisReport = { id, basis: { document_id: doc, version_id: version, document_kind: 'resume', source_sha256: source.sourceSha256, text_sha256: source.textSha256, source_provenance: 'extracted_resume', extraction_run_id: run, parser_version: 'native/v2', schema_version: 'career-structure-v1', ruleset_version: 'literal-sections-v1' }, review: null, review_text: '', model, plan: { protocol: modelDiagnosisProtocol, text_runes: size, text_bytes: new TextEncoder().encode(text).length, text_sha256: source.textSha256, cores: [{ start: 0, end: size }], review_cores: [], review_runes: 0, review_bytes: 0, review_text_sha256: '', max_calls: 1 }, status: 'awaiting_consent', coverage_complete: false, completed_runes: 0, completed_review_runes: 0, unknown_calls: 0, calls: [{ id: call, kind: 'leaf', channel: 'original', position: 0, core: { start: 0, end: size }, children: [], status: 'pending', safe_code: '', delivery_may_have_occurred: false, summary: '', created_at: '2026-11-14T00:00:00Z', finished_at: null }], summary: '', review_revision: 0, created_at: '2026-11-14T00:00:00Z', expires_at: '2026-11-21T00:00:00Z' }
const intent: CareerDiagnosisIntentView = { id: consent, report_id: id, call_id: call, model, messages: [{ role: 'system', content: 'SYNTHETIC instruction' }, { role: 'user', content: text }], exact_payload: { protocol: modelDiagnosisProtocol, call_id: call, kind: 'leaf', channel: 'original', basis: pending.basis, core: pending.plan.cores[0], text, children: [] }, created_at: pending.created_at, expires_at: '2026-11-14T00:05:00Z', consumed: false }
const evidence = { kind: 'original' as const, start: size - 4, end: size, quote: 'TODO', quote_sha256: await textDigest('TODO'), locators: [{ type: 'pdf' as const, page: 1, source_hash: source.sourceSha256 }], coverage: 'full' as const }
const finding: CareerDiagnosisFinding = { id: 'b'.repeat(64), call_id: call, category: 'clarity', message: '合成检查提示', suggestion: '请核对占位内容', scope: 'source', evidence: [evidence], semantic_support: 'not_verified' }
const complete: CareerDiagnosisReport = { ...pending, status: 'complete', coverage_complete: true, completed_runes: size, calls: pending.calls.map(c => ({ ...c, status: 'succeeded', delivery_may_have_occurred: true, summary: 'SYNTHETIC unverified suggestion' })), summary: 'SYNTHETIC unverified suggestion' }
const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v))
const ok = <T>(data: T) => ({ success: true, data })
test('full-source plan validation rejects tail loss, false complete and wrong source pins', async () => {
 assert.equal(await validateModelDiagnosisReport(pending, source), true); assert.equal(await validateModelDiagnosisReport(complete, source), true)
 for (const bad of [{ ...pending, plan: { ...pending.plan, cores: [{ start: 0, end: size - 1 }] } }, { ...pending, status: 'complete', coverage_complete: true }, { ...complete, unknown_calls: 1 }, { ...pending, basis: { ...pending.basis, extraction_run_id: version } }]) assert.equal(await validateModelDiagnosisReport(bad, source), false)
})
test('quote validation distinguishes original from saved human review and rejects fabricated location', async () => {
 assert.equal(await validateModelDiagnosisFindings([finding], complete, source), true)
 assert.equal(await validateModelDiagnosisFindings([{ ...finding, evidence: [{ ...evidence, quote: 'forged' }] }], complete, source), false)
 const reviewText = JSON.stringify({ claims: [{ value: '人工😀自述' }], diagnostics: [] }), count = Array.from(reviewText).length, reviewCall = '77777777-7777-4777-8777-777777777777', summaryCall = '88888888-8888-4888-8888-888888888888', first = complete.calls[0]
 assert.ok(first)
 const r: CareerDiagnosisReport = { ...complete, review: { structure_id: id, revision: 2 }, review_text: reviewText, completed_review_runes: count, plan: { ...pending.plan, review_cores: [{ start: 0, end: count }], review_runes: count, review_bytes: new TextEncoder().encode(reviewText).length, review_text_sha256: await textDigest(reviewText), max_calls: 3 }, calls: [...complete.calls, { ...first, id: reviewCall, channel: 'user_review', position: 1, core: { start: 0, end: count } }, { ...first, id: summaryCall, kind: 'summary', channel: 'aggregate', position: 2, core: null, children: [call, reviewCall] }] }
 assert.equal(await validateModelDiagnosisReport(r, source), true)
 const manual: CareerDiagnosisFinding = { ...finding, call_id: reviewCall, evidence: [{ ...evidence, kind: 'user_review', start: 0, end: count, quote: reviewText, quote_sha256: await textDigest(reviewText), review_id: id, review_revision: 2, locators: [] }] }
 assert.equal(await validateModelDiagnosisFindings([manual], r, source), true)
 assert.equal(await validateModelDiagnosisFindings([{ ...manual, evidence: manual.evidence.map(e => ({ ...e, locators: evidence.locators })) }], r, source), false)
 assert.equal(await validateModelDiagnosisFindings([{ ...manual, evidence: manual.evidence.map(e => ({ ...e, kind: 'original' as const })) }], r, source), false)
})
function setup(t: Parameters<typeof fixture>[0], overrides: Record<string, unknown> = {}) {
 const values = new Map([['weknora_user', JSON.stringify({ id: 'model-diagnosis-user', tenant_id: 1 })], ['weknora_tenant', '{"id":1}'], ['weknora_token', `test.${Buffer.from(JSON.stringify({ user_id: 'model-diagnosis-user', tenant_id: 1, type: 'access' })).toString('base64url')}.signature`]])
 const storage = { getItem: (k: string) => values.get(k) ?? null, setItem: (k: string, v: string) => { values.set(k, v) }, removeItem: (k: string) => { values.delete(k) } }, scope = createCareerScopeGuard(storage, () => {}); t.after(scope.dispose)
 const f = fixture(t, storage), unavailable: number[] = [], api = { getCareerDiagnosisCapabilities: async () => ok({ available: true, reason: 'ready', models: [model] }), listCareerDiagnoses: async () => ({ ...ok([]), total: 0 }), createCareerDiagnosis: async () => ok(copy(pending)), getCareerDiagnosis: async () => ok(copy(pending)), issueCareerDiagnosisIntent: async () => ok(copy(intent)), getCareerDiagnosisIntent: async () => ok(copy(intent)), confirmCareerDiagnosisIntent: async () => ok(copy(pending)), cancelCareerDiagnosis: async () => ok({ ...copy(pending), status: 'cancelled' }), listCareerDiagnosisFindings: async () => ({ ...ok([]), total: 0 }), getCareerDiagnosisReview: async () => ok({ report_id: id, revision: 0, decisions: [], created_at: pending.created_at }), saveCareerDiagnosisReview: async () => ok({ report_id: id, revision: 1, decisions: [], created_at: pending.created_at }), ...overrides }
 const mounted = f.component(new URL('./CareerResumeModelDiagnosis.vue', import.meta.url), { '@/api/career': api }, { scope, source: copy(source), structure: null, locked: false, 'onSource-unavailable': (status: number) => { unavailable.push(status) } }); mounted.vm.preferencesBlocked = false; return { ...mounted, scope, unavailable, evaluate: f.evaluate, storage }
}
test('creating plan and viewing full disclosure never send; unknown confirmation requires reconciliation', async t => {
 let calls = 0; const f = setup(t, { confirmCareerDiagnosisIntent: async () => { calls++; throw { status: 504 } } }); await flush(); await f.vm.createReport(); await f.vm.prepareCall(f.vm.report.calls[0]); assert.equal(calls, 0); assert.equal(f.vm.approved, false); await f.vm.confirmCall(); assert.equal(calls, 0)
 f.vm.approved = true; await f.vm.confirmCall(); assert.equal(calls, 1); assert.equal(f.vm.approved, false); assert.equal(f.vm.uncertain, true); f.vm.approved = true; await f.vm.confirmCall(); assert.equal(calls, 1)
})
test('explicit confirmation retry after reconciliation keeps its original idempotency key', async t => {
 const keys: string[] = []; const f = setup(t, { confirmCareerDiagnosisIntent: async (_scope: unknown, _id: string, key: string) => { keys.push(key); if (keys.length === 1) throw { status: 504 }; return ok(copy(pending)) } }); await flush(); await f.vm.createReport(); await f.vm.prepareCall(f.vm.report.calls[0]); f.vm.approved = true; await f.vm.confirmCall(); await f.vm.reconcileIntent(); assert.equal(f.vm.approved, false); f.vm.approved = true; await f.vm.confirmCall(); assert.equal(keys.length, 2); assert.equal(keys[0], keys[1])
})
test('source, account and unmount changes discard late private report writes', async t => {
 for (const kind of ['source', 'account', 'unmount']) await t.test(kind, async child => { let release: ((v: { success: boolean; data: CareerDiagnosisReport }) => void) | undefined
  const f = setup(child, { createCareerDiagnosis: () => new Promise(resolve => { release = resolve }) }); await flush(); const work = f.vm.createReport()
  if (kind === 'source') { f.vm.$.props.source = { ...source, versionId: doc }; await flush() } else if (kind === 'account') f.scope.invalidate(); else f.close()
  assert.ok(release); release(ok(copy(pending))); await work; assert.equal(f.vm.report, null)
 })
})
test('decision CAS sends only changed findings; conflict preserves draft and original source', async t => {
 let patch: unknown; const f = setup(t, { getCareerDiagnosis: async () => ok({ ...copy(complete), review_revision: 1 }), listCareerDiagnosisFindings: async () => ({ ...ok([copy(finding)]), total: 1 }), getCareerDiagnosisReview: async () => ok({ report_id: id, revision: 1, decisions: [], created_at: pending.created_at }), saveCareerDiagnosisReview: async (_scope: unknown, _id: string, _revision: number, values: unknown) => { patch = values; throw { status: 409 } } }); await flush(); await f.vm.openReport(id); f.vm.chooseDecision(finding.id, 'accepted'); assert.equal(f.vm.dirty, true); await f.vm.saveDecisions(); assert.deepEqual(copy(patch), [{ finding_id: finding.id, status: 'accepted' }]); assert.equal(f.vm.decisionDraft[finding.id], 'accepted'); assert.equal(source.sourceText, text)
})
test('revocation emits ancestor erasure instead of showing empty successful reports', async t => { const f = setup(t, { getCareerDiagnosis: async () => { throw { status: 404 } } }); await flush(); await f.vm.openReport(id); assert.equal(f.vm.report, null); assert.deepEqual(f.unavailable, [404]) })

test('personal sending permission blocks confirmation even when a checkbox was previously selected', async t => {
 const f = setup(t); await flush(); await f.vm.createReport(); await f.vm.prepareCall(f.vm.report.calls[0]); f.vm.approved = true; f.vm.preferencesBlocked = true; await flush(); assert.equal(f.vm.approved, false); await f.vm.confirmCall(); assert.equal(f.vm.intent.consumed, false)
})

test('diagnosis adapters bind exact resource IDs, single confirmation and final current-scope request checks', async t => {
 const f = setup(t); await flush(); const calls: { url: string; body?: unknown; config: { assertCurrentContext: () => void; transformRequest: unknown[] } }[] = []
 const api = f.evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': { get: async (url: string, config: typeof calls[number]['config']) => { calls.push({ url, config }); return ok(copy(pending)) }, post: async (url: string, body: unknown, config: typeof calls[number]['config']) => { calls.push({ url, body, config }); return ok(copy(pending)) } } })
 await api.createCareerDiagnosis(f.scope, 'resume/a', 'version/b', { extraction_run_id: run, model_id: model.id, idempotency_key: 'source-key' })
 await api.issueCareerDiagnosisIntent(f.scope, 'report/a', 'call/b')
 await api.confirmCareerDiagnosisIntent(f.scope, 'intent/a', 'stable-confirm-key')
 await api.getCareerDiagnosis(f.scope, 'report/a')
 assert.match(calls[0]!.url, /resumes\/resume%2Fa\/versions\/version%2Fb\/model-diagnoses$/)
 assert.match(calls[1]!.url, /model-diagnoses\/report%2Fa\/calls\/call%2Fb\/intents$/)
 assert.deepEqual(copy(calls[2]!.body), { approved: true, idempotency_key: 'stable-confirm-key' })
 for (const call of calls) { assert.equal(typeof call.config.assertCurrentContext, 'function'); assert.equal(typeof call.config.transformRequest[0], 'function') }
 f.storage.setItem('weknora_selected_tenant_id', '2'); for (const call of calls) assert.throws(call.config.assertCurrentContext)
})

test('choice profile uses actual domain byte/output/window boundaries rather than a convenient mock', () => {
 assert.equal(validDiagnosisChoice(model), true)
 for (const change of [{ core_bytes: 4095 }, { core_bytes: 16385 }, { core_bytes: 4096.5 }, { max_input_bytes: 7 * 4096 + 8191 }, { max_input_bytes: 131073 }, { max_output_tokens: 511 }, { max_output_tokens: 4097 }, { context_window: 60000 + 2048 + 1023 }]) assert.equal(validDiagnosisChoice({ ...model, profile: { ...model.profile, ...change } }), false)
 assert.equal(validDiagnosisChoice({ ...model, profile: { context_window: 32768, max_input_bytes: 16384, core_bytes: 4096, max_output_tokens: 2048 } }), false)
})
async function multiLeafFixture() {
 const longText = 'x'.repeat(4096) + text, total = Array.from(longText).length, longSource = { ...source, sourceText: longText, textSha256: await textDigest(longText) }, other = '77777777-7777-4777-8777-777777777777', root = '88888888-8888-4888-8888-888888888888'
 const first = complete.calls[0]; assert.ok(first)
 const report: CareerDiagnosisReport = { ...complete, basis: { ...complete.basis, text_sha256: longSource.textSha256 }, plan: { ...complete.plan, text_runes: total, text_bytes: new TextEncoder().encode(longText).length, text_sha256: longSource.textSha256, cores: [{ start: 0, end: 4096 }, { start: 4096, end: total }], max_calls: 3 }, completed_runes: total, calls: [{ ...first, core: { start: 0, end: 4096 } }, { ...first, id: other, core: { start: 4096, end: total }, position: 1 }, { ...first, id: root, kind: 'summary', channel: 'aggregate', core: null, children: [call, other], position: 2 }] }
 return { report, source: longSource, root }
}
test('complete binary graph requires all calls, unique positions and leaf source ordinals', async () => {
 const f = await multiLeafFixture(); assert.equal(await validateModelDiagnosisReport(f.report, f.source), true)
 const first = f.report.calls[0], second = f.report.calls[1], root = f.report.calls[2]; assert.ok(first && second && root)
 for (const calls of [[root, first, second], [first, { ...second, position: 0 }, root], [{ ...first, core: second.core }, { ...second, core: first.core }, root], [first, second], [first, second, { ...root, children: [first.id] }], [first, second, { ...root, position: 3 }]]) assert.equal(await validateModelDiagnosisReport({ ...f.report, calls }, f.source), false)
 assert.equal(await validateModelDiagnosisReport({ ...f.report, review_revision: 51 }, f.source), false)
})
test('intent payload is bound to the exact selected call, source hashes, channel, range and text', async () => {
 assert.equal(await validateModelDiagnosisIntent(intent, pending, source), true)
 const payload = intent.exact_payload as Record<string, unknown>
 for (const changed of [{ protocol: 'wrong/v1' }, { call_id: run }, { kind: 'summary' }, { channel: 'user_review' }, { basis: { ...pending.basis, document_id: version } }, { basis: { ...pending.basis, text_sha256: 'c'.repeat(64) } }, { core: { start: 0, end: size - 1 } }, { text: 'forged body' }, { children: [{ id: call, result: {} }] }, { review: { structure_id: id, revision: 1 } }, { owner_id: 'other' }]) assert.equal(await validateModelDiagnosisIntent({ ...intent, exact_payload: { ...payload, ...changed } }, pending, source), false)
 assert.equal(await validateModelDiagnosisIntent({ ...intent, exact_payload: 'wrong' }, pending, source), false)
})
test('summary intent requires the selected ordered successful children and cannot add or swap a body', async () => {
 const f = await multiLeafFixture(), root = f.report.calls[2]; assert.ok(root)
 const ready = { ...f.report, status: 'awaiting_consent', coverage_complete: false, calls: f.report.calls.map(c => c.id === root.id ? { ...c, status: 'pending', summary: '' } : c) }
 const children = f.report.calls.slice(0, 2).map(c => ({ id: c.id, result: { protocol: modelDiagnosisProtocol, complete: true, summary: c.summary, findings: [] } }))
 const payload = { protocol: modelDiagnosisProtocol, call_id: root.id, kind: 'summary', channel: 'aggregate', basis: f.report.basis, core: null, children }
 const value = { ...intent, call_id: root.id, exact_payload: payload }
 assert.equal(await validateModelDiagnosisIntent(value, ready, f.source), true)
 for (const changed of [{ children: [...children].reverse() }, { children: children.slice(0, 1) }, { text: 'unapproved extra input' }, { children: children.map((c, i) => i ? { ...c, result: { ...c.result, summary: 'changed' } } : c) }]) assert.equal(await validateModelDiagnosisIntent({ ...value, exact_payload: { ...payload, ...changed } }, ready, f.source), false)
})
