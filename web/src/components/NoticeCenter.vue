<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Bell, CheckCheck, RefreshCw, Settings2, X } from '@lucide/vue'
import type { Notice, NoticeFeed, NoticeKind, NoticeSettings } from '../../../shared/notifications'
import { api, ApiError, errorMessage } from '../lib/api'
import { currentDevice, enablePush, removeDevice, supportsPush } from '../lib/notifications'

const props = defineProps<{ loggingOut: boolean }>()
const route = useRoute(), router = useRouter()
const path = '/api/notifications'
const labels: Record<NoticeKind, string> = { jobs: '岗位更新', interview: '笔试与面试', followup: '投递跟进', deadline: '投递截止' }
const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const panel = ref<HTMLDialogElement>()
const feed = ref<NoticeFeed>(), draft = ref<NoticeSettings>()
const unread = computed(() => feed.value?.items.filter(item => !item.read) ?? [])
const zones = computed(() => [...new Set(['Asia/Shanghai', localZone, draft.value?.timeZone ?? localZone])])
const busy = ref(false), loading = ref(false), error = ref(''), feedback = ref(''), device = ref('')
const enabled = computed(() => feed.value?.devices.some(entry => entry.id === device.value))
const lifetime = new AbortController()
let reading: AbortController | undefined, timer: number

async function refresh() {
  if (props.loggingOut || busy.value || lifetime.signal.aborted) return
  reading?.abort()
  const request = reading = new AbortController()
  loading.value = true
  try {
    const result = await api<NoticeFeed>(path, { signal: request.signal })
    if (!request.signal.aborted) { feed.value = result; error.value = '' }
  } catch (cause) {
    if (!request.signal.aborted) error.value = errorMessage(cause)
  } finally { if (reading === request) loading.value = false }
}

function open() {
  if (!panel.value || props.loggingOut || panel.value.open) return
  feedback.value = ''; draft.value = undefined
  panel.value.showModal()
  void refresh()
}
function closed() {
  if (route.query.notices === '1') void router.replace({ query: { ...route.query, notices: undefined }, hash: route.hash })
}
function settings() {
  feedback.value = ''; error.value = ''
  draft.value = draft.value || !feed.value ? undefined : { ...feed.value.settings }
  if (draft.value) void currentDevice().then(id => { device.value = id }).catch(() => { device.value = '' })
}

async function update(work: () => Promise<string>) {
  if (busy.value || !feed.value) return false
  reading?.abort(); loading.value = false
  busy.value = true; feedback.value = ''; error.value = ''
  try { feedback.value = await work() }
  catch (cause) {
    error.value = cause instanceof ApiError ? errorMessage(cause) : '未能更新，请检查浏览器权限和网络后重试。'
    return false
  } finally { busy.value = false }
  if (!lifetime.signal.aborted) await refresh()
  return !lifetime.signal.aborted
}
async function mark(items: Notice[]) {
  return update(async () => {
    const ids = items.map(item => item.id)
    await api(path + '/read', { method: 'POST', body: JSON.stringify({ ids }), signal: lifetime.signal })
    items.forEach(item => { item.read = true })
    return ''
  })
}
async function visit(item: Notice) {
  if (!item.read && !await mark([item])) return
  if (!panel.value?.open || !/^\/(?:applications|opportunities)(?:[/?]|$)/.test(item.href)) return
  await router.push(item.href)
  panel.value?.close()
}
function save() {
  void update(async () => {
    await api(path + '/settings', { method: 'PUT', body: JSON.stringify(draft.value), signal: lifetime.signal })
    return '提醒设置已保存。'
  })
}
function subscribe() {
  void update(async () => {
    device.value = await enablePush(feed.value!.pushKey, lifetime.signal)
    if (!device.value) return '未获得通知权限。请在浏览器的网站设置中允许通知。'
    return '已开启本机推送。'
  })
}
function revoke(id: string) {
  void update(async () => {
    await removeDevice(id, lifetime.signal)
    if (device.value === id) device.value = ''
    return '已停止向该设备推送。'
  })
}

function visible() { if (!document.hidden && !loading.value) void refresh() }
watch(() => route.query.notices, value => { if (value === '1') open() })
onMounted(() => {
  if (route.query.notices === '1') open()
  else visible()
  timer = window.setInterval(visible, 60000)
  document.addEventListener('visibilitychange', visible)
})
onUnmounted(() => {
  clearInterval(timer)
  document.removeEventListener('visibilitychange', visible)
  reading?.abort(); lifetime.abort()
})
</script>

<template>
  <button class="icon-button bell" type="button" :aria-label="'求职提醒，' + unread.length + ' 条未读'" :disabled="loggingOut" aria-haspopup="dialog" @click="open">
    <Bell :size="19"/><span v-if="unread.length">{{ unread.length > 99 ? '99+' : unread.length }}</span>
  </button>
  <dialog ref="panel" aria-labelledby="notices-title" @close="closed">
    <header>
      <h2 id="notices-title">{{ draft ? '提醒设置' : '求职提醒' }}</h2>
      <button v-if="feed" class="text-button" :disabled="busy" @click="settings"><Settings2 :size="16"/>{{ draft ? '返回列表' : '设置' }}</button>
      <button class="icon-button" aria-label="关闭提醒" autofocus @click="panel?.close()"><X :size="18"/></button>
    </header>
    <div class="body">
      <p v-if="error" role="alert" class="error">{{ error }}</p>
      <p v-if="feedback" role="status" class="notice">{{ feedback }}</p>
      <template v-if="draft && feed">
        <form @submit.prevent="save">
          <fieldset :disabled="busy">
            <legend>提醒类型</legend>
            <label v-for="(label, kind) in labels" :key="kind" class="choice"><input v-model="draft[kind]" type="checkbox">{{ label }}</label>
            <p class="fine-print">岗位更新来自收藏和已订阅的搜索。跟进提醒包括已到跟进时间的记录，以及等待反馈满 3 天且未另约时间的记录。投递截止提醒覆盖今天和明天。</p>
            <label class="field">笔试与面试提前量
              <select v-model.number="draft.leadMinutes" :disabled="!draft.interview">
                <option v-for="minutes in [15,30,60,120,1440]" :key="minutes" :value="minutes">{{ minutes === 1440 ? '1 天' : minutes < 60 ? minutes + ' 分钟' : minutes / 60 + ' 小时' }}</option>
              </select>
            </label>
            <label class="field">提醒时区
              <select v-model="draft.timeZone">
                <option v-for="zone in zones" :key="zone" :value="zone">{{ zone }}{{ zone === localZone ? '（本机）' : '' }}</option>
              </select>
            </label>
            <button class="button small">保存提醒设置</button>
          </fieldset>
        </form>
        <section aria-label="设备推送">
          <h3>设备推送</h3>
          <p class="fine-print">仅在私人设备开启。页面关闭后仍可收到通用提醒，需要服务器保持在线。消息可能经过浏览器厂商的推送服务，锁屏不显示公司、职位或面试时间。退出登录会尝试关闭本机推送。</p>
          <p v-if="!supportsPush || !feed.pushKey" class="notice">当前环境不支持推送。请使用 HTTPS 或本机地址，仍可查看站内提醒。</p>
          <button v-else-if="!enabled" class="button secondary small" :disabled="busy" @click="subscribe">开启本机推送</button>
          <div v-for="entry in feed.devices" :key="entry.id" class="device">
            <span>{{ entry.id === device ? '本机' : '其他设备' }} · {{ new Date(entry.addedAt).toLocaleString('zh-CN') }}
              <small v-if="entry.lastError">上次推送失败，请检查权限和网络。</small>
            </span>
            <button class="text-button danger" :disabled="busy" @click="revoke(entry.id)">关闭推送</button>
          </div>
        </section>
      </template>
      <template v-else>
        <div class="tools">
          <button class="text-button" :disabled="busy || loading" @click="refresh"><RefreshCw :size="15" :class="{ spin: loading }"/>{{ loading ? '正在更新' : '刷新' }}</button>
          <button v-if="unread.length" class="text-button" :disabled="busy" @click="mark(unread)"><CheckCheck :size="16"/>全部标为已读</button>
        </div>
        <div v-if="feed && !feed.items.length && !error" class="empty-state">
          <Bell :size="25"/><h3>暂无提醒</h3>
          <p>在岗位大全保存搜索，或在求职管理表安排面试和跟进时间。</p>
        </div>
        <article v-for="item in feed?.items" :key="item.id" :class="{ unread: !item.read }">
          <button class="item" :disabled="busy" @click="visit(item)">
            <small>{{ labels[item.kind] }} · {{ item.read ? '已读' : '未读' }}</small>
            <strong>{{ item.title }}</strong>
            <span>{{ item.detail }}</span>
          </button>
          <button v-if="!item.read" class="text-button" :disabled="busy" @click="mark([item])">标为已读</button>
        </article>
      </template>
    </div>
  </dialog>
</template>

<style scoped>
.bell{position:relative;flex-shrink:0}
.bell span{position:absolute;right:0;top:0;background:var(--primary);color:white;border-radius:1rem;font-size:.75rem;min-width:1.2rem;line-height:1.2rem;padding:0 .25rem}
dialog{width:min(31rem,calc(100vw - 24px));max-height:85dvh;margin:auto;border:1px solid var(--line);border-radius:16px;padding:0;background:var(--surface);color:var(--ink);box-shadow:0 18px 60px #25211b26}
dialog[open]{display:flex;flex-direction:column}
dialog::backdrop{background:#25211b55}
header,.tools,.device,article{display:flex;align-items:center;gap:12px;justify-content:space-between}
header{padding:10px 12px 10px 20px;border-bottom:1px solid var(--line)}
h2{font:400 var(--text-dialog) var(--serif);margin:0 auto 0 0}
.body{padding:0 20px 20px;overflow:auto;overscroll-behavior:contain}
.text-button{display:inline-flex;align-items:center;gap:5px;flex-shrink:0}
article,.device,section{border-top:1px solid var(--line);padding:12px 0}
.item{display:grid;gap:5px;padding:0;border:0;background:none;text-align:left;color:var(--muted);min-width:0;overflow-wrap:anywhere}
.item strong{font-weight:500;font-size:var(--text-body)}
.unread strong{color:var(--ink)}
.unread small{color:var(--primary)}
.device span,.item span{font-size:var(--text-secondary);overflow-wrap:anywhere}
.device small{display:block;color:var(--danger)}
form{margin:18px 0}
fieldset{border:none;padding:0;margin:0;min-width:0}
legend,h3{font-size:var(--text-body);font-weight:500;margin:0 0 8px}
.choice{display:inline-flex;align-items:center;gap:6px;min-height:44px;width:50%;font-size:var(--text-control)}
.choice input{accent-color:var(--primary)}
.field{font-size:var(--text-secondary)}
.fine-print{margin:0 0 12px}
@media(max-width:380px){.body{padding-inline:14px}.choice{width:100%}article{display:block}}
</style>
