<script setup lang="ts">
import { computed } from 'vue'
import { LoaderCircle, StopCircle, RefreshCw, Check, AlertCircle } from '@lucide/vue'
import type { Task } from '../../../shared/contracts'
const props = defineProps<{ task: Task | null; backgroundTask?: Task | null; error?: string; reading?: boolean; cancelling?: boolean; hideOutput?: boolean; retryable?: boolean }>()
defineEmits<{ cancel: []; refresh: []; openBackground: [] }>()
const active = computed(() => props.task?.status === 'queued' || props.task?.status === 'running')
const labels: Record<Task['status'], string> = { queued: '正在排队', running: '正在思考', succeeded: '已完成', failed: '生成未完成', cancelled: '已取消', interrupted: '任务已中断' }
</script>
<template>
  <section v-if="task || error || backgroundTask" class="task-panel" aria-live="polite">
    <p v-if="backgroundTask" class="notice">刚才提交的任务已有记录，切换查看不会重新生成。<button class="text-button" @click="$emit('openBackground')">查看刚才提交的任务</button></p>
    <div v-if="task" class="task-toolbar"><span class="task-status"><LoaderCircle v-if="active" class="spin" :size="16"/><Check v-else-if="task.status === 'succeeded'" :size="16"/><AlertCircle v-else :size="16"/>{{ labels[task.status] }}</span><span v-if="task.usage" class="task-usage">本次 {{ task.usage.total.toLocaleString() }} tokens · 输入 {{ task.usage.input.toLocaleString() }} · 输出 {{ task.usage.output.toLocaleString() }}</span><button v-if="active" class="button subtle small" :disabled="cancelling" @click="$emit('cancel')"><StopCircle :size="14"/>{{ cancelling ? '正在取消' : '停止生成' }}</button><button v-else class="icon-button" aria-label="刷新任务状态" :disabled="reading" @click="$emit('refresh')"><RefreshCw :size="15"/></button></div>
    <p v-if="error" class="error" role="alert">{{ error }}<button v-if="task || retryable" class="text-button" :disabled="reading" @click="$emit('refresh')">继续读取任务</button></p>
    <p v-if="task?.error" class="error" role="alert">{{ task.error }}</p>
    <pre v-if="task?.output && !hideOutput" class="response-text">{{ task.output }}</pre><p v-else-if="active && !hideOutput" class="muted task-wait">正在整理你的问题与资料…</p>
    <details v-if="task?.citations.length" class="citations"><summary>本次参考的资料 · {{ task.citations.length }}</summary><article v-for="(citation, index) in task.citations" :key="citation.id || index"><strong>{{ citation.title || `来源 ${index + 1}` }}</strong><p>{{ citation.text }}</p></article></details>
    <p v-if="active" class="fine-print">离开页面不会自动取消任务；当前地址可用于回来继续查看。</p>
  </section>
</template>
<style scoped>
.task-panel { border: 1px solid var(--line); border-radius: 12px; background: var(--surface); padding: 20px 24px; margin-top: 22px; }.task-toolbar { display:flex;gap:12px;align-items:center;flex-wrap:wrap; }.task-status { display:flex;align-items:center;gap:8px;font-size:var(--text-secondary);color:var(--primary); }.task-usage { color:var(--muted);font-size:var(--text-caption);margin-left:auto; }.task-toolbar .button,.task-toolbar .icon-button { margin-left:auto; }.task-usage + .button,.task-usage + .icon-button {margin-left:0}.response-text {margin-top:20px}.task-wait {font-size:var(--text-body);margin:24px 0}.citations {margin-top:20px;color:var(--muted);font-size:var(--text-secondary)}.citations summary{cursor:pointer}.citations article{padding:12px 0;border-bottom:1px solid var(--line)}.citations p{white-space:pre-wrap;overflow-wrap:anywhere;font-size:var(--text-body);max-height:220px;overflow:auto;max-inline-size: var(--reading-max)}.fine-print{margin-bottom:0}
@media(max-width:600px){.task-panel{padding:17px}}
</style>
