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
    await t.test('subscriptions, rescheduling, time zones and private push delivery across replicas', async t => {
      const { addDevice, dispatch } = await import('../src/notifications/push.js')
      const { inbox, defaults, agenda } = await import('../src/notifications/feed.js')
      const { CatalogWatchStore } = await import('../src/opportunities/watchlist.js')
      const { createECDH, randomBytes } = await import('node:crypto')
      const owner = 'notices', watch = new CatalogWatchStore(pool)
      await watch.save(owner, { q: '测试', availability: 'open' })
      await pool.query(`INSERT INTO job_assistant.opportunities(id,source_id,external_id,title,company,source_url,content_hash,china_eligible)
        VALUES($1,'demo','demo','测试开发','合成企业','https://example.invalid','hash',true)`, [randomUUID()])
      const { recommendationProfile } = await import('../src/opportunities/matches.js')
      const { OpportunityStore } = await import('../src/opportunities/store.js')
      const profile = recommendationProfile('求职意向：测试开发，3 年自动化测试经验')
      const page = await new OpportunityStore(pool).list(owner, { q: '测试', page: 1, pageSize: 20 }, profile)
      assert.equal(page.items[0]?.title, '测试开发')
      assert.ok(page.items[0]?.recommendation?.matches.includes('测试开发'))
      const appId = randomUUID()
      await pool.query(`INSERT INTO job_assistant.applications(id,owner,company,role,status,tracking)
        VALUES($1,$2,'示例','测试','interview',jsonb_build_object('progress','first_interview','firstInterviewAt',now()+interval '10 minutes'))`, [appId,owner])
      const first = await inbox(owner)
      assert.deepEqual(first.items.map(i=>i.kind), ['jobs','interview'])
      assert.equal((await inbox('stranger')).items.length, 0)
      const sample = { id: appId, company: '示例', role: '岗位', status: 'saved' as const, updatedAt:'2026-12-01T00:00:00Z',
        nextAt:null, tracking: { progress:'saved' as const, appliedAt:null, deadlineOn:'2026-12-03',
          assessmentAt:null, writtenAt:null, firstInterviewAt:null, secondInterviewAt:null, hrInterviewAt:null } }
      const time = Date.parse('2026-12-01T17:00:00Z')
      assert.equal(agenda([sample], defaults, time)[0]?.kind, 'deadline')
      assert.equal(agenda([sample], { ...defaults,timeZone:'UTC' }, time).length, 0)
      assert.equal(agenda([{ ...sample, status:'closed' }], defaults, time).length, 0)
      const keys = { auth:randomBytes(16).toString('base64url'), p256dh:createECDH('prime256v1').generateKeys().toString('base64url') }
      const endpoint = 'https://fcm.googleapis.com/fcm/send/synthetic'
      await assert.rejects(addDevice(owner, { keys, endpoint:'https://fcm.googleapis.com.evil.invalid/fcm/send/x' }))
      await addDevice(owner, { endpoint, keys, expirationTime:null })
      await assert.rejects(addDevice('other', { endpoint, keys }))
      const saved = (await pool.query('SELECT subscription FROM job_assistant.notice_devices')).rows[0]
      assert.equal(saved.subscription.includes(endpoint), false)
      let sent = 0
      t.mock.method(globalThis,'fetch',async (url: string, init: RequestInit) => {
        assert.equal(url, endpoint)
        const headers = new Headers(init.headers)
        assert.match(headers.get('authorization')!, /^vapid /i)
        assert.equal(headers.get('content-encoding'), 'aes128gcm')
        sent++
        return new Response(null,{status:201})
      })
      const due = () => pool.query('UPDATE job_assistant.notice_devices SET next_check=now()')
      await Promise.all([dispatch(),dispatch()])
      assert.equal(sent,1)
      await due(); await dispatch()
      assert.equal(sent,1)
      await pool.query("UPDATE job_assistant.applications SET tracking=tracking || jsonb_build_object('firstInterviewAt',now()+interval '30 minutes') WHERE id=$1",[appId])
      const changed = await inbox(owner)
      assert.equal(changed.items[0]?.id, first.items[0]?.id)
      assert.notEqual(changed.items[1]?.id, first.items[1]?.id)
      await due(); await dispatch(async () => 503)
      assert.equal((await pool.query('SELECT failures FROM job_assistant.notice_devices')).rows[0].failures, 1)
      await due(); await dispatch(async () => 410)
      assert.equal((await pool.query('SELECT id FROM job_assistant.notice_devices')).rowCount, 0)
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
