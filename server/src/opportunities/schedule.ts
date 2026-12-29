import type { FastifyInstance } from 'fastify'
import { syncOpportunitySources } from './sync.js'
import { opportunitySources } from './sources.js'

// Opt in at deployment time. No source is requested by a browser or by default.
export function catalogSchedule(env: NodeJS.ProcessEnv) {
  const hours = Number(env.JOB_SYNC_HOURS || 0)
  if (hours === 0) return null
  const sources = [...new Set((env.JOB_SYNC_SOURCES ?? 'stapply-jd').split(',').map(id => id.trim()).filter(Boolean))]
  if (!Number.isInteger(hours) || hours < 1 || hours > 720 || !sources.length) throw new Error('请核对 JOB_SYNC_HOURS 和 JOB_SYNC_SOURCES。')
  if (sources.includes('all') && sources.length !== 1) throw new Error('全部来源不能与单独来源混用。')
  return { hours, sources: sources[0] === 'all' ? opportunitySources.map(source => source.id) : sources }
}

export function startCatalogSync(app: FastifyInstance) {
  let schedule
  try { schedule = catalogSchedule(process.env) }
  catch { console.warn('岗位自动同步未启用，请核对 JOB_SYNC_HOURS 和 JOB_SYNC_SOURCES。'); return }
  if (!schedule) return
  const { hours, sources } = schedule, controller = new AbortController()
  let timer: NodeJS.Timeout | undefined
  let pending: Promise<void> | undefined
  const tick = async () => {
    try {
      const { opportunityDatabase, syncIntervalSql } = await import('./store.js')
      const db = await opportunityDatabase()
      const recent = await db.query<{ id: string }>(`SELECT id FROM job_assistant.opportunity_sources WHERE last_attempt_at > now()-${syncIntervalSql('$1')}`, [hours])
      const due = sources.filter(id => !recent.rows.some(row => row.id === id))
      // Another instance may finish a source while this batch runs. Recheck when claiming each lease.
      if (due.length) await syncOpportunitySources(due, controller.signal, result => console.log('岗位自动同步', result.sourceId, result.status), hours)
    } catch {
      if (!controller.signal.aborted) console.warn('岗位自动同步失败，请核对来源配置或稍后查看同步状态。')
    }
    if (!controller.signal.aborted) timer = setTimeout(() => { pending = tick() }, 60_000).unref()
  }
  app.addHook('onClose', async () => { controller.abort(); clearTimeout(timer); await pending })
  app.addHook('onListen', async () => { pending = tick() })
}
