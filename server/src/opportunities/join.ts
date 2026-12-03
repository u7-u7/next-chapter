import { randomUUID } from 'node:crypto'
import type pg from 'pg'
import type { OpportunityBookmark, OpportunityDetail, OpportunityJoinResult } from '../../../shared/opportunities.js'
import { AppError, notFound } from '../errors.js'
import type { RagDocument, RagJobInput } from '../rag/types.js'
import { emptyApplicationTracking, type ApplicationTracking } from '../../../shared/application-tracker.js'
import { chinaLocation } from './china.js'
import { bookmarkView, inTransaction, OpportunityStore, opportunityDatabase, type OpportunityDatabase, type Queryable } from './store.js'

export interface OpportunityRag {
  createJob(input: RagJobInput, idempotencyKey?: string): Promise<RagDocument>
  document(id: string, kind: 'job'): Promise<RagDocument>
  assertJobOwnership(id: string): Promise<void>
}
export async function withJobDocumentLock<T>(database: OpportunityDatabase, owner: string, documentId: string, work: (db: Queryable) => Promise<T>): Promise<T> {
  return inTransaction(database, async db => {
    await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [`job-document:${owner}:${documentId}`])
    return work(db)
  })
}
export async function clearJobDocumentReferences(db: Queryable, owner: string, documentId: string): Promise<void> {
  await db.query(`UPDATE job_assistant.applications SET tracking=jsonb_set(tracking,'{jdDocumentId}','null'::jsonb),revision=revision+1,updated_at=now()
    WHERE owner=$1 AND tracking->>'jdDocumentId'=$2`, [owner, documentId])
}
interface SnapshotMetadata { locations: string[]; recruitmentType: string; education: string; salary: string; jdText: string }
interface ImportedSnapshot extends RagJobInput { revision: number; sourceUrl: string; sourceLinkKind?: 'detail' | 'board'; metadata?: SnapshotMetadata }
interface ReceiptRow extends pg.QueryResultRow {
  owner: string; opportunity_id: string; state: OpportunityBookmark['state']; document_id: string | null; application_id: string | null
  imported_revision: number; imported_snapshot: ImportedSnapshot | Record<string, never>; operation_key: string; claim_token: string | null
  last_error: string | null; updated_at: string | Date; leased: boolean
}
interface JoinClaim { receipt: ReceiptRow; token: string | null; created: boolean }
const clipLabel = (text: string) => text.slice(0, 120).replace(/[\uD800-\uDBFF]$/, '')

export function importSnapshot(job: OpportunityDetail): ImportedSnapshot {
  const fields = [
    ['原始岗位名称', job.title], ['原始公司名称', job.company], ['来源', job.sourceName], ['来源编号', job.sourceId], ['目录编号', job.id],
    [job.sourceLinkKind === 'board' ? '官方岗位列表入口（不代表单条岗位详情）' : '原始岗位链接', job.sourceUrl],
    ['来源状态', ({ active: '来源仍列出', unknown: '待核实', missing: '本轮未发现', closed: '来源标记关闭' } as const)[job.availability]], ['公开目录版本', String(job.revision)], ['国家', job.country], ['地点', job.locations.join(' / ')], ['类别', job.category],
    ['招聘类型', ({ social: '社招', campus: '校招', internship: '实习', unknown: '未注明' } as const)[job.recruitmentType]], ['工作类型', job.employmentType], ['薪资', job.salary], ['经验', job.experience], ['学历', job.education],
    ['发布于', job.postedAt], ['来源更新于', job.sourceUpdatedAt], ['来源采集于', job.fetchedAt], ['来源快照于', job.snapshotAt],
  ]
  const text = `${fields.filter(([, value]) => value).map(([label, value]) => `${label}：${value}`).join('\n')}\n\n岗位描述\n${job.description}\n\n任职要求\n${job.requirements}`
  if (text.length >= 20000) throw new AppError(422, 'opportunity_too_long', '该岗位完整原文与来源信息超过 20,000 字符，无法直接加入；请在原站核对后手动保存岗位。')
  return { title: clipLabel(job.title), company: clipLabel(job.company), text, revision: job.revision, sourceUrl: job.sourceUrl, sourceLinkKind: job.sourceLinkKind,
    metadata: { locations: [...job.locations], recruitmentType: ({ social: '社招', campus: '校招', internship: '实习', unknown: '' } as const)[job.recruitmentType], education: job.education, salary: job.salary,
      jdText: [job.description, job.requirements ? '任职要求\n' + job.requirements : ''].filter(Boolean).join('\n\n') } }
}

const snapshotValue = (snapshot: Record<string, unknown>, field: string) => typeof snapshot[field] === 'string' ? snapshot[field] : ''
export function snapshotSourceLinkKind(value: Record<string, unknown>): 'detail' | 'board' {
  if (value.sourceLinkKind === 'detail' || value.sourceLinkKind === 'board') return value.sourceLinkKind
  return /^原始岗位链接：/m.test(snapshotValue(value, 'text')) ? 'detail' : 'board'
}
export function applicationTrackingFromSnapshot(value: Record<string, unknown>): Partial<ApplicationTracking> {
  const text = snapshotValue(value, 'text')
  // Read only the metadata header written by importSnapshot, never infer deadlines/times from free-form JD prose.
  const header = text.split('\n\n岗位描述\n', 1)[0] ?? ''
  const field = (label: string) => header.split('\n').find(line => line.startsWith(label + '：'))?.slice(label.length + 1) ?? ''
  const metadata = value.metadata && typeof value.metadata === 'object' && !Array.isArray(value.metadata) ? value.metadata as Record<string, unknown> : {}
  const recordedLocations = Array.isArray(metadata.locations) && metadata.locations.every(item => typeof item === 'string') ? metadata.locations : field('地点').split(' / ').filter(Boolean)
  const normalizedCities = chinaLocation(field('国家'), recordedLocations).cities
  const locations = normalizedCities.length ? normalizedCities : recordedLocations.filter(location => location.length <= 120 && !['全国', '不限', '远程'].includes(location))
  const recorded = (name: string, label: string) => typeof metadata[name] === 'string' ? snapshotValue(metadata, name) : field(label)
  const recruitmentType = recorded('recruitmentType', '招聘类型')
  const bodyStart = text.indexOf('\n\n岗位描述\n')
  const jdText = typeof metadata.jdText === 'string' ? metadata.jdText : bodyStart < 0 ? text : text.slice(bodyStart + '\n\n岗位描述\n'.length)
  return { locations, recruitmentType: recruitmentType === '未注明' ? '' : recruitmentType, education: recorded('education', '学历'),
    salary: recorded('salary', '薪资'), announcementUrl: snapshotValue(value, 'sourceUrl'), jdText }
}

function hasSnapshot(value: ReceiptRow['imported_snapshot']): value is ImportedSnapshot {
  return typeof value.text === 'string' && typeof value.title === 'string' && typeof value.revision === 'number'
}
function lostClaim() { return new AppError(409, 'join_lease_lost', '该加入操作正在另一请求中处理，请刷新后核对。') }
function dependencyError() { return new AppError(502, 'opportunity_import_failed', '岗位保存或检索索引暂时失败；原岗位和已有投递进度已保留，可以重试。') }
function missingPrivateDocument(error: unknown) {
  return error instanceof Error && 'status' in error && (error.status === 404 || error.status === 403)
}
function applicationRecoveryUnavailable() { return new AppError(409, 'saved_document_unavailable', '现有私有岗位尚未就绪或已不可访问，不能重新记录投递；请先核对个人岗位。') }
function recoverySnapshot(receipt: ReceiptRow | undefined, expectedRevision: number): ImportedSnapshot {
  if (!receipt || receipt.state !== 'ready' || !receipt.document_id || !hasSnapshot(receipt.imported_snapshot)) throw applicationRecoveryUnavailable()
  if (receipt.imported_revision !== expectedRevision || receipt.imported_snapshot.revision !== expectedRevision) {
    throw new AppError(409, 'opportunity_revision_changed', '个人岗位版本已变化，请刷新后按已保存版本重新确认。')
  }
  return receipt.imported_snapshot
}

async function ensureApplication(db: Queryable, owner: string, snapshot: ImportedSnapshot, applicationId: string | null, documentId: string): Promise<{ id: string; created: boolean }> {
  if (applicationId) {
    const application = await db.query('SELECT id FROM job_assistant.applications WHERE owner=$1 AND id=$2 FOR SHARE', [owner, applicationId])
    if (application.rows[0]) return { id: applicationId, created: false }
  }
  const id = randomUUID()
  const tracking = { ...emptyApplicationTracking('saved'), ...applicationTrackingFromSnapshot({ ...snapshot }), jdDocumentId: documentId }
  await db.query(`INSERT INTO job_assistant.applications(id,owner,company,role,status,notes,tracking) VALUES($1,$2,$3,$4,'saved',$5,$6::jsonb)`, [id, owner, snapshot.company ?? '', snapshot.title, `岗位来源：${snapshot.sourceUrl}`, JSON.stringify(tracking)])
  return { id, created: true }
}

export class OpportunityJoinService {
  private readonly catalog: OpportunityStore
  constructor(private readonly database: OpportunityDatabase) { this.catalog = new OpportunityStore(database) }

  async joinOpportunity(owner: string, rag: OpportunityRag, id: string, expectedRevision: number): Promise<OpportunityJoinResult> {
    const job = await this.catalog.detail(owner, id)
    const claim = await this.claim(owner, job, expectedRevision)
    if (claim.receipt.state === 'ready') return this.verifyReady(owner, rag, claim.receipt)
    if (!claim.token) return { bookmark: bookmarkView(claim.receipt), created: false }
    try {
      const snapshot = claim.receipt.imported_snapshot
      if (!hasSnapshot(snapshot)) throw new AppError(409, 'import_snapshot_missing', '加入操作缺少已确认的岗位快照，请刷新后重新确认。')
      const document = await rag.createJob({ title: snapshot.title, company: snapshot.company, text: snapshot.text }, claim.receipt.operation_key)
      if (document.status !== 'ready') throw dependencyError()
      const readable = await rag.document(document.id, 'job')
      if (readable.status !== 'ready') throw dependencyError()
      const receipt = await this.complete(owner, id, claim.token, snapshot, document.id, rag)
      return { bookmark: bookmarkView(receipt), created: claim.created }
    } catch (error) {
      await this.fail(owner, id, claim.token)
      if (error instanceof AppError) throw error
      throw dependencyError()
    }
  }

  async recordOpportunityApplication(owner: string, rag: OpportunityRag, id: string, expectedRevision: number): Promise<OpportunityJoinResult> {
    const initial = await this.database.query<ReceiptRow>('SELECT *,FALSE AS leased FROM job_assistant.opportunity_bookmarks WHERE owner=$1 AND opportunity_id=$2', [owner, id])
    const receipt = initial.rows[0]
    recoverySnapshot(receipt, expectedRevision)
    if (!receipt?.document_id) throw applicationRecoveryUnavailable()
    const documentId = receipt.document_id
    let document: RagDocument
    try { document = await rag.document(documentId, 'job') }
    catch (error) { if (missingPrivateDocument(error)) throw applicationRecoveryUnavailable(); throw dependencyError() }
    if (document.status !== 'ready') throw applicationRecoveryUnavailable()
    return withJobDocumentLock(this.database, owner, documentId, async db => {
      await rag.assertJobOwnership(documentId)
      // Recheck after the network read: deletion/reimport can replace this private snapshot meanwhile.
      const current = await db.query<ReceiptRow>('SELECT *,FALSE AS leased FROM job_assistant.opportunity_bookmarks WHERE owner=$1 AND opportunity_id=$2 FOR UPDATE', [owner, id])
      const locked = current.rows[0]
      const snapshot = recoverySnapshot(locked, expectedRevision)
      if (!locked || locked.document_id !== documentId) throw applicationRecoveryUnavailable()
      const application = await ensureApplication(db, owner, snapshot, locked.application_id, documentId)
      if (!application.created) return { bookmark: bookmarkView(locked), created: false }
      const updated = await db.query<ReceiptRow>(`UPDATE job_assistant.opportunity_bookmarks SET application_id=$3,updated_at=now() WHERE owner=$1 AND opportunity_id=$2 RETURNING *,FALSE AS leased`, [owner, id, application.id])
      if (!updated.rows[0]) throw applicationRecoveryUnavailable()
      return { bookmark: bookmarkView(updated.rows[0]), created: true }
    })
  }

  private async claim(owner: string, job: OpportunityDetail, expectedRevision: number): Promise<JoinClaim> {
    return inTransaction(this.database, async db => {
      // Serializes this user's receipt only; the RAG request never holds a database lock.
      await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [`opportunity:${owner}:${job.id}`])
      const current = await db.query<{ revision: number; china_eligible: boolean }>('SELECT revision,china_eligible FROM job_assistant.opportunities WHERE id=$1 FOR SHARE', [job.id])
      if (!current.rows[0]?.china_eligible) throw notFound()
      const found = await db.query<ReceiptRow>(`SELECT *,lease_until>now() AS leased FROM job_assistant.opportunity_bookmarks WHERE owner=$1 AND opportunity_id=$2 FOR UPDATE`, [owner, job.id])
      const receipt = found.rows[0]
      if (receipt?.state === 'ready') {
        if (![receipt.imported_revision, current.rows[0].revision].includes(expectedRevision)) throw this.revisionError()
        return { receipt, token: null, created: false }
      }
      if (job.availability === 'closed' && !receipt?.imported_revision) throw new AppError(409, 'opportunity_closed', '来源已标记此岗位关闭，不能新建加入操作；已有个人记录会保留。')
      const confirmedRevision = receipt && receipt.imported_revision > 0 ? receipt.imported_revision : current.rows[0].revision
      if (expectedRevision !== confirmedRevision || (!receipt?.imported_revision && job.revision !== current.rows[0].revision)) throw this.revisionError()
      if (receipt?.leased) return { receipt, token: null, created: false }
      const snapshot = receipt && receipt.imported_revision > 0 ? receipt.imported_snapshot : importSnapshot(job)
      if (!hasSnapshot(snapshot)) throw this.revisionError()
      const token = randomUUID(); const operationKey = receipt?.operation_key ?? randomUUID()
      const result = await db.query<ReceiptRow>(`INSERT INTO job_assistant.opportunity_bookmarks(owner,opportunity_id,state,imported_revision,imported_snapshot,operation_key,claim_token,lease_until)
        VALUES($1,$2,'pending',$3,$4::jsonb,$5,$6,now()+interval '5 minutes')
        ON CONFLICT(owner,opportunity_id) DO UPDATE SET state='pending',imported_revision=EXCLUDED.imported_revision,imported_snapshot=EXCLUDED.imported_snapshot,claim_token=EXCLUDED.claim_token,lease_until=EXCLUDED.lease_until,last_error=NULL,updated_at=now() RETURNING *,TRUE AS leased`,
      [owner, job.id, snapshot.revision, JSON.stringify(snapshot), operationKey, token])
      const saved = result.rows[0]
      if (!saved) throw lostClaim()
      return { receipt: saved, token, created: !receipt }
    })
  }

  private revisionError() { return new AppError(409, 'opportunity_revision_changed', '岗位内容已变化，请刷新后确认；未完成的加入操作须按原已确认版本继续。') }

  private async verifyReady(owner: string, rag: OpportunityRag, receipt: ReceiptRow): Promise<OpportunityJoinResult> {
    if (!receipt.document_id) throw dependencyError()
    let document: RagDocument
    try {
      document = await rag.document(receipt.document_id, 'job')
    } catch (error) {
      if (!missingPrivateDocument(error)) throw dependencyError()
      return this.unavailableReady(owner, receipt.document_id)
    }
    if (document.status !== 'ready') return this.unavailableReady(owner, receipt.document_id)
    const current = await this.database.query<ReceiptRow>(`SELECT *,FALSE AS leased FROM job_assistant.opportunity_bookmarks WHERE owner=$1 AND opportunity_id=$2 AND state='ready' AND document_id=$3`, [owner, receipt.opportunity_id, receipt.document_id])
    if (!current.rows[0]) throw lostClaim()
    return { bookmark: bookmarkView(current.rows[0]), created: false }
  }

  private async unavailableReady(owner: string, documentId: string): Promise<never> {
    await this.invalidateSavedDocument(owner, documentId)
    throw new AppError(409, 'saved_document_unavailable', '之前保存的私有岗位已删除或不可访问，请刷新并确认最新岗位后重新加入；原投递进度已保留。')
  }

  private async complete(owner: string, id: string, token: string, snapshot: ImportedSnapshot, documentId: string, rag: OpportunityRag): Promise<ReceiptRow> {
    return withJobDocumentLock(this.database, owner, documentId, async db => {
      await rag.assertJobOwnership(documentId)
      const found = await db.query<ReceiptRow>(`SELECT *,lease_until>now() AS leased FROM job_assistant.opportunity_bookmarks WHERE owner=$1 AND opportunity_id=$2 AND claim_token=$3 AND state='pending' FOR UPDATE`, [owner, id, token])
      const receipt = found.rows[0]
      if (!receipt) throw lostClaim()
      const application = await ensureApplication(db, owner, snapshot, receipt.application_id, documentId)
      const updated = await db.query<ReceiptRow>(`UPDATE job_assistant.opportunity_bookmarks SET state='ready',document_id=$4,application_id=$5,claim_token=NULL,lease_until=NULL,last_error=NULL,updated_at=now() WHERE owner=$1 AND opportunity_id=$2 AND claim_token=$3 AND state='pending' RETURNING *,FALSE AS leased`, [owner, id, token, documentId, application.id])
      if (!updated.rows[0]) throw lostClaim()
      return updated.rows[0]
    })
  }

  private async fail(owner: string, id: string, token: string): Promise<void> {
    await this.database.query(`UPDATE job_assistant.opportunity_bookmarks SET state='failed',last_error=$4,claim_token=NULL,lease_until=NULL,updated_at=now() WHERE owner=$1 AND opportunity_id=$2 AND claim_token=$3 AND state='pending'`, [owner, id, token, dependencyError().message])
  }

  async invalidateSavedDocument(owner: string, documentId: string): Promise<void> {
    await invalidateDocument(this.database, owner, documentId)
  }
}

export async function invalidateSavedDocumentWithClient(db: Queryable, owner: string, documentId: string): Promise<void> {
  await db.query(`UPDATE job_assistant.opportunity_bookmarks SET state='failed',document_id=NULL,imported_revision=0,imported_snapshot='{}'::jsonb,operation_key=$3,claim_token=NULL,lease_until=NULL,last_error=$4,updated_at=now() WHERE owner=$1 AND document_id=$2`,
    [owner, documentId, randomUUID(), '之前保存的私有岗位已删除或不可访问；可确认最新岗位后重新加入，原投递进度已保留。'])
  await clearJobDocumentReferences(db, owner, documentId)
}
async function invalidateDocument(database: OpportunityDatabase, owner: string, documentId: string) {
  await withJobDocumentLock(database, owner, documentId, db => invalidateSavedDocumentWithClient(db, owner, documentId))
}
export async function joinOpportunity(owner: string, rag: OpportunityRag, id: string, expectedRevision: number): Promise<OpportunityJoinResult> {
  return new OpportunityJoinService(await opportunityDatabase()).joinOpportunity(owner, rag, id, expectedRevision)
}
export async function recordOpportunityApplication(owner: string, rag: OpportunityRag, id: string, expectedRevision: number): Promise<OpportunityJoinResult> {
  return new OpportunityJoinService(await opportunityDatabase()).recordOpportunityApplication(owner, rag, id, expectedRevision)
}
export async function invalidateSavedDocument(owner: string, documentId: string): Promise<void> {
  await invalidateDocument(await opportunityDatabase(), owner, documentId)
}
