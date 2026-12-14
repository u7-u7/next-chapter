<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Bell, Bookmark, FileSearch, Star } from '@lucide/vue'
import { recommendationFocuses } from '../../../shared/opportunities'
import type { CatalogSearch, CatalogWatchlist, OpportunityQuery } from '../../../shared/opportunities'
import type { RagDocument } from '../../../shared/contracts'
import { api, errorMessage } from '../lib/api'

const props = defineProps<{ query: OpportunityQuery; version: number; pendingFilters: boolean }>()
const emit = defineEmits<{ filter: [key: string, value: string | boolean] }>()
const router = useRouter()
const data = ref<CatalogWatchlist>(), error = ref(''), busy = ref(false), expanded = ref(false)
const choosing = ref(false), loading = ref(false), resumeError = ref(''), resumes = ref<RagDocument[]>()
const updates = computed(() => data.value?.searches.filter(item => item.updates > 0).length || 0)
const canSave = computed(() => !props.query.resumeId && !props.query.favoriteOnly && !props.query.savedOnly && !props.query.changedSince && !props.pendingFilters)
const controller = new AbortController()
let epoch = 0
const path = '/api/opportunities/searches'

function title(item: CatalogSearch) {
  const c = item.criteria
  const types = { social: '社招', campus: '校招', internship: '实习', unknown: '未注明类型' }
  const states = { active: '来源仍列出', unknown: '待核实', missing: '本轮未发现', closed: '已关闭', open: '', all: '全部状态' }
  return [c.q, c.location, c.company, c.category, c.recruitmentType && types[c.recruitmentType], c.sourceId,
    c.availability && states[c.availability], c.salary && '薪资 ' + c.salary, c.experience && '经验 ' + c.experience,
    c.education && '学历 ' + c.education].filter(Boolean).join(' · ') || '所有在招及待核实岗位'
}
async function read() {
  const token = ++epoch
  error.value = ''
  try {
    const result = await api<CatalogWatchlist>(path, { signal: controller.signal })
    if (token === epoch) data.value = result
  } catch (cause) { if (token === epoch) error.value = errorMessage(cause) }
}
async function change(method: 'POST' | 'PATCH' | 'DELETE', id?: string, body?: object) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    await api(path + (id ? '/' + id : ''), { method, body: JSON.stringify(body), signal: controller.signal })
    expanded.value = true
    await read()
  } catch (cause) { error.value = errorMessage(cause) }
  finally { busy.value = false }
}
function save() {
  const { q, location, company, category, recruitmentType, sourceId, availability, salary, experience, education } = props.query
  void change('POST', undefined, { q, location, company, category, recruitmentType, sourceId, availability, salary, experience, education })
}
function restore(item: CatalogSearch, changes = false) {
  const criteria = Object.fromEntries(Object.entries(item.criteria).map(([key, value]) => [key, String(value)]))
  void router.push({ path: '/opportunities', query: { ...criteria, changedSince: changes ? item.seenAt : undefined } })
}
async function loadResumes() {
  if (loading.value || resumes.value) return
  loading.value = true; resumeError.value = ''
  try { resumes.value = (await api<{ documents: RagDocument[] }>('/api/documents?kind=resume', { signal: controller.signal })).documents }
  catch (cause) { resumeError.value = errorMessage(cause) }
  finally { loading.value = false }
}
watch(() => props.version, read, { immediate: true })
watch(() => props.query.resumeId, value => { if (value) choosing.value = true }, { immediate: true })
watch(choosing, value => { if (value) void loadResumes() }, { immediate: true })
onUnmounted(() => controller.abort())
</script>

<template>
  <section class="watchlist" aria-label="收藏与搜索">
    <div class="actions">
      <button type="button" :aria-pressed="!!query.favoriteOnly" @click="emit('filter', 'favoriteOnly', !query.favoriteOnly)"><Star :size="15"/>我的收藏<span v-if="data?.favoriteUpdates"> · {{ data.favoriteUpdates }} 个有更新</span></button>
      <button type="button" :aria-pressed="choosing" @click="choosing = !choosing; if (!choosing && query.resumeId) emit('filter', 'resumeId', '')"><FileSearch :size="15"/>按简历推荐</button>
      <button type="button" :aria-expanded="expanded" @click="expanded = !expanded"><Bell :size="15"/>我的搜索<span v-if="updates"> · {{ updates }} 组有更新</span></button>
      <button v-if="canSave" type="button" :disabled="busy" @click="save"><Bookmark :size="15"/>保存并订阅当前搜索</button>
    </div>
    <div v-if="choosing" class="resume">
      <p>按简历中的求职意向、技能和工作年限推荐，优先展示来源仍列出的岗位。选择方向可调整排序，不向外部模型发送简历。</p>
      <p v-if="loading">正在读取简历…</p>
      <p v-else-if="resumeError" role="alert">{{ resumeError }} <button class="text-button" @click="loadResumes">重试</button></p>
      <label v-else-if="resumes?.length">选择简历
        <select :value="query.resumeId || ''" @change="emit('filter', 'resumeId', ($event.target as HTMLSelectElement).value)">
          <option value="">暂不推荐</option>
          <option v-for="resume in resumes" :key="resume.id" :value="resume.id" :disabled="resume.status !== 'ready'">{{ resume.title }}{{ resume.status !== 'ready' ? '（未就绪）' : '' }}</option>
        </select>
      </label>
      <RouterLink v-else to="/resumes?upload=1">先导入简历 →</RouterLink>
      <label v-if="query.resumeId">侧重方向
        <select :value="query.focus || ''" @change="emit('filter', 'focus', ($event.target as HTMLSelectElement).value)">
          <option value="">从简历自动识别</option>
          <option v-for="direction in recommendationFocuses" :key="direction" :value="direction">{{ direction }}</option>
        </select>
      </label>
    </div>
    <div v-if="expanded" class="searches">
      <p>保存筛选条件后，这里和消息中心会提示新增或变更的来源记录。最多保存 10 组。</p>
      <p v-if="pendingFilters">请先提交搜索或应用筛选，再保存条件。</p>
      <p v-else-if="!canSave">退出简历推荐、私人收藏、已加入和更新筛选后，可以保存公开搜索条件。</p>
      <p v-if="data && !data.searches.length">还没有保存的搜索。</p>
      <div v-for="item in data?.searches" :key="item.id" class="subscription">
        <button class="text-button name" @click="restore(item)">{{ title(item) }}</button>
        <button v-if="item.updates" class="text-button" @click="restore(item, true)">{{ item.updates }} 条更新</button>
        <button v-if="item.updates" class="text-button" :disabled="busy" @click="change('PATCH', item.id, { checkedAt: data?.checkedAt })">标为已读</button>
        <button class="text-button" :disabled="busy" @click="change('PATCH', item.id, { subscribed: !item.subscribed })">{{ item.subscribed ? '暂停订阅' : '开启订阅' }}</button>
        <button class="text-button" :disabled="busy" @click="change('DELETE', item.id)">移除</button>
      </div>
    </div>
    <p v-if="error" class="error" role="alert">{{ error }} <button class="text-button" @click="read">刷新我的搜索</button></p>
  </section>
</template>

<style scoped>
.watchlist { margin-top: .6rem; padding-top: .5rem; border-top: 1px solid var(--line); font-size: var(--text-secondary); }
.actions, .subscription { display: flex; align-items: center; flex-wrap: wrap; gap: .25rem .8rem; }
.actions button { display: inline-flex; align-items: center; gap: .3rem; min-height: 38px; padding: .25rem .3rem; background: transparent; border: 0; border-radius: 6px; color: var(--body); }
.actions button:hover, .actions button[aria-pressed="true"], .actions button[aria-expanded="true"] { background: var(--soft); color: var(--primary); }
.actions span, a { color: var(--primary); }
p { margin: .5rem 0; line-height: 1.7; }
.resume, .searches { padding: .5rem .75rem; margin-top: .5rem; background: var(--canvas); border-radius: 8px; color: var(--muted); }
.resume label{display:inline-flex;align-items:center;gap:.5rem;flex-wrap:wrap;max-width:100%;margin:0 .75rem .5rem 0}
select { padding: .35rem; max-width: 100%; min-height: 40px; background: var(--surface); color: var(--ink); border: 1px solid var(--line); border-radius: 6px; }
.subscription { border-top: 1px solid var(--line); padding: .3rem 0; }
.subscription button { min-height: 38px; }
.name { flex: 1 1 12rem; text-align: left; overflow-wrap: anywhere; }
@media (max-width: 600px) { .actions button, .subscription button { min-height: 44px; } .name { flex-basis: 100%; } }
</style>
