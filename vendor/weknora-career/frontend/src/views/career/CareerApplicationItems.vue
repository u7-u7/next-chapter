<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { careerApplicationsClient } from '@/api/careerApplications'
import CareerApplicationDeleteDialog from './CareerApplicationDeleteDialog.vue'
import type { CareerScopeGuard } from './scope'
import type { ApplicationItem, ApplicationItemFields, ApplicationEvent, ItemKind } from '@/types/careerApplications'
import { emptyApplicationItem, itemFields, createIntent, knownWriteFailure, validApplicationTime, applicationError, displayApplicationTime, applicationItemKindLabel, applicationItemStatusLabel, applicationItemTimeNotice, readApplicationPage } from './applications'
import { latestRead, requireSuccess } from './state'
const props = defineProps<{ applicationId: string; scope: CareerScopeGuard }>()
const emit = defineEmits<{ dirty: [boolean]; busy: [boolean] }>()
const client = careerApplicationsClient(props.scope)
const rows = ref<ApplicationItem[]>([]), total = ref(0), offset = ref(0), events = ref<ApplicationEvent[]>([]), eventTotal = ref(0), eventOffset = ref(0)
const loading = ref(false), error = ref(''), busy = ref(false), editing = ref(false), selected = ref<ApplicationItem | null>(null)
const draft = ref<ApplicationItemFields>(emptyApplicationItem('todo')), baseline = ref(''), pending = ref<ReturnType<typeof createIntent<ApplicationItemFields>> | null>(null)
const unknown = ref(false), fresh = ref<ApplicationItem | null>(null), deleting = ref<ApplicationItem | null>(null), result = ref('')
const addTodo = ref<HTMLButtonElement | null>(null), titleInput = ref<HTMLInputElement | null>(null)
const writeStatus = ref<HTMLElement | null>(null)
let editorTrigger: HTMLElement | undefined, deleteTrigger: HTMLElement | undefined
const read = latestRead(); let epoch = 0
const now = ref(Date.now())
const timeNotices = computed(() => new Map(rows.value.map(row => [row.id, applicationItemTimeNotice(row, now.value)])))
let clock: ReturnType<typeof setInterval> | undefined
const dirty = computed(() => busy.value || unknown.value || !!deleting.value || (editing.value && JSON.stringify(draft.value) !== baseline.value))
watch(busy, value => emit('busy', value), { immediate: true })
watch(dirty, value => emit('dirty', value), { immediate: true })
async function load() {
 now.value = Date.now()
 const token = read.start(); loading.value = true; error.value = ''
 try {
  const app = props.applicationId, requestedOffset = offset.value, requestedHistoryOffset = eventOffset.value
  const [items, history] = await Promise.all([
   readApplicationPage(next => client.items(app, next, token.signal), requestedOffset, token.isCurrent),
   readApplicationPage(next => client.history(app, next, token.signal), requestedHistoryOffset, token.isCurrent),
  ])
  if (!token.isCurrent() || !items || !history) return
  rows.value = items.page.data; total.value = items.page.total; offset.value = items.offset
  events.value = history.page.data; eventTotal.value = history.page.total; eventOffset.value = history.offset
 } catch (e) { if (token.isCurrent()) { error.value = applicationError(e); rows.value = []; events.value = [] } }
 finally { if (token.isCurrent()) loading.value = false }
}
function restoreFocus(trigger?: HTMLElement) {
 void nextTick(() => (trigger?.isConnected ? trigger : addTodo.value)?.focus())
}
function close() {
 if (busy.value) return
 if (dirty.value && !window.confirm('放弃此处未保存内容或未确认请求？请先核对服务器结果，避免重复创建。')) return
 editing.value = false; pending.value = null; unknown.value = false; fresh.value = null; deleting.value = null
 restoreFocus(editorTrigger)
}
function edit(row: ApplicationItem | null, kind: ItemKind, trigger: HTMLElement) {
 if (busy.value || (dirty.value && !window.confirm('放弃当前未保存内容？未确认创建应先重试同一请求核对。'))) return
 selected.value = row; draft.value = row ? itemFields(row) : emptyApplicationItem(kind); baseline.value = JSON.stringify(draft.value); editing.value = true; pending.value = null; unknown.value = false; fresh.value = null; error.value = ''; result.value = ''
 editorTrigger = trigger
 void nextTick(() => titleInput.value?.focus())
}
function validate() {
 const value = draft.value
 if (value.interview) return validApplicationTime(value.interview.starts_at) && validApplicationTime(value.interview.ends_at) && !!value.interview.starts_at && !!value.interview.ends_at && Date.parse(value.interview.ends_at) > Date.parse(value.interview.starts_at)
 return validApplicationTime(value.offer?.deadline ?? value.todo?.due_at ?? null)
}
async function save() {
 if (busy.value || !props.scope.ensureCurrent()) return
 if (!validate()) { error.value = '请输入带时区的 RFC3339 时间；面试结束须晚于开始。'; return }
 const current = epoch, app = props.applicationId; busy.value = true; error.value = ''; result.value = ''
 if (!selected.value && !pending.value) pending.value = createIntent(itemFields(draft.value))
 try {
  const saved = selected.value ? await client.updateItem(app, selected.value.id, itemFields(draft.value), selected.value.revision) : await client.createItem(app, pending.value!.fields, pending.value!.key)
  if (current !== epoch) return
  requireSuccess(saved); editing.value = false; unknown.value = false; pending.value = null; fresh.value = null; result.value = '事项已保存。'
  void nextTick(() => writeStatus.value?.focus())
  await load()
 } catch (e) { if (current === epoch) { error.value = applicationError(e); unknown.value = !knownWriteFailure(e); if (!unknown.value) pending.value = null } }
 finally { if (current === epoch) busy.value = false }
}
async function reloadConflict() {
 if (!selected.value || busy.value) return
 const current = epoch; busy.value = true
 try { const v = requireSuccess(await client.item(props.applicationId, selected.value.id)).data; if (current === epoch) fresh.value = v }
 catch (e) { if (current === epoch) error.value = applicationError(e) }
 finally { if (current === epoch) busy.value = false }
}
function useFresh() { if (fresh.value && window.confirm('已核对服务器最新事项；将保留你的草稿并以最新修订再次保存。确定吗？')) { selected.value = fresh.value; fresh.value = null; unknown.value = false } }
function requestDelete(row: ApplicationItem, trigger: HTMLElement) {
 deleting.value = row
 deleteTrigger = trigger
 error.value = ''; result.value = ''
}
function cancelDelete() {
 deleting.value = null
 error.value = ''
 restoreFocus(deleteTrigger)
}
async function remove() {
 const target = deleting.value
 if (!target || busy.value) return
 const current = epoch; busy.value = true; error.value = ''
 try {
  requireSuccess(await client.removeItem(props.applicationId, target.id, target.revision))
  if (current === epoch) {
   if (selected.value?.id === target.id) {
    selected.value = null; editing.value = false; fresh.value = null
   }
   deleting.value = null; result.value = '事项已删除。'
   await load()
   if (current === epoch) writeStatus.value?.focus()
  }
 }
 catch (e) { if (current === epoch) error.value = applicationError(e, 'delete') }
 finally { if (current === epoch) busy.value = false }
}
function reset() { epoch++; read.cancel(); rows.value = []; events.value = []; total.value = 0; eventTotal.value = 0; offset.value = 0; eventOffset.value = 0; editing.value = false; unknown.value = false; pending.value = null; selected.value = null; deleting.value = null; fresh.value = null; error.value = ''; result.value = ''; busy.value = false }
watch(() => props.applicationId, () => { reset(); load() }, { immediate: true })
onMounted(() => { clock = setInterval(() => { now.value = Date.now() }, 60000) })
onUnmounted(() => { if (clock) clearInterval(clock); reset() })
</script>
<template>
 <section class="career-card application-items"><h2>面试、Offer 与待办</h2><p>仅手动记录，不发送站外通知或同步日历。时间按明确时区输入，服务器以 UTC 保存；页面时间提示依据本机时钟，约每分钟更新，不自动更改状态。</p>
 <p v-if="error && !deleting" role="alert" class="career-error">{{ error }}</p><p v-if="result" ref="writeStatus" role="status" tabindex="-1">{{ result }}</p>
 <div class="application-actions"><button type="button" :disabled="busy || unknown" @click="edit(null, 'interview', $event.currentTarget as HTMLElement)">添加面试</button><button type="button" :disabled="busy || unknown" @click="edit(null, 'offer', $event.currentTarget as HTMLElement)">添加 Offer</button><button ref="addTodo" type="button" :disabled="busy || unknown" @click="edit(null, 'todo', $event.currentTarget as HTMLElement)">添加待办</button><button type="button" :disabled="busy" @click="load">刷新列表</button></div>
 <p v-if="loading" role="status">正在读取事项…</p><p v-else-if="!rows.length && !error">当前页没有事项。</p>
 <ul><li v-for="row in rows" :key="row.id"><strong>{{ row.title }}</strong> · {{ applicationItemKindLabel(row.kind) }} · {{ applicationItemStatusLabel(row) }}<p v-if="timeNotices.get(row.id)" class="career-notice" role="status">{{ timeNotices.get(row.id) }}</p><br v-if="!timeNotices.get(row.id)"/><template v-if="row.interview"><span :title="row.interview.starts_at">开始：{{ displayApplicationTime(row.interview.starts_at, row.interview.timezone) }}</span><br/><span :title="row.interview.ends_at">结束：{{ displayApplicationTime(row.interview.ends_at, row.interview.timezone) }}</span></template><span v-else>截止：{{ displayApplicationTime(row.offer?.deadline || row.todo?.due_at) }}</span><button type="button" :disabled="busy || unknown" @click="edit(row, row.kind, $event.currentTarget as HTMLElement)">编辑</button><button type="button" :disabled="busy || dirty" @click="requestDelete(row, $event.currentTarget as HTMLElement)">删除</button></li></ul>
 <nav aria-label="事项分页">共 {{ total }} 条，本页 {{ offset + (rows.length ? 1 : 0) }}–{{ offset + rows.length }}<button :disabled="loading || busy || offset === 0" @click="offset -= 20; load()">上一页</button><button :disabled="loading || busy || offset + 20 >= total" @click="offset += 20; load()">下一页</button></nav>
 <form v-if="editing" @submit.prevent="save"><fieldset :disabled="busy || unknown"><legend>{{ selected ? '编辑事项' : '新事项' }} · {{ applicationItemKindLabel(draft.kind) }}</legend><label>标题<input ref="titleInput" v-model="draft.title" required maxlength="200"/></label><label>备注<textarea v-model="draft.notes" maxlength="4000"/></label>
 <template v-if="draft.interview"><label>开始（如 2026-10-30T15:00:00+08:00）<input v-model="draft.interview.starts_at" required/></label><label>结束（带时区）<input v-model="draft.interview.ends_at" required/></label><label>IANA 展示时区<input v-model="draft.interview.timezone" required placeholder="Asia/Shanghai"/></label><label>地点<input v-model="draft.interview.location" maxlength="500"/></label><label>状态<select v-model="draft.interview.status"><option value="scheduled">已安排</option><option value="completed">已完成</option><option value="cancelled">已取消</option></select></label></template>
 <template v-if="draft.offer"><label>Offer 详情<textarea v-model="draft.offer.details" maxlength="4000"/></label><label>截止时间（带时区，可空）<input v-model="draft.offer.deadline"/></label><label>状态<select v-model="draft.offer.status"><option value="pending">待决定</option><option value="accepted">已接受</option><option value="declined">已拒绝</option><option value="expired">已过期（手动确认）</option></select></label></template>
 <template v-if="draft.todo"><label>截止时间（带时区，可空）<input v-model="draft.todo.due_at"/></label><label>状态<select v-model="draft.todo.status"><option value="open">待办</option><option value="done">完成</option><option value="cancelled">取消</option></select></label></template><button type="submit">保存事项</button></fieldset>
 <p v-if="unknown" role="alert">写入结果未确认。新建请求已锁定原内容和幂等键，不会自动创建另一个事项。</p><button v-if="unknown && !selected" type="button" :disabled="busy" @click="save">用原请求核对 / 重试</button><button v-if="selected" type="button" :disabled="busy" @click="reloadConflict">读取服务器最新事项供核对</button><div v-if="fresh"><h3>服务器当前值（你的草稿未覆盖）</h3><pre>{{ fresh }}</pre><button type="button" @click="useFresh">确认以新修订保存当前草稿</button></div><button type="button" :disabled="busy" @click="close">取消 / 关闭</button></form>
 <CareerApplicationDeleteDialog v-if="deleting" title="删除事项确认" :busy="busy" :error="error" @cancel="cancelDelete" @confirm="remove">确定删除“{{ deleting.title }}”？此操作不删除投递记录。</CareerApplicationDeleteDialog>
 <details><summary>手动变更历史（非内容版本、非企业事件证明）</summary><ol><li v-for="event in events" :key="event.id">{{ displayApplicationTime(event.created_at) }} · {{ event.entity }} {{ event.action }} · {{ event.from_state }} → {{ event.to_state }} · 修订 {{ event.revision }}</li></ol><p>共 {{ eventTotal }} 条，本页 {{ eventOffset + (events.length ? 1 : 0) }}–{{ eventOffset + events.length }}</p><button :disabled="loading || eventOffset === 0" @click="eventOffset -= 20; load()">上一页历史</button><button :disabled="loading || eventOffset + 20 >= eventTotal" @click="eventOffset += 20; load()">下一页历史</button></details>
 </section>
</template>

<style scoped>
label { display:flex; flex-direction:column; gap:var(--app-space-1); margin:var(--app-space-3) 0; }
input,textarea,select { background:var(--c-bg); color:var(--c-text); border:1px solid var(--c-line); border-radius:var(--app-radius-sm); padding:var(--app-space-2); max-width:100%; }
button { padding:var(--app-space-2); margin:var(--app-space-1); background:var(--c-surface); color:var(--c-text); border:1px solid var(--c-line); border-radius:var(--app-radius-sm); }
fieldset { border:0; padding:0; } pre { white-space:pre-wrap; overflow-wrap:anywhere; } li { margin:var(--app-space-3) 0; }
</style>
