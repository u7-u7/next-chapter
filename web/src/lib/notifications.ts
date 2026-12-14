import { api } from './api'

const scope = '/notifications/'
const devices = '/api/notifications/devices'
export const supportsPush = window.isSecureContext && 'Notification' in window &&
  'serviceWorker' in navigator && 'PushManager' in window && !!crypto.subtle

async function deviceId(subscription: PushSubscription) {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(subscription.endpoint))
  return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
}

async function subscriptionHere() {
  if (!supportsPush) return
  const registration = await navigator.serviceWorker.getRegistration(scope)
  if (registration?.scope !== new URL(scope, location.origin).href) return
  return (await registration.pushManager.getSubscription()) ?? undefined
}

export async function currentDevice() {
  const subscription = await subscriptionHere()
  return subscription ? deviceId(subscription) : ''
}

// navigator.serviceWorker.ready would wait for the *current page's* worker.
// Deliberately keep both the main page and the offline editor outside this scope.
async function registerWorker() {
  const registration = await navigator.serviceWorker.register('/notice-worker.js', { scope })
  const worker = registration.installing ?? registration.waiting
  if (!registration.active && worker) await waitForActivation(worker)
  return registration
}

function waitForActivation(worker: ServiceWorker) {
  return new Promise<void>((resolve, reject) => {
    const timer = window.setTimeout(() => finish(false), 15000)
    function finish(ok: boolean) {
      clearTimeout(timer)
      worker.removeEventListener('statechange', check)
      if (ok) resolve()
      else reject(new Error('Worker unavailable'))
    }
    function check() {
      if (worker.state === 'activated') finish(true)
      else if (worker.state === 'redundant') finish(false)
    }
    worker.addEventListener('statechange', check)
    check()
  })
}

export async function enablePush(publicKey: string, signal: AbortSignal) {
  if (await Notification.requestPermission() !== 'granted') return ''
  signal.throwIfAborted()
  const registration = await registerWorker()
  const prior = await registration.pushManager.getSubscription()
  signal.throwIfAborted()
  // A previous account or installation may have used this browser.
  if (prior) await prior.unsubscribe()
  signal.throwIfAborted()
  const key = Uint8Array.from(atob(publicKey.replace(/-/g, '+').replace(/_/g, '/')), char => char.charCodeAt(0))
  const subscription = await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key })
  try {
    signal.throwIfAborted()
    const result = await api<{ id: string }>(devices, { method: 'POST', body: JSON.stringify(subscription.toJSON()), signal })
    return result.id
  } catch (cause) {
    await subscription.unsubscribe().catch(() => false)
    throw cause
  }
}

export async function removeDevice(id: string, signal: AbortSignal) {
  await api(devices + '/' + encodeURIComponent(id), { method: 'DELETE', signal })
  const subscription = await subscriptionHere().catch(() => undefined)
  if (subscription && await deviceId(subscription) === id) await subscription.unsubscribe()
}

export async function clearPushOnLogout() {
  const subscription = await subscriptionHere()
  if (!subscription) return
  const id = await deviceId(subscription)
  await Promise.allSettled([
    subscription.unsubscribe(),
    api(devices + '/' + id, { method: 'DELETE', signal: AbortSignal.timeout(3000) }),
  ])
}
