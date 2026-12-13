<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { Eye, LoaderCircle } from '@lucide/vue'
import { api, errorMessage } from '../lib/api'
import type { Task } from '../../../shared/contracts'
import type { ConfirmedScope } from '../lib/useTask'

const props = defineProps<{
  kind: Task['kind']; documentIds: string[]; message: string; sessionId?: string
  disabled: boolean; connected: boolean; preferencesRevision?: number; providerRevision?: number
}>()
const emit = defineEmits<{ confirm: [scope: ConfirmedScope | null] }>()
interface Preview {
  digest: string; message: string; materialChars: number
  materials: { kind: 'job' | 'resume'; title: string; version: string; text: string }[]
  history: { role: 'user' | 'assistant'; text: string }[]
}
const sourceMode = ref<ConfirmedScope['sourceMode']>(props.kind === 'rewrite' ? 'full' : 'excerpts')
const maskContacts = ref(true), confirmed = ref(false), loading = ref(false), error = ref('')
const preview = ref<Preview | null>(null)
const requestBody = computed(() => JSON.stringify({
  kind: props.kind, documentIds: props.documentIds, message: props.message, sessionId: props.sessionId,
  sourceMode: sourceMode.value, maskContacts: maskContacts.value,
}))
let controller: AbortController | undefined

function reset() {
  controller?.abort()
  confirmed.value = false
  emit('confirm', null)
  preview.value = null
  error.value = ''
  loading.value = false
}
watch([requestBody, () => props.preferencesRevision, () => props.providerRevision], reset, { flush: 'sync' })
onUnmounted(() => controller?.abort())
function confirmScope() {
  emit('confirm', confirmed.value && preview.value ? {
    sourceMode: sourceMode.value, maskContacts: maskContacts.value, previewDigest: preview.value.digest,
  } : null)
}
async function readPreview() {
  reset()
  const request = new AbortController()
  controller = request
  loading.value = true
  try {
    const data = await api<Preview>('/api/ai/preview', { method: 'POST', body: requestBody.value, signal: request.signal })
    if (!request.signal.aborted) preview.value = data
  } catch (cause) { if (!request.signal.aborted) error.value = errorMessage(cause) }
  finally { if (!request.signal.aborted) loading.value = false }
}
</script>
<template>
  <section class="scope" aria-label="核对发送范围">
    <div class="choices">
      <label v-if="documentIds.length && kind !== 'rewrite'">资料范围
        <select v-model="sourceMode" :disabled="disabled">
          <option value="excerpts">相关片段（短文可能包含全文）</option>
          <option value="full">所选资料全文</option>
        </select>
      </label>
      <strong v-else-if="kind === 'rewrite'">发送简历和岗位全文</strong>
      <label><input v-model="maskContacts" type="checkbox" :disabled="disabled"/> 遮盖常见电话和邮箱</label>
    </div>
    <p>本次文字{{ sessionId ? '、已完成的历史问答' : '' }}{{ documentIds.length ? '、所选资料的标题、版本号和正文' : '' }}将随模型请求发送。每次任务最多请求 3 次，检索工具只返回预览中的匹配位置。</p>
    <p v-if="maskContacts">遮盖仅用于发送，原文和个人工作区记录保留。特殊写法可能漏掉，请核对预览{{ kind === 'rewrite' ? '，采纳建议时留意联系方式是否变成占位符' : '' }}。</p>
    <button type="button" class="button secondary small" :disabled="disabled || loading || !message || message.length > 12000 || (kind === 'rewrite' && documentIds.length !== 2)" @click="readPreview">
      <LoaderCircle v-if="loading" :size="15" class="spin"/><Eye v-else :size="15"/>
      {{ loading ? '正在读取' : preview ? '刷新发送预览' : '预览发送内容' }}（不调用模型）
    </button>
    <p v-if="message.length > 12000" class="error" role="alert">含练习或改写要求共 {{ message.length }} 字符，请缩减至 12,000 字符以内。</p>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <template v-if="preview">
      <details open>
        <summary>发送预览 · 资料正文 {{ preview.materialChars.toLocaleString() }} 字 · 历史 {{ preview.history.length / 2 }} 轮</summary>
        <div class="preview" tabindex="0" aria-label="本次发送的文字和资料">
          <strong>本次文字</strong>
          <pre>{{ preview.message }}</pre>
          <template v-for="item in preview.materials" :key="item.version">
            <strong>{{ item.kind === 'resume' ? '简历' : '岗位' }} · {{ item.title }}</strong>
            <small>版本 {{ item.version }}</small>
            <pre>{{ item.text }}</pre>
          </template>
          <template v-for="(item,index) in preview.history" :key="index">
            <strong>{{ item.role === 'user' ? '你' : '下一程' }} · 历史问答</strong>
            <pre>{{ item.text }}</pre>
          </template>
        </div>
      </details>
      <label class="consent"><input v-model="confirmed" type="checkbox" :disabled="disabled || !connected" @change="confirmScope"/>
        <span>已核对预览，同意用我的 Key 将以上内容发送给上方服务商，费用由我的模型账户承担。</span>
      </label>
    </template>
  </section>
</template>
<style scoped>
.scope{font-size:var(--text-secondary);color:var(--muted);line-height:1.65;margin:1rem 0;overflow-wrap:anywhere}
.choices,.choices label{display:flex;align-items:center;flex-wrap:wrap;gap:.5rem}
.choices{gap:.7rem 1rem;color:var(--ink)}
.choices select{padding:.4rem;border:1px solid var(--line);border-radius:6px;background:var(--surface);color:inherit;max-width:100%}
.choices input{accent-color:var(--primary)}
.scope p{margin:.5rem 0 .75rem}
.scope details{background:var(--soft);padding:.65rem .9rem;border-radius:8px;margin:.75rem 0}
.scope summary,.scope strong{color:var(--ink);font-weight:500}
.preview{max-height:20rem;overflow:auto;padding:.75rem;margin-top:.5rem;background:var(--surface);border-radius:6px}
.preview small{display:block}
.preview pre{white-space:pre-wrap;font:inherit;margin:.35rem 0 .85rem}
</style>
