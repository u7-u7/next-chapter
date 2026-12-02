import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { createCareerScopeGuard } from './scope'

/** Latches closed until a full reload re-enters native auth/bootstrap with fresh identity. */
export function useCareerScope(onInvalidated: () => void) {
  const changed = ref(false)
  const auth = useAuthStore()
  const originalUser = auth.currentUserId
  const originalTenant = auth.effectiveTenantId
  const guard = createCareerScopeGuard(localStorage, () => { changed.value = true; onInvalidated() })
  const check = () => { guard.ensureCurrent() }
  const onStorage = (event: StorageEvent) => {
    if (event.storageArea && event.storageArea !== localStorage) return
    guard.observeStorage(event)
  }
  watch(() => [auth.currentUserId, auth.effectiveTenantId, auth.token], () => {
    if (auth.currentUserId !== originalUser || auth.effectiveTenantId !== originalTenant) guard.invalidate()
    else check()
  })
  onMounted(() => {
    check()
    window.addEventListener('storage', onStorage)
    window.addEventListener('focus', check)
    document.addEventListener?.('visibilitychange', check)
  })
  onUnmounted(() => {
    guard.dispose()
    window.removeEventListener('storage', onStorage)
    window.removeEventListener('focus', check)
    document.removeEventListener?.('visibilitychange', check)
  })
  return { guard, changed, reload: () => window.location.reload() }
}
