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

test('real HTTP absolute-form and encoded export paths cannot skip authentication or user-scope checks', async () => {
  const names = ['DATABASE_URL', 'RAG_BASE_URL', 'APP_ENCRYPTION_KEY', 'APP_ORIGIN', 'PORT', 'HOST', 'DOTENV_CONFIG_QUIET'] as const
  const originalEnvironment = Object.fromEntries(names.map(name => [name, process.env[name]]))
  // Configure before importing createApp: this test must never contact the
  // developer's actual database/RAG or depend on an untracked .env file.
  Object.assign(process.env, { DATABASE_URL: 'postgresql://synthetic:synthetic@127.0.0.1:1/synthetic', RAG_BASE_URL: 'http://127.0.0.1:1', APP_ENCRYPTION_KEY: 'a7'.repeat(32), APP_ORIGIN: 'http://127.0.0.1:16200', PORT: '18100', HOST: '127.0.0.1', DOTENV_CONFIG_QUIET: 'true' })
  const originalMe = RagClient.prototype.me
  let nativeReads = 0
  RagClient.prototype.me = async () => { nativeReads += 1; return owner }
  const { createApp } = await import('../src/app.js')
  const app = await createApp()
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
    await app.close()
    for (const name of names) {
      if (originalEnvironment[name] === undefined) delete process.env[name]
      else process.env[name] = originalEnvironment[name]
    }
  }
})
