<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { Download, FileUp, LoaderCircle, RefreshCw, Square, X } from '@lucide/vue'
import type { Application } from '../../../shared/contracts'
import { applicationTransferFields, ApplicationCsvError, decodeApplicationCsv, exportApplicationsCsv, guessApplicationCsvMapping, parseApplicationCsv, type ApplicationCsvMapping, type ApplicationCsvTable, type ApplicationTransferField } from '../../../shared/application-transfer'
import { applicationProgressLabels } from '../../../shared/application-tracker'
import { api, errorMessage } from '../lib/api'
import { auth } from '../lib/auth'
import { importableApplicationRows, importApplicationRows, prepareApplicationImport, type ApplicationImportRow, type ApplicationImportState } from '../lib/applicationTransfer'
import { localDayKey } from '../lib/applicationSchedule'

const props = defineProps<{ applications: Application[]; filtered: Application[] }>()
const emit = defineEmits<{ close: []; records: [records: Application[]]; saved: [record: Application]; activity: [busy: boolean] }>()
const owner = computed(() => auth.user ? `${auth.user.tenantId}:${auth.user.id}` : '')
const initialOwner = owner.value, accountReady = computed(() => !!owner.value && owner.value === initialOwner)
const name = ref(''), encoding = ref<'auto' | 'utf-8' | 'gb18030'>('auto'), detectedEncoding = ref(''), delimiter = ref('')
const table = ref<ApplicationCsvTable | null>(null), mapping = ref<ApplicationCsvMapping>({}), rows = ref<ApplicationImportRow[]>([])
const reading = ref(false), building = ref(false), importing = ref(false), refreshing = ref(false), started = ref(false), error = ref(''), feedback = ref('')
const scope = ref<'all' | 'filtered'>('filtered'), previewFilter = ref<'all' | 'problems'>('all'), page = ref(1)
const input = ref<HTMLInputElement | null>(null)
const busy = computed(() => reading.value || building.value || importing.value || refreshing.value)
const candidates = computed(() => importableApplicationRows(rows.value))
const problemRows = computed(() => rows.value.filter(row => ['invalid', 'failed', 'unknown'].includes(row.state)))
const previewRows = computed(() => previewFilter.value === 'problems' ? problemRows.value : rows.value)
const pages = computed(() => Math.max(1, Math.ceil(previewRows.value.length / 20)))
const visibleRows = computed(() => previewRows.value.slice((page.value - 1) * 20, page.value * 20))
const confirmed = computed(() => rows.value.filter(row => row.state === 'succeeded').length)
const skipped = computed(() => rows.value.filter(row => ['existing', 'duplicate'].includes(row.state)).length)
const exportRows = computed(() => scope.value === 'all' ? props.applications : props.filtered)
const stateNames: Record<ApplicationImportState, string> = { invalid: '需修正', duplicate: '重复行', existing: '已存在', pending: '待导入', running: '提交中', succeeded: '已确认', failed: '未完成', unknown: '待核对' }
const primaryFields = applicationTransferFields.filter(field => ['company', 'role', 'progress', 'recordId'].includes(field.key))
const otherFields = applicationTransferFields.filter(field => !['company', 'role', 'progress', 'recordId'].includes(field.key))
let bytes: ArrayBuffer | null = null, alive = true, epoch = 0, buildEpoch = 0
let buildController: AbortController | undefined, importController: AbortController | undefined, readController: AbortController | undefined

watch(busy, value => emit('activity', value), { immediate: true })
watch(previewFilter, () => { page.value = 1 })
watch(pages, value => { if (page.value > value) page.value = value })
watch(() => props.applications, () => { if (table.value && !started.value && !busy.value) void rebuild() })
watch(owner, () => reset())
function message(cause: unknown) { return cause instanceof ApplicationCsvError ? cause.message : errorMessage(cause) }
function current(context: number, account: string) { return alive && context === epoch && account === owner.value }
function reset() {
  epoch++; buildEpoch++; buildController?.abort(); importController?.abort(); readController?.abort(); bytes = null
  name.value = ''; detectedEncoding.value = ''; table.value = null; mapping.value = {}; rows.value = []
  reading.value = false; building.value = false; importing.value = false; refreshing.value = false; started.value = false; error.value = ''; feedback.value = ''; page.value = 1
}
async function chooseFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (input.value) input.value.value = ''
  if (!file || busy.value || !accountReady.value) return
  reset(); const context = epoch, account = owner.value
  if (!/\.csv$/i.test(file.name)) { error.value = '请选择本机 .csv 文件；表格文件请先另存为 CSV。'; return }
  if (file.size > 5 * 1024 * 1024) { error.value = 'CSV 最大支持 5 MiB，请拆分文件。'; return }
  reading.value = true; name.value = file.name
  try { const data = await file.arrayBuffer(); if (current(context, account)) { bytes = data; await parseFile() } }
  catch (cause) { if (current(context, account)) error.value = message(cause) }
  finally { if (current(context, account)) reading.value = false }
}
async function parseFile() {
  if (!bytes || started.value) return
  buildEpoch++; buildController?.abort(); table.value = null; rows.value = []; error.value = ''; feedback.value = ''
  try {
    const decoded = decodeApplicationCsv(bytes, encoding.value); detectedEncoding.value = decoded.encoding
    table.value = parseApplicationCsv(decoded.text, delimiter.value || undefined)
    mapping.value = guessApplicationCsvMapping(table.value.headers)
    if (!table.value.records.length) { error.value = '文件只有表头，没有记录；填写后再导入。'; return }
    await rebuild()
  } catch (cause) { error.value = message(cause) }
}
function mapField(field: ApplicationTransferField, event: Event) {
  if (started.value || busy.value) return
  const value = (event.target as HTMLSelectElement).value
  if (value === '') delete mapping.value[field]
  else mapping.value[field] = Number(value)
  void rebuild()
}
async function rebuild() {
  if (!table.value || started.value) return
  const context = epoch, generation = ++buildEpoch, account = owner.value, controller = new AbortController()
  buildController?.abort(); buildController = controller; building.value = true; rows.value = []; error.value = ''
  try {
    const result = await prepareApplicationImport(table.value, { ...mapping.value }, account, props.applications, controller.signal)
    if (current(context, account) && generation === buildEpoch && !controller.signal.aborted) { rows.value = result; page.value = 1 }
  } catch (cause) { if (current(context, account) && generation === buildEpoch && !controller.signal.aborted) error.value = message(cause) }
  finally { if (current(context, account) && generation === buildEpoch) building.value = false }
}
async function runImport() {
  if (busy.value || !candidates.value.length || !accountReady.value) return
  const context = epoch, account = owner.value, controller = new AbortController(); importController = controller
  started.value = true; importing.value = true; error.value = ''; feedback.value = '先读取当前账号记录，核对重复编号…'
  try {
    const result = await importApplicationRows(rows.value, {
      owner: account, ownerNow: () => current(context, account) ? owner.value : '', signal: controller.signal,
      gateway: {
        list: async signal => (await api<{ applications: Application[] }>('/api/applications?summary=1', { signal })).applications,
        save: (payload, clientId, signal) => api<Application>('/api/applications', { method: 'POST', body: JSON.stringify({ ...payload, clientId }), signal }),
      },
      onRecords: records => { if (current(context, account)) emit('records', records) },
      onSaved: record => { if (current(context, account)) emit('saved', record) },
    })
    if (current(context, account)) feedback.value = result.message
  } catch (cause) { if (current(context, account)) error.value = message(cause) }
  finally { if (current(context, account)) importing.value = false }
}
function stopImport() { importController?.abort(); feedback.value = '正在停止后续行；已经送达的请求仍需核对，不会撤销已保存记录。' }
async function refreshRecords() {
  if (busy.value || !accountReady.value) return
  const context = epoch, account = owner.value, controller = new AbortController(); readController = controller; refreshing.value = true; error.value = ''
  try {
    const result = await api<{ applications: Application[] }>('/api/applications?summary=1', { signal: controller.signal })
    if (current(context, account) && !controller.signal.aborted) { emit('records', result.applications); await nextTick() }
  } catch (cause) { if (current(context, account) && !controller.signal.aborted) error.value = message(cause) }
  finally { if (current(context, account)) { refreshing.value = false; if (table.value && !started.value) void rebuild() } }
}
function download(csv: string, filename: string) {
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' })), anchor = document.createElement('a')
  anchor.href = url; anchor.download = filename; anchor.click(); window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function exportCsv() {
  if (busy.value || !accountReady.value || !exportRows.value.length) return
  const context = epoch, account = owner.value, controller = new AbortController(), selected = exportRows.value
  readController?.abort(); readController = controller; refreshing.value = true; error.value = ''
  try {
    const result = await api<{ applications: Application[] }>('/api/applications', { signal: controller.signal })
    if (!current(context, account) || controller.signal.aborted) return
    const full = new Map(result.applications.map(item => [item.id, item]))
    if (full.size !== props.applications.length || props.applications.some(item => full.get(item.id)?.revision !== item.revision)) {
      emit('records', result.applications)
      error.value = '记录有变化，已刷新列表。请核对筛选范围后再导出。'
      return
    }
    download(exportApplicationsCsv(selected.map(item => full.get(item.id)!)), `下一程-求职记录-${scope.value === 'all' ? '全部' : '当前筛选'}-${localDayKey(new Date())}.csv`)
  } catch (cause) { if (current(context, account)) error.value = message(cause) }
  finally { if (current(context, account)) refreshing.value = false }
}
function downloadTemplate() { download('\uFEFF' + applicationTransferFields.map(field => `"${field.label}"`).join(',') + '\r\n', '下一程-求职记录-空白表头.csv') }
function rowValue(row: ApplicationImportRow, field: ApplicationTransferField): string {
  const payload = row.payload
  if (field === 'recordId') return row.recordId || '自动生成稳定编号'
  if (!payload) return '—'
  if (field === 'company' || field === 'role' || field === 'notes') return payload[field]
  if (field === 'nextAt') return payload.nextAt || '—'
  if (field === 'progress') return applicationProgressLabels[payload.tracking.progress]
  const value = payload.tracking[field]
  return Array.isArray(value) ? value.join('、') : value || '—'
}
function previewName(row: ApplicationImportRow, field: 'company' | 'role') {
  if (row.payload) return row.payload[field]
  const column = mapping.value[field], record = table.value?.records.find(item => item.line === row.line)
  return column === undefined ? '' : (record?.cells[column] ?? '').trim().slice(0, 120)
}
function beforeUnload(event: BeforeUnloadEvent) { if (importing.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(to => to.name === 'auth' || !importing.value || window.confirm('正在导入。离开不会撤销已送达的请求，之后可重新选择同一 CSV 核对。继续离开？'))
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => { alive = false; reset(); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<template>
  <section class="application-transfer card" aria-label="求职记录 CSV 导入与导出">
    <header class="transfer-header"><div><h2>带进已有表格，也把记录带走。</h2><p>只处理你选择的本机 CSV。导入前先预览，确认后才写入当前账号。</p></div><button type="button" class="icon-button" aria-label="关闭导入导出" :disabled="busy" @click="emit('close')"><X :size="20"/></button></header>
    <p v-if="!accountReady" class="error" role="alert">登录账号已变化，请关闭后重新打开导入导出。</p>
    <section class="transfer-export" aria-label="导出求职记录"><div><h3>导出表格</h3><p>UTF-8 CSV，含岗位正文、备注与复盘，覆盖筛选后的所有分页。快照及附件请从单条投递详情另行导出。</p></div><div class="transfer-export-actions"><select v-model="scope" aria-label="导出范围" :disabled="busy || !accountReady"><option value="filtered">当前筛选 · {{ filtered.length }} 条</option><option value="all">全部记录 · {{ applications.length }} 条</option></select><button type="button" class="button secondary" :disabled="busy || !accountReady || !exportRows.length" @click="exportCsv"><Download :size="16"/>导出 CSV</button><button type="button" class="text-button" :disabled="busy || !accountReady" @click="refreshRecords"><RefreshCw :size="15"/>读取最新记录</button></div></section>
    <section class="transfer-import"><h3>导入本机 CSV</h3><p class="transfer-explanation">导入只新增或恢复表格记录，不批量覆盖已有进度，也不恢复附件、私人岗位原件 ID 或来源回执。未映射列不会写入。</p><div class="transfer-file-controls"><label class="button secondary transfer-file"><FileUp :size="16"/>{{ name ? '选择其他 CSV' : '选择本机 CSV' }}<input ref="input" type="file" accept=".csv,text/csv" :disabled="busy || !accountReady" @change="chooseFile"/></label><button type="button" class="text-button" :disabled="busy || !accountReady" @click="downloadTemplate">下载空白 CSV 表头</button><span v-if="name" class="transfer-filename">{{ name }}</span></div><div v-if="name" class="transfer-options"><label>编码<select v-model="encoding" :disabled="busy || started" @change="parseFile"><option value="auto">自动识别</option><option value="utf-8">UTF-8</option><option value="gb18030">GB18030 / GBK</option></select></label><label>分隔符<select v-model="delimiter" :disabled="busy || started" @change="parseFile"><option value="">自动识别</option><option value=",">逗号</option><option value=";">分号</option><option :value="'\t'">制表符</option></select></label><span v-if="detectedEncoding">按 {{ detectedEncoding.toUpperCase() }} 读取，请核对中文。</span></div>
      <p v-if="reading || building" class="loading-state" role="status"><LoaderCircle class="spin" :size="17"/>正在读取并核对预览…</p><p v-if="error" class="error" role="alert">{{ error }}</p>
      <template v-if="table"><div class="transfer-mapping" aria-label="CSV 列映射"><p>将 CSV 列对应到管理表字段。公司、岗位必填；进度空白时默认为待投递。</p><div class="transfer-mapping-grid"><label v-for="field in primaryFields" :key="field.key"><span>{{ field.label }}{{ ['company', 'role'].includes(field.key) ? ' *' : '' }}</span><select :value="mapping[field.key] ?? ''" :aria-label="`映射${field.label}`" :disabled="busy || started" @change="mapField(field.key, $event)"><option value="">不导入这一列</option><option v-for="(header, index) in table.headers" :key="index" :value="index">{{ header || '空表头' }} · 第 {{ index + 1 }} 列</option></select></label></div><details><summary>其他字段映射（{{ otherFields.length }} 项，可选）</summary><div class="transfer-mapping-grid"><label v-for="field in otherFields" :key="field.key"><span>{{ field.label }}</span><select :value="mapping[field.key] ?? ''" :aria-label="`映射${field.label}`" :disabled="busy || started" @change="mapField(field.key, $event)"><option value="">不导入这一列</option><option v-for="(header, index) in table.headers" :key="index" :value="index">{{ header || '空表头' }} · 第 {{ index + 1 }} 列</option></select></label></div></details></div><p class="transfer-explanation">日期请带年份。开放 / 截止保持日期型；节点时间支持 ISO 或本地日期时间，只填日期时按本地 00:00 记录。城市可用顿号、分号或 JSON 数组。一次最多 1000 条、5 MiB。</p>
        <div v-if="rows.length" class="transfer-preview"><header><h3>导入预览 · {{ rows.length }} 行</h3><label>显示<select v-model="previewFilter" :disabled="importing"><option value="all">全部行</option><option value="problems">只看问题行 · {{ problemRows.length }}</option></select></label></header><p class="transfer-summary">可处理 {{ candidates.length }} 条 · 已确认 {{ confirmed }} 条 · 跳过 {{ skipped }} 条 · 需核对 {{ problemRows.length }} 条</p><ol class="transfer-rows"><li v-for="row in visibleRows" :key="row.line" :class="['transfer-row', row.state]" :data-csv-line="row.line"><div class="transfer-row-heading"><span>第 {{ rows.indexOf(row) + 1 }} 条 · 文件第 {{ row.line }} 行</span><strong>{{ previewName(row, 'company') || '公司待填写' }} · {{ previewName(row, 'role') || '岗位待填写' }}</strong><span class="transfer-row-state">{{ stateNames[row.state] }}</span></div><p v-if="row.message">{{ row.message }}</p><ul v-if="row.errors.length" class="transfer-row-errors"><li v-for="item in row.errors" :key="item">{{ item }}</li></ul><p v-for="warning in row.warnings" :key="warning" class="transfer-warning">{{ warning }}</p><details v-if="row.payload"><summary>查看规范化字段与稳定编号</summary><dl><div v-for="field in applicationTransferFields" :key="field.key"><dt>{{ field.label }}</dt><dd><pre>{{ rowValue(row, field.key) }}</pre></dd></div><div><dt>本次记录编号</dt><dd><code>{{ row.clientId }}</code></dd></div></dl></details></li></ol><p v-if="!visibleRows.length" class="notice">没有符合当前显示条件的行。</p><nav v-if="previewRows.length" class="transfer-pagination" aria-label="导入预览分页"><button type="button" class="button secondary small" :disabled="importing || page <= 1" @click="page--">上一页</button><span>{{ page }} / {{ pages }} 页</span><button type="button" class="button secondary small" :disabled="importing || page >= pages" @click="page++">下一页</button></nav><div class="transfer-confirm"><p>确认后按行写入当前账号。错误行、重复行和已有编号会跳过；成功记录不会因后续失败撤销。相同文件重试复用编号；下一程备份的记录编号用于恢复原记录，普通外部行内容改变后会视为新记录。</p><div><button type="button" class="button" :disabled="busy || !accountReady || !candidates.length" @click="runImport"><LoaderCircle v-if="importing" class="spin" :size="16"/>{{ started ? `重试未完成 ${candidates.length} 条（先核对）` : `确认导入 ${candidates.length} 条有效新记录` }}</button><button v-if="importing" type="button" class="button secondary" @click="stopImport"><Square :size="15"/>停止后续行</button></div><p v-if="started" class="transfer-explanation">本批已开始，列映射已锁定。换文件会结束当前预览，已经保存的记录不受影响。</p></div></div>
      </template><p v-if="feedback" class="notice" role="status">{{ feedback }}</p>
    </section>
  </section>
</template>

<style scoped>
.application-transfer{margin:1rem 0 1.25rem;padding:1.25rem;min-width:0}.transfer-header{display:flex;justify-content:space-between;gap:1rem;align-items:flex-start;margin-bottom:1.25rem}.transfer-header h2{font-family:var(--serif);font-size:var(--text-title-sm);font-weight:400;line-height:1.6;margin-bottom:.375rem}.transfer-header p,.transfer-export p,.transfer-explanation{font-size:var(--text-secondary);line-height:1.85;color:var(--muted);margin:0}.transfer-export{padding:1rem;background:var(--soft);border:1px solid var(--line);border-radius:9px;margin-bottom:1.5rem}.transfer-export h3,.transfer-import>h3,.transfer-preview h3{font-size:var(--text-body);font-weight:500;line-height:1.7;margin:0 0 .375rem}.transfer-export-actions,.transfer-file-controls{display:flex;align-items:center;gap:.75rem;flex-wrap:wrap;margin-top:.875rem}.application-transfer select{max-width:100%;min-width:0;min-height:2.75rem;border:1px solid var(--line);border-radius:7px;background:var(--canvas);padding:.5rem .75rem;font-size:var(--text-body)}.transfer-export-actions .text-button{display:flex;align-items:center;gap:.375rem}.transfer-file{position:relative;cursor:pointer;overflow:hidden}.transfer-file input{position:absolute;inset:0;opacity:0;width:100%;height:100%;cursor:pointer}.transfer-file:focus-within{outline:2px solid var(--accent);outline-offset:3px}.transfer-filename{font-size:var(--text-body);overflow-wrap:anywhere;max-width:100%}.transfer-options{display:flex;align-items:end;gap:1rem;flex-wrap:wrap;margin:1rem 0}.transfer-options>label{display:flex;gap:.375rem;flex-direction:column;font-size:var(--text-secondary);min-width:0}.transfer-options>span{font-size:var(--text-secondary);color:var(--muted);padding-bottom:.5rem}.transfer-mapping{border-top:1px solid var(--line);padding-top:1rem;margin-top:1rem}.transfer-mapping>p{font-size:var(--text-secondary);line-height:1.8;color:var(--muted)}.transfer-mapping-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:.875rem 1rem;margin:.75rem 0 1rem}.transfer-mapping-grid>label{min-width:0;display:flex;flex-direction:column;gap:.375rem;font-size:var(--text-secondary)}.transfer-mapping-grid select{width:100%}.transfer-mapping summary,.transfer-row summary{font-size:var(--text-control);color:var(--primary);padding:.625rem 0;min-height:2.75rem}.transfer-preview{margin-top:1.25rem;padding-top:1.25rem;border-top:1px solid var(--line)}.transfer-preview>header{display:flex;align-items:center;justify-content:space-between;gap:1rem}.transfer-preview>header>label{display:flex;align-items:center;gap:.5rem;font-size:var(--text-secondary)}.transfer-summary{color:var(--muted);font-size:var(--text-secondary);line-height:1.9;margin:.75rem 0 1rem}.transfer-rows{list-style:none;padding:0;margin:0;display:grid;gap:.75rem}.transfer-row{padding:1rem;border:1px solid var(--line);border-radius:8px;background:var(--canvas);min-width:0}.transfer-row-heading{display:flex;align-items:baseline;gap:.75rem;flex-wrap:wrap}.transfer-row-heading>span:first-child{font-size:var(--text-secondary);color:var(--muted)}.transfer-row-heading>strong{font-size:var(--text-body);font-weight:500;line-height:1.8;overflow-wrap:anywhere}.transfer-row-state{margin-left:auto;font-size:var(--text-secondary);color:var(--primary)}.transfer-row.invalid,.transfer-row.failed,.transfer-row.unknown{border-color:#d9aaa0}.transfer-row.succeeded{border-color:#a8c3af}.transfer-row>p{font-size:var(--text-secondary);line-height:1.9;margin:.5rem 0 0;color:var(--muted)}.transfer-row-errors{font-size:var(--text-secondary);color:var(--danger);line-height:1.9;padding-left:1.25rem;margin:.5rem 0}.transfer-warning{color:#8b633a!important}.transfer-row dl{display:grid;gap:.625rem;margin:.5rem 0 0}.transfer-row dl>div{display:grid;grid-template-columns:8rem minmax(0,1fr);gap:1rem;font-size:var(--text-secondary);border-top:1px solid var(--line);padding-top:.625rem}.transfer-row dt{color:var(--muted)}.transfer-row dd{margin:0;min-width:0}.transfer-row pre,.transfer-row code{font:inherit;line-height:1.9;white-space:pre-wrap;overflow-wrap:anywhere;margin:0;max-height:16rem;overflow:auto}.transfer-pagination{display:flex;align-items:center;justify-content:center;gap:1rem;font-size:var(--text-secondary);margin:1rem 0}.transfer-confirm{margin-top:1rem;padding-top:1rem;border-top:1px solid var(--line)}.transfer-confirm>p{font-size:var(--text-secondary);line-height:1.9;color:var(--muted)}.transfer-confirm>div{display:flex;gap:.75rem;align-items:center;flex-wrap:wrap}.transfer-confirm>.transfer-explanation{margin-top:.75rem}.application-transfer>.notice{font-size:var(--text-body)}@media(max-width:700px){.application-transfer{padding:1rem}.transfer-header h2{font-size:var(--text-title-sm)}.transfer-export{padding:.875rem}.transfer-export-actions{display:grid;grid-template-columns:1fr}.transfer-export-actions>select,.transfer-export-actions>.button{width:100%}.transfer-file-controls{gap:.625rem}.transfer-options{display:grid;grid-template-columns:1fr 1fr;gap:.75rem}.transfer-options>span{grid-column:1/-1;padding-bottom:0}.transfer-mapping-grid{grid-template-columns:1fr}.transfer-preview>header{align-items:flex-start;flex-direction:column;gap:.5rem}.transfer-preview>header>label,.transfer-preview>header select{width:100%}.transfer-row{padding:.875rem}.transfer-row-heading>strong{width:100%;order:2}.transfer-row-state{margin-left:auto}.transfer-row dl>div{grid-template-columns:1fr;gap:.25rem}.transfer-confirm>div>.button{width:100%}.transfer-filename{font-size:var(--text-secondary)}}
</style>
