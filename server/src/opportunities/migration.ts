import { readFile } from 'node:fs/promises'
import { chinaLocation } from './china.js'
import { inTransaction, type OpportunityDatabase, type Queryable } from './store.js'

async function backfillLocations(client: Queryable) {
  let after = '00000000-0000-0000-0000-000000000000'
  for (;;) {
    const page = await client.query<{ id: string; country: string; locations: string[] }>(
      'SELECT id,country,locations FROM job_assistant.opportunities WHERE id>$1 ORDER BY id LIMIT 1000', [after],
    )
    if (!page.rows.length) return
    const rows = page.rows.map(row => ({ id: row.id, ...chinaLocation(row.country, row.locations) }))
    await client.query(
      'UPDATE job_assistant.opportunities o SET china_eligible=x.eligible,china_locations=x.cities ' +
      'FROM jsonb_to_recordset($1::jsonb) AS x(id UUID,eligible BOOLEAN,cities TEXT[]) WHERE o.id=x.id ' +
      'AND (o.china_eligible,o.china_locations) IS DISTINCT FROM (x.eligible,x.cities)', [JSON.stringify(rows)],
    )
    after = rows[rows.length - 1]!.id
  }
}

/** Startup and the local maintenance command share the same atomic schema upgrades. */
export async function applyOpportunityMigration(database: OpportunityDatabase, rebuildLocations = false): Promise<void> {
  await inTransaction(database, async client => {
    await client.query("SELECT pg_advisory_xact_lock(hashtextextended('job_assistant:opportunities:migration:001',0))")
    await client.query(await readFile(new URL('../../migrations/001_opportunities.sql', import.meta.url), 'utf8'))
  })
  await inTransaction(database, async client => {
    await client.query("SELECT pg_advisory_xact_lock(hashtextextended('job_assistant:opportunities:migration:002',0))")
    // The projection, both indexes and the initial backfill commit together. Ordinary restarts skip the scan.
    const prior = await client.query<{ done: boolean; recent: boolean }>(
      "SELECT to_regclass('job_assistant.opportunities_china_locations_idx') IS NOT NULL AS done, " +
      "to_regclass('job_assistant.opportunities_china_recent_idx') IS NOT NULL AS recent",
    )
    const { done, recent } = prior.rows[0] ?? { done: false, recent: false }
    if (!done || !recent) {
      await client.query(await readFile(new URL('../../migrations/002_opportunity_china.sql', import.meta.url), 'utf8'))
    } else if (rebuildLocations) {
      // A manual rebuild needs a stable source table; everyone can still browse it during the backfill.
      await client.query('LOCK TABLE job_assistant.opportunities IN SHARE ROW EXCLUSIVE MODE')
    }
    if (!done || rebuildLocations) await backfillLocations(client)
  })
  await inTransaction(database, async client => {
    await client.query("SELECT pg_advisory_xact_lock(hashtextextended('job_assistant:opportunities:migration:005',0))")
    await client.query(await readFile(new URL('../../migrations/005_opportunity_discovery.sql', import.meta.url), 'utf8'))
  })
}
