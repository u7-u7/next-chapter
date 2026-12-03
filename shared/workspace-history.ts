import type { Session, Task } from './contracts.js'

export type SessionSummary = Pick<Session, 'id' | 'kind' | 'title' | 'updatedAt'>
export interface TaskSummary {
  id: string
  kind: Task['kind']
  status: Task['status']
  sessionId: string | null
  title: string
  createdAt: string
}
export interface HistoryPage<T> { items: T[]; nextCursor: string | null }
export const taskKindLabels = { chat: '求职问答', rewrite: '简历优化', interview: '模拟面试', review: '面试复盘' } as const
export const taskStatusLabels = { queued: '排队中', running: '生成中', succeeded: '已完成', failed: '未完成', cancelled: '已取消', interrupted: '已中断' } as const
