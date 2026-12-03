<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { ArrowUpRight } from '@lucide/vue'
import { taskKindLabels, taskStatusLabels, type TaskSummary, type HistoryPage } from '../../../shared/workspace-history'
import { api, errorMessage } from '../lib/api'
import { formatDate } from '../lib/format'
const props = defineProps<{ refreshKey: number }>()
const kind = ref<TaskSummary['kind'] | ''>(''), items = ref<TaskSummary[]>([]), next = ref<string | null>(null)
const busy = ref(false), error = ref(''), moreFailed = ref(false)
let request: AbortController | undefined
async function load(append = false) {
  if (append && (!next.value || busy.value)) return
  request?.abort()
  const controller = new AbortController(); request = controller
  if (!append) { items.value = []; next.value = null }
  busy.value = true; error.value = ''; moreFailed.value = append
  const query = new URLSearchParams({ limit: '8' })
  if (kind.value) query.set('kind', kind.value)
  if (append && next.value) query.set('beforeId', next.value)
  try {
    const page = await api<HistoryPage<TaskSummary>>('/api/ai/tasks?' + query, { signal: controller.signal })
    if (controller.signal.aborted) return
    const seen = new Set(items.value.map(item => item.id))
    items.value = [...items.value, ...page.items.filter(item => !seen.has(item.id))]; next.value = page.nextCursor
  } catch (cause) { if (!controller.signal.aborted) error.value = errorMessage(cause) }
  finally { if (!controller.signal.aborted) busy.value = false }
}
function destination(task: TaskSummary) {
  const path = task.kind === 'rewrite' ? '/rewrite' : task.kind === 'chat' ? '/assistant' : '/interview'
  return { path, query: { task: task.id, ...(task.sessionId ? { session: task.sessionId } : {}) } }
}
watch([kind, () => props.refreshKey], () => load())
onMounted(() => load()); onUnmounted(() => request?.abort())
</script>
<template>
  <section class="task-history" aria-labelledby="recent-tasks">
    <div class="section-heading"><h2 id="recent-tasks">继续最近任务</h2><select v-model="kind" aria-label="筛选任务类型"><option value="">全部任务</option><option v-for="(label, value) in taskKindLabels" :key="value" :value="value">{{ label }}</option></select></div>
    <RouterLink v-for="item in items" :key="item.id" :to="destination(item)" class="history-item"><div><strong>{{ item.title || taskKindLabels[item.kind] }}</strong><small>{{ taskKindLabels[item.kind] }} · {{ formatDate(item.createdAt) }}</small></div><span>{{ taskStatusLabels[item.status] }}</span><ArrowUpRight :size="16"/></RouterLink>
    <p v-if="busy" role="status" class="fine-print">正在读取任务…</p>
    <p v-else-if="error" role="alert" class="error">{{ error }} <button class="text-button" @click="load(moreFailed)">重试</button></p>
    <p v-else-if="!items.length" class="fine-print">{{ kind ? '还没有这类任务。' : '发起问答、改写或面试后，可以从这里继续。' }}</p>
    <button v-else-if="next" class="text-button" @click="load(true)">加载更早的任务</button>
  </section>
</template>
<style scoped>
.task-history{margin-top:2rem}.task-history select{min-height:2.75rem;font:inherit;background:var(--surface);border:1px solid var(--line);border-radius:7px;padding:.4rem .8rem}.history-item{padding:1rem 0;display:flex;align-items:center;gap:.85rem;border-bottom:1px solid var(--line)}.history-item div{flex:1;min-width:0}.history-item strong{font-size:var(--text-body);font-weight:500;overflow-wrap:anywhere}.history-item small,.history-item span{color:var(--muted);font-size:var(--text-secondary)}.history-item small{display:block;margin-top:.25rem}.history-item svg{color:var(--primary)}
</style>
