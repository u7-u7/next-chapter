import assert from 'node:assert/strict'
import test from 'node:test'
import type { CareerResumeDiagnosis } from '../../types/career'
import { fixture, flush } from '../../test-utils/vueFixture'
import { createCareerScopeGuard } from './scope'
import { textDigest } from './structure'
import { diagnosisSelectionKey, validateResumeDiagnosis } from './resumeDiagnosis'

const text = '合成😀é\r\nTODO'
const source = { kind: 'resume' as const, documentId: '11111111-1111-4111-8111-111111111111', versionId: '22222222-2222-4222-8222-222222222222', extractionRunId: '33333333-3333-4333-8333-333333333333', sourceSha256: 'a'.repeat(64), textSha256: await textDigest(text), sourceText: text }
const report: CareerResumeDiagnosis = {
  protocol_version: 'career-resume-diagnosis/v1', ruleset_version: 'resume-evidence-checks-v1', mode: 'local_rules',
  basis: { document_id: source.documentId, version_id: source.versionId, document_kind: 'resume', source_sha256: source.sourceSha256, text_sha256: source.textSha256, source_provenance: 'extracted_resume', extraction_run_id: source.extractionRunId, parser_version: 'career-private-docreader/v2', schema_version: 'career-structure-v1', ruleset_version: 'literal-sections-v1' },
  review: null, text_runes: Array.from(text).length, scanned_runes: Array.from(text).length, finding_count: 1, truncated: false, proposed_count: 0, confirmed_count: 0, rejected_count: 0,
  sections: [{ kind: 'education', state: 'not_identified' }, { kind: 'experience_or_project', state: 'not_identified' }, { kind: 'skill', state: 'not_identified' }],
  findings: [{ id: 'b'.repeat(64), code: 'placeholder_marker', category: 'clarity', message: '合成占位标记复核', claim_id: null, evidence: [{ start: Array.from(text).length - 4, end: Array.from(text).length, quote: 'TODO', quote_sha256: await textDigest('TODO'), coverage: 'partial', locators: [{ type: 'pdf', page: 1, partial: true, source_hash: source.sourceSha256 }] }] }],
}
const success = (data = report) => ({ success: true, data })

test('diagnosis validates exact source/runes/quotes, coverage and declared scan limits', async () => {
  assert.equal(await validateResumeDiagnosis(report, source, null), true)
  for (const corrupt of [
    { ...report, scanned_runes: report.text_runes - 1 }, { ...report, finding_count: 0 }, { ...report, review: { structure_id: source.documentId, revision: 1 } },
    { ...report, basis: { ...report.basis, extraction_run_id: source.versionId } },
    { ...report, findings: report.findings.map(f => ({ ...f, evidence: f.evidence.map(e => ({ ...e, quote: 'wrong' })) })) },
    { ...report, findings: report.findings.map(f => ({ ...f, evidence: f.evidence.map(e => ({ ...e, coverage: 'full' as const })) })) },
    { ...report, findings: report.findings.map(f => ({ ...f, evidence: f.evidence.map(e => ({ ...e, locators: [{ type: 'pdf', page: -1, source_hash: source.sourceSha256 }] })) })) },
  ]) assert.equal(await validateResumeDiagnosis(corrupt, source, null), false)
  assert.notEqual(diagnosisSelectionKey(source, null), diagnosisSelectionKey({ ...source, extractionRunId: source.versionId }, null))
})

function setup(t: Parameters<typeof fixture>[0], request: () => Promise<ReturnType<typeof success>>) {
  const values = new Map([['weknora_user', JSON.stringify({ id: 'diagnosis-user', tenant_id: 1 })], ['weknora_tenant', '{"id":1}'], ['weknora_token', `test.${Buffer.from(JSON.stringify({ user_id: 'diagnosis-user', tenant_id: 1, type: 'access' })).toString('base64url')}.signature`]])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const scope = createCareerScopeGuard(storage, () => {})
  t.after(scope.dispose)
  const f = fixture(t, storage)
  const unavailable: number[] = []
  const props = { scope, source: { ...source }, structure: null, locked: false, 'onSource-unavailable': (status: number) => { unavailable.push(status) } }
  const mounted = f.component(new URL('./CareerResumeDiagnosis.vue', import.meta.url), { '@/api/career': { diagnoseCareerResume: request } }, props)
  return { ...mounted, scope, props, unavailable }
}

test('diagnosis request is single-flight, failures clear results and do not invent empty success', async t => {
  let release: ((value: ReturnType<typeof success>) => void) | undefined, calls = 0
  const f = setup(t, () => { calls++; return new Promise(resolve => { release = resolve }) })
  const pending = f.vm.check(); await f.vm.check(); assert.equal(calls, 1); assert.equal(f.vm.report, null)
  assert.ok(release); release(success()); await pending; assert.equal(f.vm.report.finding_count, 1)
  const failure = f.vm.check(); assert.equal(f.vm.report, null)
  assert.ok(release); release(success({ ...report, scanned_runes: 0 })); await failure
  assert.equal(f.vm.report, null); assert.ok(f.vm.error)
})

test('source navigation, account invalidation and unmount fence late private results', async t => {
  for (const kind of ['source', 'account', 'unmount']) await t.test(kind, async child => {
    let release: ((value: ReturnType<typeof success>) => void) | undefined
    const f = setup(child, () => new Promise(resolve => { release = resolve }))
    const pending = f.vm.check()
    if (kind === 'source') { f.vm.$.props.source = { ...source, versionId: source.documentId }; await flush() }
    else if (kind === 'account') f.scope.invalidate()
    else f.close()
    assert.ok(release); release(success()); await pending; assert.equal(f.vm.report, null)
  })
})

test('unavailable private source signals ancestor cache erasure rather than empty success', async t => {
  const f = setup(t, async () => { throw { status: 404 } })
  await f.vm.check()
  assert.equal(f.vm.report, null); assert.deepEqual(f.unavailable, [404])
})
