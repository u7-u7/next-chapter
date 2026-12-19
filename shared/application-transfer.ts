import { parse } from 'csv-parse/browser/esm/sync'
import type { Application } from './contracts.js'
import { applicationProgressLabels, applicationStatusFor, emptyApplicationTracking, examPolicyLabels, type ApplicationProgress, type ApplicationTracking, type MilestoneKey } from './application-tracker.js'

export const applicationCsvMaxBytes = 5 * 1024 * 1024
export const applicationCsvMaxRows = 1000
export type ApplicationTransferField = 'recordId' | 'company' | 'role' | 'progress' | 'nextAt' | 'notes' | Exclude<keyof ApplicationTracking, 'progress' | 'jdDocumentId' | 'submission' | 'hasSubmission' | 'hasReview'>
interface TransferField { key: ApplicationTransferField; label: string; aliases: string[]; kind?: 'date' | 'time' | 'url'; limit?: number }
export const applicationTransferFields: TransferField[] = [
  { key: 'recordId', label: '记录ID', aliases: ['id', 'clientid', 'recordid', '记录编号', '导入编号'], limit: 2000 },
  { key: 'company', label: '公司', aliases: ['company', 'companyname', '公司名称', '企业', '企业名称', '单位'], limit: 120 },
  { key: 'role', label: '岗位', aliases: ['role', 'position', 'jobtitle', '岗位名称', '职位', '职位名称', '招聘岗位'], limit: 120 },
  { key: 'progress', label: '具体进度', aliases: ['progress', 'status', '阶段', '状态', '当前进度', '投递进度', '进度', '应聘状态', '投递状态'] },
  { key: 'recruitmentType', label: '招聘类型', aliases: ['recruitmenttype', '招聘类别', '招聘性质', '校招社招'], limit: 120 },
  { key: 'locations', label: '工作城市', aliases: ['locations', 'location', 'city', 'cities', '城市', '工作地点', '地点', '地区'] },
  { key: 'industry', label: '行业', aliases: ['industry', '所属行业'], limit: 120 },
  { key: 'cohort', label: '届次', aliases: ['cohort', '届别', '毕业届次', '毕业年份', '招聘届次'], limit: 120 },
  { key: 'education', label: '学历', aliases: ['education', '学历要求'], limit: 2000 },
  { key: 'salary', label: '薪资', aliases: ['salary', '薪资范围', '薪资待遇', '待遇'], limit: 1000 },
  { key: 'examPolicy', label: '笔试安排', aliases: ['exampolicy', '是否笔试', '笔试要求', '笔试情况'] },
  { key: 'announcementUrl', label: '公告链接', aliases: ['announcementurl', 'noticeurl', '招聘公告', '公告网址'], kind: 'url', limit: 2048 },
  { key: 'applyUrl', label: '投递链接', aliases: ['applyurl', 'applicationurl', '网申链接', '申请链接', '申请网址', '投递网址', 'url'], kind: 'url', limit: 2048 },
  { key: 'opensOn', label: '开放日期', aliases: ['openson', '开放投递日期', '开始日期', '开放时间', '网申开始'], kind: 'date' },
  { key: 'deadlineOn', label: '截止日期', aliases: ['deadlineon', 'deadline', '截止时间', '网申截止', '申请截止'], kind: 'date' },
  { key: 'deadlineNote', label: '截止说明', aliases: ['deadlinenote', '截止日期说明'], limit: 2000 },
  { key: 'appliedAt', label: '投递时间', aliases: ['appliedat', '投递日期', '网申日期', '申请日期'], kind: 'time' },
  { key: 'assessmentAt', label: '测评时间', aliases: ['assessmentat', '测评日期', '测评安排'], kind: 'time' },
  { key: 'writtenAt', label: '笔试时间', aliases: ['writtenat', '笔试日期'], kind: 'time' },
  { key: 'firstInterviewAt', label: '一面时间', aliases: ['firstinterviewat', '一面日期', '第一轮面试时间'], kind: 'time' },
  { key: 'secondInterviewAt', label: '二面时间', aliases: ['secondinterviewat', '二面日期', '第二轮面试时间'], kind: 'time' },
  { key: 'hrInterviewAt', label: 'HR面时间', aliases: ['hrinterviewat', 'hr面日期', 'hr面试时间', '人事面试时间'], kind: 'time' },
  { key: 'nextAt', label: '下一步时间', aliases: ['nextat', '跟进时间', '跟进日期', '下次跟进'], kind: 'time' },
  { key: 'jdText', label: '岗位正文', aliases: ['jdtext', 'jd', '职位描述', '岗位描述', '岗位要求'], limit: 20000 },
  { key: 'withdrawalReason', label: '主动放弃原因', aliases: ['放弃原因'], limit: 120 },
  { key: 'interviewReview', label: '真实面试复盘', aliases: ['面试复盘'], limit: 5000 },
  { key: 'notes', label: '备注', aliases: ['notes', 'note', '备注与下一步', '说明', '跟进备注'], limit: 5000 },
]
export type ApplicationCsvMapping = Partial<Record<ApplicationTransferField, number>>
export interface ApplicationCsvTable { headers: string[]; records: { line: number; cells: string[] }[]; delimiter: string }
export interface ApplicationTransferInput { company: string; role: string; status: Application['status']; notes: string; nextAt: string | null; tracking: ApplicationTracking }
export interface ApplicationTransferRow {
  line: number; recordId: string; payload: ApplicationTransferInput | null; identity: string
  errors: string[]; warnings: string[]
}
export class ApplicationCsvError extends Error { constructor(message: string) { super(message); this.name = 'ApplicationCsvError' } }
const versionHeader = '__next_chapter_csv_version', escapedHeader = '__next_chapter_escaped_columns', exportVersion = '1'
const blankStructured = (value: string) => !value.trim() || /^(?:—|-|未注明|暂无|无|n\/?a|null)$/i.test(value.trim())
const headerKey = (value: string) => value.replace(/^\uFEFF/, '').trim().toLocaleLowerCase().replace(/[\s_\-（）()]/g, '')
const uuid = /^[a-f0-9]{8}-[a-f0-9]{4}-[1-8][a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/i
function infoRecord(value: unknown): value is { record: string[]; info: { lines: number } } {
  if (!value || typeof value !== 'object' || !('record' in value) || !Array.isArray(value.record) || !value.record.every(cell => typeof cell === 'string') || !('info' in value) || !value.info || typeof value.info !== 'object') return false
  return 'lines' in value.info && typeof value.info.lines === 'number'
}
export function decodeApplicationCsv(bytes: ArrayBuffer, encoding: 'auto' | 'utf-8' | 'gb18030' = 'auto'): { text: string; encoding: string } {
  if (bytes.byteLength > applicationCsvMaxBytes) throw new ApplicationCsvError('CSV 最大支持 5 MiB。')
  for (const name of encoding === 'auto' ? ['utf-8', 'gb18030'] : [encoding]) {
    try { return { text: new TextDecoder(name, { fatal: true }).decode(bytes), encoding: name } }
    catch { /* The next explicitly supported encoding may read an older spreadsheet export. */ }
  }
  throw new ApplicationCsvError('文件编码无法读取，请从表格重新导出 UTF-8 CSV。')
}
function headerWidth(text: string, delimiter: string): number {
  let quoted = false, columns = 1
  for (let index = 0; index < Math.min(text.length, 20000); index++) {
    const character = text[index]
    if (character === '"') {
      if (quoted && text[index + 1] === '"') index++
      else quoted = !quoted
    } else if (!quoted && character === delimiter) { columns++; if (columns > 100) return columns }
    else if (!quoted && (character === '\n' || character === '\r')) return columns
  }
  return columns
}

export function parseApplicationCsv(text: string, delimiter?: string): ApplicationCsvTable {
  if (text.length > applicationCsvMaxBytes || new TextEncoder().encode(text).length > applicationCsvMaxBytes) throw new ApplicationCsvError('CSV 最大支持 5 MiB。')
  let best: ApplicationCsvTable | undefined, nearLine: number | undefined, exceedsLimit = false, tooWide = false
  for (const candidate of delimiter ? [delimiter] : [',', '\t', ';']) {
    if (headerWidth(text, candidate) > 100) { tooWide = true; continue }
    try {
      const raw: unknown = parse(text, { bom: true, delimiter: candidate, info: true, skip_empty_lines: true, relax_column_count: true, max_record_size: 200000, to: applicationCsvMaxRows + 2 })
      if (!Array.isArray(raw) || !raw.every(infoRecord) || !raw.length) continue
      const headers = raw[0].record.map(value => value.trim())
      const records = raw.slice(1).filter(row => row.record.some(cell => cell.trim())).map(row => ({
        line: row.info.lines - row.record.reduce((sum, cell) => sum + (cell.match(/\r\n|\r|\n/g)?.length ?? 0), 0), cells: row.record,
      }))
      if (!best || headers.length > best.headers.length) { best = { headers, records, delimiter: candidate }; exceedsLimit = raw.length > applicationCsvMaxRows + 1 }
    } catch (cause) { if (cause && typeof cause === 'object' && 'lines' in cause && typeof cause.lines === 'number' && nearLine === undefined) nearLine = cause.lines }
  }
  if ((!best || best.headers.length < 2) && tooWide) throw new ApplicationCsvError('CSV 最多支持 100 列，请先保留需要的列。')
  if (!best || best.headers.length < 2) throw new ApplicationCsvError(`无法识别 CSV 表头或引号格式${nearLine ? `，请检查第 ${nearLine} 行附近` : ''}。支持逗号、分号或制表符分隔。`)
  if (best.headers.length > 100) throw new ApplicationCsvError('CSV 最多支持 100 列，请先保留需要的列。')
  if (exceedsLimit || best.records.length > applicationCsvMaxRows) throw new ApplicationCsvError('一次最多预览 1000 条记录，请拆分文件。')
  return best
}

export function guessApplicationCsvMapping(headers: string[]): ApplicationCsvMapping {
  const result: ApplicationCsvMapping = {}, normalized = headers.map(headerKey)
  for (const field of applicationTransferFields) {
    for (const name of [field.label, field.key, ...field.aliases]) {
      const index = normalized.indexOf(headerKey(name))
      if (index >= 0) { result[field.key] = index; break }
    }
  }
  return result
}

function calendarDay(value: string): string | null {
  const match = /^(\d{4})[-/年.](\d{1,2})[-/月.](\d{1,2})日?$/.exec(value.trim())
  if (!match || Number(match[1]) < 1) return null
  const result = `${match[1]}-${match[2]?.padStart(2, '0')}-${match[3]?.padStart(2, '0')}`, date = new Date(result + 'T00:00:00Z')
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === result ? result : null
}
function timeValue(value: string): { iso: string; identity: string; dateOnly: boolean } | null {
  const text = value.trim()
  if (/^\d{4}-\d{2}-\d{2}T.*(?:Z|[+-]\d{2}:\d{2})$/i.test(text)) {
    const date = new Date(text)
    return calendarDay(text.slice(0, 10)) && Number.isFinite(date.getTime()) ? { iso: date.toISOString(), identity: date.toISOString(), dateOnly: false } : null
  }
  const match = /^(\d{4}[-/年.]\d{1,2}[-/月.]\d{1,2}日?)(?:[T\s]+(\d{1,2}):(\d{2})(?::(\d{2}))?)?$/.exec(text)
  const day = match ? calendarDay(match[1] ?? '') : null
  if (!match || !day) return null
  const hour = Number(match[2] ?? 0), minute = Number(match[3] ?? 0), second = Number(match[4] ?? 0)
  if (hour > 23 || minute > 59 || second > 59) return null
  const date = new Date(0); date.setFullYear(Number(day.slice(0, 4)), Number(day.slice(5, 7)) - 1, Number(day.slice(8, 10))); date.setHours(hour, minute, second, 0)
  if (`${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}` !== day || date.getHours() !== hour || date.getMinutes() !== minute) return null
  return { iso: date.toISOString(), identity: `local:${day}T${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}:${String(second).padStart(2, '0')}`, dateOnly: !match[2] }
}
function progressValue(value: string): ApplicationProgress | null {
  if (!value.trim()) return 'saved'
  const aliases: Record<string, ApplicationProgress> = { 待准备: 'saved', 未投递: 'saved', submitted: 'applied', 已申请: 'applied', 测评: 'assessment', 笔试: 'written', 一面: 'first_interview', firstinterview: 'first_interview', 二面: 'second_interview', secondinterview: 'second_interview', hr面: 'hr_interview', hrinterview: 'hr_interview', 待反馈: 'awaiting_result', 等待结果: 'awaiting_result', 面试: 'interview', verbaloffer: 'verbal_offer', 已录用: 'offer', 拒绝: 'rejected', 放弃: 'withdrawn', 结束: 'closed' }
  const key = headerKey(value)
  return (Object.entries(applicationProgressLabels).find(([id, label]) => headerKey(id) === key || headerKey(label) === key)?.[0] as ApplicationProgress | undefined) ?? aliases[key] ?? null
}
function examValue(value: string): ApplicationTracking['examPolicy'] | null {
  if (blankStructured(value)) return ''
  const key = headerKey(value), aliases: Record<string, ApplicationTracking['examPolicy']> = { 是: 'required', 有笔试: 'required', 否: 'exempt', 无笔试: 'exempt', 不需要笔试: 'exempt' }
  return (Object.entries(examPolicyLabels).find(([id, label]) => headerKey(id) === key || headerKey(label) === key)?.[0] as ApplicationTracking['examPolicy'] | undefined) ?? aliases[key] ?? null
}
function safeUrl(value: string): boolean {
  if (!value) return true
  if (!/^https?:\/\//i.test(value) || /[\\\u0000-\u0020\u007f]/.test(value)) return false
  try { const url = new URL(value); return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password } catch { return false }
}
function decodeExportCells(table: ApplicationCsvTable, cells: string[]): string[] {
  const version = table.headers.indexOf(versionHeader), escaped = table.headers.indexOf(escapedHeader)
  if (version < 0) return cells
  if (cells[version] !== exportVersion || escaped < 0) throw new Error('备份格式版本或转义列缺失，请改用原始导出文件。')
  const columns: unknown = JSON.parse(cells[escaped] ?? '')
  if (!Array.isArray(columns) || !columns.every(item => typeof item === 'string')) throw new Error('备份转义列格式不正确。')
  return cells.map((cell, index) => columns.includes(table.headers[index]) && cell.startsWith("'") ? cell.slice(1) : cell)
}

export function previewApplicationCsv(table: ApplicationCsvTable, mapping: ApplicationCsvMapping): ApplicationTransferRow[] {
  return table.records.map(row => {
    const errors: string[] = [], warnings: string[] = [], result: ApplicationTransferRow = { line: row.line, recordId: '', payload: null, identity: '', errors, warnings }
    if (row.cells.length !== table.headers.length) { errors.push(`列数为 ${row.cells.length}，与表头 ${table.headers.length} 列不一致。`); return result }
    let cells: string[]
    try { cells = decodeExportCells(table, row.cells) } catch { errors.push('备份格式或公式转义标记不正确。'); return result }
    const values = Object.fromEntries(applicationTransferFields.map(field => [field.key, mapping[field.key] === undefined ? '' : cells[mapping[field.key] ?? -1] ?? ''])) as Record<ApplicationTransferField, string>
    if (Object.values(values).some(value => value.includes('\u0000'))) errors.push('列内容含不可存储的空字符，请删除后重试。')
    const company = values.company.trim(), role = values.role.trim(), progress = progressValue(values.progress), examPolicy = examValue(values.examPolicy)
    if (!company) errors.push('公司不能为空。')
    if (!role) errors.push('岗位不能为空。')
    if (!progress) errors.push('具体进度无法识别，请使用已有阶段名称。')
    if (examPolicy === null) errors.push('笔试安排无法识别，请用需要笔试、免笔试、仅测评或未注明。')
    const tracking = emptyApplicationTracking(); tracking.progress = progress ?? 'saved'; tracking.examPolicy = examPolicy ?? ''
    const timeIdentities: Record<string, string | null> = {}
    let nextAt: string | null = null
    for (const field of applicationTransferFields) {
      const raw = values[field.key], value = ['notes', 'jdText', 'deadlineNote', 'interviewReview'].includes(field.key) ? raw : raw.trim()
      if (field.limit && value.length > field.limit) errors.push(`${field.label}最多 ${field.limit} 个字符。`)
      if (field.kind === 'date') {
        const normalized = blankStructured(raw) ? null : calendarDay(raw)
        if (!blankStructured(raw) && !normalized) errors.push(`${field.label}需为带年份的有效日期，例如 2026-12-03。`)
        tracking[field.key as 'opensOn' | 'deadlineOn'] = normalized
      } else if (field.kind === 'time') {
        const normalized = blankStructured(raw) ? null : timeValue(raw)
        if (!blankStructured(raw) && !normalized) errors.push(`${field.label}需为有效日期时间，支持 ISO 或带年份的本地时间。`)
        if (normalized?.dateOnly) warnings.push(`${field.label}仅填日期，按本地 00:00 记录。`)
        if (field.key === 'nextAt') nextAt = normalized?.iso ?? null
        else tracking[field.key as MilestoneKey] = normalized?.iso ?? null
        timeIdentities[field.key] = normalized?.identity ?? null
      } else if (field.kind === 'url') {
        const link = blankStructured(value) ? '' : value
        if (!safeUrl(link)) errors.push(`${field.label}只支持无账号密码的完整 HTTP / HTTPS 地址。`)
        tracking[field.key as 'announcementUrl' | 'applyUrl'] = link
      } else if (field.key === 'withdrawalReason' || field.key === 'interviewReview') {
        // Leave absent optional columns absent to preserve legacy import identities.
        if (value) tracking[field.key] = value
      } else if (!['recordId', 'company', 'role', 'progress', 'examPolicy', 'locations', 'notes'].includes(field.key)) {
        const key = field.key as 'recruitmentType' | 'industry' | 'cohort' | 'education' | 'salary' | 'deadlineNote' | 'jdText'
        tracking[key] = value
      }
    }
    try {
      const locations: unknown = values.locations.trim().startsWith('[') ? JSON.parse(values.locations) : values.locations.split(/[、;；|\r\n]+/).map(value => value.trim()).filter(Boolean)
      if (!Array.isArray(locations) || locations.length > 512 || !locations.every(value => typeof value === 'string' && value.trim() && value.trim().length <= 120)) errors.push('城市需为分号/顿号分隔的名称，或 JSON 字符串数组；最多 512 项，每项 120 字符。')
      else tracking.locations = locations.map(value => value.trim())
    } catch { errors.push('工作城市的 JSON 数组格式不正确。') }
    result.recordId = values.recordId.trim()
    if (errors.length) return result
    result.payload = { company, role, status: applicationStatusFor(tracking.progress), notes: values.notes, nextAt, tracking }
    const { nextAt: _nextAt, ...milestoneIdentities } = timeIdentities
    const identityTracking = { ...tracking, ...milestoneIdentities }
    result.identity = JSON.stringify({ ...result.payload, notes: values.notes.replace(/\r\n|\r/g, '\n'), nextAt: timeIdentities.nextAt ?? null, tracking: { ...identityTracking, jdText: tracking.jdText.replace(/\r\n|\r/g, '\n'), deadlineNote: tracking.deadlineNote.replace(/\r\n|\r/g, '\n') } }).normalize('NFC')
    return result
  })
}

export async function applicationTransferClientId(owner: string, row: ApplicationTransferRow): Promise<string> {
  if (!owner || !row.payload) throw new ApplicationCsvError('请登录当前账号，并先修正这一行。')
  if (uuid.test(row.recordId)) return row.recordId.toLowerCase()
  if (!globalThis.crypto?.subtle) throw new ApplicationCsvError('无法生成导入编号，请使用 HTTPS 或通过 localhost、127.0.0.1 打开。')
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(`next-chapter-application-csv-v1\0${owner}\0${row.recordId}\0${row.identity}`))
  const hex = [...new Uint8Array(bytes)].map(value => value.toString(16).padStart(2, '0')).join('').slice(0, 32).split('')
  hex[12] = '8'; hex[16] = ((parseInt(hex[16] ?? '0', 16) & 3) | 8).toString(16)
  const id = hex.join(''); return `${id.slice(0, 8)}-${id.slice(8, 12)}-${id.slice(12, 16)}-${id.slice(16, 20)}-${id.slice(20)}`
}

export function applicationTransferInput(application: Application): ApplicationTransferInput {
  const { submission, hasSubmission, hasReview, withdrawalReason, interviewReview, ...tracking } = application.tracking
  return { company: application.company, role: application.role, status: application.status, notes: application.notes, nextAt: application.nextAt,
    tracking: { ...emptyApplicationTracking(application.status), ...tracking, locations: [...tracking.locations], jdDocumentId: null,
      ...(withdrawalReason ? { withdrawalReason } : {}), ...(interviewReview ? { interviewReview } : {}) } }
}
const quote = (value: string) => `"${value.replaceAll('"', '""')}"`
export function exportApplicationsCsv(applications: readonly Application[]): string {
  const headers = [...applicationTransferFields.map(field => field.label), '来源岗位链接（参考）', '创建时间（参考）', '更新时间（参考）', versionHeader, escapedHeader]
  const rows = applications.map(application => {
    const escaped: string[] = []
    const cells = applicationTransferFields.map(field => {
      const raw = field.key === 'recordId' ? application.id : field.key === 'company' || field.key === 'role' || field.key === 'notes' ? application[field.key] : field.key === 'nextAt' ? application.nextAt : field.key === 'locations' ? JSON.stringify(application.tracking.locations) : field.key === 'progress' ? applicationProgressLabels[application.tracking.progress] : field.key === 'examPolicy' ? examPolicyLabels[application.tracking.examPolicy] : application.tracking[field.key]
      const value = raw ?? ''
      if (/^[=+\-@]/.test(value.trimStart()) || /^[\t\r\n]/.test(value)) { escaped.push(field.label); return "'" + value }
      return value
    })
    const sourceUrl = application.origin?.sourceUrl ?? ''
    return [...cells, sourceUrl, application.createdAt, application.updatedAt, exportVersion, JSON.stringify(escaped)].map(quote).join(',')
  })
  return '\uFEFF' + [headers.map(quote).join(','), ...rows].join('\r\n') + '\r\n'
}
