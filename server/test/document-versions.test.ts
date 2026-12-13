import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { randomUUID } from 'node:crypto'
import Fastify from 'fastify'
import { z } from 'zod'
import { parse, compileScript } from '@vue/compiler-sfc'
import * as vue from 'vue'
import * as icons from '@lucide/vue'
import ts from 'typescript'
import { registerDocumentVersionRoutes } from '../src/document-version-routes.js'
import { RagClient, RagError } from '../src/rag/client.js'
import type { RagDocument } from '../src/rag/types.js'
import type { DocumentVersion } from '../../shared/document-versions.js'

const id = '00000000-0000-4000-8000-000000000100', old = '00000000-0000-4000-8000-000000000101', current = '00000000-0000-4000-8000-000000000102'
const document = (versionId = current, revision = 2): RagDocument => ({ id, kind: 'resume', title: 'SYNTHETIC', company: '', revision, versionId, status: 'ready', createdAt: '', updatedAt: '' })
const version = (versionId: string, number: number, isCurrent: boolean): DocumentVersion => ({ id: versionId, number, isCurrent, title: 'SYNTHETIC', sourceKind: 'file', fileName: `v${number}.docx`, mediaType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', byteSize: 100, sha256: 'a'.repeat(64), createdAt: '', extraction: null })

test('version routes require explicit index consent and owned metadata before a correction can be submitted', async () => {
  const app = Fastify(), client = new RagClient('http://controlled.invalid', 'synthetic')
  let owned = false, writes = 0, hooks = 0
  client.assertDocumentOwnership = async () => { if (!owned) throw new RagError('synthetic denied', 404) }
  client.textVersion = async () => { writes++; return document() }
  app.setErrorHandler((error, _request, reply) => reply.status(error instanceof z.ZodError ? 422 : error instanceof RagError ? error.status : 500).send({ error: 'controlled' }))
  registerDocumentVersionRoutes(app, () => client, async () => { hooks++ })
  const body = { title: 'SYNTHETIC', text: 'User confirmed corrected text', expectedRevision: 1, requestKey: randomUUID() }
  try {
    assert.equal((await app.inject({ method: 'POST', url: `/api/documents/${id}/text-versions?kind=resume`, payload: body })).statusCode, 422)
    assert.equal(writes, 0); assert.equal(hooks, 0)
    assert.equal((await app.inject({ method: 'POST', url: `/api/documents/${id}/text-versions?kind=resume`, payload: { ...body, confirmIndex: true } })).statusCode, 404)
    assert.equal(writes, 0); assert.equal(hooks, 0)
    owned = true
    assert.equal((await app.inject({ method: 'POST', url: `/api/documents/${id}/text-versions?kind=resume`, payload: { ...body, confirmIndex: true } })).statusCode, 200)
    assert.equal(writes, 1); assert.equal(hooks, 1)
  } finally { await app.close() }
})

interface Controls {
  versionId: string; historyText: string; textError: string; loading: boolean; busy: boolean; editor: string; draft: string; consent: boolean; error: string
  begin(mode: 'text' | 'file'): void; save(): Promise<void>
}
const renderer = vue.createRenderer<object, object>({ createElement: () => ({}), createText: () => ({}), createComment: () => ({}), insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null })
async function settle(condition: () => boolean) { for (let n = 0; n < 40; n++) { await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick(); if (condition()) return }; assert.ok(condition(), 'controlled Vue lifecycle settled') }
async function fixture(t: TestContext, options: { requestedVersion?: string; historical?: (version: string) => Promise<string>; lostAck?: boolean } = {}) {
  let stored = document(), posts = 0, firstAckLost = !!options.lostAck
  const writes: Record<string, unknown>[] = [], textReads: string[] = []
  const props = vue.reactive({ document: stored, kind: 'resume', currentText: 'CURRENT SOURCE', requestedVersion: options.requestedVersion ?? old })
  const api = async (path: string, input?: RequestInit) => {
    if (path.endsWith('/versions?kind=resume')) return { document: stored, versions: [version(current, 2, true), version(old, 1, false)] }
    if (path.includes('/text?')) {
      const target = path.split('/').at(-2) ?? ''; textReads.push(target)
      if (![old, current].includes(target)) throw new RagError('指定版本无法核对', 404)
      return { versionId: target, text: options.historical ? await options.historical(target) : target === old ? 'OLD FROZEN SOURCE' : 'CURRENT SOURCE' }
    }
    if (path.includes('/text-versions?') && input?.method === 'POST') {
      writes.push(JSON.parse(String(input.body))); posts++; stored = document(current, 2)
      if (firstAckLost) { firstAckLost = false; throw new Error('synthetic lost acknowledgement') }
      return stored
    }
    throw new Error('Unexpected controlled document UI request')
  }
  const file = 'web/src/components/DocumentVersions.vue', { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file })
  const code = compileScript(descriptor, { id: 'document-version-regression' }).content.replace('__expose();', '').replace('return __returned__', '__expose(__returned__); return __returned__')
  const exported: { default?: vue.Component & { render?: () => null } } = {}
  const dependencies: Record<string, unknown> = { vue, './PrepareApplication.vue': { default: {} }, '@lucide/vue': icons, '../lib/api': { api, downloadFile: async () => {}, errorMessage: (error: unknown) => error instanceof Error ? error.message : 'controlled error' }, '../lib/format': { formatDate: (value: string) => value } }
  runInNewContext(ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2023 } }).outputText, { exports: exported, console, AbortController, crypto: { randomUUID }, FormData, window: { confirm: () => true }, require(name: string) { if (name in dependencies) return dependencies[name]; throw new Error(name) } })
  const component = exported.default; assert.ok(component); component.render = () => null
  let vm: (vue.ComponentPublicInstance & Controls) | undefined
  const app = renderer.createApp({ render: () => vue.h(component, { ...props, ref: (value: Element | vue.ComponentPublicInstance | null) => { if (value && '$' in value) vm = value as vue.ComponentPublicInstance & Controls }, onChanged: () => { props.document = stored } }) })
  app.mount({}); t.after(() => app.unmount()); assert.ok(vm)
  return { vm, props, writes, textReads, posts: () => posts }
}

test('an exact historical intent never displays current text, and a late older read cannot replace the new selection', async t => {
  let resolveOld = (_text: string) => {}
  const oldText = new Promise<string>(resolve => { resolveOld = resolve })
  const f = await fixture(t, { historical: async target => target === old ? oldText : 'CURRENT SOURCE' })
  await settle(() => f.textReads.includes(old))
  assert.equal(f.vm.versionId, old); assert.equal(f.vm.historyText, '')
  f.props.requestedVersion = current
  await settle(() => f.vm.historyText === 'CURRENT SOURCE')
  resolveOld('OLD FROZEN SOURCE'); await vue.nextTick(); await new Promise<void>(resolve => setImmediate(resolve))
  assert.equal(f.vm.versionId, current); assert.equal(f.vm.historyText, 'CURRENT SOURCE')
})

test('an unavailable requested version fails explicitly, while a lost correction acknowledgement retains its operation key and draft', async t => {
  const missing = await fixture(t, { requestedVersion: 'unavailable-version' })
  await settle(() => !!missing.vm.textError)
  assert.equal(missing.vm.versionId, 'unavailable-version'); assert.equal(missing.vm.historyText, ''); assert.ok(!missing.textReads.includes(current))
  const f = await fixture(t, { lostAck: true })
  await settle(() => f.vm.historyText === 'OLD FROZEN SOURCE')
  f.vm.begin('text'); f.vm.draft = 'Corrected user-confirmed facts'; f.vm.consent = true
  await f.vm.save(); assert.equal(f.vm.draft, 'Corrected user-confirmed facts'); assert.equal(f.vm.editor, 'text'); assert.ok(f.vm.error)
  await f.vm.save(); assert.equal(f.posts(), 2); assert.equal(f.writes[0]?.requestKey, f.writes[1]?.requestKey); assert.equal(f.vm.editor, '')
})
