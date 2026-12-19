import assert from 'node:assert/strict'
import test from 'node:test'
import { randomUUID } from 'node:crypto'
import type pg from 'pg'
import { emptyApplicationTracking, type ApplicationTracking, type ApplicationStatus } from '../../shared/application-tracker.js'
import type { OpportunityDatabase } from '../src/opportunities/store.js'
import { AppError } from '../src/errors.js'
import { withJobDocumentLock, clearJobDocumentReferences } from '../src/opportunities/join.js'

// Import the production store only after synthetic configuration, never the developer's actual .env connection.
Object.assign(process.env, { DATABASE_URL: 'postgresql://synthetic:synthetic@127.0.0.1:1/synthetic', RAG_BASE_URL: 'http://127.0.0.1:1', APP_ENCRYPTION_KEY: 'ca'.repeat(32), DOTENV_CONFIG_QUIET: 'true' })
const { ApplicationStore, applicationInputSchema } = await import('../src/store.js')
interface Row {
  id: string; request_key?: string | null; owner: string; company: string; role: string; status: ApplicationStatus; notes: string; next_at: Date | null
  tracking: Partial<ApplicationTracking>; revision: number; created_at: Date; updated_at: Date
}
interface Bookmark { owner: string; applicationId: string; snapshot: Record<string, unknown>; opportunityId: string; documentId: string | null }
const payload = (status: ApplicationStatus = 'saved') => ({ company: '合成公司', role: '合成研发', status, notes: '手工记录', nextAt: null })
const fixture = (owner = 'owner-A', tracking: Partial<ApplicationTracking> = {}): Row => ({ id: randomUUID(), owner, ...payload(), next_at: null, tracking, revision: 1, created_at: new Date('2026-12-01T00:00:00Z'), updated_at: new Date('2026-12-01T00:00:00Z') })

class MemoryApplications implements OpportunityDatabase {
  drafts = new Map<string, { owner: string; title: string; content: string; template_id: string; resume_id: string; revision: number }>()
  rows = new Map<string, Row>()
  bookmarks: Bookmark[] = []
  calls: { sql: string; values: unknown[] }[] = []
  beforeUpdate?: () => void
  private lockTails = new Map<string, Promise<void>>()
  async connect() {
    const releases: Array<() => void> = []
    const release = () => { for (const finish of releases.splice(0)) finish() }
    return {
      query: async <Result extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values: unknown[] = []) => {
        if (sql.includes('pg_advisory_xact_lock')) {
          const key = String(values[0]), prior = this.lockTails.get(key) ?? Promise.resolve()
          let finish = () => {}
          const tail = new Promise<void>(resolve => { finish = resolve }); this.lockTails.set(key, tail)
          await prior
          releases.push(() => { finish(); if (this.lockTails.get(key) === tail) this.lockTails.delete(key) })
          this.calls.push({ sql, values }); return { rows: [] as Result[], rowCount: 0 }
        }
        if (['BEGIN', 'COMMIT', 'ROLLBACK'].includes(sql)) {
          if (sql !== 'BEGIN') release()
          this.calls.push({ sql, values }); return { rows: [] as Result[], rowCount: 0 }
        }
        return this.query<Result>(sql, values)
      }, release,
    }
  }
  add(row: Row) { this.rows.set(row.id, row); return row }
  async query<Result extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values: unknown[] = []) {
    this.calls.push({ sql, values }); let rows: object[] = []
    if (sql.startsWith('SELECT a.')) {
      assert.match(sql, /b.owner=a.owner AND b.application_id=a.id/)
      assert.match(sql, /WHERE a.owner=\$1/)
      const owned = [...this.rows.values()].filter(row => row.owner === values[0] && (!values[1] || (row.request_key ?? row.id) === values[1]))
      const limit = /ORDER BY a.updated_at[^]*LIMIT (\d+)/.exec(sql)
      for (const row of limit ? owned.slice(0, Number(limit[1])) : owned) {
        const bookmark = this.bookmarks.find(item => item.owner === row.owner && item.applicationId === row.id)
        const tracking = { ...row.tracking }
        if (sql.includes("a.tracking - 'submission'")) {
          tracking.hasSubmission = !!tracking.submission; delete tracking.submission
          if (sql.includes("- 'jdText'")) { delete tracking.jdText; delete tracking.interviewReview }
        }
        rows.push({ ...row, tracking, origin_record: bookmark ? { opportunity_id: bookmark.opportunityId, document_id: bookmark.documentId, imported_snapshot: bookmark.snapshot, source_url: 'https://example.org/current-r2', source_link_kind: 'detail' } : null })
      }
    } else if (sql.includes('FROM job_assistant.template_drafts')) {
      assert.match(sql, /WHERE owner=\$1 AND id=\$2/)
      const draft = this.drafts.get(String(values[1]))
      if (draft?.owner === values[0] && draft) rows.push(draft)
    } else if (sql.startsWith('INSERT INTO job_assistant.applications')) {
      const id = String(values[1])
      assert.match(sql, /ON CONFLICT\(owner,request_key\) WHERE request_key IS NOT NULL DO NOTHING/)
      if (!values[8] || ![...this.rows.values()].some(row => row.owner === values[0] && row.request_key === values[8])) {
        this.add({ ...fixture(String(values[0])), id, request_key: values[8] as string | null, company: String(values[2]), role: String(values[3]), status: values[4] as ApplicationStatus, notes: String(values[5]), next_at: values[6] ? new Date(String(values[6])) : null, tracking: JSON.parse(String(values[7])) })
        rows = [{ id }]
      }
    } else if (sql.startsWith('UPDATE job_assistant.applications') && sql.includes('tracking=jsonb_set')) {
      assert.match(sql, /WHERE owner=\$1 AND tracking->>'jdDocumentId'=\$2/)
      for (const row of this.rows.values()) if (row.owner === values[0] && row.tracking.jdDocumentId === values[1]) {
        row.tracking.jdDocumentId = null; row.revision++; rows.push({ id: row.id })
      }
    } else if (sql.startsWith('UPDATE job_assistant.applications')) {
      this.beforeUpdate?.(); this.beforeUpdate = undefined
      assert.match(sql, /WHERE owner=\$1 AND id=\$2 AND revision=\$9/)
      const row = this.rows.get(String(values[1]))
      if (row && row.owner === values[0] && row.revision === values[8]) {
        Object.assign(row, { company: values[2], role: values[3], status: values[4], notes: values[5], next_at: values[6] ? new Date(String(values[6])) : null, tracking: JSON.parse(String(values[7])), revision: row.revision + 1 })
        rows = [{ id: row.id }]
      }
    } else if (sql.startsWith('DELETE FROM job_assistant.applications')) {
      const row = [...this.rows.values()].find(item => item.owner === values[0] && (item.request_key ?? item.id) === values[1])
      assert.match(sql, /AND revision=\$3/)
      if (row && row.owner === values[0] && row.revision === values[2]) { this.rows.delete(row.id); rows = [{ id: row.id }] }
    } else throw new Error('Unexpected application query')
    return { rows: structuredClone(rows) as Result[], rowCount: rows.length }
  }
}

test('tracking validation rejects unsafe links, nonexistent dates, invalid timestamps and forged readonly origin', () => {
  for (const tracking of [{ announcementUrl: 'javascript:alert(1)' }, { applyUrl: 'https://secret@example.org/path' }, { announcementUrl: 'https://example.org/\npath' },
    { deadlineOn: '2026-02-30' }, { opensOn: 'not-a-date' }, { appliedAt: '2026-12-03' }, { jdDocumentId: 'not-a-uuid' }, { jdText: 'x'.repeat(20001) }, { locations: ['x'.repeat(121)] }]) {
    assert.equal(applicationInputSchema.safeParse({ ...payload(), tracking }).success, false)
  }
  assert.equal(applicationInputSchema.safeParse({ ...payload(), origin: { opportunityId: randomUUID() } }).success, false)
  const valid = applicationInputSchema.parse({ ...payload(), tracking: { deadlineOn: '2028-02-29', appliedAt: '2026-12-03T09:00:00+08:00', applyUrl: 'http://example.org/apply' } })
  assert.equal(valid.tracking?.deadlineOn, '2028-02-29')
})

test('old rows hydrate only their own frozen source metadata and never manufacture deadline or applied time', async () => {
  const database = new MemoryApplications(), row = database.add(fixture()), store = new ApplicationStore(database)
  database.bookmarks = [{ owner: 'owner-B', applicationId: row.id, opportunityId: 'foreign-source', documentId: 'foreign-doc', snapshot: { sourceUrl: 'https://foreign.example.invalid' } },
    { owner: 'owner-A', applicationId: row.id, opportunityId: 'own-source', documentId: 'own-doc', snapshot: { sourceUrl: 'https://example.org/frozen-r1', text: '原始岗位名称：旧岗位\n官方岗位列表入口（不代表单条岗位详情）：https://example.org/frozen-r1\n国家：CN\n地点：Beijing / Shanghai\n招聘类型：校招\n学历：本科\n薪资：20k\n发布于：2026-01-01\n\n岗位描述\n截止日期：正文中的未知说明' } }]
  const result = await store.get('owner-A', row.id)
  assert.deepEqual(result.tracking.locations, ['北京', '上海']); assert.equal(result.tracking.recruitmentType, '校招'); assert.equal(result.tracking.education, '本科')
  assert.equal(result.tracking.salary, '20k'); assert.equal(result.tracking.deadlineOn, null); assert.equal(result.tracking.appliedAt, null)
  assert.equal(result.tracking.jdText, '截止日期：正文中的未知说明')
  assert.equal(result.origin?.opportunityId, 'own-source'); assert.equal(result.origin?.sourceUrl, 'https://example.org/frozen-r1'); assert.equal(result.origin?.sourceLinkKind, 'board')
  row.tracking = { salary: '', jdText: '', locations: [] }
  const cleared = await store.get('owner-A', row.id)
  assert.equal(cleared.tracking.salary, ''); assert.equal(cleared.tracking.jdText, ''); assert.deepEqual(cleared.tracking.locations, [])
  await assert.rejects(() => store.get('owner-B', row.id), error => error instanceof AppError && error.status === 404)
})

test('legacy PUT preserves detailed progress and new manual fields; crossing coarse state synchronizes progress', async () => {
  const database = new MemoryApplications(), row = database.add(fixture('owner-A', { ...emptyApplicationTracking('interview'), progress: 'second_interview', salary: '手填薪资', deadlineOn: '2027-01-02', jdDocumentId: randomUUID() }))
  row.status = 'interview'; const store = new ApplicationStore(database)
  const legacy = await store.save('owner-A', { ...payload('interview'), notes: '旧客户端改备注' }, row.id, 1)
  assert.equal(legacy.tracking.progress, 'second_interview'); assert.equal(legacy.tracking.salary, '手填薪资'); assert.equal(legacy.tracking.deadlineOn, '2027-01-02')
  const changed = await store.save('owner-A', payload('applied'), row.id, 2)
  assert.equal(changed.status, 'applied'); assert.equal(changed.tracking.progress, 'applied'); assert.equal(changed.tracking.salary, '手填薪资')
  const finer = await store.save('owner-A', { ...payload('saved'), tracking: { progress: 'hr_interview' } }, row.id, 3)
  assert.equal(finer.status, 'interview'); assert.equal(finer.tracking.progress, 'hr_interview')
})

test('create clientId retries reuse current owned record without overwriting stage and never read another owner', async () => {
  const database = new MemoryApplications(), store = new ApplicationStore(database), clientId = randomUUID()
  const [first, repeated] = await Promise.all([store.save('owner-A', { ...payload(), clientId }), store.save('owner-A', { ...payload(), clientId })])
  assert.equal(first.id, repeated.id); assert.equal(database.rows.size, 1)
  await store.save('owner-A', { ...payload('offer'), notes: 'Offer人工备注', tracking: { progress: 'verbal_offer' } }, clientId, 1)
  const lateRetry = await store.save('owner-A', { ...payload(), clientId })
  assert.equal(lateRetry.status, 'offer'); assert.equal(lateRetry.notes, 'Offer人工备注'); assert.equal(lateRetry.tracking.progress, 'verbal_offer'); assert.equal(lateRetry.revision, 2)
  await assert.rejects(() => store.delete('owner-B', clientId, 2), error => error instanceof AppError && error.status === 404)
  const other = await store.save('owner-B', { ...payload(), clientId })
  assert.equal(other.status, 'saved'); assert.equal(other.id, clientId)
  assert.equal(database.rows.size, 2); assert.equal(database.rows.has(clientId), false)
  assert.equal((await store.get('owner-A', clientId)).status, 'offer')
  const legacy = database.add(fixture())
  assert.equal((await store.save('owner-A', { ...payload('offer'), clientId: legacy.id })).status, 'saved')
})

test('only explicit new JD associations are verified, invalid ownership leaves the record untouched', async () => {
  const database = new MemoryApplications(), oldId = randomUUID(), newId = randomUUID(), row = database.add(fixture('owner-A', { ...emptyApplicationTracking(), jdDocumentId: oldId })), store = new ApplicationStore(database)
  const reads: string[] = [], verify = async (id: string) => { reads.push(id) }
  await store.save('owner-A', { ...payload(), tracking: { jdDocumentId: oldId, salary: '更新薪资' } }, row.id, 1, verify)
  assert.deepEqual(reads, [])
  await assert.rejects(() => store.save('owner-A', { ...payload(), tracking: { jdDocumentId: newId } }, row.id, 2, async () => { throw new AppError(404, 'not_found', 'synthetic') }))
  assert.equal(row.revision, 2); assert.equal(row.tracking.jdDocumentId, oldId)
  await store.save('owner-A', { ...payload(), tracking: { jdDocumentId: newId } }, row.id, 2, verify)
  assert.deepEqual(reads, [newId]); assert.equal(row.tracking.salary, '更新薪资')
})

test('full management reads are not truncated and document deletion clears only matching owned references with revision conflict protection', async () => {
  const database = new MemoryApplications(), store = new ApplicationStore(database), documentId = randomUUID()
  for (let i = 0; i < 1005; i++) database.add(fixture())
  const own = [...database.rows.values()][0]; assert.ok(own); own.tracking.jdDocumentId = documentId
  const other = database.add(fixture('owner-B', { jdDocumentId: documentId }))
  assert.equal((await store.list('owner-A')).length, 1005)
  await withJobDocumentLock(database, 'owner-A', documentId, db => clearJobDocumentReferences(db, 'owner-A', documentId))
  assert.equal(own.tracking.jdDocumentId, null); assert.equal(own.revision, 2); assert.equal(other.tracking.jdDocumentId, documentId); assert.equal(other.revision, 1)
  await assert.rejects(() => store.save('owner-A', payload(), own.id, 1), error => error instanceof AppError && error.status === 409)
  const clean = [...database.rows.values()][1]; assert.ok(clean); assert.equal(clean.revision, 1)
})

test('an update that loses its revision while verifying a new attachment cannot overwrite the concurrent change', async () => {
  const database = new MemoryApplications(), row = database.add(fixture()), store = new ApplicationStore(database)
  await assert.rejects(() => store.save('owner-A', { ...payload(), tracking: { jdDocumentId: randomUUID() } }, row.id, 1, async () => {
    row.revision = 2; row.notes = '并发保存的备注'
  }), error => error instanceof AppError && error.status === 409)
  assert.equal(row.notes, '并发保存的备注'); assert.equal(row.tracking.jdDocumentId, undefined)
})

test('deletion after the ownership read waits for the new association and then clears it without losing progress', async () => {
  const database = new MemoryApplications(), documentId = randomUUID(), row = database.add(fixture('owner-A', { ...emptyApplicationTracking('interview'), progress: 'second_interview', salary: '人工薪资' }))
  row.status = 'interview'; const store = new ApplicationStore(database)
  let checked = () => {}, allowWrite = () => {}
  const ownershipRead = new Promise<void>(resolve => { checked = resolve }), gate = new Promise<void>(resolve => { allowWrite = resolve })
  const saving = store.save('owner-A', { ...payload('interview'), tracking: { jdDocumentId: documentId } }, row.id, 1, async () => { checked(); await gate })
  await ownershipRead
  const clearing = withJobDocumentLock(database, 'owner-A', documentId, db => clearJobDocumentReferences(db, 'owner-A', documentId))
  await new Promise(resolve => setImmediate(resolve)); allowWrite()
  await Promise.all([saving, clearing])
  const result = await store.get('owner-A', row.id)
  assert.equal(result.tracking.jdDocumentId, null); assert.equal(result.revision, 3)
  assert.equal(result.tracking.progress, 'second_interview'); assert.equal(result.tracking.salary, '人工薪资')
})

test('real application HTTP contracts keep readonly origin private and validate new attachment links before persistence', async t => {
  const { pool } = await import('../src/db.js')
  const { RagClient, RagError } = await import('../src/rag/client.js')
  const { createApp } = await import('../src/app.js')
  const database = new MemoryApplications(), userA = { id: randomUUID(), tenantId: 7, name: 'SYNTHETIC', email: 'a@example.invalid' }, userB = { ...userA, id: randomUUID(), tenantId: 8 }
  let user = userA, attachmentReads = 0
  const ownedDocument = randomUUID()
  t.mock.method(pool, 'query', database.query.bind(database))
  t.mock.method(RagClient.prototype, 'me', async () => user)
  t.mock.method(pool, 'connect', database.connect.bind(database))
  t.mock.method(RagClient.prototype, 'assertJobOwnership', async (id: string) => {
    attachmentReads++
    if (id !== ownedDocument) throw new RagError('synthetic not found', 404)
  })
  const app = await createApp()
  const headers = () => ({ cookie: 'chapter_session=SYNTHETIC', 'x-user-scope': `${user.tenantId}:${user.id}` })
  try {
    const clientId = randomUUID(), initial = await app.inject({ method: 'POST', url: '/api/applications', headers: headers(), payload: { ...payload(), clientId, tracking: { jdDocumentId: ownedDocument, deadlineOn: '2027-01-02' } } })
    assert.equal(initial.statusCode, 200); assert.equal(initial.json().id, clientId); assert.equal(attachmentReads, 1)
    const direct = await app.inject({ method: 'GET', url: '/api/applications/' + clientId, headers: headers() })
    assert.equal(direct.statusCode, 200); assert.equal(direct.json().tracking.deadlineOn, '2027-01-02'); assert.equal(direct.json().origin, null)
    user = userB
    const foreign = await app.inject({ method: 'GET', url: '/api/applications/' + clientId, headers: headers() })
    assert.equal(foreign.statusCode, 404); assert.ok(!foreign.body.includes('合成研发'))
    user = userA
    const invalid = await app.inject({ method: 'POST', url: '/api/applications', headers: headers(), payload: { ...payload(), tracking: { deadlineOn: '2026-02-30' } } })
    assert.equal(invalid.statusCode, 422)
    const forged = await app.inject({ method: 'POST', url: '/api/applications', headers: headers(), payload: { ...payload(), origin: { opportunityId: randomUUID() } } })
    assert.equal(forged.statusCode, 422)
    const updated = await app.inject({ method: 'PUT', url: '/api/applications/' + clientId, headers: headers(), payload: { ...payload('saved'), notes: 'legacy note', expectedRevision: 1 } })
    assert.equal(updated.statusCode, 200); assert.equal(updated.json().tracking.jdDocumentId, ownedDocument); assert.equal(attachmentReads, 1)
    const forbidden = await app.inject({ method: 'PUT', url: '/api/applications/' + clientId, headers: headers(), payload: { ...payload(), expectedRevision: 2, tracking: { jdDocumentId: randomUUID() } } })
    assert.equal(forbidden.statusCode, 404); assert.equal([...database.rows.values()][0]?.revision, 2)
    const remove = (expectedRevision?: number) => app.inject({ method: 'DELETE', url: '/api/applications/' + clientId, headers: headers(), payload: { expectedRevision } })
    assert.equal((await remove()).statusCode, 422)
    assert.equal((await remove(1)).statusCode, 409)
    assert.equal([...database.rows.values()][0]?.revision, 2)
    assert.equal((await remove(2)).statusCode, 204)
    assert.equal(database.rows.size, 0)
  } finally { await app.close() }
})

test('two submissions keep independent layouts, text, JD versions and PDF after the source changes or disappears', async () => {
  const db = new MemoryApplications(), store = new ApplicationStore(db), id = randomUUID(), jobId = randomUUID(), jobVersionId = randomUUID()
  const draft = { owner: 'me', title: '合成排版稿', content: '第一份定稿', template_id: 'plain-paper', resume_id: randomUUID(), revision: 1 }
  db.drafts.set(id, draft)
  const appliedAt = '2026-11-01T10:20:00Z', pdf = Buffer.from('%PDF-1.7\nsynthetic').toString('base64')
  const reader = { readText: async () => ({ text: '实际岗位原文', versionId: jobVersionId, document: {
    id: jobId, kind: 'job' as const, title: '', company: '', revision: 1, versionId: jobVersionId, status: 'ready' as const, createdAt: appliedAt, updatedAt: appliedAt,
  } }) }
  const input = (revision: number, company: string) => applicationInputSchema.parse({ ...payload('applied'), company,
    tracking: { appliedAt, jdText: company + '岗位', jdDocumentId: jobId },
    submission: { source: { kind: 'draft', id, revision }, jobVersionId, pdf },
  })
  const send = (owner: string, revision: number, company: string) => store.save(owner, input(revision, company), undefined, undefined, async () => {}, reader)
  await assert.rejects(() => send('other', 1, '甲'), error => error instanceof AppError && error.status === 404)
  const first = await send('me', 1, '甲')
  Object.assign(draft, { revision: 2, content: '第二份定稿', template_id: 'blue-engineer' })
  await assert.rejects(() => send('me', 1, '乙'), error => error instanceof AppError && error.status === 409)
  const second = await send('me', 2, '乙')
  db.drafts.clear()
  await clearJobDocumentReferences(db, 'me', jobId)
  const updated = await store.save('me', { ...payload('interview'), tracking: { jdText: '更新招聘信息', interviewReview: '面试记录' } }, first.id, 2)
  const frozen = updated.tracking.submission
  assert.equal(frozen?.content, '第一份定稿'); assert.equal(frozen?.layout?.id, 'plain-paper')
  assert.equal(frozen?.jobVersionId, jobVersionId); assert.equal(frozen?.jobText, '实际岗位原文'); assert.equal(frozen?.jdText, '甲岗位')
  assert.equal(frozen?.pdf, pdf); assert.equal(frozen?.pdfSha256?.length, 64)
  assert.equal((await store.get('me', second.id)).tracking.submission?.content, '第二份定稿')
  assert.equal(second.tracking.submission?.layout?.id, 'blue-engineer')
  assert.equal(applicationInputSchema.safeParse({ ...payload(), tracking: { submission: frozen } }).success, false)
  const summary = (await store.list('me', true))[0].tracking
  assert.equal(summary.hasSubmission, true); assert.equal(summary.submission, undefined); assert.equal(summary.jdText, ''); assert.equal(summary.interviewReview, undefined)
  assert.equal((await store.list('me'))[0].tracking.jdText, '更新招聘信息')
  const cleared = await store.save('me', { ...payload('interview'), submission: null }, first.id, 3)
  assert.equal(cleared.tracking.submission, undefined); assert.equal(cleared.tracking.interviewReview, '面试记录')
})
