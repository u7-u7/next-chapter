import type { Application } from './contracts.js'
import { applicationStatusFor, emptyApplicationTracking, milestoneLabels, type ApplicationProgress, type MilestoneKey } from './application-tracker.js'

export type ApplicationEventKind = MilestoneKey | 'nextAt' | 'deadlineOn' | 'opensOn'
export interface ApplicationCalendarEvent {
  id: string; application: Application; kind: ApplicationEventKind; label: string
  day: string; at: number; allDay: boolean
}
export interface ApplicationCalendarDay { key: string; date: Date; inMonth: boolean }

const milestones = Object.keys(milestoneLabels) as MilestoneKey[]
const processSteps = ['assessmentAt', 'writtenAt', 'firstInterviewAt', 'secondInterviewAt', 'hrInterviewAt'] as const
const progressStep: Record<ApplicationProgress, number> = {
  saved: 0, applied: 0, assessment: 0, written: 1, interview: 2,
  first_interview: 2, second_interview: 3, hr_interview: 4, awaiting_result: 5,
  verbal_offer: 5, offer: 5, rejected: 5, withdrawn: 5, closed: 5,
}

export function pendingMilestones(progress: ApplicationProgress) {
  return processSteps.slice(progressStep[progress])
}

export function localDayKey(value: Date): string {
  if (!Number.isFinite(value.getTime())) return ''
  return `${String(value.getFullYear()).padStart(4, '0')}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}`
}

/** Date-only fields are local calendar days, never UTC-midnight instants. */
export function localDayDate(value: string | null | undefined): Date | null {
  if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return null
  const year = Number(value.slice(0, 4)), month = Number(value.slice(5, 7)), day = Number(value.slice(8, 10))
  const date = new Date(0)
  date.setFullYear(year, month - 1, day); date.setHours(0, 0, 0, 0)
  return localDayKey(date) === value ? date : null
}

function instant(value: string | null | undefined): number | null {
  if (!value || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(value) || !/(?:Z|[+-]\d{2}:\d{2})$/.test(value)) return null
  const day = new Date(`${value.slice(0, 10)}T00:00:00.000Z`)
  if (!Number.isFinite(day.getTime()) || day.toISOString().slice(0, 10) !== value.slice(0, 10)) return null
  const at = Date.parse(value)
  return Number.isFinite(at) ? at : null
}
function tracking(application: Application) { return application.tracking ?? emptyApplicationTracking(application.status) }
function isEnded(application: Application): boolean {
  const status = applicationStatusFor(tracking(application).progress)
  return application.status === 'closed' || status === 'closed'
}
function unsubmitted(application: Application): boolean {
  return !isEnded(application) && application.status === 'saved' && tracking(application).progress === 'saved' && instant(tracking(application).appliedAt) === null
}
function deadlineEnd(value: string | null): number | null {
  const date = localDayDate(value)
  if (!date) return null
  date.setDate(date.getDate() + 1)
  return date.getTime() - 1
}

/** Inclusive local dates: today through today + 7 days (eight dates). */
export function isDeadlineSoon(application: Application, now = new Date()): boolean {
  if (!unsubmitted(application)) return false
  const start = localDayDate(localDayKey(now)), deadline = localDayDate(tracking(application).deadlineOn)
  if (!start || !deadline) return false
  const afterWindow = new Date(start); afterWindow.setDate(afterWindow.getDate() + 8)
  return deadline.getTime() >= start.getTime() && deadline.getTime() < afterWindow.getTime()
}

/** Earliest unresolved action in epoch milliseconds, or null when none is known. */
export function nextFollowUp(application: Application, now = new Date()): number | null {
  if (isEnded(application) || !Number.isFinite(now.getTime())) return null
  const current = tracking(application), manual = instant(application.nextAt)
  if (application.status === 'offer' || applicationStatusFor(current.progress) === 'offer') return manual
  // A deliberately scheduled feedback date takes precedence over an implicit reminder.
  if (current.progress === 'awaiting_result') {
    if (manual !== null) return manual
    const interviews = ['firstInterviewAt', 'secondInterviewAt', 'hrInterviewAt'] as const
    const occurred = interviews.map(key => instant(current[key])).filter((at): at is number => at !== null && at <= now.getTime())
    if (occurred.length) return Math.max(...occurred)
    const updated = instant(application.updatedAt), created = instant(application.createdAt)
    return updated !== null && updated <= now.getTime() ? updated : created !== null && created <= now.getTime() ? created : localDayDate(localDayKey(now))?.getTime() ?? null
  }
  const pending = pendingMilestones(current.progress).map(key => instant(current[key])).filter((at): at is number => at !== null)
  if (manual !== null) pending.push(manual)
  if (unsubmitted(application)) {
    const end = deadlineEnd(current.deadlineOn)
    if (end !== null) pending.push(end)
  }
  return pending.length ? Math.min(...pending) : null
}

export function needsFollowUp(application: Application, now = new Date()): boolean {
  const at = nextFollowUp(application, now)
  return at !== null && at <= now.getTime()
}

/** Historical events remain visible even after a stage advances or a record ends. */
export function applicationScheduleEvents(applications: readonly Application[]): ApplicationCalendarEvent[] {
  const events: ApplicationCalendarEvent[] = []
  for (const application of applications) {
    const current = tracking(application)
    for (const key of milestones) {
      const at = instant(current[key])
      if (at !== null) events.push({ id: `${application.id}:${key}`, application, kind: key, label: milestoneLabels[key], day: localDayKey(new Date(at)), at, allDay: false })
    }
    const follow = instant(application.nextAt)
    if (follow !== null) events.push({ id: `${application.id}:nextAt`, application, kind: 'nextAt', label: '跟进', day: localDayKey(new Date(follow)), at: follow, allDay: false })
    for (const [key, label] of [['opensOn', '开放投递'], ['deadlineOn', '截止']] as const) {
      const date = localDayDate(current[key])
      if (date) events.push({ id: `${application.id}:${key}`, application, kind: key, label, day: current[key] ?? '', at: date.getTime(), allDay: true })
    }
  }
  return events.sort((a, b) => a.day.localeCompare(b.day) || Number(b.allDay) - Number(a.allDay) || a.at - b.at || a.id.localeCompare(b.id))
}

/** Six complete Monday-first weeks, advanced by local dates across DST changes. */
export function applicationMonthDays(month: Date): ApplicationCalendarDay[] {
  if (!Number.isFinite(month.getTime())) return []
  const first = new Date(month); first.setDate(1); first.setHours(0, 0, 0, 0)
  const date = new Date(first); date.setDate(1 - (first.getDay() + 6) % 7)
  return Array.from({ length: 42 }, () => {
    const current = new Date(date); date.setDate(date.getDate() + 1)
    return { key: localDayKey(current), date: current, inMonth: current.getFullYear() === first.getFullYear() && current.getMonth() === first.getMonth() }
  })
}

/** Only count recorded dates, in local calendar days including daylight-saving changes. */
export function waitingDays(item: Application, now = new Date()): number | null {
  const current = tracking(item)
  if (!['applied', 'awaiting_result'].includes(current.progress)) return null
  const dates = current.progress === 'applied' ? [current.appliedAt] : [current.firstInterviewAt, current.secondInterviewAt, current.hrInterviewAt]
  const occurred = dates.map(instant).filter((at): at is number => at !== null && at <= now.getTime())
  if (!occurred.length) return null
  const date = new Date(Math.max(...occurred))
  return (Date.parse(localDayKey(now)) - Date.parse(localDayKey(date))) / 86400000
}

function calendarText(value: string) {
  return value.replaceAll('\\', '\\\\').replace(/\r\n?|\n/g, '\\n').replace(/([,;])/g, '\\$1')
}
function foldCalendarLine(value: string) {
  const encoder = new TextEncoder()
  let output = '', bytes = 0
  for (const character of value) {
    const size = encoder.encode(character).length
    if (bytes + size > 75) { output += '\r\n '; bytes = 1 }
    output += character; bytes += size
  }
  return output
}
export function calendarFile(events: readonly ApplicationCalendarEvent[], now = new Date()): string {
  const utc = (date: Date) => date.toISOString().replace(/[:-]|\.\d{3}/g, '')
  const lines = ['BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//Next Chapter//Job Tracker//ZH']
  for (const event of events) {
    const { application } = event
    lines.push('BEGIN:VEVENT', 'UID:' + event.id + '@next-chapter.local', 'DTSTAMP:' + utc(now), 'SEQUENCE:' + application.revision,
      event.allDay ? 'DTSTART;VALUE=DATE:' + event.day.replaceAll('-', '') : 'DTSTART:' + utc(new Date(event.at)),
      'SUMMARY:' + calendarText(event.label + ' · ' + application.company + ' · ' + application.role), 'END:VEVENT')
  }
  return [...lines, 'END:VCALENDAR', ''].map(foldCalendarLine).join('\r\n')
}
