import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import { getResumeTemplate } from '../../shared/resume-templates.js'
import type { TemplateDraft, TemplateDraftSummary } from '../../shared/template-drafts.js'
import { pool, transaction } from './db.js'
import { AppError, conflict, notFound } from './errors.js'
import type { RagClient } from './rag/client.js'

interface DraftRow { id: string; title: string; template_id: string; content: string; resume_id: string | null; approved_id: string | null; revision: number; updated_at: Date }
function summary(row: DraftRow): TemplateDraftSummary {
  return { id: row.id, title: row.title, templateId: row.template_id, revision: row.revision, updatedAt: row.updated_at.toISOString() }
}
function view(row: DraftRow): TemplateDraft { return { ...summary(row), content: row.content, resumeId: row.resume_id, approvedId: row.approved_id } }
const draftInput = z.object({
  title: z.string().trim().min(1).max(120), templateId: z.string().max(160).refine(value => !!getResumeTemplate(value)),
  content: z.string().max(100000), expectedRevision: z.number().int().min(0),
  resumeId: z.uuid().nullable(), approvedId: z.uuid().nullable(),
}).strict()
function idOf(request: FastifyRequest) { return z.object({ id: z.uuid() }).parse(request.params).id }
export function registerTemplateDraftRoutes(app: FastifyInstance, current: (request: FastifyRequest) => { owner: string; rag: RagClient }) {
  app.get('/api/template-drafts', async request => {
    const rows = await pool.query<DraftRow>('SELECT id,title,template_id,revision,updated_at FROM job_assistant.template_drafts WHERE owner=$1 ORDER BY updated_at DESC,id DESC', [current(request).owner])
    return { drafts: rows.rows.map(summary) }
  })
  app.get('/api/template-drafts/:id', async request => {
    const row = (await pool.query<DraftRow>('SELECT * FROM job_assistant.template_drafts WHERE owner=$1 AND id=$2', [current(request).owner, idOf(request)])).rows[0]
    if (!row) throw notFound()
    return view(row)
  })
  app.put('/api/template-drafts/:id', async request => {
    const { owner, rag } = current(request), id = idOf(request), input = draftInput.parse(request.body)
    return transaction(async db => {
      if (input.resumeId) {
        await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [owner + ':template-source:' + input.resumeId])
        await rag.assertDocumentOwnership(input.resumeId, 'resume')
      }
      if (input.approvedId) {
        const source = await db.query('SELECT id FROM job_assistant.approved WHERE owner=$1 AND id=$2 AND resume_id=$3 FOR KEY SHARE', [owner,input.approvedId,input.resumeId])
        if (!source.rowCount) throw notFound()
      }
      await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [owner + ':draft:' + id])
      const before = (await db.query<DraftRow>('SELECT * FROM job_assistant.template_drafts WHERE owner=$1 AND id=$2 FOR UPDATE', [owner,id])).rows[0]
      if (before && before.title === input.title && before.template_id === input.templateId && before.content === input.content && before.resume_id === input.resumeId && before.approved_id === input.approvedId) return view(before)
      if ((before?.revision ?? 0) !== input.expectedRevision) throw new AppError(409, 'draft_changed', '草稿已被更新或删除，请先打开已保存版本。')
      const row = await db.query<DraftRow>(`INSERT INTO job_assistant.template_drafts(owner,id,title,template_id,content,resume_id,approved_id)
        VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(owner,id) DO UPDATE SET title=excluded.title,template_id=excluded.template_id,content=excluded.content,
        resume_id=excluded.resume_id,approved_id=excluded.approved_id,revision=job_assistant.template_drafts.revision+1,updated_at=now() RETURNING *`,
        [owner,id,input.title,input.templateId,input.content,input.resumeId,input.approvedId])
      return view(row.rows[0]!)
    })
  })
  app.delete('/api/template-drafts/:id', async (request, reply) => {
    const { expectedRevision } = z.object({ expectedRevision: z.number().int().positive() }).strict().parse(request.body)
    const removed = await pool.query('DELETE FROM job_assistant.template_drafts WHERE owner=$1 AND id=$2 AND revision=$3', [current(request).owner,idOf(request),expectedRevision])
    if (!removed.rowCount) throw conflict()
    return reply.status(204).send()
  })
}
