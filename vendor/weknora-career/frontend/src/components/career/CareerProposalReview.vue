<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, watch } from 'vue'
import type { CareerScopeGuard } from '../../views/career/scope'
import type { CareerProposalStatus } from '../../types/careerProposal'
import CareerApprovedExport from './CareerApprovedExport.vue'
import { careerProposalClient } from '../../api/careerProposal'
import { createProposalReview, initialProposalState } from './proposalReview'
const props = defineProps<{ runId: string; scopeKey: string; scope: CareerScopeGuard; revision?: number }>()
const emit = defineEmits<{ blocking: [value: boolean]; dirty: [value: boolean]; 'source-unavailable': [status: number];recovery:[{run_id:string;revision:number;key:string}|null] }>()
const state = reactive(initialProposalState())
let control = createProposalReview(state, careerProposalClient(props.scope), props.scope,undefined,status=>emit('source-unavailable',status))
watch(() => state.busy || state.approvalUncertain, value => emit('blocking', value), { flush: 'sync' })
watch(()=>state.opaqueApproval,v=>emit('recovery',v?{...v}:null),{deep:true,flush:'sync'})
watch(() => state.dirty, value => emit('dirty', value), { flush: 'sync' })
let timer: ReturnType<typeof setInterval> | undefined
watch(() => [props.runId, props.scopeKey, props.scope, props.revision], () => { control.invalidate(); control = createProposalReview(state, careerProposalClient(props.scope), props.scope,undefined,status=>emit('source-unavailable',status)); void control.load(props.runId, props.revision) }, { flush: 'sync' })
onMounted(() => { void control.load(props.runId, props.revision); timer = setInterval(() => { if (!props.scope.ensureCurrent()) control.invalidate() }, 500) })
onBeforeUnmount(() => { if (timer) clearInterval(timer); control.invalidate() })
const before = computed(() => state.view?.before_order.map(id => state.view!.groups.find(g => g.id === id)!) ?? [])
const after = computed(() => state.view?.after_order.map(id => state.view!.groups.find(g => g.id === id)!) ?? [])
function change(id: string, event: Event) { control.decide(id, (event.target as HTMLSelectElement).value as CareerProposalStatus) }
function confirm(event: Event) { control.confirm((event.target as HTMLInputElement).checked) }
function refresh() { if (!state.dirty || window.confirm('刷新会放弃本地未保存选择，按服务端最新审阅重新核对。继续？')) void control.load(props.runId, props.revision) }
</script>
<template>
 <section aria-labelledby="proposal-review-title">
  <h3 id="proposal-review-title">完整经历块排序建议</h3>
  <p>只调整人工确认完整块的顺序，不改正文、不新增经历，也不是完整简历。接受单个块可能没有实际移动；请核对保存后服务端给出的实际顺序。</p>
  <button type="button" :disabled="state.busy || state.approvalUncertain" @click="refresh">刷新审阅（重新核对）</button>
  <p v-if="state.busy" role="status">正在处理审阅…</p><p v-if="state.message" role="status">{{ state.message }}</p>
  <p v-if="state.opaqueApproval">原批准运行 {{ state.opaqueApproval.run_id }} · 审阅 r{{ state.opaqueApproval.revision }}，私人正文已清除；请保留原标识核对历史，不自动重新批准。</p>
  <template v-if="state.view">
   <p>编排 {{ state.view.composition_id }} · 边界 r{{ state.view.boundary_revision }} · 审阅 r{{ state.view.review.revision }}{{ state.historical ? '（历史只读）' : '' }}</p>
   <p v-if="state.view.stale" role="alert">来源或边界已变化，此建议不可批准。不会自动迁移到新资料。</p>
   <p v-if="state.dirty">以下顺序仍是上次保存后的服务端预览。请先保存当前选择，再核对新的实际顺序。</p>
   <div class="proposal-orders">
    <section><h4>原始完整块顺序</h4><ol><li v-for="group in before" :key="group.id"><strong>{{ group.id }}</strong><ul><li v-for="member in group.members" :key="member.id">{{ member.field }}：{{ member.value }}</li></ul></li></ol></section>
    <section><h4>已保存选择对应的实际顺序</h4><ol><li v-for="group in after" :key="group.id"><strong>{{ group.id }}</strong><ul><li v-for="member in group.members" :key="member.id">{{ member.field }}：{{ member.value }}</li></ul></li></ol></section>
   </div>
   <h4>逐块选择</h4>
   <label v-for="decision in state.decisions" :key="decision.block_id">{{ decision.block_id }}<select :value="decision.status" :disabled="!control.editable()" @change="change(decision.block_id, $event)"><option value="pending">待决定</option><option value="accepted">接受排序建议</option><option value="rejected">拒绝排序建议</option></select></label>
   <p v-if="!state.decisions.length">没有可逐块选择的建议。不要将无建议当作文本优化完成。</p>
   <button type="button" :disabled="!control.editable() || !state.dirty" @click="control.save">保存选择并更新实际预览</button>
   <label><input type="checkbox" :checked="state.confirmed" :disabled="!control.canApprove()" @change="confirm">我已核对保存后的实际完整块顺序，同意保存此编排稿版本；这不是事实核验或完整简历验收。</label>
   <button type="button" :disabled="!control.canApprove() || !state.confirmed" @click="control.approve">保存已批准编排稿</button>
   <button v-if="state.approvalUncertain" type="button" :disabled="state.busy" @click="control.recover">用原请求核对批准结果</button>
  </template>
  <article v-if="state.approved"><h4>已批准编排稿版本</h4><p>{{ state.approved.id }} · 审阅 r{{ state.approved.review_revision }}</p><ol><li v-for="id in state.approved.block_order" :key="id">{{ id }}</li></ol><p>批准本身仅保存顺序版本，不会自动改写原文、发布、导出或调用模型。</p><CareerApprovedExport :approved-id="state.approved.id" :scope="scope" :scope-key="scopeKey" @source-unavailable="emit('source-unavailable', $event)" /></article>
 </section>
</template>
<style scoped>
.proposal-orders { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1rem; overflow-wrap: anywhere; }
@media (max-width: 760px) { .proposal-orders { grid-template-columns: 1fr; } }
</style>
