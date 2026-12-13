import { createHash } from 'node:crypto'
import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import type { DeletionImpact } from '../../shared/workspace.js'
import { pool } from './db.js'
import { AppError, conflict, notFound } from './errors.js'
import { RagError, type RagClient } from './rag/client.js'
import type { RagDocumentKind } from './rag/types.js'

type Actor = { owner: string; rag: RagClient }
const documentKind = z.enum(['resume','job'])
const itemId = (request: FastifyRequest) => z.object({ id: z.uuid() }).parse(request.params).id
const kindOf = (request: FastifyRequest) => z.object({ kind: documentKind }).parse(request.query).kind
const paragraph = z.string().trim().max(2000)
const material = z.object({
  title: z.string().trim().min(1).max(120), background: paragraph, responsibility: paragraph,
  challenge: paragraph, action: paragraph, outcome: paragraph, skills: z.string().trim().max(300),
  revision: z.number().int().min(0),
}).strict()

export async function archiveIds(owner: string, kind?: RagDocumentKind): Promise<Set<string>> {
  const result = await pool.query('SELECT document_id FROM job_assistant.archived_documents WHERE owner=$1 AND ($2::text IS NULL OR kind=$2)', [owner,kind])
  return new Set(result.rows.map(row => row.document_id))
}

async function impact({ owner, rag }: Actor, id: string, kind: RagDocumentKind) {
  const pending = !!(await pool.query('SELECT 1 FROM job_assistant.pending_document_deletions WHERE owner=$1 AND document_id=$2 AND kind=$3',[owner,id,kind])).rowCount
  let revision: number | null = null
  try { revision = (await rag.documentRevision(id,kind)) }
  catch (e) { if (!pending || !(e instanceof RagError && e.status === 404)) throw e }
  // Include identities and revisions in the confirmation digest. Equal counts alone
  // cannot distinguish a new draft from one the user already reviewed.
  const result = await pool.query(`WITH affected AS (
    SELECT id FROM job_assistant.tasks WHERE owner=$1 AND input->'documentIds' @> $3::jsonb
  ), approved AS (
    SELECT id FROM job_assistant.approved WHERE owner=$1 AND (resume_id=$2 OR task_id IN (SELECT id FROM affected))
  ) SELECT
    ARRAY(SELECT id FROM affected ORDER BY id) tasks,
    ARRAY(SELECT id FROM approved ORDER BY id) approvals,
    ARRAY(SELECT (id,revision)::text FROM job_assistant.template_drafts WHERE owner=$1 AND
       (resume_id=$2 OR approved_id IN (SELECT id FROM approved)) ORDER BY id) drafts,
    ARRAY(SELECT (id,updated_at)::text FROM job_assistant.sessions WHERE owner=$1 AND document_ids @> $3::jsonb ORDER BY id) sessions,
    ARRAY(SELECT id FROM job_assistant.applications WHERE owner=$1 AND tracking->>'jdDocumentId'=$2 ORDER BY id) records,
    ARRAY(SELECT id FROM job_assistant.applications WHERE owner=$1 AND
      (tracking->'submission'->>'resumeId'=$2 OR tracking->'submission'->>'jobId'=$2) ORDER BY id) snapshots`,
    [owner,id,JSON.stringify([id])])
  const row = result.rows[0]
  const digest = createHash('sha256').update(JSON.stringify([owner,id,kind,revision,pending,row])).digest('hex')
  const summary: DeletionImpact = { digest, revision, pending, tasks: row.tasks.length, approvals: row.approvals.length,
    drafts: row.drafts.length, sessions: row.sessions.length, records: row.records.length, snapshots: row.snapshots.length }
  return { summary, ids: row }
}

export async function confirmRemoval(actor: Actor, id: string, kind: RagDocumentKind, digest: string) {
  const { summary } = await impact(actor,id,kind)
  if (summary.digest !== digest) throw new AppError(409,'impact_changed','资料或关联记录已经变化，请重新预览删除范围。')
  return summary.revision ?? undefined
}

export function registerWorkspaceRoutes(app: FastifyInstance, actor: (request: FastifyRequest) => Actor) {
  app.get('/api/experiences', async request => {
    const rows = await pool.query('SELECT id,content,revision FROM job_assistant.experiences WHERE owner=$1 ORDER BY updated_at DESC,id',[actor(request).owner])
    return { items: rows.rows.map(r => ({ ...r.content, id:r.id, revision:r.revision })) }
  })
  app.put('/api/experiences/:id', async request => {
    const { revision, ...content } = material.parse(request.body)
    const args = [actor(request).owner,itemId(request),JSON.stringify(content)]
    const saved = revision === 0
      ? await pool.query('INSERT INTO job_assistant.experiences(owner,id,content) VALUES($1,$2,$3) ON CONFLICT DO NOTHING RETURNING revision',args)
      : await pool.query('UPDATE job_assistant.experiences SET content=$3,revision=revision+1,updated_at=now() WHERE owner=$1 AND id=$2 AND revision=$4 RETURNING revision',[...args,revision])
    if (!saved.rowCount) throw conflict()
    return { ...content, id: args[1], revision: saved.rows[0].revision }
  })
  app.delete('/api/experiences/:id', async (request,reply) => {
    const revision = z.object({revision:z.number().int().positive()}).strict().parse(request.body).revision
    const deleted = await pool.query('DELETE FROM job_assistant.experiences WHERE owner=$1 AND id=$2 AND revision=$3',[actor(request).owner,itemId(request),revision])
    if (!deleted.rowCount) throw conflict()
    return reply.status(204).send()
  })
  app.put('/api/documents/:id/archive', async (request,reply) => {
    const { rag, owner } = actor(request), id = itemId(request), kind = kindOf(request)
    const { archived } = z.object({archived:z.boolean()}).strict().parse(request.body)
    await rag.assertDocumentOwnership(id,kind)
    if (archived) await pool.query('INSERT INTO job_assistant.archived_documents(owner,document_id,kind) VALUES($1,$2,$3) ON CONFLICT DO NOTHING',[owner,id,kind])
    else await pool.query('DELETE FROM job_assistant.archived_documents WHERE owner=$1 AND document_id=$2',[owner,id])
    return reply.status(204).send()
  })
  app.get('/api/documents/:id/impact', async request => (await impact(actor(request),itemId(request),kindOf(request))).summary)
  app.get('/api/documents/:id/related-export', async (request,reply) => {
    const current = actor(request), id = itemId(request)
    const { ids } = await impact(current,id,kindOf(request))
    const approvals = await pool.query('SELECT title,content,version,created_at FROM job_assistant.approved WHERE owner=$1 AND id=ANY($2::uuid[]) ORDER BY created_at',[current.owner,ids.approvals])
    const drafts = await pool.query('SELECT title,content,revision,template_id FROM job_assistant.template_drafts WHERE owner=$1 AND (id,revision)::text=ANY($2::text[]) ORDER BY updated_at',[current.owner,ids.drafts])
    if (!drafts.rowCount && !approvals.rowCount) throw notFound()
    return reply.header('Content-Disposition','attachment; filename="resume-drafts.json"').send({ approvals: approvals.rows, drafts: drafts.rows })
  })
}
