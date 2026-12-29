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
    await t.test('standalone migration initializes a fresh database', async () => {
      // Keep the main database empty for the concurrent startup test below.
      await pool.query('CREATE DATABASE standalone')
      const url = new URL(process.env.DATABASE_URL!)
      url.pathname = '/standalone'
      const result = execFileSync(process.execPath, ['--import', 'tsx', 'scripts/migrate-opportunities.ts'], { encoding: 'utf8', env: { ...process.env, DATABASE_URL: url.href } })
      assert.match(result, /opportunity_bookmarks/)
    })
    await Promise.all([initializeDatabase(), initializeDatabase()])
    await t.test('CSV identifiers are stable per owner while stored primary keys are independent', async () => {
      const { ApplicationStore } = await import('../src/store.js')
      const store = new ApplicationStore(pool), clientId = randomUUID()
      const save = (owner: string) => store.save(owner, { clientId, company: owner, role: '研发', status: 'saved', notes: '', nextAt: null })
      const rows = await Promise.all([save('a'), save('a'), save('b')])
      assert.deepEqual(rows.map(row => row.company), ['a', 'a', 'b'])
      const stored = await pool.query('SELECT id FROM job_assistant.applications WHERE request_key=$1', [clientId])
      assert.equal(stored.rowCount, 2); assert.ok(stored.rows.every(row => row.id !== clientId))
      assert.equal((await store.list('b', true))[0]?.id, clientId)
      await store.delete('b', clientId, 1)
      assert.equal((await store.get('a', clientId)).company, 'a')
    })
    await t.test('a stale scheduler cannot claim a source just refreshed by another replica', async () => {
      const { OpportunityStore } = await import('../src/opportunities/store.js')
      const catalog = new OpportunityStore(pool)
      await pool.query("INSERT INTO job_assistant.opportunity_sources(id,name,homepage,kind,license) VALUES('demo','demo','demo','official','test')")
      const claims = await Promise.all([catalog.claimSource('demo', 24), catalog.claimSource('demo', 24)])
      assert.equal(claims.filter(Boolean).length, 1)
      await catalog.failSource('demo', claims.find(Boolean) as string, 'offline')
      assert.equal(await catalog.claimSource('demo', 24), false)
      const retry = await catalog.claimSource('demo')
      assert.ok(retry, 'manual retry remains available')
      await catalog.failSource('demo', retry, 'offline')
      await pool.query("UPDATE job_assistant.opportunity_sources SET last_attempt_at=now()-interval '7 hours' WHERE id='demo'")
      const next = await Promise.all([catalog.claimSource('demo', 24), catalog.claimSource('demo', 24)])
      assert.equal(next.filter(Boolean).length, 1, 'an overdue retry belongs to just one replica')
      await catalog.failSource('demo', next.find(Boolean) as string, 'offline')
      await pool.query("UPDATE job_assistant.opportunity_sources SET status='ready',last_attempt_at=now()-interval '7 hours' WHERE id='demo'")
      assert.equal(await catalog.claimSource('demo', 24), false, 'successful sources retain the regular cadence')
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
      assert.notEqual(agenda([sample], defaults, time)[0]?.id, agenda([sample], defaults, time + 86400000)[0]?.id)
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
    await t.test('repeating a subscription change preserves the seen timestamp', async () => {
      const { CatalogWatchStore } = await import('../src/opportunities/watchlist.js')
      const watch = new CatalogWatchStore(pool), owner = 'subscriber'
      await watch.save(owner, { q: '测试', availability: 'open' })
      const search = (await watch.read(owner)).searches[0]!
      await watch.change(owner, search.id, { subscribed: true })
      assert.equal((await watch.read(owner)).searches[0]?.seenAt, search.seenAt)
      await watch.change(owner, search.id, { subscribed: false })
      const paused = (await watch.read(owner)).searches[0]!
      assert.notEqual(paused.seenAt, search.seenAt)
      await watch.change(owner, search.id, { subscribed: true })
      assert.equal((await watch.read(owner)).searches[0]?.subscribed, true)
    })
    await t.test('a subscription saved or read during a snapshot sees the rows after commit', async () => {
      const { CatalogWatchStore } = await import('../src/opportunities/watchlist.js')
      const { OpportunityStore } = await import('../src/opportunities/store.js')
      const watch = new CatalogWatchStore(pool), owner = 'snapshot-reader'
      const token = await new OpportunityStore(pool).claimSource('demo')
      assert.ok(token)
      const writer = await pool.connect()
      try {
        await writer.query('BEGIN')
        await writer.query(`INSERT INTO job_assistant.opportunities(id,source_id,external_id,title,company,source_url,content_hash,china_eligible)
          VALUES($1,'demo','pending','后端开发','示例企业','https://example.invalid','hash',true)`, [randomUUID()])
        await watch.save(owner, { q: '后端开发', availability: 'open' })
        const before = await watch.read(owner), search = before.searches[0]!
        assert.equal(search.updates, 0)
        await watch.change(owner, search.id, { subscribed: false })
        await watch.change(owner, search.id, { subscribed: true })
        await watch.change(owner, search.id, { checkedAt: before.checkedAt })
        await writer.query("UPDATE job_assistant.opportunity_sources SET status='ready',sync_token=NULL,lease_until=NULL WHERE sync_token=$1", [token])
        await writer.query('COMMIT')
        const after = await watch.read(owner)
        assert.equal(after.searches[0]?.updates, 1)
        await watch.change(owner, search.id, { checkedAt: after.checkedAt })
        assert.equal((await watch.read(owner)).searches[0]?.updates, 0)
      } finally {
        await writer.query('ROLLBACK')
        writer.release()
      }
    })
    await t.test('full catalog pages collapse only cross-source matches and keep the preferred link', async () => {
      const { OpportunityStore } = await import('../src/opportunities/store.js')
      const catalog = new OpportunityStore(pool), owner = 'catalog-pages'
      const before = await catalog.list(owner, { page: 1, pageSize: 20 })
      await pool.query("INSERT INTO job_assistant.opportunity_sources(id,name,homepage,kind,license) VALUES('second','second','second','official','test')")
      const first = randomUUID(), other = randomUUID()
      await pool.query(`INSERT INTO job_assistant.opportunities(id,source_id,external_id,title,company,source_url,content_hash,china_eligible,china_locations,availability,posted_at)
        VALUES($1,'demo','primary','工程师','Acme','https://example.invalid','hash',true,'{北京}','active',now()),
              ($2,'second','mirror','工程师',' acme ','https://example.invalid','hash',true,'{北京}','unknown',now())`, [first, other])
      const page = await catalog.list(owner, { page: 1, pageSize: 1 })
      assert.equal(page.total, before.total + 1)
      assert.equal(page.items[0]?.id, first)
      assert.deepEqual(page.items[0]?.alternatives?.map(row => row.id), [other])
      assert.notEqual((await catalog.list(owner, { page: 2, pageSize: 1 })).items[0]?.id, first)
      assert.equal((await catalog.list(owner, { page: 1, pageSize: 1, sourceId: 'second' })).items[0]?.id, other)
    })
    await t.test('reviewing the newest favorite does not change older alert IDs', async () => {
      const { inbox } = await import('../src/notifications/feed.js')
      const { CatalogWatchStore } = await import('../src/opportunities/watchlist.js')
      const watch = new CatalogWatchStore(pool), owner = 'favorites', older = randomUUID(), newer = randomUUID()
      for (const id of [older, newer]) {
        await pool.query(`INSERT INTO job_assistant.opportunities(id,source_id,external_id,title,company,source_url,content_hash,china_eligible,revision)
          VALUES($1,'demo',$2,'研发','合成企业','https://example.invalid','hash',true,2)`, [id, id])
        await watch.favorite(owner, id, 1)
      }
      const before = await inbox(owner)
      assert.equal(before.items.length, 2)
      await watch.favorite(owner, newer, 2)
      assert.deepEqual((await inbox(owner)).items, before.items.filter(item => item.href.includes(older)))
      assert.equal((await inbox(owner)).items.length, 1)
    })
    await pool.query("INSERT INTO job_assistant.preferences(owner,allow_ai) VALUES('alice',true)")
    await pool.query("INSERT INTO job_assistant.credentials(owner,provider,ciphertext) VALUES('alice','test','synthetic')")
    async function queued() {
      const id = randomUUID()
      await pool.query(`INSERT INTO job_assistant.tasks(id,owner,request_key,kind,provider_id,credential_revision,status)
        VALUES($1,'alice',$2,'chat','test',1,'queued')`, [id, randomUUID()])
      return loadTask('alice', id)
    }
    await t.test('failed tasks retain usage and the most complete progress from either write', async () => {
      const usage = { input: 2, output: 1, total: 3 }
      const hit = { id: '1', documentId: 'doc', title: 'test', text: 'text', score: 1,
        source: { policyId: 'test', generation: 1, basis: {}, evidence: {} } }
      for (const newer of [true, false]) {
        const task = await queued()
        assert.ok(await claimTask(task))
        await saveProgress(task, { output: newer ? 'x' : 'xyz', citations: newer ? [hit] : [], usage })
        await finishTask(task, { status: 'failed', error: 'offline', messages: [], output: newer ? 'xyz' : 'x', citations: newer ? [] : [hit] })
        const result = await loadTask('alice', task.id)
        assert.deepEqual(result.usage, usage); assert.equal(result.output, 'xyz'); assert.deepEqual(result.citations, [hit])
      }
    })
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
    await t.test('document deletion detaches legacy rewrite tasks retained by other approvals', async t => {
      const { createApp } = await import('../src/app.js')
      const { RagClient } = await import('../src/rag/client.js')
      const user = { id: randomUUID(), tenantId: 1, name: 'test', email: 'a@example.invalid' }
      const owner = '1:' + user.id, doc = randomUUID(), session = randomUUID(), task = randomUUID()
      await pool.query(`INSERT INTO job_assistant.sessions(id,owner,kind,title,document_ids) VALUES($1,$2,'chat','test',$3)`, [session, owner, JSON.stringify([doc])])
      await pool.query(`INSERT INTO job_assistant.tasks(id,owner,session_id,request_key,kind,provider_id,credential_revision,status)
        VALUES($1,$2,$3,'legacy','rewrite','test',1,'succeeded')`, [task, owner, session])
      await pool.query(`INSERT INTO job_assistant.approved(id,owner,resume_id,task_id,title,content,version) VALUES($1,$2,$3,$4,'test','ok',1)`, [randomUUID(), owner, randomUUID(), task])
      t.mock.method(RagClient.prototype, 'me', async () => user)
      t.mock.method(RagClient.prototype, 'documentRevision', async () => 1)
      t.mock.method(RagClient.prototype, 'assertDocumentOwnership', async () => {})
      t.mock.method(RagClient.prototype, 'deleteDocument', async () => {})
      const app = await createApp(), headers = { cookie: 'chapter_session=synthetic', 'x-user-scope': owner }
      t.mock.method(pool, 'end', async () => {})
      try {
        const url = '/api/documents/' + doc
        const preview = await app.inject({ url: url + '/impact?kind=resume', headers })
        const response = await app.inject({ method: 'DELETE', url: url + '?kind=resume', headers, payload: { digest: preview.json().digest } })
        assert.equal(response.statusCode, 204, response.body)
        assert.equal((await pool.query('SELECT session_id FROM job_assistant.tasks WHERE id=$1', [task])).rows[0].session_id, null)
        assert.equal((await pool.query('SELECT id FROM job_assistant.sessions WHERE id=$1', [session])).rowCount, 0)
      } finally { await app.close() }
    })
  } finally { await pool.end() }
})
