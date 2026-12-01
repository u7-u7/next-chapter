import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { Task } from '../../../shared/contracts'
import { api, errorMessage } from './api'

export function useTask(kinds: Task['kind'][]) {
  const route = useRoute(), router = useRouter()
  const task = ref<Task | null>(null), submitting = ref(false), cancelling = ref(false), error = ref(''), reading = ref(false)
  const active = computed(() => task.value?.status === 'queued' || task.value?.status === 'running')
  let alive = true, cycle = 0, timer: ReturnType<typeof setTimeout> | undefined, controller: AbortController | undefined
  let intent = { signature: '', key: '' }
  function stopRead() { cycle++; if (timer) clearTimeout(timer); timer = undefined; controller?.abort(); controller = undefined }
  function schedule() { if (alive && active.value) timer = setTimeout(() => { void refresh() }, 800) }
  async function refresh(id = task.value?.id) {
    if (!id || !alive) return
    stopRead(); const current = cycle; controller = new AbortController(); reading.value = true; error.value = ''
    try {
      const result = await api<Task>(`/api/ai/tasks/${encodeURIComponent(id)}`, { signal: controller.signal })
      if (!alive || current !== cycle) return
      if (!kinds.includes(result.kind)) { error.value = '这条任务属于其他工作流程，请返回对应页面查看。'; return }
      task.value = result; schedule()
    } catch (cause) { if (alive && current === cycle) error.value = errorMessage(cause) }
    finally { if (alive && current === cycle) reading.value = false }
  }
  async function start(body: { kind: Task['kind']; message: string; documentIds: string[]; sessionId?: string; expectedPreferencesRevision: number; expectedProviderRevision: number }): Promise<Task | null> {
    if (submitting.value || active.value || !alive) return null
    const signature = JSON.stringify(body)
    if (intent.signature !== signature) intent = { signature, key: crypto.randomUUID() }
    stopRead(); submitting.value = true; error.value = ''; const current = cycle
    try {
      const result = await api<Task>('/api/ai/tasks', { method: 'POST', body: JSON.stringify({ ...body, idempotencyKey: intent.key }) })
      if (!alive || current !== cycle) return null
      task.value = result; intent = { signature: '', key: '' }
      await router.replace({ query: { ...route.query, task: result.id } })
      schedule(); return result
    } catch (cause) { if (alive && current === cycle) error.value = errorMessage(cause); return null }
    finally { if (alive && current === cycle) submitting.value = false }
  }
  async function cancel() {
    if (!task.value || !active.value || cancelling.value) return
    cancelling.value = true; error.value = ''
    try {
      const result = await api<Task>(`/api/ai/tasks/${encodeURIComponent(task.value.id)}/cancel`, { method: 'POST' })
      if (alive) { stopRead(); task.value = result; schedule() }
    } catch (cause) { if (alive) error.value = errorMessage(cause) }
    finally { if (alive) cancelling.value = false }
  }
  function clear() { stopRead(); task.value = null; error.value = ''; reading.value = false }
  onMounted(() => { if (typeof route.query.task === 'string') void refresh(route.query.task) })
  onUnmounted(() => { alive = false; stopRead() })
  return { task, submitting, cancelling, error, reading, active, refresh, start, cancel, clear }
}
