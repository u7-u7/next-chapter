import test from 'node:test'
import assert from 'node:assert/strict'
import type pg from 'pg'
import { catalogWhere, effectiveAvailability, effectiveAvailabilitySql, OpportunityStore, opportunityContentHash, prepareSnapshot, type OpportunityDatabase } from '../src/opportunities/store.js'
import { applyOpportunityMigration } from '../src/opportunities/migration.js'
import type { NormalizedOpportunity, OpportunitySnapshot } from '../src/opportunities/types.js'

const job: NormalizedOpportunity = { externalId: 'test-1', title: '研发工程师', company: '合成公司', locations: ['杭州'], country: '中国', category: '研发', recruitmentType: 'social', employmentType: '全职', salary: '', experience: '', education: '', description: '合成岗位内容', requirements: 'TypeScript', sourceUrl: 'https://example.org/jobs#1', sourceLinkKind: 'board', availability: 'active', postedAt: null, sourceUpdatedAt: null, fetchedAt: '2026-11-01T00:00:00Z', snapshotAt: null }
const snapshot: OpportunitySnapshot = { jobs: [job], snapshotAt: '2026-11-01T00:00:00Z', complete: true, expectedCount: 1, receivedCount: 1, warnings: [] }
interface Step { match: RegExp; rows?: object[]; count?: number; check?: (values: unknown[]) => void; fail?: boolean }
class ScriptedDatabase implements OpportunityDatabase {
  readonly calls: { sql: string; values: unknown[] }[] = []
  released = false
  constructor(readonly steps: Step[]) {}
  async query<Row extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values: unknown[] = []) {
    this.calls.push({ sql, values }); const step = this.steps.shift()
    assert.ok(step, `Unexpected SQL: ${sql}`); assert.match(sql, step.match); step.check?.(values)
    if (step.fail) throw new Error('controlled database failure')
    return { rows: (step.rows ?? []) as Row[], rowCount: step.count ?? step.rows?.length ?? 0 }
  }
  async connect() { return { query: this.query.bind(this), release: () => { this.released = true } } }
  done() { assert.equal(this.steps.length, 0) }
}

test('freshness uses source fetched time first; missing/closed stay explicit', () => {
  const now = Date.parse('2026-12-02T00:00:00Z')
  const dates = { fetchedAt: '2026-11-01T00:00:00Z', snapshotAt: '2026-12-02T00:00:00Z', lastSeenAt: '2026-12-02T00:00:00Z' }
  assert.equal(effectiveAvailability('active', dates, now), 'unknown')
  assert.equal(effectiveAvailability('missing', dates, now), 'missing')
  assert.equal(effectiveAvailability('closed', dates, now), 'closed')
  assert.equal(effectiveAvailability('active', { ...dates, fetchedAt: null }, now), 'active')
  assert.match(effectiveAvailabilitySql(), /COALESCE\(o.fetched_at,o.snapshot_at,o.last_seen_at\)/)
})

test('all user filters are parameters; owner placeholder remains reserved', () => {
  const query = catalogWhere({ q: "50%_x' OR TRUE --", country: '中国', location: '杭州', company: 'example', savedOnly: true, availability: 'unknown', page: 1, pageSize: 20 })
  assert.ok(!query.sql.includes('OR TRUE'))
  assert.match(query.sql, /o.title ILIKE \$2.*o.company ILIKE \$2.*o.description ILIKE \$2/)
  assert.deepEqual(query.values, ["%50\\%\\_x' OR TRUE --%", '中国', 'example', '杭州', 'unknown'])
  assert.match(query.sql, /b.owner IS NOT NULL/)
})

test('malformed snapshots are rejected before acquiring a database connection; incomplete counts cannot mark missing', async () => {
  const database = new ScriptedDatabase([])
  await assert.rejects(() => new OpportunityStore(database).commitSnapshot('s', 'token', { ...snapshot, jobs: [job, job], receivedCount: 2 }), /重复岗位/)
  assert.equal(database.calls.length, 0)
  assert.equal(prepareSnapshot({ ...snapshot, expectedCount: 2 }).complete, false)
  assert.equal(opportunityContentHash(job), opportunityContentHash({ ...job, fetchedAt: '2026-12-02T00:00:00Z', snapshotAt: '2026-12-02T00:00:00Z' }))
  assert.notEqual(opportunityContentHash(job), opportunityContentHash({ ...job, title: '新标题' }))
})

function commitSteps(complete: boolean): Step[] {
  return [
    { match: /^BEGIN$/ }, { match: /SELECT generation.*lease_until>now\(\).*FOR UPDATE/, rows: [{ generation: 3 }], check: values => assert.deepEqual(values, ['source', 'lease-token']) },
    { match: /SELECT count.*content_hash/, rows: [{ count: '0' }] },
    { match: /INSERT INTO.*ON CONFLICT\(source_id,external_id\)/s, check: values => {
      assert.equal(values[1], 4)
      const rows: { fetchedAt: string; sourceLinkKind: string }[] = JSON.parse(String(values[2]))
      assert.equal(rows[0]?.fetchedAt, job.fetchedAt); assert.equal(rows[0]?.sourceLinkKind, 'board')
    } },
    ...(complete ? [{ match: /availability='missing'.*availability<>'closed'/s, count: 2 }] : []),
    { match: /UPDATE job_assistant.opportunity_sources.*last_success_at=CASE/s, check: values => {
      assert.equal(values[4], complete ? 'ready' : 'partial'); assert.equal(values[5], complete)
    } }, { match: /^COMMIT$/ },
  ]
}

test('complete snapshot atomically advances generation and marks only absent nonclosed rows missing', async () => {
  const database = new ScriptedDatabase(commitSteps(true))
  assert.deepEqual(await new OpportunityStore(database).commitSnapshot('source', 'lease-token', snapshot), { upserted: 1, changed: 0, missing: 2, generation: 4 })
  assert.equal(database.released, true); database.done()
})

test('partial snapshot preserves unobserved records and last successful source timestamp', async () => {
  const database = new ScriptedDatabase(commitSteps(false))
  const result = await new OpportunityStore(database).commitSnapshot('source', 'lease-token', { ...snapshot, expectedCount: 4 })
  assert.equal(result.missing, 0)
  assert.ok(!database.calls.some(call => call.sql.includes("availability='missing'"))); database.done()
})

test('expired sync lease rolls back without upserts; migration is explicit, locked, and rolls back on failure', async () => {
  const database = new ScriptedDatabase([{ match: /^BEGIN$/ }, { match: /SELECT generation/, rows: [] }, { match: /^ROLLBACK$/ }])
  await assert.rejects(() => new OpportunityStore(database).commitSnapshot('source', 'expired', snapshot), /租约已失效/)
  database.done(); assert.equal(database.released, true)
  const migration = new ScriptedDatabase([{ match: /^BEGIN$/ }, { match: /pg_advisory_xact_lock/ }, { match: /CREATE TABLE IF NOT EXISTS job_assistant.opportunity_sources/, fail: true }, { match: /^ROLLBACK$/ }])
  await assert.rejects(() => applyOpportunityMigration(migration), /controlled database failure/)
  assert.equal(migration.released, true); migration.done()
})

test('list owner binding and overview totals do not depend on pagination', async () => {
  const database = new ScriptedDatabase([
    { match: /SELECT count\(\*\) AS total.*b.owner=\$1/s, rows: [{ total: '2500' }], check: values => assert.deepEqual(values, ['user-A']) },
    { match: /b.owner=\$1.*LIMIT \$2 OFFSET \$3/s, rows: [], check: values => assert.deepEqual(values, ['user-A', 20, 20]) },
    { match: /count\(b.owner\).*b.owner=\$1/s, rows: [{ total: '2500', active: '800', companies: '100', saved: '3' }], check: values => assert.deepEqual(values, ['user-B']) },
    { match: /FROM job_assistant.opportunity_sources.*GROUP BY s.id/s, rows: [] },
  ])
  const store = new OpportunityStore(database)
  assert.equal((await store.list('user-A', { page: 2, pageSize: 20 })).total, 2500)
  assert.deepEqual(await store.overview('user-B'), { total: 2500, active: 800, companies: 100, saved: 3, sources: [] })
  assert.ok(!database.calls[2]?.sql.includes('LIMIT')); database.done()
})

test('long source location labels are retained and filtered rows can only be committed as partial', () => {
  const longLocation = '来源列出的多地点说明'.repeat(45)
  const long = prepareSnapshot({ ...snapshot, jobs: [{ ...job, locations: [longLocation] }] })
  assert.equal(long.jobs[0]?.locations[0], longLocation)
  const filtered = prepareSnapshot({ ...snapshot, receivedCount: 2, expectedCount: 2, complete: true })
  assert.equal(filtered.complete, false, 'one raw row excluded by normalization must never reconcile absent jobs')
})
