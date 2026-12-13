import type { Application } from '../../../shared/contracts'
import { applicationStatusFor, emptyApplicationTracking, milestoneLabels, type ApplicationTracking, type MilestoneKey } from '../../../shared/application-tracker'
import { localDateTime } from './format'

export const milestoneKeys = Object.keys(milestoneLabels) as MilestoneKey[]
export function applicationDraft(item: Application | null) {
  const { submission, hasReview, hasSubmission, ...tracking } = item?.tracking ?? emptyApplicationTracking(item?.status)
  const times = Object.fromEntries(milestoneKeys.map(key => [key, localDateTime(tracking[key])])) as Record<MilestoneKey, string>
  return {
    company: item?.company ?? '', role: item?.role ?? '', notes: item?.notes ?? '',
    nextAt: localDateTime(item?.nextAt ?? null), locationText: tracking.locations.join('、'), times,
    tracking: { ...tracking, locations: [...tracking.locations] },
  }
}

function instant(input: string, original: string | null) {
  if (!input) return null
  if (input === localDateTime(original)) return original
  const date = new Date(input)
  if (!Number.isFinite(date.getTime()) || localDateTime(date.toISOString()) !== input) throw new Error('请填写当前时区内有效的日期和时间。')
  return date.toISOString()
}
function httpLink(value: string) {
  const trimmed = value.trim()
  if (!trimmed) return ''
  let target: URL
  try { target = new URL(trimmed) } catch { throw new Error('请输入完整的 http 或 https 招聘链接。') }
  if (!/^https?:\/\//i.test(trimmed) || !['http:', 'https:'].includes(target.protocol) || target.username || target.password || /[\\\u0000-\u0020\u007f]/u.test(trimmed)) {
    throw new Error('招聘链接只接受不含账号密码的 http 或 https 地址。')
  }
  return trimmed
}
export function applicationPayload(draft: ReturnType<typeof applicationDraft>, item: Application | null) {
  const company = draft.company.trim(), role = draft.role.trim()
  if (!company || !role) throw new Error('请先填写公司和岗位名称。')
  const original = item?.tracking ?? emptyApplicationTracking(item?.status)
  const locations = [...new Set(draft.locationText.split(/[、，,;；/\n]+/).map(s => s.trim()).filter(Boolean))]
  if (locations.length > 512 || locations.some(city => city.length > 120)) throw new Error('地点过多或单个地点超过 120 字，请按城市分开填写。')
  const tracking: ApplicationTracking = {
    ...draft.tracking, locations, opensOn: draft.tracking.opensOn || null, deadlineOn: draft.tracking.deadlineOn || null,
    applyUrl: httpLink(draft.tracking.applyUrl), announcementUrl: httpLink(draft.tracking.announcementUrl),
  }
  for (const key of ['recruitmentType', 'industry', 'cohort', 'education', 'salary', 'deadlineNote', 'jdText'] as const) tracking[key] = tracking[key].trim()
  for (const key of milestoneKeys) tracking[key] = instant(draft.times[key], original[key])
  const changed = Object.fromEntries(Object.entries(tracking).filter(([key, value]) => JSON.stringify(value) !== JSON.stringify(original[key as keyof ApplicationTracking])))
  return { company, role, notes: draft.notes.trim(), status: applicationStatusFor(tracking.progress), nextAt: instant(draft.nextAt, item?.nextAt ?? null), tracking: changed }
}
