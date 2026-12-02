import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import axios from 'axios'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { CareerScopeChangedError, createCareerScopeGuard } from './scope'
import { evidenceSegments, extractionLocator, extractionPoll, extractionRequestError, extractionRetryable, extractionRunError, runMatchesSource, validateExtractionOutput } from './extraction'
import type { CareerDocumentDetail, CareerDocumentVersion, CareerExtractionCapabilities, CareerExtractionOutput, CareerExtractionRun } from '../../types/career'

const success = <T>(data: T) => ({ success: true, data })
const tokenFor = (user = 'source-user', tenant = 1) => `test.${Buffer.from(JSON.stringify({ user_id: user, tenant_id: tenant, type: 'access' })).toString('base64url')}.signature`
function deferred<T>() { let resolve!: (value: T) => void; let reject!: (value: unknown) => void; const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej }); return { promise, resolve, reject } }
const source: CareerDocumentVersion = { id: 'source-v1', document_id: 'resume-1', version_number: 1, title: '合成简历', company: '', location: '', source_kind: 'file', file_name: 'synthetic.pdf', media_type: 'application/pdf', byte_size: 128, sha256: 'a'.repeat(64), extraction_status: 'not_started', parser_id: null, extracted_text: null, error_code: null, created_at: '2026-10-29T00:00:00Z' }
const detail: CareerDocumentDetail = { document: { id: source.document_id, kind: 'resume', title: source.title, company: '', location: '', revision: 2, current_version_id: source.id, version_count: 2, created_at: source.created_at, updated_at: source.created_at }, versions: [source, { ...source, id: 'source-v2', version_number: 2, sha256: 'b'.repeat(64) }] }
const capabilities: CareerExtractionCapabilities = { configured: true, ready: true, parser_version: 'native-test-v1', timeout_seconds: 30, max_attempts: 5, max_active_runs: 2, reason: null }
const queued: CareerExtractionRun = { id: 'run-1', document_kind: 'resume', document_id: source.document_id, version_id: source.id, source_sha256: source.sha256, parser_version: capabilities.parser_version, status: 'queued', attempt: 1, parent_run_id: null, created_at: source.created_at, started_at: null, finished_at: null, deadline_at: '2026-10-29T00:05:00Z', timeout_seconds: 30, error: null, has_output: false, events: [{ state: 'queued', at: source.created_at, code: null }] }
const failed: CareerExtractionRun = { ...queued, status: 'failed', error: { code: 'parser_failure', retryable: true, safe_message: 'Do not render external text' } }
const succeeded: CareerExtractionRun = { ...queued, status: 'succeeded', has_output: true, finished_at: '2026-10-29T00:00:10Z' }
const output: CareerExtractionOutput = { markdown: '前😀证据后', source_blocks: [{ start: 1, end: 4, locator: { type: 'pdf', page: 2, mapping: 'exact', source_hash: source.sha256 } }], metadata: {} }
function setup(t: Parameters<typeof fixture>[0], overrides: Record<string, unknown> = {}, initialQuery: Record<string, string> = {}) {
  const values = new Map<string, string>([['weknora_user', JSON.stringify({ id: 'source-user', tenant_id: 1 })], ['weknora_tenant', JSON.stringify({ id: 1 })], ['weknora_token', tokenFor()]])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const f = fixture(t, storage)
  const auth = vue.reactive({ currentUserId: 'source-user', effectiveTenantId: 1, token: tokenFor() })
  const route = vue.reactive({ query: initialQuery })
  const composable = f.evaluate(readFileSync(new URL('./useCareerScope.ts', import.meta.url), 'utf8'), { vue, '@/stores/auth': { useAuthStore: () => auth }, './scope': { createCareerScopeGuard } })
  const api = {
    getCareerExtractionCapabilities: async () => success(capabilities),
    listCareerDocuments: async () => ({ ...success([detail.document]), total: 1 }), getCareerDocument: async () => success(detail),
    listCareerExtractions: async () => ({ ...success([]), total: 0 }), getCareerExtraction: async () => success(queued), getCareerExtractionOutput: async () => success(output),
    startCareerExtraction: async () => success(queued), retryCareerExtraction: async () => success({ ...queued, id: 'retry-2', attempt: 2, parent_run_id: queued.id }),
    cancelCareerExtraction: async () => success({ ...queued, status: 'cancelled', error: { code: 'cancelled', retryable: true, safe_message: '' } }), ...overrides,
  }
  const component = f.component(new URL('./CareerResumeAnalysis.vue', import.meta.url), { '@/api/career': api, './useCareerScope': composable, 'vue-router': { useRoute: () => route, onBeforeRouteUpdate: () => {} } })
  return { ...f, ...component, storage, auth, route }
}
async function select(vm: any) { await flush(); await vm.selectDocument(source.document_id) }
const history = (run: CareerExtractionRun) => async (_scope: unknown, _doc: string, vid: string) => ({ ...success(vid === source.id ? [run] : []), total: vid === source.id ? 1 : 0 })

test('Unicode rune offsets highlight complete supplementary characters without UTF-16 drift', () => {
  assert.equal(validateExtractionOutput(output, source.sha256), true)
  assert.deepEqual(evidenceSegments(Array.from(output.markdown), output.source_blocks[0]!), { before: '前', selected: '😀证据', after: '后' })
  assert.match(extractionLocator(output.source_blocks[0]!), /PDF 第 2 页/)
  assert.match(extractionLocator({ start: 0, end: 1, locator: { type: 'docx', block: 4, page: 99, partial: true } }), /DOCX 第 4 个正文块 · 部分对齐/)
  assert.doesNotMatch(extractionLocator({ start: 0, end: 1, locator: { type: 'docx', block: 4, page: 99 } }), /页/)
  assert.match(extractionLocator({ start: 0, end: 1, locator: { type: 'docx' } }), /未知/)
})
test('invalid or wrong-source ranges fail closed and empty locator lists remain legitimately unknown', () => {
  for (const block of [null, { ...output.source_blocks[0], start: -1 }, { ...output.source_blocks[0], end: 100 }, { ...output.source_blocks[0], start: 0.1 }, { ...output.source_blocks[0], locator: { type: 'pdf', source_hash: 'wrong' } }, { ...output.source_blocks[0], locator: { type: 'pdf', bbox: [2, 0, 1, 1] } }]) assert.equal(validateExtractionOutput({ ...output, source_blocks: [block] } as any, source.sha256), false)
  assert.equal(validateExtractionOutput({ ...output, source_blocks: [] }, source.sha256), true)
  assert.equal(validateExtractionOutput({ ...output, markdown: '字'.repeat(400000) }, source.sha256), false)
  assert.equal(runMatchesSource({ ...queued, source_sha256: 'wrong' }, source.document_id, source), false)
})
test('error allowlists never render supplied source text and retry policy respects immutable chains', () => {
  assert.equal(extractionRunError('private raw source').includes('private'), false)
  for (const code of ['__proto__', 'constructor', 'toString']) assert.equal(extractionRunError(code), extractionRunError())
  assert.match(extractionRunError('invalid_file'), /加密、损坏/)
  assert.equal(extractionRequestError({ message: 'private raw source' }).includes('private'), false)
  assert.match(extractionRequestError({ status: 409, error: { code: 1005, details: { reason: 'extraction_capacity_exceeded' } } }), /100 MiB/)
  assert.match(extractionRunError('needs_ocr'), /OCR/); assert.match(extractionRequestError({ status: 409 }), /5 次/)
  assert.equal(extractionRetryable(failed), true); assert.equal(extractionRetryable(succeeded), false)
  assert.equal(extractionRetryable({ ...failed, attempt: 5 }), false); assert.equal(extractionRetryable({ ...failed, error: null }), false)
})
test('poll helper replaces timers and stop prevents delayed work', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] }); const poll = extractionPoll(); let calls = 0
  poll.schedule(() => { calls += 10 }); poll.schedule(() => { calls++ }); t.mock.timers.tick(2000); assert.equal(calls, 1)
  poll.schedule(() => { calls++ }); poll.stop(); t.mock.timers.tick(5000); assert.equal(calls, 1)
})
test('unconfigured reader disables start and does not manufacture task or output data', async t => {
  let posts = 0
  const { vm } = setup(t, { getCareerExtractionCapabilities: async () => success({ ...capabilities, configured: false, ready: false, reason: 'not_configured' }), startCareerExtraction: async () => { posts++; return success(queued) } })
  await select(vm); assert.equal(vm.canStart, false); await vm.submitRun(); assert.equal(posts, 0); assert.equal(vm.currentRun, null); assert.equal(vm.output, null)
})
test('failed capabilities read remains failure until explicit successful retry', async t => {
  let fail = true
  const { vm } = setup(t, { getCareerExtractionCapabilities: async () => { if (fail) throw { status: 503 }; return success(capabilities) } })
  await select(vm); assert.equal(vm.capabilities, null); assert.match(vm.capabilitiesError, /不可用/)
  fail = false; await vm.loadCapabilities(); assert.equal(vm.capabilities.ready, true); assert.equal(vm.capabilitiesError, '')
})
test('failed history disables create rather than treating unknown tasks as an empty chain', async t => {
  const { vm } = setup(t, { listCareerExtractions: async () => { throw { status: 503 } } })
  await select(vm); assert.equal(vm.runsLoaded, false); assert.equal(vm.canStart, false); assert.ok(vm.runsError)
})
test('starting is single flight and a queued acknowledgement is never a completed parse', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionRun>>>(); let posts = 0
  const { vm } = setup(t, { startCareerExtraction: () => { posts++; return pending.promise } })
  await select(vm); assert.equal(vm.canStart, true); const starting = vm.submitRun(); await vm.submitRun(); assert.equal(posts, 1); assert.equal(vm.output, null)
  pending.resolve(success(queued)); await starting; assert.equal(vm.currentRun.status, 'queued'); assert.match(vm.feedback, /排队不等于完成/); assert.equal(vm.hasCurrentChain, true)
})
test('uncertain start keeps same idempotency key; changing source version creates a fresh intent', async t => {
  const keys: string[] = []
  const { vm } = setup(t, { startCareerExtraction: async (_scope: unknown, _id: string, _vid: string, key: string) => { keys.push(key); throw { status: 504 } } })
  await select(vm); await vm.submitRun(); await vm.submitRun(); assert.equal(keys[0], keys[1]); assert.match(vm.actionError, /尚未确认/)
  await vm.selectVersion('source-v2'); await vm.submitRun(); assert.notEqual(keys[1], keys[2])
})
test('a prior same-parser initial chain blocks fresh starts, including succeeded chains', async t => {
  let posts = 0
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded), startCareerExtraction: async () => { posts++; return success(queued) } })
  await select(vm); assert.equal(vm.canStart, false); await vm.submitRun(); assert.equal(posts, 0); assert.equal(vm.output.markdown, output.markdown); assert.equal(vm.canRetry, false)
})
test('retry creates a new attempt and rejects non-retryable, max-attempt or parser-version mismatch', async t => {
  let posts = 0; const next = { ...queued, id: 'retry-2', attempt: 2, parent_run_id: failed.id }
  const { vm } = setup(t, { listCareerExtractions: history(failed), getCareerExtraction: async (_scope: unknown, id: string) => success(id === next.id ? next : failed), retryCareerExtraction: async (_scope: unknown, id: string) => { assert.equal(id, failed.id); posts++; return success(next) } })
  await select(vm); assert.equal(vm.canRetry, true); await vm.submitRun(true); assert.equal(posts, 1); assert.equal(vm.currentRun.id, next.id); assert.equal(vm.currentRun.attempt, 2)
  vm.knownRuns = [failed]; vm.currentRun = failed; assert.equal(vm.canRetry, true)
  vm.currentRun = { ...failed, parser_version: 'old-parser' }; assert.equal(vm.canRetry, false)
  vm.currentRun = { ...failed, attempt: 5 }; assert.equal(vm.canRetry, false)
  vm.currentRun = { ...failed, error: { code: 'invalid_file', retryable: false, safe_message: '' } }; assert.equal(vm.canRetry, false)
})
test('retry only adopts a receipt for the same parser, parent run and next attempt', async t => {
  const keys: string[] = []
  const next = { ...queued, id: 'retry-2', attempt: 2, parent_run_id: failed.id }
  const replies = [{ ...next, parent_run_id: 'different-parent' }, { ...next, attempt: 3 }, { ...next, parser_version: 'other-reader' }, next]
  const { vm } = setup(t, {
    listCareerExtractions: history(failed),
    getCareerExtraction: async (_scope: unknown, id: string) => success(id === next.id ? next : failed),
    retryCareerExtraction: async (_scope: unknown, _id: string, key: string) => {
      keys.push(key); return success(replies.shift()!)
    },
  })
  await select(vm)
  for (let i = 0; i < 3; i++) {
    await vm.submitRun(true)
    assert.equal(vm.currentRun.id, failed.id)
    assert.match(vm.actionError, /尚未确认/)
    assert.equal(vm.knownRuns.some((run: CareerExtractionRun) => run.id === next.id), false)
  }
  await vm.submitRun(true)
  assert.equal(new Set(keys).size, 1)
  assert.equal(vm.currentRun.id, next.id)
})

test('an old status read cannot replace an observed terminal extraction or clear its output', async t => {
  let stale = false, outputReads = 0
  const { vm } = setup(t, {
    listCareerExtractions: history(succeeded),
    getCareerExtraction: async () => success(stale ? queued : succeeded),
    getCareerExtractionOutput: async () => { outputReads++; return success(output) },
  })
  await select(vm)
  stale = true
  await vm.refreshRun()
  assert.equal(vm.currentRun.status, 'succeeded')
  assert.equal(vm.runs[0].status, 'succeeded')
  assert.equal(vm.output.markdown, output.markdown)
  assert.equal(outputReads, 1)
})

test('a known successor disables retrying its historical parent without another dispatch', async t => {
  const child = { ...succeeded, id: 'successor', attempt: 2, parent_run_id: failed.id }
  let posts = 0
  const { vm } = setup(t, { listCareerExtractions: async () => ({ success: true, data: [child, failed], total: 2 }), getCareerExtraction: async (_scope: unknown, id: string) => success(id === child.id ? child : failed), retryCareerExtraction: async () => { posts++; return success(child) } })
  await select(vm); await vm.selectRun(failed)
  assert.equal(vm.currentRun.id, failed.id); assert.equal(vm.hasRetryChild, true); assert.equal(vm.canRetry, false)
  await vm.submitRun(true); assert.equal(posts, 0)
})
test('polling is single-flight, terminal states stop polling and failures require explicit refresh', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionRun>>>(); let calls = 0; let mode = 'pending'
  const { vm } = setup(t, { getCareerExtraction: async () => { calls++; if (mode === 'pending') return pending.promise; if (mode === 'failed') throw { status: 503 }; return success({ ...queued, status: 'cancelled' }) } })
  await select(vm); const selecting = vm.selectRun(queued); await flush(); await vm.refreshRun(); t.mock.timers.tick(10000); await flush(); assert.equal(calls, 1)
  pending.resolve(success(queued)); await selecting; mode = 'failed'; t.mock.timers.tick(2000); await flush(); assert.equal(calls, 2); assert.ok(vm.runError)
  t.mock.timers.tick(20000); await flush(); assert.equal(calls, 2)
  mode = 'terminal'; await vm.refreshRun(); assert.equal(calls, 3); assert.equal(vm.currentRun.status, 'cancelled'); t.mock.timers.tick(20000); await flush(); assert.equal(calls, 3)
})
test('terminal timestamp past or future never causes client-side timeout guessing', async t => {
  const { vm } = setup(t, { listCareerExtractions: history(queued) })
  await select(vm); assert.equal(vm.currentRun.status, 'queued'); t.mock.timers.tick(600000); await flush(); assert.equal(vm.currentRun.status, 'queued')
})
test('cancel requires confirmation and aborts older polling responses before they can publish success', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionRun>>>(); let reads = 0; let outputs = 0; let cancels = 0
  const running = { ...queued, status: 'running' as const }
  const { vm } = setup(t, { listCareerExtractions: history(running), getCareerExtraction: async () => ++reads === 1 ? success(running) : pending.promise, getCareerExtractionOutput: async () => { outputs++; return success(output) }, cancelCareerExtraction: async () => { cancels++; return success({ ...queued, status: 'cancelled', error: { code: 'cancelled', retryable: true, safe_message: '' } }) } })
  await select(vm); await vm.cancelRun(); assert.equal(cancels, 0)
  const reading = vm.refreshRun(); vm.askCancel(); await vm.cancelRun(); pending.resolve(success(succeeded)); await reading
  assert.equal(cancels, 1); assert.equal(vm.currentRun.status, 'cancelled'); assert.equal(vm.output, null); assert.equal(outputs, 0); assert.match(vm.feedback, /取消已由服务端确认/)
})
test('history pending before confirmed cancellation cannot restore a running list row or selection', async t => {
  const pending = deferred<{ success: boolean; data: CareerExtractionRun[]; total: number }>(); let histories = 0
  const running = { ...queued, status: 'running' as const }
  const { vm } = setup(t, { listCareerExtractions: async () => ++histories === 1 ? { ...success([running]), total: 1 } : pending.promise, getCareerExtraction: async () => success(running) })
  await select(vm); const reading = vm.loadHistory(); vm.askCancel(); await vm.cancelRun(); pending.resolve({ ...success([running]), total: 1 }); await reading
  assert.equal(vm.currentRun.status, 'cancelled'); assert.equal(vm.runs[0].status, 'cancelled'); assert.equal(vm.runsLoading, false)
})
test('older history snapshots do not regress a known terminal run after a successful poll', async t => {
  let state = queued
  const { vm } = setup(t, { listCareerExtractions: history(queued), getCareerExtraction: async () => success(state) })
  await select(vm); state = succeeded; await vm.refreshRun(); await vm.loadHistory()
  assert.equal(vm.currentRun.status, 'succeeded'); assert.equal(vm.runs[0].status, 'succeeded'); assert.equal(vm.output.markdown, output.markdown)
})
test('cancel409 refreshes actual terminal outcome without falsely announcing cancellation', async t => {
  let state = { ...queued, status: 'running' as CareerExtractionRun['status'] }
  const { vm } = setup(t, { listCareerExtractions: history(state), getCareerExtraction: async () => success(state), cancelCareerExtraction: async () => { state = succeeded; throw { status: 409 } } })
  await select(vm); vm.askCancel(); await vm.cancelRun(); assert.equal(vm.currentRun.status, 'succeeded'); assert.equal(vm.output.markdown, output.markdown); assert.equal(vm.feedback, ''); assert.match(vm.actionError, /冲突/)
})
test('source version changes discard pending output and clear private text immediately', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionOutput>>>()
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded), getCareerExtractionOutput: () => pending.promise })
  await flush(); const selecting = vm.selectDocument(source.document_id); await flush(); assert.equal(vm.outputLoading, true)
  await vm.selectVersion('source-v2'); pending.resolve(success(output)); await selecting
  assert.equal(vm.output, null); assert.equal(vm.currentRun, null); assert.equal(vm.versionId, 'source-v2'); assert.equal(vm.outputLoading, false)
})
test('source switch during create suppresses late task acknowledgement and does not resurrect prior selection', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionRun>>>()
  const { vm } = setup(t, { startCareerExtraction: () => pending.promise })
  await select(vm); const starting = vm.submitRun(); await vm.selectVersion('source-v2'); pending.resolve(success(queued)); await starting
  assert.equal(vm.currentRun, null); assert.equal(vm.feedback, ''); assert.equal(vm.versionId, 'source-v2'); assert.equal(vm.operation, null)
})
test('account change clears output, history and cancel dialog; no later private operation dispatches', async t => {
  let posts = 0
  const { vm, storage, window } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded), cancelCareerExtraction: async () => { posts++; return success(queued) } })
  await select(vm); assert.ok(vm.output); vm.confirmCancel = true; storage.setItem('weknora_token', tokenFor('other-user')); window.dispatchEvent(new Event('focus')); await vm.cancelRun()
  assert.equal(posts, 0); assert.equal(vm.scopeChanged, true); assert.equal(vm.output, null); assert.equal(vm.runs.length, 0); assert.equal(vm.knownRuns.length, 0); assert.equal(vm.confirmCancel, false)
})
test('late output after workspace switch never reaches display, even before storage event delivery', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionOutput>>>()
  const { vm, storage } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded), getCareerExtractionOutput: () => pending.promise })
  await flush(); const selecting = vm.selectDocument(source.document_id); await flush(); storage.setItem('weknora_selected_tenant_id', '2'); pending.resolve(success(output)); await selecting
  assert.equal(vm.scopeChanged, true); assert.equal(vm.output, null); assert.equal(vm.currentRun, null)
})
test('mismatched run source hash and invalid evidence output are never rendered as valid citations', async t => {
  let badHash = true
  const { vm } = setup(t, { listCareerExtractions: history(queued), getCareerExtraction: async () => success(badHash ? { ...succeeded, source_sha256: 'wrong' } : succeeded), getCareerExtractionOutput: async () => success({ ...output, source_blocks: [{ ...output.source_blocks[0], end: 9999 }] }) })
  await select(vm); assert.ok(vm.runError); assert.equal(vm.output, null)
  badHash = false; await vm.refreshRun(); assert.equal(vm.currentRun.status, 'succeeded'); assert.equal(vm.output, null); assert.match(vm.outputError, /证据范围/)
})
test('reloading after interrupted session finds persisted task and unknown location output honestly', async t => {
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded), getCareerExtractionOutput: async () => success({ ...output, source_blocks: [] }) }, { resume: source.document_id, version: source.id })
  await flush(); await flush(); assert.equal(vm.currentRun.id, queued.id); assert.equal(vm.output.source_blocks.length, 0)
})
test('query navigation to another version and then blank selection clears old output without mutation', async t => {
  const { vm, route } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded) }, { resume: source.document_id, version: source.id })
  await flush(); await flush(); assert.ok(vm.output)
  route.query = { resume: source.document_id, version: 'source-v2' }; await flush(); assert.equal(vm.output, null); assert.equal(vm.versionId, 'source-v2')
  route.query = {}; await flush(); assert.equal(vm.documentId, ''); assert.equal(vm.detail, null)
})
test('unmount aborts pending state and timers, prevents late result and extra poll requests', async t => {
  const pending = deferred<ReturnType<typeof success<CareerExtractionRun>>>(); let calls = 0
  const { vm, close } = setup(t, { getCareerExtraction: () => { calls++; return pending.promise } })
  await select(vm); const selecting = vm.selectRun(queued); close(); pending.resolve(success(succeeded)); await selecting; t.mock.timers.tick(10000); await flush()
  assert.equal(calls, 1); assert.equal(vm.output, null)
})
test('evidence selection uses raw textual spans, not server-provided quote or remote HTML', async t => {
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(succeeded) })
  await select(vm); vm.locateEvidence(0); assert.equal(vm.segments.selected, '😀证据'); assert.equal(vm.visibleEvidence[0].snippet, '😀证据')
  const template = readFileSync(new URL('./CareerResumeAnalysis.vue', import.meta.url), 'utf8')
  assert.doesNotMatch(template, /v-html|<img|<iframe|<a\s+[^>]*href=/)
  assert.match(template, /原文与模型诊断分别保存/)
  assert.match(template, /:to="kind === 'job' \? '\/career\/jobs' : '\/career\/resumes'"/)
})
test('all extraction adapters retain scope guard and exact idempotent contract paths and bodies', async t => {
  const { storage, evaluate } = setup(t); const scope = createCareerScopeGuard(storage, () => {}); const calls: any[] = []
  const api = evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': { get: async (url: string, config: any) => { calls.push({ method: 'GET', url, config }); return success(queued) }, post: async (url: string, body: any, config: any) => { calls.push({ method: 'POST', url, body, config }); return success(queued) } } })
  await api.getCareerExtractionCapabilities(scope); await api.startCareerExtraction(scope, 'a/b', 'v/1', 'intent-key'); await api.listCareerExtractions(scope, 'a/b', 'v/1', 20); await api.getCareerExtraction(scope, 'r/1'); await api.getCareerExtractionOutput(scope, 'r/1'); await api.cancelCareerExtraction(scope, 'r/1'); await api.retryCareerExtraction(scope, 'r/1', 'retry-key')
  assert.match(calls[1].url, /resumes\/a%2Fb\/versions\/v%2F1\/extractions$/); assert.equal(calls[1].body.idempotency_key, 'intent-key'); assert.match(calls[2].url, /limit=20&offset=20$/)
  assert.deepEqual(Object.keys(calls[5].body), []); assert.equal(calls[6].body.idempotency_key, 'retry-key')
  for (const call of calls) { assert.equal(typeof call.config.assertCurrentContext, 'function'); assert.equal(typeof call.config.transformRequest[0], 'function') }
  storage.setItem('weknora_selected_tenant_id', '2'); for (const call of calls) assert.throws(call.config.assertCurrentContext, CareerScopeChangedError)
})
test('late extraction HTTP response is fenced after account changes', async t => {
  const { storage, evaluate } = setup(t); const scope = createCareerScopeGuard(storage, () => {}); const pending = deferred<ReturnType<typeof success<CareerExtractionRun>>>()
  const api = evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': { post: () => pending.promise } })
  const starting = api.startCareerExtraction(scope, 'id', 'version', 'key'); storage.setItem('weknora_token', tokenFor('other-user')); pending.resolve(success(queued)); await assert.rejects(starting, CareerScopeChangedError)
})


test('status refresh network failure preserves an already bound output and unsaved structure review', async t => {
  let fail = false
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => { if (fail) throw { status: 503 }; return success(succeeded) } })
  await select(vm); vm.structureReview = { canLeave: () => false }; fail = true; await vm.refreshRun()
  assert.equal(vm.output.markdown, output.markdown); assert.equal(vm.currentRun.status, 'succeeded'); assert.ok(vm.runError)
})
test('confirmed access loss clears bound output even when an old review draft exists', async t => {
  let revoked = false
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => { if (revoked) throw { status: 403 }; return success(succeeded) } })
  await select(vm); vm.structureReview = { canLeave: () => false }; revoked = true; await vm.refreshRun(); assert.equal(vm.output, null); assert.ok(vm.documentsError)
})
test('declined structure navigation blocks source/version/output changes and inconsistent state replacement', async t => {
  let changed = false
  const { vm } = setup(t, { listCareerExtractions: history(succeeded), getCareerExtraction: async () => success(changed ? queued : succeeded) })
  await select(vm); vm.structureReview = { canLeave: () => false }; const target = { value: 'source-v2' }
  vm.changeVersion({ target }); assert.equal(target.value, source.id); await vm.selectVersion('source-v2'); await vm.selectDocument('another-source'); await vm.loadOutput()
  assert.equal(vm.versionId, source.id); assert.equal(vm.documentId, source.document_id); assert.equal(vm.output.markdown, output.markdown)
  changed = true; await vm.refreshRun(); assert.equal(vm.currentRun.status, 'succeeded'); assert.equal(vm.output.markdown, output.markdown)
})
test('new parser version permits a distinct initial chain while old parser attempts remain read-only history', async t => {
  const { vm } = setup(t, { getCareerExtractionCapabilities: async () => success({ ...capabilities, parser_version: 'native-test-v2' }), listCareerExtractions: history(failed), getCareerExtraction: async () => success(failed) })
  await select(vm); assert.equal(vm.canStart, true); assert.equal(vm.canRetry, false); assert.equal(vm.currentRun.parser_version, 'native-test-v1')
})

test('run binding requires explicit kind and actual file version; resume wrapper never admits job',()=>{
 const jobRun={...succeeded,document_kind:'job' as const};assert.equal(runMatchesSource(jobRun,source.document_id,source),false);assert.equal(runMatchesSource(jobRun,source.document_id,source,'job'),true);assert.equal(runMatchesSource(jobRun,source.document_id,{...source,source_kind:'manual'},'job'),false);assert.equal(runMatchesSource({...succeeded,document_kind:undefined as any},source.document_id,source),false)
})
test('file JD analysis selects job history and parser output, then manual version avoids extraction',async t=>{
 const file={...source,document_id:'job-1'},manual={...source,id:'manual-v',document_id:'job-1',source_kind:'manual' as const,extraction_status:'provided' as const,extracted_text:'手动 JD',file_name:'',media_type:'text/plain'}
 const mixed={document:{...detail.document,id:'job-1',kind:'job',current_version_id:file.id},versions:[file,manual]}
 const run={...succeeded,document_kind:'job' as const,document_id:'job-1'};let histories=0;const {vm}=setup(t,{getCareerDocument:async()=>success(mixed),listCareerJobExtractions:async()=>{histories++;return {...success([run]),total:1}},getCareerExtraction:async()=>success(run)}, {job:'job-1',kind:'job',version:file.id});for(let i=0;i<3;i++)await flush();assert.equal(vm.kind,'job');assert.equal(vm.output.markdown,output.markdown);assert.equal(vm.currentRun.document_kind,'job');const before=histories;await vm.selectVersion(manual.id);assert.equal(histories,before);assert.equal(vm.currentRun,null);assert.equal(vm.output,null);assert.equal(vm.canStart,false);assert.equal(vm.version.extracted_text,'手动 JD')
})
test('file JD analysis rejects a resume run returned from job history',async t=>{
 const jobDetail={document:{...detail.document,kind:'job'},versions:detail.versions};const {vm}=setup(t,{getCareerDocument:async()=>success(jobDetail),listCareerJobExtractions:async()=>({...success([succeeded]),total:1})},{job:source.document_id,kind:'job'});for(let i=0;i<3;i++)await flush();assert.ok(vm.runsError);assert.equal(vm.currentRun,null);assert.equal(vm.output,null)
})

test('cancel authorization denial clears private source and does not issue a recovery read',async t=>{
 const running={...queued,status:'running' as const};let reads=0,denied=false
 const {vm}=setup(t,{listCareerExtractions:history(running),getCareerExtraction:async()=>{reads++;if(denied)throw {status:503};return success(running)},cancelCareerExtraction:async()=>{denied=true;throw {status:403}}})
 await select(vm);assert.ok(vm.detail);assert.ok(vm.version);const before=reads;vm.askCancel();await vm.cancelRun();assert.equal(reads,before);assert.equal(vm.detail,null);assert.equal(vm.version,null);assert.equal(vm.currentRun,null);assert.equal(vm.output,null);assert.equal(vm.runs.length,0)
})

test('successful pinned extraction downloads full literal text using fixed filename once',async t=>{
 let requests=0,saves=0;const blob=new Blob(['synthetic DOCX']);const {vm}=setup(t,{listCareerExtractions:history(succeeded),getCareerExtraction:async()=>success(succeeded),downloadCareerExtractionText:async(_scope:unknown,id:string)=>{requests++;assert.equal(id,succeeded.id);return blob}})
 vm.textDownloads.save=(received:Blob,name:string,check:()=>void)=>{check();assert.equal(received,blob);assert.equal(name,'extracted-source-text.docx');saves++};await select(vm);assert.equal(vm.canDownloadText,true);await vm.downloadSourceText();assert.equal(requests,1);assert.equal(saves,1)
})
test('pending literal-text download aborts on source change and ignores late bytes',async t=>{
 const pending=deferred<Blob>();let signal:AbortSignal|undefined,saves=0,requests=0
 const {vm}=setup(t,{listCareerExtractions:history(succeeded),getCareerExtraction:async()=>success(succeeded),downloadCareerExtractionText:async(_scope:unknown,_id:string,s:AbortSignal)=>{signal=s;requests++;return pending.promise}});vm.textDownloads.save=()=>{saves++};await select(vm);const download=vm.downloadSourceText();await vm.downloadSourceText();assert.equal(requests,1);await vm.selectDocument('');assert.equal(signal?.aborted,true);pending.resolve(new Blob(['late']));await download;assert.equal(saves,0);assert.equal(vm.textDownloading,false)
})
for(const status of [401,403,404]) test(`literal-text download ${status} clears private source without cached fallback`,async t=>{
 let saves=0;const {vm}=setup(t,{listCareerExtractions:history(succeeded),getCareerExtraction:async()=>success(succeeded),downloadCareerExtractionText:async()=>{throw {status}}});vm.textDownloads.save=()=>{saves++};await select(vm);assert.ok(vm.output);await vm.downloadSourceText();assert.equal(vm.detail,null);assert.equal(vm.output,null);assert.equal(vm.currentRun,null);assert.equal(saves,0)
})
test('literal-text download rechecks scope after response and before object URL delivery',async t=>{
 const pending=deferred<Blob>();let saves=0;const {vm,storage}=setup(t,{listCareerExtractions:history(succeeded),getCareerExtraction:async()=>success(succeeded),downloadCareerExtractionText:()=>pending.promise});vm.textDownloads.save=()=>{saves++};await select(vm);const download=vm.downloadSourceText();storage.setItem('weknora_selected_tenant_id','2');pending.resolve(new Blob(['private']));await download;assert.equal(saves,0);assert.equal(vm.output,null)
})
test('queued and wrong-kind extraction cannot request literal-text export',async t=>{
 let requests=0;const {vm}=setup(t,{listCareerExtractions:history(queued),downloadCareerExtractionText:async()=>{requests++;return new Blob()}});await select(vm);await vm.downloadSourceText();vm.currentRun={...succeeded,document_kind:'job'};await vm.downloadSourceText();assert.equal(requests,0)
})
test('literal text binary API has exact no-query route and scope response fence',async t=>{
 const {evaluate,storage}=setup(t);const scope=createCareerScopeGuard(storage,()=>{});let url='',config:any;const pending=deferred<Blob>()
 const api=evaluate(readFileSync(new URL('../../api/career.ts',import.meta.url),'utf8'),{axios,'@/utils/request':{get:(path:string,cfg:unknown)=>{url=path;config=cfg;return pending.promise}}});const loading=api.downloadCareerExtractionText(scope,'a/b');assert.match(url,/\/extractions\/a%2Fb\/text\.docx$/);assert.equal(config.responseType,'blob');assert.equal(config.params,undefined);storage.setItem('weknora_selected_tenant_id','2');pending.resolve(new Blob(['private']));await assert.rejects(loading,CareerScopeChangedError)
})
test('file JD literal export uses its own successful pin, while format failure never saves cached output',async t=>{
 const jobDetail={document:{...detail.document,kind:'job'},versions:detail.versions},run={...succeeded,document_kind:'job' as const};let requests=0,saves=0
 const {vm}=setup(t,{getCareerDocument:async()=>success(jobDetail),listCareerJobExtractions:async()=>({...success([run]),total:1}),getCareerExtraction:async()=>success(run),downloadCareerExtractionText:async(_scope:unknown,id:string)=>{requests++;assert.equal(id,run.id);throw {status:422}}},{job:source.document_id,kind:'job'});vm.textDownloads.save=()=>{saves++};for(let i=0;i<3;i++)await flush();assert.equal(vm.canDownloadText,true);assert.ok(vm.output);await vm.downloadSourceText();assert.equal(requests,1);assert.equal(saves,0);assert.match(vm.textDownloadError,/不提供缓存/);assert.ok(vm.output)
})
