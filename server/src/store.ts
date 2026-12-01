import { randomUUID } from 'node:crypto'
import type { Application, ApprovedVersion, ChatMessage, Session } from '../../shared/contracts.js'
import { pool, transaction } from './db.js'
import { conflict, notFound, AppError } from './errors.js'

export interface SessionRow { id: string; kind: 'chat' | 'interview'; title: string; document_ids: string[]; messages: ChatMessage[]; updated_at: Date }
export const sessionView = (row: SessionRow): Session => ({ id: row.id, kind: row.kind, title: row.title, documentIds: row.document_ids, messages: row.messages, updatedAt: row.updated_at.toISOString() })
export async function listSessions(owner: string, kind?: string) {
  const result = await pool.query<SessionRow>('SELECT * FROM job_assistant.sessions WHERE owner=$1 AND ($2::text IS NULL OR kind=$2) ORDER BY updated_at DESC LIMIT 100', [owner, kind || null])
  return result.rows.map(sessionView)
}
export async function getSession(owner: string, id: string) {
  const row = (await pool.query<SessionRow>('SELECT * FROM job_assistant.sessions WHERE owner=$1 AND id=$2', [owner, id])).rows[0]
  if (!row) throw notFound()
  return sessionView(row)
}
export async function activityCounts(owner: string) {
  const row = (await pool.query<{ applications: number; interviews: number }>(`SELECT
    (SELECT COUNT(*)::integer FROM job_assistant.applications WHERE owner=$1) AS applications,
    (SELECT COUNT(*)::integer FROM job_assistant.sessions WHERE owner=$1 AND kind='interview') AS interviews`, [owner])).rows[0]!
  return { applicationCount: row.applications, interviewCount: row.interviews }
}
interface ApplicationRow { id: string; company: string; role: string; status: Application['status']; notes: string; next_at: Date | null; revision: number; created_at: Date; updated_at: Date }
const applicationView = (row: ApplicationRow): Application => ({ id: row.id, company: row.company, role: row.role, status: row.status, notes: row.notes, nextAt: row.next_at?.toISOString() ?? null, revision: row.revision, createdAt: row.created_at.toISOString(), updatedAt: row.updated_at.toISOString() })
export async function listApplications(owner: string) {
  return (await pool.query<ApplicationRow>('SELECT * FROM job_assistant.applications WHERE owner=$1 ORDER BY updated_at DESC LIMIT 1000', [owner])).rows.map(applicationView)
}
export async function saveApplication(owner: string, input: Pick<Application, 'company' | 'role' | 'status' | 'notes' | 'nextAt'>, id?: string, expectedRevision?: number) {
  const values: unknown[] = [owner, id || randomUUID(), input.company, input.role, input.status, input.notes, input.nextAt]
  const query = id
    ? `UPDATE job_assistant.applications SET company=$3,role=$4,status=$5,notes=$6,next_at=$7,revision=revision+1,updated_at=now() WHERE owner=$1 AND id=$2 AND revision=$8 RETURNING *`
    : `INSERT INTO job_assistant.applications(owner,id,company,role,status,notes,next_at) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING *`
  if (id) values.push(expectedRevision)
  const row = (await pool.query<ApplicationRow>(query, values)).rows[0]
  if (!row) throw conflict()
  return applicationView(row)
}
export async function deleteApplication(owner: string, id: string) {
  const result = await pool.query('DELETE FROM job_assistant.applications WHERE owner=$1 AND id=$2', [owner, id])
  if (!result.rowCount) throw notFound()
}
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
export async function approve(owner: string, input: { resumeId: string; taskId: string; title: string; content: string }) {
  return transaction(async db => {
    const task = (await db.query<{ kind: string; status: string; input: { documentIds?: string[] } }>('SELECT kind,status,input FROM job_assistant.tasks WHERE owner=$1 AND id=$2 FOR UPDATE', [owner, input.taskId])).rows[0]
    if (!task) throw notFound()
    if (task.kind !== 'rewrite' || task.status !== 'succeeded' || !task.input.documentIds?.includes(input.resumeId)) throw new AppError(409, 'not_approvable', '请从这份简历已完成的改写建议中确认保存。')
    await db.query('SELECT pg_advisory_xact_lock(hashtextextended($1,0))', [`${owner}:${input.resumeId}`])
    const version = (await db.query<{ version: number }>('SELECT COALESCE(MAX(version),0)+1 AS version FROM job_assistant.approved WHERE owner=$1 AND resume_id=$2', [owner, input.resumeId])).rows[0]!.version
    const row = (await db.query<ApprovedRow>('INSERT INTO job_assistant.approved(id,owner,resume_id,task_id,title,content,version) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING *', [randomUUID(), owner, input.resumeId, input.taskId, input.title, input.content, version])).rows[0]!
    return approvedView(row)
  })
}
