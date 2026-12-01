import { reactive } from 'vue'
import type { User } from '../../../shared/contracts'
import { api, setScopeReader } from './api'

export const auth = reactive<{ user: User | null; checked: boolean; loading: boolean }>({ user: null, checked: false, loading: false })
setScopeReader(() => auth.user ? `${auth.user.tenantId}:${auth.user.id}` : '')
let generation = 0
let pending: Promise<void> | null = null
export const authChannel = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('next-chapter-auth') : null

export function setUser(user: User | null, notify = true) {
  const changed = auth.checked && (auth.user?.id !== user?.id || auth.user?.tenantId !== user?.tenantId)
  generation++
  auth.user = user; auth.checked = true
  if (notify && changed) authChannel?.postMessage('account-changed')
}
export async function ensureAuth(): Promise<void> {
  if (auth.checked) return
  if (pending) return pending
  auth.loading = true
  const current = generation
  pending = api<{ user: User | null }>('/api/auth/me')
    .then(result => { if (current === generation) setUser(result.user) })
    .finally(() => { auth.loading = false; pending = null })
  return pending
}
