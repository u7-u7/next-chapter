import pg from 'pg'
import { liveLease } from './ai/lease.js'
import { readFile } from 'node:fs/promises'
import { config } from './config.js'
import { applyOpportunityMigration } from './opportunities/migration.js'
export const pool = new pg.Pool({ connectionString: config.DATABASE_URL, max: 8, connectionTimeoutMillis: 5000 })
export async function initializeDatabase() {
  // Migrations use separate transactions. Hold the startup lock on a
  // dedicated connection, so it can never leak back into the shared pool.
  const lock = new pg.Client({ connectionString: config.DATABASE_URL, connectionTimeoutMillis: 5000 })
  await lock.connect()
  try {
    await lock.query("SELECT pg_advisory_lock(hashtextextended('job_assistant:startup',0))")
    await migrate()
  } finally { await lock.end() }
}
async function migrate() {
  // The app owns this schema only. RAG tables and migrations remain service-owned.
  await pool.query(`CREATE SCHEMA IF NOT EXISTS job_assistant;
    CREATE TABLE IF NOT EXISTS job_assistant.credentials (
      owner TEXT NOT NULL, provider TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 1,
      enabled BOOLEAN NOT NULL DEFAULT TRUE, ciphertext TEXT, updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
      tested_at TIMESTAMPTZ, PRIMARY KEY(owner,provider)
    );
    CREATE TABLE IF NOT EXISTS job_assistant.preferences (
      owner TEXT PRIMARY KEY, provider_id TEXT NOT NULL DEFAULT 'deepseek', model_id TEXT NOT NULL DEFAULT 'deepseek-flash',
      allow_ai BOOLEAN NOT NULL DEFAULT FALSE, daily_limit INTEGER NOT NULL DEFAULT 10 CHECK(daily_limit BETWEEN 0 AND 10000),
      revision INTEGER NOT NULL DEFAULT 0
    );
    CREATE TABLE IF NOT EXISTS job_assistant.usage (
      owner TEXT NOT NULL, day DATE NOT NULL, requests INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(owner,day)
    );
    CREATE TABLE IF NOT EXISTS job_assistant.sessions (
      id UUID PRIMARY KEY, owner TEXT NOT NULL, kind TEXT NOT NULL, title TEXT NOT NULL,
      document_ids JSONB NOT NULL DEFAULT '[]', source_pins JSONB NOT NULL DEFAULT '[]', messages JSONB NOT NULL DEFAULT '[]', pi_messages JSONB NOT NULL DEFAULT '[]',
      updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
    );
    CREATE TABLE IF NOT EXISTS job_assistant.tasks (
      id UUID PRIMARY KEY, owner TEXT NOT NULL, request_key TEXT NOT NULL, kind TEXT NOT NULL,
      session_id UUID REFERENCES job_assistant.sessions(id) ON DELETE CASCADE,
      provider_id TEXT NOT NULL, credential_revision INTEGER NOT NULL,
      status TEXT NOT NULL, output TEXT NOT NULL DEFAULT '', error TEXT,
      citations JSONB NOT NULL DEFAULT '[]', usage JSONB, input JSONB NOT NULL DEFAULT '{}',
      created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
      UNIQUE(owner,request_key)
    );
    CREATE TABLE IF NOT EXISTS job_assistant.approved (
      id UUID PRIMARY KEY, owner TEXT NOT NULL, resume_id TEXT NOT NULL, task_id UUID NOT NULL REFERENCES job_assistant.tasks(id),
      title TEXT NOT NULL, content TEXT NOT NULL, version INTEGER NOT NULL,
      created_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE(owner,resume_id,version)
    );
    CREATE TABLE IF NOT EXISTS job_assistant.applications (
      id UUID PRIMARY KEY, owner TEXT NOT NULL, company TEXT NOT NULL, role TEXT NOT NULL, status TEXT NOT NULL,
      notes TEXT NOT NULL DEFAULT '', next_at TIMESTAMPTZ, revision INTEGER NOT NULL DEFAULT 1,
      created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
    );
    CREATE TABLE IF NOT EXISTS job_assistant.pending_document_deletions (
      owner TEXT NOT NULL,document_id UUID NOT NULL,kind TEXT NOT NULL,PRIMARY KEY(owner,document_id,kind)
    );
    CREATE TABLE IF NOT EXISTS job_assistant.template_drafts (
      owner TEXT NOT NULL,id UUID NOT NULL,title TEXT NOT NULL,template_id TEXT NOT NULL,content TEXT NOT NULL,
      resume_id TEXT,approved_id UUID REFERENCES job_assistant.approved(id) ON DELETE CASCADE,
      revision INTEGER NOT NULL DEFAULT 1,updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),PRIMARY KEY(owner,id)
    );
    ALTER TABLE job_assistant.approved ADD COLUMN IF NOT EXISTS request_key UUID;
    CREATE UNIQUE INDEX IF NOT EXISTS app_approved_request ON job_assistant.approved(owner,request_key) WHERE request_key IS NOT NULL;
    CREATE INDEX IF NOT EXISTS app_sessions_owner ON job_assistant.sessions(owner,updated_at DESC);
    CREATE INDEX IF NOT EXISTS app_tasks_session ON job_assistant.tasks(owner,session_id,kind,status) WHERE session_id IS NOT NULL;
    CREATE INDEX IF NOT EXISTS app_tasks_active ON job_assistant.tasks(updated_at) WHERE status IN ('queued','running');
    CREATE INDEX IF NOT EXISTS app_tasks_owner ON job_assistant.tasks(owner,created_at DESC);
    ALTER TABLE job_assistant.applications ADD COLUMN IF NOT EXISTS request_key UUID;
    CREATE UNIQUE INDEX IF NOT EXISTS app_applications_request ON job_assistant.applications(owner,request_key) WHERE request_key IS NOT NULL;
    CREATE INDEX IF NOT EXISTS app_applications_owner ON job_assistant.applications(owner,updated_at DESC);`)
  await applyOpportunityMigration(pool)
  await applyApplicationTrackingMigration()
  await pool.query(await readFile(new URL('../migrations/004_workspace.sql', import.meta.url), 'utf8'))
  await pool.query(await readFile(new URL('../migrations/006_calendar.sql', import.meta.url), 'utf8'))
  await pool.query(await readFile(new URL('../migrations/007_notifications.sql', import.meta.url), 'utf8'))
}
export async function applyApplicationTrackingMigration() {
  const sql = await readFile(new URL('../migrations/003_application_tracking.sql', import.meta.url), 'utf8')
  await transaction(async db => {
    await db.query("SELECT pg_advisory_xact_lock(hashtextextended('job_assistant:applications:migration:003',0))")
    await db.query(sql)
  })
}
export async function recoverInterruptedTasks() {
  // Source access depends on the initiating RAG session. Never replay a
  // model request when its submission or billing state is unknown.
  await pool.query(`UPDATE job_assistant.tasks SET status='interrupted',
    error='任务连接已中断，已有输出已保留。请核对后重新发起，不会自动重发。',updated_at=clock_timestamp()
    WHERE status IN ('queued','running') AND NOT (${liveLease})`)
}
export function ownerId(user: { id: string; tenantId: number }) { return `${user.tenantId}:${user.id}` }
export async function transaction<T>(work: (db: pg.PoolClient) => Promise<T>): Promise<T> {
  const db = await pool.connect()
  let destroy = false
  try { await db.query('BEGIN'); const result = await work(db); await db.query('COMMIT'); return result }
  catch (error) {
    try { await db.query('ROLLBACK') } catch { destroy = true }
    throw error
  } finally { db.release(destroy) }
}
