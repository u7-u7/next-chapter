<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { LoaderCircle, X } from '@lucide/vue'
import type { Application, RagDocument } from '../../../shared/contracts'
import { applicationProgressLabels, applicationProgressOrder, examPolicyLabels, milestoneLabels } from '../../../shared/application-tracker'
import { applicationDraft, applicationPayload, milestoneKeys } from '../lib/applicationDraft'
import { api, ApiError, errorMessage } from '../lib/api'
import ApplicationJobField from './ApplicationJobField.vue'

const props = defineProps<{ application: Application | null; initialSection?: 'collection' | 'progress' }>()
const emit = defineEmits<{ saved: [record: Application, note?: string]; cancel: []; navigate: []; refresh: [] }>()
const current = ref(props.application), draft = ref(applicationDraft(props.application))
const originalForm = ref(JSON.stringify(draft.value))
const section = ref(props.initialSection ?? 'collection'), dialog = ref<HTMLDialogElement>()
const file = ref<File | null>(null), added = ref<RagDocument | null>(null)
const busy = ref(false), uploading = ref(false), issue = ref(''), conflict = ref(false)
const dirty = computed(() => !!file.value || JSON.stringify(draft.value) !== originalForm.value)
const clientId = crypto.randomUUID()
let fileKey = crypto.randomUUID(), fileMetadata: { title: string; company: string } | undefined
let alive = true, controller: AbortController | undefined
const recruitmentTypes = ['秋招', '秋招提前批', '秋招补录', '春招', '暑期实习', '日常实习', '实习', '校招', '社招']
const extraFields = [
  { key: 'industry', label: '公司行业', limit: 120, hint: '如半导体' },
  { key: 'cohort', label: '面向届次', limit: 120, hint: '如 2027 届' },
  { key: 'education', label: '学历要求', limit: 2000, hint: '如本科及以上' },
  { key: 'salary', label: '薪资', limit: 1000, hint: '按招聘方公布的信息填写' },
] as const

function selectFile(value: File | null) {
  file.value = value
  fileKey = crypto.randomUUID(); fileMetadata = undefined; added.value = null
  issue.value = ''
}
function selectDocument(id: string | null) {
  if (id !== draft.value.tracking.jdDocumentId) added.value = null
  draft.value.tracking.jdDocumentId = id
}
function canLeave() {
  return !busy.value && (!dirty.value || window.confirm('放弃这条记录尚未保存的修改？'))
}
function close() { if (canLeave()) emit('cancel') }
onBeforeRouteLeave(to => to.name === 'auth' || canLeave())
onBeforeRouteUpdate((to, from) => {
  if (to.query.application === from.query.application || to.query.application === current.value?.id) return
  if (!canLeave()) return false
  emit('navigate')
})
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => { alive = false; controller?.abort(); dialog.value?.close() })

async function reloadRecord() {
  if (busy.value || !current.value || !window.confirm('载入最新记录会替换当前未保存的修改。继续？')) return
  busy.value = true; controller = new AbortController()
  try {
    const latest = await api<Application>('/api/applications/' + current.value.id, { signal: controller.signal })
    if (!alive) return
    current.value = latest; draft.value = applicationDraft(latest)
    originalForm.value = JSON.stringify(draft.value); file.value = null; added.value = null
    conflict.value = false; issue.value = ''
  } catch (cause) { if (alive) issue.value = errorMessage(cause) }
  finally { if (alive) busy.value = false }
}
async function save() {
  if (busy.value) return
  issue.value = ''; conflict.value = false
  let body: ReturnType<typeof applicationPayload>
  try { body = applicationPayload(draft.value, current.value) }
  catch (cause) { issue.value = cause instanceof Error ? cause.message : '请核对表单。'; return }
  busy.value = true
  controller = new AbortController()
  try {
    if (file.value) {
      uploading.value = true
      // A retry reuses the original upload even if the application title was subsequently edited.
      fileMetadata ??= { title: body.role, company: body.company }
      const upload = new FormData()
      upload.set('file', file.value); upload.set('title', fileMetadata.title); upload.set('company', fileMetadata.company); upload.set('requestKey', fileKey)
      const doc = await api<RagDocument>('/api/jobs/files', { method: 'POST', body: upload, signal: controller.signal })
      if (!alive) return
      added.value = doc; draft.value.tracking.jdDocumentId = doc.id
      body.tracking.jdDocumentId = doc.id; file.value = null; uploading.value = false
    }
    const existing = current.value
    const saved = await api<Application>(existing ? '/api/applications/' + existing.id : '/api/applications', {
      method: existing ? 'PUT' : 'POST', signal: controller.signal,
      body: JSON.stringify({ ...body, ...(existing ? { expectedRevision: existing.revision } : { clientId }) }),
    })
    if (!alive) return
    if (!existing && (saved.company !== body.company || saved.role !== body.role || saved.status !== body.status ||
      saved.notes !== body.notes || saved.nextAt !== body.nextAt ||
      Object.entries(body.tracking).some(([key, value]) => JSON.stringify(saved.tracking[key as keyof typeof saved.tracking]) !== JSON.stringify(value)))) {
      // A response can be lost after creation. Keep subsequent edits instead of claiming they were applied.
      current.value = saved; originalForm.value = JSON.stringify(applicationDraft(saved))
      conflict.value = true; issue.value = '这个机会之前已保存。当前表单包含其他修改，核对后可更新已有记录。'
      emit('refresh')
      return
    }
    emit('saved', saved, added.value && added.value.status !== 'ready' ? '求职记录和 JD 原件已保存。文字检索尚未就绪，仍可下载原件。' : undefined)
  } catch (cause) {
    if (!alive) return
    conflict.value = !!current.value && cause instanceof ApiError && cause.code !== 'scope_changed' && cause.status === 409
    if (conflict.value) emit('refresh')
    issue.value = conflict.value ? '记录已在其他页面更新。你的表单仍保留，可以先核对再载入最新记录。' : errorMessage(cause)
    if (added.value && !file.value) issue.value += ' 本次上传的 JD 已存入个人目标岗位，可继续关联。'
  } finally {
    if (alive) { busy.value = false; uploading.value = false }
  }
}
</script>

<template>
  <dialog ref="dialog" class="application-editor" aria-labelledby="application-editor-title" @cancel.prevent="close" @click.self="close">
    <form class="tracker-form" novalidate @submit.prevent="save">
      <header class="editor-heading">
        <h2 id="application-editor-title">{{ current ? '编辑求职记录' : '收集一个机会' }}</h2>
        <button type="button" class="icon-button" aria-label="关闭求职记录" :disabled="busy" @click="close"><X :size="20"/></button>
      </header>
      <div class="editor-scroll">
        <fieldset :disabled="busy" class="fields">
          <div class="form-grid">
            <div class="field"><label for="application-company">公司 <span>必填</span></label><input id="application-company" v-model="draft.company" required maxlength="120" autofocus placeholder="公司名称"/></div>
            <div class="field"><label for="application-role">岗位 <span>必填</span></label><input id="application-role" v-model="draft.role" required maxlength="120" placeholder="职位名称"/></div>
          </div>
          <div class="form-tabs" role="group" aria-label="编辑内容">
            <button type="button" :aria-pressed="section === 'collection'" @click="section = 'collection'">招聘信息</button>
            <button type="button" :aria-pressed="section === 'progress'" @click="section = 'progress'">投递与面试</button>
          </div>
          <section v-if="section === 'collection'" aria-label="招聘信息">
            <div class="form-grid">
              <div class="field"><label for="tracker-type">招聘类型</label><input id="tracker-type" v-model="draft.tracking.recruitmentType" list="tracker-types" maxlength="120" placeholder="如秋招、暑期实习"/><datalist id="tracker-types"><option v-for="option in recruitmentTypes" :key="option" :value="option"/></datalist></div>
              <div class="field"><label for="tracker-cities">工作地点</label><input id="tracker-cities" v-model="draft.locationText" placeholder="多个城市用顿号隔开"/></div>
              <div class="field"><label for="tracker-deadline">截止日期</label><input id="tracker-deadline" v-model="draft.tracking.deadlineOn" type="date"/></div>
              <div class="field"><label for="tracker-deadline-note">截止说明</label><input id="tracker-deadline-note" v-model="draft.tracking.deadlineNote" maxlength="2000" placeholder="如招满即止"/></div>
              <div class="field"><label for="tracker-apply-url">投递链接</label><input id="tracker-apply-url" v-model="draft.tracking.applyUrl" type="url" maxlength="2048" placeholder="https://"/></div>
              <div class="field"><label for="tracker-announcement">公告链接</label><input id="tracker-announcement" v-model="draft.tracking.announcementUrl" type="url" maxlength="2048" placeholder="https://"/></div>
            </div>
            <details class="editor-disclosure">
              <summary>招聘条件与开放日期</summary>
              <div class="form-grid">
                <div v-for="field in extraFields" :key="field.key" class="field"><label :for="'tracker-'+field.key">{{ field.label }}</label><input :id="'tracker-'+field.key" v-model="draft.tracking[field.key]" :maxlength="field.limit" :placeholder="field.hint"/></div>
                <div class="field"><label for="tracker-exam">笔试要求</label><select id="tracker-exam" v-model="draft.tracking.examPolicy"><option v-for="(label, value) in examPolicyLabels" :key="value" :value="value">{{ label }}</option></select></div>
                <div class="field"><label for="tracker-opens">开放日期</label><input id="tracker-opens" v-model="draft.tracking.opensOn" type="date"/></div>
              </div>
            </details>
            <div class="field"><label for="tracker-jd">岗位说明（JD）</label><textarea id="tracker-jd" v-model="draft.tracking.jdText" rows="3" maxlength="20000" placeholder="可以粘贴职责、任职要求或招聘亮点。"/></div>
            <ApplicationJobField :document-id="draft.tracking.jdDocumentId" :origin="current?.origin ?? null" :file="file" :added="added" :disabled="busy" @update:document-id="selectDocument" @file="selectFile"/>
          </section>
          <section v-else aria-label="投递与面试">
            <div class="form-grid">
              <div class="field"><label for="application-stage">最新进度</label><select id="application-stage" v-model="draft.tracking.progress"><option v-for="stage in applicationProgressOrder" :key="stage" :value="stage">{{ applicationProgressLabels[stage] }}</option></select></div>
              <div class="field"><label for="application-date">下次跟进时间</label><input id="application-date" v-model="draft.nextAt" type="datetime-local"/></div>
            </div>
            <p class="time-hint">按当前时区填写已知安排。每次笔试和面试的时间都会保留在日历里。</p>
            <div class="form-grid">
              <div v-for="key in milestoneKeys" :key="key" class="field"><label :for="'tracker-'+key">{{ milestoneLabels[key] }}时间</label><input :id="'tracker-'+key" v-model="draft.times[key]" type="datetime-local"/></div>
            </div>
          </section>
          <div class="field notes"><label for="application-notes">备注与下一步</label><textarea id="application-notes" v-model="draft.notes" rows="2" maxlength="5000" placeholder="如准备一份项目介绍，周三再跟进。"/></div>
        </fieldset>
      </div>
      <footer class="editor-footer">
        <p v-if="issue" class="error" role="alert">{{ issue }} <button v-if="conflict" type="button" class="text-button" :disabled="busy" @click="reloadRecord">载入最新记录</button></p>
        <div class="editor-actions">
          <button type="button" class="button secondary" :disabled="busy" @click="close">取消</button>
          <button type="submit" class="button" :disabled="busy || !draft.company.trim() || !draft.role.trim() || (!!current && !dirty)"><LoaderCircle v-if="busy" :size="16" class="spin"/>{{ busy ? (uploading ? '正在保存 JD…' : '正在保存…') : '保存记录' }}</button>
        </div>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
.application-editor { width: min(47rem, calc(100vw - 2rem)); max-width: none; max-height: none; padding: 0; border: 1px solid var(--line); border-radius: 16px; color: var(--ink); background: var(--canvas); box-shadow: 0 14px 55px #3024172b; }
.application-editor::backdrop { background: #28211964; }
.tracker-form { display: flex; flex-direction: column; max-height: min(90dvh, 60rem); }
.editor-heading, .editor-footer { padding: 1rem 1.5rem; flex-shrink: 0; }
.editor-heading, .editor-actions { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
.editor-heading { border-bottom: 1px solid var(--line); }
.editor-heading h2 { font: 400 var(--text-title-lg)/1.5 var(--serif); margin: 0; }
.editor-scroll { min-height: 0; overflow: auto; overscroll-behavior: contain; padding: 1.15rem 1.5rem 0; }
.fields { margin: 0; padding: 0; border: 0; min-width: 0; }
.field { min-width: 0; margin-bottom: .85rem; }
.field>label span { color: var(--muted); font-size: var(--text-caption); font-weight: 400; }
.field textarea { min-height: auto; }
.form-tabs { display: flex; gap: 1.3rem; border-bottom: 1px solid var(--line); margin: .1rem 0 1rem; }
.form-tabs button { min-height: 44px; padding: .55rem .15rem; border: 0; border-radius: 0; background: transparent; color: var(--muted); font-size: var(--text-control); border-bottom: 2px solid transparent; }
.form-tabs button[aria-pressed="true"] { color: var(--primary); border-color: var(--primary); font-weight: 600; }
.editor-disclosure { margin-bottom: 1rem; padding: .65rem .9rem; background: var(--soft); border-radius: 8px; }
.editor-disclosure summary { line-height: 1.7; font-size: var(--text-control); }
.editor-disclosure[open] summary { margin-bottom: .9rem; }
.time-hint { font-size: var(--text-secondary); color: var(--muted); margin: .1rem 0 .9rem; }
.notes { margin-top: .9rem; }
.editor-footer { border-top: 1px solid var(--line); }
.editor-footer .error { margin: 0 0 .65rem; }
.editor-actions { justify-content: flex-end; gap: .65rem; }
@media(max-width: 600px) {
  .application-editor { width: calc(100vw - 1rem); }
  .tracker-form { max-height: 94dvh; }
  .editor-scroll { padding: 1rem .9rem 0; }
  .editor-heading, .editor-footer { padding: .65rem .9rem; }
  .editor-disclosure summary { min-height: 44px; align-content: center; }
}
</style>
