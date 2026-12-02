<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, watch } from 'vue'
import type { CareerScopeGuard } from '../../views/career/scope'
import { listCareerGenerationHistory } from '../../api/careerGenerationHistory'
import { createGenerationHistory, initialGenerationHistory } from './generationHistory'
import { documentTime } from '../../views/career/documents'
const props = defineProps<{ compositionId: string; currentBoundaryRevision: number; scopeKey: string; scope: CareerScopeGuard; disabled?: boolean;operation?:'rewrite' }>()
const emit = defineEmits<{ selected: [id: string] }>()
const state = reactive(initialGenerationHistory())
function makeControl() { return createGenerationHistory(state, props.scope, { list: (id, offset, signal) => listCareerGenerationHistory(props.scope, id, offset, signal,props.operation) },props.operation??'') }
let control = makeControl(), timer: ReturnType<typeof setInterval> | undefined
watch(() => [props.compositionId, props.scopeKey, props.scope,props.operation], () => { control.clear(); control = makeControl(); void control.start(props.compositionId) }, { flush: 'sync' })
onMounted(() => { void control.start(props.compositionId); timer = setInterval(() => { if (!props.scope.ensureCurrent()) control.clear() }, 500) })
onBeforeUnmount(() => { if (timer) clearInterval(timer); control.clear() })
function select(id: string) { if (!props.disabled && control.selectable(id)) emit('selected', id) }
</script>
<template>
 <section :aria-labelledby="operation==='rewrite'?'rewrite-generation-history-title':'generation-history-title'">
  <h3 :id="operation==='rewrite'?'rewrite-generation-history-title':'generation-history-title'">{{ operation==='rewrite'?'改写运行历史（只读恢复）':'生成运行历史（恢复已知任务）' }}</h3>
  <p>列表是持久化状态快照，不保证已刷新到当前终态。查看已有运行不创建新运行；后台仍按原授权处理，状态读取可能触发服务端维护。选择不会新增发送同意或选择新的发送父任务；旧边界记录不构成当前边界的发送授权。</p>
  <button type="button" :disabled="state.loading || disabled" @click="control.list()">刷新运行历史</button>
  <p v-if="state.loading" role="status">读取运行历史中…</p><p v-if="state.error" role="alert">{{ state.error }}</p>
  <p>本页 {{ state.rows.length ? state.offset + 1 : 0 }}—{{ state.rows.length ? state.offset + state.rows.length : 0 }} / 上次读取总数 {{ state.total }}（每页最多 20）</p>
  <p v-if="!state.loading && !state.error && !state.rows.length">当前页暂无运行。</p>
  <ul><li v-for="run in state.rows" :key="run.id">
   <p>{{ run.id }} · {{ run.operation==='rewrite'?'文字改写':'完整块排序' }} · 边界 r{{ run.boundary_revision }} · 状态 {{ run.status }} · {{ documentTime(run.created_at) }}</p>
   <p v-if="run.boundary_revision !== currentBoundaryRevision">此运行与当前查看的边界修订不同，只供回看；不会迁移到当前边界。</p>
   <p v-if="run.delivery_may_have_occurred || run.status === 'unknown'">可能已被服务商执行或产生费用；列表状态不表示可以安全重新发送。</p>
   <button type="button" :disabled="disabled || state.loading || !!state.error" @click="select(run.id)">查看此运行（不创建新运行）</button>
  </li></ul>
  <button type="button" :disabled="disabled || state.loading || state.offset === 0" @click="control.list(Math.max(0, state.offset - 20))">上一页</button>
  <button type="button" :disabled="disabled || state.loading || state.offset + state.rows.length >= state.total || state.offset + 20 > 10000" @click="control.list(state.offset + 20)">下一页</button>
 </section>
</template>
