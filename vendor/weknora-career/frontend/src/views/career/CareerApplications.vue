<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onUnmounted } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { careerApplicationsClient } from '@/api/careerApplications'
import { applicationStages, stageLabels, type Application, type ApplicationFields, type ApplicationStage } from '@/types/careerApplications'
import { emptyApplication, applicationFields, createIntent, knownWriteFailure, validApplicationTime, applicationError, transitionApplicationSelection, displayApplicationTime, readApplicationPage } from './applications'
import { useCareerScope } from './useCareerScope'
import { latestRead, requireSuccess } from './state'
import CareerScopeNotice from './CareerScopeNotice.vue'
import CareerApplicationItems from './CareerApplicationItems.vue'
import CareerApplicationDeleteDialog from './CareerApplicationDeleteDialog.vue'
const view = ref<'list' | 'board'>('list'), filter = ref<ApplicationStage | ''>(''), rows = ref<Application[]>([]), total = ref(0), offset = ref(0)
const emptyColumn = (): { rows: Application[]; total: number; offset: number } => ({ rows: [], total: 0, offset: 0 })
const columns = ref<Record<ApplicationStage, ReturnType<typeof emptyColumn>>>({ saved: emptyColumn(), applied: emptyColumn(), interview: emptyColumn(), offer: emptyColumn(), accepted: emptyColumn(), rejected: emptyColumn(), withdrawn: emptyColumn() })
const loading = ref(false), busy = ref(false), error = ref(''), message = ref(''), editing = ref(false), selected = ref<Application | null>(null), detail = ref<Application | null>(null), deleting = ref<Application | null>(null)
const draft = ref<ApplicationFields>(emptyApplication()), baseline = ref(''), unknown = ref(false), pending = ref<ReturnType<typeof createIntent<ApplicationFields>> | null>(null), fresh = ref<Application | null>(null), itemDirty = ref(false), itemBusy = ref(false)
const newButton = ref<HTMLButtonElement | null>(null), companyInput = ref<HTMLInputElement | null>(null)
const detailHeading = ref<HTMLElement | null>(null), writeStatus = ref<HTMLElement | null>(null)
let editorTrigger: HTMLElement | undefined, deleteTrigger: HTMLElement | undefined
const read = latestRead(), detailRead = latestRead(); let epoch = 0
function clear() { epoch++; read.cancel(); detailRead.cancel(); rows.value = []; total.value = 0; for (const stage of applicationStages) columns.value[stage] = { rows: [], total: 0, offset: 0 }; detail.value = null; selected.value = null; editing.value = false; busy.value = false; error.value = ''; message.value = ''; draft.value = emptyApplication(); pending.value = null; unknown.value = false; fresh.value = null; deleting.value = null; itemDirty.value = false; itemBusy.value = false }
const { guard: scope, changed, reload: reloadScope } = useCareerScope(clear)
const client = careerApplicationsClient(scope)
const dirty = computed(() => busy.value || itemBusy.value || unknown.value || itemDirty.value || !!deleting.value || (editing.value && JSON.stringify(draft.value) !== baseline.value))
function allowLeave() { return !dirty.value || (!busy.value && !itemBusy.value && window.confirm('有未保存内容或结果尚未确认的请求。离开将丢失本地草稿 / 幂等恢复键，请先核对结果。仍要离开吗？')) }
onBeforeRouteLeave(allowLeave)
const beforeUnload = (e: BeforeUnloadEvent) => { if (dirty.value) { e.preventDefault(); e.returnValue = '' } }
async function load() {
 if (!scope.ensureCurrent()) return
 const token = read.start(); loading.value = true; error.value = ''
 try {
  if (view.value === 'list') {
   const stage = filter.value, requestedOffset = offset.value
   const result = await readApplicationPage(next => client.list(stage, next, token.signal), requestedOffset, token.isCurrent)
   if (!token.isCurrent() || !result) return
   rows.value = result.page.data; total.value = result.page.total; offset.value = result.offset
  } else {
   // Every stage has independent real pagination. No first-page-as-total illusion.
   const pages = await Promise.all(applicationStages.map(async stage => ({ stage, result: await readApplicationPage(next => client.list(stage, next, token.signal), columns.value[stage].offset, token.isCurrent) })))
   if (!token.isCurrent()) return
   for (const { stage, result } of pages) {
    if (!result) return
    columns.value[stage] = { rows: result.page.data, total: result.page.total, offset: result.offset }
   }
  }
 } catch (e) { if (token.isCurrent()) { error.value = applicationError(e); rows.value = []; for (const stage of applicationStages) columns.value[stage].rows = [] } }
 finally { if (token.isCurrent()) loading.value = false }
}
function switchView(next: 'list' | 'board') { view.value = next; load() }
function resetSelection() {
 detailRead.cancel(); detail.value = null; itemDirty.value = false; selected.value = null
 editing.value = false; pending.value = null; unknown.value = false; fresh.value = null; deleting.value = null
 error.value = ''; message.value = ''
}
function edit(row: Application | null, trigger?: HTMLElement): boolean {
 return transitionApplicationSelection(allowLeave, resetSelection, () => {
  selected.value = row; draft.value = row ? applicationFields(row) : emptyApplication()
  baseline.value = JSON.stringify(draft.value); editing.value = true
  editorTrigger = trigger
  void nextTick(() => companyInput.value?.focus())
 })
}
function restoreFocus(trigger?: HTMLElement) {
 void nextTick(() => (trigger?.isConnected ? trigger : newButton.value)?.focus())
}
function close() { transitionApplicationSelection(allowLeave, resetSelection, () => restoreFocus(editorTrigger)) }
async function show(row: Application) {
 if (!transitionApplicationSelection(allowLeave, resetSelection, () => {})) return
 const token = detailRead.start()
 try {
  const value = requireSuccess(await client.get(row.id, token.signal)).data
  if (token.isCurrent()) {
   detail.value = value
   void nextTick(() => detailHeading.value?.focus())
  }
 }
 catch (e) { if (token.isCurrent()) error.value = applicationError(e) }
}
async function save() {
 if (busy.value || !scope.ensureCurrent()) return
 if (!validApplicationTime(draft.value.applied_at)) { error.value = '投递时间须为带时区 RFC3339，例如 2026-10-30T15:00:00+08:00；也可留空。'; return }
 const current = epoch; busy.value = true; error.value = ''; message.value = ''
 if (!selected.value && !pending.value) pending.value = createIntent(applicationFields(draft.value))
 try {
  const response = selected.value ? await client.update(selected.value.id, applicationFields(draft.value), selected.value.revision) : await client.create(pending.value!.fields, pending.value!.key)
  if (current !== epoch) return
  const saved = requireSuccess(response).data; editing.value = false; unknown.value = false; pending.value = null; fresh.value = null; detail.value = saved; message.value = '手动记录已保存，未向企业发送任何内容。'
  void nextTick(() => detailHeading.value?.focus())
  await load()
 } catch (e) { if (current === epoch) { error.value = applicationError(e); unknown.value = !knownWriteFailure(e); if (!unknown.value) pending.value = null } }
 finally { if (current === epoch) busy.value = false }
}
async function latest() {
 if (!selected.value || busy.value) return
 const current = epoch; busy.value = true
 try { const row = requireSuccess(await client.get(selected.value.id)).data; if (current === epoch) fresh.value = row }
 catch (e) { if (current === epoch) error.value = applicationError(e) }
 finally { if (current === epoch) busy.value = false }
}
function rebase() { if (fresh.value && window.confirm('确认已核对最新服务器记录？将保留你的草稿，以服务器最新修订进行下一次保存。')) { selected.value = fresh.value; fresh.value = null; unknown.value = false } }
function requestDelete(row: Application, trigger: HTMLElement) {
 transitionApplicationSelection(allowLeave, resetSelection, () => {
  deleting.value = row
  deleteTrigger = trigger
 })
}
function cancelDelete() {
 deleting.value = null
 error.value = ''
 restoreFocus(deleteTrigger)
}
async function remove() {
 if (!deleting.value || busy.value) return
 const current = epoch; busy.value = true; error.value = ''
 try {
  requireSuccess(await client.remove(deleting.value.id, deleting.value.revision))
  if (current === epoch) {
   deleting.value = null; message.value = '记录及关联事项已删除；原始简历/JD 未删除。'
   await load()
   if (current === epoch) writeStatus.value?.focus()
  }
 }
 catch (e) { if (current === epoch) error.value = applicationError(e, 'delete') }
 finally { if (current === epoch) busy.value = false }
}
function stageChange(row: Application, stage: ApplicationStage, trigger?: HTMLElement) { if (row.stage === stage) return; if (edit(row, trigger)) draft.value.stage = stage }
function selectStage(row: Application, event: Event) {
 const select = event.currentTarget as HTMLSelectElement
 const stage = select.value as ApplicationStage
 // The card only displays the persisted stage until the user saves the editor.
 select.value = row.stage
 stageChange(row, stage, select)
}
function scrollBoard(event: KeyboardEvent, direction: -1 | 1) {
 const board = event.currentTarget as HTMLElement
 board.scrollBy(direction * Math.round(board.clientWidth * .8), 0)
}
const dragging = ref<Application | null>(null)
function drop(stage: ApplicationStage) { if (dragging.value) stageChange(dragging.value, stage); dragging.value = null }
onMounted(() => { window.addEventListener('beforeunload', beforeUnload); load() })
onUnmounted(() => { window.removeEventListener('beforeunload', beforeUnload); clear() })
</script>
<template>
 <header class="career-page-header"><div><p class="career-eyebrow">MANUAL CAREER TRACKER</p><h1>求职进度</h1><p>收藏、投递、面试、Offer 和待办，统一保存到你的私人记录。</p></div><button ref="newButton" type="button" :disabled="busy || unknown || changed" @click="edit(null, $event.currentTarget as HTMLElement)">新建记录</button></header>
 <CareerScopeNotice v-if="changed" @reload="reloadScope"/>
 <template v-else><div class="career-notice">所有阶段和事项均为你的手动记录，不代表企业确认；平台不会自动投递、发信、同步日历或调用模型。拖动仅打开待确认草稿，不会悄悄保存。</div>
 <p v-if="error && !deleting" role="alert" class="career-error">{{ error }}</p><p v-if="message" ref="writeStatus" role="status" tabindex="-1">{{ message }}</p>
 <div class="application-actions"><button :aria-pressed="view === 'list'" @click="switchView('list')">列表</button><button :aria-pressed="view === 'board'" @click="switchView('board')">看板</button><button :disabled="loading || busy" @click="load">刷新</button><label v-if="view === 'list'">阶段筛选<select v-model="filter" @change="offset = 0; load()"><option value="">全部</option><option v-for="stage in applicationStages" :key="stage" :value="stage">{{ stageLabels[stage] }}</option></select></label></div>
 <p v-if="loading" role="status">正在读取你的记录…</p>
 <section v-if="view === 'list'" class="career-card"><p v-if="!loading && !error && !rows.length">当前页没有记录，可以新建一条。</p><div class="application-table" role="region" aria-label="手动求职记录表，可横向滚动" tabindex="0"><table><caption>手动求职记录</caption><thead><tr><th>公司 / 岗位</th><th>阶段</th><th>城市 / 时间</th><th>操作</th></tr></thead><tbody><tr v-for="row in rows" :key="row.id"><td>{{ row.company }}<br/>{{ row.role }}</td><td>{{ stageLabels[row.stage] }}</td><td>{{ row.city }}<br/>{{ displayApplicationTime(row.applied_at) }}</td><td><button @click="show(row)">查看事项</button><button @click="edit(row, $event.currentTarget as HTMLElement)">编辑</button><button @click="requestDelete(row, $event.currentTarget as HTMLElement)">删除</button></td></tr></tbody></table></div><nav aria-label="记录分页">共 {{ total }} 条，本页 {{ offset + (rows.length ? 1 : 0) }}–{{ offset + rows.length }}<button :disabled="loading || offset === 0" @click="offset -= 20; load()">上一页</button><button :disabled="loading || offset + 20 >= total" @click="offset += 20; load()">下一页</button></nav></section>
 <section v-else class="application-board" aria-label="求职阶段看板，可横向滚动" tabindex="0" @keydown.left.self.prevent="scrollBoard($event, -1)" @keydown.right.self.prevent="scrollBoard($event, 1)"><section v-for="stage in applicationStages" :key="stage" class="career-card application-column" @dragover.prevent @drop.prevent="drop(stage)"><h2>{{ stageLabels[stage] }} · {{ columns[stage].total }}</h2><p>当前列第 {{ columns[stage].offset / 20 + 1 }} 页，显示 {{ columns[stage].rows.length }} 条，不是全部记录。</p><article v-for="row in columns[stage].rows" :key="row.id" :draggable="!busy && !dirty" @dragstart="dragging = row" @dragend="dragging = null"><h3>{{ row.company }}</h3><p>{{ row.role }} · {{ row.city }}</p><button @click="show(row)">事项</button><button @click="edit(row, $event.currentTarget as HTMLElement)">编辑</button><label>调整阶段（需确认保存）<select :value="row.stage" :disabled="busy || dirty" @change="selectStage(row, $event)"><option v-for="target in applicationStages" :key="target" :value="target">{{ stageLabels[target] }}</option></select></label></article><p v-if="!loading && !error && !columns[stage].rows.length">当前页暂无记录。</p><button :disabled="loading || columns[stage].offset === 0" @click="columns[stage].offset -= 20; load()">上一页</button><button :disabled="loading || columns[stage].offset + 20 >= columns[stage].total" @click="columns[stage].offset += 20; load()">下一页</button></section></section>
 <form v-if="editing" class="career-card application-form" aria-labelledby="application-form-title" @submit.prevent="save"><h2 id="application-form-title">{{ selected ? '编辑记录' : '新建记录' }}</h2><fieldset :disabled="busy || unknown"><label>公司<input ref="companyInput" v-model="draft.company" required maxlength="200"/></label><label>岗位<input v-model="draft.role" required maxlength="200"/></label><label>城市<input v-model="draft.city" maxlength="100"/></label><label>阶段<select v-model="draft.stage"><option v-for="stage in applicationStages" :key="stage" :value="stage">{{ stageLabels[stage] }}</option></select></label><label>实际投递时间（可空，带时区）<input v-model="draft.applied_at" placeholder="2026-10-30T15:00:00+08:00"/></label><label>备注<textarea v-model="draft.notes" maxlength="4000"/></label><button type="submit">确认保存</button></fieldset><p v-if="unknown" role="alert">写入结果未确认。新建内容与幂等键已锁定，不会自动创建重复记录；请用原请求核对。</p><button v-if="unknown && !selected" type="button" :disabled="busy" @click="save">用原请求核对 / 重试</button><button v-if="selected" type="button" :disabled="busy" @click="latest">读取最新记录供核对（保留草稿）</button><div v-if="fresh"><h3>服务器最新记录</h3><pre>{{ fresh }}</pre><button type="button" @click="rebase">核对后按新修订保存我的草稿</button></div><button type="button" :disabled="busy" @click="close">取消 / 关闭</button></form>
 <CareerApplicationDeleteDialog v-if="deleting" title="删除求职记录确认" :busy="busy" :error="error" @cancel="cancelDelete" @confirm="remove">确定删除 {{ deleting.company }} / {{ deleting.role }} 及全部事项和变更历史？不会删除原始简历和 JD。此操作不可撤销。</CareerApplicationDeleteDialog>
 <section v-if="detail" class="career-card"><h2 ref="detailHeading" tabindex="-1">{{ detail.company }} / {{ detail.role }}</h2><p>{{ stageLabels[detail.stage] }} · 修订 {{ detail.revision }}</p><p class="application-notes">{{ detail.notes }}</p><CareerApplicationItems :key="detail.id" :application-id="detail.id" :scope="scope" @dirty="itemDirty = $event" @busy="itemBusy = $event"/></section>
 </template>
</template>
<style scoped>
.application-actions { display:flex; flex-wrap:wrap; gap:12px; margin:18px 0; align-items:center; }
.application-board { display:grid; grid-template-columns:repeat(7,minmax(250px,1fr)); gap:16px; overflow-x:auto; }
.application-column article { border:1px solid var(--c-line); border-radius:var(--app-radius-lg); padding:12px; margin:12px 0; }
.application-table { overflow:auto; } table { width:100%; min-width:640px; border-collapse:collapse; text-align:left; } th,td { padding:12px; border-bottom:1px solid var(--c-line); }
label { display:flex; flex-direction:column; gap:5px; margin:10px 0; } input,textarea,select { background:var(--c-bg); color:var(--c-text); border:1px solid var(--c-line); border-radius:var(--app-radius-sm); padding:9px; max-width:100%; } button { margin:4px; padding:8px 12px; cursor:pointer; white-space:nowrap; } button:disabled { cursor:not-allowed; opacity:.6; } .application-table:focus-visible,.application-board:focus-visible,button:focus-visible,input:focus-visible,select:focus-visible,textarea:focus-visible { outline:2px solid var(--c-cyan); outline-offset:2px; } fieldset { border:0; padding:0; } pre,.application-notes { white-space:pre-wrap; overflow-wrap:anywhere; } .application-form { margin-top:20px; }
</style>
