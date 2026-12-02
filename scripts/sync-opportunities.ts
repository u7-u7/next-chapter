import { parseArgs } from 'node:util'
const { values } = parseArgs({ options: { source: { type: 'string', multiple: true }, all: { type: 'boolean' }, status: { type: 'boolean' }, help: { type: 'boolean' } } })
if (values.help || !values.all && !values.status && !values.source?.length) {
  console.log('用法：npm run jobs:sync -- --all | --source stapply-jd [--source tencent] | --status\n仅注册来源：stapply-feishu、stapply-jd、stapply-bytedance、stapply-beisen-legacy、tencent。查询与同步不使用模型 Key。')
} else {
  if (values.all && values.source?.length) throw new Error('--all 与 --source 不能同时使用')
  const { pool } = await import('../server/src/db.js')
  try {
    if (values.status) {
      const { overview } = await import('../server/src/opportunities/store.js')
      console.log(JSON.stringify(await overview(''), null, 2))
    } else {
      const controller = new AbortController(), stop = () => controller.abort()
      process.once('SIGINT', stop); process.once('SIGTERM', stop)
      try {
        const { syncOpportunitySources } = await import('../server/src/opportunities/sync.js')
        console.log(JSON.stringify({ phase: 'starting', sources: values.source ?? 'all', note: '完整校验各来源后逐一提交；不会调用模型。' }))
        const results = await syncOpportunitySources(values.source ?? [], controller.signal, result => console.log(JSON.stringify(result)))
        process.exitCode = results.some(result => result.status === 'failed') ? 1 : results.some(result => result.status !== 'ready') ? 2 : 0
      } finally { process.removeListener('SIGINT', stop); process.removeListener('SIGTERM', stop) }
    }
  } finally { await pool.end() }
}
