<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { FileSearch, LoaderCircle, ExternalLink } from '@lucide/vue'
import { api, errorMessage } from '../lib/api'

interface Preview { pdf: string; pageCount: number; shortLastPage: boolean; widowPages: number[]; orphanHeadings: number[] }
const props = defineProps<{ title: string; content: string; templateId: string; disabled: boolean }>()
const loading = ref(false), stale = ref(false), showingPdf = ref(false), error = ref('')
const report = ref<Omit<Preview, 'pdf'>>(), url = ref('')
let request: AbortController | undefined

function reset() {
  request?.abort(); request = undefined
  if (url.value) URL.revokeObjectURL(url.value)
  loading.value = false; url.value = ''; report.value = undefined; showingPdf.value = false; error.value = ''
}
watch(() => [props.title, props.content, props.templateId], () => {
  if (url.value || loading.value) stale.value = true
  reset()
}, { flush: 'sync' })
onUnmounted(reset)

async function preview() {
  if (props.disabled || loading.value) return
  if (url.value) { showingPdf.value = !showingPdf.value; return }
  const controller = new AbortController(); request = controller; loading.value = true; error.value = ''
  try {
    const { pdf, ...result } = await api<Preview>('/api/resume/preview', {
      method: 'POST', signal: controller.signal,
      body: JSON.stringify({ title: props.title.trim(), content: props.content, templateId: props.templateId }),
    })
    if (controller.signal.aborted) return
    const decoded = atob(pdf)
    if (!decoded.startsWith('%PDF-') || !Number.isInteger(result.pageCount) || result.pageCount < 1) throw new Error('invalid_preview')
    const bytes = Uint8Array.from(decoded, char => char.charCodeAt(0))
    url.value = URL.createObjectURL(new Blob([bytes], { type: 'application/pdf' }))
    report.value = result; showingPdf.value = true; stale.value = false
  } catch (cause) { if (!controller.signal.aborted) error.value = errorMessage(cause) }
  finally { if (request === controller) { loading.value = false; request = undefined } }
}
</script>

<template>
  <div class="pdf-preview">
    <div class="tools">
      <button type="button" class="button secondary small" :disabled="disabled || loading" @click="preview">
        <LoaderCircle v-if="loading" class="spin" :size="15"/><FileSearch v-else :size="15"/>
        {{ loading ? '生成中…' : showingPdf ? '返回连续预览' : url ? '查看 PDF' : stale ? '重新生成 PDF 预览' : '预览实际 PDF' }}
      </button>
      <strong v-if="report" role="status">PDF 共 {{ report.pageCount }} 页</strong>
      <a v-if="url" :href="url" target="_blank" rel="noopener noreferrer">单独打开 <ExternalLink :size="14"/></a>
    </div>
    <p v-if="stale" role="status">内容或版式已变更，上次 PDF 预览已失效。</p>
    <p v-else-if="!report">点击后由本站按导出设置生成 PDF。不会保存草稿或调用 AI。</p>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <div v-if="report && (report.shortLastPage || report.widowPages.length || report.orphanHeadings.length)" class="warnings" role="status">
      <p v-if="report.shortLastPage">末页正文不足可用高度的 20%，可以精简空行或试试「青绿紧凑」。</p>
      <p v-if="report.widowPages.length">第 {{ report.widowPages.join('、') }} 页顶部可能有上一段的孤行，请检查断行。</p>
      <p v-if="report.orphanHeadings.length">第 {{ report.orphanHeadings.join('、') }} 页末尾有单独的标题，请核对后续正文。</p>
    </div>
    <object v-if="showingPdf && url" :data="url + '#view=FitH&navpanes=0'" type="application/pdf" aria-label="当前编辑内容的 PDF 分页预览">
      <p>浏览器无法内嵌显示 PDF，请使用上方的「单独打开」。</p>
    </object>
    <slot v-else/>
  </div>
</template>

<style scoped>
.pdf-preview { min-width: 0; font-size: var(--text-secondary); color: var(--muted); }
.tools, .tools a { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem .8rem; }
.tools a { gap: .3rem; color: var(--primary); min-height: 38px; }
.tools strong { color: var(--ink); font-weight: 550; }
p { margin: .45rem 0 .75rem; line-height: 1.65; }
.warnings { margin: .6rem 0; padding: .5rem .8rem; background: #f7eedc; color: #75511e; border-radius: .5rem; }
.warnings p { margin: .2rem 0; }
object { display: block; margin-top: .75rem; width: 100%; height: clamp(26rem, 70dvh, 64rem); border: 1px solid var(--line); border-radius: .5rem; }
</style>
