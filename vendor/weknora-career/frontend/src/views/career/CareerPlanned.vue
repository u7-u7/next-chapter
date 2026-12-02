<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { getCareerCapabilities } from '@/api/career'
import type { CareerCapabilities } from '@/types/career'
import { careerPages } from './catalog'
import { careerError, latestRead, requireSuccess } from './state'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
const route = useRoute()
const page = computed(() => careerPages.find(item => item.id === route.meta.careerId) || careerPages[2]!)
const capabilities = ref<CareerCapabilities | null>(null)
const loading = ref(false)
const error = ref('')
const read = latestRead()
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(() => { read.cancel(); capabilities.value = null; error.value = ''; loading.value = false })
const statuses = { foundation: '基础建设', planned: '规划中', available: '接口声明可用', unavailable: '不可用' }
async function load() {
  if (!scope.ensureCurrent()) return
  const request = read.start(); loading.value = true; error.value = ''; capabilities.value = null
  try { const result = requireSuccess(await getCareerCapabilities(scope, request.signal)); if (request.isCurrent() && scope.ensureCurrent()) capabilities.value = result.data }
  catch (cause) { if (request.isCurrent() && scope.ensureCurrent()) error.value = careerError(cause) }
  finally { if (request.isCurrent() && scope.ensureCurrent()) loading.value = false }
}
onMounted(() => { if (page.value.id === 'settings') load() })
onUnmounted(() => read.cancel())
</script>
<template>
  <header class="career-page-header"><div><p class="career-eyebrow">BUILDING WITH EVIDENCE</p><h1>{{ page.title }}</h1><p>{{ page.description }}</p></div><span class="career-badge is-planned">规划原型 · 未实现</span></header>
  <div class="career-notice"><span aria-hidden="true">ⓘ</span><span><strong>这是页面结构原型，不是已完成的业务功能。</strong> {{ page.boundary }}</span></div>
  <section class="career-card career-prototype-canvas"><div class="career-card-heading"><div><h2>{{ page.title }}工作流</h2><p class="career-subtitle">先确认设计与数据边界，再实现业务链路。</p></div><span class="career-badge is-planned">页面原型</span></div><ol class="career-prototype-grid" style="list-style: none; padding: 0; margin: 0"><li v-for="(step, index) in page.steps" :key="step" class="career-prototype-stage"><span class="career-step-number">0{{ index + 1 }}</span><h3>{{ step }}</h3><p>待开发 · 无业务数据</p></li></ol><div class="career-prototype-note"><span>{{ page.prerequisite }}</span><t-button disabled variant="outline">尚未接入</t-button></div></section>
  <div class="career-two-column"><section class="career-card"><div class="career-card-heading"><h2>实现前的约定</h2><span aria-hidden="true" style="color: var(--c-cyan)">◈</span></div><ul class="career-boundary-list"><li>只使用当前用户有权访问的来源，数据按用户与工作空间隔离。</li><li>输出必须可追溯；没有证据的内容标记为建议或待确认问题。</li><li>加载、失败、重试、取消与完成分别展示，不把排队当作完成。</li><li>{{ page.boundary }}</li></ul></section><section class="career-card"><div class="career-card-heading"><h2>现在可以做什么</h2></div><p class="career-subtitle" style="margin-bottom: 20px">先完善档案与目标，为后续工作流准备真实的输入。</p><t-button theme="primary" variant="outline" @click="$router.push('/career/profile')">管理档案与目标 →</t-button><p v-if="page.id === 'knowledge'" class="career-help" style="margin-top: 18px"><RouterLink class="career-text-link" to="/platform/knowledge-bases">打开 WeKnora 原生知识库 ↗</RouterLink><br />此入口不表示 Career 检索已完成集成。</p></section></div>
  <section v-if="page.id === 'settings'" class="career-card" style="margin-top: 22px"><div class="career-card-heading"><div><h2>后端能力声明</h2><p class="career-subtitle">接口声明不是模型、数据库或 RAG 端到端健康检查。</p></div><t-button size="small" variant="outline" :loading="loading" @click="load">刷新状态</t-button></div><CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" /><p v-else-if="loading" role="status" class="career-help">正在读取能力接口…</p><p v-else-if="error" role="alert" class="career-error career-notice">{{ error }}</p><template v-else-if="capabilities"><div class="career-notice">API {{ capabilities.api_version }} · {{ capabilities.stage }}<br />原生上下文架构：{{ capabilities.native_context ? '默认选用' : '未选用' }} · OpenViking：{{ capabilities.openviking_context ? '接口声明启用（未独立验证）' : '未启用' }}</div><div class="career-capability-list"><div v-for="item in capabilities.modules" :key="item.id" :title="item.reason"><span>{{ careerPages.find(p => p.id === item.id)?.title || item.id }}</span><span class="career-badge is-planned">{{ statuses[item.status] }}</span></div></div></template></section>
</template>
