import type { HistoryPage, SessionSummary, TaskSummary } from '../../shared/workspace-history.js'
import type { Session, Task } from '../../shared/contracts.js'
import type { PoolClient } from 'pg'
import { pool, transaction } from './db.js'
import { AppError, notFound } from './errors.js'

interface PageQuery { limit: number; beforeId?: string }
function page<T extends { id: string }>(items: T[], limit: number): HistoryPage<T> {
  const visible = items.slice(0, limit)
  return { items: visible, nextCursor: items.length > limit ? visible[visible.length - 1].id : null }
}

export async function listTaskHistory(owner: string, input: PageQuery & { kind?: Task['kind'] }): Promise<HistoryPage<TaskSummary>> {
  // Select only the fields needed for a link. Full model output and RAG inputs stay on the detail endpoint.
  const result = await pool.query<{ id: string; kind: Task['kind']; status: Task['status']; session_id: string | null; title: string; created_at: Date }>(
    `SELECT t.id,t.kind,t.status,t.session_id,t.created_at,
       CASE WHEN t.error='引用的资料已删除。' THEN '引用资料已删除'
         ELSE left(coalesce(nullif(s.title,''),(SELECT p->>'title' FROM jsonb_array_elements(t.input->'sourcePins') p WHERE p->>'kind'='resume' LIMIT 1),t.input->>'message',''),80) END AS title
     FROM job_assistant.tasks t LEFT JOIN job_assistant.sessions s ON s.id=t.session_id AND s.owner=t.owner
     WHERE t.owner=$1 AND ($2::text IS NULL OR t.kind=$2)
       AND ($3::uuid IS NULL OR (t.created_at,t.id)<(SELECT anchor.created_at,anchor.id FROM job_assistant.tasks anchor WHERE anchor.id=$3 AND anchor.owner=$1))
     ORDER BY t.created_at DESC,t.id DESC LIMIT $4`,
    [owner, input.kind ?? null, input.beforeId ?? null, input.limit + 1],
  )
  return page(result.rows.map(row => ({ id: row.id, kind: row.kind, status: row.status, sessionId: row.session_id, title: row.title, createdAt: row.created_at.toISOString() })), input.limit)
}

export async function listSessionHistory(owner: string, kind: Session['kind'], input: PageQuery): Promise<HistoryPage<SessionSummary>> {
  const result = await pool.query<{ id: string; kind: Session['kind']; title: string; updated_at: Date }>(
    `SELECT s.id,s.kind,s.title,s.updated_at FROM job_assistant.sessions s
     WHERE s.owner=$1 AND s.kind=$2
       AND ($3::uuid IS NULL OR (s.updated_at,s.id)<(SELECT anchor.updated_at,anchor.id FROM job_assistant.sessions anchor WHERE anchor.id=$3 AND anchor.owner=$1 AND anchor.kind=$2))
     ORDER BY s.updated_at DESC,s.id DESC LIMIT $4`, [owner, kind, input.beforeId ?? null, input.limit + 1],
  )
  return page(result.rows.map(row => ({ id: row.id, kind: row.kind, title: row.title, updatedAt: row.updated_at.toISOString() })), input.limit)
}

export async function canReviewInterview(db: Pick<PoolClient, 'query'>, owner: string, sessionId: string): Promise<boolean> {
  // Only completed interview turns enter the model's conversation history.
  const turns = await db.query("SELECT 1 FROM job_assistant.tasks WHERE owner=$1 AND session_id=$2 AND kind='interview' AND status='succeeded' LIMIT 1 OFFSET 1", [owner, sessionId])
  return turns.rows.length > 0
}

export async function deleteSession(owner: string, id: string, expectedUpdatedAt: string): Promise<void> {
  await transaction(async db => {
    const row = (await db.query<{ updated_at: Date }>('SELECT updated_at FROM job_assistant.sessions WHERE owner=$1 AND id=$2 FOR UPDATE', [owner, id])).rows[0]
    if (!row) throw notFound()
    if (row.updated_at.getTime() !== Date.parse(expectedUpdatedAt)) throw new AppError(409, 'session_changed', '会话已经更新，请刷新后再删除。')
    const busy = await db.query("SELECT 1 FROM job_assistant.tasks WHERE owner=$1 AND session_id=$2 AND status IN ('queued','running') LIMIT 1", [owner, id])
    if (busy.rowCount) throw new AppError(409, 'session_busy', '会话还有任务在运行，请先结束任务。')
    // Legacy callers could attach a rewrite to a chat. Its approved resume versions have their own lifecycle.
    await db.query("UPDATE job_assistant.tasks SET session_id=NULL WHERE owner=$1 AND session_id=$2 AND kind='rewrite'", [owner, id])
    await db.query('DELETE FROM job_assistant.sessions WHERE owner=$1 AND id=$2', [owner, id])
  })
}
