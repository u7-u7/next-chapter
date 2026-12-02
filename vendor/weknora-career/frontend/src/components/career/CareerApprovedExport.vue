<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, watch } from 'vue'
import type { CareerScopeGuard } from '../../views/career/scope'
import { downloadCareerApprovedDocx, downloadCareerApprovedPdf, getCareerApprovedVersion } from '../../api/careerProposal'
import { documentDownloads } from '../../views/career/documents'
import { createApprovedExport, initialApprovedExportState } from './exportDocx'
const props = defineProps<{ approvedId: string; scopeKey: string; scope: CareerScopeGuard;operation?:'rewrite' }>()
const emit = defineEmits<{ 'source-unavailable': [status: number] }>()
const state = reactive(initialApprovedExportState())
const pdfState = reactive(initialApprovedExportState())
const downloads = documentDownloads()
const pdfDownloads = documentDownloads()
function makeControl(format: 'docx' | 'pdf') {
 const { scope, operation } = props
 const download = format === 'pdf' ? downloadCareerApprovedPdf : downloadCareerApprovedDocx
 return createApprovedExport(format === 'pdf' ? pdfState : state, scope, {
  fetch: (id, signal) => download(scope, id, signal, operation),
  async verifyVersion(id, signal) {
   const result = await getCareerApprovedVersion(scope, id, signal, operation)
   if (!result.success || result.data?.id !== id || (result.data.operation ?? '') !== (operation ?? '')) throw new Error('unexpected approved version')
  },
 }, format === 'pdf' ? pdfDownloads : downloads, format, sourceUnavailable)
}
let control = makeControl('docx'), pdfControl = makeControl('pdf')
function clear() { control.clear(); pdfControl.clear() }
function sourceUnavailable(status: number) { clear(); emit('source-unavailable', status) }
let timer: ReturnType<typeof setInterval> | undefined
watch(() => [props.approvedId, props.scopeKey, props.scope,props.operation], () => { clear(); control = makeControl('docx'); pdfControl = makeControl('pdf') }, { flush: 'sync' })
onMounted(() => { timer = setInterval(() => { if (!props.scope.ensureCurrent()) clear() }, 500) })
onBeforeUnmount(() => { if (timer) clearInterval(timer); clear() })
</script>
<template>
 <div class="approved-export">
  <button type="button" :disabled="state.busy || pdfState.busy || !approvedId" @click="control.download(approvedId)">{{ state.busy ? '正在下载 DOCX…' : (operation === 'rewrite' ? '下载用户批准文字稿 DOCX' : '下载已确认内容编排稿 DOCX') }}</button>
  <button type="button" :disabled="state.busy || pdfState.busy || !approvedId" @click="pdfControl.download(approvedId)">{{ pdfState.busy ? '正在下载 PDF…' : '下载新排版 PDF' }}</button>
  <p v-if="!operation">仅导出此批准版本中人工确认完整块的内容与顺序，不新增或改写经历，不是完整简历，也不代表事实核验。PDF 为 A4 新排版，不还原原文件版式；不支持的字符或超出容量会明确报错，不会静默删字。</p>
  <p v-if="operation==='rewrite'">导出此明确批准版本冻结的文字，可能含你采用的模型建议，不代表事实、资格已核实，也不是完整简历。PDF 为 A4 新排版，不还原原文件版式；版本摘要与正文以本页批准快照为准。</p>
  <p>下载会在本机产生副本；切换账号或删除服务端资料不能删除已下载的文件，请注意本地文件安全。</p>
  <p v-if="state.message" role="status">{{ state.message }}</p><p v-if="state.error" role="alert">{{ state.error }}</p>
  <p v-if="pdfState.message" role="status">{{ pdfState.message }}</p><p v-if="pdfState.error" role="alert">{{ pdfState.error }}</p>
 </div>
</template>
