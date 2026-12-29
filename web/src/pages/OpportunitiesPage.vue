<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, ArrowRight, Bookmark, Building2, Check, ChevronDown, ExternalLink, FileText, ListFilter, LoaderCircle, MapPin, RefreshCw, Search, Star } from '@lucide/vue'
import CatalogSync from '../components/CatalogSync.vue'
import CatalogWatchlist from '../components/CatalogWatchlist.vue'
import CatalogRecommendations from '../components/CatalogRecommendations.vue'
import { recommendationFocuses } from '../../../shared/opportunities'
import CatalogPicker from '../components/CatalogPicker.vue'
import type { Opportunity, OpportunityAvailability, OpportunityDetail, OpportunityFilters, OpportunityJoinResult, OpportunityOverview, OpportunityPage, OpportunityQuery, OpportunitySource, RecruitmentType } from '../../../shared/opportunities'
import { api, ApiError, errorMessage } from '../lib/api'

const props = defineProps<{ id?: string }>()
const route = useRoute(), router = useRouter()
const availabilityNames: Record<OpportunityAvailability, string> = { active: '来源仍列出', unknown: '待核实', missing: '本轮未发现', closed: '来源标记关闭' }
const recruitmentNames: Record<RecruitmentType, string> = { social: '社招', campus: '校招', internship: '实习', unknown: '未注明' }
const sourceStatusNames: Record<OpportunitySource['status'], string> = { idle: '尚未同步', syncing: '同步中', ready: '最近同步完成', partial: '同步不完整', failed: '最近同步失败' }
const overview = ref<OpportunityOverview | null>(null), facets = ref<OpportunityFilters | null>(null), metadataLoading = ref(false), metadataError = ref('')
const result = ref<OpportunityPage | null>(null), listLoading = ref(false), listError = ref('')
const detail = ref<OpportunityDetail | null>(null), detailReading = ref(false), detailError = ref(''), joining = ref(false), joinError = ref(''), joinFeedback = ref(''), joinNeedsRead = ref(false)
const searchText = ref(''), salary = ref(''), education = ref(''), experience = ref('')
const watchVersion = ref(0), favoriteBusy = ref(new Set<string>()), favoriteError = ref('')
let syncTimer: ReturnType<typeof setTimeout> | undefined
const showSources = ref(false), moreFilters = ref(false)
type PickerKey = 'location' | 'company' | 'category' | 'sourceId' | 'availability'
interface FilterChoice { value: string; label: string; count?: number }
const picker = ref<PickerKey | null>(null)
const pickerLabels: Record<PickerKey, string> = { location: '城市', company: '公司', category: '岗位方向', sourceId: '招聘来源', availability: '岗位状态' }
const advancedKeys = ['category', 'company', 'sourceId', 'availability'] as const
const recruitmentTabs: { value: RecruitmentType | ''; label: string }[] = [
  { value: '', label: '全部' }, { value: 'campus', label: '校招' }, { value: 'internship', label: '实习' }, { value: 'social', label: '社招' }, { value: 'unknown', label: '未注明' },
]
let alive = true, metadataEpoch = 0, listEpoch = 0, detailEpoch = 0, contextEpoch = 0, pollAttempts = 0
let metadataController: AbortController | undefined, listController: AbortController | undefined, detailController: AbortController | undefined, joinController: AbortController | undefined
let pollTimer: ReturnType<typeof setTimeout> | undefined
const pollLimit = 20

function queryText(value: unknown) { return typeof value === 'string' ? value : '' }
function positiveInteger(value: unknown, fallback: number, maximum: number) { const parsed = Number(queryText(value)); return Number.isInteger(parsed) && parsed > 0 && parsed <= maximum ? parsed : fallback }
const query = computed<OpportunityQuery>(() => {
  const raw = route.query, availability = queryText(raw.availability), recruitmentType = queryText(raw.recruitmentType)
  return {
    q: queryText(raw.q).trim() || undefined, location: queryText(raw.location) || undefined,
    company: queryText(raw.company) || undefined, category: queryText(raw.category) || undefined, sourceId: queryText(raw.sourceId) || undefined,
    recruitmentType: ['social', 'campus', 'internship', 'unknown'].includes(recruitmentType) ? recruitmentType as RecruitmentType : undefined,
    salary: queryText(raw.salary).trim() || undefined, education: queryText(raw.education).trim() || undefined, experience: queryText(raw.experience).trim() || undefined,
    focus: raw.resumeId ? recommendationFocuses.find(value => value === raw.focus) : undefined,
    favoriteOnly: raw.favoriteOnly === '1' || raw.favoriteOnly === 'true', resumeId: queryText(raw.resumeId) || undefined, changedSince: queryText(raw.changedSince) || undefined,
    availability: ['active', 'unknown', 'missing', 'closed', 'all'].includes(availability) ? availability as OpportunityQuery['availability'] : 'open',
    savedOnly: raw.savedOnly === '1' || raw.savedOnly === 'true', page: positiveInteger(raw.page, 1, 100000), pageSize: positiveInteger(raw.pageSize, 20, 100),
  }
})
const companyView = computed(() => route.query.view === 'companies')
const queryKey = computed(() => JSON.stringify([query.value, companyView.value]))
const companies = computed(() => (facets.value?.companies ?? []).filter(company => !query.value.q || company.value.toLocaleLowerCase().includes(query.value.q.toLocaleLowerCase())))
const visibleCompanies = computed(() => companies.value.slice((query.value.page - 1) * query.value.pageSize, query.value.page * query.value.pageSize))
const total = computed(() => companyView.value ? companies.value.length : result.value?.total ?? 0)
const totalPages = computed(() => Math.max(1, Math.ceil(total.value / query.value.pageSize)))
const hasFilters = computed(() => !!(query.value.q || query.value.location || query.value.company || query.value.category || query.value.recruitmentType || query.value.sourceId || query.value.savedOnly || query.value.favoriteOnly || query.value.changedSince || query.value.resumeId || advancedCount.value))
const advancedCount = computed(() => advancedKeys.filter(key => query.value[key] && query.value[key] !== 'open').length + [query.value.salary, query.value.education, query.value.experience].filter(Boolean).length)
const pendingFilters = computed(() => searchText.value.trim() !== (query.value.q || '') || salary.value.trim() !== (query.value.salary || '') || education.value.trim() !== (query.value.education || '') || experience.value.trim() !== (query.value.experience || ''))
const currentSource = computed(() => overview.value?.sources.find(source => source.id === detail.value?.sourceId))
const sourceIssues = computed(() => overview.value?.sources.some(source => ['idle', 'partial', 'failed'].includes(source.status) || stale(source.snapshotAt) || stale(source.lastSuccessAt)))
const bookmark = computed(() => detail.value?.bookmark ?? null)
const ready = computed(() => bookmark.value?.state === 'ready' && bookmark.value.importedRevision > 0)
const materialsReady = computed(() => ready.value && detail.value?.documentStatus === 'ready')
const materialQuery = computed(() => ({ job: bookmark.value?.documentId ?? undefined, resume: query.value.resumeId }))
const frozenRevision = computed(() => bookmark.value && bookmark.value.importedRevision > 0 ? bookmark.value.importedRevision : 0)
const expectedRevision = computed(() => frozenRevision.value || detail.value?.revision || 0)
const canJoin = computed(() => !!detail.value && !ready.value && !joining.value && !detailReading.value && !joinNeedsRead.value && (detail.value.availability !== 'closed' || frozenRevision.value > 0))

function resetInputs() {
  searchText.value = query.value.q ?? ''; salary.value = query.value.salary ?? ''; experience.value = query.value.experience ?? ''; education.value = query.value.education ?? ''
}
watch(queryKey, () => { resetInputs(); if (!props.id) void loadList() }, { flush: 'sync' })
watch(advancedCount, value => { if (value) moreFilters.value = true }, { immediate: true })
watch(() => route.query.country, value => {
  if (value === undefined) return
  const next = { ...route.query }; delete next.country
  void router.replace({ path: route.path, query: next, hash: route.hash })
}, { immediate: true })
watch(() => props.id, () => {
  contextEpoch++; detailEpoch++; detailController?.abort(); joinController?.abort(); stopPoll()
  detail.value = null; detailReading.value = false; detailError.value = ''; joining.value = false; joinError.value = ''; joinFeedback.value = ''; joinNeedsRead.value = false; pollAttempts = 0
  resetInputs()
  if (props.id) { listEpoch++; listController?.abort(); result.value = null; void loadDetail() }
  else void loadList()
}, { immediate: true, flush: 'sync' })

function date(value: string | null | undefined, compact = false) {
  if (!value) return '未注明'
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return '时间不可读'
  const year = parsed.getFullYear() !== new Date().getFullYear() ? 'numeric' : undefined
  return new Intl.DateTimeFormat('zh-CN', compact ? { year, month: 'numeric', day: 'numeric' } : { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).format(parsed)
}
function listingDate(job: Opportunity) {
  if (job.sourceUpdatedAt && (!job.postedAt || Date.parse(job.sourceUpdatedAt) > Date.parse(job.postedAt))) return `${date(job.sourceUpdatedAt, true)}更新`
  return job.postedAt ? `${date(job.postedAt, true)}发布` : ''
}
function stale(value: string | null) { return !!value && Number.isFinite(Date.parse(value)) && Date.parse(value) < Date.now() - 7 * 86400000 }
function count(value: number | undefined) { return value === undefined ? '—' : value.toLocaleString('zh-CN') }
function sourceUrl(job: Pick<Opportunity, 'sourceUrl'>) { try { const url = new URL(job.sourceUrl); return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password ? url.href : '' } catch { return '' } }
function sourceLabel(job: Pick<Opportunity, 'sourceLinkKind'>) { return job.sourceLinkKind === 'board' ? '去来源列表查找' : '去原站' }
function sourceName(value: string) { return value.replace(/^开放快照\s*·\s*/, '') }
const choices = computed<Record<PickerKey, FilterChoice[]>>(() => {
  const options = (rows: { value: string; count: number }[] | undefined) => (rows ?? []).map(row => ({ ...row, label: row.value }))
  return {
    location: options(facets.value?.locations),
    company: options(facets.value?.companies),
    category: options(facets.value?.categories),
    sourceId: (overview.value?.sources ?? []).map(source => ({ value: source.id, label: sourceName(source.name), count: source.total })),
    availability: [...Object.entries(availabilityNames).map(([value, label]) => ({ value, label })), { value: 'all', label: '全部状态（含已关闭）' }],
  }
})
const featuredCities = computed(() => choices.value.location.slice(0, 6))
const selectedCity = computed(() => result.value?.canonicalLocation || query.value.location)
function choiceLabel(key: PickerKey) {
  const selected = key === 'location' ? selectedCity.value : query.value[key]
  return choices.value[key].find(choice => choice.value === selected)?.label ?? ''
}
function choose(value: string) {
  if (picker.value) filter(picker.value, value)
  picker.value = null
}
function switchView(companies: boolean) {
  if (companies === companyView.value) return
  picker.value = null; moreFilters.value = false
  void router.push({ path: '/opportunities', query: companies ? { view: 'companies' } : {} })
}

function detailLink(job: Opportunity) { return { path: `/opportunities/${encodeURIComponent(job.id)}`, query: { ...route.query } } }
function updateQuery(patch: Record<string, string | number | boolean | undefined>, resetPage = true) {
  const next = { ...route.query }
  delete next.country
  if (resetPage) delete next.page
  for (const [key, value] of Object.entries(patch)) {
    if (value === undefined || value === '' || value === false || key === 'page' && value === 1 || key === 'availability' && value === 'open') delete next[key]
    else next[key] = String(value)
  }
  if (!next.resumeId || 'resumeId' in patch) delete next.focus
  return router.push({ path: '/opportunities', query: next })
}
function applyFilters(patch: Record<string, string | boolean> = {}) {
  void updateQuery({ ...patch, q: searchText.value.trim(), salary: salary.value.trim(), education: education.value.trim(), experience: experience.value.trim(), changedSince: undefined })
}
function filter(key: string, value: string | boolean) { applyFilters({ [key]: value }) }
async function favorite(job: Opportunity, read = false) {
  if (favoriteBusy.value.has(job.id)) return
  const save = read || !job.favorite
  favoriteBusy.value.add(job.id); favoriteError.value = ''
  try {
    await api(`/api/opportunities/${encodeURIComponent(job.id)}/favorite`, { method: save ? 'PUT' : 'DELETE', body: save ? JSON.stringify({ revision: job.revision }) : undefined })
    if (!alive) return
    job.favorite = save; job.favoriteUpdated = false
    if (query.value.favoriteOnly && !props.id && !save && result.value?.items.length === 1 && query.value.page > 1) void updateQuery({ page: query.value.page - 1 }, false)
    else if (!props.id && (query.value.favoriteOnly && !save || !result.value?.items.includes(job))) void loadList()
    watchVersion.value++
  } catch (cause) { favoriteError.value = errorMessage(cause) }
  finally { favoriteBusy.value.delete(job.id) }
}
function clearFilters() { void router.push({ path: '/opportunities', query: companyView.value ? { view: 'companies' } : {} }) }
function chooseCompany(company: string) { void updateQuery({ company, view: undefined, q: undefined }) }
async function loadMetadata() {
  const epoch = ++metadataEpoch, controller = new AbortController(); metadataController?.abort(); metadataController = controller
  clearTimeout(syncTimer); metadataLoading.value = true; metadataError.value = ''
  const current = () => alive && epoch === metadataEpoch && !controller.signal.aborted
  const summary = api<OpportunityOverview>('/api/opportunities/overview', { signal: controller.signal })
    .then(value => { if (current()) overview.value = value })
  const filters = props.id ? Promise.resolve() : api<OpportunityFilters>('/api/opportunities/filters', { signal: controller.signal })
    .then(value => { if (current()) facets.value = value })
  const responses = await Promise.allSettled([summary, filters])
  if (!current()) return
  const errors = responses.flatMap(response => response.status === 'rejected' ? [errorMessage(response.reason)] : []).filter(Boolean)
  metadataError.value = [...new Set(errors)].join(' '); metadataLoading.value = false
  if (!props.id && overview.value?.sources.some(source => source.status === 'syncing')) {
    syncTimer = setTimeout(async () => {
      await loadMetadata()
      if (alive && !props.id && !overview.value?.sources.some(source => source.status === 'syncing')) { watchVersion.value++; void loadList() }
    }, 8000)
  }
}
async function loadList() {
  const epoch = ++listEpoch, controller = new AbortController(); listController?.abort(); listController = controller
  result.value = null; listError.value = ''; listLoading.value = !companyView.value
  if (companyView.value || props.id) return
  const parameters = new URLSearchParams()
  for (const [key, value] of Object.entries(query.value)) if (value !== undefined && value !== false && value !== '') parameters.set(key, String(value))
  try {
    const response = await api<OpportunityPage>(`/api/opportunities?${parameters}`, { signal: controller.signal })
    if (alive && epoch === listEpoch && !controller.signal.aborted && !props.id) result.value = response
  } catch (cause) { if (alive && epoch === listEpoch && !controller.signal.aborted) listError.value = errorMessage(cause) }
  finally { if (alive && epoch === listEpoch) listLoading.value = false }
}
function stopPoll() { if (pollTimer) clearTimeout(pollTimer); pollTimer = undefined }
function pollBookmark() {
  stopPoll()
  if (alive && props.id && bookmark.value?.state === 'pending' && pollAttempts < pollLimit) pollTimer = setTimeout(() => { pollAttempts++; void loadDetail() }, 2000)
}
async function loadDetail() {
  const id = props.id
  if (!id || joining.value) return
  stopPoll(); const epoch = ++detailEpoch, context = contextEpoch, controller = new AbortController(); detailController?.abort(); detailController = controller
  detailReading.value = true; detailError.value = ''
  try {
    const response = await api<OpportunityDetail>(`/api/opportunities/${encodeURIComponent(id)}`, { signal: controller.signal })
    if (!alive || epoch !== detailEpoch || context !== contextEpoch || controller.signal.aborted || props.id !== id) return
    if (response.id.toLowerCase() !== id.toLowerCase()) throw new ApiError('unexpected_opportunity', 502, '岗位读取结果不匹配，请重新读取。')
    const reconciling = joinNeedsRead.value || detail.value?.bookmark?.state === 'pending'
    detail.value = response; joinError.value = ''; joinNeedsRead.value = false
    joinFeedback.value = reconciling && response.bookmark?.state === 'ready' && response.bookmark.importedRevision > 0 ? '已读取到完成回执，个人记录已经准备好。' : ''
    pollBookmark()
  } catch (cause) { if (alive && epoch === detailEpoch && !controller.signal.aborted) detailError.value = errorMessage(cause) }
  finally { if (alive && epoch === detailEpoch) detailReading.value = false }
}
function refreshDetail() { pollAttempts = 0; void loadDetail() }
function refresh() { watchVersion.value++; void loadMetadata(); if (props.id) refreshDetail(); else void loadList() }
async function joinOpportunity(action: 'join' | 'application' = 'join') {
  const job = detail.value
  if (!job || joining.value || detailReading.value || joinNeedsRead.value || (action === 'join' ? !canJoin.value : !ready.value || !!bookmark.value?.applicationId || !bookmark.value?.documentId)) return
  stopPoll(); const id = props.id, context = contextEpoch, revision = expectedRevision.value, controller = new AbortController(); joinController = controller
  let checkDocument = false
  joining.value = true; joinError.value = ''; joinFeedback.value = ''
  try {
    const response = await api<OpportunityJoinResult>(`/api/opportunities/${encodeURIComponent(job.id)}/${action}`, { method: 'POST', body: JSON.stringify({ expectedRevision: revision }), signal: controller.signal })
    if (!alive || context !== contextEpoch || controller.signal.aborted || props.id !== id || detail.value?.id !== job.id) return
    // A join receipt confirms storage, not that the private document is ready.
    // Read its status once before offering the next steps, without replaying the join.
    detail.value = { ...detail.value, bookmark: response.bookmark,
      documentStatus: job.bookmark?.documentId === response.bookmark.documentId ? job.documentStatus : undefined }
    checkDocument = action === 'join' && ready.value && !!response.bookmark.documentId
    if (action === 'application') {
      joinFeedback.value = response.created ? '待投递记录已建立。' : '已找到你之前的投递记录。'
    }
    void loadMetadata(); pollAttempts = 0; pollBookmark()
  } catch (cause) {
    if (alive && context === contextEpoch && !controller.signal.aborted) {
      joinNeedsRead.value = !(cause instanceof ApiError) || cause.status === 0 || cause.status === 409 || cause.status >= 500
      joinError.value = joinNeedsRead.value ? `${errorMessage(cause)} 加入结果需要重新读取核对，不会自动重发。` : errorMessage(cause)
    }
  } finally {
    if (alive && context === contextEpoch) {
      joining.value = false
      if (checkDocument) void loadDetail()
    }
  }
}
onMounted(() => { void loadMetadata() })
onUnmounted(() => { clearTimeout(syncTimer); alive = false; contextEpoch++; metadataEpoch++; listEpoch++; detailEpoch++; stopPoll(); metadataController?.abort(); listController?.abort(); detailController?.abort(); joinController?.abort() })
</script>


<template>
  <div class="opportunities-page">
    <template v-if="!id">
      <header class="catalog-header">
        <div>
          <h1>岗位大全</h1>
          <p class="catalog-totals" aria-label="中国岗位统计">国内收录 <strong>{{ count(overview?.total) }}</strong> 条岗位记录，来自 <strong>{{ count(overview?.companies) }}</strong> 家企业。</p>
        </div>
        <div class="header-actions">
          <button type="button" class="button secondary" aria-controls="catalog-sources" :aria-expanded="showSources" @click="showSources = !showSources">
            <Building2 :size="17"/> 招聘来源<span v-if="overview">（{{ overview.sources.length }}）</span><span v-if="sourceIssues" class="source-alert" aria-label="部分来源需要核对"></span><ChevronDown :size="15" :class="{ rotated: showSources }"/>
          </button>
          <button type="button" class="icon-button refresh-catalog" aria-label="刷新岗位目录" title="刷新岗位目录" :disabled="metadataLoading || listLoading" @click="refresh"><RefreshCw :size="18"/></button>
        </div>
      </header>
      <CatalogSync v-if="overview" :overview="overview" :loading="metadataLoading || listLoading" @refresh="refresh" @sources="showSources = true"/>
      <section v-if="showSources" id="catalog-sources" class="sources-panel" aria-label="招聘来源详情">
        <p v-if="!overview" class="fine-print">正在读取来源信息…</p>
        <template v-else>
          <p class="panel-intro">本次仍由来源列出 {{ count(overview.active) }} 个岗位。打开原招聘页可核对最新状态。</p>
          <div class="source-grid">
            <article v-for="source in overview.sources" :key="source.id">
              <div class="source-heading"><a :href="source.homepage" target="_blank" rel="noopener noreferrer">{{ sourceName(source.name) }} <ExternalLink :size="14"/></a><span>{{ count(source.total) }} 个</span></div>
              <p>{{ count(source.companies) }} 家企业 · {{ source.kind === 'official' ? '企业官网' : '开放快照' }} · {{ sourceStatusNames[source.status] }}</p>
              <p>{{ source.kind === 'official' ? '采集' : '快照' }} {{ date(source.snapshotAt) }}{{ stale(source.snapshotAt) ? '（超过七天）' : '' }} · 最近成功 {{ date(source.lastSuccessAt) }}</p>
              <p v-if="source.error" class="source-warning">{{ source.error }}</p>
            </article>
          </div>
        </template>
      </section>
      <p v-if="metadataError" class="error" role="alert">{{ metadataError }} <button class="text-button" @click="loadMetadata">重新读取来源和筛选项</button></p>

      <template v-if="overview?.total !== 0">
      <section class="discovery-tools" aria-label="岗位筛选">
        <div class="browse-modes">
          <div class="view-tabs" role="group" aria-label="浏览方式">
            <button type="button" :aria-pressed="!companyView" @click="switchView(false)">按岗位</button>
            <button type="button" :aria-pressed="companyView" @click="switchView(true)">按公司</button>
          </div>
          <label v-if="!companyView" class="saved-filter"><input type="checkbox" :checked="query.savedOnly" @change="filter('savedOnly', ($event.target as HTMLInputElement).checked)"/><Bookmark :size="15"/> 只看我加入的</label>
        </div>
        <form class="opportunity-search" @submit.prevent="applyFilters()">
          <label>
            <Search :size="21" aria-hidden="true"/>
            <input v-model="searchText" type="search" :aria-label="companyView ? '搜索公司名称' : '搜索岗位、公司、职责或任职要求'" :placeholder="companyView ? '输入公司名称' : '搜索岗位、公司、职责或任职要求'" maxlength="300"/>
          </label>
          <button class="button">搜索</button>
        </form>
        <div v-if="!companyView" class="filter-lines">
          <div class="filter-line city-line">
            <span class="line-label" id="catalog-city">工作城市</span>
            <div class="filter-options" role="group" aria-labelledby="catalog-city">
              <button class="choice-chip" type="button" :aria-pressed="!query.location" @click="filter('location', '')">全国</button>
              <button v-for="(city, index) in featuredCities" :key="city.value" type="button" :class="['choice-chip', { 'optional-city': index > 2 }]" :aria-pressed="selectedCity === city.value" @click="filter('location', city.value)">{{ city.label }}</button>
              <button type="button" class="choose-more" aria-haspopup="dialog" :disabled="!facets" :class="{ chosen: selectedCity && !featuredCities.some(city => city.value === selectedCity) }" @click="picker = 'location'">{{ selectedCity && !featuredCities.some(city => city.value === selectedCity) ? choiceLabel('location') || '所选城市' : '更多城市' }} <ChevronDown :size="15"/></button>
            </div>
          </div>
          <div class="filter-line">
            <span class="line-label" id="catalog-type">招聘类型</span>
            <div class="filter-options" role="group" aria-labelledby="catalog-type">
              <button v-for="type in recruitmentTabs" :key="type.value" type="button" class="choice-chip" :aria-pressed="(query.recruitmentType || '') === type.value" @click="filter('recruitmentType', type.value)">{{ type.label }}</button>
            </div>
          </div>
          <div class="more-line">
            <button type="button" class="more-toggle" :aria-expanded="moreFilters" aria-controls="catalog-more" @click="moreFilters = !moreFilters">
              <ListFilter :size="16"/> 更多筛选<span v-if="advancedCount">（{{ advancedCount }}）</span><ChevronDown :size="14" :class="{ rotated: moreFilters }"/>
            </button>
            <button v-if="hasFilters" type="button" class="reset-filter" @click="clearFilters">清除筛选</button>
          </div>
          <div v-if="moreFilters" id="catalog-more" class="advanced-options">
            <button v-for="key in advancedKeys" :key="key" type="button" aria-haspopup="dialog" :disabled="key === 'sourceId' ? !overview : !facets" :class="{ chosen: query[key] && query[key] !== 'open' }" @click="picker = key">
              {{ choiceLabel(key) || pickerLabels[key] }} <ChevronDown :size="14"/>
            </button>
            <form class="fact-filters" @submit.prevent="applyFilters()">
              <label>薪资<input v-model="salary" maxlength="100" placeholder="如 20K"/></label>
              <label>经验<input v-model="experience" maxlength="100" placeholder="如 3年"/></label>
              <label>学历<input v-model="education" maxlength="100" placeholder="如 本科"/></label>
              <button type="submit">应用筛选</button>
              <small>按来源填写的原文包含匹配，薪资不做区间换算。</small>
            </form>
          </div>
          <CatalogWatchlist :query="query" :version="watchVersion" :pending-filters="pendingFilters" @filter="filter"/>
        </div>
      </section>
      <p v-if="query.changedSince" class="notice">仅显示本次订阅更新。<button class="text-button" @click="updateQuery({ changedSince: undefined })">查看所有匹配岗位</button></p>
      <p v-if="favoriteError" class="error" role="alert">{{ favoriteError }}</p>
      <header class="results-header">
        <h2>{{ companyView ? '公司目录' : '岗位列表' }} <span v-if="!listLoading && !listError && (companyView ? facets : result)">（{{ count(total) }}）</span></h2>
        <label>每页 <select :value="query.pageSize" aria-label="每页显示数量" @change="updateQuery({ pageSize: Number(($event.target as HTMLSelectElement).value) })">
          <option v-if="![20, 50, 100].includes(query.pageSize)" :value="query.pageSize">{{ query.pageSize }}</option>
          <option v-for="size in [20, 50, 100]" :key="size" :value="size">{{ size }}</option>
        </select> 条</label>
      </header>
      <p v-if="!companyView && query.availability === 'open' && !query.savedOnly && !query.favoriteOnly" class="catalog-help">来源仍列出的岗位优先，待核实岗位排在后面。<button class="text-button" @click="filter('availability', 'all')">含已关闭岗位</button></p>
      <CatalogRecommendations v-if="!companyView && query.resumeId && result?.recommendation" :key="queryKey" :summary="result.recommendation" :resume-id="query.resumeId" :items="result.items"/>
      <p v-if="listError" class="error" role="alert">{{ listError }} <button class="text-button" @click="loadList">重新读取岗位</button></p>
      <div v-if="listLoading || companyView && metadataLoading && !facets" class="loading-state"><LoaderCircle class="spin" :size="18"/>读取中…</div>
      <section v-else-if="companyView && facets" class="opportunity-companies">
        <button v-for="company in visibleCompanies" :key="company.value" type="button" class="opportunity-company" @click="chooseCompany(company.value)">
          <span class="company-initial" aria-hidden="true">{{ company.value.slice(0, 1) }}</span>
          <span><strong>{{ company.value }}</strong><small>{{ count(company.count) }} 个国内岗位</small></span><ArrowRight :size="16"/>
        </button>
        <div v-if="!visibleCompanies.length" class="empty-state"><Building2 :size="28"/><h2>没有匹配的公司</h2><button class="button secondary" @click="clearFilters">查看所有公司</button></div>
      </section>
      <ul v-else-if="!companyView && result?.items.length" class="opportunity-list">
        <li v-for="job in result.items" :key="job.id" class="opportunity-row">
          <div class="job-heading">
            <h3><RouterLink class="opportunity-title" :to="detailLink(job)">{{ job.title }}</RouterLink></h3>
            <span v-if="job.salary" class="job-salary">{{ job.salary }}</span>
          </div>
          <p class="job-byline"><strong>{{ job.company }}</strong><span v-if="job.locations.length"><MapPin :size="15"/>{{ job.locations.join('、') }}</span></p>
          <div v-if="job.recommendation" class="matched">
            <strong>推荐分 {{ job.recommendation.points }}</strong> · {{ job.recommendation.reasons.join('；') }}
            <p v-for="check in job.recommendation.checks" :key="check" class="match-check">{{ check }}</p>
          </div>
          <p v-if="job.summary" class="job-summary">{{ job.summary }}</p>
          <div class="job-tags">
            <span v-if="job.recruitmentType !== 'unknown'">{{ recruitmentNames[job.recruitmentType] }}</span>
            <span v-if="job.category">{{ job.category }}</span><span v-if="job.experience">{{ job.experience }}</span><span v-if="job.education">{{ job.education }}</span>
            <span :class="['state-tag', job.availability]">{{ availabilityNames[job.availability] }}</span>
            <span v-if="job.bookmark" class="bookmark-tag"><Bookmark :size="13"/>{{ job.bookmark.state === 'ready' ? '已加入' : job.bookmark.importedRevision === 0 ? '个人副本已删除' : '加入待完成' }}</span>
          </div>
          <details v-if="job.alternatives?.length" class="alternatives">
            <summary>另有 {{ job.alternatives.length }} 条相似来源</summary>
            <div v-for="other in job.alternatives" :key="other.id">
              <RouterLink :to="{ path: '/opportunities/' + encodeURIComponent(other.id), query: route.query }">{{ sourceName(other.sourceName) }} · {{ availabilityNames[other.availability] }}</RouterLink>
              <a v-if="sourceUrl(other)" :href="sourceUrl(other)" target="_blank" rel="noopener noreferrer">{{ sourceLabel(other) }} ↗</a>
            </div>
          </details>
          <footer class="job-footer">
            <span>{{ sourceName(job.sourceName) }}<template v-if="job.postedAt || job.sourceUpdatedAt"> · {{ listingDate(job) }}</template></span>
            <div>
              <button v-if="job.favoriteUpdated" class="text-button" :disabled="favoriteBusy.has(job.id)" @click="favorite(job, true)">有更新 · 标为已读</button>
              <button class="text-button star" :aria-pressed="!!job.favorite" :disabled="favoriteBusy.has(job.id)" @click="favorite(job)"><Star :size="15" :fill="job.favorite ? 'currentColor' : 'none'"/>{{ job.favorite ? '已收藏' : '收藏' }}</button>
              <a v-if="sourceUrl(job)" :href="sourceUrl(job)" target="_blank" rel="noopener noreferrer">{{ sourceLabel(job) }} <ExternalLink :size="14"/></a><RouterLink :to="detailLink(job)">查看岗位 <ArrowRight :size="15"/></RouterLink></div>
          </footer>
        </li>
      </ul>
      <section v-else-if="!companyView && result && !listError" class="card empty-state">
        <FileText :size="32"/><h2>没有符合条件的岗位</h2>
        <p>{{ query.favoriteOnly ? '点击岗位卡片上的「收藏」可以关注来源更新，收藏不会新建投递记录。' : '试试其他关键词或减少筛选条件。' }}</p>
        <button class="button secondary" @click="clearFilters">返回全部岗位</button>
      </section>
      <nav v-if="!listLoading && !listError && total > 0" class="opportunity-pagination" aria-label="岗位分页">
        <button class="button secondary" :disabled="query.page <= 1" @click="updateQuery({ page: query.page - 1 }, false)">上一页</button>
        <span>第 {{ query.page }} / {{ totalPages }} 页</span>
        <button class="button secondary" :disabled="query.page >= totalPages" @click="updateQuery({ page: query.page + 1 }, false)">下一页</button>
      </nav>
      </template>
      <CatalogPicker v-if="picker" :title="pickerLabels[picker]" :options="choices[picker]" :selected="picker === 'location' ? selectedCity : query[picker] === 'open' ? '' : query[picker]" :reset-label="picker === 'availability' ? '在招及待核实（默认）' : undefined" @choose="choose" @close="picker = null"/>
    </template>

    <template v-else>
      <div class="detail-toolbar">
        <RouterLink class="back-link" :to="{ path: '/opportunities', query: route.query }"><ArrowLeft :size="17"/> 返回岗位列表</RouterLink>
        <button class="icon-button" aria-label="刷新岗位" title="刷新岗位" :disabled="detailReading || joining" @click="refresh"><RefreshCw :size="18"/></button>
      </div>
      <p v-if="detailError" class="error" role="alert">{{ detailError }} <button class="text-button" :disabled="detailReading || joining" @click="refreshDetail">重新读取</button></p>
      <div v-if="detailReading && !detail" class="loading-state"><LoaderCircle class="spin" :size="18"/>正在读取岗位详情…</div>
      <div v-if="detail" class="detail-layout">
        <article class="opportunity-description">
          <header>
            <p class="detail-company">{{ detail.company }}</p><h1>{{ detail.title }}</h1>
            <div class="job-tags">
              <span v-if="detail.locations.length"><MapPin :size="14"/>{{ detail.locations.join('、') }}</span>
              <span v-if="detail.recruitmentType !== 'unknown'">{{ recruitmentNames[detail.recruitmentType] }}</span>
              <span :class="['state-tag', detail.availability]">{{ availabilityNames[detail.availability] }}</span>
            </div>
          </header>
          <p v-if="detail.availability !== 'active'" class="notice">{{ detail.availability === 'missing' ? '最近一次完整同步未发现这个岗位，请到原站核对招聘状态。' : detail.availability === 'closed' ? '来源已标记关闭。已有的个人准备记录仍可查看。' : '岗位有效性待核实，请到原站确认招聘状态。' }}</p>
          <dl v-if="detail.salary || detail.experience || detail.education || detail.category || detail.employmentType" class="job-facts">
            <div v-if="detail.salary"><dt>薪资</dt><dd>{{ detail.salary }}</dd></div><div v-if="detail.experience"><dt>经验</dt><dd>{{ detail.experience }}</dd></div>
            <div v-if="detail.education"><dt>学历</dt><dd>{{ detail.education }}</dd></div><div v-if="detail.category"><dt>岗位方向</dt><dd>{{ detail.category }}</dd></div>
            <div v-if="detail.employmentType"><dt>工作性质</dt><dd>{{ detail.employmentType }}</dd></div>
          </dl>
          <section><h2>岗位原文</h2><p class="job-text">{{ detail.description || '来源未提供正文，可前往原招聘页查看。' }}</p></section>
          <section v-if="detail.requirements.trim()"><h2>任职要求</h2><p class="job-text">{{ detail.requirements }}</p></section>
        </article>
        <aside class="detail-aside">
          <section class="preparation-panel">
            <h2>求职准备</h2>
            <button class="text-button star" :aria-pressed="!!detail.favorite" :disabled="favoriteBusy.has(detail.id)" @click="favorite(detail)"><Star :size="15" :fill="detail.favorite ? 'currentColor' : 'none'"/>{{ detail.favorite ? '取消收藏' : '收藏并关注来源更新' }}</button>
            <button v-if="detail.favoriteUpdated" class="text-button" :disabled="favoriteBusy.has(detail.id)" @click="favorite(detail, true)">有更新 · 标为已读</button>
            <p v-if="favoriteError" class="error" role="alert">{{ favoriteError }}</p>
            <template v-if="ready">
              <p class="success joined-success" role="status"><Check :size="16"/> 已加入个人求职流程</p>
              <p v-if="detail.documentStatus && !materialsReady" class="notice">个人岗位仍在你的空间里。打开个人岗位，查看新版本的解析状态或修正原文。</p>
              <div class="ready-links">
                <RouterLink v-if="bookmark?.documentId" :to="{ path: '/jobs', query: { document: bookmark.documentId } }">查看个人岗位 <ArrowRight :size="16"/></RouterLink>
                <template v-if="materialsReady && bookmark?.documentId">
                  <RouterLink :to="{ path: '/materials', query: materialQuery }">对照经历和岗位要求 <ArrowRight :size="16"/></RouterLink>
                  <RouterLink :to="{ path: '/rewrite', query: materialQuery }">按岗位优化简历 <ArrowRight :size="16"/></RouterLink>
                  <RouterLink :to="{ path: '/interview', query: materialQuery }">按岗位练面试 <ArrowRight :size="16"/></RouterLink>
                </template>
                <RouterLink v-if="bookmark?.applicationId" :to="{ path: '/applications', query: { application: bookmark.applicationId } }">在管理表中跟进 <ArrowRight :size="16"/></RouterLink>
              </div>
              <p v-if="!bookmark?.documentId" class="notice">暂时无法读取个人岗位，请刷新核对。</p>
              <template v-else-if="!bookmark?.applicationId">
                <p class="notice">投递记录已删除。可以用现有个人岗位重新记一条。</p>
                <button class="button secondary" :disabled="joining || detailReading || joinNeedsRead" @click="joinOpportunity('application')">{{ joining ? '正在记录…' : '重新记录投递' }}</button>
              </template>
            </template>
            <template v-else>
              <p>将本版岗位保存到你的个人空间，建立一条待投递记录，用于改写简历和练习面试。</p>
              <p v-if="bookmark?.importedRevision === 0" class="notice">个人副本已删除。重新加入会保存当前版本，既有投递进度会保留。</p>
              <p v-if="frozenRevision && frozenRevision !== detail.revision" class="notice">将继续使用上次确认的第 {{ frozenRevision }} 版；公共岗位现为第 {{ detail.revision }} 版。</p>
              <p v-if="bookmark?.state === 'pending'" class="notice">加入正在处理中。{{ pollAttempts >= pollLimit ? '可手动读取进度。' : '页面会自动读取进度。' }}</p>
              <p v-if="bookmark?.error" class="error" role="alert">{{ bookmark.error }}</p>
              <button class="button join-action" :disabled="!canJoin" @click="joinOpportunity()"><Bookmark v-if="!joining" :size="17"/><LoaderCircle v-else class="spin" :size="17"/>{{ joining ? '正在加入…' : bookmark && frozenRevision ? '继续上次操作' : '加入求职进程' }}</button>
              <p v-if="detail.availability === 'closed' && !frozenRevision" class="fine-print">该岗位已关闭加入入口。</p>
            </template>
            <button v-if="bookmark && !ready || joinNeedsRead" class="text-button receipt-refresh" :disabled="detailReading || joining" @click="refreshDetail"><RefreshCw :size="14"/> 读取加入进度</button>
            <p v-if="joinError" class="error" role="alert">{{ joinError }}</p><p v-if="joinFeedback" class="success" role="status">{{ joinFeedback }}</p>
          </section>
          <section class="origin-panel">
            <h2>招聘来源</h2><p>{{ sourceName(detail.sourceName) }}</p>
            <dl><div v-if="detail.postedAt"><dt>岗位发布</dt><dd>{{ date(detail.postedAt) }}</dd></div>
              <div v-if="detail.sourceUpdatedAt"><dt>岗位更新</dt><dd>{{ date(detail.sourceUpdatedAt) }}</dd></div>
              <div v-if="detail.fetchedAt"><dt>来源采集</dt><dd>{{ date(detail.fetchedAt) }}</dd></div>
              <div v-if="detail.snapshotAt"><dt>来源快照</dt><dd>{{ date(detail.snapshotAt) }}</dd></div>
              <div v-if="currentSource?.lastSuccessAt"><dt>最近同步</dt><dd>{{ date(currentSource.lastSuccessAt) }}</dd></div></dl>
            <a v-if="sourceUrl(detail)" class="button secondary" :href="sourceUrl(detail)" target="_blank" rel="noopener noreferrer">{{ sourceLabel(detail) }} <ExternalLink :size="15"/></a>
            <p v-if="detail.sourceLinkKind === 'board'" class="fine-print">来源提供职位列表，请在原站搜索岗位名称。</p>
          </section>
        </aside>
      </div>
    </template>
  </div>
</template>

<style scoped>
.opportunities-page { min-width: 0; container: discovery / inline-size; }
.catalog-header, .results-header, .browse-modes, .job-heading, .job-footer, .detail-toolbar, .source-heading {
  display: flex; align-items: center; justify-content: space-between; gap: 1rem;
}
.catalog-header { align-items: flex-start; margin-bottom: clamp(1.25rem, 2.4vw, 2rem); }
.catalog-header h1, .opportunity-description h1 { margin: 0; color: var(--ink); font: 400 var(--text-page)/1.34 var(--serif); overflow-wrap: anywhere; }
.catalog-totals { margin: .5rem 0 0; color: var(--muted); font-size: var(--text-body); line-height: 1.65; }
.catalog-totals strong { color: var(--body); font-weight: 550; font-variant-numeric: tabular-nums; }
.header-actions, .filter-options, .advanced-options, .more-line, .job-tags, .job-byline, .job-footer>div, .detail-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; }
.header-actions { flex-wrap: nowrap; }
.header-actions .button, .refresh-catalog { flex-shrink: 0; }
.source-alert { width: .5rem; height: .5rem; border-radius: 50%; background: #a07530; }
.rotated { transform: rotate(180deg); }
.sources-panel, .discovery-tools, .opportunity-row, .opportunity-company, .opportunity-description, .preparation-panel, .origin-panel {
  border: 1px solid var(--line); border-radius: 12px; background: var(--surface);
}
.sources-panel { padding: 1.25rem 1.5rem; margin-bottom: 1rem; }
.panel-intro { margin: 0 0 1rem; color: var(--body); }
.source-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr)); gap: 1.25rem; }
.source-grid article { border-top: 1px solid var(--line); padding-top: .8rem; min-width: 0; }
.source-grid p { color: var(--muted); font-size: var(--text-secondary); margin: .35rem 0 0; line-height: 1.65; }
.source-grid .source-warning { color: #805c24; }
.source-heading { align-items: baseline; flex-wrap: wrap; gap: .35rem; }
.source-heading a { color: var(--primary); font-size: var(--text-body); font-weight: 500; }
.source-heading span { font-size: var(--text-secondary); }
.discovery-tools { padding: 0 clamp(1rem, 1.6vw, 1.6rem) 1rem; }
.browse-modes { gap: .5rem; border-bottom: 1px solid var(--line); }
.view-tabs { display: flex; gap: 1.5rem; }
.view-tabs button { border-radius: 0; min-height: 48px; border: 0; border-bottom: 2px solid transparent; background: transparent; color: var(--muted); font-size: var(--text-body); padding: .65rem .1rem; margin-bottom: -1px; }
.view-tabs button[aria-pressed="true"] { color: var(--primary); font-weight: 600; border-color: var(--primary); }
.saved-filter { display: flex; align-items: center; gap: .4rem; min-height: 44px; cursor: pointer; color: var(--body); font-size: var(--text-secondary); }
.saved-filter input { width: 1rem; height: 1rem; margin: 0; accent-color: var(--primary); }
.opportunity-search { display: flex; align-items: stretch; gap: .65rem; margin: 1.1rem 0 .75rem; }
.opportunity-search label { display: flex; align-items: center; flex: 1; min-width: 0; gap: .7rem; min-height: 48px; padding: 0 .9rem; color: var(--muted); background: var(--canvas); border: 1px solid #d8d0c5; border-radius: 8px; }
.opportunity-search label:focus-within { outline: 2px solid var(--primary); outline-offset: 1px; }
.opportunity-search svg { flex-shrink: 0; }
.opportunity-search input { border: 0; outline: 0; min-width: 0; width: 100%; color: var(--ink); background: transparent; font-size: var(--text-body); }
.opportunity-search .button { min-width: 5.25rem; font-size: var(--text-body); }
.filter-lines { display: grid; gap: .35rem; }
.filter-line { display: grid; grid-template-columns: 4.5rem minmax(0,1fr); align-items: baseline; gap: .5rem; }
.line-label { color: var(--muted); font-size: var(--text-secondary); }
.filter-options { gap: .15rem .35rem; }
.choice-chip, .choose-more, .more-toggle, .reset-filter, .advanced-options button {
  display: inline-flex; align-items: center; justify-content: center; gap: .35rem; min-height: 38px; border: 1px solid transparent;
  border-radius: 7px; padding: .4rem .8rem; color: var(--body); background: transparent; font-size: var(--text-control); line-height: 1.4;
}
.choice-chip:hover, .choose-more:hover, .more-toggle:hover { background: var(--soft); }
.choice-chip[aria-pressed="true"], .choose-more.chosen, .advanced-options .chosen { color: var(--primary); background: #f3e6db; font-weight: 550; }
.more-line { justify-content: space-between; margin-top: .45rem; border-top: 1px solid var(--line); padding-top: .45rem; }
.more-toggle, .reset-filter { padding-left: 0; padding-right: .3rem; min-height: 32px; font-size: var(--text-secondary); }
.reset-filter { color: var(--primary); }
.advanced-options { padding-top: .3rem; }
.advanced-options button { padding: .4rem .7rem; border-color: var(--line); max-width: 100%; overflow-wrap: anywhere; text-align: left; }
.fact-filters { display: flex; flex-wrap: wrap; align-items: end; gap: .6rem; width: 100%; margin-top: .35rem; }
.fact-filters label { display: grid; gap: .3rem; flex: 1 1 7rem; min-width: 0; font-size: var(--text-secondary); color: var(--body); }
.fact-filters input { min-width: 0; width: 100%; min-height: 40px; padding: .45rem; border: 1px solid var(--line); border-radius: 7px; color: var(--ink); background: var(--canvas); }
.fact-filters small, .catalog-help { width: 100%; color: var(--muted); font-size: var(--text-secondary); }
.catalog-help { margin: .25rem 0 .75rem; line-height: 1.6; }
.match-check{margin:.25rem 0;color:var(--muted)}
.matched, .alternatives { margin: 0 0 .5rem; color: var(--primary); font-size: var(--text-secondary); line-height: 1.65; }
.alternatives { margin: .6rem 0 0; }
.alternatives summary { cursor: pointer; }
.alternatives div { display: flex; flex-wrap: wrap; justify-content: space-between; gap: .5rem; padding: .4rem 0; }
.star { display: inline-flex; align-items: center; gap: .25rem; min-height: 40px; }
.results-header { align-items: baseline; margin: 1.5rem 0 .8rem; }
.results-header h2 { margin: 0; color: var(--ink); font: 400 var(--text-title-lg)/1.5 var(--serif); }
.results-header h2 span { font: 400 var(--text-secondary)/1.5 var(--sans, sans-serif); color: var(--muted); }
.results-header label { display: inline-flex; align-items: center; gap: .45rem; white-space: nowrap; color: var(--muted); font-size: var(--text-secondary); }
.results-header select { min-height: 36px; padding: .2rem .4rem; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); font-size: var(--text-control); }
.opportunity-list { margin: 0; padding: 0; list-style: none; display: grid; gap: 1rem; }
.opportunity-row { min-width: 0; display: flex; flex-direction: column; padding: 1.25rem 1.4rem .8rem; }
.job-heading { align-items: baseline; }
.job-heading h3 { font: 500 var(--text-title-md)/1.55 var(--serif); margin: 0; color: var(--ink); overflow-wrap: anywhere; }
.opportunity-title:hover, .back-link:hover, .source-heading a:hover { color: var(--primary); text-decoration: underline; }
.job-salary { color: var(--primary); font-weight: 550; font-size: var(--text-body); overflow-wrap: anywhere; }
.job-byline { margin: .4rem 0 .65rem; gap: .25rem 1rem; color: var(--muted); font-size: var(--text-secondary); overflow-wrap: anywhere; }
.job-byline strong { color: var(--body); font-weight: 500; font-size: var(--text-body); }
.job-byline span, .job-tags span, .back-link, .job-footer a, .joined-success, .receipt-refresh { display: inline-flex; align-items: center; gap: .3rem; }
.job-summary { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; color: var(--body); font-size: var(--text-body); line-height: 1.65; margin: 0 0 .7rem; }
.job-tags { gap: .35rem; }
.job-tags span { max-width: 100%; overflow-wrap: anywhere; border-radius: 5px; background: var(--soft); color: var(--body); padding: .15rem .5rem; font-size: var(--text-caption); line-height: 1.6; }
.job-tags .active, .job-tags .bookmark-tag { color: #396344; background: #edf2ea; }
.job-tags .unknown, .job-tags .missing { color: #79591f; background: #f7eedc; }
.job-footer { margin-top: auto; padding-top: .8rem; align-items: center; flex-wrap: wrap; gap: .3rem 1rem; font-size: var(--text-secondary); }
.job-footer>span { color: var(--muted); overflow-wrap: anywhere; }
.job-footer>div { gap: 1rem; }
.job-footer a { min-height: 38px; color: var(--primary); }
.job-footer a:last-child { font-weight: 550; }
.opportunity-companies { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr)); gap: .75rem; }
.opportunity-company { display: flex; align-items: center; gap: .8rem; text-align: left; padding: 1.1rem; color: var(--ink); }
.opportunity-company>span:nth-child(2) { flex: 1; min-width: 0; }
.opportunity-company strong, .opportunity-company small { display: block; overflow-wrap: anywhere; }
.opportunity-company strong { font-size: var(--text-body); font-weight: 550; }
.opportunity-company small { margin-top: .25rem; color: var(--muted); font-size: var(--text-secondary); }
.company-initial { display: grid; flex: 0 0 2.7rem; height: 2.7rem; place-items: center; border-radius: .55rem; background: var(--soft); color: var(--primary); font: 400 var(--text-title-md)/1 var(--serif); }
.opportunity-pagination { display: flex; align-items: center; justify-content: center; gap: 1.1rem; margin: 1.5rem 0; color: var(--muted); font-size: var(--text-secondary); }
.detail-toolbar { margin-bottom: 1rem; }
.back-link { min-height: 44px; color: var(--primary); font-size: var(--text-control); }
.detail-layout { display: grid; grid-template-columns: minmax(0,1fr) minmax(18rem,25%); align-items: start; gap: 1.25rem; }
.opportunity-description { padding: clamp(1.25rem, 2.5vw, 2.4rem); }
.detail-company { font-size: var(--text-body); color: var(--primary); margin: 0 0 .5rem; }
.opportunity-description .job-tags { margin: 1rem 0 .2rem; }
.opportunity-description h2, .detail-aside h2 { font: 400 var(--text-title-lg)/1.5 var(--serif); margin: 0 0 .7rem; }
.opportunity-description section { margin-top: 1.8rem; }
.job-text { white-space: pre-wrap; overflow-wrap: anywhere; max-width: var(--reading-max); margin: 0; color: var(--body); font-size: var(--text-body); line-height: 1.8; }
.job-facts { display: flex; flex-wrap: wrap; gap: .7rem 2.5rem; padding: .95rem 1.2rem; background: var(--soft); border-radius: 8px; margin: 1.25rem 0; }
.job-facts dt, .origin-panel dt { color: var(--muted); font-size: var(--text-secondary); }
.job-facts dd { margin: .2rem 0 0; overflow-wrap: anywhere; }
.detail-aside { display: grid; gap: 1rem; position: sticky; top: 1rem; min-width: 0; }
.preparation-panel, .origin-panel { min-width: 0; padding: 1.25rem; }
.preparation-panel>p:not(.notice,.error,.success,.fine-print), .origin-panel>p { font-size: var(--text-body); line-height: 1.65; color: var(--body); }
.join-action, .origin-panel>.button { width: 100%; }
.joined-success { margin: 0 0 .7rem; width: 100%; }
.ready-links { display: grid; }
.ready-links a { display: flex; align-items: center; justify-content: space-between; min-height: 44px; gap: .75rem; border-bottom: 1px solid var(--line); color: var(--ink); font-size: var(--text-control); }
.ready-links a:hover { color: var(--primary); }
.receipt-refresh { margin-top: .6rem; }
.origin-panel dl { display: grid; gap: .5rem; margin: .8rem 0 1.2rem; font-size: var(--text-secondary); }
.origin-panel dl div { display: flex; justify-content: space-between; gap: .75rem; }
.origin-panel dd { margin: 0; text-align: right; font-variant-numeric: tabular-nums; }
@container discovery (min-width: 64rem) { .opportunity-list { grid-template-columns: repeat(2,minmax(0,1fr)); } }
@container discovery (max-width: 56rem) {
  .detail-layout { grid-template-columns: 1fr; }
  .detail-aside { position: static; grid-template-columns: repeat(2,minmax(0,1fr)); }
}
@media (max-width: 600px) {
  .catalog-header { flex-wrap: wrap; gap: .7rem; }
  .header-actions { gap: .25rem; }
  .sources-panel { padding: 1rem; }
  .discovery-tools { padding: 0 .85rem .55rem; }
  .view-tabs { gap: 1rem; }
  .saved-filter { gap: .25rem; }
  .saved-filter svg { display: none; }
  .opportunity-search { gap: .4rem; margin-top: .8rem; }
  .opportunity-search label { padding: 0 .6rem; gap: .35rem; }
  .opportunity-search .button { min-width: 3.5rem; padding-inline: .65rem; }
  .filter-line { display: flex; align-items: flex-start; gap: .15rem; flex-direction: column; }
  .line-label { margin-top: .2rem; }
  .filter-options { gap: .1rem; }
  .choice-chip, .choose-more, .more-toggle, .reset-filter, .advanced-options button, .job-footer a, .results-header select { min-height: 44px; }
  .choice-chip, .choose-more { padding-inline: .55rem; }
  .city-line .optional-city:not([aria-pressed="true"]) { display: none; }
  .more-line { margin-top: .1rem; padding-top: .1rem; }
  .results-header { margin: 1rem 0 .55rem; gap: .3rem; }
  .opportunity-row { padding: 1rem 1rem .6rem; }
  .job-heading { flex-wrap: wrap; gap: .15rem; }
  .detail-aside { grid-template-columns: 1fr; }
}
</style>
