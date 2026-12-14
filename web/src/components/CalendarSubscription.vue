<script setup lang="ts">
import { ref } from 'vue'
import { api, errorMessage } from '../lib/api'

const active = ref<boolean | null>(null), busy = ref(false), url = ref(''), message = ref('')
const endpoint = '/api/calendar/subscription'
const insecure = !window.isSecureContext

async function update(method: 'GET' | 'POST' | 'DELETE') {
  if (busy.value) return
  if (active.value && method === 'POST' && !window.confirm('重置后旧链接立即失效，需要重新订阅。确定继续？')) return
  busy.value = true
  url.value = ''; message.value = ''
  try {
    if (method === 'GET') active.value = (await api<{ active: boolean }>(endpoint)).active
    else if (method === 'POST') {
      const result = await api<{ path: string }>(endpoint, { method })
      url.value = new URL(result.path, window.location.origin).href
      active.value = true
    } else {
      await api(endpoint, { method })
      active.value = false
      message.value = '已撤销。日历中已保存的副本需自行移除。'
    }
  } catch (error) {
    active.value = null
    message.value = errorMessage(error)
  } finally { busy.value = false }
}

async function copy() {
  try { await navigator.clipboard.writeText(url.value); message.value = '已复制，请在日历中选择「添加订阅日历」并粘贴。' }
  catch { message.value = '请选中链接手动复制。' }
}
function toggle(event: Event) {
  if ((event.target as HTMLDetailsElement).open) void update('GET')
  else { url.value = ''; message.value = '' }
}
</script>

<template>
  <details class="subscription" @toggle="toggle">
    <summary>订阅到系统日历</summary>
    <p>订阅包含所有月份的公司、岗位、阶段和时间，不受当前筛选限制。改期后，日历下次刷新时更新。刷新间隔由日历客户端决定。</p>
    <p>拿到链接的人和日历服务均可查看这些日程。请妥善保管，链接仅在生成后显示一次。日历服务须能访问本站，本机地址通常仅限本机使用。</p>
    <p v-if="insecure">请通过 HTTPS 或本机地址生成链接。</p>
    <div v-if="url" class="actions">
      <input aria-label="私人日历订阅链接" readonly :value="url" @focus="($event.target as HTMLInputElement).select()">
      <button type="button" class="button secondary small" @click="copy">复制链接</button>
    </div>
    <div class="actions">
      <button v-if="active === null" type="button" class="text-button" :disabled="busy" @click="update('GET')">{{ busy ? '正在读取…' : '重新读取' }}</button>
      <button v-else-if="!insecure && !url" type="button" class="button secondary small" :disabled="busy" @click="update('POST')">{{ active ? '重置订阅链接' : '生成私人订阅链接' }}</button>
      <button v-if="active" type="button" class="text-button" :disabled="busy" @click="update('DELETE')">撤销订阅链接</button>
      <span role="status">{{ message }}</span>
    </div>
  </details>
</template>

<style scoped>
.subscription{padding:12px 16px;border:1px solid var(--line);background:var(--surface);font-size:var(--text-secondary,.875rem)}
summary{cursor:pointer;color:var(--ink)}
p{color:var(--muted);line-height:1.65}
.actions{display:flex;align-items:center;gap:12px;flex-wrap:wrap;margin-top:10px}
input{min-width:0;flex:1 1 13rem}
</style>
