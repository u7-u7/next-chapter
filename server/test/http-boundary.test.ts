import assert from 'node:assert/strict'
import http from 'node:http'
import type { AddressInfo } from 'node:net'
import test from 'node:test'
import { RagClient } from '../src/rag/client.js'

interface HttpResult { status: number; type: string; body: string }
const owner = { id: '00000000-0000-4000-8000-000000000123', tenantId: 7, name: 'SYNTHETIC', email: 'synthetic@example.invalid' }
const scope = `${owner.tenantId}:${owner.id}`
const body = JSON.stringify({ title: 'SYNTHETIC export', content: 'SYNTHETIC caller-supplied text', templateId: 'plain-paper', format: 'md' })

async function rawRequest(port: number, path: string, headers: Record<string, string> = {}): Promise<HttpResult> {
  return new Promise((resolve, reject) => {
    const request = http.request({ hostname: '127.0.0.1', port, method: 'POST', path,
      headers: { Host: `127.0.0.1:${port}`, 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body), Connection: 'close', ...headers },
    }, response => {
      const chunks: Buffer[] = []
      response.on('data', chunk => chunks.push(Buffer.from(chunk)))
      response.on('error', reject)
      response.on('end', () => resolve({ status: response.statusCode ?? 0, type: String(response.headers['content-type'] ?? ''), body: Buffer.concat(chunks).toString() }))
    })
    request.on('error', reject)
    request.setTimeout(3000, () => request.destroy(new Error('Controlled HTTP boundary request timed out')))
    request.end(body)
  })
}

const names = ['DATABASE_URL', 'RAG_BASE_URL', 'APP_ENCRYPTION_KEY', 'APP_ORIGIN', 'PORT', 'HOST', 'DOTENV_CONFIG_QUIET'] as const
const originalEnvironment = Object.fromEntries(names.map(name => [name, process.env[name]]))
// Configure before importing createApp: this test must never contact the
// developer's actual database/RAG or depend on an untracked .env file.
Object.assign(process.env, { DATABASE_URL: 'postgresql://synthetic:synthetic@127.0.0.1:1/synthetic', RAG_BASE_URL: 'http://127.0.0.1:1', APP_ENCRYPTION_KEY: 'a7'.repeat(32), APP_ORIGIN: 'http://127.0.0.1:16200', PORT: '18100', HOST: '127.0.0.1', DOTENV_CONFIG_QUIET: 'true' })
const { createApp, allowedOrigins } = await import('../src/app.js')
const { siteOrigin } = await import('../src/config.js')
const app = await createApp()
test.after(async () => {
  await app.close()
  for (const name of names) {
    if (originalEnvironment[name] === undefined) delete process.env[name]
    else process.env[name] = originalEnvironment[name]
  }
})

test('HTTPS deployments trust only their configured origin and local aliases follow the configured port', () => {
  const origin = siteOrigin('https://Jobs.Example.org:443/')
  assert.equal(origin, 'https://jobs.example.org')
  assert.deepEqual([...allowedOrigins(origin, 18100)], [origin])
  const local = allowedOrigins(siteOrigin('http://127.0.0.1:16212'), 18100)
  assert.ok(local.has('http://localhost:16212') && local.has('http://[::1]:16212'))
  assert.ok(!local.has('http://127.0.0.1:16200'))
  for (const value of ['http://jobs.example.org', 'https://jobs.example.org/path', 'https://a@jobs.example.org',
    'https://jobs.example.org#x', 'https://jobs.example.org?q=x', 'ftp://localhost', 'https://example.org:0']) {
    assert.throws(() => siteOrigin(value))
  }
})

test('readiness includes dependency failures and browser policies also apply to rejected requests', async () => {
  assert.equal((await app.inject({ url: '/health' })).statusCode, 200)
  const ready = await app.inject({ url: '/ready' })
  assert.equal(ready.statusCode, 503)
  assert.deepEqual(ready.json(), { ready: false, database: false, materials: false })
  const response = await app.inject({ method: 'POST', url: '/api/auth/login', headers: { 'sec-fetch-site': 'cross-site' } })
  assert.equal(response.statusCode, 403)
  assert.equal(response.json().error.code, 'origin_rejected')
  assert.match(String(response.headers['content-security-policy']), /frame-ancestors 'self'/)
  assert.equal(response.headers['referrer-policy'], 'no-referrer')
  assert.equal(response.headers['x-content-type-options'], 'nosniff')
  assert.equal(response.headers['strict-transport-security'], undefined)
  const malformed = await app.inject({ method: 'POST', url: '/api/auth/login', headers: { 'content-type': 'application/json' }, payload: '{"password":"PRIVATE-TEST"' })
  assert.equal(malformed.statusCode, 400)
  assert.doesNotMatch(malformed.body, /PRIVATE-TEST/)
})

test('real HTTP absolute-form and encoded export paths cannot skip authentication or user-scope checks', async () => {
  const originalMe = RagClient.prototype.me
  let nativeReads = 0
  RagClient.prototype.me = async () => { nativeReads += 1; return owner }
  try {
    await app.listen({ host: '127.0.0.1', port: 0 })
    const port = (app.server.address() as AddressInfo).port
    const paths = ['/api/resume/export', `http://127.0.0.1:${port}/api/resume/export`, 'http://absolute.example.invalid/api/resume/export']
    for (const path of paths) {
      const result = await rawRequest(port, path)
      assert.equal(result.status, 401, `unauthenticated ${path} must be rejected before export`)
      assert.match(result.type, /application\/json/)
      assert.ok(!result.body.includes('SYNTHETIC caller-supplied text'))
    }
    for (const path of ['/%61pi/resume/export', '/api/resume/%65xport', 'http://absolute.example.invalid/%61pi/resume/export', '/api/auth/../resume/export']) {
      const result = await rawRequest(port, path)
      assert.ok([401, 404].includes(result.status), `encoded/noncanonical path must be private or unmatched, not exported: ${path}`)
    }
    assert.equal(nativeReads, 0, 'missing cookies must be denied before native identity or data access')
    for (const path of paths) {
      const result = await rawRequest(port, path, { Cookie: 'chapter_session=SYNTHETIC-SESSION', 'X-User-Scope': 'wrong-user-scope' })
      assert.equal(result.status, 409, 'an authenticated absolute-form request still needs the intended user scope')
    }
    const allowed = await rawRequest(port, paths[1]!, { Cookie: 'chapter_session=SYNTHETIC-SESSION', 'X-User-Scope': scope })
    assert.equal(allowed.status, 200)
    assert.match(allowed.type, /text\/markdown/)
    assert.equal(allowed.body, 'SYNTHETIC caller-supplied text')
  } finally {
    RagClient.prototype.me = originalMe
    app.server.closeAllConnections()
  }
})

test('auth rejects foreign origins and clears cookies even if revocation is unavailable', async t => {
  const { RagError } = await import('../src/rag/client.js')
  const cookie = 'chapter_session=synthetic'
  let status = 204
  const calls: [string, string | undefined, string | null][] = []
  t.mock.method(globalThis, 'fetch', async (url: string, options: RequestInit) => {
    calls.push([url, options.method, new Headers(options.headers).get('authorization')])
    if (!status) throw new Error('offline')
    return new Response(null, { status })
  })
  for (const route of ['login', 'register', 'logout']) {
    const result = await app.inject({ method: 'POST', url: '/api/auth/' + route, headers: { cookie, origin: 'https://foreign.invalid' } })
    assert.equal(result.statusCode, 403); assert.equal(result.headers['set-cookie'], undefined)
  }
  const logout = (headers: Record<string, string>) => app.inject({ method: 'POST', url: '/api/auth/logout', headers })
  assert.equal((await logout({})).statusCode, 204); assert.equal(calls.length, 0)
  for (status of [204, 401, 403, 404, 0]) {
    const result = await logout({ cookie, origin: 'http://127.0.0.1:16200' })
    assert.equal(result.statusCode, 204)
    assert.match(String(result.headers['set-cookie']), /chapter_session=;.*Path=\/.*HttpOnly.*SameSite=Strict/)
    assert.deepEqual(calls.pop(), ['http://127.0.0.1:1/api/v1/auth/logout', 'POST', 'Bearer synthetic'])
  }
  t.mock.method(RagClient.prototype, 'me', async () => { throw new RagError('expired', 401) })
  const expired = await app.inject({ url: '/api/auth/me', headers: { cookie } })
  assert.match(String(expired.headers['set-cookie']), /Path=\/.*HttpOnly.*SameSite=Strict/)
})

test('document endpoints reject empty files and malformed XML before upload and trim titles', async t => {
  t.mock.method(RagClient.prototype, 'me', async () => owner)
  const uploads = t.mock.method(RagClient.prototype, 'uploadResume', async (_file: Blob, title: string) => ({ title }))
  const headers = { cookie: 'chapter_session=synthetic', 'x-user-scope': scope }
  for (const text of ['x\ufffe', 'x\ud800', 'x\r'.repeat(2000)]) {
    const result = await app.inject({ method: 'POST', url: '/api/document-text?kind=resume', headers,
      payload: { title: 'test', requestKey: owner.id, confirmIndex: true, text } })
    assert.equal(result.statusCode, 422)
  }
  const upload = (data: string, title: string) => app.inject({ method: 'POST', url: '/api/documents',
    headers: { ...headers, 'content-type': 'multipart/form-data; boundary=test' },
    payload: '--test\r\nContent-Disposition: form-data; name="title"\r\n\r\n' + title +
      '\r\n--test\r\nContent-Disposition: form-data; name="file"; filename="resume.pdf"\r\nContent-Type: application/pdf\r\n\r\n' + data + '\r\n--test--\r\n' })
  assert.equal((await upload('', 'empty')).statusCode, 422)
  assert.equal(uploads.mock.callCount(), 0)
  assert.equal((await upload('pdf', '  ')).json().title, 'resume.pdf')
  assert.equal((await upload('pdf', '  trimmed  ')).json().title, 'trimmed')
})

test('failed rollback discards the connection without masking the original error', async t => {
  const { pool, transaction } = await import('../src/db.js')
  const { inTransaction } = await import('../src/opportunities/store.js')
  const released: boolean[] = []
  const client = {
    async query(sql: string) {
      if (sql === 'ROLLBACK') throw new Error('broken connection')
      return { rows: [], rowCount: 0 }
    },
    release(destroy = false) { released.push(destroy) },
  }
  t.mock.method(pool, 'connect', async () => client)
  const original = new Error('work failed')
  const fail = async () => { throw original }
  await assert.rejects(transaction(fail), error => error === original)
  await assert.rejects(inTransaction(pool, fail), error => error === original)
  assert.deepEqual(released, [true, true])
})

test('catalog shutdown drains the in-flight tick before earlier close hooks run', async t => {
  const { default: Fastify } = await import('fastify')
  const { startCatalogSync } = await import('../src/opportunities/schedule.js')
  const { pool } = await import('../src/db.js')
  const server = Fastify(), events: string[] = []
  let started!: () => void, resume!: () => void
  const running = new Promise<void>(resolve => { started = resolve })
  const gate = new Promise<void>(resolve => { resume = resolve })
  t.mock.method(pool, 'query', async () => {
    started(); await gate; events.push('finished')
    return { rows: [{ id: 'demo' }] }
  })
  server.addHook('onClose', async () => { events.push('closed') })
  const previous = process.env
  try {
    process.env = { ...previous, JOB_SYNC_HOURS: '1', JOB_SYNC_SOURCES: 'demo' }
    startCatalogSync(server)
  } finally { process.env = previous }
  await server.listen({ host: '127.0.0.1', port: 0 })
  await running
  const closing = server.close()
  await new Promise(resolve => setImmediate(resolve))
  resume(); await closing
  assert.deepEqual(events, ['finished', 'closed'])
})
