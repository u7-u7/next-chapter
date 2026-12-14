export type NoticeKind = 'jobs' | 'interview' | 'followup' | 'deadline'
export interface Notice {
  id: string
  kind: NoticeKind
  title: string
  detail: string
  href: string
  read: boolean
}
export interface NoticeSettings {
  jobs: boolean
  interview: boolean
  followup: boolean
  deadline: boolean
  leadMinutes: 15 | 30 | 60 | 120 | 1440
  timeZone: string
}
export interface NoticeFeed {
  items: Notice[]
  settings: NoticeSettings
  pushKey: string
  devices: { id: string; addedAt: string; lastError: boolean }[]
}
