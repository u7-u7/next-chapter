import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import axios from 'axios'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture'
import { CareerScopeChangedError, createCareerScopeGuard } from './scope'
import { careerFileLimit, documentDownloads, documentError, documentIntent, emptyDocumentDraft, resumeUploadBody, validateDocumentDraft } from './documents'
import type { CareerDocument, CareerDocumentDetail, CareerDocumentKind, CareerDocumentVersion } from '../../types/career'

const success = <T>(data: T) => ({ success: true, data })
const tokenFor = (user = 'source-user', tenant = 1) => `test.${Buffer.from(JSON.stringify({ user_id: user, tenant_id: tenant, type: 'access' })).toString('base64url')}.signature`
function deferred<T>() { let resolve!: (value: T) => void; let reject!: (value: unknown) => void; const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej }); return { promise, resolve, reject } }
const doc: CareerDocument = { id: 'document-id', kind: 'job', title: '合成岗位', company: '合成公司', location: '测试地点', revision: 2, current_version_id: 'version-2', version_count: 2, created_at: '2026-10-29T00:00:00Z', updated_at: '2026-10-29T00:00:00Z' }
const version: CareerDocumentVersion = { id: 'version-2', document_id: doc.id, version_number: 2, title: doc.title, company: doc.company, location: doc.location, source_kind: 'manual', file_name: '', media_type: 'text/plain', byte_size: 12, sha256: 'a'.repeat(64), extraction_status: 'provided', parser_id: null, extracted_text: '合成原文，不是真实个人数据。', error_code: null, created_at: doc.created_at }
const detail: CareerDocumentDetail = { document: doc, versions: [version, { ...version, id: 'version-1', version_number: 1, title: '历史标题', extracted_text: '历史原文' }] }
const resume: CareerDocumentDetail = { document: { ...doc, kind: 'resume' }, versions: [{ ...version, source_kind: 'file', file_name: 'synthetic.pdf', media_type: 'application/pdf', extraction_status: 'not_started', extracted_text: null }] }
const mutation = (value = detail, replayed = false) => success({ document: value.document, version: value.versions[0]!, replayed })
function setup(t: Parameters<typeof fixture>[0], kind: CareerDocumentKind = 'job', overrides: Record<string, unknown> = {}) {
  const values = new Map<string, string>([['weknora_user', JSON.stringify({ id: 'source-user', tenant_id: 1 })], ['weknora_tenant', JSON.stringify({ id: 1 })], ['weknora_token', tokenFor()]])
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  const f = fixture(t, storage); Object.assign(f.window, { confirm: () => true })
  const auth = vue.reactive({ currentUserId: 'source-user', effectiveTenantId: 1, token: tokenFor() })
  const composable = f.evaluate(readFileSync(new URL('./useCareerScope.ts', import.meta.url), 'utf8'), { vue, '@/stores/auth': { useAuthStore: () => auth }, './scope': { createCareerScopeGuard } })
  let leave: (() => boolean) | undefined
  const api = {
    listCareerDocuments: async () => ({ ...success([]), total: 0 }), getCareerDocument: async () => success(kind === 'job' ? detail : resume),
    createCareerJob: async () => mutation(), updateCareerJob: async () => mutation(), uploadCareerResume: async () => mutation(resume),
    deleteCareerDocument: async () => ({ success: true }), downloadCareerResume: async () => new Blob(['synthetic']), ...overrides,
  }
  const component = f.component(new URL('./CareerDocuments.vue', import.meta.url), {
    '@/api/career': api, './useCareerScope': composable,
    'vue-router': { useRoute: () => ({ meta: { careerId: kind === 'job' ? 'jobs' : 'resumes' } }), onBeforeRouteLeave: (callback: () => boolean) => { leave = callback } },
  })
  return { ...f, ...component, storage, auth, leave: () => leave?.() }
}
function fillJob(vm: any) { vm.openEditor(); Object.assign(vm.draft, { title: '合成岗位', company: '', location: '', text: '纯测试岗位描述' }) }
function choosePDF(vm: any) { vm.chooseFile({ target: { files: [new File(['%PDF-1.4 synthetic'], 'synthetic.pdf', { type: 'application/pdf' })] } }) }

test('document client validates Unicode lengths, inputs and file limits without claiming parsing', () => {
  const draft = { ...emptyDocumentDraft(), title: '𠮷'.repeat(120), text: '有效原文' }
  assert.equal(validateDocumentDraft('job', draft, null), null)
  assert.match(validateDocumentDraft('job', { ...draft, title: '𠮷'.repeat(121) }, null)!, /120/)
  assert.match(validateDocumentDraft('job', { ...draft, text: ' ' }, null)!, /真实/)
  assert.match(validateDocumentDraft('job', { ...draft, text: '字'.repeat(20001) }, null)!, /20000/)
  assert.match(validateDocumentDraft('job', { ...draft, company: '\0' }, null)!, /控制/)
  assert.match(validateDocumentDraft('resume', draft, null)!, /选择/)
  for (const file of [{ name: 'a.exe', size: 10 }, { name: 'a.pdf', size: 0 }, { name: 'a.pdf', size: careerFileLimit + 1 }, { name: '../a.pdf', size: 10 }]) assert.ok(validateDocumentDraft('resume', draft, file))
  assert.equal(validateDocumentDraft('resume', draft, { name: 'source.DOCX', size: careerFileLimit }), null)
})
test('idempotency intent preserves uncertain retries but changes on new content, revision or reset', () => {
  let count = 0; const intent = documentIntent(() => `key-${++count}`)
  assert.equal(intent.forInput('payload1/rev2'), 'key-1'); assert.equal(intent.forInput('payload1/rev2'), 'key-1')
  assert.equal(intent.forInput('payload2/rev2'), 'key-2'); assert.equal(intent.forInput('payload2/rev3'), 'key-3')
  intent.reset(); assert.equal(intent.forInput('payload2/rev3'), 'key-4')
})
test('source body sends allowed fields only, binary file and explicit CAS revision', () => {
  const file = new File(['synthetic'], 'source.pdf'); const body = resumeUploadBody(' title ', file, 'uuid', 7)
  assert.deepEqual(Array.from(body.keys()), ['title', 'file', 'idempotency_key', 'expected_revision'])
  assert.equal(body.get('title'), 'title'); assert.equal(body.get('file'), file); assert.equal(body.get('expected_revision'), '7')
  assert.equal(resumeUploadBody('title', file, 'uuid').has('expected_revision'), false)
})
test('error messages do not echo document text and distinguish deletion conflict and size', () => {
  assert.equal(documentError({ message: 'private raw resume' }).includes('private'), false)
  assert.match(documentError({ status: 409 }), /草稿仍保留/); assert.match(documentError({ status: 409 }, 'delete'), /删除尚未完成/)
  assert.match(documentError({ status: 413 }), /10 MiB/); assert.match(documentError({ status: 404 }), /不会重新创建/)
  assert.match(documentError({ status: 503 }, 'read'), /不是空列表/)
  assert.match(documentError({ status: 409, error: { code: 1005, details: { reason: 'source_capacity_exceeded' } } }), /200 MiB/)
  assert.equal(documentError({ status: 409, error: { details: { reason: 'secret source text' } } }).includes('secret'), false)
})
test('failed list read is not empty success; actual empty data is restored only after successful retry', async t => {
  let fail = true
  const { vm } = setup(t, 'job', { listCareerDocuments: async () => { if (fail) throw { status: 503 }; return { ...success([]), total: 0 } } })
  await flush(); assert.match(vm.listError, /不是空列表/); assert.equal(vm.total, 0)
  fail = false; await vm.loadList(); assert.equal(vm.listError, ''); assert.equal(vm.items.length, 0)
})
test('JD save blocks double submit and navigation, and acknowledges only real API success', async t => {
  const pending = deferred<ReturnType<typeof mutation>>(); const calls: any[] = []
  const { vm, leave } = setup(t, 'job', { createCareerJob: (_scope: unknown, body: unknown) => { calls.push(body); return pending.promise } })
  await flush(); fillJob(vm); const saving = vm.saveDocument(); await vm.saveDocument()
  assert.equal(calls.length, 1); assert.equal(calls[0].text, '纯测试岗位描述'); assert.equal('tenant_id' in calls[0], false)
  assert.equal(vm.feedback, ''); assert.equal(leave(), false)
  pending.resolve(mutation()); await saving
  assert.match(vm.feedback, /规则候选/); assert.equal(vm.editorOpen, false); assert.equal(vm.detail.document.id, doc.id)
})
test('uncertain JD save retains draft and idempotency key, actual edits get a fresh key', async t => {
  const calls: any[] = []
  const { vm } = setup(t, 'job', { createCareerJob: async (_scope: unknown, body: unknown) => { calls.push(body); throw { status: 504 } } })
  await flush(); fillJob(vm); await vm.saveDocument(); await vm.saveDocument()
  assert.equal(calls[0].idempotency_key, calls[1].idempotency_key); assert.equal(vm.draft.text, '纯测试岗位描述'); assert.match(vm.saveError, /尚未确认/)
  vm.draft.text = '修改过的原文'; await vm.saveDocument(); assert.notEqual(calls[2].idempotency_key, calls[1].idempotency_key)
})
test('resume upload uses multipart and stable retry key, with no fabricated extraction result', async t => {
  const calls: FormData[] = []; let fail = true
  const { vm } = setup(t, 'resume', { uploadCareerResume: async (_scope: unknown, body: FormData) => { calls.push(body); if (fail) throw { status: 504 }; return mutation(resume, true) } })
  await flush(); vm.openEditor(); choosePDF(vm); await vm.saveDocument(); fail = false; await vm.saveDocument()
  assert.equal(calls.length, 2); assert.equal(calls[0]!.get('idempotency_key'), calls[1]!.get('idempotency_key'))
  assert.equal(calls[0]!.get('title'), 'synthetic'); assert.equal(calls[0]!.has('expected_revision'), false)
  assert.match(vm.feedback, /没有重复创建/); assert.equal(vm.detail.versions[0].extracted_text, null)
})
test('editing uses current version rather than selected historical text; conflict preserves draft and CAS', async t => {
  const calls: any[] = []
  const { vm } = setup(t, 'job', { updateCareerJob: async (_scope: unknown, id: string, body: unknown) => { calls.push({ id, body }); throw { status: 409 } } })
  await flush(); await vm.loadDetail(doc.id); vm.selectedVersionId = 'version-1'; vm.openEditor(vm.detail)
  assert.equal(vm.draft.text, version.extracted_text); vm.draft.text = '新增版本原文'; await vm.saveDocument()
  assert.equal(calls[0].body.expected_revision, 2); assert.equal(vm.detail.versions[1].extracted_text, '历史原文')
  assert.match(vm.saveError, /草稿仍保留/); assert.equal(vm.draft.text, '新增版本原文')
  await vm.loadDetail(); assert.equal(vm.draft.text, '新增版本原文'); assert.equal(vm.editingDocument.revision, 2)
})
test('new resume version includes document CAS and never sends mutable source version ID', async t => {
  let captured: any
  const { vm } = setup(t, 'resume', { uploadCareerResume: async (_scope: unknown, body: FormData, id: string) => { captured = { body, id }; return mutation(resume) } })
  await flush(); await vm.loadDetail(doc.id); vm.openEditor(vm.detail); choosePDF(vm); await vm.saveDocument()
  assert.equal(captured.id, doc.id); assert.equal(captured.body.get('expected_revision'), '2'); assert.equal(captured.body.has('version_id'), false)
})
test('invalid forms, cancel and rejected dirty navigation never submit', async t => {
  let writes = 0
  const { vm, window, leave } = setup(t, 'job', { createCareerJob: async () => { writes++; return mutation() } })
  await flush(); vm.openEditor(); await vm.saveDocument(); assert.equal(writes, 0)
  fillJob(vm); Object.assign(window, { confirm: () => false }); vm.cancelEditor(); assert.equal(vm.editorOpen, true); assert.equal(leave(), false)
  await vm.selectDocument(doc); assert.equal(vm.selectedId, '')
  Object.assign(window, { confirm: () => true }); vm.cancelEditor(); assert.equal(vm.editorOpen, false); assert.equal(writes, 0)
})
test('newer selection suppresses late source detail and close clears source state', async t => {
  const first = deferred<ReturnType<typeof success<CareerDocumentDetail>>>()
  const { vm } = setup(t, 'job', { getCareerDocument: async (_scope: unknown, _kind: unknown, id: string) => id === 'old' ? first.promise : success({ ...detail, document: { ...doc, id } }) })
  await flush(); const pending = vm.loadDetail('old'); await vm.loadDetail('new'); first.resolve(success(detail)); await pending
  assert.equal(vm.detail.document.id, 'new'); vm.closeDetail(); assert.equal(vm.detail, null); assert.equal(vm.selectedId, '')
})
test('delete cancellation never writes; confirmed deletion is single flight and clears selected versions', async t => {
  const pending = deferred<any>(); let writes = 0
  const { vm } = setup(t, 'job', { deleteCareerDocument: () => { throw Error('legacy delete must not bypass preview') } }); vm.deletionImpact={request:(target:any)=>{assert.equal(target.kind,'job');assert.equal(target.id,doc.id);assert.equal(target.expected_revision,doc.revision);assert.equal(target.operation,'delete');writes++;return pending.promise}}
  await flush(); await vm.loadDetail(doc.id); vm.askDelete(doc); vm.cancelDelete(); assert.equal(writes, 0)
  vm.askDelete(doc); const deleting = vm.removeDocument(); await vm.removeDocument(); assert.equal(writes, 1)
  pending.resolve({deleted:true,database_state:'db_absence_verified',external_delivery_state:'not_recalled'}); await deleting
  assert.equal(vm.pendingDelete, null); assert.equal(vm.detail, null); assert.match(vm.feedback, /活动存储中删除/)
})
test('delete conflict keeps data and confirmation without claiming deletion', async t => {
  const { vm } = setup(t, 'job', { deleteCareerDocument: async () => { throw Error('legacy route must not run') } });vm.deletionImpact={request:async()=>{throw {status:409}}}
  await flush(); await vm.loadDetail(doc.id); vm.askDelete(doc); await vm.removeDocument()
  assert.equal(vm.pendingDelete.id, doc.id); assert.match(vm.deleteError, /删除尚未完成/); assert.equal(vm.detail.document.id, doc.id); assert.equal(vm.feedback, '')
})
test('workspace drift clears originals, selected files, drafts and confirmation before any later write', async t => {
  let writes = 0
  const { vm, storage, window } = setup(t, 'resume', { uploadCareerResume: async () => { writes++; return mutation(resume) } })
  await flush(); await vm.loadDetail(doc.id); vm.openEditor(vm.detail); choosePDF(vm); vm.askDelete(doc)
  storage.setItem('weknora_selected_tenant_id', '2'); window.dispatchEvent(new Event('focus')); await vm.saveDocument()
  assert.equal(writes, 0); assert.equal(vm.scopeChanged, true); assert.equal(vm.detail, null); assert.equal(vm.chosenFile, null); assert.equal(vm.pendingDelete, null); assert.equal(vm.draft.title, '')
})
test('pending prior-account write cannot reveal versions or success after account transition', async t => {
  const pending = deferred<ReturnType<typeof mutation>>()
  const { vm, storage } = setup(t, 'job', { createCareerJob: () => pending.promise })
  await flush(); fillJob(vm); const saving = vm.saveDocument(); storage.setItem('weknora_token', tokenFor('other-user')); pending.resolve(mutation()); await saving
  assert.equal(vm.scopeChanged, true); assert.equal(vm.detail, null); assert.equal(vm.feedback, ''); assert.equal(vm.saving, false)
})
test('pending source read after logout is discarded rather than displayed', async t => {
  const pending = deferred<ReturnType<typeof success<CareerDocumentDetail>>>()
  const { vm, storage } = setup(t, 'job', { getCareerDocument: () => pending.promise })
  await flush(); const reading = vm.loadDetail(doc.id); storage.removeItem('weknora_token'); pending.resolve(success(detail)); await reading
  assert.equal(vm.scopeChanged, true); assert.equal(vm.detail, null); assert.equal(vm.selectedVersion, null)
})
test('unmount suppresses pending write success and additional reads', async t => {
  const pending = deferred<ReturnType<typeof mutation>>(); let lists = 0
  const { vm, close } = setup(t, 'job', { createCareerJob: () => pending.promise, listCareerDocuments: async () => { lists++; return { ...success([]), total: 0 } } })
  await flush(); fillJob(vm); const saving = vm.saveDocument(); close(); pending.resolve(mutation()); await saving
  assert.equal(lists, 1); assert.equal(vm.feedback, '')
})
test('pending download cannot produce local URL after a workspace change', async t => {
  const pending = deferred<Blob>(); let saves = 0
  const { vm, storage } = setup(t, 'resume', { downloadCareerResume: () => pending.promise }); vm.downloads.save = () => { saves++ }
  await flush(); await vm.loadDetail(doc.id); const downloading = vm.downloadVersion(resume.versions[0]); storage.setItem('weknora_selected_tenant_id', '2'); pending.resolve(new Blob(['synthetic'])); await downloading
  assert.equal(saves, 0); assert.equal(vm.scopeChanged, true)
})
test('new source selection cancels old download and prevents late automatic file delivery', async t => {
  const pending = deferred<Blob>(); let saves = 0
  const { vm } = setup(t, 'resume', { downloadCareerResume: () => pending.promise }); vm.downloads.save = () => { saves++ }
  await flush(); await vm.loadDetail(doc.id); const downloading = vm.downloadVersion(resume.versions[0]); await vm.loadDetail('different'); pending.resolve(new Blob(['synthetic'])); await downloading
  assert.equal(saves, 0); assert.equal(vm.downloading, '')
})
test('switching historical version suppresses a late download for the previously selected version', async t => {
  const pending = deferred<Blob>(); let saves = 0
  const { vm } = setup(t, 'resume', { downloadCareerResume: () => pending.promise }); vm.downloads.save = () => { saves++ }
  await flush(); await vm.loadDetail(doc.id); const downloading = vm.downloadVersion(resume.versions[0]); vm.selectedVersionId = 'version-1'; pending.resolve(new Blob(['synthetic'])); await downloading
  assert.equal(saves, 0); assert.equal(vm.downloading, '')
})
test('binary adapters preserve scope hooks, final header fence, multipart encoding and protected routes', async t => {
  const { storage, evaluate } = setup(t); const scope = createCareerScopeGuard(storage, () => {}); const configs: any[] = []
  const api = evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': {
    post: async (_url: string, body: unknown, config: unknown) => { configs.push({ body, config }); return mutation(resume) },
    get: async (url: string, config: unknown) => { configs.push({ url, config }); return new Blob(['source']) },
  } })
  const body = resumeUploadBody('name', new File(['data'], 'source.pdf'), 'uuid'); await api.uploadCareerResume(scope, body)
  assert.equal(configs[0].config.headers['Content-Type'], undefined)
  const headers = new axios.AxiosHeaders({ Authorization: `Bearer ${tokenFor()}` }); let transformed: unknown = body
  for (const transform of configs[0].config.transformRequest) transformed = transform.call({}, transformed, headers)
  assert.equal(transformed, body)
  await api.downloadCareerResume(scope, 'a/b', 'v/1'); assert.match(configs[1].url, /a%2Fb\/versions\/v%2F1\/download/); assert.equal(configs[1].config.responseType, 'blob')
  storage.setItem('weknora_selected_tenant_id', '2')
  assert.throws(configs[0].config.assertCurrentContext, CareerScopeChangedError); assert.throws(configs[1].config.assertCurrentContext, CareerScopeChangedError)
})
test('binary adapter suppresses a source response after scope drift', async t => {
  const { storage, evaluate } = setup(t); const scope = createCareerScopeGuard(storage, () => {}); const pending = deferred<Blob>()
  const api = evaluate(readFileSync(new URL('../../api/career.ts', import.meta.url), 'utf8'), { axios, '@/utils/request': { get: () => pending.promise } })
  const downloading = api.downloadCareerResume(scope, 'id', 'version'); storage.setItem('weknora_selected_tenant_id', '2'); pending.resolve(new Blob(['private']))
  await assert.rejects(downloading, CareerScopeChangedError)
})
test('download URLs are revoked on scope clearing and on drift between URL allocation and click', t => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document'); let clicks = 0; const revoked: string[] = []; let sequence = 0
  const anchor = { href: '', download: '', rel: '', click: () => { clicks++ }, remove: () => {} }
  Object.defineProperty(globalThis, 'document', { configurable: true, value: { createElement: () => anchor, body: { appendChild() {} } } })
  t.after(() => { if (original) Object.defineProperty(globalThis, 'document', original); else Reflect.deleteProperty(globalThis, 'document') })
  t.mock.method(URL, 'createObjectURL', () => `blob:test-${++sequence}`); t.mock.method(URL, 'revokeObjectURL', (url: string) => { revoked.push(String(url)) })
  const downloads = documentDownloads(); downloads.save(new Blob(['x']), '../name.pdf', () => {})
  assert.equal(clicks, 1); assert.equal(anchor.download, '.._name.pdf'); downloads.clear(); assert.deepEqual(revoked, ['blob:test-1'])
  let checks = 0; assert.throws(() => downloads.save(new Blob(['x']), 'name', () => { if (++checks === 2) throw new Error('scope') }), /scope/)
  assert.equal(clicks, 1); assert.deepEqual(revoked, ['blob:test-1', 'blob:test-2'])
})
test('template displays original text, staging limitations and real routes, with no HTML source execution', () => {
  const source = readFileSync(new URL('./CareerDocuments.vue', import.meta.url), 'utf8')
  assert.doesNotMatch(source, /v-html|iframe|知识库导入|解析成功/)
  assert.match(source, /私有原件与版本；不会自动发布到知识检索/); assert.match(source, /extracted_text \?\?/)
  assert.match(readFileSync(new URL('../../router/career.ts', import.meta.url), 'utf8'), /CareerDocuments.vue/)
})

test('dirty structure review can refuse source switching, detail refresh and closing without draft loss', async t => {
  const { vm } = setup(t); await vm.loadDetail(doc.id); vm.structureReview = { canLeave: () => false, dirty: true }
  const target = { value: 'version-1' }; vm.changeSourceVersion({ target }); assert.equal(target.value, version.id)
  await vm.selectDocument({ ...doc, id: 'other' }); await vm.loadDetail(); vm.closeDetail()
  assert.equal(vm.selectedId, doc.id); assert.equal(vm.selectedVersionId, version.id); assert.ok(vm.detail)
})
test('new source creation and explicit deletion cannot silently destroy a refused structure review', async t => {
  let writes = 0, deletes = 0
  const { vm } = setup(t, 'job', { createCareerJob: async () => { writes++; return mutation() }, deleteCareerDocument: async () => { deletes++; return { success: true } } })
  await vm.loadDetail(doc.id); vm.structureReview = { canLeave: () => false, dirty: true }; fillJob(vm); await vm.saveDocument(); vm.askDelete(doc); await vm.removeDocument()
  assert.equal(writes, 0); assert.equal(deletes, 0); assert.equal(vm.editorOpen, true); assert.equal(vm.selectedId, doc.id)
})

test('file upload intent freezes bytes metadata revision and key even if editor changes',async()=>{
 const {fileUploadIntent,fileUploadBody}=await import('./documents');let keys=0;const intent=fileUploadIntent(()=>`key-${++keys}`)
 const file=new File(['original-bytes'],'job.pdf',{type:'application/pdf'})
 const original=intent.prepare({kind:'job',documentId:'job',expectedRevision:7,title:'Original',company:'Company',location:'City'},file)
 const retried=intent.prepare({kind:'resume',documentId:'other',expectedRevision:99,title:'Changed',company:'Wrong',location:'Wrong'},new File(['changed'],'other.docx'))
 assert.equal(retried,original);assert.equal(keys,1);const form=fileUploadBody(retried);assert.equal(form.get('title'),'Original');assert.equal(form.get('company'),'Company');assert.equal(form.get('expected_revision'),'7');assert.equal(form.get('idempotency_key'),'key-1');assert.equal(await (form.get('file') as File).text(),'original-bytes')
})
test('upload private loss removes File and metadata, retains only opaque recovery and blocks new prepare',async()=>{
 const {fileUploadIntent}=await import('./documents');const intent=fileUploadIntent(()=> 'key');intent.prepare({kind:'job',documentId:'job',title:'Private title',company:'private company',location:'private city'},new File(['private bytes'],'private.pdf'))
 assert.deepEqual(intent.privateGone(),{kind:'job',documentId:'job',key:'key'});assert.equal(intent.current(),null);assert.throws(()=>intent.prepare({kind:'job',title:'new',company:'',location:''},new File(['new'],'new.pdf')));intent.clear();assert.equal(intent.opaque(),null)
})
test('unknown JD file upload resends same original body and blocks input mode switch',async t=>{
 const calls:FormData[]=[];const {vm}=setup(t,'job',{uploadCareerJobFile:async(_scope:unknown,body:FormData)=>{calls.push(body);throw {status:503}}});await flush();vm.openEditor();vm.changeUploadMode({target:{value:'file'}});Object.assign(vm.draft,{title:'JD file',company:'Company',location:'City'});choosePDF(vm);await vm.saveDocument();assert.equal(vm.uploadUnknown,true)
 const target={value:'manual'};vm.changeUploadMode({target});assert.equal(target.value,'file');assert.equal(vm.uploadMode,'file');vm.draft.title='changed local';vm.chosenFile=new File(['different'],'different.pdf');await vm.saveDocument();assert.equal(calls.length,2);assert.equal(calls[0]!.get('idempotency_key'),calls[1]!.get('idempotency_key'));assert.equal(calls[1]!.get('title'),'JD file');assert.equal(await (calls[0]!.get('file') as File).text(),await (calls[1]!.get('file') as File).text())
})
test('JD file and manual historical versions select distinct editor modes and file downloads',async t=>{
 const mixed:CareerDocumentDetail={document:{...doc,current_version_id:'file-v'},versions:[{...resume.versions[0]!,id:'file-v'},version]};let downloads=0;const {vm}=setup(t,'job',{getCareerDocument:async()=>success(mixed),downloadCareerJobFile:async()=>{downloads++;return new Blob(['bytes'])}});await flush();vm.openEditor(mixed);assert.equal(vm.uploadMode,'file');assert.equal(vm.draft.text,'');await vm.loadDetail(doc.id);vm.selectedVersionId=version.id;assert.equal(vm.selectedVersion.source_kind,'manual');await vm.downloadVersion(version);assert.equal(downloads,0)
})
test('JD file APIs use additive paths while legacy resume paths remain resume only',async t=>{
 const {storage,evaluate}=setup(t);const scope=createCareerScopeGuard(storage,()=>{}),calls:any[]=[];const api=evaluate(readFileSync(new URL('../../api/career.ts',import.meta.url),'utf8'),{axios,'@/utils/request':{post:async(url:string,body:unknown)=>{calls.push({url,body});return mutation()},get:async(url:string)=>{calls.push({url});return new Blob(['bytes'])}}});const body=resumeUploadBody('job',new File(['file'],'job.pdf'),'key');await api.uploadCareerJobFile(scope,body);await api.uploadCareerJobFile(scope,body,'a/b');await api.downloadCareerJobFile(scope,'a/b','v/1');await api.startCareerJobExtraction(scope,'a/b','v/1','key');await api.listCareerJobExtractions(scope,'a/b','v/1');assert.match(calls[0].url,/\/jobs\/files$/);assert.match(calls[1].url,/\/jobs\/a%2Fb\/file-versions$/);assert.match(calls[2].url,/\/jobs\/a%2Fb\/versions\/v%2F1\/download$/);assert.match(calls[3].url,/\/jobs\/a%2Fb\/versions\/v%2F1\/extractions$/);assert.deepEqual(JSON.parse(JSON.stringify(calls[3].body)),{idempotency_key:'key'});assert.match(calls[4].url,/\/jobs\//)
})

test('file JD upload permission loss clears private bytes and leaves opaque key only',async t=>{const {vm}=setup(t,'job',{uploadCareerJobFile:async()=>{throw {status:403}}});await flush();vm.openEditor();vm.changeUploadMode({target:{value:'file'}});vm.draft.title='Private title';choosePDF(vm);await vm.saveDocument();assert.equal(vm.chosenFile,null);assert.equal(vm.draft.title,'');assert.equal(vm.frozenUpload.current(),null);assert.equal(vm.uploadPrivateLocked,true);assert.deepEqual(Object.keys(vm.uploadOpaque).sort(),['documentId','key','kind']);assert.equal(vm.editorOpen,false)})

test('file upload pending private body is purged when a read proves source access loss',async t=>{let lose=false;const {vm}=setup(t,'job',{uploadCareerJobFile:async()=>{throw {status:503}},listCareerDocuments:async()=>{if(lose)throw {status:403};return {...success([]),total:0}}});await flush();vm.openEditor();vm.changeUploadMode({target:{value:'file'}});vm.draft.title='private';choosePDF(vm);await vm.saveDocument();assert.equal(vm.uploadUnknown,true);lose=true;await vm.loadList();assert.equal(vm.frozenUpload.current(),null);assert.equal(vm.chosenFile,null);assert.equal(vm.editorOpen,false);assert.equal(vm.uploadPrivateLocked,true);assert.ok(vm.uploadOpaque?.key)})

test('document control-character regex accepts Chinese and ordinary ASCII developer titles, rejects real NUL',()=>{for(const title of ['Python Developer','中文岗位 Python Developer','Developer 2026'])assert.equal(validateDocumentDraft('job',{title,company:'Company',location:'杭州',text:'Python developer 岗位描述'},null),null);assert.ok(validateDocumentDraft('job',{title:'Developer\u0000',company:'',location:'',text:'真实岗位'},null));assert.ok(validateDocumentDraft('job',{title:'Developer',company:'',location:'',text:'真实岗位\u0000'},null))})
for(const status of [401,403,404]) test(`dedicated unknown-upload reconciliation purges frozen File on ${status} and cannot resend`,async t=>{let lose=false,writes=0;const {vm}=setup(t,'job',{uploadCareerJobFile:async()=>{writes++;throw {status:503}},listCareerDocuments:async()=>{if(lose)throw {status};return {...success([]),total:0}}});await flush();vm.openEditor();vm.changeUploadMode({target:{value:'file'}});vm.draft.title='Private JD';choosePDF(vm);await vm.saveDocument();assert.equal(vm.uploadUnknown,true);lose=true;await vm.reconcileUpload();assert.equal(vm.frozenUpload.current(),null);assert.equal(vm.chosenFile,null);assert.equal(vm.editorOpen,false);assert.equal(vm.uploadPrivateLocked,true);assert.ok(vm.uploadOpaque?.key);await vm.saveDocument();assert.equal(writes,1)})

test('late upload success after same-scope read denial cannot restore private data or trigger reads',async t=>{
 const pending=deferred<any>();let lose=false,reads=0,details=0
 const {vm}=setup(t,'job',{uploadCareerJobFile:()=>pending.promise,listCareerDocuments:async()=>{reads++;if(lose)throw {status:403};return {...success([]),total:0}},getCareerDocument:async()=>{details++;return success(resume)}})
 await flush();vm.openEditor();vm.changeUploadMode({target:{value:'file'}});vm.draft.title='Private';choosePDF(vm);const saving=vm.saveDocument();lose=true;await vm.loadList();const before=reads;pending.resolve(mutation());await saving
 assert.equal(vm.feedback,'');assert.equal(vm.detail,null);assert.equal(vm.items.length,0);assert.equal(vm.editorOpen,false);assert.equal(vm.chosenFile,null);assert.equal(vm.frozenUpload.current(),null);assert.ok(vm.uploadOpaque?.key);assert.equal(reads,before);assert.equal(details,0)
})
test('late reconciliation response cannot unlock or restore data after concurrent same-scope denial',async t=>{
 const pending=deferred<any>();let mode='normal',confirmed=0
 const {vm,window}=setup(t,'job',{uploadCareerJobFile:async()=>{throw {status:503}},listCareerDocuments:async()=>{if(mode==='pending')return pending.promise;if(mode==='denied')throw {status:403};return {...success([]),total:0}}})
 Object.assign(window,{confirm:()=>{confirmed++;return true}});await flush();vm.openEditor();vm.changeUploadMode({target:{value:'file'}});vm.draft.title='Private';choosePDF(vm);await vm.saveDocument();mode='pending';const checking=vm.reconcileUpload();mode='denied';await vm.loadList();pending.resolve({...success([doc]),total:1});await checking
 assert.equal(vm.items.length,0);assert.equal(vm.uploadPrivateLocked,true);assert.equal(vm.frozenUpload.current(),null);assert.ok(vm.uploadOpaque?.key);assert.equal(confirmed,0)
})

test('source confirmation yields its modal to impact preview, preserves target on preview cancel, and restores explicit confirmation', async t => {
 const {vm,leave}=setup(t);await flush();const pending=deferred<null>()
 vm.deletionImpact={request:async()=>{vm.deletionBlocking=true;return pending.promise}}
 vm.askDelete(doc);assert.equal(vm.showDeleteDialog,true)
 const deletion=vm.removeDocument();assert.equal(vm.showDeleteDialog,false);assert.equal(vm.pendingDelete.id,doc.id);assert.equal(leave(),false)
 vm.cancelDelete();assert.equal(vm.pendingDelete.id,doc.id)
 vm.deletionBlocking=false;pending.resolve(null);await deletion
 assert.equal(vm.showDeleteDialog,true);assert.equal(vm.pendingDelete.id,doc.id);assert.equal(vm.deleting,false)
 vm.cancelDelete();assert.equal(vm.showDeleteDialog,false);assert.equal(vm.pendingDelete,null)
})
test('confirmed impact result closes both confirmation layers and clears deleted source detail',async t=>{
 const {vm}=setup(t);await flush();await vm.selectDocument(doc);assert.equal(vm.detail.document.id,doc.id);const pending=deferred<{deleted:boolean}>()
 vm.deletionImpact={request:async()=>{vm.deletionBlocking=true;return pending.promise}}
 vm.askDelete(doc);const deletion=vm.removeDocument();assert.equal(vm.showDeleteDialog,false)
 vm.deletionBlocking=false;pending.resolve({deleted:true});await deletion
 assert.equal(vm.pendingDelete,null);assert.equal(vm.showDeleteDialog,false);assert.equal(vm.detail,null);assert.equal(vm.deleting,false)
})
