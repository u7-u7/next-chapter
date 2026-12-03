import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import { AppError } from './errors.js'
import type { RagClient } from './rag/client.js'

const fields = z.object({
  title: z.string().trim().min(1).max(120),
  company: z.string().trim().max(120).default(''),
  requestKey: z.uuid(),
}).strict()

export function registerJobFileRoutes(app: FastifyInstance, currentRag: (request: FastifyRequest) => RagClient) {
  app.post('/api/jobs/files', async request => {
    const rag = currentRag(request)
    let upload: { blob: Blob; name: string } | undefined
    const data: Record<string, string> = Object.create(null)
    for await (const part of request.parts()) {
      if (part.type === 'file') {
        if (upload || part.fieldname !== 'file' || !/\.(pdf|docx)$/i.test(part.filename)) {
          throw new AppError(422, 'invalid_job_file', '请选择一份 PDF 或 DOCX 岗位文件。')
        }
        const bytes = Uint8Array.from(await part.toBuffer())
        upload = { blob: new Blob([bytes], { type: part.mimetype }), name: part.filename }
      } else {
        if (Object.hasOwn(data, part.fieldname)) throw new AppError(422, 'duplicate_field', '上传字段重复。')
        data[part.fieldname] = String(part.value)
      }
    }
    if (!upload) throw new AppError(422, 'missing_job_file', '请选择岗位文件。')
    const { title, company, requestKey } = fields.parse(data)
    return rag.uploadJobFile(upload.blob, title, company, upload.name, requestKey)
  })

  app.get('/api/jobs/:id/attachment', async (request, reply) => {
    const rag = currentRag(request)
    const { id } = z.object({ id: z.uuid() }).parse(request.params)
    const file = await rag.downloadJobFile(id)
    const name = encodeURIComponent(file.filename).replace(/['()*]/g, c => '%' + c.charCodeAt(0).toString(16))
    return reply.type(file.mime)
      .header('Content-Disposition', `attachment; filename*=UTF-8''${name}`)
      .header('Content-Security-Policy', "sandbox; default-src 'none'")
      .send(file.data)
  })
}
