import { setTimeout as delay } from 'node:timers/promises'
import { AppError } from '../errors.js'
import { jobSourceUrl, jobText, objectValue, sourceDate, stringValue, titleRecruitmentType } from './normalize.js'
import { sourceHttp, sourceJson, type SourceHttp } from './source-http.js'
import { greenhouseBoards, greenhouseEndpoint, smartBoards, smartEndpoint, smartList, smartMaxPages, type GreenhouseBoard, type SmartBoard } from './source-policy.js'
import type { NormalizedOpportunity, OpportunitySnapshot, OpportunitySourceDefinition } from './types.js'

type Job = NormalizedOpportunity
type Row = Record<string, unknown>
const invalid = () => new AppError(502, 'job_source_board', '公开招聘列表或岗位详情不符合已登记的格式，保留原目录。')

function snapshot(jobs: Map<string, Job>, snapshotAt: string, expectedCount: number, receivedCount: number, stable = true): OpportunitySnapshot {
  const warnings = []
  if (!stable || expectedCount !== receivedCount) warnings.push('来源数量或分页内容发生变化，不视为完整快照。')
  if (jobs.size !== receivedCount) warnings.push(`${receivedCount - jobs.size} 条重复或无效记录已跳过。`)
  if (!jobs.size) warnings.push('没有可核验的岗位，不能据此撤下已有记录。')
  return { jobs: [...jobs.values()], snapshotAt, expectedCount, receivedCount, complete: !warnings.length, warnings }
}

function greenhouseJob(id: GreenhouseBoard, row: Row, now: string): Job | null {
  const board = greenhouseBoards[id], title = jobText(row.title), location = jobText(objectValue(row.location)?.name)
  const sourceUrl = jobSourceUrl(row.absolute_url)
  if (!sourceUrl || !title || !location || !Number.isSafeInteger(row.id) || Number(row.id) <= 0) return null
  const link = new URL(sourceUrl), externalId = String(row.id)
  if (link.host !== board.host || link.searchParams.get('gh_jid') !== externalId) return null
  const departments = Array.isArray(row.departments) ? row.departments.map(item => jobText(objectValue(item)?.name)).filter(Boolean) : []
  const metadata = Array.isArray(row.metadata) ? row.metadata.map(objectValue) : []
  const kind = stringValue(metadata.find(item => item?.name === 'Req Type')?.value)
  // The board escapes HTML once around already entity-encoded job content.
  const html = stringValue(row.content).replaceAll('&lt;', '<').replaceAll('&gt;', '>').replaceAll('&amp;', '&')
  return {
    externalId, title, company: board.company, locations: [location], country: /(?:^|,\s*)China$/i.test(location) ? 'CN' : '',
    category: departments[0] ?? '', employmentType: '', salary: '', experience: '', education: '',
    recruitmentType: /\bIntern\b/i.test(kind) ? 'internship' : /New Grad/i.test(kind) ? 'campus' : titleRecruitmentType(title),
    description: jobText(html), requirements: '', sourceUrl, sourceLinkKind: 'detail', availability: 'active',
    postedAt: sourceDate(row.first_published), sourceUpdatedAt: sourceDate(row.updated_at), fetchedAt: now, snapshotAt: now,
  }
}

const boardConnectionErrors = new Set(['ECONNREFUSED', 'ECONNRESET', 'ETIMEDOUT', 'ERR_STREAM_PREMATURE_CLOSE', 'job_source_interrupted', 'job_source_timeout'])

async function readGreenhouse(id: GreenhouseBoard, signal: AbortSignal, http: SourceHttp) {
  // Restart this single GET from byte zero. Reuse neither a partial body nor a
  // previously resolved address, and never retry validation or protocol failures.
  for (let attempt = 0; ; attempt++) {
    signal.throwIfAborted()
    try {
      return objectValue(await sourceJson(greenhouseEndpoint(id), signal, http, 4 * 1024 * 1024))
    } catch (error) {
      signal.throwIfAborted()
      const transient = error instanceof Error && (error.name === 'TimeoutError' || boardConnectionErrors.has((error as NodeJS.ErrnoException).code ?? ''))
      if (!transient || attempt >= 2) throw error
      await delay(attempt === 0 ? 500 : 2000, undefined, { signal })
    }
  }
}

export async function fetchGreenhouse(id: GreenhouseBoard, signal: AbortSignal, http: SourceHttp = sourceHttp) {
  const data = await readGreenhouse(id, signal, http)
  const total = objectValue(data?.meta)?.total, rows = data?.jobs
  if (!Number.isSafeInteger(total) || Number(total) < 0 || Number(total) > 2000 || !Array.isArray(rows) || rows.length > 2000) throw invalid()
  const jobs = new Map<string, Job>(), now = new Date().toISOString()
  for (const value of rows) {
    const row = objectValue(value), job = row && greenhouseJob(id, row, now)
    if (job && !jobs.has(job.externalId)) jobs.set(job.externalId, job)
  }
  return snapshot(jobs, now, Number(total), rows.length)
}

function smartJob(id: SmartBoard, row: Row, now: string): Job | null {
  const { board } = smartBoards[id], employer = objectValue(row.company), place = objectValue(row.location)
  const externalId = stringValue(row.id), title = jobText(row.name), company = jobText(employer?.name)
  if (!/^\d{1,20}$/.test(externalId) || !title || !company || employer?.identifier !== board || row.visibility !== 'PUBLIC' || place?.country !== 'cn') return null
  const employment = objectValue(row.typeOfEmployment), experience = objectValue(row.experienceLevel)
  const city = jobText(place.city), region = jobText(place.region).replace(/ Province$/i, '')
  return {
    externalId, title, company, locations: [[city, region].filter(Boolean).join(', ') || 'China'], country: 'CN',
    category: jobText(objectValue(row.function)?.label), employmentType: jobText(employment?.label), salary: '',
    experience: jobText(experience?.label), education: '', description: '', requirements: '',
    recruitmentType: employment?.id === 'intern' || experience?.id === 'internship' ? 'internship' : titleRecruitmentType(title),
    sourceUrl: `https://jobs.smartrecruiters.com/${board}/${externalId}`, sourceLinkKind: 'detail', availability: 'active',
    postedAt: sourceDate(row.releasedDate), sourceUpdatedAt: null, fetchedAt: now, snapshotAt: now,
  }
}

export async function fetchSmartBoard(id: SmartBoard, callerSignal: AbortSignal, http: SourceHttp = sourceHttp) {
  const signal = AbortSignal.any([callerSignal, AbortSignal.timeout(240_000)])
  const now = new Date().toISOString(), jobs = new Map<string, Job>()
  async function page(offset: number) {
    const data = objectValue(await sourceJson(smartList(id, offset), signal, http))
    const count = data?.totalFound, rows = data?.content
    if (data?.offset !== offset || data.limit !== 100 || !Number.isSafeInteger(count) || Number(count) < 0 ||
      Number(count) > smartMaxPages * 100 || !Array.isArray(rows) || rows.length > 100) throw invalid()
    return { count: Number(count), rows }
  }
  const first = await page(0)
  let received = 0, stable = true
  for (let offset = 0; offset < Math.max(first.count, 1); offset += 100) {
    const result = offset === 0 ? first : await page(offset)
    if (result.count !== first.count) { stable = false; break }
    for (const value of result.rows) {
      const row = objectValue(value), job = row && smartJob(id, row, now)
      if (job && !jobs.has(job.externalId)) jobs.set(job.externalId, job)
    }
    received += result.rows.length
    if (result.rows.length < 100) break
  }
  if (first.count > 100 && stable) {
    const last = await page(0)
    const ids = (rows: unknown[]) => rows.map(value => objectValue(value)?.id).join(',')
    stable = last.count === first.count && ids(last.rows) === ids(first.rows)
  }
  // Smaller employers publish the JD on a separate endpoint. Never follow their ref URL.
  if (smartBoards[id].details) {
    if (first.count > 60 || jobs.size > 60) throw invalid()
    for (const job of jobs.values()) {
      const detail = objectValue(await sourceJson(smartEndpoint(id) + '/' + job.externalId, signal, http, 512 * 1024))
      const sections = objectValue(objectValue(detail?.jobAd)?.sections)
      if (!detail || detail.id !== job.externalId || detail.active !== true || !sections ||
          objectValue(detail.company)?.identifier !== smartBoards[id].board || detail.visibility !== 'PUBLIC' ||
          objectValue(detail.location)?.country !== 'cn') throw invalid()
      job.description = jobText(objectValue(sections.jobDescription)?.text)
      job.requirements = jobText(objectValue(sections.qualifications)?.text)
      if (!job.description && !job.requirements) throw invalid()
    }
  }
  return snapshot(jobs, now, first.count, received, stable)
}

const license = '雇主公开招聘接口，未声明开放数据许可。岗位状态、原文和投递以雇主页面为准。'
export const employerSources: OpportunitySourceDefinition[] = [
  ...(Object.keys(greenhouseBoards) as GreenhouseBoard[]).map((id): OpportunitySourceDefinition => ({
    id, name: greenhouseBoards[id].company + ' · Greenhouse', homepage: greenhouseBoards[id].homepage,
    kind: 'official', license, fetch: signal => fetchGreenhouse(id, signal),
  })),
  ...(Object.keys(smartBoards) as SmartBoard[]).map((id): OpportunitySourceDefinition => ({
    id, name: smartBoards[id].company + (smartBoards[id].details ? ' · SmartRecruiters' : ' · 岗位摘要'),
    homepage: 'https://careers.smartrecruiters.com/' + smartBoards[id].board,
    kind: 'official', license, fetch: signal => fetchSmartBoard(id, signal),
  })),
]
