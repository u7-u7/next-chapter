<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { createCareerGoal, deleteCareerGoal, getCareerProfile, listCareerGoals, saveCareerProfile, updateCareerGoal } from '@/api/career'
import type { CareerGoal, CareerGoalCreate, CareerProfile, CareerProfileWrite } from '@/types/career'
import { emptyGoal, emptyProfile, goalDraft, mergeProfileRevision, profileDraft, splitTags, validateGoal, validateProfile, type ProfileRevisionChoices } from './forms'
import { careerError, latestRead, requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'

const profile = ref<CareerProfile | null>(null)
const draft = reactive(emptyProfile())
const skillText = ref('')
const locationText = ref('')
const yearText = ref('')
const profileLoading = ref(true)
const profileLoaded = ref(false)
const profileSaving = ref(false)
const profileError = ref('')
const profileWriteError = ref('')
const profileFeedback = ref('')
const checkedProfile = ref<CareerProfile | null>(null)
const profileChoices = ref<ProfileRevisionChoices>({})
const profileChecking = ref(false)
const comparisonHeading = ref<HTMLElement | null>(null)
const profileHeading = ref<HTMLElement | null>(null)
const profileCheckButton = ref<{ $el?: HTMLElement } | null>(null)
const profileSaveButton = ref<{ $el?: HTMLElement } | null>(null)
const goals = ref<CareerGoal[]>([])
const total = ref(0)
const offset = ref(0)
const goalsLoading = ref(true)
const goalsError = ref('')
const goalFeedback = ref('')
const editorOpen = ref(false)
const editingGoal = ref<CareerGoal | null>(null)
const goalForm = reactive(emptyGoal())
const goalBaseline = ref('')
const goalSaving = ref(false)
const goalWriteError = ref('')
const goalTitleInput = ref<HTMLInputElement | null>(null)
const newGoalButton = ref<{ $el?: HTMLElement } | null>(null)
const pendingDelete = ref<CareerGoal | null>(null)
const deleting = ref(false)
const deleteError = ref('')
const profileRead = latestRead()
const goalsRead = latestRead()
let mounted = true
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(clearScopeState)
function clearScopeState() {
  profileRead.cancel(); goalsRead.cancel()
  profile.value = null; resetProfile(); profileLoaded.value = false; profileLoading.value = false; profileSaving.value = false; profileChecking.value = false; profileError.value = ''
  goals.value = []; total.value = 0; offset.value = 0; goalsLoading.value = false; goalsError.value = ''; goalFeedback.value = ''
  editorOpen.value = false; editingGoal.value = null; Object.assign(goalForm, emptyGoal()); goalBaseline.value = ''; goalSaving.value = false; goalWriteError.value = ''
  pendingDelete.value = null; deleting.value = false; deleteError.value = ''
}
const priorityLabels = { high: '高优先级', medium: '中优先级', low: '低优先级' }
const statusLabels = { active: '进行中', paused: '已暂停', completed: '已完成' }
function profileBody(): CareerProfileWrite {
  // Preserve already-saved tags with punctuation when the user edits another field.
  return {
    ...draft,
    graduation_year: yearText.value.trim() ? Number(yearText.value) : null,
    skills: skillText.value === draft.skills.join('，') ? [...draft.skills] : splitTags(skillText.value),
    preferred_locations: locationText.value === draft.preferred_locations.join('，') ? [...draft.preferred_locations] : splitTags(locationText.value),
  }
}
const profileDirty = computed(() => profileLoaded.value && JSON.stringify(profileBody()) !== JSON.stringify(profileDraft(profile.value)))
const goalDirty = computed(() => editorOpen.value && JSON.stringify(goalForm) !== goalBaseline.value)
const profileBusy = computed(() => profileSaving.value || profileChecking.value)
const busy = computed(() => profileBusy.value || goalSaving.value || deleting.value)
const comparison = computed(() => checkedProfile.value
  ? mergeProfileRevision(profileDraft(profile.value), profileBody(), profileDraft(checkedProfile.value), profileChoices.value) : null)
const canApplyComparison = computed(() => !!comparison.value && comparison.value.conflicts.every(({ field }) => !!profileChoices.value[field]))
function clearProfileComparison() { checkedProfile.value = null; profileChoices.value = {} }
function setProfileDraft(value: CareerProfileWrite) {
  Object.assign(draft, value)
  skillText.value = value.skills.join('，')
  locationText.value = value.preferred_locations.join('，')
  yearText.value = value.graduation_year === null ? '' : String(value.graduation_year)
}
function resetProfile() {
  clearProfileComparison()
  setProfileDraft(profileDraft(profile.value))
  profileWriteError.value = ''; profileFeedback.value = ''
}
function cancelProfile() { if (!scope.ensureCurrent() || profileBusy.value || checkedProfile.value) return; resetProfile(); profileFeedback.value = '已取消未保存的修改。' }
async function loadProfile() {
  if (!scope.ensureCurrent()) return
  if (profileBusy.value || checkedProfile.value) return
  if (profileDirty.value && !window.confirm('重新加载会放弃当前档案草稿，是否继续？')) return
  const request = profileRead.start(); profileLoading.value = true; profileError.value = ''; profileFeedback.value = ''
  try {
    const result = requireSuccess(await getCareerProfile(scope, request.signal))
    if (request.isCurrent() && scope.ensureCurrent()) { profile.value = result.data; resetProfile(); profileLoaded.value = true }
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) profileError.value = careerError(cause) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) profileLoading.value = false }
}
async function checkProfileRevision() {
  if (!scope.ensureCurrent() || !profileLoaded.value || profileLoading.value || profileBusy.value || checkedProfile.value) return
  const request = profileRead.start()
  profileChecking.value = true; profileWriteError.value = ''; profileFeedback.value = ''
  try {
    const latest = requireSuccess(await getCareerProfile(scope, request.signal)).data
    if (!request.isCurrent() || !scope.ensureCurrent()) return
    const saved = profile.value
    if (latest && (!Number.isInteger(latest.revision) || latest.revision < 1)) throw new Error('invalid profile revision')
    if (saved && (!latest || latest.id !== saved.id || latest.revision < saved.revision)) throw new Error('invalid profile revision')
    if (!latest || latest.revision === saved?.revision) {
      profileFeedback.value = '服务端版本与当前基准一致。你的草稿仍保留。'
      return
    }
    checkedProfile.value = latest
    await nextTick()
    if (request.isCurrent() && scope.ensureCurrent()) comparisonHeading.value?.focus()
  } catch (cause) {
    if (request.isCurrent() && scope.ensureCurrent()) profileWriteError.value = careerError(cause)
  } finally {
    if (request.isCurrent() && scope.ensureCurrent()) profileChecking.value = false
  }
}
function dismissProfileComparison() {
  if (!scope.ensureCurrent() || profileBusy.value) return
  clearProfileComparison()
  nextTick(() => { if (scope.ensureCurrent()) (profileCheckButton.value?.$el ?? profileHeading.value)?.focus() })
}
function applyProfileRevision() {
  const latest = checkedProfile.value, merged = comparison.value
  if (!scope.ensureCurrent() || profileBusy.value || !latest || !merged || !canApplyComparison.value) return
  // Use the checked server revision for the next explicit save, while leaving the new draft local.
  profile.value = latest; setProfileDraft(merged.value); clearProfileComparison()
  profileWriteError.value = ''
  profileFeedback.value = profileDirty.value ? `已按版本 ${latest.revision} 调整草稿，请核对后保存。` : `已采用服务端版本 ${latest.revision}。`
  nextTick(() => {
    if (scope.ensureCurrent()) (profileDirty.value ? profileSaveButton.value?.$el : profileHeading.value)?.focus()
  })
}
async function saveProfile() {
  if (!scope.ensureCurrent()) return
  if (profileBusy.value || profileLoading.value || checkedProfile.value || !profileLoaded.value) return
  const body = profileBody(); profileWriteError.value = validateProfile(body) || ''; profileFeedback.value = ''
  if (profileWriteError.value) return
  profileSaving.value = true
  try {
    const result = requireSuccess(await saveCareerProfile(scope, body))
    if (mounted && scope.ensureCurrent()) { profile.value = result.data; resetProfile(); profileFeedback.value = `档案已保存（版本 ${result.data.revision}）。` }
  } catch (cause) { if (mounted && scope.ensureCurrent()) profileWriteError.value = careerError(cause) }
  finally { if (mounted && scope.ensureCurrent()) profileSaving.value = false }
}
async function loadGoals(nextOffset = offset.value) {
  if (!scope.ensureCurrent()) return
  const request = goalsRead.start(); goalsLoading.value = true; goalsError.value = ''
  try {
    const result = requireSuccess(await listCareerGoals(scope, nextOffset, request.signal))
    if (request.isCurrent() && scope.ensureCurrent()) { goals.value = result.data; total.value = result.total; offset.value = nextOffset }
  } catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) goalsError.value = careerError(cause) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) goalsLoading.value = false }
}
function openGoal(goal?: CareerGoal) {
  if (!scope.ensureCurrent()) return
  if (goalSaving.value || deleting.value) return
  if (goalDirty.value && !window.confirm('切换目标会放弃当前目标草稿，是否继续？')) return
  editingGoal.value = goal || null; Object.assign(goalForm, goal ? goalDraft(goal) : emptyGoal()); goalBaseline.value = JSON.stringify(goalForm)
  goalWriteError.value = ''; goalFeedback.value = ''; editorOpen.value = true
  nextTick(() => goalTitleInput.value?.focus())
}
function cancelGoal() {
  if (!scope.ensureCurrent()) return
  if (goalSaving.value) return
  if (goalDirty.value && !window.confirm('放弃尚未保存的目标修改？')) return
  editorOpen.value = false; editingGoal.value = null; goalWriteError.value = ''; Object.assign(goalForm, emptyGoal())
  nextTick(() => newGoalButton.value?.$el?.focus())
}
async function saveGoal() {
  if (!scope.ensureCurrent()) return
  if (goalSaving.value) return
  const body: CareerGoalCreate = { ...goalForm, target_date: goalForm.target_date || null }
  goalWriteError.value = validateGoal(body) || ''; goalFeedback.value = ''
  if (goalWriteError.value) return
  goalSaving.value = true
  try {
    const result = requireSuccess(editingGoal.value
      ? await updateCareerGoal(scope, editingGoal.value.id, { ...body, expected_revision: editingGoal.value.revision })
      : await createCareerGoal(scope, body))
    if (mounted && scope.ensureCurrent()) {
      editorOpen.value = false; editingGoal.value = null; goalFeedback.value = `目标「${result.data.title}」已保存。`
      await loadGoals(0)
      nextTick(() => newGoalButton.value?.$el?.focus())
    }
  } catch (cause) { if (mounted && scope.ensureCurrent()) goalWriteError.value = careerError(cause) }
  finally { if (mounted && scope.ensureCurrent()) goalSaving.value = false }
}
function confirmDelete(goal: CareerGoal) { if (scope.ensureCurrent() && !busy.value) { pendingDelete.value = goal; deleteError.value = ''; goalFeedback.value = '' } }
function cancelDelete() { if (scope.ensureCurrent() && !deleting.value) { pendingDelete.value = null; deleteError.value = '' } }
async function removeGoal() {
  if (!scope.ensureCurrent()) return
  if (!pendingDelete.value || deleting.value) return
  deleting.value = true; deleteError.value = ''
  try {
    const deletedId = pendingDelete.value.id
    requireSuccess(await deleteCareerGoal(scope, deletedId, pendingDelete.value.revision))
    if (mounted && scope.ensureCurrent() && editingGoal.value?.id === deletedId) { editorOpen.value = false; editingGoal.value = null }
    if (mounted && scope.ensureCurrent()) { pendingDelete.value = null; goalFeedback.value = '目标已删除。'; await loadGoals(goals.value.length === 1 ? Math.max(0, offset.value - 50) : offset.value) }
  } catch (cause) { if (mounted && scope.ensureCurrent()) deleteError.value = careerError(cause, 'delete') }
  finally { if (mounted && scope.ensureCurrent()) deleting.value = false }
}
function beforeUnload(event: BeforeUnloadEvent) { if (profileDirty.value || goalDirty.value || busy.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(() => {
  if (!scope.ensureCurrent()) return true
  if (busy.value) return false
  if (profileDirty.value || goalDirty.value) return window.confirm('有尚未保存的修改。确认离开并放弃草稿？')
  return true
})
onMounted(() => { loadProfile(); loadGoals(); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { mounted = false; profileRead.cancel(); goalsRead.cancel(); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<template>
  <header class="career-page-header"><div><p class="career-eyebrow">START WITH YOURSELF</p><h1>个人档案与目标</h1><p>从真实的自己出发，让下一步更有方向。</p></div><span class="career-badge">D1 · 持久化基础</span></header>
  <div class="career-notice"><span aria-hidden="true">◈</span><span><strong>由你填写，由你确认。</strong> 档案和目标保存至当前账号的 Career 服务。自述信息不等于已核验的简历证据，不自动生成成长记忆。</span></div>
  <CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" />
  <div v-else class="career-two-column">
    <section class="career-card" aria-labelledby="profile-title">
      <div class="career-card-heading"><div><h2 id="profile-title" ref="profileHeading" tabindex="-1">基本档案</h2><p class="career-subtitle">{{ profileLoading ? '正在读取档案状态…' : profileError ? '档案状态暂不可用' : profile ? `已保存 · 版本 ${profile.revision}` : '尚未建立档案 · 可选字段均可留空' }}</p></div><t-button size="small" variant="text" :disabled="profileLoading || profileBusy || !!checkedProfile" @click="loadProfile">重新加载</t-button></div>
      <div v-if="profileLoading" class="career-state" role="status"><t-loading size="small" /><p>正在读取档案…</p></div>
      <div v-else-if="profileError" class="career-state" role="alert"><h3>档案加载失败</h3><p>{{ profileError }}</p><t-button variant="outline" @click="loadProfile">重试</t-button></div>
      <form v-else-if="profileLoaded" @submit.prevent="saveProfile">
        <fieldset :disabled="profileBusy || !!checkedProfile" style="border: 0; padding: 0; margin: 0; min-width: 0"><div class="career-form-grid">
          <div class="career-field"><label for="career-name">姓名 / 称呼</label><input id="career-name" v-model="draft.display_name" autocomplete="name" placeholder="你希望被如何称呼" /><small>最多 80 个字符</small></div>
          <div class="career-field"><label for="career-city">所在城市</label><input id="career-city" v-model="draft.city" autocomplete="address-level2" placeholder="填写当前所在城市" /></div>
          <div class="career-field"><label for="career-education">教育背景</label><input id="career-education" v-model="draft.education_level" placeholder="填写真实教育背景" /><small>自由填写，不推断或预设学历</small></div>
          <div class="career-field"><label for="career-year">毕业年份</label><input id="career-year" v-model="yearText" type="number" min="1950" max="2100" step="1" placeholder="可留空" /></div>
          <div class="career-field career-field-full"><label for="career-experience">经历概要</label><textarea id="career-experience" v-model="draft.experience_summary" rows="4" placeholder="记录你真实参与的工作、项目或实践经历" /><small>最多 4000 个字符；请勿填写不必要的敏感信息</small></div>
          <div class="career-field career-field-full"><label for="career-skills">已有技能</label><input id="career-skills" v-model="skillText" placeholder="用逗号分隔，多项技能分别填写" /><small>最多 50 项，每项最多 80 个字符</small></div>
          <div class="career-field career-field-full"><label for="career-locations">意向工作地点</label><input id="career-locations" v-model="locationText" placeholder="用逗号分隔，可留空" /><small>最多 20 项，每项最多 80 个字符</small></div>
        </div></fieldset>
        <p v-if="profileWriteError" class="career-notice career-error" style="margin-top: 18px" role="alert">{{ profileWriteError }}</p>
        <p v-if="profileFeedback" class="career-help career-success" style="margin-top: 18px" role="status">{{ profileFeedback }}</p>
        <section v-if="checkedProfile && comparison" class="career-notice profile-comparison" aria-labelledby="profile-compare-title">
          <h3 id="profile-compare-title" ref="comparisonHeading" tabindex="-1">核对服务端版本 {{ checkedProfile.revision }}</h3>
          <p>不同字段的修改会一起保留。同一字段有不同改动时，请选择要保留的内容。</p>
          <fieldset v-for="conflict in comparison.conflicts" :key="conflict.field" :disabled="profileChecking">
            <legend>{{ conflict.label }}</legend>
            <label><input v-model="profileChoices[conflict.field]" type="radio" :name="`profile-choice-${conflict.field}`" value="local">保留我的修改 <span>{{ conflict.local }}</span></label>
            <label><input v-model="profileChoices[conflict.field]" type="radio" :name="`profile-choice-${conflict.field}`" value="latest">采用服务端修改 <span>{{ conflict.latest }}</span></label>
          </fieldset>
          <div class="career-form-actions">
            <t-button type="button" variant="outline" :disabled="profileChecking" @click="dismissProfileComparison">关闭对比</t-button>
            <t-button type="button" theme="primary" :disabled="profileChecking || !canApplyComparison" @click="applyProfileRevision">将核对结果应用到草稿</t-button>
          </div>
        </section>
        <div class="career-form-actions"><span class="career-help">{{ profileSaving ? '正在保存，请等待结果后再离开' : profileDirty ? '有未保存的修改' : '不会调用模型或推断经历' }}</span>
          <t-button v-if="(profileDirty || profileWriteError) && !checkedProfile" ref="profileCheckButton" type="button" variant="text" :loading="profileChecking" :disabled="profileBusy" @click="checkProfileRevision">核对服务端版本（保留草稿）</t-button>
          <t-button type="button" variant="outline" :disabled="!profileDirty || profileBusy || !!checkedProfile" @click="cancelProfile">取消修改</t-button>
          <t-button ref="profileSaveButton" type="submit" theme="primary" :loading="profileSaving" :disabled="profileBusy || !!checkedProfile || (!!profile && !profileDirty)">保存档案</t-button>
        </div>
      </form>
    </section>
    <section class="career-card" aria-labelledby="goals-title">
      <div class="career-card-heading"><div><h2 id="goals-title">求职目标</h2><p class="career-subtitle">允许多个目标，不会自动替换已有目标</p></div><div style="display: flex; gap: 8px"><t-button size="small" variant="text" :disabled="goalsLoading || goalSaving || deleting" @click="loadGoals()">刷新列表</t-button><t-button ref="newGoalButton" size="small" theme="primary" :disabled="goalsLoading || !!goalsError || goalSaving || deleting" @click="openGoal()">＋ 新建目标</t-button></div></div>
      <form v-if="editorOpen" class="career-editor" @submit.prevent="saveGoal" @keydown.esc.stop.prevent="cancelGoal">
        <h3>{{ editingGoal ? '编辑目标' : '新建目标' }}</h3><fieldset :disabled="goalSaving" style="border: 0; padding: 0; margin: 0; min-width: 0"><div class="career-form-grid">
          <div class="career-field career-field-full"><label for="career-goal-title">目标名称 <span aria-hidden="true">*</span></label><input id="career-goal-title" ref="goalTitleInput" v-model="goalForm.title" required placeholder="给这段准备一个明确的名字" /></div>
          <div class="career-field career-field-full"><label for="career-goal-role">目标岗位 <span aria-hidden="true">*</span></label><input id="career-goal-role" v-model="goalForm.target_role" required placeholder="填写你希望争取的岗位" /></div>
          <div class="career-field career-field-full"><label for="career-goal-date">目标日期</label><input id="career-goal-date" v-model="goalForm.target_date" type="date" /></div>
          <div class="career-field"><label for="career-priority">优先级</label><select id="career-priority" v-model="goalForm.priority"><option value="high">高</option><option value="medium">中</option><option value="low">低</option></select></div>
          <div class="career-field"><label for="career-goal-status">状态</label><select id="career-goal-status" v-model="goalForm.status"><option value="active">进行中</option><option value="paused">已暂停</option><option value="completed">已完成</option></select></div>
          <div class="career-field career-field-full"><label for="career-goal-notes">备注</label><textarea id="career-goal-notes" v-model="goalForm.notes" rows="3" placeholder="记录真实约束、偏好或下一步" /></div>
        </div></fieldset><div v-if="goalWriteError" class="career-notice career-error" role="alert" style="margin-top: 16px; display: block"><p>{{ goalWriteError }}</p><button type="button" class="career-link-button" :disabled="goalsLoading" @click="loadGoals()">刷新目标列表（保留草稿）</button><p class="career-help">如版本冲突，请核对刷新后的记录，再取消草稿并重新打开目标编辑。</p></div><div class="career-form-actions"><t-button variant="outline" :disabled="goalSaving" @click="cancelGoal">取消</t-button><t-button type="submit" theme="primary" :loading="goalSaving" :disabled="goalSaving">保存目标</t-button></div>
      </form>
      <p v-if="goalFeedback" class="career-notice career-success" role="status">{{ goalFeedback }}</p>
      <div v-if="goalsLoading" class="career-state" role="status"><t-loading size="small" /><p>正在读取目标…</p></div>
      <div v-else-if="goalsError" class="career-state" role="alert"><h3>目标列表加载失败</h3><p>{{ goalsError }}</p><t-button variant="outline" @click="loadGoals()">重试</t-button></div>
      <div v-else-if="!goals.length" class="career-state"><span class="career-empty-symbol" aria-hidden="true">◎</span><h3>你的下一站，想去哪里？</h3><p>还没有保存的求职目标。创建一个具体目标，作为准备的起点。</p><t-button v-if="!editorOpen" variant="outline" @click="openGoal()">建立第一个目标</t-button></div>
      <div v-else><article v-for="goal in goals" :key="goal.id" class="career-goal"><div class="career-goal-title"><h3>{{ goal.title }}</h3><span class="career-badge">{{ statusLabels[goal.status] }}</span></div><p>{{ goal.target_role }}</p><div class="career-goal-meta"><span>{{ priorityLabels[goal.priority] }}</span><span>目标日期 {{ goal.target_date || '未设置' }}</span></div><p v-if="goal.notes">{{ goal.notes }}</p><div class="career-goal-actions"><button class="career-link-button" :disabled="goalSaving || deleting" @click="openGoal(goal)">编辑</button><button class="career-link-button danger" :disabled="goalSaving || deleting" @click="confirmDelete(goal)">删除</button></div></article><div class="career-pagination"><t-button size="small" variant="text" :disabled="offset === 0 || goalSaving || deleting" @click="loadGoals(Math.max(0, offset - 50))">上一页</t-button><span>{{ offset + 1 }}–{{ offset + goals.length }} / {{ total }}</span><t-button size="small" variant="text" :disabled="offset + goals.length >= total || offset >= 10000 || goalSaving || deleting" @click="loadGoals(offset + 50)">下一页</t-button></div></div>
    </section>
  </div>
  <t-dialog :visible="!scopeChanged && !!pendingDelete" header="确认删除目标？" :close-btn="!deleting" :close-on-esc-keydown="!deleting" :close-on-overlay-click="false" :confirm-btn="{ content: deleting ? '正在删除' : '确认删除', theme: 'danger', loading: deleting, disabled: deleting }" :cancel-btn="{ content: '保留目标', disabled: deleting }" @confirm="removeGoal" @close="cancelDelete" @cancel="cancelDelete"><p>将永久删除目标「{{ pendingDelete?.title }}」。此操作不能撤销。</p><p v-if="deleteError" class="career-error" role="alert">{{ deleteError }}</p></t-dialog>
</template>

<style scoped>
.profile-comparison { display: block; margin-top: 16px; overflow-wrap: anywhere; }
.profile-comparison h3 { margin-top: 0; }
.profile-comparison fieldset { min-width: 0; margin: 12px 0; }
.profile-comparison label { display: block; padding: 6px; }
.profile-comparison label span { display: block; white-space: pre-wrap; }
</style>
