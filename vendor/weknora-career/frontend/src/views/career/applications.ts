import { careerError, requireSuccess } from './state'
import type { ApplicationFields, ApplicationItemFields, ApplicationPage, ItemKind } from '../../types/careerApplications'

/** Deletion or a stage move can invalidate the current page. Keep nearby
 * records when possible; a second shrink falls back to page one, so concurrent
 * changes cannot cause an unbounded reload or publish a cancelled read. */
export async function readApplicationPage<T>(read: (offset: number) => Promise<ApplicationPage<T>>, requestedOffset: number, isCurrent: () => boolean): Promise<{ page: ApplicationPage<T>; offset: number } | null> {
 let offset = requestedOffset
 for (let attempt = 0; attempt < 3; attempt++) {
  if (!isCurrent()) return null
  const result = await read(offset)
  if (!isCurrent()) return null
  const page = requireSuccess(result)
  if (!offset || offset < page.total) return { page, offset }
  offset = attempt === 0 ? Math.max(0, Math.ceil(page.total / 20) - 1) * 20 : 0
 }
 return null
}
export const emptyApplication = (): ApplicationFields => ({ company: '', role: '', city: '', notes: '', stage: 'saved', applied_at: null })
export function emptyApplicationItem(kind: ItemKind): ApplicationItemFields {
 const base = { kind, title: '', notes: '' }
 if (kind === 'interview') return { ...base, interview: { starts_at: '', ends_at: '', timezone: 'Asia/Shanghai', location: '', status: 'scheduled' } }
 if (kind === 'offer') return { ...base, offer: { details: '', deadline: null, status: 'pending' } }
 return { ...base, todo: { due_at: null, status: 'open' } }
}
export function applicationFields(value: ApplicationFields): ApplicationFields { return { company: value.company, role: value.role, city: value.city, notes: value.notes, stage: value.stage, applied_at: value.applied_at || null } }
export function itemFields(value: ApplicationItemFields): ApplicationItemFields {
 const result: ApplicationItemFields = { kind: value.kind, title: value.title, notes: value.notes }
 if (value.kind === 'interview' && value.interview) result.interview = { ...value.interview }
 if (value.kind === 'offer' && value.offer) result.offer = { ...value.offer, deadline: value.offer.deadline || null }
 if (value.kind === 'todo' && value.todo) result.todo = { ...value.todo, due_at: value.todo.due_at || null }
 return result
}
/** No implicit local timezone: users enter an absolute RFC3339 timestamp. */
export function validApplicationTime(value: string | null): boolean {
 return !value || (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,6})?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value)))
}
/** Keep a frozen create payload/key after an uncertain response. Never silently allocate a new key. */
export function createIntent<T>(fields: T, key = crypto.randomUUID()) { return { key, fields: structuredClone(fields) } }
export function responseStatus(error: unknown): number | undefined {
 const e = error as { status?: number; $httpStatus?: number }
 return e?.status ?? e?.$httpStatus
}
export function knownWriteFailure(error: unknown) { const s = responseStatus(error); return s !== undefined && [400, 401, 403, 404, 409, 422].includes(s) }

export function applicationError(error: unknown, operation: 'write' | 'delete' = 'write'): string {
 if (responseStatus(error) === 422) return '内容或容量不符合要求。请核对字段；若已达记录或历史容量，可删除不再需要的记录 / 事项，删除操作仍可用。不会自动清除历史。'
 return careerError(error, operation)
}

/** A declined navigation must have no side effects, including a drag-to-draft edit. */
export function transitionApplicationSelection(canLeave: () => boolean, reset: () => void, apply: () => void): boolean {
 if (!canLeave()) return false
 reset()
 apply()
 return true
}

/** Display only: never convert payloads or infer the device's local timezone. */
export function displayApplicationTime(value: string | null | undefined, zone?: string): string {
 if (!value) return '未设时间'
 if (!validApplicationTime(value)) return `${value}（时间格式无法识别，保留原值）`
 if (!zone) {
  const offset = value.endsWith('Z') ? 'UTC' : `UTC${value.slice(-6)}`
  return `${value}（${offset}，原记录时间）`
 }
 try {
  if (zone === 'Local' || /^[+-]/.test(zone)) throw new RangeError('Unsupported record timezone')
  const formatted = new Intl.DateTimeFormat('zh-CN', {
   timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit',
   hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23', timeZoneName: 'longOffset',
  }).format(new Date(value))
  return `${formatted}（${zone}）`
 } catch {
  return `${value}（无法使用记录时区 ${zone}；显示原 RFC3339，未转换为本机时区）`
 }
}
export function applicationItemKindLabel(kind: string): string {
 return ({ interview: '面试', offer: 'Offer', todo: '待办' } as Record<string, string>)[kind] ?? '未知事项类型'
}
export function applicationItemStatusLabel(item: ApplicationItemFields): string {
 const labels: Record<string, Record<string, string>> = {
  interview: { scheduled: '已安排', completed: '已完成', cancelled: '已取消' },
  offer: { pending: '待决定', accepted: '已接受', declined: '已拒绝', expired: '已过期（手动确认）' },
  todo: { open: '待办', done: '已完成', cancelled: '已取消' },
 }
 const status = item.kind === 'interview' ? item.interview?.status : item.kind === 'offer' ? item.offer?.status : item.todo?.status
 return (status && labels[item.kind]?.[status]) || '未知状态'
}

/** Device-clock hints never change manual status or claim an enterprise outcome. */
export function applicationItemTimeNotice(item: ApplicationItemFields, now: number): string {
 if (!Number.isFinite(now)) return ''
 const day = 24 * 60 * 60 * 1000
 if (item.kind === 'interview') {
  const interview = item.interview
  if (!interview || interview.status !== 'scheduled' || !interview.starts_at || !interview.ends_at || !validApplicationTime(interview.starts_at) || !validApplicationTime(interview.ends_at)) return ''
  const start = Date.parse(interview.starts_at), end = Date.parse(interview.ends_at)
  if (end <= start) return ''
  if (now >= end) return '面试时间已过，请核对结果；未自动标记完成。'
  if (now >= start) return '已到面试时间，请核对安排。'
  return start - now <= day ? '面试将在 24 小时内开始。' : ''
 }
 const deadline = item.kind === 'offer' && item.offer?.status === 'pending' ? item.offer.deadline : item.kind === 'todo' && item.todo?.status === 'open' ? item.todo.due_at : null
 if (!deadline || !validApplicationTime(deadline)) return ''
 const remaining = Date.parse(deadline) - now
 if (remaining > day) return ''
 const name = item.kind === 'offer' ? 'Offer' : '待办'
 return remaining <= 0 ? `${name}已到截止时间，请核对处理；状态未自动更改。` : `${name}将在 24 小时内到期。`
}
