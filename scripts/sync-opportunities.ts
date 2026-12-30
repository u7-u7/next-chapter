import { parseArgs } from 'node:util'
import { AppError } from '../server/src/errors.js'
const { values } = parseArgs({ options: { source: { type: 'string', multiple: true }, all: { type: 'boolean' }, status: { type: 'boolean' }, 'verify-only': { type: 'boolean' }, 'list-sources': { type: 'boolean' }, help: { type: 'boolean' } } })
const { opportunitySources } = await import('../server/src/opportunities/sources.js')
if (values.help || !values.all && !values.status && !values.source?.length && !values['list-sources']) {
  console.log(`用法：npm run jobs:sync -- --all | --source stapply-jd [--source tencent] | --status | --list-sources\n只读校验：npm run jobs:sync -- --verify-only --source stapply-moka\n注册来源：${opportunitySources.map(source => source.id).join('、')}。校验与同步均不使用模型 Key。`)
} else if (values['list-sources']) {
  console.log(JSON.stringify(opportunitySources.map(({ id, name, kind, homepage }) => ({ id, name, kind, homepage })), null, 2))
} else {
  if (values.all && values.source?.length) throw new Error('--all 与 --source 不能同时使用')
  if (values.status && values['verify-only']) throw new Error('--status 与 --verify-only 不能同时使用')
  const controller = new AbortController(), stop = () => controller.abort()
  process.once('SIGINT', stop); process.once('SIGTERM', stop)
  try {
    if (values['verify-only']) {
      const selected = values.source?.length ? values.source.map(id => opportunitySources.find(source => source.id === id)) : opportunitySources
      if (selected.some(source => !source)) throw new Error('请选择 --list-sources 中的已注册来源')
      for (const source of selected) {
        if (!source) continue
        const started = Date.now(); let peakRssBytes = process.memoryUsage().rss
        const sampling = setInterval(() => { peakRssBytes = Math.max(peakRssBytes, process.memoryUsage().rss) }, 100)
        try {
          const snapshot = await source.fetch(controller.signal)
          peakRssBytes = Math.max(peakRssBytes, process.memoryUsage().rss)
          console.log(JSON.stringify({ phase: 'verified-no-database', sourceId: source.id, complete: snapshot.complete, expectedCount: snapshot.expectedCount, receivedCount: snapshot.receivedCount, jobs: snapshot.jobs.length, companies: new Set(snapshot.jobs.map(job => job.company)).size, active: snapshot.jobs.filter(job => job.availability === 'active').length, snapshotAt: snapshot.snapshotAt, warnings: snapshot.warnings, elapsedMs: Date.now() - started, peakRssBytes, heapUsedBytes: process.memoryUsage().heapUsed, processMaxRssBytes: process.resourceUsage().maxRSS * 1024 }))
          if (!snapshot.complete && !process.exitCode) process.exitCode = 2
        } catch (error) {
          // A failed check must not hide the remaining sources or disclose
          // connection details in a stack trace. An explicit stop still wins.
          const code = controller.signal.aborted ? 'source_aborted' : error instanceof AppError ? error.code
            : error instanceof Error && error.name === 'TimeoutError' ? 'job_source_timeout' : 'job_source_sync_failed'
          console.log(JSON.stringify({ phase: 'verified-no-database', sourceId: source.id, complete: false, code, elapsedMs: Date.now() - started }))
          process.exitCode = 1
          if (controller.signal.aborted) break
        } finally { clearInterval(sampling) }
      }
    } else {
      const { pool } = await import('../server/src/db.js')
      try {
        if (values.status) {
          const { overview } = await import('../server/src/opportunities/store.js')
          console.log(JSON.stringify(await overview(''), null, 2))
        } else {
          const { syncOpportunitySources } = await import('../server/src/opportunities/sync.js')
          console.log(JSON.stringify({ phase: 'starting', sources: values.source ?? 'all', note: '完整校验各来源后逐一提交；不会调用模型。' }))
          const results = await syncOpportunitySources(values.source ?? [], controller.signal, result => console.log(JSON.stringify(result)))
          process.exitCode = results.some(result => result.status === 'failed') ? 1 : results.some(result => result.status !== 'ready') ? 2 : 0
        }
      } finally { await pool.end() }
    }
  } finally { process.removeListener('SIGINT', stop); process.removeListener('SIGTERM', stop) }
}
