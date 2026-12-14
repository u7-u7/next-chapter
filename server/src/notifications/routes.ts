import type { FastifyInstance, FastifyRequest } from 'fastify'
import { z } from 'zod'
import { pool } from '../db.js'
import { inbox, settingsSchema } from './feed.js'
import { addDevice, installation, pushKey } from './push.js'

const hash = z.string().regex(/^[a-f0-9]{64}$/)

export function registerNotificationRoutes(app: FastifyInstance, actor: (request: FastifyRequest) => { owner: string }) {
  app.get('/api/notifications', async request => {
    const { owner } = actor(request)
    const devices = await pool.query(`SELECT id,added_at AS "addedAt",failures>0 AS "lastError"
      FROM job_assistant.notice_devices WHERE owner=$1 AND installation=$2 ORDER BY added_at DESC`, [owner, installation])
    return { ...await inbox(owner), devices: devices.rows, pushKey }
  })
  app.put('/api/notifications/settings', async (request, reply) => {
    const settings = settingsSchema.parse(request.body)
    await pool.query(`INSERT INTO job_assistant.notice_preferences(owner,settings) VALUES($1,$2)
      ON CONFLICT(owner) DO UPDATE SET settings=excluded.settings`, [actor(request).owner, settings])
    return reply.code(204).send()
  })
  app.post('/api/notifications/read', async (request, reply) => {
    const { ids } = z.object({ ids: z.array(hash).min(1).max(500) }).strict().parse(request.body)
    await pool.query(`INSERT INTO job_assistant.notice_preferences AS p(owner,read_ids) VALUES($1,$2)
      ON CONFLICT(owner) DO UPDATE SET read_ids=ARRAY(
        SELECT value FROM unnest(excluded.read_ids || p.read_ids) WITH ORDINALITY AS x(value,position)
        GROUP BY value ORDER BY min(position) LIMIT 2000)`, [actor(request).owner, [...new Set(ids)]])
    return reply.code(204).send()
  })
  app.post('/api/notifications/devices', request => addDevice(actor(request).owner, request.body))
  app.delete('/api/notifications/devices/:id', async (request, reply) => {
    const { id } = z.object({ id: hash }).parse(request.params)
    await pool.query('DELETE FROM job_assistant.notice_devices WHERE owner=$1 AND id=$2', [actor(request).owner, id])
    return reply.code(204).send()
  })
}
