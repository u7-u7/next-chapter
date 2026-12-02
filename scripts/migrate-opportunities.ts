if (process.argv.includes('--help')) {
  console.log('npm run jobs:migrate — 在当前本机应用数据库的 job_assistant 中事务性新增岗位目录三表；不新建数据库。')
} else {
  const { pool } = await import('../server/src/db.js')
  try {
    const { applyOpportunityMigration } = await import('../server/src/opportunities/migration.js')
    await applyOpportunityMigration(pool)
    const tables = (await pool.query<{ table_name: string }>("SELECT table_name FROM information_schema.tables WHERE table_schema='job_assistant' AND table_name IN ('opportunity_sources','opportunities','opportunity_bookmarks') ORDER BY table_name")).rows.map(row => row.table_name)
    if (tables.length !== 3) throw new Error('岗位表未完整创建')
    console.log(JSON.stringify({ schema: 'job_assistant', tables, reusedDatabase: true }))
  } finally { await pool.end() }
}
