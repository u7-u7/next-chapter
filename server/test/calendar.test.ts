import assert from 'node:assert/strict'
import test from 'node:test'
import { emptyApplicationTracking } from '../../shared/application-tracker.js'
import { RagClient } from '../src/rag/client.js'

test('calendar links track reschedules without sharing notes, reject unauthenticated management and allow revocation', async t => {
  Object.assign(process.env, { DATABASE_URL: 'postgresql://localhost:1/synthetic', RAG_BASE_URL: 'http://127.0.0.1:1', APP_ENCRYPTION_KEY: 'ca'.repeat(32), DOTENV_CONFIG_QUIET: 'true' })
  const { createApp } = await import('../src/app.js')
  const { pool } = await import('../src/db.js')
  const { ApplicationStore } = await import('../src/store.js')
  const user = { id: 'synthetic', tenantId: 7, name: 'test', email: 'test@example.invalid' }
  const owner = '7:synthetic'
  t.mock.method(RagClient.prototype, 'me', async () => user)
  const app = await createApp()
  t.after(() => app.close())
  let hash = '', revision = 1
  t.mock.method(pool, 'query', async (sql: string, [arg, value]: string[]) => {
    if (sql.startsWith('SELECT owner')) return { rows: hash === arg ? [{ owner }] : [] }
    assert.equal(arg, owner)
    if (sql.startsWith('INSERT')) hash = value
    if (sql.startsWith('DELETE')) hash = ''
    return { rows: hash ? [{}] : [] }
  })
  t.mock.method(ApplicationStore.prototype, 'list', async (scope: string) => {
    assert.equal(scope, owner)
    return [{ id: 'job', company: '公司', role: '岗位', notes: 'PRIVATE', revision,
      tracking: { ...emptyApplicationTracking('saved'), firstInterviewAt: '2026-12-0' + revision + 'T10:00:00Z' } }]
  })
  const url = '/api/calendar/subscription'
  const headers = { cookie: 'chapter_session=synthetic', 'x-user-scope': owner }
  assert.equal((await app.inject({ method: 'POST', url })).statusCode, 401)
  const create = async () => (await app.inject({ method: 'POST', url, headers })).json().path as string
  const link = await create()
  assert.match(hash, /^[a-f0-9]{64}$/)
  const first = await app.inject(link)
  assert.equal(first.statusCode, 200)
  assert.doesNotMatch(first.body, /PRIVATE/)
  assert.match(first.body, /DTSTART:20261201T100000Z/)
  revision++
  const next = await app.inject(link)
  assert.match(next.body, /DTSTART:20261202T100000Z/)
  assert.match(next.body, /SEQUENCE:2/)
  assert.equal(next.body.match(/UID:.+/)?.[0], first.body.match(/UID:.+/)?.[0])
  const rotated = await create()
  assert.equal((await app.inject(link)).statusCode, 404)
  assert.equal((await app.inject(rotated)).statusCode, 200)
  assert.equal((await app.inject({ method: 'DELETE', url, headers })).statusCode, 204)
  assert.equal((await app.inject(rotated)).statusCode, 404)
})
