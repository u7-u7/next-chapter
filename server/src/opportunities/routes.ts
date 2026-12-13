import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import { AppError } from '../errors.js'
import type { RagClient } from '../rag/client.js'
import { resumeSkills } from './matches.js'
import { OpportunityStore, opportunityDatabase } from './store.js'
import { CatalogWatchStore, searchCriteria } from './watchlist.js'

const flag = z.enum(['true', 'false', '1', '0']).optional().transform(value => value === 'true' || value === '1')
export const opportunityQuerySchema = searchCriteria.extend({
  // Legacy country query is accepted but cannot widen the fixed China work-location scope.
  country: z.string().max(300).optional(), savedOnly: flag, favoriteOnly: flag, resumeId: z.uuid().optional(), changedSince: z.iso.datetime().optional(),
  page: z.coerce.number().int().min(1).max(100000).default(1), pageSize: z.coerce.number().int().min(1).max(100).default(20),
})
const params = z.object({ id: z.uuid() })
const watch = async () => new CatalogWatchStore(await opportunityDatabase())

export function registerCatalogRoutes(app: FastifyInstance, actor: (request: FastifyRequest) => { owner: string; rag: Pick<RagClient, 'readText'> }) {
  app.get('/api/opportunities', async request => {
    const { owner, rag } = actor(request), query = opportunityQuerySchema.parse(request.query)
    const skills = query.resumeId ? resumeSkills((await rag.readText(query.resumeId, 'resume')).text) : []
    if (query.resumeId && !skills.length) throw new AppError(422, 'no_catalog_skills', '这份简历中没有识别到可用于推荐的关键词。可以换一份简历或直接搜索岗位。')
    return new OpportunityStore(await opportunityDatabase()).list(owner, query, skills)
  })
  app.put('/api/opportunities/:id/favorite', async (request, reply) => {
    const { owner } = actor(request), { id } = params.parse(request.params)
    const { revision } = z.object({ revision: z.number().int().positive().max(2147483647) }).strict().parse(request.body)
    await (await watch()).favorite(owner, id, revision)
    return reply.code(204).send()
  })
  app.delete('/api/opportunities/:id/favorite', async (request, reply) => {
    const { owner } = actor(request), { id } = params.parse(request.params)
    await (await watch()).favorite(owner, id, null)
    return reply.code(204).send()
  })
  app.get('/api/opportunities/searches', async request => {
    const { owner } = actor(request)
    return (await watch()).read(owner)
  })
  app.post('/api/opportunities/searches', async (request, reply) => {
    const { owner } = actor(request), criteria = searchCriteria.parse(request.body)
    await (await watch()).save(owner, criteria)
    return reply.code(204).send()
  })
  app.patch('/api/opportunities/searches/:id', async (request, reply) => {
    const { owner } = actor(request), { id } = params.parse(request.params)
    const action = z.union([z.object({ subscribed: z.boolean() }).strict(), z.object({ checkedAt: z.iso.datetime() }).strict()]).parse(request.body)
    await (await watch()).change(owner, id, action)
    return reply.code(204).send()
  })
  app.delete('/api/opportunities/searches/:id', async (request, reply) => {
    const { owner } = actor(request), { id } = params.parse(request.params)
    await (await watch()).change(owner, id, 'delete')
    return reply.code(204).send()
  })
}
