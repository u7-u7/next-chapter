// Run with node --import tsx --test server/test/multi-instance.integration.ts.
// Requires local initdb and pg_ctl. Never uses an existing database or network port.
import { execFileSync } from 'node:child_process'
import { mkdtempSync, rmSync } from 'node:fs'
import { randomUUID } from 'node:crypto'
import assert from 'node:assert/strict'
import test from 'node:test'

test('concurrent startup and task leases on an isolated PostgreSQL cluster', async t => {
  const dir = mkdtempSync('/tmp/next-chapter-lease-')
  const data = dir + '/pg'
  execFileSync('initdb', ['-D', data, '-A', 'trust', '-U', 'lease_test', '--locale=C', '-E', 'UTF8'])
  execFileSync('pg_ctl', ['-D', data, '-o', `-k ${dir} -c listen_addresses=''`, '-l', dir + '/log', '-w', 'start'])
  t.after(() => {
    execFileSync('pg_ctl', ['-D', data, '-m', 'fast', '-w', 'stop'])
    rmSync(dir, { recursive: true, force: true })
  })
  Object.assign(process.env, {
    DATABASE_URL: `postgresql://lease_test@localhost/postgres?host=${encodeURIComponent(dir)}&port=5432`,
    RAG_BASE_URL: 'http://127.0.0.1:1', APP_ENCRYPTION_KEY: 'ca'.repeat(32),
  })
  const { initializeDatabase, pool, recoverInterruptedTasks } = await import('../src/db.js')
  const { claimTask, loadTask, renewTask, finishTask, cancelTask, saveProgress } = await import('../src/ai/repository.js')
  try {
    await Promise.all([initializeDatabase(), initializeDatabase()])
    await t.test('a stale scheduler cannot claim a source just refreshed by another replica', async () => {
      const { OpportunityStore } = await import('../src/opportunities/store.js')
      const catalog = new OpportunityStore(pool)
      await pool.query("INSERT INTO job_assistant.opportunity_sources(id,name,homepage,kind,license) VALUES('demo','demo','demo','official','test')")
      const claims = await Promise.all([catalog.claimSource('demo', 24), catalog.claimSource('demo', 24)])
      assert.equal(claims.filter(Boolean).length, 1)
      await catalog.failSource('demo', claims.find(Boolean) as string, 'offline')
      assert.equal(await catalog.claimSource('demo', 24), false)
      assert.ok(await catalog.claimSource('demo'), 'manual retry remains available')
    })
    await pool.query("INSERT INTO job_assistant.preferences(owner,allow_ai) VALUES('alice',true)")
    await pool.query("INSERT INTO job_assistant.credentials(owner,provider,ciphertext) VALUES('alice','test','synthetic')")
    async function queued() {
      const id = randomUUID()
      await pool.query(`INSERT INTO job_assistant.tasks(id,owner,request_key,kind,provider_id,credential_revision,status)
        VALUES($1,'alice',$2,'chat','test',1,'queued')`, [id, randomUUID()])
      return loadTask('alice', id)
    }
    const running = await queued(), waiting = await queued(), cancelled = await queued()
    assert.deepEqual((await Promise.all([claimTask(running), claimTask(running)])).sort(), [false, true])
    await saveProgress(running, { output: 'partial', citations: [] })
    await recoverInterruptedTasks()
    await renewTask(running)
    assert.equal((await loadTask('alice', waiting.id)).status, 'queued')
    assert.equal(await claimTask(cancelled), true)
    await cancelTask('alice', cancelled.id)
    await assert.rejects(renewTask(cancelled))
    await pool.query("UPDATE job_assistant.tasks SET updated_at=now()-interval '61 seconds'")
    assert.equal(await claimTask(waiting), false)
    await assert.rejects(renewTask(running))
    await assert.rejects(saveProgress(running, { output: 'late', citations: [] }))
    await finishTask(running, { status: 'succeeded', output: 'late', messages: [], error: null, citations: [] })
    await Promise.all([recoverInterruptedTasks(), recoverInterruptedTasks()])
    const result = await loadTask('alice', running.id)
    assert.equal(result.status, 'interrupted')
    assert.equal(result.output, 'partial')
    assert.equal((await loadTask('alice', waiting.id)).status, 'interrupted')
    assert.equal((await loadTask('alice', cancelled.id)).status, 'cancelled')
  } finally { await pool.end() }
})
