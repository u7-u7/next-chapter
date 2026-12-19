import { randomUUID } from 'node:crypto'
import { z } from 'zod'
import type { Application, ApprovedVersion, ChatMessage, Session } from '../../shared/contracts.js'
import { applicationProgressOrder, applicationStatusFor, emptyApplicationTracking, examPolicyLabels, type ApplicationOrigin, type ApplicationTracking } from '../../shared/application-tracker.js'
import { changeSubmission, submissionSchema, type SubmissionReader } from './submissions.js'
import { pool, transaction } from './db.js'
import { canReviewInterview } from './workspace-history.js'
import { conflict, notFound, AppError } from './errors.js'
import { applicationTrackingFromSnapshot, snapshotSourceLinkKind, withJobDocumentLock } from './opportunities/join.js'
import type { Queryable, OpportunityDatabase } from './opportunities/store.js'

export interface SessionRow { id: string; kind: 'chat' | 'interview'; title: string; document_ids: string[]; messages: ChatMessage[]; updated_at: Date }
export const sessionView = (row: SessionRow): Session => ({ id: row.id, kind: row.kind, title: row.title, documentIds: row.document_ids, messages: row.messages, updatedAt: row.updated_at.toISOString() })
export async function listSessions(owner: string, kind?: string, limit = 100) {
  const result = await pool.query<SessionRow>('SELECT id,kind,title,document_ids,messages,updated_at FROM job_assistant.sessions WHERE owner=$1 AND ($2::text IS NULL OR kind=$2) ORDER BY updated_at DESC,id DESC LIMIT $3', [owner, kind || null,limit])
  return result.rows.map(sessionView)
}
export async function getSession(owner: string, id: string) {
  const row = (await pool.query<SessionRow & { active_task_id: string | null; session_tokens: number; legacy_session: boolean }>(`SELECT s.id,s.kind,s.title,s.document_ids,s.messages,s.updated_at,
    (SELECT t.id FROM job_assistant.tasks t WHERE t.owner=s.owner AND t.session_id=s.id AND t.status IN ('queued','running') ORDER BY t.created_at DESC LIMIT 1) AS active_task_id,
    (SELECT COALESCE(SUM((t.usage->>'total')::bigint),0)::float8 FROM job_assistant.tasks t WHERE t.owner=s.owner AND t.session_id=s.id) AS session_tokens,
    (jsonb_array_length(s.pi_messages)>0 AND coalesce(s.pi_messages->0->>'plainTurn','')<>'1') AS legacy_session
    FROM job_assistant.sessions s WHERE s.owner=$1 AND s.id=$2`, [owner, id])).rows[0]
  if (!row) throw notFound()
  return { ...sessionView(row), activeTaskId: row.active_task_id, sessionTokens: row.session_tokens, legacySession: row.legacy_session, canReview: row.kind === 'interview' && await canReviewInterview(pool, owner, id) }
}
export async function activityCounts(owner: string) {
  const row = (await pool.query<{ applications: number; interviews: number }>(`SELECT
    (SELECT COUNT(*)::integer FROM job_assistant.applications WHERE owner=$1) AS applications,
    (SELECT COUNT(*)::integer FROM job_assistant.sessions WHERE owner=$1 AND kind='interview') AS interviews`, [owner])).rows[0]!
  return { applicationCount: row.applications, interviewCount: row.interviews }
}
const isoTime = z.iso.datetime({ offset: true }).refine(value => Number.isFinite(Date.parse(value))).nullable()
const isoDay = z.iso.date().refine(value => { const date = new Date(value + 'T00:00:00Z'); return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value }).nullable()
const webLink = z.string().trim().max(2048).refine(value => {
  if (!value) return true
  if (/[\\\u0000-\u0020\u007f]/.test(value) || !/^https?:\/\//i.test(value)) return false
  try { const url = new URL(value); return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password }
  catch { return false }
})
export const applicationTrackingPatchSchema = z.object({
  progress: z.enum(applicationProgressOrder), recruitmentType: z.string().trim().max(120), locations: z.array(z.string().trim().min(1).max(120)).max(512),
  industry: z.string().trim().max(120), cohort: z.string().trim().max(120), education: z.string().trim().max(2000), salary: z.string().trim().max(1000),
  examPolicy: z.enum(Object.keys(examPolicyLabels) as Array<keyof typeof examPolicyLabels>), announcementUrl: webLink, applyUrl: webLink,
  opensOn: isoDay, deadlineOn: isoDay, deadlineNote: z.string().max(2000), jdText: z.string().max(20000), jdDocumentId: z.uuid().nullable(),
  withdrawalReason: z.string().trim().max(120), interviewReview: z.string().max(5000),
  appliedAt: isoTime, assessmentAt: isoTime, writtenAt: isoTime, firstInterviewAt: isoTime, secondInterviewAt: isoTime, hrInterviewAt: isoTime,
}).partial().strict()
export const applicationInputSchema = z.object({
  company: z.string().trim().min(1).max(120), role: z.string().trim().min(1).max(120), status: z.enum(['saved', 'applied', 'interview', 'offer', 'closed']),
  submission: submissionSchema.nullable().optional(),
  notes: z.string().max(5000).default(''), nextAt: isoTime.default(null), tracking: applicationTrackingPatchSchema.optional(),
}).strict()
export type ApplicationInput = z.infer<typeof applicationInputSchema> & { clientId?: string }
type ValidateJobDocument = (id: string) => Promise<void>
interface OriginRow { opportunity_id: string; document_id: string | null; imported_snapshot: Record<string, unknown>; source_url: string; source_link_kind: 'detail' | 'board' }
interface ApplicationRow { id: string; request_key: string | null; company: string; role: string; status: Application['status']; notes: string; next_at: Date | null; tracking: Partial<ApplicationTracking> | null; origin_record?: OriginRow | null; revision: number; created_at: Date; updated_at: Date }
// Trim heavy fields in PostgreSQL before transmitting a list. Preserve the legacy metadata fallback.
function selectApplication(mode: 'detail' | 'list' | 'summary') {
  const fields = mode === 'detail' ? 'a.*' : `a.id,a.request_key,a.company,a.role,a.status,a.notes,a.next_at,a.revision,a.created_at,a.updated_at,
    (a.tracking - 'submission' ${mode === 'summary' ? "- 'jdText' - 'interviewReview'" : ''})
      || jsonb_build_object('hasSubmission', a.tracking ? 'submission', 'hasReview', btrim(COALESCE(a.tracking->>'interviewReview','')) <> '') AS tracking`
  const snapshot = mode === 'summary' ? `CASE WHEN b.imported_snapshot ? 'metadata'
    THEN (b.imported_snapshot - 'text') #- '{metadata,jdText}' ELSE b.imported_snapshot END` : 'b.imported_snapshot'
  return `SELECT ${fields},origin.record AS origin_record FROM job_assistant.applications a LEFT JOIN LATERAL (
  SELECT jsonb_build_object('opportunity_id',b.opportunity_id,'document_id',b.document_id,'imported_snapshot',${snapshot},
    'source_url',o.source_url,'source_link_kind',o.source_link_kind) AS record
  FROM job_assistant.opportunity_bookmarks b JOIN job_assistant.opportunities o ON o.id=b.opportunity_id
  WHERE b.owner=a.owner AND b.application_id=a.id ORDER BY b.updated_at DESC,b.opportunity_id LIMIT 1
) origin ON TRUE`
}

function trackingObject(value: Partial<ApplicationTracking> | null | undefined): Partial<ApplicationTracking> {
  return value && typeof value === 'object' && !Array.isArray(value) ? Object.fromEntries(Object.entries(value).filter(([, field]) => field !== undefined)) as Partial<ApplicationTracking> : {}
}
function applicationTracking(row: ApplicationRow): ApplicationTracking {
  const snapshot = row.origin_record?.imported_snapshot ?? {}
  const tracking = { ...emptyApplicationTracking(row.status), ...applicationTrackingFromSnapshot(snapshot), ...trackingObject(row.tracking) }
  if (applicationStatusFor(tracking.progress) !== row.status) tracking.progress = emptyApplicationTracking(row.status).progress
  return tracking
}
function applicationOrigin(row: ApplicationRow): ApplicationOrigin | null {
  const origin = row.origin_record
  if (!origin) return null
  const snapshot = origin.imported_snapshot ?? {}
  const sourceUrl = typeof snapshot.sourceUrl === 'string' && snapshot.sourceUrl ? snapshot.sourceUrl : origin.source_url
  return { opportunityId: origin.opportunity_id, documentId: origin.document_id, sourceUrl,
    sourceLinkKind: typeof snapshot.sourceUrl === 'string' && snapshot.sourceUrl ? snapshotSourceLinkKind(snapshot) : origin.source_link_kind }
}
// CSV imports reconcile by the owner-scoped public ID. Keep the storage UUID private.
const applicationView = (row: ApplicationRow): Application => ({ id: row.request_key ?? row.id, company: row.company, role: row.role, status: row.status, notes: row.notes,
  nextAt: row.next_at?.toISOString() ?? null, tracking: applicationTracking(row), origin: applicationOrigin(row), revision: row.revision, createdAt: row.created_at.toISOString(), updatedAt: row.updated_at.toISOString() })

export class ApplicationStore {
  constructor(private readonly database: OpportunityDatabase) {}
  async list(owner: string, summary = false): Promise<Application[]> {
    const result = await this.database.query<ApplicationRow>(`${selectApplication(summary ? 'summary' : 'list')} WHERE a.owner=$1 ORDER BY a.updated_at DESC,a.id`, [owner])
    return result.rows.map(row => {
      const item = applicationView(row)
      if (summary) item.tracking.jdText = ''
      return item
    })
  }
  async get(owner: string, id: string, database: Queryable = this.database): Promise<Application> {
    const row = await this.row(owner, id, database)
    if (!row) throw notFound()
    return applicationView(row)
  }
  private async row(owner: string, id: string, database: Queryable = this.database): Promise<ApplicationRow | undefined> {
    return (await database.query<ApplicationRow>(`${selectApplication('detail')} WHERE a.owner=$1 AND (a.request_key=$2 OR (a.request_key IS NULL AND a.id=$2))`, [owner, id])).rows[0]
  }
  async save(owner: string, input: ApplicationInput, id?: string, expectedRevision?: number, validateJob?: ValidateJobDocument, rag?: SubmissionReader): Promise<Application> {
    if (id) return this.update(owner, input, id, expectedRevision, validateJob, rag)
    const newId = randomUUID(), publicId = input.clientId ?? newId
    if (input.clientId) {
      const existing = await this.row(owner, publicId)
      if (existing) return applicationView(existing)
    }
    const tracking = { ...emptyApplicationTracking(input.status), ...trackingObject(input.tracking) }
    const status = applicationStatusFor(tracking.progress)
    return this.withNewJob(owner, null, input.tracking, validateJob, async db => {
      await changeSubmission(db, owner, tracking, input, rag)
      const inserted = await db.query(`INSERT INTO job_assistant.applications(owner,id,company,role,status,notes,next_at,tracking,request_key)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9) ON CONFLICT(owner,request_key) WHERE request_key IS NOT NULL DO NOTHING RETURNING id`, [owner, newId, input.company, input.role, status, input.notes, input.nextAt, JSON.stringify(tracking), input.clientId ?? null])
      if (!inserted.rowCount) {
        const existing = await this.row(owner, publicId, db)
        if (existing) return applicationView(existing)
        throw conflict()
      }
      return this.get(owner, publicId, db)
    })
  }
  private async update(owner: string, input: ApplicationInput, id: string, expectedRevision?: number, validateJob?: ValidateJobDocument, rag?: SubmissionReader): Promise<Application> {
    const current = await this.row(owner, id)
    if (!current) throw notFound()
    if (current.revision !== expectedRevision) throw conflict()
    const prior = applicationTracking(current), tracking = { ...prior, ...trackingObject(input.tracking) }
    if (input.tracking?.progress === undefined && input.status !== current.status) tracking.progress = emptyApplicationTracking(input.status).progress
    const status = applicationStatusFor(tracking.progress)
    return this.withNewJob(owner, prior.jdDocumentId, input.tracking, validateJob, async db => {
      await changeSubmission(db, owner, tracking, input, rag)
      const updated = await db.query(`UPDATE job_assistant.applications SET company=$3,role=$4,status=$5,notes=$6,next_at=$7,tracking=$8::jsonb,
        revision=revision+1,updated_at=now() WHERE owner=$1 AND id=$2 AND revision=$9 RETURNING id`, [owner, current.id, input.company, input.role, status, input.notes, input.nextAt, JSON.stringify(tracking), expectedRevision])
      if (!updated.rowCount) throw conflict()
      return this.get(owner, id, db)
    })
  }
  private async withNewJob(owner: string, priorId: string | null, tracking: Partial<ApplicationTracking> | undefined, validateJob: ValidateJobDocument | undefined, write: (db: Queryable) => Promise<Application>): Promise<Application> {
    const nextId = tracking?.jdDocumentId
    if (!nextId || nextId === priorId) return write(this.database)
    if (!validateJob) throw new AppError(422, 'job_document_unverified', '请先核对目标岗位原件所属的个人空间。')
    return withJobDocumentLock(this.database, owner, nextId, async db => {
      await validateJob(nextId)
      return write(db)
    })
  }
  async delete(owner: string, id: string, expectedRevision: number): Promise<void> {
    const result = await this.database.query('DELETE FROM job_assistant.applications WHERE owner=$1 AND COALESCE(request_key,id)=$2 AND revision=$3', [owner, id, expectedRevision])
    if (!result.rowCount) {
      if (!await this.row(owner, id)) throw notFound()
      throw conflict()
    }
  }
}
const applications = new ApplicationStore(pool)
export const listApplications = (owner: string, summary = false) => applications.list(owner, summary)
export const getApplication = (owner: string, id: string) => applications.get(owner, id)
export const saveApplication = (owner: string, input: ApplicationInput, id?: string, expectedRevision?: number, validateJob?: ValidateJobDocument, rag?: SubmissionReader) => applications.save(owner, input, id, expectedRevision, validateJob, rag)
export const deleteApplication = (owner: string, id: string, expectedRevision: number) => applications.delete(owner, id, expectedRevision)
interface ApprovedRow { id: string; resume_id: string; task_id: string; title: string; content: string; version: number; created_at: Date }
const approvedView = (row: ApprovedRow): ApprovedVersion => ({ id: row.id, resumeId: row.resume_id, taskId: row.task_id, title: row.title, content: row.content, version: row.version, createdAt: row.created_at.toISOString() })
export async function listApproved(owner: string, resumeId: string) {
  return (await pool.query<ApprovedRow>('SELECT * FROM job_assistant.approved WHERE owner=$1 AND resume_id=$2 ORDER BY version DESC', [owner, resumeId])).rows.map(approvedView)
}
export async function getApproved(owner: string, id: string) {
  const row = (await pool.query<ApprovedRow>('SELECT * FROM job_assistant.approved WHERE owner=$1 AND id=$2', [owner, id])).rows[0]
  if (!row) throw notFound()
  return approvedView(row)
}
export async function approve(owner: string, input: { clientId?: string; resumeId: string; taskId: string; title: string; content: string }) {
  return transaction(async db => {
    const task = (await db.query<{ kind: string; status: string; approvable: boolean; input: { documentIds?: string[]; sourcePins?: {id:string;kind:string}[] } }>("SELECT kind,status,input,(error IS NULL AND btrim(output)<>'') AS approvable FROM job_assistant.tasks WHERE owner=$1 AND id=$2 FOR UPDATE", [owner, input.taskId])).rows[0]
    if (!task) throw notFound()
    if (task.kind !== 'rewrite' || task.status !== 'succeeded' || !task.approvable || !task.input.sourcePins?.some(pin => pin.kind === 'resume' && pin.id === input.resumeId)) throw new AppError(409, 'not_approvable', '请从这份简历已完成的改写建议中确认保存。')
    await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [`${owner}:${input.resumeId}`])
    if (input.clientId) {
      await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [`approve:${owner}:${input.clientId}`])
      const existing = (await db.query<ApprovedRow>('SELECT * FROM job_assistant.approved WHERE owner=$1 AND request_key=$2', [owner, input.clientId])).rows[0]
      if (existing) {
        if (existing.task_id !== input.taskId || existing.resume_id !== input.resumeId || existing.content !== input.content || existing.title !== input.title) throw conflict()
        return approvedView(existing)
      }
    }
    const version = (await db.query<{ version: number }>('SELECT COALESCE(MAX(version),0)+1 AS version FROM job_assistant.approved WHERE owner=$1 AND resume_id=$2', [owner, input.resumeId])).rows[0]!.version
    const row = (await db.query<ApprovedRow>('INSERT INTO job_assistant.approved(id,owner,resume_id,task_id,title,content,version,request_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING *', [randomUUID(), owner, input.resumeId, input.taskId, input.title, input.content, version, input.clientId ?? null])).rows[0]!
    return approvedView(row)
  })
}
