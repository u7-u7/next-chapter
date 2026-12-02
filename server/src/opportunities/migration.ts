import { readFile } from 'node:fs/promises'
import type { OpportunityClient, OpportunityDatabase, Queryable } from './store.js'

// Reused by local application startup and the explicit maintenance CLI.
export async function applyOpportunityMigration(database: OpportunityDatabase | OpportunityClient): Promise<void> {
  const sql = await readFile(new URL('../../migrations/001_opportunities.sql', import.meta.url), 'utf8')
  const ownsClient = 'connect' in database
  const client: Queryable = ownsClient ? await database.connect() : database
  try {
    await client.query('BEGIN')
    await client.query("SELECT pg_advisory_xact_lock(hashtextextended('job_assistant:opportunities:migration:001',0))")
    await client.query(sql)
    await client.query('COMMIT')
  } catch (error) { await client.query('ROLLBACK'); throw error }
  finally { if (ownsClient && 'release' in client && typeof client.release === 'function') client.release() }
}
