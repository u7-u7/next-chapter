import test from 'node:test'
import assert from 'node:assert/strict'
import type pg from 'pg'
import { catalogWhere, effectiveAvailability, effectiveAvailabilitySql, OpportunityStore, opportunityContentHash, opportunityMaxRows, prepareSnapshot, type OpportunityClient, type OpportunityDatabase } from '../src/opportunities/store.js'
import { chinaLocation } from '../src/opportunities/china.js'
import { CatalogWatchStore, searchCriteria } from '../src/opportunities/watchlist.js'
import { opportunityQuerySchema } from '../src/opportunities/routes.js'
import { resumeSkills } from '../src/opportunities/matches.js'
import { catalogSchedule } from '../src/opportunities/schedule.js'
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
const sourceVersion = { id: 'fixture', name: '合成源', homepage: 'https://example.org', kind: 'open-data', license: 'fixture', status: 'ready', generation: 1, snapshot_at: null, last_attempt_at: null, last_success_at: null, last_error: null, version_stamp: '1' }
function groupedMetadata(total = 5, nextExpiry: string | null = null): object[] {
  const row = (mask: number, count = total, extra: object = {}) => ({ mask, total: String(count), active: '3', next_expiry: null, source_id: null, value: null, cities: null, ...extra })
  return [row(31, total, { next_expiry: nextExpiry }), row(15, total, { source_id: 'fixture' }),
    row(7, 3, { source_id: 'fixture' }), row(7, 2, { source_id: 'fixture' }),
    row(23, 3, { value: '企业甲' }), row(23, 2, { value: '企业乙' }), row(27, total, { value: '技术研发' }), row(29, total, { value: 'unknown' }),
    row(30, 3, { cities: ['上海', '北京'] }), row(30, total - 3, { cities: ['上海'] })]
}
class MetadataDatabase implements OpportunityDatabase {
  versions = [{ ...sourceVersion }]
  groups = groupedMetadata()
  aggregates = 0
  sourceReads = 0
  readonly owners: unknown[] = []
  readonly saved = new Map([['owner-A', 1], ['owner-B', 2]])
  gate?: Promise<void>
  failAggregate = false
  async query<Row extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values: unknown[] = []) {
    let rows: object[]
    if (['BEGIN', 'COMMIT', 'ROLLBACK'].includes(sql) || sql.startsWith('SET LOCAL')) rows = []
    else if (sql.includes('version_stamp')) { this.sourceReads++; rows = structuredClone(this.versions) }
    else if (sql.includes('GROUPING SETS')) {
      assert.match(sql, /WHERE o.china_eligible=TRUE/)
      assert.ok(!sql.includes('opportunity_bookmarks'), 'a shared aggregate must contain no owner-private data')
      this.aggregates++; rows = structuredClone(this.groups); await this.gate
      if (this.failAggregate) throw new Error('controlled metadata failure')
    } else if (sql.includes('SELECT count(*) AS saved')) {
      assert.match(sql, /b.owner=\$1/)
      assert.match(sql, /o.china_eligible=TRUE/)
      assert.match(sql, /b.state='ready' AND b.document_id IS NOT NULL/)
      this.owners.push(values[0]); rows = [{ saved: String(this.saved.get(String(values[0])) ?? 0) }]
    } else if (sql.startsWith('UPDATE job_assistant.opportunity_sources')) {
      this.versions = this.versions.map(row => ({ ...row, status: 'failed', version_stamp: String(Number(row.version_stamp) + 1) })); rows = []
      return { rows: rows as Row[], rowCount: 1 }
    } else throw new Error(`Unexpected metadata SQL: ${sql}`)
    return { rows: rows as Row[], rowCount: rows.length }
  }
  async connect(): Promise<OpportunityClient> { return { query: this.query.bind(this), release() {} } }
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

test('China scope merges readable domestic cities, keeps trusted provinces out of city facets, and rejects mixed/foreign evidence', () => {
  assert.deepEqual(chinaLocation('CN', ['Shanghai; Beijing', '上海市-徐汇区']), { eligible: true, cities: ['北京', '上海'] })
  assert.deepEqual(chinaLocation('HK', ['Hong Kong (China), Hong Kong Island, Hong Kong, China']), { eligible: true, cities: ['香港'] })
  assert.deepEqual(chinaLocation('MO', ['Macau']), { eligible: true, cities: ['澳门'] })
  assert.deepEqual(chinaLocation('TW', ['Taipei City']), { eligible: true, cities: ['台北'] })
  assert.deepEqual(chinaLocation('CN', ['广东省', '全国']), { eligible: true, cities: [] })
  assert.deepEqual(chinaLocation('', ['广东省', '全国']), { eligible: false, cities: [] })
  for (const [country, locations] of [['US', ['Beijing']], ['CN', ['San Jose; Shanghai; Beijing']], ['', ['北京', 'Singapore']], ['HK', ['Hong Kong (China); London']], ['CN', ['上海市-新加坡分部']]] as const) {
    assert.deepEqual(chinaLocation(country, [...locations]), { eligible: false, cities: [] })
  }
  assert.deepEqual(chinaLocation('', ['北京', '广东省-深圳市-南山区']), { eligible: true, cities: ['北京', '深圳'] })
  assert.deepEqual(chinaLocation('CN', []), { eligible: false, cities: [] })
  assert.deepEqual(chinaLocation('CN', ['远程']), { eligible: false, cities: [] })
  assert.deepEqual(chinaLocation('CN', ['上海', '远程']), { eligible: true, cities: ['上海'] })
})

test('PCA relations resolve province-city-county hierarchy, reverse addresses and province-qualified districts consistently', () => {
  for (const [address, city] of [
    ['广东省·深圳市', '深圳'], ['江苏省·苏州市', '苏州'], ['浙江省·杭州市·萧山区', '杭州'],
    ['江苏省·苏州市·昆山市', '苏州'], ['广东省深圳市南山区', '深圳'], ['浦东新区, 上海市, 中国', '上海'],
    ['南山区, 广东, 中国', '深圳'], ['滨江区, 浙江, 中国', '杭州'], ['海淀区, 北京市, 中国', '北京'],
    ['朝阳区, 吉林省, 中国', '长春'], ['鼓楼区, 福建省, 中国', '福州'], ['Suzhou, Jiangsu, China', '苏州'],
    ['Pudong, Shanghai, China', '上海'], ['Nanshan, Guangdong, China', '深圳'], ['Chaoyang, Beijing, China', '北京'],
    ['北京市·亦庄开发区', '北京'], ['江苏省·苏州市·工业园区', '苏州'],
  ]) assert.deepEqual(chinaLocation('CN', [address ?? '']), { eligible: true, cities: [city] })
  assert.deepEqual(chinaLocation('CN', ['朝阳区']), { eligible: true, cities: [] }, 'same-named districts without context never guess a city')
  assert.deepEqual(chinaLocation('CN', ['Suzhou']), { eligible: true, cities: [] }, 'same-spelled Chinese city aliases need province context')
  assert.deepEqual(chinaLocation('CN', ['安徽省·合肥市, 上海市']), { eligible: true, cities: ['合肥', '上海'] })
  assert.deepEqual(chinaLocation('CN', ['上海市, 广东省·深圳市']), { eligible: true, cities: ['上海', '深圳'] })
  assert.deepEqual(chinaLocation('CN', ['浙江省·杭州市/宁波市, 广东省·广州市/深圳市']), { eligible: true, cities: ['广州', '杭州', '宁波', '深圳'] })
  assert.deepEqual(chinaLocation('CN', ['广东省·横琴粤澳深度合作区']), { eligible: true, cities: [] }, 'a functional area with only province evidence does not invent a city')
  for (const address of ['广东省·杭州市', '南山区, 浙江, 中国', '朝阳区, 上海市, 中国', '广东省·深圳市·日本', '国外', '深圳; Bangkok']) {
    assert.deepEqual(chinaLocation('CN', [address]), { eligible: false, cities: [] })
  }
})

test('legacy country filters cannot widen scope; detail and every facet use the same materialized China boundary', async () => {
  assert.deepEqual(catalogWhere({ country: 'US', page: 1, pageSize: 20 }), catalogWhere({ page: 1, pageSize: 20 }))
  const database = new ScriptedDatabase([
    { match: /WHERE o.id=\$2 AND o.china_eligible=TRUE/, rows: [] },
    { match: /version_stamp/, rows: [sourceVersion] },
    { match: /^BEGIN$/ }, { match: /transaction_read_only=on.*work_mem='32MB'/ },
    { match: /WHERE o.china_eligible=TRUE.*GROUP BY GROUPING SETS/s, rows: groupedMetadata() },
    { match: /^COMMIT$/ },
    { match: /version_stamp/, rows: [sourceVersion] },
  ])
  const store = new OpportunityStore(database)
  await assert.rejects(() => store.detail('owner', 'foreign'), /不存在/)
  const facets = await store.filters()
  assert.deepEqual(facets.countries, [])
  assert.equal(facets.locations[0]?.count, 5)
  assert.match(database.calls.find(call => call.sql.includes('GROUPING SETS'))?.sql ?? '', /\(china_locations\)/)
  database.done()
})

test('large-source validation keeps the original jobs array and retains an explicit bounded row ceiling', () => {
  assert.equal(opportunityMaxRows, 250000)
  assert.equal(prepareSnapshot(snapshot).jobs, snapshot.jobs)
  assert.throws(() => prepareSnapshot({ ...snapshot, jobs: new Array(opportunityMaxRows + 1) }), /超出已支持上限/)
})

test('all user filters are parameters; owner placeholder remains reserved', () => {
  const query = catalogWhere({ q: "50%_x' OR TRUE --", country: '中国', location: '杭州', company: 'example', savedOnly: true, availability: 'unknown', page: 1, pageSize: 20 })
  assert.ok(!query.sql.includes('OR TRUE'))
  assert.match(query.sql, /o.title ILIKE \$2.*o.company ILIKE \$2.*o.description ILIKE \$2/)
  assert.deepEqual(query.values, ["%50\\%\\_x' OR TRUE --%", 'example', '杭州', 'unknown'])
  assert.match(query.sql, /o.china_eligible=TRUE/)
  assert.match(query.sql, /o.china_locations @> ARRAY\[/)
  assert.match(query.sql, /b.owner IS NOT NULL/)
})

test('malformed snapshots are rejected before acquiring a database connection; incomplete counts cannot mark missing', async () => {
  const database = new ScriptedDatabase([])
  await assert.rejects(() => new OpportunityStore(database).commitSnapshot('s', 'token', { ...snapshot, jobs: [job, job], receivedCount: 2 }), /重复岗位/)
  assert.equal(database.calls.length, 0)
  assert.equal(prepareSnapshot({ ...snapshot, expectedCount: 2 }).complete, false)
  assert.equal(opportunityContentHash(job), opportunityContentHash({ ...job, fetchedAt: '2026-12-02T00:00:00Z', snapshotAt: '2026-12-02T00:00:00Z' }))
  assert.equal(opportunityContentHash(job), opportunityContentHash(Object.fromEntries(Object.entries(job).reverse()) as typeof job))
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

test('an existing catalog gets its old addresses classified once during upgrade', async () => {
  const startup: Step[] = [{ match: /^BEGIN$/ }, { match: /pg_advisory_xact_lock/ }, { match: /CREATE TABLE IF NOT EXISTS/ }, { match: /^COMMIT$/ }, { match: /^BEGIN$/ }, { match: /pg_advisory_xact_lock/ }]
  const discovery: Step[] = [{ match: /^BEGIN$/ }, { match: /pg_advisory_xact_lock.*005/ }, { match: /opportunity_favorites.*opportunity_searches/s }, { match: /^COMMIT$/ }]
  const migration = new ScriptedDatabase([...startup, { match: /to_regclass/, rows: [{ done: false }] },
    { match: /ADD COLUMN IF NOT EXISTS china_eligible/ }, { match: /SELECT id,country,locations/, rows: [{ id: 'row', country: 'CN', locations: ['广东省·深圳市'] }] },
    { match: /UPDATE job_assistant.opportunities/, check: values => assert.deepEqual(JSON.parse(String(values[0])), [{ id: 'row', eligible: true, cities: ['深圳'] }]) },
    { match: /SELECT id,country,locations/, rows: [] }, { match: /^COMMIT$/ }, ...discovery])
  await applyOpportunityMigration(migration)
  migration.done()
  const restart = new ScriptedDatabase([...startup, { match: /to_regclass/, rows: [{ done: true, recent: true }] }, { match: /^COMMIT$/ }, ...discovery])
  await applyOpportunityMigration(restart)
  restart.done()
})

test('saved links using Shanghai select the same city as the current picker', async () => {
  const store = new OpportunityStore(new ScriptedDatabase([
    { match: /o.china_locations @>/, rows: [{ total: '3' }], check: values => assert.deepEqual(values, ['owner', '上海', 20, 0]) },
  ]))
  const page = await store.list('owner', { location: 'Shanghai', page: 1, pageSize: 20 })
  assert.equal(page.total, 3)
  assert.equal(page.canonicalLocation, '上海')
})

test('keyword search ranks title and company before body-only hits consistently across pages', async () => {
  const database = new ScriptedDatabase([
    { match: /o.title ILIKE \$2.*THEN 0 WHEN o.company ILIKE \$2.*THEN 1 ELSE 2 END AS match_rank.*ORDER BY priority,match_rank,week.*LIMIT \$3 OFFSET \$4.*ORDER BY p.priority,p.match_rank,p.week/s,
      rows: [{ total: '26' }], check: values => assert.deepEqual(values, ['owner', '%测试%', 20, 20]) },
  ])
  const result = await new OpportunityStore(database).list('owner', { q: '测试', page: 2, pageSize: 20 })
  assert.equal(result.total, 26)
  database.done()
})

test('list owner binding and overview totals do not depend on pagination', async () => {
  const database = new ScriptedDatabase([
    { match: /b.owner=\$1.*f.owner=\$1.*LIMIT \$2 OFFSET \$3.*SELECT count\(\*\) AS total FROM visible/s, rows: [{ total: '2500' }], check: values => assert.deepEqual(values, ['user-A', 20, 20]) },
    { match: /version_stamp/, rows: [] },
    { match: /^BEGIN$/ }, { match: /transaction_read_only=on/ },
    { match: /GROUPING SETS/, rows: [{ mask: 31, total: '2500', active: '800', next_expiry: null }, { mask: 23, value: '企业', total: '2500' }] },
    { match: /^COMMIT$/ },
    { match: /version_stamp/, rows: [] },
    { match: /SELECT count\(\*\) AS saved.*b.owner=\$1/s, rows: [{ saved: '3' }], check: values => assert.deepEqual(values, ['user-B']) },
  ])
  const store = new OpportunityStore(database)
  assert.equal((await store.list('user-A', { page: 2, pageSize: 20 })).total, 2500)
  assert.deepEqual(await store.overview('user-B'), { total: 2500, active: 800, companies: 1, saved: 3, sources: [] })
  assert.ok(!database.calls[1]?.sql.includes('LIMIT')); database.done()
})

test('long source location labels are retained and filtered rows can only be committed as partial', () => {
  const longLocation = '来源列出的多地点说明'.repeat(45)
  const long = prepareSnapshot({ ...snapshot, jobs: [{ ...job, locations: [longLocation] }] })
  assert.equal(long.jobs[0]?.locations[0], longLocation)
  const filtered = prepareSnapshot({ ...snapshot, receivedCount: 2, expectedCount: 2, complete: true })
  assert.equal(filtered.complete, false, 'one raw row excluded by normalization must never reconcile absent jobs')
})

test('Moka verified multi-location roster is preserved with a bounded 4096-character field limit', () => {
  const mokaLocation = '国内多地'.repeat(819) + '等地市'
  assert.equal(mokaLocation.length, 3279)
  const prepared = prepareSnapshot({ ...snapshot, jobs: [{ ...job, locations: [mokaLocation] }] })
  assert.equal(prepared.jobs[0]?.locations[0], mokaLocation)
  assert.equal(prepared.complete, true)
  assert.throws(() => prepareSnapshot({ ...snapshot, jobs: [{ ...job, locations: ['地'.repeat(4097)] }] }), /字段不完整或不合法/)
})

test('each registered source reports its own distinct domestic company count, including zero for empty sources', async () => {
  const sources = [sourceVersion, { ...sourceVersion, id: 'empty', name: '空源' }]
  const database = new ScriptedDatabase([
    { match: /version_stamp/, rows: sources },
    { match: /^BEGIN$/ }, { match: /transaction_read_only=on/ },
    { match: /GROUPING SETS/, rows: groupedMetadata() }, { match: /^COMMIT$/ }, { match: /version_stamp/, rows: sources },
    { match: /SELECT count\(\*\) AS saved/, rows: [{ saved: '0' }] },
  ])
  const result = await new OpportunityStore(database).overview('owner')
  assert.equal(result.sources.find(row => row.id === 'fixture')?.companies, 2)
  assert.equal(result.sources.find(row => row.id === 'empty')?.companies, 0)
  database.done()
})

test('concurrent overview/filter reads share public work across store instances, while saved counts stay fresh per owner', async () => {
  const database = new MetadataDatabase(), first = new OpportunityStore(database), second = new OpportunityStore(database)
  const [ownerA, filters, ownerB] = await Promise.all([first.overview('owner-A'), second.filters(), second.overview('owner-B')])
  assert.equal(database.aggregates, 1); assert.equal(ownerA.saved, 1); assert.equal(ownerB.saved, 2)
  assert.deepEqual(filters.locations, [{ value: '上海', count: 5 }, { value: '北京', count: 3 }])
  database.saved.set('owner-A', 7)
  ownerA.sources[0]!.companies = 999; filters.locations[0]!.value = 'mutated'
  const again = await second.overview('owner-A')
  assert.equal(again.saved, 7); assert.equal(again.sources[0]?.companies, 2)
  assert.equal((await first.filters()).locations[0]?.value, '上海'); assert.equal(database.aggregates, 1)
  assert.deepEqual(database.owners, ['owner-A', 'owner-B', 'owner-A'])
})

test('a changed source version or failure invalidates metadata immediately, and failed refresh cannot serve old statistics', async () => {
  const database = new MetadataDatabase(), store = new OpportunityStore(database)
  assert.equal((await store.overview('owner-A')).total, 5)
  database.versions[0] = { ...sourceVersion, generation: 2, version_stamp: '2' }; database.groups = groupedMetadata(9)
  assert.equal((await store.overview('owner-A')).total, 9); assert.equal(database.aggregates, 2)
  await store.failSource('fixture', 'token', 'safe')
  database.failAggregate = true
  await assert.rejects(() => store.overview('owner-A'), /controlled metadata failure/)
  database.failAggregate = false
  assert.equal((await store.overview('owner-A')).sources[0]?.status, 'failed')
  assert.equal(database.aggregates, 4)
})

test('a commit during aggregate loading discards the old generation instead of publishing a mixed snapshot', async () => {
  const database = new MetadataDatabase(), store = new OpportunityStore(database)
  let release = () => {}
  database.gate = new Promise<void>(resolve => { release = resolve })
  const reading = store.overview('owner-A')
  while (!database.aggregates) await new Promise(resolve => setImmediate(resolve))
  database.versions[0] = { ...sourceVersion, generation: 2, version_stamp: '2' }; database.groups = groupedMetadata(11)
  database.saved.set('owner-A', 9)
  release()
  const result = await reading
  assert.equal(result.total, 11); assert.equal(result.sources[0]?.generation, 2); assert.equal(database.aggregates, 2)
  assert.equal(result.saved, 9, 'a bookmark change while a cold public read waits must remain visible')
})

test('public cache expires at the seven-day source boundary and after its bounded TTL', async t => {
  const now = Date.parse('2026-12-02T00:00:00Z')
  t.mock.timers.enable({ apis: ['Date'], now })
  const database = new MetadataDatabase(), store = new OpportunityStore(database)
  database.groups = groupedMetadata(5, new Date(now + 1000).toISOString())
  await store.filters(); t.mock.timers.tick(1001)
  database.groups = groupedMetadata(6)
  assert.equal((await store.overview('owner-A')).total, 6)
  assert.equal(database.aggregates, 2)
  t.mock.timers.tick(30_001); database.groups = groupedMetadata(8)
  assert.equal((await store.overview('owner-A')).total, 8); assert.equal(database.aggregates, 3)
})

test('public search covers requirements and literal job facts, defaults to active then unconfirmed, and groups before pagination', async () => {
  const query = opportunityQuerySchema.parse({ q: 'TypeScript', experience: '3年', salary: '20K', education: '本科' })
  assert.equal(job.description.includes(query.q!), false)
  assert.equal(job.requirements, query.q)
  const where = catalogWhere(query)
  assert.match(where.sql, /o.requirements ILIKE \$2.*o.salary ILIKE \$3.*o.experience ILIKE \$4.*o.education ILIKE \$5/)
  assert.deepEqual(where.values, ['%TypeScript%', '%20K%', '%3年%', '%本科%'])
  assert.match(where.sql, /availability IN \('active','unknown'\)/)
  assert.doesNotMatch(catalogWhere({ ...query, availability: 'all' }).sql, /availability IN/)
  assert.match(catalogWhere({ ...query, favoriteOnly: true }).sql, /f.owner IS NOT NULL/)
  const database = new ScriptedDatabase([{ match: /WHEN 'active' THEN 0 WHEN 'unknown' THEN 1.*HAVING min\(source_id\)<>max\(source_id\).*LIMIT.*AS alternatives/s, rows: [{ total: '0' }] }])
  const result = await new OpportunityStore(database).list('owner', query)
  assert.deepEqual(result.items, [])
  database.done()
})

test('favorites and subscriptions only touch one owner and preserve the exact timestamp of the update check', async () => {
  const at = '2026-11-01T02:30:44.123456Z'
  const database = new ScriptedDatabase([
    { match: /INSERT INTO .*opportunity_favorites.*o.china_eligible=TRUE.*greatest/s, count: 1, check: values => assert.deepEqual(values, ['A', 'job', 3]) },
    { match: /DELETE FROM .*opportunity_favorites WHERE owner=\$1 AND opportunity_id=\$2/, check: values => assert.deepEqual(values, ['B', 'job']) },
    { match: /opportunity_searches WHERE owner=\$1/, rows: [{ id: 'key', criteria: { q: 'Java' }, subscribed: true, seen_at: at }] },
    { match: /f.owner=\$1.*seen_revision<o.revision/, rows: [{ checked_at: at, updates: '2' }] },
    { match: /o.requirements.*o.updated_at>\$3.*o.updated_at<=\$1/, rows: [{ total: '4' }], check: values => assert.deepEqual(values, [at, '%Java%', at]) },
    { match: /seen_at=greatest.*min\(last_attempt_at\).*status='syncing' AND lease_until>now\(\).*WHERE owner=\$1 AND id=\$2/s, count: 1, check: values => assert.deepEqual(values, ['A', 'key', at]) },
  ])
  const store = new CatalogWatchStore(database)
  await store.favorite('A', 'job', 3)
  await store.favorite('B', 'job', null)
  const data = await store.read('A')
  assert.equal(data.favoriteUpdates, 2)
  assert.equal(data.searches[0]?.updates, 4)
  await store.change('A', 'key', { checkedAt: data.checkedAt })
  database.done()
})

test('saved searches reject private selectors and recommendation terms come from a bounded vocabulary', () => {
  assert.equal(searchCriteria.safeParse({ resumeId: 'private' }).success, false)
  assert.equal(searchCriteria.safeParse({ owner: 'another' }).success, false)
  assert.equal(opportunityQuerySchema.safeParse({ owner: 'another' }).success, false)
  assert.deepEqual(resumeSkills('林小北 13800000000 使用 JavaScript 与 C++ 做自动化测试'), ['自动化测试', 'JavaScript', 'C++'])
  assert.deepEqual(resumeSkills('Google 邮箱 example@example.org'), [])
})

test('catalog synchronization is opt-in and defaults to a single light source', () => {
  assert.equal(catalogSchedule({}), null)
  assert.throws(() => catalogSchedule({ JOB_SYNC_HOURS: '0.1' }))
  assert.deepEqual(catalogSchedule({ JOB_SYNC_HOURS: '24' }), { hours: 24, sources: ['stapply-jd'] })
  const full = catalogSchedule({ JOB_SYNC_HOURS: '24', JOB_SYNC_SOURCES: 'all' })!
  assert.equal(new Set(full.sources).size, 16)
  assert.ok(full.sources.includes('stapply-beisen') && full.sources.includes('tencent'))
  assert.throws(() => catalogSchedule({ JOB_SYNC_HOURS: '24', JOB_SYNC_SOURCES: 'all,stapply-jd' }))
  assert.deepEqual(catalogSchedule({ JOB_SYNC_HOURS: '3', JOB_SYNC_SOURCES: 'tencent, tencent, stapply-jd' }), { hours: 3, sources: ['tencent', 'stapply-jd'] })
})
