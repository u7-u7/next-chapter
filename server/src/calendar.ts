import { createHash, randomBytes } from 'node:crypto'
import type { FastifyInstance, FastifyRequest } from 'fastify'
import { applicationScheduleEvents, calendarFile } from '../../shared/application-schedule.js'
import { pool } from './db.js'
import { listApplications } from './store.js'

export const calendarFeedRoute = '/api/calendar/feed/:token'
const digest = (token: string) => createHash('sha256').update(token).digest('hex')

export function registerCalendarRoutes(app: FastifyInstance, actor: (request: FastifyRequest) => { owner: string }) {
  app.get('/api/calendar/subscription', async request => {
    const result = await pool.query('SELECT 1 FROM job_assistant.calendar_subscriptions WHERE owner=$1', [actor(request).owner])
    return { active: result.rows.length > 0 }
  })
  app.post('/api/calendar/subscription', async request => {
    const token = randomBytes(32).toString('base64url')
    await pool.query(`INSERT INTO job_assistant.calendar_subscriptions(owner,token_hash) VALUES($1,$2)
      ON CONFLICT(owner) DO UPDATE SET token_hash=EXCLUDED.token_hash, created_at=now()`, [actor(request).owner, digest(token)])
    return { path: '/api/calendar/feed/' + token + '.ics' }
  })
  app.delete('/api/calendar/subscription', async (request, reply) => {
    await pool.query('DELETE FROM job_assistant.calendar_subscriptions WHERE owner=$1', [actor(request).owner])
    return reply.status(204).send()
  })

  // This route alone accepts an opaque capability. Ignore cookies and never take an owner from the client.
  app.get<{ Params: { token: string } }>(calendarFeedRoute, async (request, reply) => {
    reply.header('Referrer-Policy', 'no-referrer').header('X-Robots-Tag', 'noindex, nofollow')
    const match = /^([\w-]{43})\.ics$/.exec(request.params.token)
    if (!match) return reply.status(404).send()
    const result = await pool.query<{ owner: string }>('SELECT owner FROM job_assistant.calendar_subscriptions WHERE token_hash=$1', [digest(match[1])])
    const owner = result.rows[0]?.owner
    if (!owner) return reply.status(404).send()
    const events = applicationScheduleEvents(await listApplications(owner, true))
    return reply.type('text/calendar; charset=utf-8').send(calendarFile(events))
  })
}
