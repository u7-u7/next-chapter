import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import { fixture } from '../../test-utils/vueFixture'
import type { CareerScopeGuard } from '../../views/career/scope'
import { approvedDocxMIME, approvedDocxMaxBytes, createApprovedExport, initialApprovedExportState } from './exportDocx'
const id = '00000000-0000-0000-0000-000000000001'
const blob = () => new Blob(['controlled synthetic document bytes'], { type: approvedDocxMIME })
function setup() {
 let valid = true, clears = 0; const calls: { id: string; signal: AbortSignal }[] = [], saved: string[] = [], state = initialApprovedExportState()
 const scope = { ensureCurrent: () => valid, assertCurrent: () => { if (!valid) throw Error('scope changed') } } as CareerScopeGuard
 const source = { fetch: async (_id: string, _signal: AbortSignal) => blob(), verifyVersion: async (_id: string, _signal: AbortSignal) => {} }
 const downloads = { save: (_blob: Blob, name: string, assertCurrent: () => void) => { assertCurrent(); saved.push(name) }, clear: () => { clears++ } }
 const control = createApprovedExport(state, scope, {
  fetch: (id, signal) => { calls.push({ id, signal }); return source.fetch(id, signal) },
  verifyVersion: (id, signal) => source.verifyVersion(id, signal),
 }, downloads)
 return { state, scope, source, control, downloads, calls, saved, invalidate: () => { valid = false }, clears: () => clears }
}
test('only an explicit click downloads a fixed-name approved artifact, never claims disk save success', async () => {
 const f = setup(); assert.equal(f.calls.length, 0); await f.control.download(id); assert.deepEqual(f.saved, [`career-approved-${id}.docx`]); assert.match(f.state.message, /交给浏览器/); assert.match(f.state.message, /自行确认/); assert.equal(f.state.busy, false)
})
test('duplicate clicks are suppressed and ID/scope clearing aborts pending bytes before download', async () => {
 const f = setup(); let finish!: (v: Blob) => void; f.source.fetch = () => new Promise(r => { finish = r })
 const pending = f.control.download(id); await f.control.download(id); assert.equal(f.calls.length, 1); f.control.clear(); assert.equal(f.calls[0]!.signal.aborted, true); finish(blob()); await pending; assert.equal(f.saved.length, 0); assert.equal(f.state.message, '')
})
test('scope change after response cannot save bytes; cleanup clears object URL owner', async () => {
 const f = setup(); f.source.fetch = async () => { f.invalidate(); return blob() }; await f.control.download(id); assert.equal(f.saved.length, 0); assert.ok(f.clears() > 0)
})
test('invalid IDs and non-DOCX/empty/oversized responses fail without a download', async () => {
 const f = setup(); await f.control.download('../private'); assert.equal(f.calls.length, 0)
 for (const value of [new Blob(['{"error":"private"}'], { type: 'application/json' }), new Blob([], { type: approvedDocxMIME }), new Blob([new Uint8Array(approvedDocxMaxBytes + 1)], { type: approvedDocxMIME })]) { f.source.fetch = async () => value; await f.control.download(id); assert.equal(f.saved.length, 0); assert.ok(f.state.error); assert.doesNotMatch(f.state.error, /private/) }
})
test('HTTP errors disclose safe fixed messages and permit manual read-only retry without automatic action', async () => {
 for (const status of [401, 403, 404, 409, 422, 500]) {
  const f = setup(); f.source.fetch = async () => { throw { status, message: 'private contents' } }; await f.control.download(id); assert.equal(f.calls.length, 1); assert.equal(f.saved.length, 0); assert.equal(f.state.busy, false); assert.doesNotMatch(f.state.error, /private contents/)
  f.source.fetch = async () => blob(); await f.control.download(id); assert.equal(f.calls.length, 2); assert.equal(f.saved.length, 1)
 }
})
test('DOCX API is a scoped authenticated binary GET with escaped ID and AbortSignal', async t => {
 const f = fixture(t), calls: any[] = [], signal = new AbortController().signal
 const api = f.evaluate(readFileSync(new URL('../../api/careerProposal.ts', import.meta.url), 'utf8'), { '@/utils/request': { get: async (...args: any[]) => { calls.push(args); return blob() } }, './career': { careerScoped: async (_s: unknown, fn: () => unknown) => fn(), careerRequestConfig: (_s: unknown, value: AbortSignal) => ({ signal: value, assertCurrentContext: true }) } })
 await api.downloadCareerApprovedDocx({}, 'a/b', signal); assert.equal(calls[0][0], '/api/v1/career/approved-versions/a%2Fb/export.docx'); assert.equal(calls[0][1].responseType, 'blob'); assert.equal(calls[0][1].signal, signal); assert.equal(calls[0][1].assertCurrentContext, true)
})
test('mounted button clears pending downloads on approved version changes and unmount', async t => {
 const f = fixture(t); let finish!: (v: Blob) => void, saves = 0, clears = 0, calls = 0
 const { vm, close } = f.component(new URL('./CareerApprovedExport.vue', import.meta.url), { '../../api/careerProposal': { downloadCareerApprovedDocx: () => { calls++; return new Promise(r => { finish = r }) } }, '../../views/career/documents': { documentDownloads: () => ({ save: () => { saves++ }, clear: () => { clears++ } }) }, './exportDocx': { createApprovedExport, initialApprovedExportState } }, { approvedId: id, scopeKey: 'one', scope: { ensureCurrent: () => true, assertCurrent() {} } })
 assert.equal(calls, 0); const pending = vm.control.download(id); vm.$.props.approvedId = '00000000-0000-0000-0000-000000000002'; finish(blob()); await pending; assert.equal(saves, 0); assert.ok(clears > 0); close(); assert.ok(clears >= 2)
})
test('export UI compiles, is explicit and labels the new PDF layout and never promises a complete resume', () => {
 const source = readFileSync(new URL('./CareerApprovedExport.vue', import.meta.url), 'utf8'), { descriptor, errors } = parse(source); assert.deepEqual(errors, []); assert.ok(compileScript(descriptor, { id: 'export' }).content); assert.deepEqual(compileTemplate({ source: descriptor.template!.content, filename: 'CareerApprovedExport.vue', id: 'export' }).errors, [])
 assert.match(source, /不是完整简历/); assert.match(source, /PDF 为 A4 新排版/); assert.match(source, /下载新排版 PDF/); assert.ok(source.includes("operation === 'rewrite' ? '下载用户批准文字稿 DOCX' : '下载已确认内容编排稿 DOCX'")); assert.match(source, /本机产生副本/); assert.doesNotMatch(source, /v-html|localStorage|sessionStorage|window.open/)
 const review = readFileSync(new URL('./CareerProposalReview.vue', import.meta.url), 'utf8'); assert.match(review, /v-if="state.approved"/); assert.match(review, /<CareerApprovedExport :approved-id="state.approved.id"/)
})

test('PDF controller accepts only PDF bytes, names the artifact, and invalidates delayed downloads', async () => {
 const f = setup(), state = initialApprovedExportState()
 let response = new Blob(['%PDF-synthetic'], { type: 'application/pdf' })
 const control = createApprovedExport(state, f.scope, { ...f.source, fetch: async () => response }, f.downloads, 'pdf')
 await control.download(id); assert.deepEqual(f.saved, [`career-approved-${id}.pdf`])
 response = blob(); await control.download(id); assert.equal(f.saved.length, 1); assert.ok(state.error)
 let finish!: (value: Blob) => void
 const late = createApprovedExport(state, f.scope, { ...f.source, fetch: () => new Promise(r => { finish = r }) }, f.downloads, 'pdf')
 const pending = late.download(id); late.clear(); finish(new Blob(['%PDF-synthetic'], { type: 'application/pdf' })); await pending; assert.equal(f.saved.length, 1)
})
test('PDF API keeps scoped binary GET and signal semantics', async t => {
 const f = fixture(t), calls: any[] = [], signal = new AbortController().signal
 const api = f.evaluate(readFileSync(new URL('../../api/careerProposal.ts', import.meta.url), 'utf8'), { '@/utils/request': { get: async (...args: any[]) => { calls.push(args); return new Blob(['%PDF'], { type: 'application/pdf' }) } }, './career': { careerScoped: async (_s: unknown, fn: () => unknown) => fn(), careerRequestConfig: (_s: unknown, value: AbortSignal) => ({ signal: value, assertCurrentContext: true }) } })
 await api.downloadCareerApprovedPdf({}, 'a/b', signal); assert.equal(calls[0][0], '/api/v1/career/approved-versions/a%2Fb/export.pdf'); assert.equal(calls[0][1].responseType, 'blob'); assert.equal(calls[0][1].signal, signal); assert.equal(calls[0][1].assertCurrentContext, true)
})

test('only current explicit access denials clear download objects and notify the source owner', async () => {
 for (const format of ['docx', 'pdf'] as const) for (const status of [401, 403, 404, 409, 422, 503]) {
  const f = setup(), denied: number[] = []
  const control = createApprovedExport(f.state, f.scope, { ...f.source, fetch: async () => { throw { status } } }, f.downloads, format, value => denied.push(value))
  await control.download(id)
  assert.deepEqual(denied, [401, 403, 404].includes(status) ? [status] : [])
  assert.equal(f.saved.length, 0); assert.equal(f.state.busy, false)
  assert.equal(f.clears(), denied.length)
 }
 const f = setup(), denied: number[] = []; let fail!: (cause: unknown) => void
 const control = createApprovedExport(f.state, f.scope, { ...f.source, fetch: () => new Promise((_resolve, reject) => { fail = reject }) }, f.downloads, 'pdf', status => denied.push(status))
 const pending = control.download(id); control.clear(); fail({ status: 404 }); await pending
 assert.deepEqual(denied, []); assert.equal(f.state.error, '')
})

test('a complete binary never reaches the browser download when the current approved version is denied', async () => {
 for (const format of ['docx', 'pdf'] as const) {
  const f = setup(), denied: number[] = []
  const data = format === 'docx' ? blob() : new Blob(['%PDF-synthetic'], { type: 'application/pdf' })
  let fetchSignal: AbortSignal | undefined, verified = 0
  const control = createApprovedExport(f.state, f.scope, {
   fetch: async (_id, signal) => { fetchSignal = signal; return data },
   verifyVersion: async (version, signal) => {
    verified++
    assert.equal(version, id); assert.equal(signal, fetchSignal)
    throw { status: 404 }
   },
  }, f.downloads, format, status => denied.push(status))
  await control.download(id)
  assert.equal(verified, 1); assert.equal(f.saved.length, 0); assert.deepEqual(denied, [404])
 }
})

test('clearing a pending metadata check aborts both steps and ignores the stale success', async () => {
 const f = setup()
 let finish!: () => void, signal: AbortSignal | undefined
 f.source.verifyVersion = (_id, request) => { signal = request; return new Promise(resolve => { finish = resolve }) }
 const pending = f.control.download(id)
 await Promise.resolve()
 assert.ok(signal)
 f.control.clear()
 assert.equal(signal.aborted, true)
 finish()
 await pending
 assert.equal(f.saved.length, 0)
 assert.equal(f.state.message, '')
})

test('the rewrite component rechecks the same operation and version after validating bytes', async t => {
 const ui = fixture(t)
 let receivedOperation: unknown, answerID = '00000000-0000-0000-0000-000000000002', saves = 0
 const { vm } = ui.component(new URL('./CareerApprovedExport.vue', import.meta.url), {
  '../../api/careerProposal': {
   downloadCareerApprovedDocx: async () => blob(),
   getCareerApprovedVersion: async (_scope: unknown, _id: string, _signal: AbortSignal, operation: unknown) => {
    receivedOperation = operation
    return { success: true, data: { id: answerID, operation: 'rewrite' } }
   },
  },
  '../../views/career/documents': { documentDownloads: () => ({ save: () => { saves++ }, clear() {} }) },
  './exportDocx': { createApprovedExport, initialApprovedExportState },
 }, { approvedId: id, scopeKey: 'one', scope: { ensureCurrent: () => true, assertCurrent() {} }, operation: 'rewrite' })
 await vm.control.download(id)
 assert.equal(receivedOperation, 'rewrite')
 assert.equal(saves, 0)
 assert.match(vm.state.error, /核对/)
 answerID = id
 await vm.control.download(id)
 assert.equal(saves, 1)
})

test('mounted PDF denial cancels both formats and emits source loss before delayed DOCX bytes can save', async t => {
 const f = fixture(t); let finish!: (value: Blob) => void, saves = 0; const denied: number[] = []
 const { vm } = f.component(new URL('./CareerApprovedExport.vue', import.meta.url), {
  '../../api/careerProposal': { downloadCareerApprovedDocx: () => new Promise(resolve => { finish = resolve }), downloadCareerApprovedPdf: async () => { throw { status: 404 } } },
  '../../views/career/documents': { documentDownloads: () => ({ save: () => { saves++ }, clear() {} }) }, './exportDocx': { createApprovedExport, initialApprovedExportState },
 }, { approvedId: id, scopeKey: 'one', scope: { ensureCurrent: () => true, assertCurrent() {} }, onSourceUnavailable: (status: number) => denied.push(status) })
 const pending = vm.control.download(id); await vm.pdfControl.download(id)
 assert.deepEqual(denied, [404])
 finish(blob()); await pending; assert.equal(saves, 0); assert.equal(vm.state.message, ''); assert.equal(vm.pdfState.busy, false)
})
