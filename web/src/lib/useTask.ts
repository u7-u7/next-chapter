import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { Task } from '../../../shared/contracts'
import { api, errorMessage } from './api'

export interface ConfirmedScope { sourceMode: 'excerpts' | 'full'; maskContacts: boolean; previewDigest: string }

export function useTask(kinds: Task['kind'][]) {
  const route = useRoute(), router = useRouter()
  const task = ref<Task | null>(null), submitting = ref(false), cancelling = ref(false), error = ref(''), reading = ref(false)
  const requestedId = ref<string>(), backgroundTask = ref<Task | null>(null)
  const retryable = computed(() => !!requestedId.value)
  const active = computed(() => task.value?.status === 'queued' || task.value?.status === 'running')
  let alive = true, cycle = 0, timer: ReturnType<typeof setTimeout> | undefined, controller: AbortController | undefined
  let intent = { signature: '', key: '' }
  function stopRead() { cycle++; if (timer) clearTimeout(timer); timer = undefined; controller?.abort(); controller = undefined }
  function schedule() { if (alive && active.value) timer = setTimeout(() => { void refresh() }, 800) }
  async function refresh(id = requestedId.value ?? task.value?.id) {
    if (!id || !alive) return
    requestedId.value = id
    if (backgroundTask.value?.id === id) backgroundTask.value = null
    if (task.value?.id !== id) task.value = null
    stopRead(); const current = cycle; controller = new AbortController(); reading.value = true; error.value = ''
    try {
      const result = await api<Task>(`/api/ai/tasks/${encodeURIComponent(id)}`, { signal: controller.signal })
      if (!alive || current !== cycle) return
      if (!kinds.includes(result.kind)) { error.value = '这条任务属于其他工作流程，请返回对应页面查看。'; return }
      task.value = result; schedule()
    } catch (cause) { if (alive && current === cycle) error.value = errorMessage(cause) }
    finally { if (alive && current === cycle) reading.value = false }
  }
  async function start(body: Partial<ConfirmedScope> & { kind: Task['kind']; message: string; documentIds: string[]; sessionId?: string; expectedPreferencesRevision: number; expectedProviderRevision: number }): Promise<Task | null> {
    if (submitting.value || active.value || !alive) return null
    const signature = JSON.stringify(body)
    if (intent.signature !== signature) intent = { signature, key: crypto.randomUUID() }
    stopRead(); submitting.value = true; error.value = ''; const current = cycle, path = route.fullPath
    try {
      const result = await api<Task>('/api/ai/tasks', { method: 'POST', body: JSON.stringify({ ...body, idempotencyKey: intent.key }) })
      if (!alive) return null
      intent = { signature: '', key: '' }
      if (current !== cycle || route.fullPath !== path) { backgroundTask.value = result; return null }
      task.value = result; requestedId.value = result.id
      await router.replace({ query: { ...route.query, message: undefined, intent: undefined, task: result.id } })
      schedule(); return result
    } catch (cause) { if (alive && current === cycle && route.fullPath === path) error.value = errorMessage(cause); return null }
    finally { if (alive) submitting.value = false }
  }
  async function cancel() {
    if (!task.value || !active.value || cancelling.value) return
    const id = task.value.id
    const isCurrent = () => alive && task.value?.id === id && requestedId.value === id
    cancelling.value = true; error.value = ''
    try {
      const result = await api<Task>(`/api/ai/tasks/${encodeURIComponent(id)}/cancel`, { method: 'POST' })
      if (isCurrent()) { stopRead(); task.value = result; schedule() }
    } catch (cause) { if (isCurrent()) error.value = errorMessage(cause) }
    finally { if (alive) cancelling.value = false }
  }
  function clear() { stopRead(); requestedId.value = undefined; task.value = null; error.value = ''; reading.value = false }
  async function openBackgroundTask() {
    const previous = backgroundTask.value
    if (!previous) return
    await router.replace({ query: { ...route.query, task: previous.id, ...(previous.sessionId ? { session: previous.sessionId } : {}) } })
  }
  function followRoute() {
    const id = typeof route.query.task === 'string' ? route.query.task : undefined
    if (id === requestedId.value) return
    clear(); if (id) void refresh(id)
  }
  watch(() => route.query.task, followRoute)
  onMounted(followRoute)
  onUnmounted(() => { alive = false; stopRead() })
  return { task, backgroundTask, submitting, cancelling, error, reading, retryable, active, refresh, start, cancel, clear, openBackgroundTask }
}
