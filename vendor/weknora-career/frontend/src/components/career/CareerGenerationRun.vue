<script setup lang="ts">
import {jsonSnapshot} from '../../views/career/state'
import { onBeforeUnmount, onMounted, reactive, watch } from 'vue'
import type { CareerGenerationRun } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
import { careerGenerationRunClient } from '../../api/careerGeneration'
import { activeGenerationRun, createGenerationRunMonitor, initialGenerationRunState } from './generationRun'
const props = defineProps<{ runId: string; scopeKey: string; scope: CareerScopeGuard }>()
const emit = defineEmits<{ state: [run: CareerGenerationRun | null];sourceUnavailable:[number] }>()
const state = reactive(initialGenerationRunState())
let control = createGenerationRunMonitor(state, careerGenerationRunClient(props.scope), props.scope,status=>emit('sourceUnavailable',status))
watch(() => state.run, run => emit('state', run ? jsonSnapshot(run) : null), { flush: 'sync' })
let timer: ReturnType<typeof setInterval> | undefined
watch(() => [props.runId, props.scopeKey, props.scope], () => { control.invalidate(); control = createGenerationRunMonitor(state, careerGenerationRunClient(props.scope), props.scope,status=>emit('sourceUnavailable',status)); void control.start(props.runId) }, { flush: 'sync' })
onMounted(() => { void control.start(props.runId); timer = setInterval(() => { void control.tick() }, 3000) })
onBeforeUnmount(() => { if (timer) clearInterval(timer); control.invalidate() })
function cancel() { if (window.confirm('取消只停止本地后续处理，不能撤回已送达资料、保证服务商停止执行或退费。确认请求取消？')) void control.cancel() }
const labels = { queued: '已排队（不代表模型已执行）', running: '处理中', succeeded: '已生成建议（尚未接受或应用）', failed: '失败', cancelled: '已取消本地后续处理', timed_out: '超时', unknown: '远端执行结果未知' }
</script>
<template>
  <section aria-labelledby="generation-run-title">
    <h2 id="generation-run-title">生成任务状态</h2>
    <p>这里查看已有任务，不创建新任务；后台仍可按原授权继续处理。刷新状态可能触发服务端状态维护，不代表新增发送许可。离开页面会停止本页轮询，不会自动取消任务。</p>
    <p v-if="state.busy" role="status">正在核对任务状态…</p><p v-if="state.message" role="status">{{ state.message }}</p>
    <button type="button" :disabled="state.busy" @click="control.read">刷新状态</button>
    <article v-if="state.run">
      <dl><dt>操作</dt><dd>{{ state.run.operation==='rewrite'?'逐项文字改写':'完整块排序' }}</dd><dt>任务</dt><dd>{{ state.run.id }}</dd><dt>编排 / 边界修订</dt><dd>{{ state.run.composition_id }} / {{ state.run.boundary_revision }}</dd><dt>状态</dt><dd>{{ labels[state.run.status] }}</dd><dt>截止时间</dt><dd>{{ state.run.deadline_at }}</dd></dl>
      <p v-if="state.run.delivery_may_have_occurred || state.run.status === 'unknown'">资料可能已送达服务商并产生费用。取消、超时或关闭页面均不能保证远端撤回或退费。</p>
      <p v-if="state.run.has_proposal">服务端已有建议；本视图不应用建议，不改动简历或原文。</p>
      <button v-if="activeGenerationRun(state.run)" type="button" :disabled="state.busy || state.cancelUncertain" @click="cancel">请求取消本地任务</button>
    </article>
  </section>
</template>
