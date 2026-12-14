import { createECDH, ECDH, hkdfSync, randomUUID } from 'node:crypto'
import type { FastifyInstance } from 'fastify'
import { generateRequestDetails, type PushSubscription } from 'web-push'
import { z } from 'zod'
import { config } from '../config.js'
import { pool, transaction } from '../db.js'
import { seal, unseal } from '../crypto.js'
import { AppError } from '../errors.js'
import { digest, inbox } from './feed.js'

// A restore to a different Compose project must not notify the original devices.
export const installation = digest((process.env.WEB_PUSH_INSTALLATION ?? '') + ':' + config.APP_ORIGIN)
const key = Buffer.from(config.APP_ENCRYPTION_KEY, 'hex')
// Domain separation keeps all replicas on one stable signing identity.
const vapid = createECDH('prime256v1')
const signingKey = Buffer.from(hkdfSync('sha256', key, '', 'next-chapter/web-push/v1', 32))
vapid.setPrivateKey(signingKey)
export const pushKey = vapid.getPublicKey().toString('base64url')

function browserEndpoint(value: string) {
  try {
    const url = new URL(value)
    if (url.protocol !== 'https:' || url.port || url.username || url.password || url.hash) return false
    if (url.hostname === 'fcm.googleapis.com') return /^\/(fcm\/send|wp)\/.+/.test(url.pathname)
    if (url.hostname === 'updates.push.services.mozilla.com') return url.pathname.startsWith('/wpush/')
    if (url.hostname === 'web.push.apple.com') return url.pathname.length > 1
    return /^([a-z0-9-]+\.)*notify\.windows\.com$/.test(url.hostname) && url.pathname.startsWith('/w/')
  } catch { return false }
}

const subscription = z.object({
  endpoint: z.string().max(4096).refine(browserEndpoint),
  expirationTime: z.number().nullable().optional(),
  keys: z.object({
    auth: z.string().regex(/^[\w-]{22}$/),
    p256dh: z.string().regex(/^[\w-]{87}$/).refine(value => {
      const bytes = Buffer.from(value, 'base64url')
      try { return bytes[0] === 4 && !!ECDH.convertKey(bytes, 'prime256v1') } catch { return false }
    }),
  }).strict(),
}).strict()

export async function addDevice(owner: string, input: unknown) {
  const device = subscription.parse(input), id = digest(device.endpoint)
  const encrypted = seal(key, owner, 'push/' + id, 1, JSON.stringify(device))
  await transaction(async db => {
    await db.query("SELECT pg_advisory_xact_lock(hashtextextended('push:' || $1,0))", [owner])
    const others = await db.query('SELECT id FROM job_assistant.notice_devices WHERE owner=$1 AND id<>$2 AND installation=$3 LIMIT 5', [owner, id, installation])
    if (others.rows.length >= 5) throw new AppError(409, 'device_limit', '最多启用 5 个设备，请先移除旧设备。')
    const result = await db.query(`INSERT INTO job_assistant.notice_devices AS d(owner,id,subscription,installation) VALUES($1,$2,$3,$4)
      ON CONFLICT(id) DO UPDATE SET installation=excluded.installation,subscription=excluded.subscription,claim=NULL,failures=0,next_check=now()
      WHERE d.owner=excluded.owner`, [owner, id, encrypted, installation])
    if (!result.rowCount) throw new AppError(409, 'device_in_use', '设备已关联其他账号。请在原账号关闭推送后再启用。')
  })
  return { id }
}

async function deliver(target: PushSubscription) {
  const request = generateRequestDetails(target, 'update', {
    TTL: 600, topic: 'next-chapter', vapidDetails: {
      subject: process.env.WEB_PUSH_CONTACT || 'https://github.com/u7-u7/next-chapter',
      publicKey: pushKey, privateKey: signingKey.toString('base64url'),
    },
  })
  const response = await fetch(request.endpoint, { method: 'POST', redirect: 'error',
    headers: Object.fromEntries(Object.entries(request.headers).map(([k,v]) => [k,String(v)])),
    body: new Uint8Array(request.body), signal: AbortSignal.timeout(8000) })
  await response.body?.cancel()
  return response.status
}

interface Device { owner: string; id: string; subscription: string; sent_ids: string[]; claim: string }

// One generic notification per batch. No job names, URLs or user identifiers leave the service.
async function checkDevice(device: Device, send: typeof deliver) {
  const { owner, id, claim } = device
  try {
    const { items } = await inbox(owner)
    const ids = items.filter(item => !item.read).map(item => item.id)
    if (ids.some(value => !device.sent_ids.includes(value))) {
      const target = subscription.parse(JSON.parse(unseal(key, owner, 'push/' + id, 1, device.subscription)))
      const current = await pool.query('SELECT 1 FROM job_assistant.notice_devices WHERE id=$1 AND claim=$2 AND next_check>now()', [id, claim])
      if (!current.rowCount) return
      const status = await send(target)
      if (status === 404 || status === 410) {
        await pool.query('DELETE FROM job_assistant.notice_devices WHERE id=$1 AND claim=$2', [id, claim])
        return
      }
      if (status < 200 || status >= 300) throw new Error('push_failed')
    }
    const sent = [...new Set([...ids, ...device.sent_ids])].slice(0, 1500)
    await pool.query(`UPDATE job_assistant.notice_devices SET sent_ids=$3,claim=NULL,failures=0,next_check=now()+interval '55 seconds'
      WHERE id=$1 AND claim=$2`, [id, claim, sent])
  } catch {
    await pool.query(`UPDATE job_assistant.notice_devices SET claim=NULL,failures=least(6,failures+1),
      next_check=now()+interval '1 minute' * power(2,failures) WHERE id=$1 AND claim=$2`, [id, claim])
  }
}

export async function dispatch(send = deliver) {
  const { rows } = await pool.query<Device>(`WITH due AS (
      SELECT id FROM job_assistant.notice_devices WHERE installation=$2 AND next_check<=now() ORDER BY next_check LIMIT 5 FOR UPDATE SKIP LOCKED
    ) UPDATE job_assistant.notice_devices d SET claim=$1,next_check=now()+interval '2 minutes'
      FROM due WHERE d.id=due.id RETURNING d.*`, [randomUUID(), installation])
  await Promise.all(rows.map(device => checkDevice(device, send)))
  return rows.length
}

export function startNotifications(app: FastifyInstance) {
  let timer: NodeJS.Timeout | undefined, stopped = false, pending: Promise<void> | undefined
  function schedule(delay: number) {
    if (!stopped) timer = setTimeout(() => {
      pending = dispatch().then(count => schedule(count === 5 ? 250 : 5000), () => {
        console.warn('通知检查失败，稍后重试。')
        schedule(30000)
      })
    }, delay).unref()
  }
  app.addHook('onListen', async () => schedule(1000))
  app.addHook('onClose', async () => { stopped = true; clearTimeout(timer); await pending })
}
