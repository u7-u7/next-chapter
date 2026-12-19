import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { createServer, type RequestListener } from 'node:http'
import type { AddressInfo } from 'node:net'
import { gzipSync } from 'node:zlib'
import { createProviderFetch, providerAddressAllowed, validateProviderUrl } from '../src/provider-transport.js'

async function fixture(t: TestContext, handler: RequestListener) {
  const server = createServer(handler)
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
  t.after(async () => { server.closeAllConnections(); await new Promise<void>(resolve => server.close(() => resolve())) })
  return `http://127.0.0.1:${(server.address() as AddressInfo).port}`
}

test('custom endpoints reject credential URLs, metadata, non-HTTP and public cleartext', () => {
  for (const url of ['file:///etc/passwd', 'https://user:secret@example.com/v1', 'https://example.com/v1?key=secret', 'https://example.com/#secret', 'http://example.com/v1', 'https://169.254.169.254/latest', 'https://[::ffff:7f00:1]/v1']) assert.throws(() => validateProviderUrl(url, {}))
  assert.equal(validateProviderUrl('http://127.0.0.1:11434/v1', { allowLoopback: true }).port, '11434')
  assert.equal(providerAddressAllowed('8.8.8.8'), true)
  assert.equal(providerAddressAllowed('2606:4700:4700::1111'), true)
  for (const address of ['10.0.0.1', '192.168.1.1', '127.0.0.1', '::1', '::ffff:192.168.1.1', 'fc00::1']) assert.equal(providerAddressAllowed(address), false, address)
  for (const address of ['169.254.169.254', '100.100.100.200', 'fe80::1', '::', '2001:db8::1']) assert.equal(providerAddressAllowed(address, { allowPrivateNetwork: true }), false, address)
})
test('a public hostname resolving partly into a private network is blocked before connecting', async () => {
  const guarded = createProviderFetch({ lookup: async () => [{ address: '8.8.8.8', family: 4 }, { address: '127.0.0.1', family: 4 }] })
  await assert.rejects(guarded('https://models.example.test/v1/models'), /不允许的网络位置/)
})
test('pinned DNS preserves the selected hostname and JSON authentication without forwarding cookies', async t => {
  let observed: { host?: string; authorization?: string; cookie?: string; body?: string } = {}
  const base = await fixture(t, async (request, response) => {
    let body = ''; for await (const chunk of request) body += chunk
    observed = { host: request.headers.host, authorization: request.headers.authorization, cookie: request.headers.cookie, body }
    response.setHeader('Content-Type', 'application/json'); response.end('{"data":[{"id":"my-model"}]}')
  })
  const url = new URL(base); url.hostname = 'models.example.test'
  let lookups = 0
  const guarded = createProviderFetch({ allowPrivateNetwork: true, lookup: async () => { lookups++; return [{ address: '127.0.0.1', family: 4 }] } })
  const result = await guarded(url + 'v1/models', { method: 'POST', headers: { Authorization: 'Bearer SYNTHETIC-KEY', Cookie: 'portal-session=must-not-forward', 'Content-Type': 'application/json' }, body: '{"model":"my-model"}' })
  assert.equal((await result.json()).data[0].id, 'my-model')
  assert.equal(lookups, 1)
  assert.equal(observed.host, url.host)
  assert.equal(observed.authorization, 'Bearer SYNTHETIC-KEY')
  assert.equal(observed.cookie, undefined)
  assert.equal(observed.body, '{"model":"my-model"}')
})
test('redirects never forward a personal credential to another endpoint', async t => {
  let destinationRequests = 0
  const destination = await fixture(t, (_request, response) => { destinationRequests++; response.end('unexpected') })
  const original = await fixture(t, (_request, response) => { response.writeHead(302, { Location: destination + '/models' }); response.end() })
  await assert.rejects(createProviderFetch({ allowLoopback: true })(original + '/models'), /发生跳转/)
  assert.equal(destinationRequests, 0)
})
test('provider streaming bodies preserve deltas and support cancellation', async t => {
  const base = await fixture(t, (_request, response) => { response.writeHead(200, { 'Content-Type': 'text/event-stream' }); response.write('data: first\n\n') })
  const controller = new AbortController()
  const response = await createProviderFetch({ allowLoopback: true })(base + '/stream', { signal: controller.signal })
  const reader = response.body!.getReader()
  const first = await reader.read(); assert.match(new TextDecoder().decode(first.value), /first/)
  controller.abort()
  await assert.rejects(reader.read())
})
test('compressed responses are decoded and decompressed size is bounded', async t => {
  const base = await fixture(t, (_request, response) => { response.setHeader('Content-Encoding', 'gzip'); response.end(gzipSync('x'.repeat(1024))) })
  const small = await createProviderFetch({ allowLoopback: true, maxResponseBytes: 16 })(base)
  await assert.rejects(small.text(), /返回内容过大/)
  const full = await createProviderFetch({ allowLoopback: true, maxResponseBytes: 2048 })(base)
  assert.equal((await full.text()).length, 1024)
  assert.equal(full.headers.get('content-encoding'), null)
})
test('DNS resolution is cancellable and private-network opt-in does not permit public HTTP', async () => {
  const controller = new AbortController()
  const pending = createProviderFetch({ lookup: () => new Promise(() => {}) })('https://models.example.test', { signal: controller.signal })
  controller.abort()
  await assert.rejects(pending, { name: 'AbortError' })
  await assert.rejects(createProviderFetch({ allowPrivateNetwork: true, lookup: async () => [{ address: '8.8.8.8', family: 4 }] })('http://models.example.test'), /使用 HTTPS/)
})
test('only the exact SDK Anthropic beta flag is accepted while saved Base URLs stay query-free', async t => {
  let path = ''
  const base = await fixture(t, (request, response) => { path = request.url || ''; response.end('ok') })
  const guarded = createProviderFetch({ allowLoopback: true })
  const result = await guarded(base + '/prefix/v1/messages?beta=true', { method: 'POST', body: '{}' })
  assert.equal(await result.text(), 'ok')
  assert.equal(path, '/prefix/v1/messages?beta=true')
  assert.throws(() => validateProviderUrl(base + '/v1/messages?beta=true', { allowLoopback: true }))
  for (const path of ['/v1/messages?beta=true&api_key=secret', '/models?beta=true', '/v1/messages?beta=false']) await assert.rejects(guarded(base + path, { method: 'POST' }))
})

test('implicit app origin permits local models only on loopback deployments', () => {
  const saved = { ...process.env }
  try {
    delete process.env.APP_ORIGIN
    delete process.env.CUSTOM_PROVIDER_ALLOW_PRIVATE_NETWORK
    process.env.HOST = '127.0.0.1'
    const local = 'http://127.0.0.1:11434/v1'
    assert.equal(validateProviderUrl(local).href, local)
    process.env.APP_ORIGIN = ''
    assert.equal(validateProviderUrl(local).href, local)
    process.env.HOST = '0.0.0.0'
    assert.throws(() => validateProviderUrl(local))
  } finally {
    for (const key of ['APP_ORIGIN', 'HOST', 'CUSTOM_PROVIDER_ALLOW_PRIVATE_NETWORK']) {
      if (saved[key] === undefined) delete process.env[key]
      else process.env[key] = saved[key]
    }
  }
})
