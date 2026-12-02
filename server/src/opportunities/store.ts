import { createHash, randomUUID } from 'node:crypto'
import type pg from 'pg'
import { z } from 'zod'
import type { Opportunity, OpportunityAvailability, OpportunityBookmark, OpportunityDetail, OpportunityFilters, OpportunityOverview, OpportunityPage, OpportunityQuery, OpportunitySource } from '../../../shared/opportunities.js'
import { AppError, notFound } from '../errors.js'
import type { OpportunitySnapshot, OpportunitySourceDefinition } from './types.js'

export interface Queryable {
  query<Row extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values?: unknown[]): Promise<{ rows: Row[]; rowCount: number | null }>
}
export interface OpportunityClient extends Queryable { release(): void }
export interface OpportunityDatabase extends Queryable { connect(): Promise<OpportunityClient> }

export async function inTransaction<T>(database: OpportunityDatabase, work: (client: OpportunityClient) => Promise<T>): Promise<T> {
  const client = await database.connect()
  try { await client.query('BEGIN'); const value = await work(client); await client.query('COMMIT'); return value }
  catch (error) { await client.query('ROLLBACK'); throw error }
  finally { client.release() }
}

// Source collection time is authoritative; a fresh download of an old snapshot is still stale.
export const effectiveAvailabilitySql = (alias = 'o') => `CASE WHEN ${alias}.availability='active' AND COALESCE(${alias}.fetched_at,${alias}.snapshot_at,${alias}.last_seen_at)<now()-interval '7 days' THEN 'unknown' ELSE ${alias}.availability END`
export function effectiveAvailability(availability: OpportunityAvailability, dates: { fetchedAt: string | null; snapshotAt: string | null; lastSeenAt: string }, now = Date.now()): OpportunityAvailability {
  const collectedAt = Date.parse(dates.fetchedAt ?? dates.snapshotAt ?? dates.lastSeenAt)
  return availability === 'active' && collectedAt < now - 7 * 86400_000 ? 'unknown' : availability
}

type DateValue = Date | string | null
interface BookmarkRow {
  state: OpportunityBookmark['state']; document_id: string | null; application_id: string | null
  imported_revision: number; last_error: string | null; updated_at: DateValue
}
interface OpportunityRow extends pg.QueryResultRow {
  id: string; source_id: string; source_name: string; title: string; company: string; locations: string[]; country: string; category: string
  recruitment_type: Opportunity['recruitmentType']; employment_type: string; salary: string; experience: string; education: string
  description: string; requirements: string; source_url: string; source_link_kind: Opportunity['sourceLinkKind']; effective_availability: OpportunityAvailability
  revision: number; posted_at: DateValue; source_updated_at: DateValue; fetched_at: DateValue; snapshot_at: DateValue
  first_seen_at: DateValue; last_seen_at: DateValue; updated_at: DateValue; bookmark: BookmarkRow | null
}
const dateString = (value: DateValue): string | null => value instanceof Date ? value.toISOString() : value
export function bookmarkView(row: BookmarkRow): OpportunityBookmark {
  return { state: row.state, documentId: row.document_id, applicationId: row.application_id, importedRevision: row.imported_revision, error: row.last_error, updatedAt: dateString(row.updated_at) ?? '' }
}
function opportunityView(row: OpportunityRow): OpportunityDetail {
  return { id: row.id, sourceId: row.source_id, sourceName: row.source_name, title: row.title, company: row.company, locations: row.locations,
    country: row.country, category: row.category, recruitmentType: row.recruitment_type, employmentType: row.employment_type, salary: row.salary,
    experience: row.experience, education: row.education, summary: row.description.replace(/\s+/g, ' ').slice(0, 240), description: row.description,
    requirements: row.requirements, sourceUrl: row.source_url, sourceLinkKind: row.source_link_kind, availability: row.effective_availability,
    revision: row.revision, postedAt: dateString(row.posted_at), sourceUpdatedAt: dateString(row.source_updated_at), fetchedAt: dateString(row.fetched_at),
    snapshotAt: dateString(row.snapshot_at), firstSeenAt: dateString(row.first_seen_at) ?? '', lastSeenAt: dateString(row.last_seen_at) ?? '',
    updatedAt: dateString(row.updated_at) ?? '', bookmark: row.bookmark ? bookmarkView(row.bookmark) : null }
}
const catalogFrom = `FROM job_assistant.opportunities o JOIN job_assistant.opportunity_sources s ON s.id=o.source_id
  LEFT JOIN job_assistant.opportunity_bookmarks b ON b.opportunity_id=o.id AND b.owner=$1`
const catalogSelect = `SELECT o.*,s.name AS source_name,${effectiveAvailabilitySql()} AS effective_availability,
  CASE WHEN b.owner IS NULL THEN NULL ELSE to_jsonb(b) END AS bookmark ${catalogFrom}`
const literalLike = (value: string) => value.replace(/[\\%_]/g, '\\$&')

export function catalogWhere(query: OpportunityQuery): { sql: string; values: unknown[] } {
  const clauses: string[] = []; const values: unknown[] = []
  const add = (sql: string, value: unknown) => { values.push(value); clauses.push(sql.replaceAll('?', `$${values.length + 1}`)) }
  if (query.q?.trim()) add("(o.title ILIKE ? ESCAPE '\\' OR o.company ILIKE ? ESCAPE '\\' OR o.description ILIKE ? ESCAPE '\\')", `%${literalLike(query.q.trim())}%`)
  for (const [key, column] of [['country', 'country'], ['company', 'company'], ['category', 'category'], ['recruitmentType', 'recruitment_type'], ['sourceId', 'source_id']] as const) {
    if (query[key] !== undefined) add(`o.${column}=?`, query[key])
  }
  if (query.location !== undefined) add('?=ANY(o.locations)', query.location)
  if (query.availability && query.availability !== 'all') add(`${effectiveAvailabilitySql()}=?`, query.availability)
  if (query.savedOnly) clauses.push('b.owner IS NOT NULL')
  return { sql: clauses.length ? `WHERE ${clauses.join(' AND ')}` : '', values }
}

const timestamp = z.string().refine(value => Number.isFinite(Date.parse(value)), 'Invalid source timestamp').nullable()
const jobSchema = z.object({
  externalId: z.string().min(1).max(1000), title: z.string().min(1).max(2000), company: z.string().min(1).max(2000),
  locations: z.array(z.string().max(2000)).max(100), country: z.string().max(300), category: z.string().max(300),
  recruitmentType: z.enum(['social', 'campus', 'internship', 'unknown']), employmentType: z.string().max(1000),
  salary: z.string().max(1000), experience: z.string().max(2000), education: z.string().max(2000),
  description: z.string().max(200000), requirements: z.string().max(100000),
  sourceUrl: z.url().refine(value => ['http:', 'https:'].includes(new URL(value).protocol)), sourceLinkKind: z.enum(['detail', 'board']),
  availability: z.enum(['active', 'unknown', 'missing', 'closed']), postedAt: timestamp, sourceUpdatedAt: timestamp, fetchedAt: timestamp, snapshotAt: timestamp,
})
export const opportunitySnapshotSchema = z.object({ jobs: z.array(jobSchema).max(100000), snapshotAt: timestamp, complete: z.boolean(), expectedCount: z.number().int().nonnegative().nullable(), receivedCount: z.number().int().nonnegative(), warnings: z.array(z.string()) })
export function prepareSnapshot(snapshot: OpportunitySnapshot) {
  const parsed = opportunitySnapshotSchema.safeParse(snapshot)
  if (!parsed.success) throw new AppError(422, 'invalid_snapshot', '来源快照字段不完整或不合法，已保留原目录。')
  const result = parsed.data; const ids = new Set(result.jobs.map(job => job.externalId))
  if (ids.size !== result.jobs.length || result.receivedCount < result.jobs.length) throw new AppError(422, 'invalid_snapshot', '来源快照存在重复岗位或计数不一致，已保留原目录。')
  return { ...result, complete: result.complete && result.receivedCount === result.jobs.length && (result.expectedCount === null || result.expectedCount === result.receivedCount) }
}
export function opportunityContentHash(job: OpportunitySnapshot['jobs'][number]) {
  const { fetchedAt: _fetched, snapshotAt: _snapshot, ...content } = job
  return createHash('sha256').update(JSON.stringify(content)).digest('hex')
}

interface SourceRow extends pg.QueryResultRow {
  id: string; name: string; homepage: string; kind: OpportunitySource['kind']; license: string; status: OpportunitySource['status']; generation: number
  snapshot_at: DateValue; last_attempt_at: DateValue; last_success_at: DateValue; last_error: string | null; total: string; active: string
}
function sourceView(row: SourceRow): OpportunitySource {
  return { id: row.id, name: row.name, homepage: row.homepage, kind: row.kind, license: row.license, status: row.status, total: Number(row.total), active: Number(row.active),
    generation: row.generation, snapshotAt: dateString(row.snapshot_at), lastAttemptAt: dateString(row.last_attempt_at), lastSuccessAt: dateString(row.last_success_at), error: row.last_error }
}
export interface SnapshotCounts { upserted: number; changed: number; missing: number; generation: number }

export class OpportunityStore {
  constructor(private readonly database: OpportunityDatabase) {}

  async list(owner: string, query: OpportunityQuery): Promise<OpportunityPage> {
    const where = catalogWhere(query); const values = [owner, ...where.values]
    const page = Math.max(1, query.page); const pageSize = Math.min(100, Math.max(1, query.pageSize))
    const count = await this.database.query<{ total: string }>(`SELECT count(*) AS total ${catalogFrom} ${where.sql}`, values)
    const rows = await this.database.query<OpportunityRow>(`${catalogSelect} ${where.sql} ORDER BY o.last_seen_at DESC,o.id LIMIT $${values.length + 1} OFFSET $${values.length + 2}`, [...values, pageSize, (page - 1) * pageSize])
    const items = rows.rows.map(row => { const { description: _description, requirements: _requirements, ...item } = opportunityView(row); return item })
    return { items, total: Number(count.rows[0]?.total ?? 0), page, pageSize }
  }

  async detail(owner: string, id: string): Promise<OpportunityDetail> {
    const result = await this.database.query<OpportunityRow>(`${catalogSelect} WHERE o.id=$2`, [owner, id])
    if (!result.rows[0]) throw notFound()
    return opportunityView(result.rows[0])
  }

  async overview(owner: string): Promise<OpportunityOverview> {
    const count = await this.database.query<{ total: string; active: string; companies: string; saved: string }>(`SELECT count(*) AS total,count(*) FILTER(WHERE ${effectiveAvailabilitySql()}='active') AS active,count(DISTINCT o.company) AS companies,count(b.owner) AS saved ${catalogFrom}`, [owner])
    const sources = await this.database.query<SourceRow>(`SELECT s.*,count(o.id) AS total,count(o.id) FILTER(WHERE ${effectiveAvailabilitySql()}='active') AS active FROM job_assistant.opportunity_sources s LEFT JOIN job_assistant.opportunities o ON o.source_id=s.id GROUP BY s.id ORDER BY s.name`)
    const row = count.rows[0]
    return { total: Number(row?.total ?? 0), active: Number(row?.active ?? 0), companies: Number(row?.companies ?? 0), saved: Number(row?.saved ?? 0), sources: sources.rows.map(sourceView) }
  }

  async filters(): Promise<OpportunityFilters> {
    const result: OpportunityFilters = { countries: [], companies: [], locations: [], categories: [], recruitmentTypes: [] }
    for (const [key, expression] of [['countries', 'o.country'], ['companies', 'o.company'], ['locations', 'unnest(o.locations)'], ['categories', 'o.category'], ['recruitmentTypes', 'o.recruitment_type']] as const) {
      const rows = await this.database.query<{ value: string; count: string }>(`SELECT value,count(*) AS count FROM (SELECT ${expression} AS value FROM job_assistant.opportunities o WHERE ${effectiveAvailabilitySql()} IN ('active','unknown')) f WHERE value<>'' GROUP BY value ORDER BY count(*) DESC,value`)
      result[key] = rows.rows.map(row => ({ value: row.value, count: Number(row.count) }))
    }
    return result
  }

  async ensureSource(source: OpportunitySourceDefinition): Promise<void> {
    await this.database.query(`INSERT INTO job_assistant.opportunity_sources(id,name,homepage,kind,license) VALUES($1,$2,$3,$4,$5)
      ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,homepage=EXCLUDED.homepage,kind=EXCLUDED.kind,license=EXCLUDED.license,updated_at=now()`, [source.id, source.name, source.homepage, source.kind, source.license])
  }

  async claimSource(id: string): Promise<string | false> {
    const token = randomUUID()
    const result = await this.database.query(`UPDATE job_assistant.opportunity_sources SET sync_token=$2,lease_until=now()+interval '10 minutes',status='syncing',last_attempt_at=now(),last_error=NULL,updated_at=now() WHERE id=$1 AND (lease_until IS NULL OR lease_until<=now()) RETURNING id`, [id, token])
    return result.rowCount ? token : false
  }

  async commitSnapshot(id: string, token: string, input: OpportunitySnapshot): Promise<SnapshotCounts> {
    const snapshot = prepareSnapshot(input)
    return inTransaction(this.database, async db => {
      const claimed = await db.query<{ generation: number }>(`SELECT generation FROM job_assistant.opportunity_sources WHERE id=$1 AND sync_token=$2 AND lease_until>now() FOR UPDATE`, [id, token])
      if (!claimed.rows[0]) throw new AppError(409, 'source_lease_lost', '来源同步租约已失效，本次快照未写入。')
      const generation = claimed.rows[0].generation + 1
      let changed = 0
      for (let offset = 0; offset < snapshot.jobs.length; offset += 250) changed += await this.upsertBatch(db, id, generation, snapshot.jobs.slice(offset, offset + 250), snapshot.snapshotAt)
      const missing = snapshot.complete ? await this.markMissing(db, id, generation) : 0
      await db.query(`UPDATE job_assistant.opportunity_sources SET generation=$3,snapshot_at=$4,status=$5,last_success_at=CASE WHEN $6 THEN now() ELSE last_success_at END,last_error=$7,sync_token=NULL,lease_until=NULL,updated_at=now() WHERE id=$1 AND sync_token=$2`, [id, token, generation, snapshot.snapshotAt, snapshot.complete ? 'ready' : 'partial', snapshot.complete, snapshot.complete ? null : '来源快照不完整；未出现的旧岗位已保留。'])
      return { upserted: snapshot.jobs.length, changed, missing, generation }
    })
  }

  private async upsertBatch(db: Queryable, id: string, generation: number, jobs: OpportunitySnapshot['jobs'], snapshotAt: string | null) {
    const records = jobs.map(job => ({ id: randomUUID(), ...job, snapshotAt: job.snapshotAt ?? snapshotAt, contentHash: opportunityContentHash(job) }))
    const payload = JSON.stringify(records)
    const changed = await db.query<{ count: string }>(`SELECT count(*) AS count FROM job_assistant.opportunities o JOIN jsonb_to_recordset($2::jsonb) AS x("externalId" TEXT,"contentHash" TEXT,availability TEXT) ON o.external_id=x."externalId" WHERE o.source_id=$1 AND (o.content_hash<>x."contentHash" OR o.availability<>x.availability)`, [id, payload])
    await db.query(`INSERT INTO job_assistant.opportunities AS existing(id,source_id,external_id,title,company,locations,country,category,recruitment_type,employment_type,salary,experience,education,description,requirements,source_url,source_link_kind,availability,content_hash,posted_at,source_updated_at,fetched_at,snapshot_at,seen_generation)
      SELECT x.id,$1,x."externalId",x.title,x.company,x.locations,x.country,x.category,x."recruitmentType",x."employmentType",x.salary,x.experience,x.education,x.description,x.requirements,x."sourceUrl",x."sourceLinkKind",x.availability,x."contentHash",x."postedAt",x."sourceUpdatedAt",x."fetchedAt",x."snapshotAt",$2
      FROM jsonb_to_recordset($3::jsonb) AS x(id UUID,"externalId" TEXT,title TEXT,company TEXT,locations TEXT[],country TEXT,category TEXT,"recruitmentType" TEXT,"employmentType" TEXT,salary TEXT,experience TEXT,education TEXT,description TEXT,requirements TEXT,"sourceUrl" TEXT,"sourceLinkKind" TEXT,availability TEXT,"contentHash" TEXT,"postedAt" TIMESTAMPTZ,"sourceUpdatedAt" TIMESTAMPTZ,"fetchedAt" TIMESTAMPTZ,"snapshotAt" TIMESTAMPTZ)
      ON CONFLICT(source_id,external_id) DO UPDATE SET title=EXCLUDED.title,company=EXCLUDED.company,locations=EXCLUDED.locations,country=EXCLUDED.country,category=EXCLUDED.category,recruitment_type=EXCLUDED.recruitment_type,employment_type=EXCLUDED.employment_type,salary=EXCLUDED.salary,experience=EXCLUDED.experience,education=EXCLUDED.education,description=EXCLUDED.description,requirements=EXCLUDED.requirements,source_url=EXCLUDED.source_url,source_link_kind=EXCLUDED.source_link_kind,availability=EXCLUDED.availability,content_hash=EXCLUDED.content_hash,posted_at=EXCLUDED.posted_at,source_updated_at=EXCLUDED.source_updated_at,fetched_at=EXCLUDED.fetched_at,snapshot_at=EXCLUDED.snapshot_at,seen_generation=EXCLUDED.seen_generation,missing_count=0,last_seen_at=now(),
      revision=existing.revision+CASE WHEN existing.content_hash<>EXCLUDED.content_hash OR existing.availability<>EXCLUDED.availability THEN 1 ELSE 0 END,
      updated_at=CASE WHEN existing.content_hash<>EXCLUDED.content_hash OR existing.availability<>EXCLUDED.availability THEN now() ELSE existing.updated_at END`, [id, generation, payload])
    return Number(changed.rows[0]?.count ?? 0)
  }

  private async markMissing(db: Queryable, id: string, generation: number) {
    const result = await db.query(`UPDATE job_assistant.opportunities SET availability='missing',revision=revision+CASE WHEN availability<>'missing' THEN 1 ELSE 0 END,updated_at=CASE WHEN availability<>'missing' THEN now() ELSE updated_at END,missing_count=missing_count+1 WHERE source_id=$1 AND seen_generation<>$2 AND availability<>'closed' RETURNING id`, [id, generation])
    return result.rowCount ?? 0
  }

  async failSource(id: string, token: string, _safeMessage: string): Promise<void> {
    // Upstream responses may contain request URLs or credentials; persist only a fixed user-safe error.
    await this.database.query(`UPDATE job_assistant.opportunity_sources SET status='failed',last_error=$3,sync_token=NULL,lease_until=NULL,updated_at=now() WHERE id=$1 AND sync_token=$2`, [id, token, '本次来源同步失败；已保留上次成功收录的岗位，请稍后重试。'])
  }
}

export async function opportunityDatabase(): Promise<OpportunityDatabase> { const { pool } = await import('../db.js'); return pool }
const defaultStore = async () => new OpportunityStore(await opportunityDatabase())
export const list = async (owner: string, query: OpportunityQuery) => (await defaultStore()).list(owner, query)
export const detail = async (owner: string, id: string) => (await defaultStore()).detail(owner, id)
export const overview = async (owner: string) => (await defaultStore()).overview(owner)
export const filters = async () => (await defaultStore()).filters()
export const ensureSource = async (source: OpportunitySourceDefinition) => (await defaultStore()).ensureSource(source)
export const claimSource = async (id: string) => (await defaultStore()).claimSource(id)
export const commitSnapshot = async (id: string, token: string, snapshot: OpportunitySnapshot) => (await defaultStore()).commitSnapshot(id, token, snapshot)
export const failSource = async (id: string, token: string, safeMessage: string) => (await defaultStore()).failSource(id, token, safeMessage)
