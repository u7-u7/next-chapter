import { createHash, randomUUID } from 'node:crypto'
import type pg from 'pg'
import { z } from 'zod'
import type { Opportunity, OpportunityAvailability, OpportunityBookmark, OpportunityDetail, OpportunityFilters, OpportunityOverview, OpportunityPage, OpportunityQuery, OpportunitySource } from '../../../shared/opportunities.js'
import { AppError, notFound } from '../errors.js'
import type { OpportunitySnapshot, OpportunitySourceDefinition } from './types.js'
import { recallPatterns, type RecommendationProfile } from './matches.js'
import { laneSize, recommendationPage } from './recommendations.js'
import { chinaLocation, chinaScopeSql } from './china.js'
import { stapplyPolicies } from './source-policy.js'

// Disk-backed sources have separate download and parse deadlines. Reserve two
// more minutes to prepare the snapshot before locking its row for commit.
const diskLeaseMinutes = new Map(Object.entries(stapplyPolicies).filter(([, policy]) => policy.diskFirst)
  .map(([id, policy]) => ['stapply-' + id, 2 * Math.ceil(policy.timeoutMs / 60000) + 2] as const))
export const syncIntervalSql = (hours: '$1' | '$3') =>
  `(CASE WHEN status IN ('failed','partial') OR (status='syncing' AND lease_until<=now()) THEN least(${hours}::integer,6) ELSE ${hours}::integer END * interval '1 hour')`

export interface Queryable {
  query<Row extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values?: unknown[]): Promise<{ rows: Row[]; rowCount: number | null }>
}
export interface OpportunityClient extends Queryable { release(err?: boolean | Error): void }
export interface OpportunityDatabase extends Queryable { connect(): Promise<OpportunityClient> }

export async function inTransaction<T>(database: OpportunityDatabase, work: (client: OpportunityClient) => Promise<T>): Promise<T> {
  const client = await database.connect()
  let destroy = false
  try { await client.query('BEGIN'); const value = await work(client); await client.query('COMMIT'); return value }
  catch (error) {
    try { await client.query('ROLLBACK') } catch { destroy = true }
    throw error
  } finally { client.release(destroy) }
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
  id: string; source_id: string; source_name: string; title: string; company: string; locations: string[]; china_locations: string[]; country: string; category: string
  recruitment_type: Opportunity['recruitmentType']; employment_type: string; salary: string; experience: string; education: string
  description: string; requirements: string; source_url: string; source_link_kind: Opportunity['sourceLinkKind']; effective_availability: OpportunityAvailability
  revision: number; posted_at: DateValue; source_updated_at: DateValue; fetched_at: DateValue; snapshot_at: DateValue
  first_seen_at: DateValue; last_seen_at: DateValue; updated_at: DateValue; bookmark: BookmarkRow | null
  seen_revision: number | null; matches?: string[]; alternatives?: Opportunity['alternatives']; total: string
}
const dateString = (value: DateValue): string | null => value instanceof Date ? value.toISOString() : value
export function bookmarkView(row: BookmarkRow): OpportunityBookmark {
  return { state: row.state, documentId: row.document_id, applicationId: row.application_id, importedRevision: row.imported_revision, error: row.last_error, updatedAt: dateString(row.updated_at) ?? '' }
}
function opportunityView(row: OpportunityRow): OpportunityDetail {
  return { id: row.id, sourceId: row.source_id, sourceName: row.source_name, title: row.title, company: row.company, locations: row.china_locations,
    country: row.country, category: row.category, recruitmentType: row.recruitment_type, employmentType: row.employment_type, salary: row.salary,
    experience: row.experience, education: row.education, summary: row.description.replace(/\s+/g, ' ').slice(0, 240), description: row.description,
    requirements: row.requirements, sourceUrl: row.source_url, sourceLinkKind: row.source_link_kind, availability: row.effective_availability,
    revision: row.revision, postedAt: dateString(row.posted_at), sourceUpdatedAt: dateString(row.source_updated_at), fetchedAt: dateString(row.fetched_at),
    snapshotAt: dateString(row.snapshot_at), firstSeenAt: dateString(row.first_seen_at) ?? '', lastSeenAt: dateString(row.last_seen_at) ?? '',
    favorite: row.seen_revision != null, favoriteUpdated: row.seen_revision != null && row.seen_revision < row.revision,
    matches: row.matches ?? undefined, alternatives: row.alternatives ?? undefined, updatedAt: dateString(row.updated_at) ?? '', bookmark: row.bookmark ? bookmarkView(row.bookmark) : null }
}
const catalogFrom = `FROM job_assistant.opportunities o JOIN job_assistant.opportunity_sources s ON s.id=o.source_id
  LEFT JOIN job_assistant.opportunity_bookmarks b ON b.opportunity_id=o.id AND b.owner=$1
  LEFT JOIN job_assistant.opportunity_favorites f ON f.opportunity_id=o.id AND f.owner=$1`
const catalogFields = `o.*,s.name AS source_name,f.seen_revision,${effectiveAvailabilitySql()} AS effective_availability,
  CASE WHEN b.owner IS NULL THEN NULL ELSE to_jsonb(b) END AS bookmark`
const catalogSelect = `SELECT ${catalogFields} ${catalogFrom}`
const literalLike = (value: string) => value.replace(/[\\%_]/g, '\\$&')

export function catalogWhere(query: OpportunityQuery): { sql: string; values: unknown[] } {
  const clauses: string[] = [chinaScopeSql()]; const values: unknown[] = []
  const add = (sql: string, value: unknown) => { values.push(value); clauses.push(sql.replaceAll('?', `$${values.length + 1}`)) }
  if (query.q?.trim()) add("(o.title ILIKE ? ESCAPE '\\' OR o.company ILIKE ? ESCAPE '\\' OR o.description ILIKE ? ESCAPE '\\' OR o.requirements ILIKE ? ESCAPE '\\')", `%${literalLike(query.q.trim())}%`)
  for (const [key, column] of [['company', 'company'], ['category', 'category'], ['recruitmentType', 'recruitment_type'], ['sourceId', 'source_id']] as const) {
    if (query[key] !== undefined) add(`o.${column}=?`, query[key])
  }
  for (const key of ['salary', 'experience', 'education'] as const) {
    const value = query[key]?.trim()
    if (value) add(`o.${key} ILIKE ? ESCAPE '\\'`, `%${literalLike(value)}%`)
  }
  if (query.changedSince) add('o.updated_at>?::timestamptz', query.changedSince)
  if (query.favoriteOnly) clauses.push('f.owner IS NOT NULL')
  if (query.location !== undefined) add('o.china_locations @> ARRAY[?]::text[]', query.location)
  if ((!query.availability || query.availability === 'open') && !query.savedOnly && !query.favoriteOnly) clauses.push("o.availability IN ('active','unknown')")
  else if (query.availability && query.availability !== 'all' && query.availability !== 'open') add(`${effectiveAvailabilitySql()}=?`, query.availability)
  if (query.savedOnly) clauses.push("b.owner IS NOT NULL AND b.state='ready' AND b.document_id IS NOT NULL")
  return { sql: clauses.length ? `WHERE ${clauses.join(' AND ')}` : '', values }
}

const timestamp = z.string().refine(value => Number.isFinite(Date.parse(value)), 'Invalid source timestamp').nullable()
const jobSchema = z.object({
  externalId: z.string().min(1).max(1000), title: z.string().min(1).max(2000), company: z.string().min(1).max(2000),
  // Verified Moka includes a 3279-character multi-city roster; preserve it without unbounded fields.
  locations: z.array(z.string().max(4096)).max(100), country: z.string().max(300), category: z.string().max(300),
  recruitmentType: z.enum(['social', 'campus', 'internship', 'unknown']), employmentType: z.string().max(1000),
  salary: z.string().max(1000), experience: z.string().max(2000), education: z.string().max(2000),
  description: z.string().max(200000), requirements: z.string().max(100000),
  sourceUrl: z.url().refine(value => ['http:', 'https:'].includes(new URL(value).protocol)), sourceLinkKind: z.enum(['detail', 'board']),
  availability: z.enum(['active', 'unknown', 'missing', 'closed']), postedAt: timestamp, sourceUpdatedAt: timestamp, fetchedAt: timestamp, snapshotAt: timestamp,
})
export const opportunityMaxRows = 250000
const snapshotMetadataSchema = z.object({ snapshotAt: timestamp, complete: z.boolean(), expectedCount: z.number().int().nonnegative().nullable(), receivedCount: z.number().int().nonnegative(), warnings: z.array(z.string()) })
export const opportunitySnapshotSchema = snapshotMetadataSchema.extend({ jobs: z.array(jobSchema).max(opportunityMaxRows) })
export function prepareSnapshot(snapshot: OpportunitySnapshot) {
  const parsed = snapshotMetadataSchema.safeParse(snapshot)
  if (!parsed.success) throw new AppError(422, 'invalid_snapshot', '来源快照字段不完整或不合法，已保留原目录。')
  if (!Array.isArray(snapshot.jobs) || snapshot.jobs.length > opportunityMaxRows) throw new AppError(422, 'invalid_snapshot', '来源快照行数超出已支持上限，已保留原目录。')
  // Validate one row at a time instead of cloning hundreds of MB through a whole-array Zod parse.
  const ids = new Set<string>()
  for (const job of snapshot.jobs) {
    if (!jobSchema.safeParse(job).success) throw new AppError(422, 'invalid_snapshot', '来源快照字段不完整或不合法，已保留原目录。')
    if (ids.has(job.externalId)) throw new AppError(422, 'invalid_snapshot', '来源快照存在重复岗位或计数不一致，已保留原目录。')
    ids.add(job.externalId)
  }
  const result = parsed.data
  if (result.receivedCount < snapshot.jobs.length) throw new AppError(422, 'invalid_snapshot', '来源快照存在重复岗位或计数不一致，已保留原目录。')
  return { ...result, jobs: snapshot.jobs, complete: result.complete && result.receivedCount === snapshot.jobs.length && (result.expectedCount === null || result.expectedCount === result.receivedCount) }
}
export function opportunityContentHash(job: OpportunitySnapshot['jobs'][number]) {
  // Keep the original schema field order stable without copying/parsing the entire source snapshot.
  const content = { externalId: job.externalId, title: job.title, company: job.company, locations: job.locations, country: job.country, category: job.category,
    recruitmentType: job.recruitmentType, employmentType: job.employmentType, salary: job.salary, experience: job.experience, education: job.education,
    description: job.description, requirements: job.requirements, sourceUrl: job.sourceUrl, sourceLinkKind: job.sourceLinkKind, availability: job.availability,
    postedAt: job.postedAt, sourceUpdatedAt: job.sourceUpdatedAt }
  return createHash('sha256').update(JSON.stringify(content)).digest('hex')
}

interface SourceFields {
  id: string; name: string; homepage: string; kind: OpportunitySource['kind']; license: string; status: OpportunitySource['status']; generation: number
  snapshot_at: DateValue; last_attempt_at: DateValue; last_success_at: DateValue; last_error: string | null
}
interface SourceRow extends SourceFields, pg.QueryResultRow { total: string; active: string; companies: string }
interface SourceVersionRow extends SourceFields, pg.QueryResultRow { version_stamp: string }
function sourceView(row: SourceRow): OpportunitySource {
  return { id: row.id, name: row.name, homepage: row.homepage, kind: row.kind, license: row.license, status: row.status, total: Number(row.total), active: Number(row.active), companies: Number(row.companies),
    generation: row.generation, snapshotAt: dateString(row.snapshot_at), lastAttemptAt: dateString(row.last_attempt_at), lastSuccessAt: dateString(row.last_success_at), error: row.last_error }
}
export interface SnapshotCounts { upserted: number; changed: number; missing: number; generation: number }

interface MetadataGroup extends pg.QueryResultRow {
  mask: number; source_id: string | null; value: string | null; cities: string[] | null; total: string; active: string; next_expiry: DateValue
}
interface PublicMetadata {
  total: number; active: number; companies: number; sources: OpportunitySource[]; filters: OpportunityFilters
}
interface MetadataCache {
  epoch: number; value?: { signature: string; expiresAt: number; data: PublicMetadata }
  pending?: { signature: string; epoch: number; promise: Promise<PublicMetadata> }
  sourcesPending?: Promise<SourceVersionRow[]>
}
const publicMetadataCaches = new WeakMap<OpportunityDatabase, MetadataCache>()
const metadataTtlMs = 30_000
const publicNameOrder = new Intl.Collator('zh-CN').compare
function metadataCache(database: OpportunityDatabase): MetadataCache {
  let state = publicMetadataCaches.get(database)
  if (!state) { state = { epoch: 0 }; publicMetadataCaches.set(database, state) }
  return state
}
function invalidatePublicMetadata(database: OpportunityDatabase) {
  const state = metadataCache(database); state.epoch++; state.value = undefined
}
async function sourceVersions(database: OpportunityDatabase, state?: MetadataCache): Promise<SourceVersionRow[]> {
  if (state?.sourcesPending) return state.sourcesPending
  const promise = database.query<SourceVersionRow>(`SELECT id,name,homepage,kind,license,CASE WHEN status='syncing' AND lease_until<=now() THEN 'failed' ELSE status END AS status,generation,snapshot_at,last_attempt_at,last_success_at,last_error,extract(epoch FROM updated_at)::text AS version_stamp FROM job_assistant.opportunity_sources ORDER BY id`).then(result => result.rows)
  if (state) state.sourcesPending = promise
  try { return await promise }
  finally { if (state?.sourcesPending === promise) state.sourcesPending = undefined }
}

const metadataGroupsSql = `SELECT mask,source_id,CASE mask WHEN 23 THEN company WHEN 27 THEN category WHEN 29 THEN recruitment_type END AS value,
  CASE WHEN mask=30 THEN china_locations END AS cities,total,active,CASE WHEN mask=31 THEN next_expiry END AS next_expiry FROM (
  SELECT GROUPING(source_id,company,category,recruitment_type,china_locations)::int AS mask,source_id,company,category,recruitment_type,china_locations,
  count(*)::text AS total,count(*) FILTER(WHERE availability='active' AND COALESCE(fetched_at,snapshot_at,last_seen_at)>=now()-interval '7 days')::text AS active,
  min(COALESCE(fetched_at,snapshot_at,last_seen_at)+interval '7 days') FILTER(WHERE availability='active' AND COALESCE(fetched_at,snapshot_at,last_seen_at)>=now()-interval '7 days') AS next_expiry
  FROM job_assistant.opportunities o WHERE ${chinaScopeSql()}
  GROUP BY GROUPING SETS((),(source_id),(company),(source_id,company),(category),(recruitment_type),(china_locations))) grouped`

function assemblePublicMetadata(rows: MetadataGroup[], versions: SourceVersionRow[]): { data: PublicMetadata; expiresAt: number } {
  const filters: OpportunityFilters = { countries: [], companies: [], locations: [], categories: [], recruitmentTypes: [] }
  const sources = new Map(versions.map(row => [row.id, sourceView({ ...row, total: '0', active: '0', companies: '0' })]))
  const cityCounts = new Map<string, number>()
  let total = 0, active = 0, companies = 0, expiresAt = Date.now() + metadataTtlMs
  for (const row of rows) {
    const count = Number(row.total)
    if (row.mask === 31) {
      total = count; active = Number(row.active)
      if (row.next_expiry) expiresAt = Math.min(expiresAt, Date.parse(dateString(row.next_expiry) ?? ''))
    } else if (row.mask === 15 && row.source_id) {
      const source = sources.get(row.source_id); if (source) { source.total = count; source.active = Number(row.active) }
    } else if (row.mask === 7 && row.source_id) {
      const source = sources.get(row.source_id); if (source) source.companies++
    } else if (row.mask === 30) {
      for (const city of row.cities ?? []) if (city) cityCounts.set(city, (cityCounts.get(city) ?? 0) + count)
    } else {
      if (row.mask === 23) companies++
      const field = row.mask === 23 ? 'companies' : row.mask === 27 ? 'categories' : row.mask === 29 ? 'recruitmentTypes' : undefined
      if (field && row.value) filters[field].push({ value: row.value, count })
    }
  }
  filters.locations = [...cityCounts].map(([value, count]) => ({ value, count }))
  for (const facets of [filters.companies, filters.locations, filters.categories, filters.recruitmentTypes]) facets.sort((a, b) => b.count - a.count || publicNameOrder(a.value, b.value))
  return { data: { total, active, companies, sources: [...sources.values()].sort((a, b) => publicNameOrder(a.name, b.name)), filters }, expiresAt }
}

class MetadataChanged extends Error {}
async function loadPublicMetadata(database: OpportunityDatabase, state: MetadataCache, versions: SourceVersionRow[], signature: string, epoch: number): Promise<PublicMetadata> {
  const rows = await inTransaction(database, async client => {
    // Bound this one coalesced read, not the pool/server defaults. Avoid spilling wide grouping keys to disk.
    await client.query("SET LOCAL transaction_read_only=on; SET LOCAL work_mem='32MB'; SET LOCAL jit=off")
    return client.query<MetadataGroup>(metadataGroupsSql)
  })
  // A single aggregate statement owns all counts. Recheck its surrounding source version before publishing the cache.
  const after = await sourceVersions(database)
  if (state.epoch !== epoch || JSON.stringify(after) !== signature) throw new MetadataChanged()
  const value = assemblePublicMetadata(rows.rows, versions)
  state.value = { ...value, signature }
  return value.data
}
async function publicMetadata(database: OpportunityDatabase): Promise<PublicMetadata> {
  const state = metadataCache(database)
  for (let attempt = 0; attempt < 3; attempt++) {
    const versions = await sourceVersions(database, state), signature = JSON.stringify(versions)
    if (state.value?.signature === signature && state.value.expiresAt > Date.now()) return state.value.data
    const epoch = state.epoch
    let pending = state.pending
    if (!pending || pending.signature !== signature || pending.epoch !== epoch) {
      pending = { signature, epoch, promise: loadPublicMetadata(database, state, versions, signature, epoch) }
      state.pending = pending
    }
    try { return await pending.promise }
    catch (error) { if (!(error instanceof MetadataChanged)) throw error }
    finally { if (state.pending === pending) state.pending = undefined }
  }
  throw new AppError(503, 'catalog_refreshing', '岗位目录正在更新，请稍后重新读取统计。')
}

export class OpportunityStore {
  constructor(private readonly database: OpportunityDatabase) {}

  async list(owner: string, query: OpportunityQuery, profile?: RecommendationProfile): Promise<OpportunityPage> {
    // Links saved before the city picker can contain the original spelling (for example Shanghai).
    const cities = query.location ? chinaLocation('', [query.location]).cities : []
    const location = cities.length === 1 ? cities[0] : query.location
    const where = catalogWhere({ ...query, location }); const values = [owner, ...where.values]
    const page = Math.max(1, query.page); const pageSize = Math.min(100, Math.max(1, query.pageSize))
    const canonical = location && location !== query.location ? { canonicalLocation: location } : {}
    if (profile) {
      // Three lanes preserve exact interests, adjacent roles and recent long-tail
      // openings. Rank only IDs before reading the bounded JD excerpts.
      const direct = '$' + (values.length + 1), related = '$' + (values.length + 2)
      const rows = await this.database.query<OpportunityRow>(`WITH pool AS (
        SELECT o.id, CASE WHEN o.title ~* ${direct} THEN 0
          WHEN concat_ws(' ',o.title,o.category) ~* ${related} THEN 1 ELSE 2 END AS lane,
          CASE ${effectiveAvailabilitySql()} WHEN 'active' THEN 0 WHEN 'unknown' THEN 1 WHEN 'missing' THEN 2 ELSE 3 END AS priority,
          greatest(o.posted_at,o.source_updated_at,o.first_seen_at) AS recent
        ${catalogFrom} ${where.sql}
      ), shortlist AS (
        SELECT id,row_number() OVER (PARTITION BY lane ORDER BY priority,recent DESC NULLS LAST,id) AS position FROM pool
      )
      SELECT o.id,o.source_id,o.company,o.title,o.china_locations,o.country,o.category,o.recruitment_type,o.employment_type,
        o.salary,o.experience,o.education,left(o.description,1200) AS description,left(o.requirements,1200) AS requirements,
        o.source_url,o.source_link_kind,o.revision,o.posted_at,o.source_updated_at,o.fetched_at,o.snapshot_at,o.first_seen_at,
        o.last_seen_at,o.updated_at,s.name AS source_name,f.seen_revision,${effectiveAvailabilitySql()} AS effective_availability,
        CASE WHEN b.owner IS NULL THEN NULL ELSE to_jsonb(b)-'imported_snapshot' END AS bookmark,p.position
      ${catalogFrom} JOIN shortlist p ON p.id=o.id WHERE p.position<=${laneSize + 1}`, [...values,...recallPatterns(profile)])
      const pool = rows.rows.filter(row => Number(row.position) <= laneSize)
      return { ...recommendationPage(pool.map(opportunityView), profile, { ...query, page, pageSize }, pool.length !== rows.rows.length), ...canonical }
    }
    // In private collections, keep separate links to each saved receipt.
    const collapse = !query.favoriteOnly && !query.savedOnly && !query.sourceId
    // On the full catalog, only companies listed by multiple sources need a
    // per-job identity. Avoid a second catalog scan for selective searches.
    const sharedCompanies = collapse && !where.values.length ? `AND lower(trim(o.company)) IN (
      SELECT lower(trim(company)) FROM job_assistant.opportunities WHERE china_eligible
      GROUP BY 1 HAVING min(source_id)<>max(source_id))` : ''
    // catalogWhere binds the escaped search pattern immediately after the owner.
    // Within the same availability, prefer job titles over incidental mentions
    // in a long description. Keep grouping and both paging orders identical.
    const matchRank = query.q?.trim()
      ? `CASE WHEN o.title ILIKE $2 ESCAPE '\\' THEN 0 WHEN o.company ILIKE $2 ESCAPE '\\' THEN 1 ELSE 2 END`
      : '0'
    const rank = 'priority,match_rank,week DESC NULLS LAST,id'
    const rows = await this.database.query<OpportunityRow>(`WITH ranked AS MATERIALIZED (
      SELECT o.id,o.source_id,${matchRank} AS match_rank,
        CASE WHEN ${collapse} AND cardinality(o.china_locations)>0 ${sharedCompanies} THEN md5(ROW(lower(trim(o.company)),lower(trim(o.title)),o.china_locations,o.recruitment_type)::text)::uuid END AS identity_key,
        CASE ${effectiveAvailabilitySql()} WHEN 'active' THEN 0 WHEN 'unknown' THEN 1 WHEN 'missing' THEN 2 ELSE 3 END AS priority,
        date_trunc('week', greatest(o.posted_at,o.source_updated_at) AT TIME ZONE 'Asia/Shanghai') AS week
      ${catalogFrom} ${where.sql}
    ), duplicates AS (
      SELECT identity_key,array_agg(id ORDER BY ${rank}) AS ids FROM ranked
      WHERE identity_key IS NOT NULL GROUP BY identity_key HAVING min(source_id)<>max(source_id)
    ), visible AS (
      SELECT r.*,d.ids FROM ranked r LEFT JOIN duplicates d USING(identity_key) WHERE d.ids IS NULL OR d.ids[1]=r.id
    ), page AS (
      SELECT * FROM visible ORDER BY ${rank} LIMIT $${values.length + 1} OFFSET $${values.length + 2}
    )
    SELECT ${catalogFields},counts.total,
      (SELECT jsonb_agg(jsonb_build_object('id',a.id,'sourceName',src.name,'sourceUrl',a.source_url,
        'sourceLinkKind',a.source_link_kind,'availability',${effectiveAvailabilitySql('a')}) ORDER BY src.name,a.id)
        FROM job_assistant.opportunities a JOIN job_assistant.opportunity_sources src ON src.id=a.source_id
        WHERE a.id=ANY(p.ids) AND a.id<>p.id) AS alternatives
    ${catalogFrom} JOIN page p ON p.id=o.id
    RIGHT JOIN (SELECT count(*) AS total FROM visible) counts ON TRUE ORDER BY p.priority,p.match_rank,p.week DESC NULLS LAST,p.id`, [...values, pageSize, (page - 1) * pageSize])
    const items = rows.rows.filter(row => row.id).map(row => { const { description: _description, requirements: _requirements, ...item } = opportunityView(row); return item })
    return { items, total: Number(rows.rows[0]?.total ?? 0), page, pageSize, ...canonical }
  }

  async detail(owner: string, id: string): Promise<OpportunityDetail> {
    const result = await this.database.query<OpportunityRow>(`${catalogSelect} WHERE o.id=$2 AND ${chinaScopeSql()}`, [owner, id])
    if (!result.rows[0]) throw notFound()
    return opportunityView(result.rows[0])
  }

  async overview(owner: string): Promise<OpportunityOverview> {
    // Only public facts are shared. A bookmark count is always read for this owner, including on cache hits.
    const metadata = await publicMetadata(this.database)
    const saved = await this.database.query<{ saved: string }>(`SELECT count(*) AS saved FROM job_assistant.opportunity_bookmarks b JOIN job_assistant.opportunities o ON o.id=b.opportunity_id WHERE b.owner=$1 AND b.state='ready' AND b.document_id IS NOT NULL AND ${chinaScopeSql()}`, [owner])
    return { total: metadata.total, active: metadata.active, companies: metadata.companies, saved: Number(saved.rows[0]?.saved ?? 0), sources: structuredClone(metadata.sources) }
  }

  async filters(): Promise<OpportunityFilters> {
    return structuredClone((await publicMetadata(this.database)).filters)
  }

  async ensureSource(source: OpportunitySourceDefinition): Promise<void> {
    await this.database.query(`INSERT INTO job_assistant.opportunity_sources(id,name,homepage,kind,license) VALUES($1,$2,$3,$4,$5)
      ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,homepage=EXCLUDED.homepage,kind=EXCLUDED.kind,license=EXCLUDED.license,updated_at=now()`, [source.id, source.name, source.homepage, source.kind, source.license])
    invalidatePublicMetadata(this.database)
  }

  async claimSource(id: string, minimumHours = 0): Promise<string | false> {
    const token = randomUUID()
    const result = await this.database.query(`UPDATE job_assistant.opportunity_sources SET sync_token=$2,lease_until=now()+$4::integer * interval '1 minute',status='syncing',last_attempt_at=now(),last_error=NULL,updated_at=now()
      WHERE id=$1 AND (lease_until IS NULL OR lease_until<=now())
        AND ($3::integer=0 OR last_attempt_at IS NULL OR last_attempt_at<=now()-${syncIntervalSql('$3')})
      RETURNING id`, [id, token, minimumHours, diskLeaseMinutes.get(id) ?? 10])
    if (result.rowCount) invalidatePublicMetadata(this.database)
    return result.rowCount ? token : false
  }

  async commitSnapshot(id: string, token: string, input: OpportunitySnapshot): Promise<SnapshotCounts> {
    const snapshot = prepareSnapshot(input)
    const result = await inTransaction(this.database, async db => {
      const claimed = await db.query<{ generation: number }>(`SELECT generation FROM job_assistant.opportunity_sources WHERE id=$1 AND sync_token=$2 AND lease_until>now() FOR UPDATE`, [id, token])
      if (!claimed.rows[0]) throw new AppError(409, 'source_lease_lost', '来源同步租约已失效，本次快照未写入。')
      const generation = claimed.rows[0].generation + 1
      let changed = 0
      for (let offset = 0; offset < snapshot.jobs.length; offset += 250) changed += await this.upsertBatch(db, id, generation, snapshot.jobs.slice(offset, offset + 250), snapshot.snapshotAt)
      const missing = snapshot.complete ? await this.markMissing(db, id, generation) : 0
      await db.query(`UPDATE job_assistant.opportunity_sources SET generation=$3,snapshot_at=$4,status=$5,last_success_at=CASE WHEN $6 THEN now() ELSE last_success_at END,last_error=$7,sync_token=NULL,lease_until=NULL,updated_at=now() WHERE id=$1 AND sync_token=$2`, [id, token, generation, snapshot.snapshotAt, snapshot.complete ? 'ready' : 'partial', snapshot.complete, snapshot.complete ? null : '来源快照不完整；未出现的旧岗位已保留。'])
      return { upserted: snapshot.jobs.length, changed, missing, generation }
    })
    invalidatePublicMetadata(this.database)
    return result
  }

  private async upsertBatch(db: Queryable, id: string, generation: number, jobs: OpportunitySnapshot['jobs'], snapshotAt: string | null) {
    const records = jobs.map(job => ({ id: randomUUID(), ...job, ...chinaLocation(job.country, job.locations), snapshotAt: job.snapshotAt ?? snapshotAt, contentHash: opportunityContentHash(job) }))
    const payload = JSON.stringify(records)
    const changed = await db.query<{ count: string }>(`SELECT count(*) AS count FROM job_assistant.opportunities o JOIN jsonb_to_recordset($2::jsonb) AS x("externalId" TEXT,"contentHash" TEXT,availability TEXT) ON o.external_id=x."externalId" WHERE o.source_id=$1 AND (o.content_hash<>x."contentHash" OR o.availability<>x.availability)`, [id, payload])
    await db.query(`INSERT INTO job_assistant.opportunities AS existing(id,source_id,external_id,title,company,locations,china_eligible,china_locations,country,category,recruitment_type,employment_type,salary,experience,education,description,requirements,source_url,source_link_kind,availability,content_hash,posted_at,source_updated_at,fetched_at,snapshot_at,seen_generation)
      SELECT x.id,$1,x."externalId",x.title,x.company,x.locations,x.eligible,x.cities,x.country,x.category,x."recruitmentType",x."employmentType",x.salary,x.experience,x.education,x.description,x.requirements,x."sourceUrl",x."sourceLinkKind",x.availability,x."contentHash",x."postedAt",x."sourceUpdatedAt",x."fetchedAt",x."snapshotAt",$2
      FROM jsonb_to_recordset($3::jsonb) AS x(id UUID,"externalId" TEXT,title TEXT,company TEXT,locations TEXT[],eligible BOOLEAN,cities TEXT[],country TEXT,category TEXT,"recruitmentType" TEXT,"employmentType" TEXT,salary TEXT,experience TEXT,education TEXT,description TEXT,requirements TEXT,"sourceUrl" TEXT,"sourceLinkKind" TEXT,availability TEXT,"contentHash" TEXT,"postedAt" TIMESTAMPTZ,"sourceUpdatedAt" TIMESTAMPTZ,"fetchedAt" TIMESTAMPTZ,"snapshotAt" TIMESTAMPTZ)
      ON CONFLICT(source_id,external_id) DO UPDATE SET title=EXCLUDED.title,company=EXCLUDED.company,locations=EXCLUDED.locations,china_eligible=EXCLUDED.china_eligible,china_locations=EXCLUDED.china_locations,country=EXCLUDED.country,category=EXCLUDED.category,recruitment_type=EXCLUDED.recruitment_type,employment_type=EXCLUDED.employment_type,salary=EXCLUDED.salary,experience=EXCLUDED.experience,education=EXCLUDED.education,description=EXCLUDED.description,requirements=EXCLUDED.requirements,source_url=EXCLUDED.source_url,source_link_kind=EXCLUDED.source_link_kind,availability=EXCLUDED.availability,content_hash=EXCLUDED.content_hash,posted_at=EXCLUDED.posted_at,source_updated_at=EXCLUDED.source_updated_at,fetched_at=EXCLUDED.fetched_at,snapshot_at=EXCLUDED.snapshot_at,seen_generation=EXCLUDED.seen_generation,missing_count=0,last_seen_at=now(),
      revision=existing.revision+CASE WHEN existing.content_hash<>EXCLUDED.content_hash OR existing.availability<>EXCLUDED.availability THEN 1 ELSE 0 END,
      updated_at=CASE WHEN existing.content_hash<>EXCLUDED.content_hash OR existing.availability<>EXCLUDED.availability THEN now() ELSE existing.updated_at END`, [id, generation, payload])
    return Number(changed.rows[0]?.count ?? 0)
  }

  private async markMissing(db: Queryable, id: string, generation: number) {
    const result = await db.query(`UPDATE job_assistant.opportunities SET availability='missing',revision=revision+CASE WHEN availability<>'missing' THEN 1 ELSE 0 END,updated_at=CASE WHEN availability<>'missing' THEN now() ELSE updated_at END,missing_count=missing_count+1 WHERE source_id=$1 AND seen_generation<>$2 AND availability<>'closed' RETURNING id`, [id, generation])
    return result.rowCount ?? 0
  }

  async failSource(id: string, token: string, code: string): Promise<void> {
    // Upstream responses may contain request URLs or credentials; persist only a fixed user-safe error.
    const reason = code === 'job_source_address' ? '来源地址解析异常，请检查 DNS 或代理设置。'
      : code === 'job_source_timeout' ? '读取来源或处理快照超时，请稍后重试该来源。'
      : code === 'job_source_manifest' ? '来源清单不符合要求，请核对文件大小、行数和格式。'
      : '本次来源同步失败，请稍后重试。'
    const result = await this.database.query(`UPDATE job_assistant.opportunity_sources SET status='failed',last_error=$3,sync_token=NULL,lease_until=NULL,updated_at=now() WHERE id=$1 AND sync_token=$2`, [id, token, reason + '已保留上次成功收录的岗位。'])
    if (result.rowCount) invalidatePublicMetadata(this.database)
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
export const failSource = async (id: string, token: string, code: string) => (await defaultStore()).failSource(id, token, code)
