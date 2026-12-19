import { createHash } from 'node:crypto'
import { z } from 'zod'
import type { Notice, NoticeSettings } from '../../../shared/notifications.js'
import type { Application } from '../../../shared/contracts.js'
import type { CatalogWatchlist } from '../../../shared/opportunities.js'
import { applicationStatusFor, milestoneLabels } from '../../../shared/application-tracker.js'
import { pendingMilestones } from '../../../shared/application-schedule.js'
import { CatalogWatchStore, type FavoriteUpdate } from '../opportunities/watchlist.js'
import { pool } from '../db.js'

export const settingsSchema = z.object({
  jobs: z.boolean(), interview: z.boolean(), followup: z.boolean(), deadline: z.boolean(),
  leadMinutes: z.union([z.literal(15), z.literal(30), z.literal(60), z.literal(120), z.literal(1440)]),
  timeZone: z.string().min(1).max(64).refine(timeZone => {
    try { new Intl.DateTimeFormat('en', { timeZone }); return true } catch { return false }
  }),
}).strict()
export const defaults: NoticeSettings = {
  jobs: true, interview: true, followup: true, deadline: true, leadMinutes: 60, timeZone: 'Asia/Shanghai',
}
export function digest(value: string) { return createHash('sha256').update(value).digest('hex') }

const day = 86400_000
type Schedule = Pick<Application, 'id'|'company'|'role'|'status'|'nextAt'|'updatedAt'> & {
  tracking: Pick<Application['tracking'], ReturnType<typeof pendingMilestones>[number] | 'progress' | 'deadlineOn' | 'appliedAt'>
}

export function agenda(rows: Schedule[], settings: NoticeSettings, now: number): Notice[] {
  const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: settings.timeZone, month:'numeric', day:'numeric', hour:'2-digit', minute:'2-digit', hourCycle:'h23' })
  const today = new Intl.DateTimeFormat('sv-SE', { timeZone: settings.timeZone }).format(now)
  const items: (Notice & { at: number })[] = []
  for (const row of rows) {
    const t = row.tracking, progress = t.progress ?? row.status
    if (row.status === 'closed' || applicationStatusFor(progress) === 'closed') continue
    const href = '/applications?application=' + row.id
    const add = (kind: Notice['kind'], field: string, at: number, text: string) => {
      items.push({ kind, id: digest([row.id, field, at].join(':')), title: row.company + ' · ' + row.role, detail: text, href, at, read: false })
    }
    if (settings.interview) {
      for (const key of pendingMilestones(progress)) {
        const at = Date.parse(t[key] ?? '')
        if (at >= now - 60 * 60_000 && at <= now + settings.leadMinutes * 60_000) {
          add('interview', key, at, milestoneLabels[key] + ' · ' + clock.format(at))
        }
      }
    }
    if (settings.deadline && progress === 'saved' && !t.appliedAt && t.deadlineOn) {
      const at = Date.parse(t.deadlineOn), diff = at - Date.parse(today)
      if (diff === 0 || diff === day) add('deadline', diff === 0 ? 'deadline-today' : 'deadline-tomorrow', at, (diff ? '明天' : '今天') + '截止 · ' + t.deadlineOn)
    }
    if (settings.followup) {
      const manual = row.nextAt ? Date.parse(row.nextAt) : null
      const at = manual ?? (progress === 'awaiting_result' ? Date.parse(row.updatedAt) + 3 * day : NaN)
      if (at <= now) add('followup', 'followup', at, manual === null ? '等待反馈已满 3 天，可以跟进' : '到期跟进 · ' + clock.format(at))
    }
  }
  return items.sort((a,b) => Math.abs(a.at-now)-Math.abs(b.at-now) || a.id.localeCompare(b.id)).map(({at, ...item}) => item)
}

function jobAlerts(data: CatalogWatchlist, changes: Map<string, string>, favorites: FavoriteUpdate[]): Notice[] {
  const items: Notice[] = []
  for (const { id, criteria, seenAt, subscribed, updates } of data.searches) {
    if (!subscribed || !updates) continue
    const query = new URLSearchParams({ changedSince: seenAt })
    for (const [key, value] of Object.entries(criteria)) if (value !== undefined) query.set(key, String(value))
    const name = [criteria.q, criteria.company, criteria.location, criteria.category, criteria.sourceId, criteria.salary, criteria.experience, criteria.education].filter(Boolean).join(' · ')
    items.push({ id: digest(id + changes.get(id)), kind: 'jobs', title: name || '已订阅的岗位',
      detail: updates + ' 条新增或变更，查看匹配岗位', href: '/opportunities?' + query, read: false })
  }
  for (const item of favorites) items.push({ id: digest(`favorite:${item.id}:${item.revision}`), kind: 'jobs', title: item.company + ' · ' + item.title,
    detail: '收藏岗位有更新', href: '/opportunities/' + encodeURIComponent(item.id) + '?favoriteOnly=true', read: false })
  return items
}

export async function inbox(owner: string) {
  const pref = (await pool.query<{ settings: NoticeSettings | null; read_ids: string[] }>(
    'SELECT settings,read_ids FROM job_assistant.notice_preferences WHERE owner=$1', [owner])).rows[0]
  const settings = pref?.settings ?? defaults, read = new Set(pref?.read_ids)
  const favorites: FavoriteUpdate[] = []
  const changes = new Map<string, string>()
  const [schedule, catalog] = await Promise.all([
    pool.query<Schedule>(`SELECT COALESCE(request_key,id) AS id,company,role,status,next_at::text AS "nextAt",updated_at::text AS "updatedAt",
      jsonb_build_object('progress',tracking->'progress','deadlineOn',tracking->'deadlineOn','appliedAt',tracking->'appliedAt',
      'assessmentAt',tracking->'assessmentAt','writtenAt',tracking->'writtenAt','firstInterviewAt',tracking->'firstInterviewAt',
      'secondInterviewAt',tracking->'secondInterviewAt','hrInterviewAt',tracking->'hrInterviewAt') AS tracking
      FROM job_assistant.applications WHERE owner=$1 AND status<>'closed'`, [owner]),
    settings.jobs ? new CatalogWatchStore(pool).read(owner, changes, favorites) : null,
  ])
  const current = [...(catalog ? jobAlerts(catalog, changes, favorites) : []), ...agenda(schedule.rows, settings, Date.now())]
  const items = current.map(item => ({ ...item, read: read.has(item.id) }))
    .sort((a,b) => Number(a.read)-Number(b.read)).slice(0,500)
  return { settings, items }
}
