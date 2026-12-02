<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { getCareerCapabilities, getCareerExtractionCapabilities } from '@/api/career'
import { getCareerGenerationCapabilities } from '@/api/careerGeneration'
import { interviewGenerationCapabilities } from '@/api/careerInterviewGeneration'
import { careerResearchClient } from '@/api/careerResearch'
import type { CareerCapabilities, CareerExtractionCapabilities } from '@/types/career'
import type { CareerGenerationCapabilities } from '@/types/careerGeneration'
import { latestRead, requireSuccess } from './state'
import { validCapabilities, validExtraction, validGeneration, statusReadError, capabilityReason } from './status'
import { useCareerScope } from './useCareerScope'
import { careerPages } from './catalog'
import CareerScopeNotice from './CareerScopeNotice.vue'
import CareerPreferencesEditor from './CareerPreferencesEditor.vue'
import CareerCredentialEditor from './CareerCredentialEditor.vue'
import CareerRetentionEditor from './CareerRetentionEditor.vue'
const capabilities = ref<CareerCapabilities | null>(null)
const extraction = ref<CareerExtractionCapabilities | null>(null)
const composition = ref<CareerGenerationCapabilities | null>(null)
const interview = ref<CareerGenerationCapabilities | null>(null)
const research = ref<CareerGenerationCapabilities | null>(null)
type Panel = 'modules' | 'extraction' | 'composition' | 'interview' | 'research'
const pending = ref<Record<Panel, boolean>>({ modules: false, extraction: false, composition: false, interview: false, research: false })
const errors = ref<Record<Panel, string>>({ modules: '', extraction: '', composition: '', interview: '', research: '' })
const loading = computed(() => Object.values(pending.value).some(Boolean))
const read = latestRead()
function clear() {
  capabilities.value = null; extraction.value = null; composition.value = null; interview.value = null; research.value = null
  errors.value = { modules: '', extraction: '', composition: '', interview: '', research: '' }
  pending.value = { modules: false, extraction: false, composition: false, interview: false, research: false }
}
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(() => { read.cancel(); clear() })
const researchClient = careerResearchClient(scope)
const statuses: Record<string, string> = { foundation: '基础流程', planned: '规划中', available: '服务声明可用', unavailable: '不可用' }
const modelPanels = computed(() => [
  { id: 'composition' as const, title: '简历内容编排', value: composition.value, route: '/career/resume-editor' },
  { id: 'interview' as const, title: '模拟面试生成', value: interview.value, route: '/career/interview' },
  { id: 'research' as const, title: '个人资料研究 Agent', value: research.value, route: '/career/knowledge' },
])
async function refresh() {
  if (!scope.ensureCurrent()) return
  const request = read.start(); clear()
  pending.value = { modules: true, extraction: true, composition: true, interview: true, research: true }
  async function fetchPanel<T>(id: Panel, get: () => Promise<{ success: boolean; data: T }>, valid: (value: unknown) => boolean, save: (value: T) => void) {
    try {
      const result = requireSuccess(await get())
      if (!valid(result.data)) throw new Error('invalid capability response')
      if (request.isCurrent() && scope.ensureCurrent()) save(result.data)
    } catch (cause) {
      if (request.isCurrent() && scope.ensureCurrent()) errors.value[id] = statusReadError(cause)
    } finally {
      if (request.isCurrent() && scope.ensureCurrent()) pending.value[id] = false
    }
  }
  await Promise.all([
    fetchPanel('modules', () => getCareerCapabilities(scope, request.signal), validCapabilities, value => { capabilities.value = value }),
    fetchPanel('extraction', () => getCareerExtractionCapabilities(scope, request.signal), validExtraction, value => { extraction.value = value }),
    fetchPanel('composition', () => getCareerGenerationCapabilities(scope, request.signal), validGeneration, value => { composition.value = value }),
    fetchPanel('interview', () => interviewGenerationCapabilities(scope, request.signal), validGeneration, value => { interview.value = value }),
    fetchPanel('research', () => researchClient.capabilities(request.signal), validGeneration, value => { research.value = value }),
  ])
}
onMounted(refresh)
onUnmounted(() => { read.cancel(); clear() })
</script>
<template>
  <header class="career-page-header"><div><p class="career-eyebrow">PREFERENCES &amp; CAPABILITIES</p><h1>Career 设置与状态</h1><p>保存我的模型、隐私与请求预算，并核对部署能力。</p></div><t-button variant="outline" :disabled="scopeChanged" :loading="loading" @click="refresh">刷新部署状态</t-button></header>
  <div class="career-notice"><span aria-hidden="true">ⓘ</span><span>个人偏好与部署许可分别生效；保存不会调用模型。下面的部署能力面板只读，解析状态可能短时探测就绪，但不处理文档或测试模型。</span></div>
  <CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" />
  <template v-else>
    <CareerPreferencesEditor />
    <CareerCredentialEditor />
    <CareerRetentionEditor />
    <section class="career-card settings-card"><div class="career-card-heading"><h2>原生文档解析</h2><span class="career-badge">只读</span></div>
      <p v-if="pending.extraction" role="status">正在读取解析部署状态…</p>
      <p v-else-if="errors.extraction" class="career-error" role="alert">{{ errors.extraction }}</p>
      <template v-else-if="extraction"><p><strong>{{ extraction.ready ? '服务声明就绪' : extraction.configured ? '已配置，尚未就绪' : '尚未配置' }}</strong></p><dl class="settings-facts"><div><dt>解析器版本</dt><dd>{{ extraction.parser_version || '未提供' }}</dd></div><div><dt>单次超时</dt><dd>{{ extraction.timeout_seconds }} 秒</dd></div><div><dt>最多尝试次数</dt><dd>{{ extraction.max_attempts }}</dd></div><div><dt>最多活动任务</dt><dd>{{ extraction.max_active_runs }}</dd></div></dl><p class="career-help">{{ capabilityReason(extraction.reason) }}</p><RouterLink class="career-text-link" to="/career/resume-analysis">前往原文与证据 →</RouterLink></template>
    </section>
    <div class="settings-grid"><section v-for="panel in modelPanels" :key="panel.id" class="career-card settings-card"><div class="career-card-heading"><h2>{{ panel.title }}</h2><span class="career-badge">只读</span></div>
      <p v-if="pending[panel.id]" role="status">正在读取模型可用范围…</p><p v-else-if="errors[panel.id]" class="career-error" role="alert">{{ errors[panel.id] }}</p>
      <template v-else-if="panel.value"><p><strong>{{ panel.value.available ? '服务声明有可用模型' : '当前不可用' }}</strong></p><p class="career-help">{{ capabilityReason(panel.value.reason) }}</p><p v-if="!panel.value.models.length" class="career-help">未返回可用模型；不使用默认模型或演示响应代替。</p><ul v-else class="settings-models"><li v-for="model in panel.value.models" :key="model.id"><strong>{{ model.model_name }}</strong><span>提供方：{{ model.provider }}</span><span>发送目标（纯文本）：{{ model.destination }}</span></li></ul><p class="career-help">此页没有测试或调用模型。进入业务流程后，仍需选择模型、核对最终发送内容并明确同意。</p><RouterLink class="career-text-link" :to="panel.route">查看对应业务流程 →</RouterLink></template>
    </section></div>
    <section class="career-card settings-card"><div class="career-card-heading"><h2>模块声明与上下文边界</h2></div><p v-if="pending.modules" role="status">正在读取模块声明…</p><p v-else-if="errors.modules" class="career-error" role="alert">{{ errors.modules }}</p><template v-else-if="capabilities"><p>API {{ capabilities.api_version }} · 阶段 {{ capabilities.stage }}</p><p class="career-help">原生上下文架构声明：{{ capabilities.native_context ? '已选择' : '未选择' }}；OpenViking 声明：{{ capabilities.openviking_context ? '已启用（未独立验证）' : '未启用' }}。架构选择不代表 Career 私有 RAG 已接通。</p><p v-if="!capabilities.modules.length" class="career-help">接口没有返回模块声明，不能据此判断任何模块已完成。</p><ul v-else class="settings-modules"><li v-for="module in capabilities.modules" :key="module.id"><span>{{ careerPages.find(page => page.id === module.id)?.title }}</span><span class="career-badge">{{ statuses[module.status] }}</span></li></ul><p class="career-help">模块声明可能落后于实际代码，也不等于验收结果；应结合各业务页面的当前说明和实际验证。</p></template></section>
    <section class="career-card settings-card"><h2>数据与操作边界</h2><ul class="career-boundary-list"><li>个人表单只保存偏好；部署状态读取不创建模型运行、同意或解析任务，密钥在独立个人表单输入与加密保存。</li><li>简历、岗位、面试与成长数据仍需当前用户和工作空间的独立授权。</li><li>数据库删除结果不代表备份、已下载文件或外部模型副本已擦除。</li><li>如果状态读取失败，请重试或请部署管理员核对配置；不会自动开启模型或外部记忆。</li></ul><t-button variant="outline" :loading="loading" @click="refresh">重新读取部署状态</t-button></section>
  </template>
</template>
<style scoped>
.settings-card { margin-top: 22px; }
.settings-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 22px; }
.settings-facts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; }
.settings-facts dt { color: var(--c-muted); font-size: var(--app-text-sm); }
.settings-facts dd { margin: 6px 0 0; overflow-wrap: anywhere; }
.settings-models, .settings-modules { padding: 0; list-style: none; }
.settings-models li { display: flex; flex-direction: column; gap: 8px; padding: 14px 0; border-bottom: 1px solid var(--c-line); overflow-wrap: anywhere; }
.settings-models span { color: var(--c-muted); font-size: var(--app-text-sm); }
.settings-modules li { display: flex; flex-wrap: wrap; gap: 12px; justify-content: space-between; padding: 12px 0; border-bottom: 1px solid var(--c-line); }
@media (max-width: 800px) { .settings-grid, .settings-facts { grid-template-columns: 1fr; } }
</style>
