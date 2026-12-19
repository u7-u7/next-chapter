import { randomUUID } from 'node:crypto'
import { z } from 'zod'
import type { CatalogSearch, CatalogWatchlist } from '../../../shared/opportunities.js'
import { AppError, notFound } from '../errors.js'
import { chinaScopeSql, chinaLocation } from './china.js'
import { catalogWhere, inTransaction, type OpportunityDatabase } from './store.js'

const term = z.string().trim().min(1).max(100).optional()
export const searchCriteria = z.object({
  q: z.string().trim().max(300).optional(), location: z.string().max(120).optional(),
  company: z.string().max(2000).optional(), category: z.string().max(300).optional(), sourceId: z.string().max(100).optional(),
  recruitmentType: z.enum(['social', 'campus', 'internship', 'unknown']).optional(),
  availability: z.enum(['active', 'unknown', 'missing', 'closed', 'all', 'open']).default('open'),
  salary: term, experience: term, education: term,
}).strict()

export interface FavoriteUpdate { id: string; revision: number; title: string; company: string }

// PostgreSQL now() stamps every row at transaction start. A large import can remain
// invisible for minutes. Only acknowledge changes up to the oldest live sync claim.
const catalogCheckpoint = `(SELECT coalesce(min(last_attempt_at),now()) FROM job_assistant.opportunity_sources
  WHERE status='syncing' AND lease_until>now())`

export class CatalogWatchStore {
  constructor(private readonly db: OpportunityDatabase) {}

  async favorite(owner: string, id: string, revision: number | null) {
    if (revision === null) {
      await this.db.query('DELETE FROM job_assistant.opportunity_favorites WHERE owner=$1 AND opportunity_id=$2', [owner, id])
      return
    }
    const result = await this.db.query(`INSERT INTO job_assistant.opportunity_favorites AS f(owner,opportunity_id,seen_revision)
      SELECT $1,o.id,$3 FROM job_assistant.opportunities o WHERE o.id=$2 AND ${chinaScopeSql()} AND o.revision>=$3
      ON CONFLICT(owner,opportunity_id) DO UPDATE SET seen_revision=greatest(f.seen_revision,excluded.seen_revision)`, [owner, id, revision])
    if (!result.rowCount) throw notFound()
  }

  async save(owner: string, criteria: z.infer<typeof searchCriteria>) {
    const cities = criteria.location && chinaLocation('', [criteria.location]).cities
    if (cities && cities.length === 1) criteria.location = cities[0]
    await inTransaction(this.db, async client => {
      await client.query("SELECT pg_advisory_xact_lock(hashtextextended('catalog-search:' || $1,0))", [owner])
      const prior = await client.query<{ identical: boolean }>('SELECT criteria=$2::jsonb AS identical FROM job_assistant.opportunity_searches WHERE owner=$1', [owner, criteria])
      if (prior.rows.some(row => row.identical)) throw new AppError(409, 'search_exists', '这组条件已保存，可以在「我的搜索」查看。')
      if (prior.rows.length >= 10) throw new AppError(409, 'search_limit', '最多保留 10 组搜索，请先移除不再使用的条件。')
      await client.query(`INSERT INTO job_assistant.opportunity_searches(owner,id,criteria,seen_at) VALUES($1,$2,$3,${catalogCheckpoint})`, [owner, randomUUID(), criteria])
    })
  }

  async change(owner: string, id: string, action: 'delete' | { subscribed: boolean } | { checkedAt: string }) {
    const result = action === 'delete'
      ? await this.db.query('DELETE FROM job_assistant.opportunity_searches WHERE owner=$1 AND id=$2', [owner, id])
      : 'subscribed' in action
        ? await this.db.query(`UPDATE job_assistant.opportunity_searches SET subscribed=$3,seen_at=CASE WHEN subscribed<>$3 THEN ${catalogCheckpoint} ELSE seen_at END WHERE owner=$1 AND id=$2`, [owner, id, action.subscribed])
        : await this.db.query(`UPDATE job_assistant.opportunity_searches SET seen_at=greatest(seen_at,least(${catalogCheckpoint},$3::timestamptz)) WHERE owner=$1 AND id=$2`, [owner, id, action.checkedAt])
    if (!result.rowCount) throw notFound()
  }

  async read(owner: string, changes?: Map<string, string>, favorites?: FavoriteUpdate[]): Promise<CatalogWatchlist> {
    const { rows } = await this.db.query<{ id: string; criteria: unknown; subscribed: boolean; seen_at: string }>(
      `SELECT id,criteria,subscribed,to_char(seen_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') AS seen_at
       FROM job_assistant.opportunity_searches WHERE owner=$1 ORDER BY created_at DESC LIMIT 10`, [owner])
    const summary = await this.db.query<{ checked_at: string; updates: string; favorites: FavoriteUpdate[] | null }>(`SELECT to_char(${catalogCheckpoint} AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') AS checked_at,count(*) AS updates,
      ${favorites ? `json_agg(json_build_object('id',o.id,'revision',o.revision,'title',o.title,'company',o.company) ORDER BY o.updated_at DESC,o.id)` : 'NULL'} AS favorites
      FROM job_assistant.opportunity_favorites f JOIN job_assistant.opportunities o ON o.id=f.opportunity_id
      WHERE f.owner=$1 AND ${chinaScopeSql()} AND f.seen_revision<o.revision`, [owner])
    const checkedAt = summary.rows[0]!.checked_at
    for (const item of summary.rows[0]?.favorites ?? []) favorites?.push(item)
    const searches: CatalogSearch[] = []
    for (const row of rows) {
      const criteria = searchCriteria.parse(row.criteria), seenAt = row.seen_at
      let updates = 0
      if (row.subscribed) {
        // Restrict to the delta first. No joins with private bookmarks, documents or other owners.
        const where = catalogWhere({ ...criteria, changedSince: seenAt, page: 1, pageSize: 1 })
        const count = await this.db.query<{ total: string; latest: string }>(`SELECT count(*) AS total,max(o.updated_at)::text AS latest FROM job_assistant.opportunities o ${where.sql} AND o.updated_at<=$1`, [checkedAt, ...where.values])
        updates = Number(count.rows[0]?.total ?? 0)
        if (count.rows[0]?.latest) changes?.set(row.id, count.rows[0].latest)
      }
      searches.push({ id: row.id, criteria, subscribed: row.subscribed, seenAt, updates })
    }
    return { searches, favoriteUpdates: Number(summary.rows[0]?.updates ?? 0), checkedAt }
  }
}
