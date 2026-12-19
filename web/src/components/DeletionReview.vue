<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import type { DeletionImpact } from '../../../shared/workspace'
import { api, downloadFile, errorMessage } from '../lib/api'

const props = defineProps<{ id: string; title: string; kind: 'resume' | 'job' }>()
const emit = defineEmits<{ cancel: []; removed: [] }>()
const modal = ref<HTMLDialogElement>(), impact = ref<DeletionImpact>(), error = ref(''), busy = ref(false)
const url = '/api/documents/' + encodeURIComponent(props.id)
const query = '?kind=' + props.kind
const controller = new AbortController()
onBeforeUnmount(() => { controller.abort(); modal.value?.close() })
async function review() {
  busy.value = true; error.value = ''; impact.value = undefined
  try { impact.value = await api<DeletionImpact>(url + '/impact' + query, { signal: controller.signal }) }
  catch (cause) { error.value = errorMessage(cause) }
  finally { busy.value = false }
}
async function confirm() {
  if (busy.value || !impact.value) return
  busy.value = true; error.value = ''
  try {
    await api(url + query, { method: 'DELETE', body: JSON.stringify({ digest: impact.value.digest }) })
    emit('removed')
  } catch (cause) { error.value = errorMessage(cause); impact.value = undefined }
  finally { busy.value = false }
}
async function download() {
  busy.value = true
  try { await downloadFile(url + '/related-export' + query, 'resume-drafts.json') }
  catch (cause) { error.value = errorMessage(cause) }
  finally { busy.value = false }
}
onMounted(() => { modal.value?.showModal(); void review() })
</script>
<template>
  <dialog ref="modal" aria-labelledby="delete-title" @cancel.prevent="!busy && emit('cancel')">
    <h2 id="delete-title">确认清理「{{ title }}」？</h2>
    <template v-if="impact">
      <p v-if="impact.pending" class="notice">之前的删除未完成。请核对剩余记录，再继续清理。</p>
      <p>将永久清理原件、历史版本和检索索引，同时移除以下内容。</p>
      <ul>
        <li>{{ impact.approvals }} 份简历批准稿和 {{ impact.drafts }} 份排版草稿</li>
        <li>{{ impact.sessions }} 段会话和 {{ impact.tasks }} 条任务的输出</li>
      </ul>
      <button v-if="impact.drafts || impact.approvals" class="text-button" :disabled="busy" @click="download">先下载关联稿件（JSON）</button>
      <p>保留 {{ impact.records }} 条关联求职记录及表内正文、{{ impact.snapshots }} 份独立投递快照。需要彻底清除时，请到管理表另行删除。下载文件和已发给模型的内容无法收回。</p>
      <p v-if="!impact.pending" class="fine-print">只想从列表隐藏？取消后选择归档，可随时恢复。</p>
    </template>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <div class="form-actions">
      <button autofocus class="button secondary" :disabled="busy" @click="emit('cancel')">取消</button>
      <button v-if="impact" class="button danger" :disabled="busy" @click="confirm">{{ busy ? '处理中…' : '永久删除' }}</button>
      <button v-else class="button" :disabled="busy" @click="review">{{ busy ? '读取中…' : '重新核对' }}</button>
    </div>
  </dialog>
</template>
<style scoped>
dialog{width:min(32rem,94vw);border:1px solid var(--line);border-radius:16px;padding:clamp(16px,4vw,32px);color:var(--ink);background:var(--surface);overflow-wrap:anywhere}
dialog::backdrop{background:#24211e66}p,ul{margin:14px 0}.button.danger{background:var(--danger);color:white}
</style>
