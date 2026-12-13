import { watch } from 'vue'
import { auth } from './auth'

const owner = () => auth.user ? `${auth.user.tenantId}:${auth.user.id}` : ''
let pending: { id: string; message: string; owner: string } | undefined
watch(owner, () => { pending = undefined }, { flush: 'sync' })

// Keep private text out of the URL, browser history and persistent storage.
export function stashIntent(message: string): string {
  const id = crypto.randomUUID()
  if (owner()) pending = { id, message, owner: owner() }
  return id
}

export function takeIntent(id: string): string | undefined {
  if (!pending || id !== pending.id || pending.owner !== owner()) return
  const { message } = pending
  pending = undefined
  return message
}
