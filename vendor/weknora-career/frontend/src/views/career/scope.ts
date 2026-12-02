/** Client intent guard only. The server remains authoritative for authentication/ownership.
 * JWT claims are decoded, NOT verified, solely to detect changes in request identity.
 * No credentials or user information are logged, persisted or added to request bodies.
 */
type StorageReader = Pick<Storage, 'getItem'>
type TokenIdentity = { user: string; tenant: string | null }
type ScopeIdentity = { user: string; homeTenant: string | null; tokenTenant: string | null; effectiveTenant: string; key: string }
const identityKeys = new Set(['weknora_token', 'weknora_user', 'weknora_tenant', 'weknora_selected_tenant_id'])
function tenantId(value: unknown): string | null {
  if (typeof value === 'number') return Number.isSafeInteger(value) && value > 0 ? String(value) : null
  if (typeof value !== 'string' || !/^\d+$/.test(value)) return null
  const normalized = value.replace(/^0+/, '')
  return normalized || null
}
function object(value: string | null): Record<string, unknown> | null {
  if (!value) return null
  try { const parsed: unknown = JSON.parse(value); return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed as Record<string, unknown> : null }
  catch { return null }
}
function tokenIdentity(token: string | null): TokenIdentity | null {
  if (!token) return null
  try {
    const parts = token.split('.')
    if (parts.length !== 3 || !parts[1]) return null
    const payload = parts[1].replace(/-/g, '+').replace(/_/g, '/')
    const claims = object(atob(payload.padEnd(Math.ceil(payload.length / 4) * 4, '=')))
    // Native legacy access tokens may omit type/tenant; refresh/ticket tokens are never accepted here.
    if (!claims || (claims.type !== undefined && claims.type !== 'access') || typeof claims.user_id !== 'string' || !claims.user_id) return null
    return { user: claims.user_id, tenant: tenantId(claims.tenant_id) }
  } catch { return null }
}
function readScope(storage: StorageReader): ScopeIdentity | null {
  try {
    const user = object(storage.getItem('weknora_user'))
    const tenant = object(storage.getItem('weknora_tenant'))
    const token = tokenIdentity(storage.getItem('weknora_token'))
    const selectedRaw = storage.getItem('weknora_selected_tenant_id')
    const selected = selectedRaw === null ? null : tenantId(selectedRaw)
    const homeRaw = user?.tenant_id
    const homeTenant = tenantId(homeRaw)
    const missingHome = homeRaw == null || homeRaw === '' || homeRaw === 0
    const storedTenant = tenantId(tenant?.id)
    if (!user || typeof user.id !== 'string' || !token || token.user !== user.id || (!homeTenant && !missingHome) || !storedTenant || (selectedRaw !== null && !selected)) return null
    const tokenTenant = token.tenant || homeTenant
    const effectiveTenant = selected || tokenTenant
    if (!effectiveTenant) return null
    return { user: user.id, homeTenant, tokenTenant, effectiveTenant, key: JSON.stringify([user.id, homeTenant, storedTenant, tokenTenant, effectiveTenant]) }
  } catch { return null }
}
function storageIdentity(key: string, value: string | null): string | null {
  if (key === 'weknora_token') { const token = tokenIdentity(value); return token ? JSON.stringify(token) : null }
  if (key === 'weknora_selected_tenant_id') return value === null ? 'default' : tenantId(value)
  const parsed = object(value)
  if (key === 'weknora_user') return parsed && typeof parsed.id === 'string' ? JSON.stringify([parsed.id, tenantId(parsed.tenant_id)]) : null
  return tenantId(parsed?.id)
}
export class CareerScopeChangedError extends Error {
  constructor() { super('Career identity or workspace changed; reload required'); this.name = 'CareerScopeChangedError' }
}
export interface CareerScopeGuard {
  ensureCurrent(): boolean
  assertCurrent(): void
  assertRequest(authorization: unknown, tenantHeader: unknown): void
  observeStorage(event: Pick<StorageEvent, 'key' | 'oldValue' | 'newValue'>): void
  invalidate(): void
  dispose(): void
}
export function createCareerScopeGuard(storage: StorageReader, onInvalidated: () => void): CareerScopeGuard {
  const initial = readScope(storage)
  let invalidated = false
  let disposed = false
  function invalidate() { if (!invalidated && !disposed) { invalidated = true; onInvalidated() } }
  function ensureCurrent() {
    if (disposed || invalidated) return false
    if (!initial || readScope(storage)?.key !== initial.key) { invalidate(); return false }
    return true
  }
  function assertCurrent() { if (!ensureCurrent()) throw new CareerScopeChangedError() }
  return {
    ensureCurrent, assertCurrent, invalidate,
    assertRequest(authorization, tenantHeader) {
      assertCurrent()
      const token = typeof authorization === 'string' && authorization.startsWith('Bearer ') ? tokenIdentity(authorization.slice(7)) : null
      const selected = tenantHeader == null || tenantHeader === '' ? null : tenantId(tenantHeader)
      const tokenTenant = token?.tenant || initial!.homeTenant
      // Runs after native axios interceptors, including auth-refresh replay. A request
      // may never borrow a new account/workspace's credentials for an old draft.
      if (!token || token.user !== initial!.user || tokenTenant !== initial!.tokenTenant || (tenantHeader != null && tenantHeader !== '' && !selected) || (selected || tokenTenant) !== initial!.effectiveTenant) {
        invalidate(); throw new CareerScopeChangedError()
      }
    },
    observeStorage(event) {
      if (event.key === null) { invalidate(); return }
      if (!identityKeys.has(event.key)) return
      // Check the event transition too: A → B → A must not revive an old draft
      // just because the current storage has returned to A before event delivery.
      if (storageIdentity(event.key, event.oldValue) !== storageIdentity(event.key, event.newValue)) invalidate()
      else ensureCurrent()
    },
    dispose() { disposed = true },
  }
}
