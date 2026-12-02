<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { careerMemoryProjectionClient } from '../../api/careerMemoryProjection'
import type { CareerScopeGuard } from '../../views/career/scope'
import type { MemoryView } from '../../types/careerMemory'
import { projectionPurposeLabels, type ProjectionPurpose } from '../../types/careerMemoryProjection'
import {memoryUsageAllowed,memoryUsageLabel,validMemoryUsagePolicy} from '../../views/career/memory'
import { projectionController, projectionState, projectionStatus } from './memoryProjection'
const props = defineProps<{ scope: CareerScopeGuard; selected: MemoryView | null; eligible: boolean; disabled: boolean; scopeChanged: boolean; accessLost: boolean }>()
const emit = defineEmits<{ privateGone: []; blocking: [boolean]; authorizationChanged: [] }>()
const state = reactive(projectionState()), purpose = ref<ProjectionPurpose>('interview_practice'), until = ref(''), finishRecoveryChoice = ref(false), now=ref(Date.now())
const control = projectionController(state, props.scope, careerMemoryProjectionClient(props.scope), () => emit('privateGone'), () => crypto.randomUUID(), () => emit('authorizationChanged'))
const cannotWrite = computed(() => props.disabled || props.scopeChanged || state.locked || state.busy || !!state.pending || !!state.pendingRevoke)
const useUntil = computed(() => { const time = Date.parse(until.value); return Number.isFinite(time) ? new Date(time).toISOString() : '' })
const nativePolicy=computed(()=>validMemoryUsagePolicy(props.selected?.usage_policy)?props.selected.usage_policy:undefined)
const nativeActive=computed(()=>!!nativePolicy.value&&Date.parse(nativePolicy.value.use_until)>now.value)
const nativeAllowed=computed(()=>!!props.selected&&memoryUsageAllowed(props.selected,purpose.value,now.value))
const validUntil = computed(() => { const time = Date.parse(useUntil.value); return nativeAllowed.value&&!!nativePolicy.value&&time>now.value&&time<=now.value+720*3600000&&time<=Date.parse(nativePolicy.value.use_until) })
function defaultUntil() { const limit=nativePolicy.value?Date.parse(nativePolicy.value.use_until):Infinity;const time = new Date(Math.min(Date.now()+24*3600000,limit)); until.value = new Date(time.getTime() - time.getTimezoneOffset() * 60000).toISOString().slice(0, 16) }
async function preview() { if (!props.selected || !props.eligible || !nativeAllowed.value || cannotWrite.value || !validUntil.value) return; await control.issue({ memory_id: props.selected.id, expected_revision: props.selected.revision, purpose: purpose.value, use_until: useUntil.value }) }
watch(()=>[props.selected?.id,props.selected?.revision,JSON.stringify(props.selected?.usage_policy)],defaultUntil,{flush:'sync'})
watch(() => [props.selected?.id, props.selected?.revision, props.selected?.status, props.selected?.content, JSON.stringify(props.selected?.source_state),JSON.stringify(props.selected?.usage_policy), props.eligible, props.disabled], () => control.invalidatePreview(), { flush: 'sync' })
watch(() => [state.pending?.id, state.pendingRevoke, state.detail?.id], () => { finishRecoveryChoice.value = false })
watch([purpose, until], () => control.invalidatePreview(), { flush: 'sync' })
watch(() => props.scopeChanged, value => { if (value) control.clear() }, { flush: 'sync' })
watch(() => props.accessLost, value => { if (value) control.privateLost() }, { flush: 'sync' })
watch(() => state.busy || !!state.pending || !!state.pendingRevoke, value => emit('blocking', value), { flush: 'sync' })
let policyClock:ReturnType<typeof setInterval>|undefined
onMounted(() => { policyClock=setInterval(()=>{now.value=Date.now()},1000);defaultUntil(); if (!props.scopeChanged && !props.accessLost) void control.refresh(0) })
onUnmounted(() => { if(policyClock)clearInterval(policyClock);control.clear(); emit('blocking', false) })
</script>
<template>
 <section class="projection-workspace" aria-label="OpenViking 独立投影授权">
  <h2>OpenViking 独立投影授权</h2>
  <p>可选保存你已确认、具有当前本地用途许可的短记忆。记忆确认不等于外部发送同意；不会发送原始简历、JD 或来源全文。投影不自动进入面试或其他模型上下文；查询召回也需在下方单独预览并明确同意。</p>
  <p v-if="state.error" role="alert">{{ state.error }}</p><p v-if="state.message" role="status">{{ state.message }}</p>
  <p v-if="state.locked || scopeChanged">身份或访问变化后已清除私人预览与历史，请重新加载并核对。</p>
  <template v-else>
   <p v-if="state.loading" role="status">读取投影状态…</p>
   <button type="button" :disabled="state.loading || state.busy || disabled" @click="control.refresh(state.offset)">只读刷新投影状态</button>
   <p v-if="!state.capabilities?.available">当前部署未开放新的 OpenViking 投影授权。已有授权仍可读取和撤销；保留清理责任不等于远端已清除。</p>
   <form v-if="state.capabilities?.available" @submit.prevent="preview">
    <p>服务端接收地址：{{ state.capabilities.destination }}</p>
    <p v-if="!eligible || !selected">请先显式读取一条当前已确认、来源未变化的记忆；历史快照不能授权。</p>
    <p v-if="selected">{{ memoryUsageLabel(selected.usage_policy,now) }}</p><p v-if="selected&&!nativeActive">本条记忆未授予当前本地用途许可，不能投影。可保持正文不变，编辑保存为待确认，再明确确认用途 / 期限。</p><fieldset :disabled="cannotWrite || !eligible || !selected || !nativeActive">
     <legend>为当前记忆获取独立预览</legend>
     <p v-if="selected">当前选择 {{ selected.id }} · 修订 {{ selected.revision }}</p>
     <label>授权用途<select v-model="purpose"><option v-for="(label, value) in projectionPurposeLabels" :key="value" :value="value" :disabled="!nativePolicy?.purposes.includes(value)">{{ label }}</option></select></label>
     <label>投影允许使用至（本地时间，最多 720 小时且不晚于本地用途期限）<input v-model="until" type="datetime-local" /></label>
     <p v-if="useUntil">发送给服务端的绝对期限：{{ useUntil }}</p><p v-if="!validUntil">请选择本地许可包含的用途，并填写未来且不超过本地用途期限的投影期限；不会替你延长或截断授权。</p>
     <button type="submit" :disabled="!validUntil">读取准确正文与接收方预览（不发送）</button>
    </fieldset>
   </form>
   <article v-if="state.preview" aria-label="本次外部投影预览">
    <h3>本次外部投影预览</h3>
    <p>记忆 {{ state.preview.memory_id }} · 当前确认修订 {{ state.preview.memory_revision }}</p>
    <p class="literal">{{ state.preview.content }}</p>
    <p>用途：{{ projectionPurposeLabels[state.preview.purpose] }} · 接收地址：{{ state.preview.destination }}</p>
    <p>允许使用至 {{ state.preview.use_until }}；本次确认预览有效至 {{ state.preview.expires_at }}。</p>
    <p>确认后后台可能调用该 OpenViking 部署及其配置的模型服务；占用个人一次逻辑发送额度，不代表实际模型调用数或金额。撤销立即禁止本地使用并安排远端清理，不能撤回已经发生的发送或副本。</p>
    <label><input v-model="state.approved" type="checkbox" :disabled="cannotWrite||!validUntil" />我已核对上述准确正文、用途、期限和接收地址，单独明确同意此记忆投影发送。</label>
    <button type="button" :disabled="cannotWrite || !validUntil || !state.approved" @click="validUntil&&control.confirm()">明确授权这一次投影</button>
    <button type="button" :disabled="state.busy" @click="control.invalidatePreview()">关闭预览（不创建授权）</button>
   </article>
   <section v-if="state.pending" aria-label="未知投影授权请求">
    <p>原确认号 {{ state.pending.id }} 的请求结果未知。请保留此页；只读列表可能帮助定位回执，不能证明旧请求未执行。恢复只使用原确认号和同一键，不会自动创建新授权。</p>
    <button type="button" :disabled="state.busy || disabled" @click="control.confirm(true)">显式核对 / 恢复原投影授权请求</button>
   </section>
   <section v-if="state.pendingRevoke"><p>原投影 {{ state.pendingRevoke }} 的撤销结果待核对。</p><button type="button" :disabled="state.busy || disabled" @click="control.revoke()">显式恢复同一代撤销</button></section>
   <h3>我的投影授权与清理记录</h3>
   <p>此列表包含所有记忆的授权代，来源记忆删除后仍保留清理状态；原记忆的发送字段仅汇总可能发生的发送；各代投影以此处独立记录为准。</p>
   <p v-if="!state.loading && !state.rows.length">当前页没有投影授权记录。</p>
   <ul><li v-for="row in state.rows" :key="row.id"><article>
    <p>投影 {{ row.id }} · 记忆 {{ row.memory_id }} · 修订 {{ row.memory_revision }}</p>
    <p>{{ projectionPurposeLabels[row.purpose] }} · {{ row.destination }} · 有效至 {{ row.use_until }}</p>
    <p>{{ projectionStatus(row) }}</p><button type="button" :disabled="state.busy || disabled" @click="control.inspect(row.id)">只读核对此代投影</button><p v-if="row.error_code">待处理状态：{{ row.error_code }}。刷新核对，不自动重发正文。</p>
    <button v-if="!row.retired_at" type="button" :disabled="cannotWrite" @click="control.revoke(row.id)">撤销此代投影并安排清理</button>
   </article></li></ul>
   <article v-if="state.detail" aria-label="单代投影只读核对"><h3>单代投影只读核对</h3><p>{{ state.detail.id }} · {{ projectionStatus(state.detail) }}</p><p>用途 {{ projectionPurposeLabels[state.detail.purpose] }} · {{ state.detail.destination }} · {{ state.detail.use_until }}</p>
    <template v-if="state.pending || state.pendingRevoke"><p>只读核对不能证明未知请求没有执行。结束本地恢复不会撤销服务端授权或清理责任，也不会新建投影。</p><label><input v-model="finishRecoveryChoice" type="checkbox" :disabled="state.busy" />我已核对记录，明确结束本地未知请求恢复。</label><button type="button" :disabled="state.busy || !finishRecoveryChoice" @click="control.acknowledgeUnknown(finishRecoveryChoice)">结束本地未知请求恢复（不改服务端）</button></template>
   </article>
   <nav class="projection-actions" aria-label="投影历史分页"><button :disabled="state.loading || state.busy || disabled || state.offset === 0" @click="control.refresh(Math.max(0, state.offset - 20))">投影上一页</button><span>共 {{ state.total }} 代</span><button :disabled="state.loading || state.busy || disabled || state.offset + state.rows.length >= state.total" @click="control.refresh(state.offset + 20)">投影下一页</button></nav>
   <p>“精确 Ref 核验”仅对应该文件的正文、元数据、检索三项观测；不证明父级摘要、其他缓存、下载副本、备份 / WAL 或物理安全擦除。未知在途写入即使当前不存在也可能晚到。</p>
  </template>
 </section>
</template>
<style scoped>
.projection-workspace{display:grid;gap:var(--app-space-3);border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);min-width:0}
.projection-actions{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-3)}
article,fieldset{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-3);min-width:0;margin-block:var(--app-space-3)}
label{display:block;margin-block:var(--app-space-3)}select,input:not([type=checkbox]){display:block;max-width:100%;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2)}
p,li{overflow-wrap:anywhere}.literal{white-space:pre-wrap}button:disabled{cursor:not-allowed;opacity:.6}
</style>
