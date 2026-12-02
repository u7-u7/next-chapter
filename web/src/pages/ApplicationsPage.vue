<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Plus, Search, List, Columns3, Pencil, Trash2, X, LoaderCircle, RefreshCw, BriefcaseBusiness, CalendarClock, ArrowUpRight } from '@lucide/vue'
import { useRoute } from 'vue-router'
import type { Application } from '../../../shared/contracts'
import { api, ApiError, errorMessage } from '../lib/api'
import { formatDate, localDateTime } from '../lib/format'
const route = useRoute()
const applications = ref<Application[]>([]), loading = ref(true), saving = ref(false), deleting = ref(''), error = ref(''), formError = ref(''), feedback = ref('')
const view = ref<'board' | 'list'>(window.innerWidth < 700 ? 'list' : 'board'), search = ref(''), editorOpen = ref(false), editing = ref<Application | null>(null)
const company = ref(''), role = ref(''), status = ref<Application['status']>('saved'), notes = ref(''), nextAt = ref('')
const stages: { id: Application['status']; name: string; color: string }[] = [
  { id: 'saved', name: '待投递', color: '#a99c88' }, { id: 'applied', name: '已投递', color: '#b5896c' }, { id: 'interview', name: '面试中', color: '#bc785c' }, { id: 'offer', name: 'Offer', color: '#6d9884' }, { id: 'closed', name: '已结束', color: '#9b9c97' },
]
const filtered = computed(() => applications.value.filter(item => `${item.company} ${item.role}`.toLowerCase().includes(search.value.trim().toLowerCase())))
const activeCount = computed(() => applications.value.filter(item => item.status !== 'closed').length)
let alive = true, controller: AbortController | undefined
watch(() => [route.query.application, loading.value], () => {
  if (loading.value || typeof route.query.application !== 'string') return
  const item = applications.value.find(item => item.id === route.query.application)
  if (item && editing.value?.id !== item.id) open(item)
})
function label(value: Application['status']) { return stages.find(item => item.id === value)?.name || value }
async function load() {
  controller?.abort(); controller = new AbortController(); const request = controller
  loading.value = true; error.value = ''
  try { const result = await api<{ applications: Application[] }>('/api/applications', { signal: request.signal }); if (alive && !request.signal.aborted) applications.value = result.applications }
  catch (cause) { if (alive && !request.signal.aborted) error.value = errorMessage(cause) }
  finally { if (alive && !request.signal.aborted) loading.value = false }
}
function open(item?: Application) {
  if (saving.value) return
  if (editorOpen.value && (company.value || role.value || notes.value) && !window.confirm('放弃当前尚未保存的表单内容？')) return
  editing.value = item ? { ...item } : null
  company.value = item?.company || ''; role.value = item?.role || ''; status.value = item?.status || 'saved'; notes.value = item?.notes || ''; nextAt.value = localDateTime(item?.nextAt || null)
  editorOpen.value = true; formError.value = ''; feedback.value = ''
}
function close() { if (!saving.value) { editorOpen.value = false; editing.value = null; formError.value = '' } }
async function save() {
  if (saving.value || !company.value.trim() || !role.value.trim()) return
  formError.value = ''; feedback.value = ''
  let date: string | null = null
  if (nextAt.value) { const parsed = new Date(nextAt.value); if (Number.isNaN(parsed.getTime())) { formError.value = '请填写有效的下一步时间。'; return }; date = parsed.toISOString() }
  saving.value = true
  const body = { company: company.value.trim(), role: role.value.trim(), status: status.value, notes: notes.value.trim(), nextAt: date, ...(editing.value ? { expectedRevision: editing.value.revision } : {}) }
  try {
    await api<Application>(editing.value ? `/api/applications/${encodeURIComponent(editing.value.id)}` : '/api/applications', { method: editing.value ? 'PUT' : 'POST', body: JSON.stringify(body) })
    if (alive) { editorOpen.value = false; editing.value = null; feedback.value = '投递记录已保存。没有向招聘方发送信息。'; await load() }
  } catch (cause) { if (alive) formError.value = cause instanceof ApiError && cause.status === 409 ? '这份记录已在其他页面更新。你的表单仍保留，请刷新记录、核对后重新打开编辑。' : errorMessage(cause) }
  finally { if (alive) saving.value = false }
}
async function remove(item: Application) {
  if (deleting.value || !window.confirm(`删除「${item.company} · ${item.role}」这条投递记录？这不会撤销真实投递。`)) return
  deleting.value = item.id; error.value = ''
  try { await api(`/api/applications/${encodeURIComponent(item.id)}`, { method: 'DELETE' }); if (alive) { if (editing.value?.id === item.id) close(); feedback.value = '记录已删除。'; await load() } }
  catch (cause) { if (alive) error.value = errorMessage(cause) }
  finally { if (alive) deleting.value = '' }
}
onMounted(load); onUnmounted(() => { alive = false; controller?.abort() })
</script>
<template>
  <div><header class="page-header"><div><p class="eyebrow">ONE OPPORTUNITY, ONE NEXT STEP</p><h1>投递记录</h1><p>从心动到结果，让每个机会都有清晰的下一步。</p></div><button class="button" @click="open()"><Plus :size="16"/>添加投递</button></header><div v-if="!loading && !error" class="application-summary"><span><strong>{{ applications.length }}</strong> 条投递记录</span><span><strong>{{ activeCount }}</strong> 个进行中</span><span><strong>{{ applications.filter(item => item.status === 'interview').length }}</strong> 个面试中</span><span><strong>{{ applications.filter(item => item.status === 'offer').length }}</strong> 个 Offer</span></div><p class="fine-print">这是你的手动求职手记。保存和修改记录不会向招聘方发送申请、消息或日历邀请。</p>
    <p v-if="error" class="error" role="alert">{{ error }}</p><p v-if="feedback" class="success" role="status">{{ feedback }}</p>
    <section v-if="editorOpen" class="card application-editor"><div class="card-heading"><div><h2>{{ editing ? '更新这次投递' : '记下一个新机会' }}</h2><p>{{ editing ? '保留变化，也想清楚下一步。' : '先记录公司与岗位，之后随时更新阶段。' }}</p></div><button class="icon-button" aria-label="关闭投递表单" :disabled="saving" @click="close"><X :size="18"/></button></div><form @submit.prevent="save"><div class="form-grid"><div class="field"><label for="application-company">公司</label><input id="application-company" v-model="company" maxlength="120" required :disabled="saving" placeholder="公司名称"/></div><div class="field"><label for="application-role">岗位</label><input id="application-role" v-model="role" maxlength="120" required :disabled="saving" placeholder="目标岗位"/></div><div class="field"><label for="application-stage">当前阶段</label><select id="application-stage" v-model="status" :disabled="saving"><option v-for="stage in stages" :key="stage.id" :value="stage.id">{{ stage.name }}</option></select></div><div class="field"><label for="application-date">下一步时间（选填）</label><input id="application-date" v-model="nextAt" type="datetime-local" :disabled="saving"/><small>按你当前所在时区记录，不会自动发送提醒。</small></div><div class="field full"><label for="application-notes">备注与下一步（选填）</label><textarea id="application-notes" v-model="notes" rows="3" maxlength="4000" :disabled="saving" placeholder="例如：周三前准备项目介绍，补充岗位要求里的检索实践。"/></div></div><p v-if="formError" class="error" role="alert">{{ formError }}</p><div class="form-actions"><button type="button" class="button secondary" :disabled="saving" @click="close">取消</button><button class="button" :disabled="saving || !company.trim() || !role.trim()"><LoaderCircle v-if="saving" class="spin" :size="15"/>{{ saving ? '正在保存' : '保存记录' }}</button></div></form></section>
    <div class="application-toolbar"><div class="view-switch" role="group" aria-label="显示方式"><button :class="{ active: view === 'board' }" @click="view = 'board'"><Columns3 :size="14"/>看板</button><button :class="{ active: view === 'list' }" @click="view = 'list'"><List :size="14"/>列表</button></div><div class="application-search"><Search :size="14"/><input v-model="search" aria-label="搜索公司或岗位" placeholder="搜索公司、岗位…"/></div><button class="icon-button" aria-label="刷新投递记录" :disabled="loading" @click="load"><RefreshCw :size="16" :class="{ spin: loading }"/></button></div>
    <div v-if="loading && !applications.length" class="loading-state"><LoaderCircle :size="18" class="spin"/>读取投递记录…</div><div v-else-if="!applications.length && !error" class="card empty-state"><BriefcaseBusiness :size="39" :stroke-width="1.1"/><h2>下一次机会，先记在这里。</h2><p>不用一张复杂的表格。从一条公司和岗位记录开始，慢慢跟进每一步。</p><button class="button secondary" @click="open()">添加第一条投递 <ArrowUpRight :size="14"/></button></div><p v-else-if="!filtered.length && search" class="notice">没有匹配的记录，试试其他公司名或岗位名。</p>
    <div v-else-if="view === 'board'" class="application-board"><section v-for="stage in stages" :key="stage.id" class="board-column"><header><span class="stage-dot" :style="{ background: stage.color }"/><h2>{{ stage.name }}</h2><span>{{ filtered.filter(item => item.status === stage.id).length }}</span></header><article v-for="item in filtered.filter(item => item.status === stage.id)" :key="item.id" class="application-card"><h3>{{ item.company }}</h3><p class="application-role">{{ item.role }}</p><p v-if="item.notes" class="application-notes">{{ item.notes }}</p><p v-if="item.nextAt" class="application-next"><CalendarClock :size="12"/>{{ formatDate(item.nextAt) }}</p><div class="application-card-actions"><span>{{ formatDate(item.updatedAt) }}</span><button class="icon-button" :aria-label="`编辑${item.company}的投递`" @click="open(item)"><Pencil :size="13"/></button><button class="icon-button" :aria-label="`删除${item.company}的投递`" :disabled="!!deleting" @click="remove(item)"><LoaderCircle v-if="deleting === item.id" class="spin" :size="13"/><Trash2 v-else :size="13"/></button></div></article><p v-if="!filtered.some(item => item.status === stage.id)" class="board-empty">还没有{{ stage.name === 'Offer' ? ' Offer' : stage.name }}记录</p></section></div>
    <div v-else class="card table-scroll"><table><thead><tr><th>公司 / 岗位</th><th>阶段</th><th>下一步时间</th><th>备注</th><th>操作</th></tr></thead><tbody><tr v-for="item in filtered" :key="item.id"><td><strong>{{ item.company }}</strong><p>{{ item.role }}</p></td><td><span class="badge">{{ label(item.status) }}</span></td><td>{{ formatDate(item.nextAt) }}</td><td class="notes-cell">{{ item.notes || '—' }}</td><td><div class="row"><button class="text-button" @click="open(item)">编辑</button><button class="text-button danger" :disabled="!!deleting" @click="remove(item)">删除</button></div></td></tr></tbody></table></div>
  </div>
</template>
<style scoped>
.application-summary{display:flex;align-items:center;gap:26px;flex-wrap:wrap;border-bottom:1px solid var(--line);padding:0 0 20px;font-size:var(--text-secondary);color:var(--muted)}.application-summary strong{font-family:Georgia,serif;font-weight:400;color:var(--ink);font-size:var(--text-stat);margin-right:7px}.application-editor{margin-top:22px}.application-toolbar{display:flex;align-items:center;gap:12px;flex-wrap:wrap;margin:25px 0 19px}.view-switch{display:flex;padding:3px;border:1px solid var(--line);border-radius:8px;background:var(--soft)}.view-switch button{display:flex;align-items:center;gap:7px;background:transparent;border:0;min-height:2.75rem;padding:6px 12px;font-size:var(--text-control);color:var(--muted);border-radius:5px}.view-switch button.active{background:var(--surface);color:var(--ink);box-shadow:0 1px 3px #3428190d}.application-search{display:flex;align-items:center;gap:8px;margin-left:auto;min-width:0;color:var(--muted);padding:9px 12px;border:1px solid var(--line);border-radius:7px;background:var(--surface)}.application-search input{border:0;background:transparent;outline:none;font-size:var(--text-body);width:14rem;min-width:0}.application-board{display:grid;grid-template-columns:repeat(5,minmax(15rem,1fr));gap:1rem;overflow-x:auto;padding-bottom:20px;min-height:320px;max-width:100%}.board-column{background:var(--soft);border:1px solid var(--line);border-radius:10px;padding:12px;min-width:0}.board-column>header{display:flex;align-items:center;gap:7px;margin-bottom:14px;padding:2px 1px}.stage-dot{width:6px;height:6px;border-radius:50%}.board-column>header h2{font-size:var(--text-control);font-weight:500;margin:0}.board-column>header>span:last-child{font-size:var(--text-caption);color:var(--muted);margin-left:auto}.application-card{padding:14px 12px 8px;background:var(--surface);border:1px solid var(--line);border-radius:8px;margin-bottom:10px;min-width:0}.application-card h3{font-size:var(--text-title-sm);margin-bottom:5px;line-height:1.7}.application-role{font-size:var(--text-body);color:var(--muted);line-height:1.75;margin-bottom:11px}.application-notes{font-size:var(--text-secondary);color:var(--muted);line-height:1.8;white-space:pre-wrap;max-height:120px;overflow:auto}.application-next{display:flex;align-items:center;gap:5px;font-size:var(--text-secondary);color:var(--primary);padding:7px 0;border-top:1px solid var(--line);margin:0}.application-card-actions{display:flex;align-items:center;gap:1px;border-top:1px solid var(--line);margin-top:8px;padding-top:5px;flex-wrap:wrap}.application-card-actions>span{font-size:var(--text-caption);color:var(--muted);margin-right:auto}.application-card-actions .icon-button{width:2.75rem;height:2.75rem}.board-empty{text-align:center;font-size:var(--text-secondary);color:var(--muted);padding:28px 1px}.notes-cell{white-space:pre-wrap;max-width:24rem;min-width:12rem;overflow-wrap:anywhere}td>p{font-size:var(--text-secondary);color:var(--muted);margin:5px 0 0}td .row{flex-wrap:nowrap}
@media(max-width:600px){.application-summary{gap:15px;padding-bottom:14px;font-size:var(--text-secondary)}.application-summary strong{font-size:var(--text-stat);margin-right:4px}.application-toolbar{gap:9px}.application-search{flex:1;min-width:115px;padding:10px}.application-search input{width:100%}.view-switch button{min-height:2.75rem;padding:6px 10px;font-size:var(--text-control)}.application-toolbar>.icon-button{display:none}.application-board{grid-template-columns:repeat(5,230px)}.application-card-actions .icon-button{width:2.75rem;height:2.75rem}}
</style>
