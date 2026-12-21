import test from 'node:test'
import assert from 'node:assert/strict'
import type pg from 'pg'
import { AppError } from '../src/errors.js'
import { importSnapshot, OpportunityJoinService, type OpportunityRag } from '../src/opportunities/join.js'
import { OpportunityStore, type OpportunityDatabase } from '../src/opportunities/store.js'
import type { RagDocument, RagJobInput } from '../src/rag/types.js'
import type { ApplicationTracking } from '../../shared/application-tracker.js'
import { readOpportunityDetail } from '../src/opportunities/read.js'
import { evidenceRows } from '../../web/src/lib/evidence.js'

interface Receipt {
  owner: string; opportunity_id: string; state: string; imported_revision: number; imported_snapshot: object
  document_id: string | null; application_id: string | null; operation_key: string; claim_token: string | null
  leased: boolean; last_error: string | null; updated_at: string
}
class JoinDatabase implements OpportunityDatabase {
  readonly receipts = new Map<string, Receipt>()
  readonly applications = new Map<string, { owner: string; status: string; company: string; role: string; notes: string; tracking: ApplicationTracking; revision: number }>()
  readonly calls: string[] = []
  transactions = 0
  revision = 1
  description = '初版合成岗位正文'
  salary = '20–30k'
  education = '本科'
  private transactionTail = Promise.resolve()
  private key(owner: unknown, id: unknown) { return `${owner}/${id}` }
  private result(rows: object[] = [], rowCount = rows.length) { return { rows, rowCount } }
  private receipt(values: unknown[]) { return this.receipts.get(this.key(values[0], values[1])) }

  async query<Row extends pg.QueryResultRow = pg.QueryResultRow>(sql: string, values: unknown[] = []) {
    this.calls.push(sql)
    const result = this.execute(sql, values)
    return { rows: structuredClone(result.rows) as Row[], rowCount: result.rowCount }
  }
  async connect() {
    const previous = this.transactionTail
    let release = () => {}
    this.transactionTail = new Promise<void>(resolve => { release = resolve })
    await previous
    return { query: this.query.bind(this), release }
  }

  private execute(sql: string, values: unknown[]) {
    if (sql === 'BEGIN') { this.transactions++; return this.result() }
    if (sql === 'COMMIT' || sql === 'ROLLBACK') { this.transactions--; return this.result() }
    if (sql.includes('pg_advisory_xact_lock')) return this.result()
    if (sql.startsWith('SELECT o.*')) return this.result([{
      id: 'job', source_id: 'official', source_name: '合成公开目录', title: '研发工程师', company: '测试公司', locations: ['Hangzhou'], china_locations: ['杭州'], country: '中国', category: '研发',
      recruitment_type: 'social', employment_type: '全职', salary: this.salary, experience: '', education: this.education, description: this.description, requirements: 'TypeScript',
      source_url: 'https://example.org/board#test', source_link_kind: 'board', effective_availability: 'active', revision: this.revision,
      posted_at: null, source_updated_at: null, fetched_at: null, snapshot_at: null, first_seen_at: '2026-12-02T00:00:00Z', last_seen_at: '2026-12-02T00:00:00Z', updated_at: '2026-12-02T00:00:00Z', bookmark: this.receipt(values) ?? null,
    }])
    if (sql.startsWith('SELECT revision')) return this.result([{ revision: this.revision, china_eligible: true }])
    if (sql.startsWith('SELECT *') && sql.includes('opportunity_bookmarks')) {
      const receipt = this.receipt(values)
      if (!receipt) return this.result()
      if (sql.includes('claim_token=$3') && receipt.claim_token !== values[2]) return this.result()
      if (sql.includes("state='ready'") && (receipt.state !== 'ready' || receipt.document_id !== values[2])) return this.result()
      return this.result([receipt])
    }
    if (sql.startsWith('INSERT INTO job_assistant.opportunity_bookmarks')) {
      const old = this.receipt(values)
      const receipt: Receipt = { owner: String(values[0]), opportunity_id: String(values[1]), state: 'pending', imported_revision: Number(values[2]), imported_snapshot: JSON.parse(String(values[3])), operation_key: old?.operation_key ?? String(values[4]), claim_token: String(values[5]), document_id: old?.document_id ?? null, application_id: old?.application_id ?? null, leased: true, last_error: null, updated_at: '2026-12-02T00:00:00Z' }
      this.receipts.set(this.key(values[0], values[1]), receipt); return this.result([receipt])
    }
    if (sql.startsWith('SELECT id FROM job_assistant.applications')) {
      const app = this.applications.get(String(values[1])); return this.result(app?.owner === values[0] ? [{ id: values[1] }] : [])
    }
    if (sql.startsWith('INSERT INTO job_assistant.applications')) {
      this.applications.set(String(values[0]), { owner: String(values[1]), status: 'saved', company: String(values[2]), role: String(values[3]), notes: String(values[4]), tracking: JSON.parse(String(values[5])), revision: 1 }); return this.result([], 1)
    }
    if (sql.startsWith('UPDATE job_assistant.applications') && sql.includes('tracking=jsonb_set')) {
      assert.match(sql, /WHERE owner=\$1 AND tracking->>'jdDocumentId'=\$2/)
      for (const application of this.applications.values()) if (application.owner === values[0] && application.tracking.jdDocumentId === values[1]) {
        application.tracking.jdDocumentId = null; application.revision++
      }
      return this.result()
    }
    if (sql.startsWith('UPDATE job_assistant.opportunity_bookmarks')) return this.updateReceipt(sql, values)
    throw new Error(`Unexpected controlled SQL: ${sql}`)
  }
  private updateReceipt(sql: string, values: unknown[]) {
    if (sql.includes('imported_revision=0')) {
      for (const receipt of this.receipts.values()) if (receipt.owner === values[0] && receipt.document_id === values[1]) {
        Object.assign(receipt, { state: 'failed', document_id: null, imported_revision: 0, imported_snapshot: {}, operation_key: values[2], claim_token: null, leased: false, last_error: values[3] })
      }
      return this.result()
    }
    const receipt = this.receipt(values)
    if (sql.includes('SET application_id=$3')) {
      if (!receipt) return this.result()
      receipt.application_id = String(values[2]); return this.result([receipt])
    }
    if (!receipt || receipt.claim_token !== values[2] || receipt.state !== 'pending') return this.result()
    if (sql.includes("state='ready'")) Object.assign(receipt, { state: 'ready', document_id: values[3], application_id: values[4], claim_token: null, leased: false, last_error: null })
    else Object.assign(receipt, { state: 'failed', claim_token: null, leased: false, last_error: values[3] })
    return this.result([receipt])
  }
}

function readyDocument(id = 'private-job'): RagDocument {
  return { id, kind: 'job', title: '合成岗位', company: '测试公司', revision: 1, versionId: 'version-1', createdAt: '2026-12-02T00:00:00Z', updatedAt: '2026-12-02T00:00:00Z', status: 'ready' }
}
class ControlledRag implements OpportunityRag {
  calls: { input: RagJobInput; key: string | undefined }[] = []
  status: RagDocument['status'] = 'ready'
  fail = false
  inaccessible = false
  documentStatus: RagDocument['status'] = 'ready'
  documentId = 'private-job'
  reads = 0
  gate?: Promise<void>
  constructor(private readonly database: JoinDatabase) {}
  async createJob(input: RagJobInput, key?: string) {
    assert.equal(this.database.transactions, 0, 'RAG must run outside the DB transaction')
    this.calls.push({ input, key }); await this.gate
    if (this.fail) throw new Error('synthetic dependency failure with secret upstream contents')
    return { ...readyDocument(this.documentId), status: this.status }
  }
  async document(id: string) { this.reads++; if (this.inaccessible) throw new AppError(404, 'not_found', 'synthetic'); return { ...readyDocument(id), status: this.documentStatus } }
  async assertJobOwnership(_id: string) { if (this.inaccessible) throw new AppError(404, 'not_found', 'synthetic') }
}

test('repeat joins use one private JD and one application; existing user stage is preserved', async () => {
  const database = new JoinDatabase(); const rag = new ControlledRag(database); const service = new OpportunityJoinService(database)
  const first = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.equal(first.created, true); assert.equal(first.bookmark.state, 'ready'); assert.equal(rag.calls.length, 1)
  const applicationId = first.bookmark.applicationId; assert.ok(applicationId)
  const application = database.applications.get(applicationId); assert.ok(application); application.status = 'interview'
  assert.deepEqual(application.tracking.locations, ['杭州']); assert.equal(application.tracking.recruitmentType, '社招')
  assert.equal(application.tracking.education, '本科'); assert.equal(application.tracking.salary, '20–30k')
  assert.equal(application.tracking.announcementUrl, 'https://example.org/board#test'); assert.equal(application.tracking.jdDocumentId, first.bookmark.documentId)
  assert.equal(application.tracking.deadlineOn, null); assert.equal(application.tracking.appliedAt, null)
  assert.ok(!application.tracking.jdText.includes('目录编号')); assert.ok(application.tracking.jdText.includes('初版合成岗位正文'))
  application.tracking.salary = '用户修改'; application.tracking.jdText = ''; application.tracking.progress = 'second_interview'
  const repeat = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.equal(repeat.created, false); assert.equal(repeat.bookmark.applicationId, applicationId)
  assert.equal(database.applications.size, 1); assert.equal(application.status, 'interview'); assert.equal(rag.calls.length, 1)
  assert.equal(application.tracking.salary, '用户修改'); assert.equal(application.tracking.jdText, ''); assert.equal(application.tracking.progress, 'second_interview')
})

test('failed r1 receipt retries the frozen body and stable operation key even after public r2', async () => {
  const database = new JoinDatabase(); const rag = new ControlledRag(database); const service = new OpportunityJoinService(database)
  rag.fail = true
  await assert.rejects(() => service.joinOpportunity('owner-A', rag, 'job', 1), /岗位保存或检索索引暂时失败/)
  database.revision = 2; database.description = '更新后的第二版正文'; database.salary = '新版薪资'
  await assert.rejects(() => service.joinOpportunity('owner-A', rag, 'job', 2), /按原已确认版本继续/)
  assert.equal(rag.calls.length, 1)
  rag.fail = false
  const result = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.equal(result.bookmark.importedRevision, 1)
  assert.equal(rag.calls[0]?.key, rag.calls[1]?.key)
  assert.equal(rag.calls[0]?.input.text, rag.calls[1]?.input.text)
  assert.ok(!rag.calls[1]?.input.text.includes('第二版正文'))
  const application = database.applications.get(result.bookmark.applicationId ?? ''); assert.ok(application)
  assert.equal(application.tracking.salary, '20–30k'); assert.ok(!application.tracking.jdText.includes('第二版正文'))
})

test('an in-flight lease returns pending without duplicating the RAG side effect; different owners are isolated', async () => {
  const database = new JoinDatabase(); const rag = new ControlledRag(database); const service = new OpportunityJoinService(database)
  let release: (() => void) | undefined
  rag.gate = new Promise<void>(resolve => { release = resolve })
  const first = service.joinOpportunity('owner-A', rag, 'job', 1)
  while (!rag.calls.length) await new Promise(resolve => setImmediate(resolve))
  const repeated = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.equal(repeated.bookmark.state, 'pending'); assert.equal(rag.calls.length, 1)
  assert.ok(release); release(); await first
  await service.joinOpportunity('owner-B', rag, 'job', 1)
  assert.equal(database.applications.size, 2); assert.notEqual(rag.calls[0]?.key, rag.calls[1]?.key)
})

test('deleted private JD clears only that owner receipt; retry uses current version and preserves stage', async () => {
  const database = new JoinDatabase(); const rag = new ControlledRag(database); const service = new OpportunityJoinService(database)
  const first = await service.joinOpportunity('owner-A', rag, 'job', 1)
  const applicationId = first.bookmark.applicationId; assert.ok(applicationId)
  const application = database.applications.get(applicationId); assert.ok(application); application.status = 'offer'
  application.tracking.jdDocumentId = 'manually-selected-other-file'
  const oldKey = rag.calls[0]?.key
  rag.inaccessible = true
  await assert.rejects(() => service.joinOpportunity('owner-A', rag, 'job', 1), /私有岗位已删除或不可访问/)
  const receipt = database.receipts.get('owner-A/job'); assert.ok(receipt)
  assert.equal(receipt.imported_revision, 0); assert.equal(receipt.document_id, null); assert.deepEqual(receipt.imported_snapshot, {})
  assert.equal(receipt.application_id, applicationId); assert.notEqual(receipt.operation_key, oldKey)
  database.revision = 2; database.description = '新确认正文'; rag.inaccessible = false
  const imported = await service.joinOpportunity('owner-A', rag, 'job', 2)
  assert.equal(imported.bookmark.importedRevision, 2); assert.equal(imported.bookmark.applicationId, applicationId)
  assert.equal(database.applications.size, 1); assert.equal(application.status, 'offer')
  assert.equal(application.tracking.jdDocumentId, 'manually-selected-other-file'); assert.equal(application.revision, 1)
})

test('external source deletion read clears its old automatic tracking reference before rejoin uses a replacement origin', async () => {
  const database = new JoinDatabase(), rag = new ControlledRag(database), service = new OpportunityJoinService(database), catalog = new OpportunityStore(database)
  const first = await service.joinOpportunity('owner-A', rag, 'job', 1)
  const application = database.applications.get(first.bookmark.applicationId ?? ''); assert.ok(application)
  application.status = 'interview'; application.tracking.progress = 'second_interview'; application.notes = '保留人工备注'
  rag.inaccessible = true
  const failed = await readOpportunityDetail('owner-A', rag, 'job', { detail: (owner, id) => catalog.detail(owner, id), invalidate: (owner, id) => service.invalidateSavedDocument(owner, id) })
  assert.equal(failed.bookmark?.state, 'failed'); assert.equal(application.tracking.jdDocumentId, null); assert.equal(application.revision, 2)
  assert.equal(application.status, 'interview'); assert.equal(application.tracking.progress, 'second_interview'); assert.equal(application.notes, '保留人工备注')
  rag.inaccessible = false; rag.documentId = 'replacement-private-job'; database.revision = 2
  const rejoined = await service.joinOpportunity('owner-A', rag, 'job', 2)
  assert.equal(rejoined.bookmark.applicationId, first.bookmark.applicationId); assert.equal(rejoined.bookmark.documentId, 'replacement-private-job')
  assert.equal(application.tracking.jdDocumentId || rejoined.bookmark.documentId, 'replacement-private-job')
  assert.equal(application.revision, 2); assert.equal(application.tracking.progress, 'second_interview'); assert.equal(application.notes, '保留人工备注')
})

test('unready index is a safe persisted failure, never a ready bookmark/application', async () => {
  const database = new JoinDatabase(); const rag = new ControlledRag(database); rag.status = 'failed'
  await assert.rejects(() => new OpportunityJoinService(database).joinOpportunity('owner-A', rag, 'job', 1), /岗位保存或检索索引暂时失败/)
  const receipt = database.receipts.get('owner-A/job'); assert.ok(receipt)
  assert.equal(receipt.state, 'failed'); assert.equal(receipt.imported_revision, 1); assert.ok(receipt.operation_key)
  assert.equal(database.applications.size, 0); assert.ok(!receipt.last_error?.includes('secret'))
})

test('private labels fit 120; full source/title remain in body and oversized imports are rejected without truncation', async () => {
  const database = new JoinDatabase(); const job = await new OpportunityStore(database).detail('owner-A', 'job')
  job.title = '开发'.repeat(100); job.company = '公司'.repeat(100)
  const snapshot = importSnapshot(job)
  assert.equal(snapshot.title.length, 120); assert.equal(snapshot.company?.length, 120)
  assert.ok(snapshot.text.includes(job.title)); assert.ok(snapshot.text.includes(job.company)); assert.ok(snapshot.text.includes('不代表单条岗位详情'))
  assert.throws(() => importSnapshot({ ...job, description: '大'.repeat(20000) }), /超过 20,000/)
})

test('matching uses the catalog JD body without changing the saved source snapshot', async () => {
  const job = await new OpportunityStore(new JoinDatabase()).detail('owner-A', 'job')
  const description = '设计测试用例；分析接口日志。'
  const requirements = '熟悉 TypeScript\n具备三年测试经验'
  const resume = '维护目录编号与版本记录\n使用 TypeScript 设计测试用例'
  const expected = evidenceRows(description + '\n' + requirements, resume, [])
  assert.deepEqual(expected.map(row => row.requirement), ['设计测试用例', '分析接口日志', '熟悉 TypeScript', '具备三年测试经验'])
  for (const sourceLinkKind of ['board', 'detail'] as const) {
    const { text } = importSnapshot({ ...job, sourceLinkKind, description, requirements, company: '示例；企业', experience: '3 年', postedAt: '2026-12-01T12:00:00Z' })
    assert.ok(text.includes('目录编号：') && text.includes(job.sourceUrl))
    assert.deepEqual(evidenceRows(text, resume, []), expected)
    assert.deepEqual(evidenceRows(text.replaceAll('\n', '\r\n'), resume, []), expected)
  }
  assert.deepEqual(evidenceRows(importSnapshot({ ...job, description: '', requirements: '' }).text, resume, []), [])
})

test('a pasted JD keeps real requirements before headings and words that resemble source labels', () => {
  const text = [
    '公司名称：示例公司', '岗位名称: 测试工程师', '地点 ： 北京', '招聘类型：社招', '薪资：面议',
    '掌握 Java', '岗位描述', '来源分析与数据治理。负责目录编号生成器开发；原站系统迁移',
    '任职要求：', '学历：本科', '经验：三年', '来源：https://example.org',
  ].join('\n')
  assert.deepEqual(evidenceRows(text, '', []).map(row => row.requirement),
    ['掌握 Java', '来源分析与数据治理', '负责目录编号生成器开发', '原站系统迁移', '学历：本科', '经验：三年'])
})

test('explicit application recovery reuses frozen r1 JD, creates once under concurrent requests, and preserves existing stage/notes', async () => {
  const database = new JoinDatabase(), rag = new ControlledRag(database), service = new OpportunityJoinService(database)
  const joined = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.ok(joined.bookmark.applicationId)
  database.applications.delete(joined.bookmark.applicationId)
  const receipt = database.receipts.get('owner-A/job'); assert.ok(receipt); receipt.application_id = null
  database.revision = 2; database.description = '公网上的第二版正文'
  const normalJoin = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.equal(normalJoin.bookmark.applicationId, null, 'ordinary join must respect a user-deleted application')
  const [first, second] = await Promise.all([
    service.recordOpportunityApplication('owner-A', rag, 'job', 1),
    service.recordOpportunityApplication('owner-A', rag, 'job', 1),
  ])
  assert.deepEqual([first.created, second.created].sort(), [false, true])
  assert.ok(first.bookmark.applicationId); assert.equal(first.bookmark.applicationId, second.bookmark.applicationId)
  assert.equal(first.bookmark.importedRevision, 1); assert.equal(first.bookmark.documentId, joined.bookmark.documentId)
  assert.equal(database.applications.size, 1); assert.equal(rag.calls.length, 1, 'recovery must never recreate or republish a JD')
  assert.ok(database.calls.some(sql => sql.includes('opportunity_bookmarks') && sql.includes('FOR UPDATE')))
  const application = database.applications.get(first.bookmark.applicationId); assert.ok(application)
  application.status = 'interview'; application.notes = '用户保留的面试备注'
  const again = await service.recordOpportunityApplication('owner-A', rag, 'job', 1)
  assert.equal(again.created, false); assert.equal(application.status, 'interview'); assert.equal(application.notes, '用户保留的面试备注')
})

test('application recovery binds the imported revision and cannot use another owner receipt', async () => {
  const database = new JoinDatabase(), rag = new ControlledRag(database), service = new OpportunityJoinService(database)
  await service.joinOpportunity('owner-A', rag, 'job', 1)
  database.revision = 2
  const beforeReads = rag.reads, beforeCalls = database.calls.length
  await assert.rejects(() => service.recordOpportunityApplication('owner-A', rag, 'job', 2), error => error instanceof AppError && error.status === 409)
  await assert.rejects(() => service.recordOpportunityApplication('owner-B', rag, 'job', 1), error => error instanceof AppError && error.status === 409)
  assert.equal(rag.reads, beforeReads); assert.equal(rag.calls.length, 1)
  assert.ok(!database.calls.slice(beforeCalls).some(sql => /^(?:INSERT|UPDATE)/.test(sql)))
})

test('application recovery rejects missing, failed, or unreadable private JD without creating anything', async () => {
  const database = new JoinDatabase(), rag = new ControlledRag(database), service = new OpportunityJoinService(database)
  const joined = await service.joinOpportunity('owner-A', rag, 'job', 1)
  assert.ok(joined.bookmark.applicationId); database.applications.delete(joined.bookmark.applicationId)
  const receipt = database.receipts.get('owner-A/job'); assert.ok(receipt); receipt.application_id = null
  rag.inaccessible = true
  await assert.rejects(() => service.recordOpportunityApplication('owner-A', rag, 'job', 1), error => error instanceof AppError && error.status === 409)
  rag.inaccessible = false; rag.documentStatus = 'failed'
  await assert.rejects(() => service.recordOpportunityApplication('owner-A', rag, 'job', 1), error => error instanceof AppError && error.status === 409)
  rag.documentStatus = 'ready'; receipt.state = 'failed'
  await assert.rejects(() => service.recordOpportunityApplication('owner-A', rag, 'job', 1), error => error instanceof AppError && error.status === 409)
  assert.equal(database.applications.size, 0); assert.equal(rag.calls.length, 1)
})
