if (process.argv.includes('--help')) {
  console.log('npm run jobs:migrate — 初始化本地岗位目录及国内城市索引。可加 --rebuild-locations 重新分类已有岗位地点。')
} else {
  const { pool, initializeDatabase } = await import('../server/src/db.js')
  try {
    const { applyOpportunityMigration } = await import('../server/src/opportunities/migration.js')
    await initializeDatabase()
    await applyOpportunityMigration(pool, process.argv.includes('--rebuild-locations'))
    const tables = (await pool.query<{ table_name: string }>("SELECT table_name FROM information_schema.tables WHERE table_schema='job_assistant' AND table_name IN ('opportunity_sources','opportunities','opportunity_bookmarks') ORDER BY table_name")).rows.map(row => row.table_name)
    if (tables.length !== 3) throw new Error('岗位表未完整创建')
    console.log(JSON.stringify({ schema: 'job_assistant', tables, reusedDatabase: true }))
  } finally { await pool.end() }
}
