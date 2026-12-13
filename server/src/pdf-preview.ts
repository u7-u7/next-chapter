import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import { previewResumePdf } from './exports.js'

const input = z.object({
  title: z.string().trim().min(1).max(120),
  content: z.string().max(100000).refine(value => !!value.trim()),
  templateId: z.string().min(1).max(160),
}).strict()

export function registerPdfPreview(app: FastifyInstance, actor: (request: FastifyRequest) => unknown) {
  app.post('/api/resume/preview', async (request, reply) => {
    actor(request)
    const { title, content, templateId } = input.parse(request.body)
    const { buffer, ...report } = await previewResumePdf({ title, content }, templateId)
    reply.header('Cache-Control', 'private, no-store')
    return { ...report, pdf: buffer.toString('base64') }
  })
}
