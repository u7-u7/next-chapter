import { createHash, randomUUID } from 'node:crypto'
import { z } from 'zod'
import type { ApplicationSubmission, ApplicationTracking, SubmissionChoice, SubmissionSource } from '../../shared/application-tracker.js'
import { defaultResumeTemplateId, getResumeTemplate } from '../../shared/resume-templates.js'
import { AppError, notFound } from './errors.js'
import type { Queryable } from './opportunities/store.js'
import type { RagClient } from './rag/client.js'

const sourceId = { id: z.uuid(), revision: z.number().int().positive() }
export const submissionSchema = z.object({
  source: z.discriminatedUnion('kind', [
    z.object({ kind: z.literal('external') }).strict(),
    z.object({ kind: z.literal('resume'), id: z.uuid(), versionId: z.uuid() }).strict(),
    z.object({ kind: z.literal('approved'), ...sourceId }).strict(),
    z.object({ kind: z.literal('draft'), ...sourceId }).strict(),
  ]),
  jobVersionId: z.uuid().optional(),
  jobSha256: z.string().regex(/^[a-f0-9]{64}$/).optional(),
  contentSha256: z.string().regex(/^[a-f0-9]{64}$/).optional(),
  pdf: z.string().max(1398104).base64().optional(),
}).strict()

export type SubmissionReader = Pick<RagClient, 'readText'>
const changed = () => new AppError(409, 'submission_changed', '所选材料已有变化，请重新核对投递版本。')
function fileCopy(pdf: string | undefined) {
  if (pdf === undefined) return {}
  const data = Buffer.from(pdf, 'base64')
  if (data.length > 1024 * 1024 || data.subarray(0, 5).toString() !== '%PDF-') {
    throw new AppError(422, 'invalid_submission_pdf', '请使用 1 MiB 以内的 PDF 原文件。')
  }
  return { pdf, pdfSha256: createHash('sha256').update(data).digest('hex') }
}

async function freezeResume(db: Queryable, owner: string, source: SubmissionSource, rag?: SubmissionReader) {
  if (source.kind === 'external') return { title: '', content: '', resumeId: null, templateId: null, layout: null }
  if (source.kind === 'resume') {
    const original = await rag?.readText(source.id, 'resume')
    if (!original || original.versionId !== source.versionId) throw changed()
    return { title: original.document.title, content: original.text, resumeId: source.id, templateId: null, layout: null }
  }
  const sql = source.kind === 'approved'
    ? 'SELECT title,content,resume_id,version AS revision,NULL AS template_id FROM job_assistant.approved WHERE owner=$1 AND id=$2'
    : 'SELECT title,content,resume_id,revision,template_id FROM job_assistant.template_drafts WHERE owner=$1 AND id=$2'
  const row = (await db.query<{ title: string; content: string; resume_id: string | null; revision: number; template_id: string | null }>(sql, [owner, source.id])).rows[0]
  if (!row) throw notFound()
  const template = getResumeTemplate(row.template_id ?? defaultResumeTemplateId)
  if (row.revision !== source.revision || !template) throw changed()
  if (!row.content.trim()) throw new AppError(422, 'empty_submission', '所选稿件没有内容，请选择其他版本。')
  return { title: row.title, content: row.content, resumeId: row.resume_id, templateId: template.id, layout: template.layout }
}

/** Only this explicit command can create or erase a snapshot. Normal tracking patches never contain copies. */
export async function changeSubmission(db: Queryable, owner: string, tracking: ApplicationTracking,
  input: { company: string; role: string; submission?: SubmissionChoice | null }, rag?: SubmissionReader) {
  const { submission } = input
  if (submission === undefined) {
    if (tracking.submission && tracking.appliedAt !== tracking.submission.appliedAt) {
      throw new AppError(422, 'frozen_submission', '投递时间已随快照保存。需要更正时请先删除旧快照。')
    }
    return
  }
  if (submission === null) { delete tracking.submission; return }
  if (tracking.submission) throw new AppError(409, 'submission_exists', '已记录投出版本。需要更正时请先单独删除旧快照。')
  if (!tracking.appliedAt || tracking.progress === 'saved') throw new AppError(422, 'missing_applied_time', '请填写投递时间并更新投递进度。')
  const jobId = tracking.jdDocumentId
  const job = jobId ? await rag?.readText(jobId, 'job') : null
  if (jobId && (!job || !submission.jobVersionId || job.versionId !== submission.jobVersionId)) throw changed()
  const resume = await freezeResume(db, owner, submission.source, rag)
  // A re-extraction can change the displayed text without changing the underlying file version.
  const digest = (text: string) => createHash('sha256').update(text).digest('hex')
  if (submission.jobSha256 && submission.jobSha256 !== digest(job?.text ?? tracking.jdText)) throw changed()
  if (submission.contentSha256 && submission.contentSha256 !== digest(resume.content)) throw changed()
  const frozen: ApplicationSubmission = {
    id: randomUUID(), recordedAt: new Date().toISOString(), appliedAt: tracking.appliedAt,
    company: input.company, role: input.role, jobId, jobVersionId: job?.versionId ?? null,
    jobText: job?.text ?? tracking.jdText, jdText: tracking.jdText,
    applyUrl: tracking.applyUrl, announcementUrl: tracking.announcementUrl, deadlineOn: tracking.deadlineOn,
    source: submission.source, ...fileCopy(submission.pdf), ...resume,
  }
  tracking.submission = frozen
}
