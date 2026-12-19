<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Plus, Search, Table2, ListChecks, Columns3, CalendarDays, Pencil, Trash2, LoaderCircle, RefreshCw, BriefcaseBusiness, CalendarClock, ArrowUpRight, SlidersHorizontal, ChevronDown, ChevronLeft, ChevronRight, BellRing, Clock3, X, FileUp } from '@lucide/vue'
import type { Application } from '../../../shared/contracts'
import { applicationProgressLabels, applicationProgressOrder, applicationStatusFor, examPolicyLabels, milestoneLabels } from '../../../shared/application-tracker'
import type { MilestoneKey } from '../../../shared/application-tracker'
import { api, ApiError, errorMessage } from '../lib/api'
import { isDeadlineSoon, needsFollowUp, nextFollowUp, waitingDays } from '../lib/applicationSchedule'
import ApplicationStats from '../components/ApplicationStats.vue'
import ApplicationEditor from '../components/ApplicationEditor.vue'
import ApplicationCalendar from '../components/ApplicationCalendar.vue'
import ApplicationTransfer from '../components/ApplicationTransfer.vue'

const route = useRoute(), router = useRouter()
type ManagementView = 'collection' | 'progress' | 'calendar' | 'board'
type QuickView = 'all' | 'followup' | 'deadline'
type SortOrder = 'updated' | 'deadline' | 'progress' | 'followup'
const viewOptions: { id: ManagementView; label: string; icon: typeof Table2 }[] = [
  { id: 'collection', label: '机会收集表', icon: Table2 },
  { id: 'progress', label: '投递进度表', icon: ListChecks },
  { id: 'calendar', label: '日历', icon: CalendarDays },
  { id: 'board', label: '看板', icon: Columns3 },
]
const stages: { id: Application['status']; name: string; color: string }[] = [
  { id: 'saved', name: '待投递', color: '#a99c88' }, { id: 'applied', name: '已投递', color: '#b5896c' },
  { id: 'interview', name: '面试中', color: '#bc785c' }, { id: 'offer', name: 'Offer', color: '#6d9884' },
  { id: 'closed', name: '已结束', color: '#9b9c97' },
]
const milestoneKeys = Object.keys(milestoneLabels) as MilestoneKey[]
const applications = ref<Application[]>([]), loading = ref(true), loaded = ref(false), error = ref(''), feedback = ref(''), intentError = ref('')
const view = ref<ManagementView>(viewOptions.find(item => item.id === route.query.view)?.id || 'collection')
const search = ref(''), progressFilter = ref(''), recruitmentFilter = ref(''), cityFilter = ref(''), industryFilter = ref(''), cohortFilter = ref(''), educationFilter = ref(''), examFilter = ref('')
const quickView = ref<QuickView>('all'), sort = ref<SortOrder>('updated'), moreFilters = ref(false), page = ref(1), pageSize = ref(25)
const transferOpen = ref(false), transferBusy = ref(false)
const action = ref<'details' | 'apply' | 'reschedule'>('details')
const editorOpen = ref(false), editing = ref<Application | null>(null), editorEpoch = ref(0), deleting = ref(''), resolvingIntent = ref(false)
const clock = ref(new Date()), boardLimit = ref<Record<Application['status'], number>>({ saved: 20, applied: 20, interview: 20, offer: 20, closed: 20 })
const operationsBlocked = computed(() => editorOpen.value || transferOpen.value || !!deleting.value || resolvingIntent.value)
const dateTimeFormat = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
let alive = true, controller: AbortController | undefined, intentController: AbortController | undefined, clockTimer: ReturnType<typeof setInterval> | undefined, handledIntent = ''

function textOrUnknown(value: string) { return value.trim() || '未注明' }
function recruitmentLabel(value: string) { return ({ social: '社招', campus: '校招', internship: '实习', unknown: '未注明' } as Record<string, string>)[value] || textOrUnknown(value) }
function statusFor(item: Application) { return applicationStatusFor(item.tracking.progress) }
function progressLabel(item: Application) { return applicationProgressLabels[item.tracking.progress] }
function unique(values: string[], selected = '') { return [...new Set(selected ? [...values, selected] : values)].sort((a, b) => a.localeCompare(b, 'zh-CN')) }
const recruitmentOptions = computed(() => unique(applications.value.map(item => recruitmentLabel(item.tracking.recruitmentType)), recruitmentFilter.value))
const cityOptions = computed(() => unique(applications.value.flatMap(item => item.tracking.locations.length ? item.tracking.locations : ['未注明']), cityFilter.value))
const industryOptions = computed(() => unique(applications.value.map(item => textOrUnknown(item.tracking.industry)), industryFilter.value))
const cohortOptions = computed(() => unique(applications.value.map(item => textOrUnknown(item.tracking.cohort)), cohortFilter.value))
const educationOptions = computed(() => unique(applications.value.map(item => textOrUnknown(item.tracking.education)), educationFilter.value))
const followUpCount = computed(() => applications.value.filter(item => needsFollowUp(item, clock.value)).length)
const deadlineCount = computed(() => applications.value.filter(item => isDeadlineSoon(item, clock.value)).length)
const advancedFilterCount = computed(() => [recruitmentFilter.value, cityFilter.value, industryFilter.value, cohortFilter.value, educationFilter.value, examFilter.value].filter(Boolean).length)
const filterCount = computed(() => [search.value.trim(), progressFilter.value, recruitmentFilter.value, cityFilter.value, industryFilter.value, cohortFilter.value, educationFilter.value, examFilter.value].filter(Boolean).length + (quickView.value === 'all' ? 0 : 1))
const filtered = computed(() => {
  const keyword = search.value.trim().toLocaleLowerCase()
  return applications.value.filter(item => {
    const tracking = item.tracking
    if (keyword && ![item.company, item.role, item.notes, tracking.recruitmentType, ...tracking.locations, tracking.industry, tracking.cohort, tracking.education, tracking.salary].join(' ').toLocaleLowerCase().includes(keyword)) return false
    if (progressFilter.value.startsWith('status:') && statusFor(item) !== progressFilter.value.slice(7)) return false
    if (progressFilter.value.startsWith('progress:') && tracking.progress !== progressFilter.value.slice(9)) return false
    if (recruitmentFilter.value && recruitmentLabel(tracking.recruitmentType) !== recruitmentFilter.value) return false
    if (cityFilter.value && !(tracking.locations.length ? tracking.locations : ['未注明']).includes(cityFilter.value)) return false
    if (industryFilter.value && textOrUnknown(tracking.industry) !== industryFilter.value) return false
    if (cohortFilter.value && textOrUnknown(tracking.cohort) !== cohortFilter.value) return false
    if (educationFilter.value && textOrUnknown(tracking.education) !== educationFilter.value) return false
    if (examFilter.value && tracking.examPolicy !== (examFilter.value === 'unspecified' ? '' : examFilter.value)) return false
    if (quickView.value === 'followup' && !needsFollowUp(item, clock.value)) return false
    return quickView.value !== 'deadline' || isDeadlineSoon(item, clock.value)
  }).sort(compareApplications)
})
const totalPages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize.value)))
const paginated = computed(() => filtered.value.slice((page.value - 1) * pageSize.value, page.value * pageSize.value))
const currentViewLabel = computed(() => viewOptions.find(item => item.id === view.value)?.label || '机会收集表')

function progressRank(item: Application) {
  return item.status === 'closed' ? -1 : applicationProgressOrder.indexOf(item.tracking.progress)
}
function compareApplications(a: Application, b: Application) {
  let difference = 0
  if (sort.value === 'deadline') {
    const left = a.tracking.deadlineOn, right = b.tracking.deadlineOn
    difference = left && right ? left.localeCompare(right) : left ? -1 : right ? 1 : 0
  } else if (sort.value === 'progress') difference = progressRank(b) - progressRank(a)
  else if (sort.value === 'followup') difference = (nextFollowUp(a, clock.value) ?? Infinity) - (nextFollowUp(b, clock.value) ?? Infinity)
  return difference || b.updatedAt.localeCompare(a.updatedAt) || a.id.localeCompare(b.id)
}
function dateOnly(value: string | null) { return value ? value.replaceAll('-', '/') : '—' }
function dateTime(value: string | number | null) {
  if (value === null) return '—'
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? '时间不可用' : dateTimeFormat.format(parsed)
}
function nextTime(item: Application) {
  const days = waitingDays(item, clock.value)
  if (!item.nextAt && days !== null && item.tracking.progress === 'awaiting_result') return '面试后已等 ' + days + ' 天'
  if (item.tracking.progress === 'awaiting_result' && !item.nextAt) return '等待面试反馈'
  const value = nextFollowUp(item, clock.value)
  return value !== null ? dateTime(value) : days !== null ? '投递后已等 ' + days + ' 天' : '—'
}
function safeLink(value: string) {
  try { const target = new URL(value); return ['https:', 'http:'].includes(target.protocol) && !target.username && !target.password ? target.href : '' }
  catch { return '' }
}
function applicationLinks(item: Application) {
  const source = item.origin ? safeLink(item.origin.sourceUrl) : ''
  const board = item.origin?.sourceLinkKind === 'board'
  const apply = safeLink(item.tracking.applyUrl), notice = safeLink(item.tracking.announcementUrl)
  const links = [
    { label: apply === source && board ? '来源列表' : '投递', url: apply },
    { label: notice === source && board ? '来源列表' : '公告', url: notice },
    { label: board ? '来源列表' : '来源岗位', url: source },
  ]
  const seen = new Set<string>()
  return links.filter(link => { if (!link.url || seen.has(link.url)) return false; seen.add(link.url); return true })
}
async function copyLink(item: Application) {
  try {
    await navigator.clipboard.writeText(applicationLinks(item)[0].url)
    feedback.value = '已复制招聘链接。'
  } catch { error.value = '复制失败，请长按链接手动复制。' }
}
function clearFilters() {
  search.value = ''; progressFilter.value = ''; recruitmentFilter.value = ''; cityFilter.value = ''; industryFilter.value = ''; cohortFilter.value = ''; educationFilter.value = ''; examFilter.value = ''; quickView.value = 'all'
}
async function selectView(value: ManagementView) {
  if (editorOpen.value) return
  view.value = value
  await router.replace({ query: { ...route.query, view: value } })
}
function viewKey(event: KeyboardEvent, index: number) {
  const movement = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0
  let next = movement ? (index + movement + viewOptions.length) % viewOptions.length : index
  if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = viewOptions.length - 1
  else if (!movement) return
  event.preventDefault(); const target = viewOptions[next]
  if (target) { void selectView(target.id); nextTick(() => document.getElementById(`applications-tab-${target.id}`)?.focus()) }
}
let pendingApplication = ''
async function clearIntent() {
  action.value = 'details'
  if (typeof route.query.application !== 'string') return
  handledIntent = route.query.application
  const query = { ...route.query }; delete query.application
  await router.replace({ query })
}
async function open(item?: Application, intent: 'details' | 'apply' | 'reschedule' = 'details') {
  if (operationsBlocked.value) return
  action.value = intent; feedback.value = ''; intentError.value = ''
  if (!item) { editing.value = null; editorEpoch.value++; editorOpen.value = true; return }
  if (route.query.application === item.id) { await retryIntent(); return }
  pendingApplication = item.id
  try { await router.replace({ query: { ...route.query, application: item.id } }) }
  finally { if (pendingApplication === item.id) pendingApplication = '' }
}
function releaseEditor() { action.value = 'details'; editorOpen.value = false; editing.value = null; handledIntent = '' }
async function closeEditor() {
  action.value = 'details'; editorOpen.value = false; editing.value = null
  await nextTick(); await clearIntent()
}
async function onSaved(item: Application, note?: string) {
  controller?.abort(); loading.value = false
  const existing = applications.value.some(row => row.id === item.id)
  applications.value = existing ? applications.value.map(row => row.id === item.id ? item : row) : [item, ...applications.value]
  loaded.value = true; feedback.value = note || '已保存。'
  await closeEditor(); void load(true)
}
async function resolveIntent() {
  const id = route.query.application
  if (!loaded.value || typeof id !== 'string' || id === handledIntent || editorOpen.value || transferOpen.value || resolvingIntent.value || deleting.value) return
  handledIntent = id; intentError.value = ''
  if (!/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/i.test(id)) { intentError.value = '记录链接格式不正确，请从表格中选择一条记录。'; return }
  intentController?.abort(); intentController = new AbortController(); const request = intentController
  resolvingIntent.value = true
  try {
    const result = await api<Application>(`/api/applications/${encodeURIComponent(id)}`, { signal: request.signal })
    if (!alive || request.signal.aborted || route.query.application !== id) return
    if (!applications.value.some(row => row.id === result.id)) applications.value = [result, ...applications.value]
    editing.value = result; editorEpoch.value++; editorOpen.value = true
  } catch (cause) {
    if (!alive || request.signal.aborted) return
    action.value = 'details'
    intentError.value = cause instanceof ApiError && cause.status === 404 ? '这条记录已删除，或当前账号无法访问。' : errorMessage(cause)
  } finally { if (alive && !request.signal.aborted) resolvingIntent.value = false }
}
async function retryIntent() {
  if (editorOpen.value || resolvingIntent.value) return
  handledIntent = ''; await resolveIntent()
}
async function load(quiet = false) {
  controller?.abort(); controller = new AbortController(); const request = controller
  if (!quiet) loading.value = true
  error.value = ''
  try {
    const result = await api<{ applications: Application[] }>('/api/applications?summary=1', { signal: request.signal })
    if (alive && !request.signal.aborted) { applications.value = result.applications; loaded.value = true }
  } catch (cause) {
    if (alive && !request.signal.aborted) {
      error.value = errorMessage(cause)
      if (cause instanceof ApiError && [401, 403].includes(cause.status)) { applications.value = []; loaded.value = false; editorOpen.value = false; editing.value = null }
    }
  } finally { if (alive && !request.signal.aborted) { loading.value = false; void resolveIntent() } }
}
function transferRecords(records: Application[]) {
  controller?.abort(); loading.value = false; applications.value = records; loaded.value = true; error.value = ''
}
function transferSaved(item: Application) {
  controller?.abort(); loading.value = false
  applications.value = applications.value.some(row => row.id === item.id) ? applications.value.map(row => row.id === item.id ? item : row) : [item, ...applications.value]
  loaded.value = true
}
function closeTransfer() { if (!transferBusy.value) { transferOpen.value = false; void load(true) } }
function toggleTransfer() {
  if (transferBusy.value || !loaded.value || editorOpen.value || deleting.value || resolvingIntent.value) return
  if (transferOpen.value) closeTransfer()
  else { transferOpen.value = true; feedback.value = '' }
}
async function remove(item: Application) {
  const copies = [(item.tracking.hasSubmission || item.tracking.submission) && '投递快照及其中的附件', (item.tracking.hasReview || item.tracking.interviewReview) && '真实面试复盘'].filter(Boolean).join('、')
  if (operationsBlocked.value || !window.confirm(`删除「${item.company} · ${item.role}」这条求职记录？${copies ? copies + '也会一并删除。' : ''}无法撤销。原岗位、简历和已发送的面试会话会保留。`)) return
  deleting.value = item.id; error.value = ''
  try {
    await api(`/api/applications/${encodeURIComponent(item.id)}`, { method: 'DELETE', body: JSON.stringify({ expectedRevision: item.revision }) })
    if (!alive) return
    controller?.abort(); loading.value = false; applications.value = applications.value.filter(row => row.id !== item.id)
    feedback.value = '已删除。'
    await clearIntent(); void load(true)
  } catch (cause) {
    if (alive) error.value = cause instanceof ApiError && cause.status === 409 ? '记录已在别处更新，本次未删除。请重新读取后核对。' : errorMessage(cause)
  }
  finally { if (alive) deleting.value = '' }
}
watch([loaded, () => route.query.import], ([ready, requested]) => {
  if (ready && requested === '1' && !operationsBlocked.value && !route.query.application) {
    transferOpen.value = true
    const query = { ...route.query }; delete query.import
    void router.replace({ query })
  }
})
watch([search, progressFilter, recruitmentFilter, cityFilter, industryFilter, cohortFilter, educationFilter, examFilter, quickView, sort, pageSize], () => { page.value = 1; boardLimit.value = { saved: 20, applied: 20, interview: 20, offer: 20, closed: 20 } })
watch(totalPages, value => { if (page.value > value) page.value = value })
watch(() => route.query.view, value => { view.value = viewOptions.find(option => option.id === value)?.id || 'collection' })
watch(() => route.query.application, (value, previous) => {
  if (value !== pendingApplication) action.value = 'details'
  if (value !== previous && resolvingIntent.value) { intentController?.abort(); resolvingIntent.value = false }
  if (value === undefined) handledIntent = ''
  void resolveIntent()
})
onMounted(() => { void load(); clockTimer = setInterval(() => { clock.value = new Date() }, 60_000) })
onUnmounted(() => { alive = false; controller?.abort(); intentController?.abort(); if (clockTimer) clearInterval(clockTimer) })
</script>

<template>
  <div class="application-management">
    <header class="page-header management-header"><div><h1>求职管理表</h1><p>从岗位大全加入或手动收集，集中查看截止日期和各轮面试。</p></div><div class="management-header-actions"><button class="button secondary management-header-refresh" aria-label="刷新求职记录" :disabled="loading || editorOpen" @click="load()"><RefreshCw :size="17" :class="{ spin: loading }"/><span>{{ loading ? '正在刷新' : '刷新记录' }}</span></button><button type="button" class="button secondary management-transfer-trigger" aria-label="导入或导出求职记录" :aria-expanded="transferOpen" :disabled="loading || !loaded || editorOpen || !!deleting || resolvingIntent || transferBusy" @click="toggleTransfer"><FileUp :size="17"/><span>导入 / 导出</span></button><button class="button management-header-add" aria-label="添加求职记录" :disabled="operationsBlocked" @click="open()"><Plus :size="18"/><span class="management-add-full">添加求职记录</span><span class="management-add-short" aria-hidden="true">添加</span></button></div></header>
    <ApplicationTransfer v-if="transferOpen" :applications="applications" :filtered="filtered" @close="closeTransfer" @records="transferRecords" @saved="transferSaved" @activity="transferBusy = $event"/>
    <div v-if="loaded" class="management-count-filters" role="group" aria-label="快捷筛选"><button :class="{ active: quickView === 'all' }" :aria-pressed="quickView === 'all'" :disabled="editorOpen" @click="quickView = 'all'">全部 <strong>{{ applications.length }}</strong></button><button :class="{ active: quickView === 'followup' }" :aria-pressed="quickView === 'followup'" :disabled="editorOpen" @click="quickView = quickView === 'followup' ? 'all' : 'followup'">待跟进 <strong>{{ followUpCount }}</strong></button><button :class="{ active: quickView === 'deadline' }" :aria-pressed="quickView === 'deadline'" :disabled="editorOpen" @click="quickView = quickView === 'deadline' ? 'all' : 'deadline'">七天内截止 <strong>{{ deadlineCount }}</strong></button></div>
    <div v-if="error" class="error management-read-error" role="alert"><span>{{ error }}<small v-if="loaded">刷新未完成，仍显示上次读取的记录。</small></span><button class="text-button" :disabled="loading" @click="load()">重新读取</button></div><p v-if="feedback" class="success" role="status">{{ feedback }}</p><p v-if="intentError" class="notice" role="alert">{{ intentError }} <button class="text-button" :disabled="resolvingIntent || editorOpen" @click="retryIntent">重新打开记录</button> <button class="text-button" @click="clearIntent">关闭记录链接</button></p><p v-if="resolvingIntent" class="loading-state" role="status"><LoaderCircle :size="18" class="spin"/>正在打开这条求职记录…</p>
    <nav class="management-views" role="tablist" aria-label="求职管理视图"><button v-for="(option, index) in viewOptions" :id="`applications-tab-${option.id}`" :key="option.id" role="tab" :aria-selected="view === option.id" :tabindex="view === option.id ? 0 : -1" aria-controls="application-management-panel" :disabled="editorOpen" :class="{ active: view === option.id }" @click="selectView(option.id)" @keydown="viewKey($event, index)"><component :is="option.icon" :size="19" :stroke-width="1.6"/>{{ option.label }}</button></nav>
    <section class="management-filters" aria-label="筛选求职记录"><div class="management-search-row"><label class="management-search"><Search :size="19"/><input v-model="search" aria-label="搜索公司、岗位、城市或备注" placeholder="搜索公司、岗位、城市或备注…" :disabled="editorOpen"/><button v-if="search" class="icon-button" aria-label="清除搜索" :disabled="editorOpen" @click="search = ''"><X :size="16"/></button></label><label class="management-inline-filter"><span class="management-sr-only">当前进度</span><select id="management-progress-filter" v-model="progressFilter" :disabled="editorOpen"><option value="">全部进度</option><optgroup label="按大阶段"><option v-for="stage in stages" :key="stage.id" :value="`status:${stage.id}`">{{ stage.name }}（全部）</option></optgroup><optgroup label="具体进度"><option v-for="progress in applicationProgressOrder" :key="progress" :value="`progress:${progress}`">{{ applicationProgressLabels[progress] }}</option></optgroup></select></label><label class="management-sort"><span class="management-sr-only">排序</span><select v-model="sort" aria-label="求职记录排序" :disabled="editorOpen"><option value="updated">最近更新</option><option value="deadline">截止日期 · 先到先看</option><option value="progress">进度最快优先</option><option value="followup">下一步时间</option></select></label><button class="management-more-filters" aria-label="更多筛选条件" :aria-expanded="moreFilters" aria-controls="management-advanced-filters" :disabled="editorOpen" @click="moreFilters = !moreFilters"><SlidersHorizontal :size="17"/><span class="management-more-label">更多条件</span><span v-if="advancedFilterCount" class="management-advanced-count">{{ advancedFilterCount }}</span><ChevronDown :size="15" :class="{ expanded: moreFilters }"/></button></div>
      <div v-if="moreFilters" id="management-advanced-filters" class="management-filter-grid management-advanced-filters"><label><span>招聘类型</span><select v-model="recruitmentFilter" :disabled="editorOpen"><option value="">全部类型</option><option v-for="value in recruitmentOptions" :key="value" :value="value">{{ value }}</option></select></label><label><span>工作城市</span><select v-model="cityFilter" :disabled="editorOpen"><option value="">全部城市</option><option v-for="value in cityOptions" :key="value" :value="value">{{ value }}</option></select></label><label><span>行业</span><select v-model="industryFilter" :disabled="editorOpen"><option value="">全部行业</option><option v-for="value in industryOptions" :key="value" :value="value">{{ value }}</option></select></label><label><span>届次</span><select v-model="cohortFilter" :disabled="editorOpen"><option value="">全部届次</option><option v-for="value in cohortOptions" :key="value" :value="value">{{ value }}</option></select></label><label><span>学历</span><select v-model="educationFilter" :disabled="editorOpen"><option value="">全部学历</option><option v-for="value in educationOptions" :key="value" :value="value">{{ value }}</option></select></label><label><span>笔试安排</span><select v-model="examFilter" :disabled="editorOpen"><option value="">全部安排</option><option value="unspecified">未注明</option><option v-for="policy in ['required', 'exempt', 'assessment'] as const" :key="policy" :value="policy">{{ examPolicyLabels[policy] }}</option></select></label></div>
    </section>
    <ApplicationStats v-if="filtered.length" :applications="filtered" :now="clock" @open="open"/>
    <div class="management-results-heading"><p v-if="loaded">{{ filtered.length }} 条记录<span v-if="filterCount"> · 全部 {{ applications.length }} 条</span></p><p v-else>正在读取</p><div><span v-if="view === 'collection' || view === 'progress'" class="management-scroll-hint">左右滑动查看其他列</span><button v-if="filterCount" class="text-button" :disabled="editorOpen" @click="clearFilters">清除筛选（{{ filterCount }}）</button></div></div>
    <section id="application-management-panel" role="tabpanel" :aria-labelledby="`applications-tab-${view}`" class="management-panel">
      <div v-if="loading && !loaded" class="loading-state management-loading" role="status"><LoaderCircle :size="22" class="spin"/>正在读取你的求职记录…</div>
      <div v-else-if="!loaded && error" class="card empty-state"><BriefcaseBusiness :size="38" :stroke-width="1.2"/><h2>读取记录失败</h2><p>请点击重新读取，或稍后再试。</p><button class="button secondary" :disabled="loading" @click="load()">重新读取</button></div>
      <ApplicationCalendar v-else-if="view === 'calendar' && loaded" :applications="filtered" @open="open"/>
      <div v-else-if="loaded && !applications.length" class="card empty-state"><BriefcaseBusiness :size="42" :stroke-width="1.1"/><h2>还没有求职记录</h2><p>从岗位大全选择机会，或手动添加公司与岗位。</p><div class="row management-empty-actions"><button class="button" :disabled="operationsBlocked" @click="open()"><Plus :size="17"/>手动添加</button><RouterLink class="button secondary" to="/opportunities">从岗位大全选择<ArrowUpRight :size="16"/></RouterLink></div></div>
      <div v-else-if="loaded && !filtered.length" class="card empty-state"><Search :size="34" :stroke-width="1.25"/><h2>没有符合筛选的记录</h2><p>更换关键词或清除筛选后再看。</p><button class="button secondary" :disabled="editorOpen" @click="clearFilters">清除筛选，查看全部</button></div>
      <div v-else-if="view === 'board'" class="application-board" aria-label="按阶段展示的求职看板"><section v-for="stage in stages" :key="stage.id" class="board-column"><header><span class="stage-dot" :style="{ background: stage.color }"/><h3>{{ stage.name }}</h3><span>{{ filtered.filter(item => statusFor(item) === stage.id).length }}</span></header><article v-for="item in filtered.filter(item => statusFor(item) === stage.id).slice(0, boardLimit[stage.id])" :key="item.id" class="management-board-card"><button class="management-record-open" :disabled="operationsBlocked" @click="open(item)"><strong>{{ item.company }}</strong><span>{{ item.role }}</span><small v-if="item.tracking.hasSubmission || item.tracking.submission">已存投递快照</small></button><span class="progress-badge" :class="`group-${statusFor(item)}`">{{ progressLabel(item) }}</span><p v-if="item.tracking.locations.length" class="management-board-location">{{ item.tracking.locations.join(' / ') }}</p><p v-if="item.tracking.deadlineOn" class="management-board-date" :class="{ soon: isDeadlineSoon(item, clock) }"><Clock3 :size="15"/>截止 {{ dateOnly(item.tracking.deadlineOn) }}</p><p v-if="nextFollowUp(item, clock) !== null" class="management-board-date" :class="{ due: needsFollowUp(item, clock) }"><CalendarClock :size="15"/>{{ nextTime(item) }}</p><p v-if="item.notes" class="management-board-notes">{{ item.notes }}</p><div class="management-board-actions"><button class="text-button" :disabled="operationsBlocked" @click="open(item)"><Pencil :size="15"/>详情与编辑</button><button class="icon-button" :aria-label="`删除${item.company}的求职记录`" :disabled="operationsBlocked" @click="remove(item)"><LoaderCircle v-if="deleting === item.id" class="spin" :size="16"/><Trash2 v-else :size="16"/></button></div></article><p v-if="!filtered.some(item => statusFor(item) === stage.id)" class="board-empty">还没有这一阶段的记录</p><button v-if="filtered.filter(item => statusFor(item) === stage.id).length > boardLimit[stage.id]" class="management-board-more" @click="boardLimit[stage.id] += 20">再显示 20 条</button></section></div>
      <template v-else>
        <div class="management-sheet-scroller" role="region" :aria-label="`${currentViewLabel}，可以横向滚动`" tabindex="0"><table class="management-sheet" :class="{ 'progress-sheet': view === 'progress' }"><caption class="management-sr-only">{{ currentViewLabel }}，共 {{ filtered.length }} 条符合筛选的求职记录</caption><thead><tr><th scope="col" class="management-record-column">公司 / 岗位</th><template v-if="view === 'collection'"><th scope="col">截止日期</th><th scope="col">投递 / 公告</th><th scope="col">招聘类型</th><th scope="col">工作城市</th><th scope="col">行业</th><th scope="col">届次</th><th scope="col">学历</th><th scope="col">薪资</th><th scope="col">笔试安排</th></template><template v-else><th scope="col">最新状态</th><th scope="col">下次安排</th><th v-for="key in milestoneKeys" :key="key" scope="col">{{ milestoneLabels[key] }}时间</th><th scope="col">截止日期</th></template><th v-if="view === 'collection'" scope="col">最新状态</th><th scope="col">备注</th><th scope="col" class="management-action-column">操作</th></tr></thead><tbody><tr v-for="item in paginated" :key="item.id" :data-application-id="item.id"><th scope="row" class="management-record-column"><button class="management-record-open" :disabled="operationsBlocked" @click="open(item)"><strong>{{ item.company }}</strong><span>{{ item.role }}</span><small v-if="item.tracking.hasSubmission || item.tracking.submission">已存投递快照</small></button></th><template v-if="view === 'collection'"><td class="management-deadline-cell"><strong :class="{ soon: isDeadlineSoon(item, clock) }">{{ dateOnly(item.tracking.deadlineOn) }}</strong><small v-if="item.tracking.deadlineNote">{{ item.tracking.deadlineNote }}</small><small v-if="item.tracking.opensOn">开放：{{ dateOnly(item.tracking.opensOn) }}</small></td><td class="management-link-cell"><div class="management-link-actions"><a v-for="link in applicationLinks(item)" :key="link.url" :href="link.url" target="_blank" rel="noopener noreferrer">{{ link.label }}<ArrowUpRight :size="14"/></a><span v-if="!applicationLinks(item).length">—</span></div></td><td>{{ recruitmentLabel(item.tracking.recruitmentType) === '未注明' ? '—' : recruitmentLabel(item.tracking.recruitmentType) }}</td><td class="management-wrap-cell">{{ item.tracking.locations.join(' / ') || '—' }}</td><td>{{ item.tracking.industry || '—' }}</td><td>{{ item.tracking.cohort || '—' }}</td><td>{{ item.tracking.education || '—' }}</td><td class="management-wrap-cell">{{ item.tracking.salary || '—' }}</td><td>{{ item.tracking.examPolicy ? examPolicyLabels[item.tracking.examPolicy] : '—' }}</td></template><template v-else><td><span class="progress-badge" :class="`group-${statusFor(item)}`">{{ progressLabel(item) }}</span></td><td class="management-time-cell" :class="{ due: needsFollowUp(item, clock) }">{{ nextTime(item) }}</td><td v-for="key in milestoneKeys" :key="key" class="management-time-cell" :class="{ unrecorded: !item.tracking[key] }">{{ dateTime(item.tracking[key]) }}</td><td class="management-deadline-cell"><strong :class="{ soon: isDeadlineSoon(item, clock) }">{{ dateOnly(item.tracking.deadlineOn) }}</strong><small v-if="item.tracking.deadlineNote">{{ item.tracking.deadlineNote }}</small></td></template><td v-if="view === 'collection'"><span class="progress-badge" :class="`group-${statusFor(item)}`">{{ progressLabel(item) }}</span></td><td class="management-notes-cell"><span :title="item.notes || undefined">{{ item.notes || '—' }}</span></td><td class="management-action-column"><button class="text-button" :disabled="operationsBlocked" :aria-label="`查看与编辑${item.company}的${item.role}`" @click="open(item)">详情与编辑</button><button class="text-button danger" :disabled="operationsBlocked" :aria-label="`删除${item.company}的${item.role}`" @click="remove(item)">{{ deleting === item.id ? '正在删除' : '删除' }}</button></td></tr></tbody></table></div>
        <div class="management-mobile-records"><article v-for="item in paginated" :key="item.id" class="card management-mobile-card" :data-application-id="item.id"><header><button class="management-record-open" :disabled="operationsBlocked" @click="open(item)"><strong>{{ item.company }}</strong><span>{{ item.role }}</span><small v-if="item.tracking.hasSubmission || item.tracking.submission">已存投递快照</small></button><span class="progress-badge" :class="`group-${statusFor(item)}`">{{ progressLabel(item) }}</span></header>
          <div class="mobile-next">
            <strong :class="{ due: needsFollowUp(item, clock) }">下一步 · {{ nextTime(item) }}</strong>
            <div>
              <button v-if="item.status === 'saved'" class="text-button" :disabled="operationsBlocked" @click="open(item, 'apply')">标记已投递</button>
              <button class="text-button" :disabled="operationsBlocked" @click="open(item, 'reschedule')">改期 / 更新</button>
              <button v-if="applicationLinks(item).length" class="text-button" @click="copyLink(item)">复制链接</button>
            </div>
          </div>
          <dl v-if="view === 'collection'">
            <div v-if="item.tracking.recruitmentType"><dt>招聘类型</dt><dd>{{ recruitmentLabel(item.tracking.recruitmentType) }}</dd></div>
            <div v-if="item.tracking.locations.length"><dt>工作城市</dt><dd>{{ item.tracking.locations.join(' / ') }}</dd></div>
            <div v-if="item.tracking.deadlineOn || item.tracking.deadlineNote" class="full"><dt>投递截止</dt><dd :class="{ soon: isDeadlineSoon(item, clock) }">{{ [item.tracking.deadlineOn && dateOnly(item.tracking.deadlineOn), item.tracking.deadlineNote].filter(Boolean).join(' · ') }}</dd></div>
            <div v-if="item.tracking.industry || item.tracking.cohort"><dt>行业 / 届次</dt><dd>{{ [item.tracking.industry, item.tracking.cohort].filter(Boolean).join(' / ') }}</dd></div>
            <div v-if="item.tracking.education"><dt>学历</dt><dd>{{ item.tracking.education }}</dd></div>
            <div v-if="item.tracking.salary"><dt>薪资</dt><dd>{{ item.tracking.salary }}</dd></div>
            <div v-if="item.tracking.examPolicy"><dt>笔试安排</dt><dd>{{ examPolicyLabels[item.tracking.examPolicy] }}</dd></div>
          </dl><template v-else><dl><div class="full"><dt>截止日期</dt><dd>{{ dateOnly(item.tracking.deadlineOn) }}<span v-if="item.tracking.deadlineNote"> · {{ item.tracking.deadlineNote }}</span></dd></div></dl><details class="management-mobile-timeline"><summary>投递与各轮时间</summary><ol><li v-for="key in milestoneKeys" :key="key"><span>{{ milestoneLabels[key] }}</span><time v-if="item.tracking[key]" :datetime="item.tracking[key] || undefined">{{ dateTime(item.tracking[key]) }}</time><span v-else>未记录</span></li></ol></details></template><div class="management-mobile-links"><a v-for="link in applicationLinks(item)" :key="link.url" :href="link.url" target="_blank" rel="noopener noreferrer">{{ link.label }}<ArrowUpRight :size="15"/></a><RouterLink v-if="item.origin" :to="`/opportunities/${encodeURIComponent(item.origin.opportunityId)}`">查看岗位来源<ArrowUpRight :size="15"/></RouterLink></div><p v-if="item.notes" class="management-mobile-notes">{{ item.notes }}</p><footer><button class="button secondary small" :disabled="operationsBlocked" @click="open(item)"><Pencil :size="16"/>详情与编辑</button><button class="icon-button" :aria-label="`删除${item.company}的求职记录`" :disabled="operationsBlocked" @click="remove(item)"><LoaderCircle v-if="deleting === item.id" class="spin" :size="17"/><Trash2 v-else :size="17"/></button></footer></article></div>
        <nav v-if="filtered.length" class="management-pagination" aria-label="求职记录分页"><span>{{ (page - 1) * pageSize + 1 }}–{{ Math.min(page * pageSize, filtered.length) }} / {{ filtered.length }} 条</span><label>每页<select v-model.number="pageSize" aria-label="每页求职记录数量"><option :value="25">25 条</option><option :value="50">50 条</option><option :value="100">100 条</option></select></label><div><button class="button secondary small" :disabled="page <= 1 || editorOpen" @click="page--"><ChevronLeft :size="16"/>上一页</button><span>{{ page }} / {{ totalPages }}</span><button class="button secondary small" :disabled="page >= totalPages || editorOpen" @click="page++">下一页<ChevronRight :size="16"/></button></div></nav>
      </template>
    </section>
    <ApplicationEditor v-if="editorOpen" :key="`${editing?.id || 'new'}:${editorEpoch}`" :application="editing" :reschedule="action === 'reschedule'" :quick-apply="action === 'apply' && editing?.status === 'saved'" :initial-section="view === 'collection' && action === 'details' && !editing?.tracking.submission ? 'collection' : 'progress'" @saved="onSaved" @cancel="closeEditor" @navigate="releaseEditor" @refresh="load(true)"/>
  </div>
</template>

<style scoped>
.management-record-open small { color: var(--success); font-size: var(--text-caption); }
.mobile-next { margin-top: 1rem; padding: .65rem .8rem 0; background: var(--soft); border-radius: 8px; }
.mobile-next strong { font-size: var(--text-control); font-weight: 500; }
.mobile-next div { display: flex; align-items: center; flex-wrap: wrap; gap: 0 .9rem; }
.mobile-next button { min-height: 44px; font-size: var(--text-control); }

.application-management{min-width:0;max-width:100%}.management-header-actions{display:flex;gap:.5rem;align-items:center;flex-wrap:nowrap;flex-shrink:0}.management-read-error{display:flex;align-items:center;justify-content:space-between;gap:1rem}.management-read-error small{display:block;font-size:var(--text-secondary)}.management-views{display:flex;gap:.25rem;border-bottom:1px solid var(--line);margin-top:0;overflow-x:auto;max-width:100%;padding:0 0 .5rem;padding-bottom:.25rem}.management-views>button{display:flex;align-items:center;gap:.625rem;white-space:nowrap;border:0;background:transparent;color:var(--muted);font-size:var(--text-body);padding:.625rem 1rem;min-height:2.75rem;border-radius:8px}.management-views>button.active{background:var(--card);color:var(--ink);font-weight:500}.management-filters{border:1px solid var(--line);background:var(--surface);border-radius:11px;padding:.625rem;margin-top:.5rem}.management-search-row{display:grid;gap:.75rem;align-items:center;grid-template-columns:minmax(12rem,1fr) minmax(10rem,12.5rem) minmax(11rem,13.5rem) auto}.management-search{display:flex;align-items:center;gap:.75rem;padding:0 .875rem;border:1px solid var(--line);border-radius:8px;background:var(--canvas);color:var(--muted);flex:1;min-width:0;min-height:2.75rem}.management-search input{width:100%;min-width:0;border:0;background:transparent;font-size:var(--text-body);line-height:1.7;padding:.5rem 0;outline-offset:3px}.management-search .icon-button{width:2rem;height:2rem;flex-shrink:0}.management-sort{display:block;align-items:center;gap:.75rem;color:var(--muted);font-size:var(--text-secondary);flex-shrink:0;min-width:0}.management-sort select,.management-filter-grid select,.management-pagination select{background:var(--canvas);border:1px solid var(--line);border-radius:7px;min-height:3rem;padding:.625rem .75rem;font-size:var(--text-body);max-width:100%;color:var(--ink)}.management-sort select{min-width:0;width:100%}.management-filter-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:.75rem;align-items:end;margin-top:.75rem}.management-filter-grid>label{display:flex;flex-direction:column;gap:.5rem;min-width:0;font-size:var(--text-secondary);color:var(--muted)}.management-filter-grid select{width:100%;min-width:0}.management-more-filters{display:flex;justify-content:center;align-items:center;gap:.625rem;border:1px solid var(--line);background:transparent;color:var(--muted);min-height:2.75rem;padding:.5rem .75rem;font-size:var(--text-control);white-space:nowrap}.management-more-filters svg:last-child{transition:transform .15s}.management-more-filters svg.expanded{transform:rotate(180deg)}.management-advanced-filters{grid-template-columns:repeat(3,minmax(0,1fr));padding-top:.75rem;border-top:1px solid var(--line)}.management-results-heading{display:flex;align-items:center;gap:.75rem;flex-wrap:wrap;justify-content:space-between;margin:.5rem 0;min-height:2rem}.management-results-heading .management-scroll-hint{margin-left:0}.management-panel{min-width:0;max-width:100%}.management-loading{min-height:14rem}.management-empty-actions{justify-content:center}.management-sheet-scroller{overflow-x:auto;max-width:100%;min-width:0;overscroll-behavior-x:contain;border:1px solid var(--line);border-radius:11px;background:var(--surface)}.management-sheet{width:100%;min-width:125rem;border-collapse:separate;border-spacing:0;font-size:var(--text-body);line-height:1.7}.management-sheet th,.management-sheet td{padding:.75rem 1rem;border-bottom:1px solid var(--line);vertical-align:top;text-align:left;line-height:1.6}.management-sheet thead th{background:var(--soft);color:var(--muted);font-size:var(--text-control);font-weight:500;white-space:nowrap}.management-sheet tbody tr:last-child>*{border-bottom:0}.management-sheet tbody tr:hover>*{background:#f7f3eb}.management-sheet .management-record-column{position:sticky;left:0;width:16rem;min-width:16rem;max-width:19rem;z-index:2;background:var(--surface);border-right:1px solid var(--line)}.management-sheet thead .management-record-column{background:var(--soft);z-index:3}.management-sheet .management-action-column{position:sticky;right:0;min-width:8.5rem;width:8.5rem;background:var(--surface);z-index:2;border-left:1px solid var(--line)}.management-sheet thead .management-action-column{background:var(--soft);z-index:3}.management-action-column .text-button{display:block;font-size:var(--text-control);min-height:2.75rem;white-space:nowrap}.management-record-open{display:flex;flex-direction:column;gap:.25rem;border:0;background:transparent;padding:0;text-align:left;min-width:0;width:100%;color:var(--ink)}.management-record-open strong{font-size:var(--text-body);font-weight:500;line-height:1.7;overflow-wrap:anywhere}.management-record-open>span{font-size:var(--text-body);font-weight:400;line-height:1.5;color:var(--muted);overflow-wrap:anywhere}.management-wrap-cell{max-width:15rem;min-width:10rem;overflow-wrap:anywhere}.management-link-cell{min-width:12rem;max-width:16rem}.management-time-cell{min-width:11.5rem;white-space:nowrap;font-size:var(--text-body);font-variant-numeric:tabular-nums}.management-time-cell.unrecorded{color:var(--muted)}.management-deadline-cell{min-width:12rem;max-width:17rem}.management-deadline-cell strong{font-size:var(--text-body);font-weight:400}.management-deadline-cell small{display:block;font-size:var(--text-secondary);color:var(--muted);white-space:normal;overflow-wrap:anywhere;margin-top:.375rem}.management-notes-cell{min-width:16rem;max-width:25rem;overflow-wrap:anywhere}.management-notes-cell>span{display:-webkit-box;white-space:pre-wrap;max-height:none;overflow:hidden;font-size:var(--text-body);-webkit-line-clamp:3;-webkit-box-orient:vertical}.progress-badge{display:inline-flex;align-items:center;width:fit-content;white-space:nowrap;line-height:1.65;padding:.25rem .625rem;font-size:var(--text-body);border:1px solid var(--line);border-radius:6px;background:var(--soft);color:var(--muted)}.progress-badge.group-applied{color:#816349;background:#f5eadf;border-color:#e6d4c2}.progress-badge.group-interview{color:var(--primary);background:#f8e8df;border-color:#e9caba}.progress-badge.group-offer{color:var(--success);background:#eaf1e8;border-color:#d2dfcd}.progress-badge.group-closed{color:var(--muted);background:#eeece7}.due,.soon{color:var(--primary)}.management-mobile-records{display:none}.management-pagination{display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:1rem;padding:1.25rem .125rem;font-size:var(--text-secondary);color:var(--muted)}.management-pagination>label{display:flex;align-items:center;gap:.5rem}.management-pagination>div{display:flex;align-items:center;gap:.875rem}.management-pagination select{min-height:2.75rem;font-size:var(--text-control)}.application-board{display:grid;grid-template-columns:repeat(5,minmax(17rem,1fr));gap:1rem;overflow-x:auto;max-width:100%;min-width:0;overscroll-behavior-x:contain;padding-bottom:1rem;align-items:start}.board-column{min-width:0;border:1px solid var(--line);border-radius:11px;padding:1rem;background:var(--soft)}.board-column>header{display:flex;align-items:center;gap:.5rem;margin-bottom:1rem}.board-column>header h3{font-size:var(--text-body);font-weight:500;margin:0}.board-column>header>span:last-child{margin-left:auto;font-size:var(--text-secondary);color:var(--muted)}.stage-dot{width:.5rem;height:.5rem;border-radius:50%;flex-shrink:0}.management-board-card{border:1px solid var(--line);border-radius:9px;background:var(--surface);padding:1rem;margin-bottom:.875rem}.management-board-card .progress-badge{margin-top:.875rem;font-size:var(--text-control)}.management-board-location{font-size:var(--text-secondary);color:var(--muted);margin:.875rem 0 0}.management-board-date{display:flex;align-items:flex-start;gap:.5rem;font-size:var(--text-secondary);line-height:1.8;margin:.75rem 0 0;overflow-wrap:anywhere}.management-board-date>svg{margin-top:.25rem}.management-board-notes{color:var(--muted);font-size:var(--text-secondary);white-space:pre-wrap;line-height:1.8;max-height:9rem;overflow:auto;margin:.875rem 0}.management-board-actions{display:flex;justify-content:space-between;align-items:center;gap:.5rem;border-top:1px solid var(--line);padding-top:.5rem;margin-top:1rem}.management-board-actions .text-button{display:flex;align-items:center;gap:.5rem;font-size:var(--text-control)}.board-empty{font-size:var(--text-secondary);line-height:1.8;color:var(--muted);padding:1.5rem .25rem;text-align:center;margin:0}.management-board-more{border:1px dashed #c9bdac;background:transparent;color:var(--primary);font-size:var(--text-control);width:100%;min-height:2.75rem;padding:.5rem}.management-sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap}
@media(max-width:1100px){.management-filter-grid{grid-template-columns:repeat(2,minmax(0,1fr))}.management-advanced-filters{grid-template-columns:repeat(3,minmax(0,1fr));padding-top:.75rem}.management-sort select{min-width:11.5rem}.management-results-heading .management-scroll-hint{margin-left:0}.management-sheet .management-record-column{min-width:14rem;width:14rem}.management-sheet{min-width:120rem}}
@media(max-width:700px){.management-header-actions{width:100%}.management-header-actions>.button{flex:1;justify-content:center;white-space:nowrap}.management-views{gap:.25rem;margin-top:1.25rem}.management-views>button{padding:.625rem 1rem;font-size:var(--text-control);gap:.5rem;min-height:2.75rem}.management-filters{padding:1rem}.management-search-row{flex-direction:column;align-items:stretch;gap:.75rem}.management-search{min-height:3rem}.management-sort{justify-content:space-between}.management-sort select{flex:1;min-width:0;margin-left:.25rem}.management-filter-grid{gap:.75rem}.management-results-heading{margin-top:1.25rem;gap:.75rem;margin:.5rem 0;min-height:2rem;align-items:center}.management-scroll-hint{display:none}.management-sheet-scroller{display:none}.management-mobile-records{display:grid;gap:1rem}.management-mobile-card{padding:1.125rem}.management-mobile-card>header{display:flex;justify-content:space-between;align-items:flex-start;gap:.875rem}.management-mobile-card>header>.progress-badge{font-size:var(--text-body);flex-shrink:0;max-width:48%;white-space:normal}.management-mobile-card dl{display:grid;grid-template-columns:1fr 1fr;gap:1rem;margin:1.125rem 0}.management-mobile-card dl>div{min-width:0}.management-mobile-card dl>.full{grid-column:1/-1}.management-mobile-card dt{font-size:var(--text-secondary);color:var(--muted);margin-bottom:.25rem}.management-mobile-card dd{font-size:var(--text-body);color:var(--ink);margin:0;line-height:1.8;overflow-wrap:anywhere}.management-mobile-card dd.soon,.management-mobile-card dd.due{color:var(--primary)}.management-mobile-links{display:flex;gap:.75rem 1rem;flex-wrap:wrap;border-top:1px solid var(--line);padding-top:.625rem}.management-mobile-links:empty{display:none}.management-mobile-links>a{display:flex;align-items:center;gap:.25rem;font-size:var(--text-control);min-height:2.75rem;color:var(--primary)}.management-mobile-notes{font-size:var(--text-body);line-height:1.8;color:var(--muted);white-space:pre-wrap;max-height:12rem;overflow:auto;margin:.75rem 0}.management-mobile-card>footer{display:flex;justify-content:space-between;gap:1rem;align-items:center;border-top:1px solid var(--line);padding-top:.875rem;margin-top:.75rem}.management-mobile-timeline{font-size:var(--text-control);margin:1rem 0;color:var(--muted)}.management-mobile-timeline>summary{min-height:2.75rem;padding:.5rem 0}.management-mobile-timeline ol{list-style:none;padding:0;margin:.25rem 0}.management-mobile-timeline li{display:flex;justify-content:space-between;align-items:baseline;gap:1rem;padding:.625rem 0;border-bottom:1px solid var(--line);font-size:var(--text-secondary)}.management-mobile-timeline li>time{font-size:var(--text-body);text-align:right;font-variant-numeric:tabular-nums}.management-pagination{gap:.875rem;font-size:var(--text-secondary)}.management-pagination>span{width:100%}.management-pagination>div{width:100%;justify-content:space-between}.management-pagination>label{margin-left:auto}.management-pagination .button{padding:.5rem .75rem}.application-board{grid-template-columns:repeat(5,17rem)}.management-read-error{align-items:flex-start;flex-direction:column;gap:.25rem}}
.management-header { margin: 0 0 .75rem; align-items: center; gap: 1rem; }
.management-header h1 { line-height: 1.35; margin-bottom: .375rem; }
.management-header p { line-height: 1.6; }
.management-add-short { display: none; }
.management-count-filters { display: flex; align-items: center; gap: .5rem; overflow-x: auto; max-width: 100%; margin: 0 0 .5rem; padding: 0 0 .125rem; }
.management-count-filters > button { display: inline-flex; gap: .5rem; align-items: center; padding: .5rem .875rem; min-height: 2.75rem; border: 1px solid transparent; border-radius: 7px; background: transparent; color: var(--muted); font-size: var(--text-body); white-space: nowrap; }
.management-count-filters > button.active { border-color: #ddc9b5; background: #f1e6d8; color: var(--primary); }
.management-count-filters strong { font-size: var(--text-title-sm); font-weight: 500; color: var(--ink); }
.management-inline-filter { display: block; min-width: 0; }
.management-inline-filter > select { width: 100%; min-width: 0; min-height: 2.75rem; border: 1px solid var(--line); border-radius: 7px; background: var(--canvas); padding: .5rem .75rem; font-size: var(--text-body); color: var(--ink); }
.management-sort > select { min-height: 2.75rem; padding-block: .5rem; }
.management-advanced-count { display: inline-grid; place-items: center; min-width: 1.5rem; min-height: 1.5rem; background: var(--card); border-radius: 4px; color: var(--primary); font-size: var(--text-secondary); }
.management-results-heading > p { margin: 0; color: var(--muted); font-size: var(--text-secondary); }
.management-results-heading > p > span { margin-left: .25rem; }
.management-results-heading > div { display: flex; gap: 1rem; align-items: center; margin-left: auto; font-size: var(--text-secondary); color: var(--muted); }
.management-results-heading .text-button { min-height: 2rem; padding-block: .25rem; }
.management-link-actions { display: flex; gap: .25rem .875rem; flex-wrap: wrap; align-items: center; }
.management-link-actions > a { display: inline-flex; align-items: center; gap: .25rem; color: var(--primary); font-size: var(--text-control); min-height: 2rem; white-space: nowrap; }
@media (max-width:1100px) { .management-search-row { grid-template-columns: minmax(10rem,1fr) minmax(9rem,11rem) minmax(10rem,12rem) auto; gap: .5rem; } .management-more-filters { gap: .375rem; padding-inline: .625rem; } }
@media (max-width:850px) { .management-search-row { grid-template-columns: minmax(0,1fr) minmax(0,1fr) auto; } .management-search { grid-column: 1 / -1; } .management-advanced-filters { grid-template-columns: repeat(2,minmax(0,1fr)); } }
@media (max-width:700px) {
 .management-header { flex-wrap: nowrap; align-items: center; margin-bottom: .75rem; gap: .75rem; }
 .management-header > div:first-child { min-width: 0; }
 .management-header h1 { margin-bottom: 0; white-space: nowrap; }
 .management-header p { display: none; }
 .management-header-actions { width: auto; gap: .375rem; }
 .management-header-actions > .button { flex: none; padding-inline: .625rem; min-width: 2.75rem; min-height: 2.75rem; }
 .management-header-refresh > span, .management-transfer-trigger > span, .management-add-full { display: none; }
 .management-add-short { display: inline; }
 .management-count-filters { gap: .25rem; margin-bottom: .375rem; }
 .management-count-filters > button { font-size: var(--text-control); padding-inline: .625rem; }
 .management-views { margin-top: 0; gap: .25rem; justify-content: space-between; }
 .management-views > button { gap: 0; padding: .625rem .375rem; font-size: var(--text-control); }
 .management-views > button > svg { display: none; }
 .management-filters { padding: .625rem; }
 .management-search-row { display: grid; grid-template-columns: minmax(0,1fr) minmax(0,1fr) auto; gap: .5rem; }
 .management-search { grid-column: 1 / -1; min-height: 2.75rem; }
 .management-sort { display: block; }
 .management-sort select { margin-left: 0; width: 100%; }
 .management-more-label { display: none; }
 .management-more-filters { gap: .25rem; padding-inline: .5rem; min-width: 2.75rem; }
 .management-results-heading { margin: .5rem 0; min-height: 1.75rem; }
 .management-results-heading > div { gap: .5rem; }
 .management-scroll-hint { display: none; }
 .management-mobile-card > header > .progress-badge { font-size: var(--text-body); }
 .management-mobile-notes { display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; max-height: none; }
}
@media (max-width:380px) { .management-add-short { display:none; } .management-header-actions > .button { padding-inline:.625rem; } }
</style>
