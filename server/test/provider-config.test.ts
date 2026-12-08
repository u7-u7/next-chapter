import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http'
import type { AddressInfo } from 'node:net'
import type { ProviderApi, ProviderDefinition } from '../../shared/contracts.js'
import { providerEndpoint } from '../../shared/provider-endpoints.js'
import { seal, unseal } from '../src/crypto.js'
import { connectionModel, modelCollection, selectedModel } from '../src/providers.js'
import { runAgent } from '../src/ai/runtime.js'
import { providerResponseError } from '../src/provider-errors.js'
import {
  creationFingerprint, customProviderId, decodeProviderConfig, encodeProviderConfig,
  mergeProviderUpdate, normalizeDefinition, optionalApiKey, providerConfigPrefix,
} from '../src/provider-config.js'

const id = 'custom-84f7cc5c-d2bf-40b9-b652-7b909576f668'
function definition(baseUrl = 'https://models.example.com/v1', api: ProviderApi = 'openai-completions'): ProviderDefinition {
  return { name: '我的连接', baseUrl, api, models: [{ id: 'test-model', name: '测试模型' }] }
}

test('custom configuration uses an unambiguous encrypted envelope and never mistakes a legacy ASCII Key for it', () => {
  const value = { ...definition(), apiKey: 'SYNTHETIC-KEY' }
  const plain = encodeProviderConfig(value)
  assert.ok(plain.startsWith(providerConfigPrefix))
  assert.match(providerConfigPrefix, /\n/)
  assert.throws(() => optionalApiKey(plain))
  assert.throws(() => decodeProviderConfig('SYNTHETIC-KEY'))
  const key = Buffer.alloc(32, 7)
  const ciphertext = seal(key, 'alice', id, 1, plain)
  assert.ok(!ciphertext.includes('SYNTHETIC-KEY'))
  assert.deepEqual(decodeProviderConfig(unseal(key, 'alice', id, 1, ciphertext)), value)
  assert.throws(() => unseal(key, 'bob', id, 1, ciphertext))
  assert.throws(() => unseal(key, 'alice', id, 2, ciphertext))
  const legacy = seal(key, 'alice', 'deepseek', 1, 'SYNTHETIC-LEGACY-KEY')
  assert.equal(optionalApiKey(unseal(key, 'alice', 'deepseek', 1, legacy)), 'SYNTHETIC-LEGACY-KEY')
})

test('blank edit keeps a saved Key, changing its destination requires a newly supplied Key, and cleared connections remain editable', () => {
  const current = { ...definition(), apiKey: 'SYNTHETIC-OLD' }
  assert.equal(mergeProviderUpdate(current, { ...definition(), name: '重命名' }, '').apiKey, current.apiKey)
  assert.throws(() => mergeProviderUpdate(current, definition('https://new.example.com/v1'), ''))
  assert.throws(() => mergeProviderUpdate(current, definition(undefined, 'openai-responses')))
  assert.equal(mergeProviderUpdate(current, definition('https://new.example.com/v1'), 'SYNTHETIC-NEW').apiKey, 'SYNTHETIC-NEW')
  const cleared = { ...definition() }
  assert.equal(mergeProviderUpdate(cleared, definition('https://new.example.com/v1')).apiKey, undefined)
  assert.equal(mergeProviderUpdate(cleared, definition('https://new.example.com/v1')).baseUrl, 'https://new.example.com/v1')
})

test('creation fingerprint binds the first definition and Key, while validation rejects ambiguous models and credentials in URLs', () => {
  const original = creationFingerprint(definition(), 'SYNTHETIC-ONE')
  assert.equal(original, creationFingerprint(definition('https://models.example.com/v1/'), 'SYNTHETIC-ONE'))
  assert.notEqual(original, creationFingerprint(definition(), 'SYNTHETIC-TWO'))
  assert.notEqual(original, creationFingerprint(definition('https://elsewhere.example/v1'), 'SYNTHETIC-ONE'))
  assert.throws(() => normalizeDefinition({ ...definition(), models: [] }))
  assert.throws(() => normalizeDefinition({ ...definition(), models: [...definition().models, ...definition().models] }))
  assert.throws(() => normalizeDefinition(definition('https://user:secret@models.example/v1')))
  assert.throws(() => normalizeDefinition(definition('https://models.example/v1?api_key=secret')))
  assert.throws(() => normalizeDefinition(definition('https://models.example\\evil')))
  assert.equal(customProviderId(id.slice(7)), id)
  assert.throws(() => customProviderId('not-a-uuid'))
})

test('the custom SDK provider has no ambient API Key fallback when an explicit personal Key is absent', async () => {
  const before = process.env.OPENAI_API_KEY
  process.env.OPENAI_API_KEY = 'SYNTHETIC-FORBIDDEN-AMBIENT'
  let calls = 0
  try {
    const model = connectionModel(id, definition(), 'test-model')
    const result = await modelCollection(model).streamSimple(model, { messages: [{ role: 'user', content: 'check', timestamp: Date.now() }] }, {
      fetch: async () => { calls += 1; throw new Error('must not reach network') }, maxRetries: 0,
    }).result()
    assert.equal(result.stopReason, 'error')
    assert.equal(calls, 0)
  } finally { if (before === undefined) delete process.env.OPENAI_API_KEY; else process.env.OPENAI_API_KEY = before }
})

test('known template protocol compatibility survives a proxy hostname without copying prices, headers or credentials', () => {
  const source = selectedModel('deepseek', 'deepseek-flash')
  const value: ProviderDefinition = { ...definition('https://proxy.example.com/v1'), templateId: 'deepseek', models: [{ id: 'deepseek-flash', name: '我的 Flash' }] }
  const custom = connectionModel(id, value, 'deepseek-flash')
  assert.deepEqual(custom.compat, source.compat)
  assert.notEqual(custom.compat, source.compat)
  assert.equal(custom.baseUrl, value.baseUrl)
  assert.equal(custom.headers, undefined)
  assert.deepEqual(custom.cost, { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 })
})

test('GLM inherits supported thinking levels while preserving the general API endpoint and explicit personal authentication', async () => {
  const value: ProviderDefinition = { ...definition('https://open.bigmodel.cn/api/paas/v4'), models: [{ id: 'glm-5.3-flash', name: '我的 GLM' }] }
  const model = connectionModel(id, value, 'glm-5.3-flash')
  assert.equal(model.reasoning, true)
  assert.equal(model.baseUrl, value.baseUrl)
  assert.equal(model.headers, undefined)
  assert.deepEqual(model.cost, { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 })
  const received: { url: string; auth: string | null; payload: Record<string, unknown> }[] = []
  let requestedReasoning: string | undefined
  const result = await runAgent({
    model, kind: 'chat', message: 'SYNTHETIC GLM CHECK', history: [], sources: [], controller: new AbortController(),
    timeoutMs: 5000, requestLimit: 1, maxTokens: 64,
    credential: async () => ({ apiKey: 'SYNTHETIC-GLM-KEY', revision: 1 }), reserve: async () => {},
    guard: async () => {}, progress: async () => {}, search: async () => [],
    stream: (selected, context, options) => {
      requestedReasoning = options?.reasoning
      return modelCollection(selected).streamSimple(selected, context, {
        ...options,
        fetch: async (input, init) => {
          const request = new Request(input, init)
          received.push({ url: request.url, auth: request.headers.get('authorization'), payload: JSON.parse(await request.text()) })
          return new Response(`data: ${JSON.stringify({ id: 'synthetic-glm', choices: [{ index: 0, delta: { content: 'OK' }, finish_reason: 'stop' }] })}\n\ndata: [DONE]\n\n`, { headers: { 'Content-Type': 'text/event-stream' } })
        },
      })
    },
  })
  assert.equal(result.status, 'succeeded')
  assert.equal(result.output, 'OK')
  assert.equal(requestedReasoning, 'low', 'the Agent runtime must preserve the model minimum when converting off to SDK options')
  assert.equal(received.length, 1)
  assert.equal(received[0]!.url, 'https://open.bigmodel.cn/api/paas/v4/chat/completions')
  assert.equal(received[0]!.auth, 'Bearer SYNTHETIC-GLM-KEY')
  assert.deepEqual(received[0]!.payload.thinking, { type: 'enabled', clear_thinking: false })
  assert.equal(received[0]!.payload.reasoning_effort, 'low', 'GLM models that cannot disable thinking must use their lowest supported level')
  assert.equal(received[0]!.payload.max_tokens, 64)
  assert.ok(!JSON.stringify(received[0]!.payload).includes('SYNTHETIC-GLM-KEY'))
  for (const baseUrl of ['https://proxy.example.com/v1', 'https://open.bigmodel.cn.example.com/api/paas/v4']) {
    const unrelated = connectionModel(id, { ...value, baseUrl }, 'glm-5.3-flash')
    assert.equal(unrelated.reasoning, false)
    assert.equal(unrelated.thinkingLevelMap, undefined)
  }
})

test('provider failures expose safe classifications without reflecting upstream messages or credentials', async () => {
  for (const [status, code] of [[400, 'provider_request'], [401, 'provider_auth'], [402, 'provider_balance'], [403, 'provider_permission'], [404, 'provider_not_found'], [429, 'provider_rate_limit'], [503, 'provider_service']] as const) {
    const response = new Response(JSON.stringify({ error: { code: 'unknown', message: 'SYNTHETIC-RAW-KEY private upstream data' } }), { status })
    const error = await providerResponseError(response, 'https://open.bigmodel.cn/api/paas/v4')
    assert.equal(error.code, code)
    assert.ok(!error.message.includes('SYNTHETIC'))
    assert.ok(!error.message.includes('private upstream data'))
  }
  const response = () => new Response(JSON.stringify({ error: { code: '1113', message: 'SYNTHETIC-RAW-KEY' } }), { status: 429 })
  const balance = await providerResponseError(response(), 'https://open.bigmodel.cn/api/paas/v4')
  assert.equal(balance.code, 'provider_balance')
  assert.match(balance.message, /Coding Plan/)
  assert.ok(!balance.message.includes('SYNTHETIC'))
  assert.equal((await providerResponseError(response(), 'https://other.example.com/v1')).code, 'provider_rate_limit', 'vendor-specific codes must not override another provider')
})

function event(response: ServerResponse, name: string | undefined, value: unknown) {
  if (name) response.write(`event: ${name}\n`)
  response.write(`data: ${JSON.stringify(value)}\n\n`)
}

function completions(response: ServerResponse) {
  event(response, undefined, { id: 'synthetic-response', object: 'chat.completion.chunk', model: 'test-model', choices: [{ index: 0, delta: { role: 'assistant', content: '协议正常' }, finish_reason: null }] })
  event(response, undefined, { id: 'synthetic-response', object: 'chat.completion.chunk', model: 'test-model', choices: [{ index: 0, delta: {}, finish_reason: 'stop' }], usage: { prompt_tokens: 5, completion_tokens: 2, total_tokens: 7 } })
  response.end('data: [DONE]\n\n')
}

function responses(response: ServerResponse) {
  const item = { id: 'msg_synthetic', type: 'message', status: 'completed', role: 'assistant', content: [{ type: 'output_text', text: '协议正常', annotations: [] }] }
  const completed = { id: 'resp_synthetic', object: 'response', status: 'completed', model: 'test-model', output: [item], usage: { input_tokens: 5, output_tokens: 2, total_tokens: 7, input_tokens_details: { cached_tokens: 0 } } }
  event(response, 'response.created', { type: 'response.created', response: { ...completed, status: 'in_progress', output: [] } })
  event(response, 'response.output_item.added', { type: 'response.output_item.added', output_index: 0, item: { ...item, status: 'in_progress', content: [] } })
  event(response, 'response.output_text.delta', { type: 'response.output_text.delta', output_index: 0, content_index: 0, delta: '协议正常' })
  event(response, 'response.output_item.done', { type: 'response.output_item.done', output_index: 0, item })
  event(response, 'response.completed', { type: 'response.completed', response: completed })
  response.end()
}

function anthropic(response: ServerResponse) {
  event(response, 'message_start', { type: 'message_start', message: { id: 'msg_synthetic', type: 'message', role: 'assistant', model: 'test-model', content: [], stop_reason: null, usage: { input_tokens: 5, output_tokens: 0 } } })
  event(response, 'content_block_start', { type: 'content_block_start', index: 0, content_block: { type: 'text', text: '' } })
  event(response, 'content_block_delta', { type: 'content_block_delta', index: 0, delta: { type: 'text_delta', text: '协议正常' } })
  event(response, 'content_block_stop', { type: 'content_block_stop', index: 0 })
  event(response, 'message_delta', { type: 'message_delta', delta: { stop_reason: 'end_turn', stop_sequence: null }, usage: { output_tokens: 2 } })
  event(response, 'message_stop', { type: 'message_stop' })
  response.end()
}

async function runConnection(value: ProviderDefinition, apiKey: string) {
  const model = connectionModel(id, value, 'test-model')
  let reserved = 0
  const result = await runAgent({
    model, kind: 'chat', message: 'SYNTHETIC PROTOCOL CHECK', sources: [], history: [], controller: new AbortController(),
    timeoutMs: 5000, requestLimit: 1, maxTokens: 64,
    credential: async () => ({ apiKey, revision: 1 }), reserve: async () => { reserved += 1 },
    guard: async () => {}, progress: async () => {}, search: async () => [],
  })
  return { ...result, reserved }
}

test('actual Pi SDK streams all three custom HTTP protocols through the bounded transport without sharing registries or leaking Keys', async () => {
  const original = { origin: process.env.APP_ORIGIN, host: process.env.HOST }
  process.env.APP_ORIGIN = 'http://127.0.0.1:16200'
  process.env.HOST = '127.0.0.1'
  const received: { path: string; auth?: string; apiKey?: string; body: string }[] = []
  let upgrades = 0
  const server = createServer(async (request: IncomingMessage, response: ServerResponse) => {
    const chunks: Buffer[] = []
    for await (const chunk of request) chunks.push(Buffer.from(chunk))
    received.push({ path: request.url ?? '', auth: request.headers.authorization, apiKey: typeof request.headers['x-api-key'] === 'string' ? request.headers['x-api-key'] : undefined, body: Buffer.concat(chunks).toString() })
    if (request.url?.startsWith('/rate-limited/')) {
      response.writeHead(429, { 'Content-Type': 'application/json' })
      response.end(JSON.stringify({ error: { message: 'SYNTHETIC-RAW-KEY private upstream data' } }))
      return
    }
    response.writeHead(200, { 'Content-Type': 'text/event-stream; charset=utf-8' })
    if (request.url?.endsWith('/chat/completions')) completions(response)
    else if (request.url?.endsWith('/responses')) responses(response)
    else anthropic(response)
  })
  server.on('upgrade', (_request, socket) => { upgrades += 1; socket.destroy() })
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
  const base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
  try {
    const protocols: ProviderApi[] = ['openai-completions', 'openai-responses', 'anthropic-messages']
    for (const api of protocols) {
      const value = definition(`${base}/${api}${api === 'anthropic-messages' ? '' : '/v1'}`, api)
      const key = `SYNTHETIC-${api}`
      const result = await runConnection(value, key)
      const diagnostic = result.messages.filter(message => message.role === 'assistant').map(message => message.role === 'assistant' ? message.errorMessage : undefined)
      assert.equal(result.status, 'succeeded', `${api}: ${result.error}; controlled SDK diagnostic=${JSON.stringify(diagnostic)}; received=${received.length}`)
      assert.equal(result.output, '协议正常')
      assert.equal(result.reserved, 1)
      assert.deepEqual(result.usage, { input: 5, output: 2, total: 7 })
      const request = received.at(-1)!
      const destination = new URL(request.path, base)
      assert.equal(destination.pathname, new URL(providerEndpoint(value.baseUrl, api, 'inference')).pathname)
      if (api === 'anthropic-messages') assert.equal(destination.search, '?beta=true')
      else assert.equal(destination.search, '')
      assert.ok(!request.body.includes(key), 'Key belongs in protocol authentication headers only')
      if (api === 'openai-completions') {
        const payload = JSON.parse(request.body)
        assert.equal(payload.max_tokens, 64, 'generic relay hostnames must use the compatible token-limit field')
        assert.equal(payload.max_completion_tokens, undefined)
        assert.equal(payload.store, undefined)
      }
      assert.equal(api === 'anthropic-messages' ? request.apiKey : request.auth, api === 'anthropic-messages' ? key : `Bearer ${key}`)
    }
    const alice = definition(`${base}/alice/v1`)
    const bob = definition(`${base}/bob/v1`)
    const a = connectionModel(id, alice, 'test-model')
    const b = connectionModel(id, bob, 'test-model')
    const registryA = modelCollection(a)
    modelCollection(b)
    assert.equal(registryA.getModel(id, 'test-model')?.baseUrl, alice.baseUrl)
    const results = await Promise.all([runConnection(alice, 'SYNTHETIC-ALICE'), runConnection(bob, 'SYNTHETIC-BOB')])
    assert.ok(results.every(result => result.status === 'succeeded'))
    assert.equal(received.find(request => request.path === '/alice/v1/chat/completions')?.auth, 'Bearer SYNTHETIC-ALICE')
    assert.equal(received.find(request => request.path === '/bob/v1/chat/completions')?.auth, 'Bearer SYNTHETIC-BOB')
    const rejected = await runConnection(definition(`${base}/rate-limited/v1`), 'SYNTHETIC-RATE-LIMIT-KEY')
    assert.equal(rejected.status, 'failed')
    assert.equal(rejected.reserved, 1)
    assert.match(rejected.error ?? '', /频率或配额/)
    assert.ok(!JSON.stringify(rejected).includes('SYNTHETIC-RAW-KEY'))
    assert.ok(!JSON.stringify(rejected).includes('private upstream data'))
    assert.equal(received.filter(request => request.path === '/rate-limited/v1/chat/completions').length, 1, 'a rejected billable request must not be retried')
    assert.equal(upgrades, 0, 'custom Responses must stay on HTTP SSE rather than opening WebSocket')
  } finally {
    if (original.origin === undefined) delete process.env.APP_ORIGIN; else process.env.APP_ORIGIN = original.origin
    if (original.host === undefined) delete process.env.HOST; else process.env.HOST = original.host
    server.closeAllConnections()
    await new Promise<void>(resolve => server.close(() => resolve()))
  }
})

test('explicit model discovery uses each protocol endpoint and never exposes a failed upstream response or ambient Key', async () => {
  const names = ['DATABASE_URL', 'RAG_BASE_URL', 'APP_ENCRYPTION_KEY', 'APP_ORIGIN', 'HOST', 'DOTENV_CONFIG_QUIET'] as const
  const before = Object.fromEntries(names.map(name => [name, process.env[name]]))
  Object.assign(process.env, { DATABASE_URL: 'postgresql://synthetic:synthetic@127.0.0.1:1/synthetic', RAG_BASE_URL: 'http://127.0.0.1:1', APP_ENCRYPTION_KEY: '17'.repeat(32), APP_ORIGIN: 'http://127.0.0.1:16200', HOST: '127.0.0.1', DOTENV_CONFIG_QUIET: 'true' })
  const requests: { path: string; bearer?: string; key?: string }[] = []
  const server = createServer((request, response) => {
    requests.push({ path: request.url ?? '', bearer: request.headers.authorization, key: typeof request.headers['x-api-key'] === 'string' ? request.headers['x-api-key'] : undefined })
    const failed = request.url?.startsWith('/reject/')
    response.writeHead(failed ? 401 : 200, { 'Content-Type': 'application/json' })
    response.end(JSON.stringify(failed ? { error: { message: 'SYNTHETIC-RAW-KEY invalid' } } : { data: [{ id: 'first', display_name: '第一个模型' }, { id: 'second', name: '第二个模型' }] }))
  })
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
  const base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
  const { discoverProviderModels } = await import('../src/settings.js')
  const { pool } = await import('../src/db.js')
  try {
    const result = await discoverProviderModels('synthetic-owner', { baseUrl: base + '/openai/v1', api: 'openai-completions', apiKey: 'SYNTHETIC-EXPLICIT' })
    assert.deepEqual(result.models, [{ id: 'first', name: '第一个模型' }, { id: 'second', name: '第二个模型' }])
    assert.equal(requests.at(-1)?.path, '/openai/v1/models')
    assert.equal(requests.at(-1)?.bearer, 'Bearer SYNTHETIC-EXPLICIT')
    await discoverProviderModels('synthetic-owner', { baseUrl: base + '/anthropic', api: 'anthropic-messages', apiKey: 'SYNTHETIC-ANTHROPIC' })
    assert.equal(requests.at(-1)?.path, '/anthropic/v1/models')
    assert.equal(requests.at(-1)?.key, 'SYNTHETIC-ANTHROPIC')
    assert.equal(requests.at(-1)?.bearer, undefined)
    await discoverProviderModels('synthetic-owner', { baseUrl: base + '/no-key/v1', api: 'openai-responses' })
    assert.equal(requests.at(-1)?.bearer, undefined)
    assert.equal(requests.at(-1)?.key, undefined)
    await assert.rejects(discoverProviderModels('synthetic-owner', { baseUrl: base + '/reject/v1', api: 'openai-completions', apiKey: 'SYNTHETIC-RAW-KEY' }), error => {
      assert.ok(error instanceof Error)
      assert.match(error.message, /手工填写模型/)
      assert.match(error.message, /Key.*正确、过期或已撤销/)
      assert.ok(!error.message.includes('SYNTHETIC-RAW-KEY'))
      return true
    })
  } finally {
    await pool.end()
    for (const name of names) { if (before[name] === undefined) delete process.env[name]; else process.env[name] = before[name] }
    server.closeAllConnections()
    await new Promise<void>(resolve => server.close(() => resolve()))
  }
})
