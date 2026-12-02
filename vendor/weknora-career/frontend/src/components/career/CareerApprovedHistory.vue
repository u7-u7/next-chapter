<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, watch } from 'vue'
import type { CareerScopeGuard } from '../../views/career/scope'
import { getCareerApprovedVersion, listCareerApprovedVersions } from '../../api/careerProposal'
import { documentTime } from '../../views/career/documents'
import { createApprovedHistory, initialApprovedHistory } from './approvedHistory'
import CareerApprovedExport from './CareerApprovedExport.vue'
import CareerRewriteApprovedText from './CareerRewriteApprovedText.vue'
const props = defineProps<{ compositionId: string; scopeKey: string; scope: CareerScopeGuard;operation?:'rewrite' }>()
const emit = defineEmits<{ 'source-unavailable': [status: number] }>()
const state = reactive(initialApprovedHistory())
function makeControl() { return createApprovedHistory(state, props.scope, { list: (id, offset, signal) => listCareerApprovedVersions(props.scope, id, offset, signal,props.operation), get: (id, signal) => getCareerApprovedVersion(props.scope, id, signal,props.operation) }, status => emit('source-unavailable', status),props.operation??'') }
function sourceUnavailable(status: number) { control.clear(); emit('source-unavailable', status) }
let control = makeControl(), timer: ReturnType<typeof setInterval> | undefined
watch(() => [props.compositionId, props.scopeKey, props.scope,props.operation], () => { control.clear(); control = makeControl(); void control.start(props.compositionId) }, { flush: 'sync' })
onMounted(() => { void control.start(props.compositionId); timer = setInterval(() => { if (!props.scope.ensureCurrent()) control.clear() }, 500) })
onBeforeUnmount(() => { if (timer) clearInterval(timer); control.clear() })
</script>
<template>
 <section :aria-labelledby="`approved-history-${operation||'order'}`">
  <h3 :id="`approved-history-${operation||'order'}`">{{ operation==='rewrite'?'已批准文字改写稿历史':'已确认内容编排稿历史' }}</h3>
  <p>仅查看当前编排的不可变批准版本。旧版本不会自动替换为最新来源或最新顺序；这不是完整简历。</p>
  <button type="button" :disabled="state.loading" @click="control.list()">刷新批准历史</button>
  <p v-if="state.loading" role="status">正在读取历史…</p><p v-if="state.listError" role="alert">{{ state.listError }}</p>
  <p v-if="!state.loading && !state.listError && !state.rows.length">当前页没有批准版本。</p>
  <p>本页 {{ state.rows.length ? state.offset + 1 : 0 }}—{{ state.rows.length ? state.offset + state.rows.length : 0 }} 条 / 上次读取总数 {{ state.total }} 条（每页最多 20 条）</p>
  <ul><li v-for="row in state.rows" :key="row.id"><button type="button" :disabled="state.loading || !!state.listError" @click="control.select(row.id)">{{ row.id }} · 边界 r{{ row.boundary_revision }} · 审阅 r{{ row.review_revision }} · {{ documentTime(row.created_at) }}</button></li></ul>
  <button type="button" :disabled="state.loading || state.offset === 0" @click="control.list(Math.max(0, state.offset - 20))">上一页</button>
  <button type="button" :disabled="state.loading || state.offset + state.rows.length >= state.total || state.offset + 20 > 10000" @click="control.list(state.offset + 20)">下一页</button>
  <p v-if="state.detailLoading" role="status">正在核对所选版本…</p><p v-if="state.detailError" role="alert">{{ state.detailError }}</p>
  <button v-if="state.selectedId" type="button" :disabled="state.loading || state.detailLoading || !!state.listError" @click="control.select(state.selectedId)">重新读取所选版本</button>
  <article v-if="state.detail && state.detail.id === state.selectedId">
   <h4>固定版本元数据预览</h4><p>{{ state.detail.id }} · {{ documentTime(state.detail.created_at) }}</p>
   <p>边界 r{{ state.detail.boundary_revision }} · 审阅 r{{ state.detail.review_revision }}</p>
   <p v-if="!state.detailFresh || state.listError">这是先前读取的元数据，尚未重新核对，不能据此下载。</p>
   <details><summary>固定来源版本与完整块顺序（不是正文预览）</summary><pre>{{ JSON.stringify(state.detail.basis, null, 2) }}</pre><ol><li v-for="id in state.detail.block_order" :key="id">{{ id }}</li></ol></details>
   <CareerApprovedExport v-if="!operation && state.detailFresh && !state.loading && !state.detailLoading && !state.listError && !state.detailError" :approved-id="state.detail.id" :scope="scope" :scope-key="scopeKey" @source-unavailable="sourceUnavailable" />
   <CareerRewriteApprovedText v-if="operation==='rewrite'&&state.detailFresh&&!state.loading&&!state.detailLoading&&!state.listError&&!state.detailError" :version="state.detail" :scope="scope" :scope-key="scopeKey" @source-unavailable="sourceUnavailable"/>
  </article>
 </section>
</template>
<style scoped>
pre { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
