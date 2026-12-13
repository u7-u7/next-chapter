import assert from 'node:assert/strict'
import { createHash, randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import * as routerApi from 'vue-router'
import * as icons from '@lucide/vue'
import ts from 'typescript'
import type { ApprovedVersion, Task } from '../../shared/contracts.js'
import * as reviewTools from '../../web/src/lib/rewriteReview.js'
import type { RewriteReviewContext } from '../../web/src/lib/rewriteReview.js'
const first = '00000000-0000-4000-8000-000000000011', second = '00000000-0000-4000-8000-000000000022'
const resumeA = '00000000-0000-4000-8000-000000000101', resumeB = '00000000-0000-4000-8000-000000000102', job = '00000000-0000-4000-8000-000000000103'
const original = (id: string) => `# 合成候选人 ${id === first ? '甲' : '乙'}\r\n\r\n## 教育背景\r\n合成学校\r\n\r\n## 项目经历\r\n- 原始合成职责\r\n`
const proposal = (id: string) => original(id).replace('原始合成职责', '更清晰的合成职责')
const task = (id: string, status: Task['status'] = 'succeeded'): Task => ({ id, kind: 'rewrite', sessionId: null, status, documentIds: [id === first ? resumeA : resumeB, job], output: JSON.stringify({ resumeMarkdown: proposal(id), notes: [] }), error: null, citations: [], createdAt: '', updatedAt: '' })
function context(id: string, status: Task['status'] = 'succeeded'): RewriteReviewContext {
  const text = original(id)
  return { taskId: id, status, resume: { id: id === first ? resumeA : resumeB, title: '合成冻结简历', versionId: 'frozen-v1-' + id, textSha256: createHash('sha256').update(text).digest('hex'), text }, proposal: { format: status === 'succeeded' ? 'structured' : 'ambiguous', text: status === 'succeeded' ? proposal(id) : null, notes: [], reason: status === 'succeeded' ? null : '任务未完成' } }
}
class ApiError extends Error { constructor(readonly code: string, readonly status: number, message: string) { super(message) } }
const renderer = vue.createRenderer<object, object>({ createElement: () => ({}), createText: () => ({}), createComment: () => ({}), insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null })
async function settle(predicate: () => boolean, message: string) { for (let n = 0; n < 50; n++) { await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick(); if (predicate()) return }; assert.ok(predicate(), message) }
interface Controls {
  edited: string; approvedTitle: string; approveConsent: boolean; boundResumeId: string; resumeId: string
  review: RewriteReviewContext | null; reviewLoading: boolean; reviewError: string; diff: reviewTools.RewriteDiff | null; adopted: Set<string>
  versions: ApprovedVersion[]; historyPreview: ApprovedVersion | null; loadedHistory: ApprovedVersion | null; hasUnsavedDraft: boolean; canApprove: boolean; task: Task | null
  chooseChange(id: string, adopt: boolean): void; approve(): Promise<void>; restoreVersion(value: ApprovedVersion): Promise<void>; loadReview(explicit?: boolean): Promise<void>
}
interface Options { review?: (id: string, signal?: AbortSignal) => Promise<RewriteReviewContext>; history?: (id: string) => Promise<ApprovedVersion[]>; approve?: (body: Record<string, unknown>, attempt: number) => Promise<ApprovedVersion>; status?: Task['status'] }
async function fixture(t: TestContext, options: Options = {}) {
  let vm: (vue.ComponentPublicInstance & Controls) | undefined, confirm = true, posts = 0
  const writes: Record<string, unknown>[] = [], tasks = vue.ref<Task | null>(null)
  const router = routerApi.createRouter({ history: routerApi.createMemoryHistory(), routes: [] })
  const settings = { providers: [{ id: 'deepseek', name: 'DeepSeek', baseUrl: 'https://api.deepseek.com', configured: true, enabled: true, revision: 1, updatedAt: null, models: [{ id: 'synthetic', name: '合成模型' }] }], preferences: { providerId: 'deepseek', modelId: 'synthetic', allowAi: true, dailyLimit: 10, revision: 1 }, usage: { requests: 0, remaining: 10 } }
  const api = async (path: string, init: RequestInit = {}) => {
    if (path.endsWith('/rewrite-review')) { const id = path.split('/').at(-2)!; return options.review ? options.review(id, init.signal ?? undefined) : context(id, options.status) }
    if (path === '/api/settings') return settings
    if (path === '/api/documents?kind=resume') return { documents: [resumeA, resumeB].map(id => ({ id, kind: 'resume', title: '合成当前简历', versionId: 'current-v2', revision: 2, status: 'ready' })) }
    if (path === '/api/documents?kind=job') return { documents: [{ id: job, kind: 'job', title: '合成岗位', status: 'ready' }] }
    if (path.startsWith('/api/approved?')) return { versions: options.history ? await options.history(new URL('http://local' + path).searchParams.get('resumeId')!) : [] }
    if (path === '/api/approved' && init.method === 'POST') {
      const body = JSON.parse(String(init.body)); writes.push(body); posts++
      return options.approve ? options.approve(body, posts) : { ...body, id: randomUUID(), version: posts, createdAt: '2026-12-03T00:00:00Z' }
    }
    throw new Error('Unexpected synthetic request ' + path)
  }
  const flow = { task: tasks, backgroundTask: vue.ref(null), submitting: vue.ref(false), cancelling: vue.ref(false), reading: vue.ref(false), retryable: vue.ref(true), error: vue.ref(''), active: vue.computed(() => tasks.value?.status === 'running' || tasks.value?.status === 'queued'), start: async () => null, refresh: async () => {}, cancel: async () => { if (tasks.value) tasks.value = { ...tasks.value, status: 'cancelled' } }, openBackgroundTask: async () => {} }
  const useTask = () => {
    const route = routerApi.useRoute()
    const follow = () => { tasks.value = typeof route.query.task === 'string' ? task(route.query.task, options.status) : null }
    vue.onMounted(follow); vue.watch(() => route.query.task, follow)
    return flow
  }
  const file = 'web/src/pages/RewritePage.vue', { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file })
  const source = compileScript(descriptor, { id: 'rewrite-ui' }).content.replace('__expose();', '').replace('return __returned__', '__expose(__returned__); return __returned__')
  const dependencies: Record<string, unknown> = { vue, '@lucide/vue': icons, 'vue-router': routerApi, '../lib/api': { api, ApiError, errorMessage: (error: unknown) => error instanceof Error ? error.message : '合成读取错误', downloadFile: async () => {} }, '../lib/format': { formatDate: (value: string) => value }, '../lib/aiIntent': { takeIntent: () => undefined }, '../lib/rewriteReview': reviewTools, '../lib/useTask': { useTask } }
  const exports: { default?: vue.Component & { render?: () => null } } = {}
  runInNewContext(ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2023 } }).outputText, { exports, console, AbortController, URL, crypto: { randomUUID }, window: { confirm: () => confirm, addEventListener() {}, removeEventListener() {} }, require(name: string) { if (name in dependencies) return dependencies[name]; if (name.endsWith('.vue')) return { default: {} }; throw new Error(name) } })
  assert.ok(exports.default); exports.default.render = () => null
  router.addRoute({ path: '/rewrite', component: exports.default })
  await router.push('/rewrite?task=' + first + '&resume=' + resumeA + '&job=' + job); await router.isReady()
  const app = renderer.createApp({ render: () => vue.h(routerApi.RouterView, null, { default: ({ Component }: { Component: vue.VNode }) => Component ? vue.cloneVNode(Component, { ref: (value: Element | vue.ComponentPublicInstance | null) => { if (value && '$' in value) vm = value as vue.ComponentPublicInstance & Controls } }) : null }) })
  app.use(router); app.mount({}); t.after(() => app.unmount()); assert.ok(vm)
  return { vm, router, tasks, writes, confirm: (value: boolean) => { confirm = value } }
}

test('default draft retains frozen original, and each adopted hunk is reversible without mutating source', async t => {
  const f = await fixture(t); await settle(() => !!f.vm.review && !f.vm.reviewLoading, 'frozen original loads')
  assert.equal(f.vm.edited, original(first)); assert.equal(f.vm.boundResumeId, resumeA); assert.equal(f.vm.adopted.size, 0)
  const id = f.vm.diff!.changes[0]!.id; f.vm.chooseChange(id, true); assert.equal(f.vm.edited, proposal(first)); assert.equal(f.vm.review?.resume.text, original(first))
  f.vm.chooseChange(id, false); assert.equal(f.vm.edited, original(first))
  f.vm.edited += '手工修改'; f.confirm(false); f.vm.chooseChange(id, true); assert.equal(f.vm.edited, original(first) + '手工修改'); assert.equal(f.vm.adopted.size, 0)
})
test('dirty draft blocks task navigation until explicit confirmation, then starts task B from its frozen original', async t => {
  const f = await fixture(t); await settle(() => !!f.vm.review, 'A loads'); f.vm.edited += '手工修改'; f.confirm(false)
  await f.router.push('/rewrite?task=' + second); assert.equal(f.router.currentRoute.value.query.task, first); assert.equal(f.vm.edited, original(first) + '手工修改')
  f.confirm(true); await f.router.push('/rewrite?task=' + second); await settle(() => f.vm.review?.taskId === second && !f.vm.reviewLoading, 'B loads')
  assert.equal(f.vm.edited, original(second)); assert.equal(f.vm.boundResumeId, resumeB)
})
test('late frozen-source response cannot overwrite the newer task or its manually edited draft', async t => {
  let complete: ((value: RewriteReviewContext) => void) | undefined
  const f = await fixture(t, { review: id => id === first ? new Promise(resolve => { complete = resolve }) : Promise.resolve(context(id)) })
  await settle(() => !!complete, 'A source pending'); await f.router.push('/rewrite?task=' + second)
  await settle(() => f.vm.review?.taskId === second && !f.vm.reviewLoading, 'B source complete'); f.vm.edited += 'B手工草稿'
  complete!(context(first)); await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick()
  assert.equal(f.vm.edited, original(second) + 'B手工草稿'); assert.equal(f.vm.review?.taskId, second); assert.equal(f.vm.boundResumeId, resumeB)
})
test('selected resume and late history reads cannot retarget a frozen draft; historical load is explicit', async t => {
  let finishOld: ((value: ApprovedVersion[]) => void) | undefined, readsA = 0
  const archived: ApprovedVersion = { id: 'archived', resumeId: resumeA, taskId: first, title: '合成旧批准稿', content: proposal(first), version: 1, createdAt: '' }
  const f = await fixture(t, { history: async id => id === resumeA && ++readsA === 1 ? new Promise(resolve => { finishOld = resolve }) : id === resumeA ? [archived] : [] })
  await settle(() => !!f.vm.review && !!finishOld, 'source loads independently of slow history'); f.vm.edited += '手工编辑'; f.vm.resumeId = resumeB
  await new Promise<void>(resolve => setImmediate(resolve)); finishOld!([archived]); await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick()
  assert.equal(f.vm.versions.length, 0); assert.equal(f.vm.edited, original(first) + '手工编辑'); assert.equal(f.vm.boundResumeId, resumeA)
  f.vm.historyPreview = archived; assert.equal(f.vm.edited, original(first) + '手工编辑')
  f.confirm(false); await f.vm.restoreVersion(archived); assert.equal(f.vm.edited, original(first) + '手工编辑')
  f.confirm(true); await f.vm.restoreVersion(archived); assert.equal(f.vm.edited, archived.content); assert.equal(f.vm.loadedHistory?.id, archived.id); assert.equal(f.vm.approveConsent, false)
})
test('an uncertain approval retry preserves clientId and exact text; changing content creates a new operation', async t => {
  const f = await fixture(t, { approve: async (body, attempt) => { if (attempt === 1) throw new ApiError('network_error', 0, '合成响应丢失'); return { ...body, id: 'saved', resumeId: String(body.resumeId), taskId: String(body.taskId), title: String(body.title), content: String(body.content), version: attempt, createdAt: '' } } })
  await settle(() => f.vm.canApprove, 'review can be approved'); f.vm.edited = proposal(first); f.vm.approveConsent = true
  await f.vm.approve(); assert.equal(f.writes.length, 1); assert.equal(f.vm.edited, proposal(first))
  await f.vm.approve(); assert.equal(f.writes.length, 2); assert.equal(f.writes[0]!.clientId, f.writes[1]!.clientId); assert.equal(f.writes[1]!.content, proposal(first)); assert.equal(f.vm.hasUnsavedDraft, false)
  f.vm.edited += '新编辑'; assert.equal(f.vm.approveConsent, false); f.vm.approveConsent = true; await f.vm.approve()
  assert.notEqual(f.writes[2]!.clientId, f.writes[1]!.clientId)
})
test('cancelled tasks retain original but cannot approve partial task output', async t => {
  const f = await fixture(t, { status: 'cancelled' }); await settle(() => !!f.vm.review, 'cancelled source remains readable')
  assert.equal(f.vm.edited, original(first)); assert.equal(f.vm.diff, null); assert.equal(f.vm.canApprove, false)
  f.vm.approveConsent = true; await f.vm.approve(); assert.equal(f.writes.length, 0)
})
