import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import { correctedTextDocx } from './rag/manual-docx.js'
import { AppError } from './errors.js'
import type { RagClient } from './rag/client.js'
import type { RagDocumentKind } from './rag/types.js'

const kindSchema = z.enum(['resume', 'job'])
const query = (request: FastifyRequest) => z.object({ kind: kindSchema }).strict().parse(request.query).kind
const id = (request: FastifyRequest) => z.object({ id: z.uuid() }).parse(request.params).id
const write = z.object({ title: z.string().trim().min(1).max(120), company: z.string().trim().max(120).optional(), expectedRevision: z.number().int().positive(), requestKey: z.uuid(), confirmIndex: z.literal(true) }).strict()
const correction = z.string().min(1).max(100000).refine(value => value.trim().length > 0 && value.split('\n').length <= 2000 && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/u.test(value))
type BeforeChange = (request: FastifyRequest, documentId: string, kind: RagDocumentKind) => Promise<void>

export function registerDocumentVersionRoutes(app: FastifyInstance, currentRag: (request: FastifyRequest) => RagClient, beforeChange?: BeforeChange) {
  app.get('/api/documents/:id/versions', request => currentRag(request).versions(id(request), query(request)))
  app.get('/api/documents/:id/versions/:versionId/text', request => {
    const params = z.object({ id: z.uuid(), versionId: z.uuid() }).parse(request.params)
    const fields = z.object({ kind: kindSchema, sha256: z.string().regex(/^[a-f0-9]{64}$/i).optional() }).strict().parse(request.query)
    return currentRag(request).readVersionText(params.id, fields.kind, params.versionId, fields.sha256)
  })
  app.get('/api/documents/:id/versions/:versionId/download', async (request, reply) => {
    const params = z.object({ id: z.uuid(), versionId: z.uuid() }).parse(request.params)
    const file = await currentRag(request).downloadVersion(params.id, query(request), params.versionId)
    return reply.type(file.mime).header('Content-Disposition', `attachment; filename*=UTF-8''${encodeURIComponent(file.filename).replace(/['()*]/g, c => '%' + c.charCodeAt(0).toString(16))}`)
      .header('Content-Security-Policy', "sandbox; default-src 'none'").send(file.data)
  })
  app.post('/api/documents/:id/text-versions', async request => {
    const rag = currentRag(request), documentId = id(request), kind = query(request), input = write.extend({ text: correction }).parse(request.body)
    if (kind === 'job' && input.text.length > 20000) throw new AppError(422, 'job_text_too_long', '岗位文字最多 20,000 字符。')
    await rag.assertDocumentOwnership(documentId, kind)
    await beforeChange?.(request, documentId, kind)
    return rag.textVersion(documentId, kind, input.text, input)
  })
  app.post('/api/documents/:id/reprocess', async request => {
    const rag = currentRag(request), documentId = id(request), kind = query(request)
    const input = z.object({ versionId: z.uuid(), expectedRevision: z.number().int().positive(), requestKey: z.uuid(), extractionRunId: z.uuid().optional(), confirmIndex: z.literal(true) }).strict().parse(request.body)
    return rag.reprocess(documentId, kind, input.versionId, input.expectedRevision, input.requestKey, input.extractionRunId)
  })
  app.post('/api/documents/:id/versions', async request => {
    const rag = currentRag(request), documentId = id(request), kind = query(request)
    await rag.assertDocumentOwnership(documentId, kind)
    const { file, fields } = await readFile(request)
    const input = write.parse({ ...fields, expectedRevision: Number(fields.expectedRevision), confirmIndex: fields.confirmIndex === 'true' })
    await beforeChange?.(request, documentId, kind)
    return rag.uploadVersion(documentId, kind, file.blob, file.name, input)
  })
  app.post('/api/document-files', async request => {
    const rag = currentRag(request), kind = query(request), { file, fields } = await readFile(request)
    const input = write.omit({ expectedRevision: true }).parse({ ...fields, confirmIndex: fields.confirmIndex === 'true' })
    return kind === 'resume' ? rag.uploadResume(file.blob, input.title, file.name, input.requestKey) : rag.uploadJobFile(file.blob, input.title, input.company ?? '', file.name, input.requestKey)
  })
  app.post('/api/document-text', request => {
    const rag = currentRag(request), kind = query(request)
    if (kind === 'resume') {
      const input = write.omit({ expectedRevision: true, company: true }).extend({ text: correction }).parse(request.body)
      const file = new Blob([correctedTextDocx(input.text)], { type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' })
      return rag.uploadResume(file, input.title, 'resume.docx', input.requestKey)
    }
    const input = write.omit({ expectedRevision: true }).extend({ text: z.string().trim().min(1).max(20000) }).parse(request.body)
    return rag.createJob({ title: input.title, company: input.company, text: input.text }, input.requestKey)
  })
}

async function readFile(request: FastifyRequest) {
  const fields: Record<string, string> = Object.create(null)
  let file: { blob: Blob; name: string } | undefined
  for await (const part of request.parts()) {
    if (part.type === 'file') {
      if (file || part.fieldname !== 'file' || !/\.(pdf|docx)$/i.test(part.filename)) throw new AppError(422, 'invalid_document_file', '请选择一份 PDF 或 DOCX。')
      const bytes = Uint8Array.from(await part.toBuffer())
      if (!bytes.length) throw new AppError(422, 'invalid_document_file', '不能上传空文件。')
      file = { blob: new Blob([bytes], { type: part.mimetype }), name: part.filename }
    } else {
      if (Object.hasOwn(fields, part.fieldname)) throw new AppError(422, 'duplicate_field', '上传字段重复。')
      fields[part.fieldname] = String(part.value)
    }
  }
  if (!file) throw new AppError(422, 'missing_document_file', '请选择原件文件。')
  return { file, fields }
}
