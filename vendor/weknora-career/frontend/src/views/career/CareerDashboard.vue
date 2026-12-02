<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { getCareerDashboard } from '@/api/career'
import type { CareerDashboard } from '@/types/career'
import { displayCount, latestRead, requireSuccess } from './state'
import { validDashboard, statusReadError } from './status'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
const data = ref<CareerDashboard | null>(null)
const loading = ref(true)
const error = ref('')
const read = latestRead()
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(() => { read.cancel(); data.value = null; error.value = ''; loading.value = false })
const metrics = computed(() => data.value ? [
  { label: '求职目标', value: String(data.value.goal_count), caption: '已保存的个人目标', icon: '◎' },
  { label: '进行中目标', value: String(data.value.active_goal_count), caption: '状态为进行中的目标', icon: '↗' },
  { label: '简历记录', value: displayCount(data.value.resume_count), caption: '私有简历记录，不代表解析成功', icon: '▤' },
  { label: '投递记录', value: displayCount(data.value.application_count), caption: '全部手动阶段的现存私有记录', icon: '▦' },
  { label: '已结束模拟面试', value: displayCount(data.value.completed_interview_count), caption: '已结束会话，不是已安排的招聘面试', icon: '◉' },
  { label: '有效自报打卡', value: displayCount(data.value.learning_checkin_count), caption: '当前计划中未撤销的进度和完成事件', icon: '▥' },
] : [])
async function load() {
  if (!scope.ensureCurrent()) return
  const request = read.start(); loading.value = true; error.value = ''; data.value = null
  try { const result = requireSuccess(await getCareerDashboard(scope, request.signal)); if (!validDashboard(result.data)) throw new Error('invalid dashboard'); if (request.isCurrent() && scope.ensureCurrent()) data.value = result.data }
  catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) error.value = statusReadError(cause) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) loading.value = false }
}
onMounted(load)
onUnmounted(() => read.cancel())
</script>
<template>
  <header class="career-page-header"><div><p class="career-eyebrow">YOUR NEXT CHAPTER</p><h1>成长工作台</h1><p>把目标、准备和每一次进步，放在同一个地方。</p></div><t-button variant="outline" :disabled="scopeChanged" :loading="loading" @click="load">刷新总览</t-button></header>
  <section class="career-hero"><div><h2>从真实记录，看见下一步。</h2><p>整理经历、审阅岗位证据，逐步记录面试与学习。这里展示当前账号在当前工作空间的私有记录。</p><t-button theme="primary" @click="$router.push('/career/profile')">管理档案与目标 →</t-button></div><div class="career-hero-art" aria-hidden="true"><div class="career-orbit"><span>↗</span></div><span class="career-art-note">每一步，都有依据</span></div></section>
  <CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" />
  <div v-else-if="loading" class="career-state" role="status"><t-loading size="small" /><p>正在读取私有记录总览…</p></div>
  <div v-else-if="error" class="career-state" role="alert"><h2>工作台数据加载失败</h2><p>{{ error }}</p><t-button variant="outline" @click="load">重新加载</t-button></div>
  <template v-else-if="data">
    <section class="career-metrics" aria-label="已保存数据概览"><article v-for="metric in metrics" :key="metric.label" class="career-card career-metric"><div class="career-metric-title"><span>{{ metric.label }}</span><span aria-hidden="true">{{ metric.icon }}</span></div><div class="career-metric-value" :class="{ 'is-unavailable': metric.value === '待接入' }">{{ metric.value }}</div><div class="career-metric-caption">{{ metric.caption }}</div></article></section>
    <div class="career-two-column"><section class="career-card"><div class="career-card-heading"><h2>继续准备</h2><span class="career-badge">{{ data.profile_exists ? '档案已保存' : '尚未建立档案' }}</span></div><p class="career-subtitle">{{ data.goal_count ? `已保存 ${data.goal_count} 个目标，可在个人档案调整优先级与状态。` : '还没有求职目标。先从一个具体的目标岗位开始。' }}</p><nav class="dashboard-links" aria-label="求职工作流"><RouterLink class="career-text-link" to="/career/resumes">管理简历与版本 →</RouterLink><RouterLink class="career-text-link" to="/career/jobs">整理目标岗位 →</RouterLink><RouterLink class="career-text-link" to="/career/match">审阅人岗证据 →</RouterLink><RouterLink class="career-text-link" to="/career/applications">更新投递与待办 →</RouterLink><RouterLink class="career-text-link" to="/career/interview">查看模拟面试 →</RouterLink><RouterLink class="career-text-link" to="/career/progress">记录学习进度 →</RouterLink></nav></section><section class="career-card"><div class="career-card-heading"><h2>如何理解这些数字</h2></div><ul class="career-boundary-list"><li>0 表示当前查询没有记录；“待接入”表示所需数据结构不可用，不能当作 0。</li><li>简历按记录计数，不按文件版本或成功解析次数。投递包含所有手动阶段，不代表企业已收到或确认。</li><li>已结束模拟面试按现存结束会话计数，不代表通过面试或能力达标。</li><li>有效打卡包括当前计划中的进度与完成事件，排除撤销事件、历史快照重复与已删除计划；不是掌握技能数、学习时长或连续天数。</li></ul></section></div>
  </template>
  <div class="career-notice" style="margin-top: 22px"><span aria-hidden="true">ⓘ</span><span>数量来自私有持久化数据，不等于 AI 效果或完整产品验收。<RouterLink class="career-text-link" to="/career/settings">查看只读部署能力状态 →</RouterLink></span></div>
</template>
<style scoped>
.dashboard-links { display: grid; gap: 16px; margin-top: 22px; }
</style>
