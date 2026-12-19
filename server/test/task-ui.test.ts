import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vueSsr from '@vue/server-renderer'
import * as vue from 'vue'
import * as routerApi from 'vue-router'
import * as icons from '@lucide/vue'
import ts from 'typescript'
import type { Session, Task } from '../../shared/contracts.js'
import * as frontendApi from '../../web/src/lib/api.js'
import * as format from '../../web/src/lib/format.js'
import * as rewriteReview from '../../web/src/lib/rewriteReview.js'

const first = '00000000-0000-4000-8000-000000000123'
const second = '00000000-0000-4000-8000-000000000456'
interface TaskControls {
  task: vue.Ref<Task | null>
  error: vue.Ref<string>
  retryable?: vue.ComputedRef<boolean>
  reading: vue.Ref<boolean>
  cancelling: vue.Ref<boolean>
  submitting: vue.Ref<boolean>
  backgroundTask?: vue.Ref<Task | null>
  refresh(): Promise<void>
  cancel(): Promise<void>
  start(body: { kind: Task['kind']; message: string; documentIds: string[]; expectedPreferencesRevision: number; expectedProviderRevision: number }): Promise<Task | null>
  openBackgroundTask?(): Promise<void>
}
interface ConversationControls { sessionLoading: boolean; session: Session | null; sessionId: string; newSession(): Promise<void> }
interface RewriteControls { task: Task | null; resumeId: string; boundResumeId: string; edited: string }
type TestComponent = vue.Component & { render?: () => null }
const renderer = vue.createRenderer<object, object>({
  createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
  insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null,
})

function source(path: string): string {
  // Optional red/green audit; normal npm test always exercises working sources.
  return process.env.TASK_UI_BASELINE
    ? execFileSync('git', ['show', `${process.env.TASK_UI_BASELINE}:${path}`], { encoding: 'utf8' })
    : readFileSync(new URL('../../' + path, import.meta.url), 'utf8')
}

function evaluate<T>(script: string, dependencies: Record<string, unknown>): T {
  const exports: Record<string, unknown> = {}
  const compiled = ts.transpileModule(script, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2023 } }).outputText
  runInNewContext(compiled, {
    exports, console, AbortController, DOMException, URL, URLSearchParams, crypto, setTimeout, clearTimeout,
    window: { confirm: () => true, dispatchEvent: () => true, addEventListener() {}, removeEventListener() {} },
    require(name: string) {
      if (name in dependencies) return dependencies[name]
      if (name.endsWith('.vue')) return { default: {} }
      throw new Error('Unexpected task UI dependency: ' + name)
    },
  })
  return exports as T
}

function composable() {
  return evaluate<{ useTask: (kinds: Task['kind'][]) => TaskControls }>(source('web/src/lib/useTask.ts'), {
    vue, 'vue-router': routerApi, './api': frontendApi,
  }).useTask
}

function component(path: string, ssr = false): TestComponent {
  const { descriptor } = parse(source(path), { filename: path })
  const compiled = compileScript(descriptor, { id: 'task-ui-regression', ...(ssr ? { inlineTemplate: true, templateOptions: { ssr: true } } : {}) })
  const script = ssr ? compiled.content : compiled.content.replace(/__expose\([^)]*\);?/, '').replace('return __returned__', '__expose(__returned__); return __returned__')
  const exported = evaluate<{ default: TestComponent }>(script, {
    vue, 'vue-router': routerApi, '@lucide/vue': icons, 'vue/server-renderer': vueSsr,
    '../../../shared/application-tracker': {}, '../../../shared/resume-templates': {},
    '../lib/api': frontendApi, '../lib/format': format, '../lib/useTask': { useTask: composable() }, '../lib/aiIntent': { takeIntent: () => undefined }, '../lib/rewriteReview': rewriteReview,
  })
  return exported.default
}

async function settle(predicate: () => boolean, explanation: string): Promise<void> {
  for (let attempt = 0; attempt < 40; attempt += 1) {
    await new Promise<void>(resolve => setImmediate(resolve))
    await vue.nextTick()
    if (predicate()) return
  }
  assert.ok(predicate(), explanation)
}

test('retry reads fresh list metadata before accepting a revised draft or resume', async t => {
  const original = globalThis.fetch
  t.after(() => { globalThis.fetch = original })
  let draftReads = 0, resumeReads = 0
  globalThis.fetch = async input => {
    switch (String(input)) {
      case '/api/template-drafts': return response({ drafts: [{ id: first, revision: ++draftReads }] })
      case '/api/template-drafts/' + first: return response({ id: first, revision: 2, content: 'new draft' })
      case '/api/documents?kind=resume': return response({ documents: [{ id: second, versionId: String(++resumeReads) }] })
      case '/api/documents/' + second + '/text?kind=resume': return response({ versionId: '2', text: 'new resume' })
      default: throw new Error('Unexpected request: ' + input)
    }
  }
  const Submission = component('web/src/components/ApplicationSubmission.vue')
  Submission.render = () => null
  const app = renderer.createApp(Submission, { jobId: null, jdText: '', required: true })
  app.provide(routerApi.routerKey, {} as routerApi.Router)
  const vm = app.mount({}) as vue.ComponentPublicInstance & {
    kind: string; versionId: string; resumeId: string; issue: string; preview: string; retry: number; loading: boolean
  }
  t.after(() => app.unmount())
  for (const kind of ['draft', 'resume']) {
    vm.kind = kind
    await settle(() => !vm.loading, 'initial list should load')
    if (kind === 'draft') vm.versionId = first
    else vm.resumeId = second
    await settle(() => vm.issue.includes('已更新'), 'stale metadata must block submission')
    vm.retry++
    await settle(() => vm.preview === 'new ' + kind, 'retry should recover without reselecting')
    assert.equal(vm.issue, '')
  }
  assert.deepEqual([draftReads, resumeReads], [2, 2])
})

async function taskFixture(path: string) {
  const useTask = composable()
  let flow: TaskControls | undefined
  const router = routerApi.createRouter({ history: routerApi.createMemoryHistory(), routes: [{ path: '/rewrite', component: { render: () => null } }] })
  await router.push(path); await router.isReady()
  const app = renderer.createApp({ setup() { flow = useTask(['rewrite']); return () => null } })
  app.use(router); app.mount({})
  assert.ok(flow)
  return { flow, router, close: () => app.unmount() }
}

function task(id: string): Task {
  return { id, kind: 'rewrite', sessionId: null, status: 'succeeded', output: 'SYNTHETIC RESULT', error: null, citations: [], createdAt: '2026-12-01T00:00:00Z', updatedAt: '2026-12-01T00:00:00Z' }
}
function response(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

test('the first task GET may fail transiently without losing its retry identity or issuing another model task', async t => {
  const original = globalThis.fetch
  let calls = 0
  globalThis.fetch = async (input, options) => {
    assert.equal(String(input), `/api/ai/tasks/${first}`)
    assert.equal(options?.method ?? 'GET', 'GET')
    calls += 1
    return calls === 1 ? response({ error: { code: 'temporary', message: '临时读取失败' } }, 503) : response(task(first))
  }
  t.after(() => { globalThis.fetch = original })
  const f = await taskFixture('/rewrite?task=' + first); t.after(f.close)
  await settle(() => !!f.flow.error.value && !f.flow.reading.value, 'the first failure should settle visibly')
  assert.equal(f.flow.task.value, null)
  assert.equal(f.flow.retryable?.value, true, 'a failed initial read must still be retryable')
  await f.flow.refresh()
  assert.equal(calls, 2)
  assert.equal(vue.unref(f.flow.task)?.id, first)
  assert.equal(f.flow.error.value, '')
})

test('same-page task query navigation and history back keep the observed task synchronized with the URL', async t => {
  const original = globalThis.fetch
  const requested: string[] = []
  globalThis.fetch = async input => { const id = String(input).split('/').at(-1)!; requested.push(id); return response(task(id)) }
  t.after(() => { globalThis.fetch = original })
  const f = await taskFixture('/rewrite?task=' + first); t.after(f.close)
  await settle(() => f.flow.task.value?.id === first, 'task A should be restored')
  await f.router.push('/rewrite?task=' + second)
  await settle(() => f.flow.task.value?.id === second, 'same-route task B must replace task A')
  f.router.back()
  await settle(() => f.router.currentRoute.value.query.task === first && f.flow.task.value?.id === first, 'history back must restore task A')
  assert.deepEqual(requested, [first, second, first])
})

for (const status of [200, 503]) {
  test(`a late cancel ${status === 200 ? 'completion' : 'failure'} for task A cannot replace or taint task B`, async t => {
    const original = globalThis.fetch
    let completeCancel: ((value: Response) => void) | undefined
    globalThis.fetch = async (input, options) => {
      const path = String(input)
      if (path === `/api/ai/tasks/${first}/cancel`) {
        assert.equal(options?.method, 'POST')
        return new Promise(resolve => { completeCancel = resolve })
      }
      const id = path.split('/').at(-1)!
      return response({ ...task(id), status: id === first ? 'running' : 'succeeded' })
    }
    t.after(() => { globalThis.fetch = original })
    const f = await taskFixture('/rewrite?task=' + first); t.after(f.close)
    await settle(() => f.flow.task.value?.id === first, 'task A should be running before cancellation')
    const pending = f.flow.cancel()
    t.after(() => completeCancel?.(response({ ...task(first), status: 'cancelled' })))
    await settle(() => !!completeCancel, 'the cancellation HTTP response should really be pending')
    await f.router.push('/rewrite?task=' + second)
    await settle(() => f.flow.task.value?.id === second, 'task B should restore before the old cancellation responds')
    completeCancel?.(status === 200 ? response({ ...task(first), status: 'cancelled' }) : response({ error: { code: 'temporary', message: 'A 取消失败' } }, 503))
    await pending; await vue.nextTick()
    assert.equal(f.router.currentRoute.value.query.task, second)
    assert.equal(f.flow.task.value?.id, second, 'late task A cancellation must not overwrite task B')
    assert.equal(f.flow.error.value, '', 'an old cancellation failure must not be shown as task B failure')
    assert.equal(f.flow.cancelling.value, false)
  })
}

for (const status of [200, 503]) {
  test(`a late task POST ${status === 200 ? 'receipt is recoverable only on explicit open' : 'failure cannot pollute the newly selected task'}`, async t => {
    const original = globalThis.fetch
    let finishPost: ((value: Response) => void) | undefined
    let posts = 0
    globalThis.fetch = async (input, options) => {
      if (String(input) === '/api/ai/tasks' && options?.method === 'POST') {
        posts += 1
        return new Promise(resolve => { finishPost = resolve })
      }
      return response(task(String(input).split('/').at(-1)!))
    }
    t.after(() => { globalThis.fetch = original })
    const f = await taskFixture('/rewrite'); t.after(f.close)
    const pending = f.flow.start({ kind: 'rewrite', message: 'SYNTHETIC REQUEST', documentIds: ['00000000-0000-4000-8000-000000000789'], expectedPreferencesRevision: 0, expectedProviderRevision: 0 })
    t.after(() => finishPost?.(response(task(first))))
    await settle(() => !!finishPost, 'the task-creation HTTP response should really be pending')
    await f.router.push('/rewrite?task=' + second)
    await vue.nextTick()
    finishPost?.(status === 200 ? response(task(first)) : response({ error: { code: 'temporary', message: '先前提交未确认' } }, 503))
    await pending
    await settle(() => !f.flow.submitting.value, 'the single in-flight submit must release its busy state after navigation')
    assert.equal(f.router.currentRoute.value.query.task, second, 'late POST must not override a newer navigation intent')
    assert.equal(f.flow.task.value?.id, second)
    assert.equal(f.flow.error.value, '', 'the previous submit error must not be presented as task B failure')
    assert.equal(posts, 1, 'navigation and recovery must not automatically resend the model request')
    if (status === 200) {
      assert.equal(f.flow.backgroundTask?.value?.id, first, 'a known created task must remain recoverable rather than being lost')
      assert.equal(typeof f.flow.openBackgroundTask, 'function')
      await f.flow.openBackgroundTask?.()
      await settle(() => f.router.currentRoute.value.query.task === first && f.flow.task.value?.id === first, 'only the explicit open action should restore the created task A')
      assert.equal(posts, 1)
    }
  })
}

test('restored rewrite tasks bind their own resume before and after query navigation, rather than retaining a previous approval target', async t => {
  const original = globalThis.fetch
  const resumeA = '00000000-0000-4000-8000-000000000101'
  const resumeB = '00000000-0000-4000-8000-000000000102'
  const job = '00000000-0000-4000-8000-000000000103'
  const record = { kind: 'resume', company: '', revision: 1, versionId: 'synthetic-version', createdAt: '2026-12-01', updatedAt: '2026-12-01', status: 'ready' }
  const frozen = (id: string) => `# SYNTHETIC ${id === first ? 'A' : 'B'}\n\n## 教育背景\n合成学校\n\n## 项目经历\n合成原始职责\n`
  globalThis.fetch = async input => {
    const path = String(input)
    if (path.endsWith('/rewrite-review')) {
      const id = path.split('/').at(-2)!, text = frozen(id)
      return response({ taskId: id, status: 'succeeded', resume: { id: id === first ? resumeA : resumeB, title: '合成冻结简历', versionId: 'synthetic-version', textSha256: createHash('sha256').update(text).digest('hex'), text }, proposal: { format: 'structured', text: text.replace('合成原始职责', '明确的合成职责'), notes: [], reason: null } })
    }
    if (path.startsWith('/api/ai/tasks/')) {
      const id = path.split('/').at(-1)!
      return response({ ...task(id), output: id === first ? 'SYNTHETIC A' : 'SYNTHETIC B', documentIds: [id === first ? resumeA : resumeB, job] })
    }
    if (path === '/api/documents?kind=resume') return response({ documents: [{ ...record, id: resumeA, title: 'SYNTHETIC A' }, { ...record, id: resumeB, title: 'SYNTHETIC B' }] })
    if (path === '/api/documents?kind=job') return response({ documents: [{ ...record, id: job, kind: 'job', title: 'SYNTHETIC JD' }] })
    if (path === '/api/settings') return response({ providers: [], preferences: { providerId: 'deepseek', modelId: 'deepseek-flash', allowAi: false, dailyLimit: 10, revision: 0 }, usage: { requests: 0, remaining: 10 } })
    if (path.startsWith('/api/approved?')) return response({ versions: [] })
    throw new Error('Unexpected rewrite request: ' + path)
  }
  t.after(() => { globalThis.fetch = original })
  const Rewrite = component('web/src/pages/RewritePage.vue'); Rewrite.render = () => null
  const router = routerApi.createRouter({ history: routerApi.createMemoryHistory(), routes: [{ path: '/rewrite', component: Rewrite }] })
  await router.push('/rewrite?task=' + first); await router.isReady()
  let vm: (vue.ComponentPublicInstance & RewriteControls) | undefined
  const app = renderer.createApp({ render: () => vue.h(routerApi.RouterView, null, { default: ({ Component }: { Component: vue.VNode }) => Component ? vue.cloneVNode(Component, { ref: (value: Element | vue.ComponentPublicInstance | null) => { if (value && '$' in value) vm = value as vue.ComponentPublicInstance & RewriteControls } }) : null }) }); app.use(router)
  app.mount({})
  t.after(() => app.unmount())
  await settle(() => vm?.task?.id === first && vm?.boundResumeId === resumeA, 'task-only restoration must discover the real resume A source')
  await router.push(`/rewrite?task=${second}&resume=${resumeB}&job=${job}`)
  await settle(() => vm?.task?.id === second && vm?.edited === frozen(second), 'task B must start with its own frozen original, not automatic AI output')
  assert.equal(vm?.resumeId, resumeB)
  assert.equal(vm?.boundResumeId, resumeB, 'the approved version must be bound to task B resume, not resume A')
})

test('TaskPanel exposes a real retry button when the task has not loaded but its failed read can continue', async () => {
  const TaskPanel = component('web/src/components/TaskPanel.vue', true)
  const html = await vueSsr.renderToString(vue.createSSRApp(TaskPanel, { task: null, error: '临时读取失败', retryable: true, reading: false }))
  assert.match(html, /临时读取失败/)
  assert.match(html, /<button[^>]*>继续读取任务<\/button>/)
})

test('starting a new conversation aborts slow history loading and ignores its late response', async t => {
  const original = globalThis.fetch
  let resolveHistory: ((response: Response) => void) | undefined
  let historyStarted = false
  let historyAborted = false
  globalThis.fetch = async (input, options) => {
    const path = String(input)
    if (path === '/api/sessions/synthetic-history') {
      historyStarted = true
      options?.signal?.addEventListener('abort', () => { historyAborted = true }, { once: true })
      return new Promise(resolve => { resolveHistory = resolve })
    }
    if (path.startsWith('/api/documents?')) return response({ documents: [] })
    if (path === '/api/settings') return response({ providers: [], preferences: { providerId: 'deepseek', modelId: 'deepseek-flash', allowAi: false, dailyLimit: 10, revision: 0 }, usage: { requests: 0, remaining: 10 } })
    if (path === '/api/sessions/history?kind=chat') return response({ items: [], nextCursor: null })
    throw new Error('Unexpected conversation request: ' + path)
  }
  t.after(() => { globalThis.fetch = original })
  const Conversation = component('web/src/pages/ConversationPage.vue')
  Conversation.render = () => null
  const router = routerApi.createRouter({ history: routerApi.createMemoryHistory(), routes: [{ path: '/assistant', component: Conversation, props: { kind: 'chat' } }] })
  await router.push('/assistant?session=synthetic-history'); await router.isReady()
  let vm!: vue.ComponentPublicInstance & ConversationControls
  const app = renderer.createApp({ render: () => vue.h(routerApi.RouterView, null, {
    default: ({ Component }: { Component: vue.VNode }) => vue.cloneVNode(Component, {
      ref: (value: Element | vue.ComponentPublicInstance | null) => { if (value && '$' in value) vm = value as typeof vm },
    }),
  }) }); app.use(router)
  app.mount({})
  const stale = { id: 'synthetic-history', kind: 'chat', title: 'SYNTHETIC history', documentIds: [], messages: [], updatedAt: '2026-12-01T00:00:00Z' }
  t.after(async () => { app.unmount(); resolveHistory?.(response(stale)); await vue.nextTick() })
  await settle(() => historyStarted && vm.sessionLoading, 'the history request should really be pending')
  await vm.newSession(); await vue.nextTick()
  assert.equal(historyAborted, true)
  assert.equal(vm.sessionLoading, false, 'a cancelled history request must not leave the reading spinner stuck')
  assert.equal(vm.session, null)
  assert.equal(router.currentRoute.value.query.session, undefined)
  resolveHistory?.(response(stale))
  await settle(() => !vm.sessionLoading, 'new-conversation state should remain settled')
  assert.equal(vm.session, null, 'a late historical response must not repopulate the cleared conversation')
  assert.equal(vm.sessionId, '')
})
