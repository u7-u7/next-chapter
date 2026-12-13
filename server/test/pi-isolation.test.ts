import test from 'node:test'
import assert from 'node:assert/strict'
import type { Api, AssistantMessage, Model, SimpleStreamOptions } from '@earendil-works/pi-ai'
import { createAssistantMessageEventStream } from '@earendil-works/pi-ai/utils/event-stream'
import type { StreamFn } from '@earendil-works/pi-agent-core'
import { selectedModel } from '../src/providers.js'
import { AppError } from '../src/errors.js'
import { runAgent, type AgentRunOptions } from '../src/ai/runtime.js'

const model = selectedModel('deepseek', 'deepseek-flash')
function assistant(selected: Model<Api>, content: AssistantMessage['content'], stopReason: AssistantMessage['stopReason'] = 'stop'): AssistantMessage {
  return {
    role: 'assistant', api: selected.api, provider: selected.provider, model: selected.id, content, stopReason, timestamp: Date.now(),
    usage: { input: 11, output: 3, cacheRead: 0, cacheWrite: 0, totalTokens: 14, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
  }
}

function textStream(selected: Model<Api>, content: string, options?: SimpleStreamOptions, delay = 5, aborted?: () => void, reason: 'stop' | 'length' = 'stop') {
  const stream = createAssistantMessageEventStream()
  const partial = assistant(selected, [{ type: 'text', text: '' }], reason)
  let finished = false
  let timer: ReturnType<typeof setTimeout> | undefined
  const onAbort = () => {
    if (finished) return
    finished = true
    clearTimeout(timer)
    aborted?.()
    stream.push({ type: 'error', reason: 'aborted', error: { ...partial, stopReason: 'aborted', errorMessage: 'SYNTHETIC ABORT' } })
  }
  options?.signal?.addEventListener('abort', onAbort, { once: true })
  queueMicrotask(() => {
    if (options?.signal?.aborted) { onAbort(); return }
    stream.push({ type: 'start', partial })
    stream.push({ type: 'text_start', contentIndex: 0, partial })
    const first = content.slice(0, 2)
    partial.content = [{ type: 'text', text: first }]
    stream.push({ type: 'text_delta', contentIndex: 0, delta: first, partial })
    timer = setTimeout(() => {
      if (finished) return
      finished = true
      options?.signal?.removeEventListener('abort', onAbort)
      partial.content = [{ type: 'text', text: content }]
      stream.push({ type: 'text_delta', contentIndex: 0, delta: content.slice(2), partial })
      stream.push({ type: 'text_end', contentIndex: 0, content, partial })
      stream.push({ type: 'done', reason, message: partial })
    }, delay)
  })
  return stream
}

function options(stream: StreamFn, name = 'alice'): AgentRunOptions {
  return {
    model, kind: 'chat', message: `${name} 的问题`, history: [], controller: new AbortController(), timeoutMs: 5000,
    sources: [{ pin: { id: name, kind: 'resume', title: `${name} 简历`, versionId: `${name}-v1`, policyId: `${name}-policy`, generation: 1, textSha256: 'synthetic' }, text: `${name.toUpperCase()} PRIVATE SOURCE` }],
    credential: async () => ({ apiKey: `${name}-PERSONAL-KEY`, revision: 1 }), reserve: async () => {},
    guard: async () => {}, search: async () => [], progress: async () => {}, stream,
  }
}

test('parallel real Pi Agents keep each personal Key, private source and output separate', async () => {
  const calls: { key: string; context: string; retries: number | undefined }[] = []
  const reserves = { alice: 0, bob: 0 }
  const controlled: StreamFn = (selected, context, streamOptions) => {
    calls.push({ key: streamOptions?.apiKey ?? '', context: JSON.stringify(context), retries: streamOptions?.maxRetries })
    return textStream(selected, `${streamOptions?.apiKey?.split('-')[0]} 的真实受控流`, streamOptions)
  }
  const alice = options(controlled, 'alice')
  const bob = options(controlled, 'bob')
  alice.reserve = async () => { reserves.alice += 1 }
  bob.reserve = async () => { reserves.bob += 1 }
  const [a, b] = await Promise.all([runAgent(alice), runAgent(bob)])
  assert.equal(a.status, 'succeeded')
  assert.equal(b.status, 'succeeded')
  assert.match(a.output, /^alice /)
  assert.match(b.output, /^bob /)
  assert.equal(calls.length, 2)
  assert.deepEqual(reserves, { alice: 1, bob: 1 })
  for (const call of calls) {
    assert.equal(call.retries, 0)
    const owner = call.key.startsWith('alice') ? 'ALICE' : 'BOB'
    assert.ok(call.context.includes(`${owner} PRIVATE SOURCE`))
    assert.ok(!call.context.includes(`${owner === 'ALICE' ? 'BOB' : 'ALICE'} PRIVATE SOURCE`))
    assert.ok(!call.context.includes(call.key), 'API Key must never become model-message content')
  }
  assert.deepEqual(a.usage, { input: 11, output: 3, total: 14 })
})

test('missing personal credential never reaches stream or falls back to ambient API Key', async () => {
  const ambient = process.env.DEEPSEEK_API_KEY
  process.env.DEEPSEEK_API_KEY = 'FORBIDDEN-AMBIENT-KEY'
  let calls = 0
  let reservations = 0
  try {
    const value = options((selected, _context, streamOptions) => { calls += 1; return textStream(selected, 'should not happen', streamOptions) })
    value.credential = async () => { throw new AppError(409, 'key_required', '请连接自己的 Key。') }
    value.reserve = async () => { reservations += 1 }
    const outcome = await runAgent(value)
    assert.equal(outcome.status, 'failed')
    assert.equal(calls, 0)
    assert.equal(reservations, 0)
    assert.equal(outcome.output, '')
    assert.equal(outcome.usage, undefined)
  } finally {
    if (ambient === undefined) delete process.env.DEEPSEEK_API_KEY
    else process.env.DEEPSEEK_API_KEY = ambient
  }
})

test('cancellation aborts the provider signal and preserves only received text', async () => {
  let providerAborted = false
  const value = options((selected, _context, streamOptions) => textStream(selected, '已经收到但后续不应出现', streamOptions, 2000, () => { providerAborted = true }))
  value.progress = async () => value.controller.abort(new AppError(409, 'task_cancelled', '用户取消'))
  const outcome = await runAgent(value)
  assert.equal(outcome.status, 'cancelled')
  assert.equal(providerAborted, true)
  assert.equal(outcome.output, '已经')
  assert.ok(!outcome.output.includes('后续'))
})

test('personal credential revision change aborts an in-flight provider stream', async () => {
  let revision = 1
  let calls = 0
  let providerAborted = false
  const value = options((selected, _context, streamOptions) => {
    calls += 1
    return textStream(selected, '第一部分后续不会继续', streamOptions, 2500, () => { providerAborted = true })
  })
  value.credential = async () => {
    if (revision !== 1) throw new AppError(409, 'key_changed', '个人 Key 已更新。')
    return { apiKey: 'alice-PERSONAL-KEY', revision: 1 }
  }
  value.progress = async () => { revision = 2 }
  const outcome = await runAgent(value)
  assert.equal(outcome.status, 'cancelled')
  assert.equal(providerAborted, true)
  assert.equal(calls, 1)
  assert.equal(outcome.error, '个人 Key 已更新。')
})

test('only the read-only selected-materials tool is exposed and automatic follow-ups stop at three requests', async () => {
  let calls = 0
  let reservations = 0
  let searches = 0
  let savedOutput = ''
  const controlled: StreamFn = (selected, context) => {
    calls += 1
    const declarations = context.messages.filter(message => message.role === 'system').flatMap(message => message.role === 'system' ? message.toolsAdded ?? [] : [])
    assert.deepEqual(declarations.map(tool => tool.name), ['search_materials'])
    const stream = createAssistantMessageEventStream()
    const partial = `检索阶段${calls}`
    const message = assistant(selected, [{ type: 'text', text: partial }, { type: 'toolCall', id: `search-${calls}`, name: 'search_materials', arguments: { query: 'Go' } }], 'toolUse')
    queueMicrotask(() => {
      stream.push({ type: 'start', partial: message })
      stream.push({ type: 'text_delta', contentIndex: 0, delta: partial, partial: message })
      stream.push({ type: 'done', reason: 'toolUse', message })
    })
    return stream
  }
  const value = options(controlled)
  value.reserve = async () => { reservations += 1 }
  value.search = async query => { assert.equal(query, 'Go'); searches += 1; return [] }
  value.progress = async value => { savedOutput = value.output }
  const outcome = await runAgent(value)
  assert.equal(calls, 3)
  assert.equal(reservations, 3)
  assert.equal(searches, 3)
  assert.equal(outcome.status, 'failed')
  assert.match(outcome.error ?? '', /工具轮次.*上限.*仅供核对/)
  assert.equal(outcome.output, '检索阶段1\n\n检索阶段2\n\n检索阶段3')
  assert.equal(savedOutput, outcome.output, 'all received partial text must be persisted before the failure state')
})

test('length termination fails with a clear limit message and preserves all received partial text', async () => {
  const partial = '这是一份尚未完整写完的改写建议'
  let calls = 0
  let savedOutput = ''
  const value = options((selected, _context, streamOptions) => {
    calls += 1
    return textStream(selected, partial, streamOptions, 5, undefined, 'length')
  })
  value.progress = async value => { savedOutput = value.output }
  const outcome = await runAgent(value)
  assert.equal(calls, 1, 'length must not automatically resend the request')
  assert.equal(outcome.status, 'failed')
  assert.match(outcome.error ?? '', /输出.*长度上限.*仅供核对/)
  assert.equal(outcome.output, partial)
  assert.equal(savedOutput, partial)
  assert.deepEqual(outcome.usage, { input: 11, output: 3, total: 14 })
})

test('a changed or revoked selected source prevents both the provider request and budget reservation', async () => {
  let calls = 0
  let reservations = 0
  const value = options((selected, _context, streamOptions) => { calls += 1; return textStream(selected, 'must not send', streamOptions) })
  value.guard = async () => { throw new AppError(409, 'source_changed', '所选资料已撤权。') }
  value.reserve = async () => { reservations += 1 }
  const outcome = await runAgent(value)
  assert.equal(outcome.status, 'failed')
  assert.equal(calls, 0)
  assert.equal(reservations, 0)
  assert.equal(outcome.error, '所选资料已撤权。')
})

test('service shutdown aborts the real Agent stream and yields interrupted rather than success', async () => {
  let providerAborted = false
  const value = options((selected, _context, streamOptions) => textStream(selected, '部分输出不应该自动继续', streamOptions, 2000, () => { providerAborted = true }))
  value.progress = async () => value.controller.abort(new AppError(503, 'service_shutdown', '服务重启'))
  const outcome = await runAgent(value)
  assert.equal(providerAborted, true)
  assert.equal(outcome.status, 'interrupted')
  assert.equal(outcome.output, '部分')
})

test('ten interview turns send one transient copy of the source, not a growing chain of attachments', async () => {
  const contexts: string[] = []
  const value = options((selected, context, flags) => {
    contexts.push(JSON.stringify(context))
    return textStream(selected, '你具体承担了什么职责？', flags, 0)
  })
  value.kind = 'interview'
  value.sourceMode = 'full'
  value.sources[0]!.text = 'SYNTHETIC-RESUME-MARKER' + '甲'.repeat(4000)
  for (let turn = 1; turn <= 10; turn++) {
    value.message = '练习轮次 ' + turn
    const result = await runAgent(value)
    assert.equal(result.status, 'succeeded')
    assert.equal(result.messages.length, turn * 2)
    assert.doesNotMatch(JSON.stringify(result.messages), /SYNTHETIC-RESUME-MARKER/)
    value.history = result.messages
  }
  assert.equal(contexts.length, 10)
  for (const context of contexts) assert.equal(context.split('SYNTHETIC-RESUME-MARKER').length, 2)
  assert.match(contexts.at(-1)!, /练习轮次 1/)
})

test('preview and all model requests share masked input, including prior replies and tool arguments', async () => {
  const { previewInput } = await import('../src/ai/model-input.js')
  const calls: string[] = []
  const contact = 'a.test+one@example.test 138-0000-1234'
  const value = options((selected, context, flags) => {
    calls.push(JSON.stringify(context))
    if (calls.length > 1) return textStream(selected, '回答', flags)
    const stream = createAssistantMessageEventStream()
    const message = assistant(selected, [{ type: 'toolCall', id: 'lookup', name: 'search_materials', arguments: { query: contact } }], 'toolUse')
    queueMicrotask(() => {
      stream.push({ type: 'start', partial: message })
      stream.push({ type: 'done', reason: 'toolUse', message })
    })
    return stream
  })
  value.history = [{ role: 'user', content: contact, timestamp: Date.now() }, assistant(model, [{ type: 'text', text: contact }])]
  value.sources[0]!.pin.title = contact
  value.sources[0]!.text = '项目经历 ' + contact + '甲'.repeat(3000) + 'EXCLUDED'
  value.message = '请说明项目经历 ' + contact
  value.maskContacts = true
  value.sourceMode = 'excerpts'
  value.search = async query => {
    assert.equal(query, '[邮箱] [电话]')
    return [{ id: 'local', text: 'EXCLUDED', title: contact, documentId: 'alice', score: 1, source: { policyId: 'policy', generation: 1, basis: { contact }, evidence: { contact } } }]
  }
  const preview = previewInput(value)
  assert.doesNotMatch(JSON.stringify(preview), /138-0000|example.test|EXCLUDED/)
  assert.notEqual(preview.digest, previewInput({ ...value, sourceMode: 'full' }).digest)
  assert.notEqual(preview.digest, previewInput({ ...value, history: [] }).digest)
  const result = await runAgent(value)
  assert.equal(result.status, 'succeeded')
  assert.equal(calls.length, 2)
  for (const call of calls) {
    assert.doesNotMatch(call, /138-0000|example.test|EXCLUDED/)
    assert.ok(call.includes(preview.message))
    assert.ok(call.includes(preview.materials[0]!.text.slice(0, 100)))
  }
  assert.doesNotMatch(JSON.stringify(result.messages), /toolCall|toolResult/)
})

test('source checks inspect only selected IDs and reject changed versions, grants and generations', async () => {
  const { guardSources } = await import('../src/ai/sources.js')
  const { pin } = options(() => { throw new Error('no provider') }).sources[0]!
  const current = { ...pin, status: 'ready' }
  const rag = {
    selectedDocuments: async (ids: string[]) => { assert.deepEqual(ids, [pin.id]); return [current] },
    listDocuments: async () => { throw new Error('unexpected catalog read') },
  } as unknown as Parameters<typeof guardSources>[0]
  await guardSources(rag, [pin])
  for (const changed of [{ versionId: 'other' }, { policyId: 'other' }, { generation: 2 }, { status: 'failed' }]) {
    Object.assign(current, pin, changed)
    await assert.rejects(guardSources(rag, [pin]), { code: 'source_changed' })
  }
})
