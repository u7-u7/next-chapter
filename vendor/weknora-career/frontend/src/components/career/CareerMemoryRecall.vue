<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { careerMemoryRecallClient } from '../../api/careerMemoryRecall'
import type { CareerScopeGuard } from '../../views/career/scope'
import type { MemoryRecallMemory } from '../../types/careerMemoryRecall'
import { projectionPurposeLabels, type ProjectionPurpose } from '../../types/careerMemoryProjection'
import {memoryUsageAllowed} from '../../views/career/memory'
import { memoryKindLabels } from '../../types/careerMemory'
import { memoryRecallController, memoryRecallState, usableRecallGrants, validRecallQuery } from './memoryRecall'
const props = defineProps<{ scope: CareerScopeGuard; disabled: boolean; scopeChanged: boolean; accessLost: boolean; authorizationChanging?: boolean; authorizationRevision?: number; fixedPurpose?: ProjectionPurpose; interviewSelection?: boolean; selectionDisabled?: boolean; excludedMemoryIds?: string[] }>()
const emit = defineEmits<{ privateGone: []; blocking: [boolean]; choose: [{ queryId: string; expiresAt: string; memory: MemoryRecallMemory }] }>()
const state = reactive(memoryRecallState()), query = ref(''), purpose = ref<ProjectionPurpose>(props.fixedPurpose ?? 'interview_practice'), selected = ref<string[]>([]), topK = ref(3), finishChoice = ref(false), now = ref(Date.now())
const control = memoryRecallController(state, props.scope, careerMemoryRecallClient(props.scope), () => emit('privateGone'))
const choices = computed(() => usableRecallGrants(state.grants, purpose.value, state.capabilities?.destination ?? '', now.value))
const cannotWrite = computed(() => props.disabled || props.scopeChanged || state.locked || state.busy || state.loading || !!state.pending || !!state.pendingDelete)
const canPreview = computed(() => !cannotWrite.value && state.capabilities?.available && state.capabilities.recall_available && validRecallQuery(query.value) && selected.value.length >= 1 && selected.value.length <= 5 && selected.value.every(id => choices.value.some(g => g.id === id)))
function clearDraft() { query.value = ''; selected.value = []; topK.value = 3; finishChoice.value = false }
function chooseHit(memory: MemoryRecallMemory) { const result=state.result; if (!memoryUsageAllowed({status:'confirmed',usage_policy:memory.usage_policy},'interview_practice') || !props.interviewSelection || cannotWrite.value || props.selectionDisabled || props.excludedMemoryIds?.includes(memory.memory_id) || !props.scope.ensureCurrent() || !result?.available || result.query.purpose!=='interview_practice' || Date.parse(result.query.expires_at)<=Date.now() || Date.parse(memory.use_until)<=Date.now() || !result.hits.some(hit=>hit.projection_id===memory.projection_id&&hit.memory_id===memory.memory_id&&hit.memory_revision===memory.memory_revision)) return; emit('choose',{queryId:result.query.id,expiresAt:result.query.expires_at,memory:{projection_id:memory.projection_id,memory_id:memory.memory_id,memory_revision:memory.memory_revision,kind:memory.kind,content:memory.content,use_until:memory.use_until,...(memory.usage_policy?{usage_policy:{purposes:[...memory.usage_policy.purposes],use_until:memory.usage_policy.use_until}}:{})}}) }
async function preview() { if (!canPreview.value) return; await control.issue({ projection_ids: [...selected.value], purpose: purpose.value, query: query.value, top_k: topK.value }) }
watch([query, purpose, selected, topK], () => control.invalidatePreview(), { deep: true, flush: 'sync' })
watch(choices, value => { const ids = selected.value.filter(id => value.some(g => g.id === id)); if (ids.length !== selected.value.length) selected.value = ids }, { flush: 'sync' })
watch(() => props.disabled, value => { if (value) control.invalidatePreview() }, { flush: 'sync' })
watch(() => props.authorizationChanging, value => { if (value) control.invalidateAuthorization() }, { flush: 'sync' })
watch(() => props.authorizationRevision, () => control.invalidateAuthorization(), { flush: 'sync' })
watch(() => props.scopeChanged, value => { if (value) { control.clear(); clearDraft() } }, { flush: 'sync' })
watch(() => props.accessLost, value => { if (value) { control.privateLost(); clearDraft() } }, { flush: 'sync' })
watch(() => state.locked, value => { if (value) clearDraft() }, { flush: 'sync' })
watch(() => [state.pending?.id, state.pendingDelete], () => { finishChoice.value = false })
watch(() => state.busy || !!state.pending || !!state.pendingDelete, value => emit('blocking', value), { flush: 'sync' })
let clock: ReturnType<typeof setInterval> | undefined
let nextAuthorizationCheck = Date.now() + 5000
function recheckVisibleAuthorization() {
 if (document.visibilityState === 'hidden' || props.disabled || props.scopeChanged || props.accessLost ||
     props.authorizationChanging || state.locked || state.busy || state.loading || state.pending || state.pendingDelete) return
 if (!state.preview && !state.result && !state.history.length) return
 // Reuse the scoped reads so another tab's revocation can clear displayed content without sending again.
 void control.refresh()
}
onMounted(() => {
 if (!props.scopeChanged && !props.accessLost) void control.refresh()
 window.addEventListener('focus', recheckVisibleAuthorization)
 document.addEventListener?.('visibilitychange', recheckVisibleAuthorization)
 clock = setInterval(() => {
  now.value = Date.now(); control.expire(now.value)
  if (now.value >= nextAuthorizationCheck) {
   nextAuthorizationCheck = now.value + 5000
   recheckVisibleAuthorization()
  }
 }, 1000)
})
onUnmounted(() => {
 if (clock) clearInterval(clock)
 window.removeEventListener('focus', recheckVisibleAuthorization)
 document.removeEventListener?.('visibilitychange', recheckVisibleAuthorization)
 control.clear(); clearDraft(); emit('blocking', false)
})
</script>
<template>
 <section class="recall-workspace" aria-label="OpenViking 独立查询召回">
  <h2>OpenViking 独立查询召回</h2>
  <p>投影授权不等于查询发送授权。每次查询先展示准确查询文字、用途、接收地址和允许检索的记忆代，再单独勾选同意。查询请求包含查询文字及所选投影标识，不发送记忆正文或来源原件；候选正文由服务端从当前已确认记忆重建。</p>
  <p>召回结果不会自动进入模型上下文。面试内可明确选择候选，再独立预览并同意发送给所选模型；其他模块尚未接入。用户自述、模型主观反馈与自报进度不能当作资格、能力或已掌握技能的证明。</p>
  <p v-if="state.error" role="alert">{{ state.error }}</p><p v-if="state.message" role="status">{{ state.message }}</p>
  <p v-if="state.locked || scopeChanged">访问或身份变化后已清除查询、结果与私人正文，请重新加载后核对。</p>
  <template v-else>
   <button type="button" :disabled="state.loading || state.busy || disabled" @click="control.refresh()">只读刷新召回授权与查询历史</button>
   <p v-if="state.loading" role="status">读取召回配置、当前授权和历史…</p>
   <p v-if="!state.capabilities?.available || !state.capabilities.recall_available">当前部署未开放查询召回，不会自动发送查询。已有记录仍可只读核对或删除。</p>
   <form v-if="state.capabilities?.available && state.capabilities.recall_available" @submit.prevent="preview">
    <fieldset :disabled="cannotWrite"><legend>选择当前投影与准确查询</legend>
     <label>查询用途<select v-model="purpose" :disabled="!!fixedPurpose"><option v-for="(label, value) in projectionPurposeLabels" :key="value" :value="value">{{ label }}</option></select></label>
     <p>接收地址：{{ state.capabilities.destination }}。以下仅显示前 20 代记录中同用途、当前可用且未到期的投影；最多选 5 代。</p>
     <p v-if="!choices.length">暂无当前可用的同用途投影，请先在独立投影区域核对已授权且同步完成的记忆。</p>
     <label v-for="grant in choices" :key="grant.id"><input v-model="selected" type="checkbox" :value="grant.id" :disabled="selected.length >= 5 && !selected.includes(grant.id)" />记忆 {{ grant.memory_id }} · 修订 {{ grant.memory_revision }} · 投影 {{ grant.id }} · 至 {{ grant.use_until }}</label>
     <label>准确查询文字<textarea v-model="query" rows="3" autocomplete="off" spellcheck="false"></textarea></label><p>{{ Array.from(query).length }}/1000 个 Unicode 码点，最多 4096 字节；不会自动改写或截断。</p>
     <label>最多候选数<select v-model="topK"><option v-for="count in 5" :key="count" :value="count">{{ count }}</option></select></label>
     <button type="submit" :disabled="!canPreview">读取准确查询与记忆范围预览（不发送查询）</button>
    </fieldset>
   </form>
   <article v-if="state.preview" aria-label="本次查询召回预览"><h3>本次查询召回预览</h3>
    <p class="literal">{{ state.preview.query }}</p><p>用途 {{ projectionPurposeLabels[state.preview.purpose] }} · 接收地址 {{ state.preview.destination }} · 最多 {{ state.preview.top_k }} 个候选</p>
    <p>预览与结果有效至 {{ state.preview.expires_at }}；所选投影到期、撤销或来源变化后结果不可用。</p>
    <ul><li v-for="memory in state.preview.selected" :key="memory.projection_id"><p>{{ memoryKindLabels[memory.kind] }} · 记忆 {{ memory.memory_id }} · 当前确认修订 {{ memory.memory_revision }} · 投影 {{ memory.projection_id }} · 至 {{ memory.use_until }}</p><p class="literal">{{ memory.content }}</p></li></ul>
    <p>这次单独授权发送上述查询文字并查询这些个人投影，可能调用 OpenViking 的 embedding 模型并占用个人逻辑请求额度。实际调用数和费用另计，不自动授权后续模型上下文发送。</p>
    <label><input v-model="state.approved" type="checkbox" :disabled="cannotWrite" />我已核对准确查询、用途、接收地址和所选记忆范围，单独明确同意这一次查询发送。</label>
    <button type="button" :disabled="cannotWrite || !state.approved" @click="control.send()">明确同意并发送这一次召回查询</button><button type="button" :disabled="state.busy" @click="control.invalidatePreview()">关闭查询预览（不发送）</button>
   </article>
   <section v-if="state.pending || state.pendingDelete" aria-label="未知召回请求核对">
    <p>原请求结果尚未确认。不会自动重试或建立新查询；本地恢复不会撤回已发生的发送。</p>
    <template v-if="state.pending"><p>查询 {{ state.pending.id }}</p><button type="button" :disabled="state.loading || state.busy || disabled" @click="control.inspect(state.pending.id)">只读核对原查询（不发送）</button><button type="button" :disabled="state.busy || disabled" @click="control.send(true)">显式恢复原查询请求（同一确认号与键）</button></template>
    <button v-if="state.pendingDelete" type="button" :disabled="state.busy || disabled" @click="control.remove()">显式恢复同一查询记录删除</button>
    <label><input v-model="finishChoice" type="checkbox" :disabled="state.busy" />我已了解结果可能已发生，明确结束本地未知请求恢复；不改变服务端状态。</label><button type="button" :disabled="state.busy || !finishChoice" @click="control.acknowledgeUnknown(finishChoice)">结束本地召回请求恢复（不改服务端）</button>
   </section>
   <article v-if="state.result" aria-label="当前召回结果"><h3>当前召回结果</h3>
    <p>查询 {{ state.result.query.id }} · {{ state.result.query.status }} · {{ state.result.reason }}</p><p class="literal">{{ state.result.query.query }}</p><p>有效至 {{ state.result.query.expires_at }}；发送{{ state.result.query.delivery_may_have_occurred ? '可能已经发生' : '尚未记录消费' }}，不据此推断远端未收到。</p>
    <template v-if="state.result.available"><p>候选正文来自当前本地确认修订。分数为服务实际返回值，不保证 0–1，也不是质量分、能力证据或录用概率。</p><p v-if="!state.result.hits.length">当前没有符合授权与检索条件的候选。</p><ul><li v-for="hit in state.result.hits" :key="hit.projection_id"><p>{{ memoryKindLabels[hit.kind] }} · 记忆 {{ hit.memory_id }} · 修订 {{ hit.memory_revision }} · 投影 {{ hit.projection_id }} · 分数 {{ hit.score }}</p><p class="literal">{{ hit.content }}</p><p>允许使用至 {{ hit.use_until }}</p><button v-if="interviewSelection&&state.result.query.purpose==='interview_practice'" type="button" :disabled="cannotWrite||selectionDisabled||excludedMemoryIds?.includes(hit.memory_id)||!memoryUsageAllowed({status:'confirmed',usage_policy:hit.usage_policy},'interview_practice',now)" @click="chooseHit(hit)">选择给本次面试预览（不发送模型）</button></li></ul></template>
    <p v-else>本次记录当前不可用于上下文；不自动重查，不把历史正文作为当前许可。</p>
    <button type="button" :disabled="state.loading || state.busy || disabled" @click="control.inspect(state.result.query.id)">只读重新核对此查询结果</button><button type="button" :disabled="cannotWrite" @click="control.remove(state.result.query.id)">删除此查询本地记录（不删除投影）</button>
   </article>
   <h3>最近查询记录（最多 20 条）</h3><p>显示查询记录时会只读核对当前授权。查询 / 结果有效期为 5 分钟，到期后本页清除私人正文，服务端分批清理记录。不自动发起新查询，不把有效期当作备份或物理擦除承诺。</p>
   <p v-if="!state.loading && !state.history.length">暂无当前有效的查询记录。</p>
   <ul><li v-for="item in state.history" :key="item.id"><p>{{ item.id }} · {{ projectionPurposeLabels[item.purpose] }} · {{ item.status }} · 至 {{ item.expires_at }}</p><p class="literal">{{ item.query }}</p><button type="button" :disabled="state.loading || state.busy || disabled" @click="control.inspect(item.id)">只读查看此查询结果</button><button type="button" :disabled="cannotWrite" @click="control.remove(item.id)">删除此查询本地记录</button></li></ul>
  </template>
 </section>
</template>
<style scoped>
.recall-workspace{display:grid;gap:var(--app-space-3);border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);min-width:0}
article,fieldset{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-3);min-width:0;margin-block:var(--app-space-3)}
label{display:block;margin-block:var(--app-space-3)}select,textarea{display:block;width:100%;max-width:100%;box-sizing:border-box;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2)}
p,li{overflow-wrap:anywhere}.literal{white-space:pre-wrap}button:disabled{cursor:not-allowed;opacity:.6}
</style>
