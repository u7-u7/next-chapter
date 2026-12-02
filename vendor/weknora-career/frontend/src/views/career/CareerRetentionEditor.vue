<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { careerRetentionClient } from '@/api/careerRetention'
import { useCareerScope } from './useCareerScope'
import { retentionController, retentionState, retentionDirty, retentionUnknown, validRetentionFields } from './retention'
import { deletionCountLabels, deletionKindLabels, deletionActionLabels } from './deletionImpact'
import CareerScopeNotice from './CareerScopeNotice.vue'

const state = reactive(retentionState())
let invalidate = () => Object.assign(state, retentionState())
const { guard: scope, changed, reload } = useCareerScope(() => invalidate())
const control = retentionController(state, careerRetentionClient(scope), () => scope.ensureCurrent())
invalidate = () => { control.clear(); return state }
const unknown = computed(() => retentionUnknown(state)), dirty = computed(() => retentionDirty(state))
const locked = computed(() => state.busy || state.stopping || state.loading || unknown.value || !state.page)
const time = (value: string | null) => !value || value.startsWith('0001-') ? '未记录' : value
const days = (value: number) => value ? `${value}天` : '不自动清理'
let timer: ReturnType<typeof setInterval> | undefined
watch(() => [state.draft.resume_days, state.draft.job_days], () => control.clearPreview())
onBeforeRouteLeave(() => {
  if (state.busy || state.stopping || unknown.value || dirty.value) { state.feedback = '请先保存、取消期限草稿，或核对并停用未知请求后，再离开此页。'; return false }
  return true
})
onMounted(() => { void control.load(); timer = setInterval(() => { if (state.page?.policy.enabled || (state.page?.progress.pending_native_cleanup ?? 0) + (state.page?.progress.pending_projection_cleanup ?? 0) > 0) void control.load() }, 10000) })
onUnmounted(() => { if (timer) clearInterval(timer); control.dispose() })
</script>

<template>
  <section class="career-card retention-editor" aria-labelledby="retention-title">
    <h2 id="retention-title">原件保留期限与自动清理</h2>
    <CareerScopeNotice v-if="changed" @reload="reload" />
    <template v-else>
      <p>本策略只管理当前账号、当前空间的简历／JD原件及其派生依赖，不是全资产策略。独立投递、评测或无原件关联的资料不会因此自动删除。</p>
      <p>默认关闭。期限按记录最后更新时间起的N×24小时计算；打开查看不会续期，保存新版本等更新会改变日期。到期后由后台有界清理，不保证精确到秒。</p>
      <p v-if="state.loading" role="status">正在读取保留策略…</p>
      <p v-if="state.error" class="career-error" role="alert">{{ state.error }}</p>
      <p v-if="state.feedback" role="status">{{ state.feedback }}</p>
      <template v-if="state.page">
        <p><strong>服务器当前策略：{{ state.page.policy.enabled ? '已启用' : '已停用' }}</strong> · 修订{{ state.page.policy.revision }} · 更新{{ time(state.page.policy.updated_at) }}</p>
        <p>已保存：简历{{ days(state.page.policy.resume_days) }}；岗位JD{{ days(state.page.policy.job_days) }}。</p>
        <p v-if="!state.page.maintenance_available" class="career-notice">自动清理服务尚未配置，不能新启用策略；仍可读取或明确停用已有策略。索引／远端的既有清理责任单独处理。</p>
        <form @submit.prevent="control.preview()">
          <fieldset :disabled="locked">
            <label for="retention-resume-days">简历保留天数（0表示不由策略清理）</label>
            <input id="retention-resume-days" v-model.number="state.draft.resume_days" type="number" min="0" max="3650" required />
            <label for="retention-job-days">岗位JD保留天数（0表示不由策略清理）</label>
            <input id="retention-job-days" v-model.number="state.draft.job_days" type="number" min="0" max="3650" required />
            <p>0–3650天。未保存的修改不会暂停当前策略；如需先停止，请使用下方明确停用。</p>
            <button type="submit" :disabled="!validRetentionFields(state.draft) || state.draft.resume_days + state.draft.job_days === 0">预览启用／变更自动清理（不删除）</button>
            <button type="button" @click="control.disable()">保存期限并停用自动清理</button>
          </fieldset>
        </form>
        <section v-if="state.preview" class="career-notice retention-preview" aria-label="自动清理完整影响确认">
          <h3>核对长期自动清理授权</h3>
          <p>简历{{ days(state.preview.resume_days) }}，岗位JD{{ days(state.preview.job_days) }}。预览时刻{{ time(state.preview.created_at) }}；截至该时刻已到期{{ state.preview.assets.length }}份。有效至{{ time(state.preview.expires_at) }}，最终以服务器核对为准。</p>
          <p>启用后包含已有及将来符合期限的原件，并级联处理其全部依赖；不是只删除下面当前列出的资料。数据变化会重新核对，不能用旧图确认不同影响。</p>
          <p v-if="!state.preview.assets.length">截至预览时刻没有已到期原件；仍是在授权将来的自动清理，不代表资料不存在。</p>
          <ul><li v-for="asset in state.preview.assets" :key="asset.target.id">
            <h4>{{ asset.target.kind === 'resume' ? '简历' : '岗位JD' }} · {{ asset.title }}</h4>
            <p>记录{{ asset.target.id }} · 修订{{ asset.target.expected_revision }} · 最后更新{{ time(asset.last_updated_at) }} · 到期{{ time(asset.due_at) }}</p>
            <strong v-if="asset.delivery_may_have_occurred">存在可能已向外部发送的数据，不能撤回或退款。</strong>
            <dl><template v-for="(count, name) in asset.impact_counts" :key="name"><dt>{{ deletionCountLabels[name] || name }}</dt><dd>{{ count }}</dd></template></dl>
            <details><summary>完整影响对象（{{ asset.items.length }}项）</summary><ul><li v-for="item in asset.items" :key="`${item.kind}/${item.id}`">{{ deletionKindLabels[item.kind] || item.kind }} · {{ item.id }} · {{ deletionActionLabels[item.action] || item.action }} · 创建{{ time(item.created_at) }} <strong v-if="item.delivery_may_have_occurred">可能已发送</strong></li></ul></details>
          </li></ul>
          <p>清理可能取消在途工作，保留预算、发送及防重放事实；不保证提供方、备份、WAL或已下载副本擦除。数据库清理和索引／远端处理状态分别核对。</p>
          <label class="retention-consent"><input v-model="state.approved" type="checkbox" :disabled="state.busy || state.stopping" />我已核对所选原件、完整级联影响和期限，明确同意对已有及将来符合期限的资料持续自动清理。</label>
          <button type="button" :disabled="state.busy || state.stopping || !state.approved || !state.page.maintenance_available" @click="control.confirm()">明确确认并启用此自动清理策略</button>
          <button type="button" :disabled="state.busy || state.stopping" @click="control.clearPreview()">关闭预览（不启用）</button>
        </section>
        <section class="retention-progress" aria-label="原件清理进度">
          <h3>执行与待处理责任</h3>
          <p>本策略累计数据库清理{{ state.page.progress.deleted_sources }}份原件；最近处理{{ time(state.page.progress.last_run_at) }}。完成指原件及所检依赖的数据库不存在核验，不代表远端全部擦除。</p>
          <p v-if="state.page.progress.last_safe_code" class="career-notice">上次清理尚未完成或需要重试，请核对资料、容量与清理责任；不会以失败当作已删除。</p>
          <p>当前账号待处理索引清理责任{{ state.page.progress.pending_native_cleanup }}项、退役投影清理责任{{ state.page.progress.pending_projection_cleanup }}项。多项可能属于同一资料，不是唯一资产数量，也不是提供方遗忘证明。</p>
          <details><summary>最近清理事件（最多100条；不含原件标题／正文）</summary><ul><li v-for="event in state.page.progress.recent" :key="event.id">{{ event.kind === 'resume' ? '简历' : '岗位JD' }} · {{ time(event.deleted_at) }} · 策略修订{{ event.policy_revision }} <span v-if="event.delivery_may_have_occurred">· 先前可能已发送</span></li></ul></details>
        </section>
      </template>
      <p v-if="unknown" role="alert">策略写入结果未确认，不自动重发。预览标题与影响图已清除；仅保留原请求的恢复标识。当前读到停用不代表尚在途的旧启用请求不会生效，请先明确核对并停用。</p>
      <button type="button" :disabled="state.loading || state.stopping" @click="control.load()">读取服务器当前策略</button>
      <button v-if="state.confirmUnknown" type="button" :disabled="state.busy || state.stopping" @click="control.confirm(true)">用原请求明确核对启用回执</button>
      <button type="button" :disabled="state.stopping" @click="control.stopCurrent()">立即核对并停用当前策略</button>
      <button v-if="unknown" type="button" :disabled="state.busy || state.stopping || !state.page || state.page.policy.enabled" @click="control.finishRecovery()">已核对较新停用修订，结束旧请求核对</button>
      <button type="button" :disabled="state.busy || state.stopping || unknown || !dirty" @click="control.discard()">取消期限草稿</button>
    </template>
  </section>
</template>

<style scoped>
.retention-editor { margin-top:22px; min-width:0; }
fieldset { border:0; padding:0; min-width:0; }
label { display:block; margin:14px 0 6px; }
input[type=number] { width:100%; box-sizing:border-box; padding:10px; border:1px solid var(--c-line); border-radius:var(--app-radius-md); color:var(--c-text); background:var(--c-surface); }
button { padding:8px 12px; margin:6px 8px 6px 0; border:1px solid var(--c-line); border-radius:var(--app-radius-md); background:var(--c-surface); color:var(--c-brand); }
button:disabled { opacity:.55; }
.retention-preview,.retention-progress { display:block; margin-top:18px; }
.retention-preview li,.retention-progress li { overflow-wrap:anywhere; margin:10px 0; }
.retention-preview dl { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:6px 12px; }
.retention-preview dd { margin:0; }
.retention-consent { display:flex; align-items:flex-start; gap:8px; }
</style>
