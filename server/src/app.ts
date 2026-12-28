import Fastify, { type FastifyReply, type FastifyRequest } from 'fastify'
import cookie from '@fastify/cookie'
import multipart from '@fastify/multipart'
import { z } from 'zod'
import { config } from './config.js'
import { ownerId, pool, transaction } from './db.js'
import { AppError } from './errors.js'
import { RagClient, RagError } from './rag/client.js'
import type { User } from '../../shared/contracts.js'
import { createCustomProvider, updateCustomProvider, deleteCustomProvider, discoverProviderModels, getSettings, putCredential, putPreferences } from './settings.js'
import { providerDefinitionSchema } from './provider-config.js'
import { activityCounts, approve, deleteApplication, getApplication, getApproved, getSession, listApplications, listApproved, listSessions, saveApplication, applicationInputSchema } from './store.js'
import { calendarFeedRoute, registerCalendarRoutes } from './calendar.js'
import { registerTemplateDraftRoutes } from './template-drafts.js'
import { registerDocumentVersionRoutes } from './document-version-routes.js'
import { listTaskHistory, listSessionHistory, deleteSession } from './workspace-history.js'
import { getRewriteReview } from './rewrite-review.js'
import { registerJobFileRoutes } from './application-job-files.js'
import { loadTask } from './ai/repository.js'
import { AiService } from './ai/service.js'
import { exportApproved } from './exports.js'
import * as opportunities from './opportunities/store.js'
import { readOpportunityDetail } from './opportunities/read.js'
import { joinOpportunity, recordOpportunityApplication, invalidateSavedDocumentWithClient } from './opportunities/join.js'
import { registerPdfPreview } from './pdf-preview.js'
import { registerNotificationRoutes } from './notifications/routes.js'
import { registerCatalogRoutes } from './opportunities/routes.js'
import { registerWorkspaceRoutes, archiveIds, confirmRemoval } from './workspace.js'
import { getResumeTemplate } from '../../shared/resume-templates.js'

interface Actor { owner: string; user: User; rag: RagClient }
declare module 'fastify' { interface FastifyRequest { actor: Actor | null } }
const modelKind = z.enum(['resume', 'job'])
const idSchema = z.string().uuid()
const historyQuery = z.object({ limit: z.coerce.number().int().min(1).max(100).default(20), beforeId: z.uuid().optional() })
const preferenceSchema = z.object({ expectedRevision: z.number().int().min(0), providerId: z.string(), modelId: z.string(), allowAi: z.boolean(), dailyLimit: z.number().int().min(0).max(10000) }).strict()
function actor(request: FastifyRequest): Actor {
  if (!request.actor) throw new AppError(401, 'login_required', '请先登录你的求职空间。')
  return request.actor
}
function param(request: FastifyRequest, key = 'id') { return z.string().parse((request.params as Record<string, unknown>)[key]) }
function query(request: FastifyRequest) { return request.query as Record<string, unknown> }
const secureSite = config.APP_ORIGIN.startsWith('https:')
const sessionCookie = { httpOnly: true, sameSite: 'strict', secure: secureSite, path: '/' } as const
export function allowedOrigins(origin: string, port: number) {
  const allowed = new Set([origin])
  if (origin.startsWith('http:')) {
    const configured = new URL(origin)
    for (const host of ['localhost', '127.0.0.1', '[::1]']) {
      configured.hostname = host
      allowed.add(configured.origin)
      allowed.add(`http://${host}:${port}`)
    }
  }
  return allowed
}
function setSession(reply: FastifyReply, token: string) {
  reply.setCookie('chapter_session', token, { ...sessionCookie, maxAge: 86400 })
}
async function currentActor(token: string): Promise<Actor> {
  const rag = new RagClient(config.RAG_BASE_URL, token)
  const user = await rag.me()
  return { owner: ownerId(user), user, rag }
}
async function uploadResume(request: FastifyRequest) {
  let bytes: Uint8Array<ArrayBuffer> | undefined
  let title = '', filename = '', mimeType = ''
  for await (const part of request.parts()) {
    if (part.type === 'file') {
      if (!/\.(pdf|docx)$/i.test(part.filename)) throw new AppError(422, 'invalid_file', '请选择 PDF 或 Word 文档。')
      const buffer = await part.toBuffer()
      bytes = new Uint8Array(buffer.length); bytes.set(buffer)
      filename = part.filename; mimeType = part.mimetype
    } else if (part.fieldname === 'title') title = String(part.value)
  }
  if (!bytes?.length) throw new AppError(422, 'invalid_file', '请选择一份 PDF 或 Word 文档。')
  return actor(request).rag.uploadResume(new Blob([bytes], { type: mimeType }), z.string().min(1).max(120).parse((title.trim() || filename).trim()), filename)
}

export async function createApp() {
  const app = Fastify({ logger: false, bodyLimit: 2 * 1024 * 1024, requestTimeout: 180000 })
  const ai = new AiService()
  await app.register(cookie)
  await app.register(multipart, { limits: { fileSize: 10 * 1024 * 1024, files: 1, fields: 5 } })
  app.decorateRequest('actor', null)
  const origins = allowedOrigins(config.APP_ORIGIN, config.PORT)
  app.addHook('onRequest', async (request, reply) => {
    reply.header('Cache-Control', 'private, no-store').header('X-Content-Type-Options', 'nosniff')
      .header('Referrer-Policy', 'no-referrer').header('X-Frame-Options', 'SAMEORIGIN')
      .header('Permissions-Policy', 'camera=(self), microphone=(self), geolocation=()')
      .header('Content-Security-Policy', "default-src 'self'; base-uri 'self'; frame-ancestors 'self'; form-action 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'self' blob:; frame-src 'self' blob:; worker-src 'self' blob:")
    if (secureSite) reply.header('Strict-Transport-Security', 'max-age=31536000')
    if (!request.routeOptions.url?.startsWith('/api/') || ['GET', 'HEAD'].includes(request.method)) return
    const origin = request.headers.origin
    if ((origin !== undefined && !origins.has(origin)) || request.headers['sec-fetch-site'] === 'cross-site') {
      throw new AppError(403, 'origin_rejected', '请求来源不匹配，请从当前应用重新操作。')
    }
  })
  app.addHook('preHandler', async (request) => {
    const route = request.routeOptions.url ?? ''
    if (!route.startsWith('/api/') || route === calendarFeedRoute) return
    if (route.startsWith('/api/auth/')) return
    const token = request.cookies.chapter_session
    if (!token) throw new AppError(401, 'login_required', '请先登录。')
    request.actor = await currentActor(token)
    if (request.headers['x-user-scope'] !== request.actor.owner) throw new AppError(409, 'scope_changed', '登录账号或空间已变化，请刷新后再操作。')
  })
  app.addHook('onResponse', async (request, reply) => {
    if (reply.statusCode >= 500 || reply.elapsedTime >= 3000) {
      // Only the matched route pattern. Never include IDs, query values, user data or vendor errors.
      console.warn('API 响应', { route: request.routeOptions.url, method: request.method, status: reply.statusCode, ms: Math.round(reply.elapsedTime) })
    }
  })
  app.setErrorHandler((error, _request, reply) => {
    if (error instanceof AppError || error instanceof RagError) return reply.status(error.status).send({ error: { code: error.code, message: error.message } })
    if (error instanceof z.ZodError) return reply.status(422).send({ error: { code: 'invalid_input', message: '请核对必填内容、格式和长度后再试。' } })
    const transport = error as { statusCode?: number; code?: string }
    if (transport.statusCode === 413 || transport.code === 'FST_REQ_FILE_TOO_LARGE') return reply.status(413).send({ error: { code: 'file_too_large', message: '文件最大支持 10 MiB。' } })
    if (transport.statusCode === 400 || transport.statusCode === 415) {
      return reply.status(transport.statusCode).send({ error: { code: 'invalid_input', message: '请求格式不正确，请核对后重试。' } })
    }
    // SDK/database exceptions can include request material. Never serialize them.
    return reply.status(500).send({ error: { code: 'request_failed', message: '本次操作没有完成，请稍后重试；已有资料不会自动替换。' } })
  })
  app.get('/health', () => ({ ready: true, service: 'next-chapter' }))
  app.get('/ready', async (_request, reply) => {
    const [database, materials] = await Promise.allSettled([pool.query('SELECT 1'),
      fetch(new URL('/health', config.RAG_BASE_URL), { signal: AbortSignal.timeout(3000), redirect: 'error' }).then(async response => {
        await response.body?.cancel()
        return response.ok
      })])
    const ready = database.status === 'fulfilled' && materials.status === 'fulfilled' && materials.value
    return reply.status(ready ? 200 : 503).send({ ready, database: database.status === 'fulfilled', materials: materials.status === 'fulfilled' && materials.value })
  })
  app.get('/api/auth/me', async (request, reply) => {
    if (!request.cookies.chapter_session) return { user: null }
    try { return { user: (await currentActor(request.cookies.chapter_session)).user } }
    catch (error) {
      if (error instanceof RagError && [401, 403].includes(error.status)) { reply.clearCookie('chapter_session', sessionCookie); return { user: null } }
      throw error
    }
  })
  app.post('/api/auth/login', async (request, reply) => {
    const body = z.object({ email: z.email(), password: z.string().min(1).max(256) }).strict().parse(request.body)
    const session = await new RagClient(config.RAG_BASE_URL).login(body.email, body.password)
    setSession(reply, session.token)
    return { user: session.user }
  })
  app.post('/api/auth/register', async (request, reply) => {
    const body = z.object({ name: z.string().trim().min(2).max(20), email: z.email(), password: z.string().min(8).max(32).regex(/^(?=.*[A-Za-z])(?=.*\d).+$/) }).strict().parse(request.body)
    const session = await new RagClient(config.RAG_BASE_URL).register(body.name, body.email, body.password)
    setSession(reply, session.token)
    return { user: session.user }
  })
  app.post('/api/auth/logout', async (request, reply) => {
    const token = request.cookies.chapter_session
    reply.clearCookie('chapter_session', sessionCookie)
    if (token) await new RagClient(config.RAG_BASE_URL, token).logout()
    return reply.status(204).send()
  })
  app.get('/api/settings', request => getSettings(actor(request).owner))
  app.post('/api/settings/providers', async request => {
    const body = providerDefinitionSchema.extend({ clientId: z.uuid(), apiKey: z.string().max(4096).optional() }).parse(request.body)
    try { return await createCustomProvider(actor(request).owner, body) }
    finally { body.apiKey = undefined }
  })
  app.put('/api/settings/providers/:id/config', async request => {
    const body = providerDefinitionSchema.extend({ expectedRevision: z.number().int().min(1), apiKey: z.string().max(4096).optional() }).parse(request.body)
    const owner = actor(request).owner, id = param(request)
    try { const result = await updateCustomProvider(owner, id, body); ai.abortProvider(owner, id); return result }
    finally { body.apiKey = undefined }
  })
  app.delete('/api/settings/providers/:id/config', async (request, reply) => {
    const body = z.object({ expectedRevision: z.number().int().min(1) }).strict().parse(request.body)
    const owner = actor(request).owner, id = param(request)
    await deleteCustomProvider(owner, id, body.expectedRevision); ai.abortProvider(owner, id)
    return reply.status(204).send()
  })
  app.post('/api/settings/provider-models', async request => {
    const body = providerDefinitionSchema.pick({ baseUrl: true, api: true }).extend({
      apiKey: z.string().max(4096).optional(), providerId: z.string().max(200).optional(), expectedRevision: z.number().int().min(0).optional(),
    }).parse(request.body)
    try { return await discoverProviderModels(actor(request).owner, body) }
    finally { body.apiKey = undefined }
  })
  app.put('/api/settings/providers/:id', async request => {
    const body = z.object({ expectedRevision: z.number().int().min(0), apiKey: z.string().min(1).max(4096) }).strict().parse(request.body)
    const owner = actor(request).owner, id = param(request)
    const saved = await putCredential(owner, id, body.expectedRevision, body.apiKey)
    body.apiKey = ''; ai.abortProvider(owner, id)
    return saved
  })
  app.delete('/api/settings/providers/:id', async request => {
    const body = z.object({ expectedRevision: z.number().int().min(0) }).strict().parse(request.body)
    const owner = actor(request).owner, id = param(request)
    const saved = await putCredential(owner, id, body.expectedRevision, null)
    ai.abortProvider(owner, id)
    return saved
  })
  app.post('/api/settings/providers/:id/test', request => ai.testConnection(actor(request).owner, param(request), z.object({ modelId: z.string().min(1).max(200).optional(), expectedRevision: z.number().int().min(0).optional() }).strict().parse(request.body ?? {})))
  app.put('/api/settings/preferences', async request => {
    const { expectedRevision, ...body } = preferenceSchema.parse(request.body)
    return putPreferences(actor(request).owner, expectedRevision, body)
  })
  registerCalendarRoutes(app, actor)
  registerPdfPreview(app, actor)
  registerCatalogRoutes(app, actor)
  registerNotificationRoutes(app, actor)
  registerWorkspaceRoutes(app, actor)
  app.get('/api/opportunities/overview', request => opportunities.overview(actor(request).owner))
  app.get('/api/opportunities/filters', request => { actor(request); return opportunities.filters() })
  app.get('/api/opportunities/:id', request => { const current = actor(request); return readOpportunityDetail(current.owner, current.rag, idSchema.parse(param(request))) })
  app.post('/api/opportunities/:id/join', async (request, reply) => {
    const current = actor(request), body = z.object({ expectedRevision: z.number().int().min(1) }).strict().parse(request.body)
    const result = await joinOpportunity(current.owner, current.rag, idSchema.parse(param(request)), body.expectedRevision)
    return reply.status(result.bookmark.state === 'pending' ? 202 : 200).send(result)
  })
  app.post('/api/opportunities/:id/application', async request => {
    const current = actor(request), body = z.object({ expectedRevision: z.number().int().min(1) }).strict().parse(request.body)
    return recordOpportunityApplication(current.owner, current.rag, idSchema.parse(param(request)), body.expectedRevision)
  })
  app.get('/api/documents', async request => {
    const { owner, rag } = actor(request), kind = modelKind.parse(query(request).kind)
    const [documents, archived, pending] = await Promise.all([rag.listDocuments(kind), archiveIds(owner, kind),
      pool.query('SELECT document_id FROM job_assistant.pending_document_deletions WHERE owner=$1 AND kind=$2', [owner,kind])])
    return { documents: documents.filter(item => archived.has(item.id) === (query(request).archived === '1')),
      archivedCount: archived.size, pending: pending.rows.map(row => row.document_id) }
  })
  app.post('/api/documents', uploadResume)
  app.post('/api/jobs', request => actor(request).rag.createJob(z.object({ title: z.string().trim().min(1).max(120), text: z.string().min(1).max(20000), company: z.string().max(120).optional() }).strict().parse(request.body)))
  app.get('/api/documents/:id', request => actor(request).rag.document(idSchema.parse(param(request)), modelKind.parse(query(request).kind)))
  app.get('/api/documents/:id/text', request => actor(request).rag.readText(idSchema.parse(param(request)), modelKind.parse(query(request).kind)))
  app.delete('/api/documents/:id', async (request, reply) => {
    const current = actor(request), id = idSchema.parse(param(request)), kind = modelKind.parse(query(request).kind)
    const expected = z.object({ digest: z.string().length(64) }).strict().parse(request.body)
    const revision = await confirmRemoval(current, id, kind, expected.digest)
    const deletion = [current.owner, id, kind]
    const pending = await pool.query('SELECT 1 FROM job_assistant.pending_document_deletions WHERE owner=$1 AND document_id=$2 AND kind=$3', deletion)
    if (!pending.rowCount) {
      await current.rag.assertDocumentOwnership(id, kind)
      await pool.query('INSERT INTO job_assistant.pending_document_deletions(owner,document_id,kind) VALUES($1,$2,$3) ON CONFLICT DO NOTHING', deletion)
    }
    const active = await pool.query<{ id: string }>("SELECT id FROM job_assistant.tasks WHERE owner=$1 AND status IN ('queued','running') AND input->'documentIds' @> $2::jsonb", [current.owner, JSON.stringify([id])])
    for (const task of active.rows) await ai.cancel(current.owner, task.id)
    try { await current.rag.deleteDocument(id, kind, revision) }
    catch (error) {
      if (!(error instanceof RagError && error.status === 404)) throw error
      // A missing knowledge source can also give a 404. Confirm that the original is gone.
      try {
        await current.rag.assertDocumentOwnership(id,kind)
        throw new AppError(409,'removal_incomplete','原件仍存在，请刷新并继续清理。')
      } catch (check) {
        if (!(check instanceof RagError && check.status === 404)) throw check
      }
    }
    await transaction(async db => {
      const parameters = [current.owner, JSON.stringify([id])]
      if (kind === 'resume') {
        await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [current.owner + ':template-source:' + id])
        await db.query('DELETE FROM job_assistant.template_drafts WHERE owner=$1 AND resume_id=$2', [current.owner,id])
      }
      // Serialize with approval and task completion before removing derived copies.
      await db.query(`UPDATE job_assistant.tasks SET status='cancelled',output='',citations='[]',error='引用的资料已删除。',
        input=input-'sourcePins',updated_at=now() WHERE owner=$1 AND input->'documentIds' @> $2::jsonb`, parameters)
      await db.query(`DELETE FROM job_assistant.approved WHERE owner=$1 AND (resume_id=$3 OR task_id IN
        (SELECT id FROM job_assistant.tasks WHERE owner=$1 AND input->'documentIds' @> $2::jsonb))`, [...parameters,id])
      await db.query(`UPDATE job_assistant.tasks SET session_id=NULL WHERE owner=$1 AND kind='rewrite' AND session_id IN
        (SELECT id FROM job_assistant.sessions WHERE owner=$1 AND document_ids @> $2::jsonb)`, parameters)
      await db.query('DELETE FROM job_assistant.sessions WHERE owner=$1 AND document_ids @> $2::jsonb', parameters)
      if (kind === 'job') {
        await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', ['job-document:' + current.owner + ':' + id])
        await invalidateSavedDocumentWithClient(db, current.owner, id)
      }
      await db.query('DELETE FROM job_assistant.archived_documents WHERE owner=$1 AND document_id=$2',[current.owner,id])
      await db.query('DELETE FROM job_assistant.pending_document_deletions WHERE owner=$1 AND document_id=$2 AND kind=$3', deletion)
    })
    return reply.status(204).send()
  })
  app.post('/api/rag/search', async request => {
    const body = z.object({ query: z.string().trim().min(1).max(1000), mode: z.enum(['keyword', 'vector', 'hybrid']).optional(), documentIds: z.array(z.uuid()).max(10000).optional() }).strict().parse(request.body)
    const { owner, rag } = actor(request)
    const excluded = body.documentIds ? undefined : await archiveIds(owner)
    return rag.searchDocuments(body.query, body.documentIds, excluded, body.mode ?? 'hybrid')
  })
  app.get('/api/sessions', async request => ({ sessions: await listSessions(actor(request).owner, z.enum(['chat', 'interview']).optional().parse(query(request).kind)) }))
  app.get('/api/sessions/history', request => {
    const input = historyQuery.extend({ kind: z.enum(['chat', 'interview']) }).strict().parse(query(request))
    return listSessionHistory(actor(request).owner, input.kind, input)
  })
  app.delete('/api/sessions/:id', async (request, reply) => {
    const { expectedUpdatedAt } = z.object({ expectedUpdatedAt: z.iso.datetime({ offset: true }) }).strict().parse(request.body)
    await deleteSession(actor(request).owner, idSchema.parse(param(request)), expectedUpdatedAt)
    return reply.status(204).send()
  })
  app.get('/api/ai/tasks', request => {
    const input = historyQuery.extend({ kind: z.enum(['chat','rewrite','interview','review']).optional() }).strict().parse(query(request))
    return listTaskHistory(actor(request).owner, input)
  })
  app.get('/api/ai/tasks/:id/rewrite-review', request => {
    const current = actor(request)
    return getRewriteReview(current.owner, idSchema.parse(param(request)), current.rag)
  })
  app.get('/api/sessions/:id', request => getSession(actor(request).owner, idSchema.parse(param(request))))
  const aiRequest = z.object({
    kind: z.enum(['chat', 'rewrite', 'interview', 'review']), message: z.string().trim().min(1).max(12000),
    documentIds: z.array(z.uuid()).max(10), sessionId: z.uuid().optional(),
    sourceMode: z.enum(['excerpts','full']).optional(), maskContacts: z.boolean().optional(),
  }).strict()
  app.post('/api/ai/preview', request => ai.preview(actor(request), aiRequest.parse(request.body)))
  app.post('/api/ai/tasks', request => ai.create(actor(request), aiRequest.extend({
    idempotencyKey: z.string().min(8).max(128), expectedPreferencesRevision: z.number().int().min(0),
    expectedProviderRevision: z.number().int().min(0), previewDigest: z.string().regex(/^[0-9a-f]{64}$/).optional(),
  }).parse(request.body)))
  app.get('/api/ai/tasks/:id', request => ai.get(actor(request).owner, idSchema.parse(param(request))))
  app.post('/api/ai/tasks/:id/cancel', request => ai.cancel(actor(request).owner, idSchema.parse(param(request))))
  app.get('/api/approved/:id', request => getApproved(actor(request).owner, idSchema.parse(param(request))))
  app.get('/api/approved', async request => ({ versions: await listApproved(actor(request).owner, idSchema.parse(query(request).resumeId)) }))
  app.post('/api/approved', async request => {
    const body = z.object({ clientId: z.uuid().optional(), resumeId: z.uuid(), taskId: z.uuid(), title: z.string().trim().min(1).max(120), content: z.string().min(1).max(100000).refine(value => !!value.trim()) }).strict().parse(request.body)
    const current = actor(request), task = await loadTask(current.owner, body.taskId)
    const pins = task.input.sourcePins ?? []
    if (task.kind !== 'rewrite' || task.status !== 'succeeded' || !pins.some(pin => pin.kind === 'resume' && pin.id === body.resumeId)) throw new AppError(409, 'not_approvable', '请从这份简历已完成的改写建议中确认保存。')
    await Promise.all(pins.map(pin => current.rag.assertDocumentOwnership(pin.id, pin.kind)))
    return approve(current.owner, body)
  })
  app.get('/api/approved/:id/export', async (request, reply) => {
    const value = await getApproved(actor(request).owner, idSchema.parse(param(request)))
    const templateId = z.string().max(160).optional().parse(query(request).templateId)
    if (templateId && !getResumeTemplate(templateId)) throw new AppError(422, 'invalid_template', '请选择可用的简历模板。')
    const file = await exportApproved(value, z.enum(['pdf', 'docx', 'md']).parse(query(request).format), templateId)
    return reply.type(file.contentType).header('Content-Disposition', `attachment; filename="download.${query(request).format}"; filename*=UTF-8''${encodeURIComponent(file.filename)}`).send(file.buffer)
  })
  app.post('/api/resume/export', async (request, reply) => {
    actor(request)
    const body = z.object({ title: z.string().trim().min(1).max(120), content: z.string().min(1).max(100000), templateId: z.string().min(1).max(160), format: z.enum(['pdf', 'docx', 'md']) }).strict().parse(request.body)
    if (!getResumeTemplate(body.templateId)) throw new AppError(422, 'invalid_template', '请选择可用的简历模板。')
    const file = await exportApproved({ id: '', resumeId: '', taskId: '', title: body.title, content: body.content, version: 1, createdAt: new Date().toISOString() }, body.format, body.templateId)
    return reply.type(file.contentType).header('Content-Disposition', `attachment; filename="resume.${body.format}"; filename*=UTF-8''${encodeURIComponent(file.filename)}`).send(file.buffer)
  })
  app.get('/api/applications', async request => ({ applications: await listApplications(actor(request).owner, query(request).summary === '1') }))
  app.get('/api/applications/:id', request => getApplication(actor(request).owner, idSchema.parse(param(request))))
  app.post('/api/applications', request => {
    const current = actor(request), body = applicationInputSchema.extend({ clientId: z.uuid().optional() }).parse(request.body)
    return saveApplication(current.owner, body, undefined, undefined, id => current.rag.assertJobOwnership(id), current.rag)
  })
  app.put('/api/applications/:id', request => {
    const current = actor(request), { expectedRevision, ...body } = applicationInputSchema.extend({ expectedRevision: z.number().int().min(1) }).parse(request.body)
    return saveApplication(current.owner, body, idSchema.parse(param(request)), expectedRevision, id => current.rag.assertJobOwnership(id), current.rag)
  })
  app.delete('/api/applications/:id', async (request, reply) => { await deleteApplication(actor(request).owner, idSchema.parse(param(request)), z.object({ expectedRevision: z.number().int().positive() }).strict().parse(request.body).expectedRevision); return reply.status(204).send() })
  registerTemplateDraftRoutes(app, actor)
  registerDocumentVersionRoutes(app, request => actor(request).rag)
  registerJobFileRoutes(app, request => actor(request).rag)
  app.get('/api/dashboard', async request => {
    const { owner, rag } = actor(request)
    const [resumeCount, jobCount, counts, recent, applications, drafts, resumes, jobs] = await Promise.all([
      rag.countDocuments('resume'), rag.countDocuments('job'), activityCounts(owner),
      pool.query('SELECT id,kind,title,updated_at AS "updatedAt" FROM job_assistant.sessions WHERE owner=$1 ORDER BY updated_at DESC,id DESC LIMIT 3', [owner]),
      listApplications(owner,true), pool.query('SELECT id,title FROM job_assistant.template_drafts WHERE owner=$1 ORDER BY updated_at DESC LIMIT 3',[owner]),
      archiveIds(owner,'resume'), archiveIds(owner,'job'),
    ])
    return { resumeCount: Math.max(0,resumeCount-resumes.size), jobCount: Math.max(0,jobCount-jobs.size), ...counts,
      recentSessions: recent.rows, drafts: drafts.rows, applications: applications.map(({ id, company, role, status, nextAt, tracking, updatedAt, createdAt }) => ({
        id, company, role, status, nextAt, updatedAt, createdAt, tracking: { progress: tracking.progress, deadlineOn: tracking.deadlineOn, appliedAt: tracking.appliedAt,
          firstInterviewAt: tracking.firstInterviewAt, secondInterviewAt: tracking.secondInterviewAt, hrInterviewAt: tracking.hrInterviewAt,
          assessmentAt: tracking.assessmentAt, writtenAt: tracking.writtenAt } })) }

  })
  app.addHook('onClose', async () => { await ai.close(); await pool.end() })
  return app
}
