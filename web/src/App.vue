<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowUpRight, ArrowRight, NotebookPen, House, MessagesSquare, FileText, BriefcaseBusiness, PenLine, AudioLines, Table2, KeyRound, LogOut, Menu, LockKeyhole, Plus, BookOpen, LayoutTemplate, Building2 } from '@lucide/vue'
import type { User } from '../../shared/contracts'
import { auth, authChannel, setUser } from './lib/auth'
import { api, errorMessage } from './lib/api'
import { clearPushOnLogout } from './lib/notifications'
import NoticeCenter from './components/NoticeCenter.vue'

const route = useRoute(), router = useRouter()
const menuOpen = ref(false), logoutBusy = ref(false), logoutError = ref('')
const retryPage = ref('')
// An open tab may request a lazy chunk from the previous release. Keep the
// current editor intact until the user chooses to load the new page.
const removeRouteError = router.onError((_error, to) => {
  const destination = new URL(to.fullPath, window.location.origin)
  retryPage.value = destination.origin === window.location.origin ? destination.href : window.location.href
  menuOpen.value = false
})
onUnmounted(removeRouteError)
const sidebar = ref<HTMLElement | null>(null), menuButton = ref<HTMLButtonElement | null>(null)
const navigation = [
  { group: '', to: '/', name: 'home', text: '工作台', icon: House },
  { group: '找工作', to: '/opportunities', name: 'opportunities', text: '岗位大全', icon: Building2 },
  { group: '', to: '/jobs', name: 'jobs', text: '目标岗位', icon: BriefcaseBusiness },
  { group: '', to: '/applications', name: 'applications', text: '求职管理表', icon: Table2 },
  { group: '准备材料', to: '/resumes', name: 'resumes', text: '我的简历', icon: FileText },
  { group: '', to: '/materials', name: 'materials', text: '经历与匹配', icon: NotebookPen },
  { group: '', to: '/templates', name: 'templates', text: '简历模板', icon: LayoutTemplate },
  { group: 'AI 练习与优化', to: '/rewrite', name: 'rewrite', text: '简历优化', icon: PenLine },
  { group: '', to: '/interview', name: 'interview', text: '模拟面试', icon: AudioLines },
  { group: '', to: '/assistant', name: 'assistant', text: '求职助手', icon: MessagesSquare },
]
watch(() => route.fullPath, () => {
  retryPage.value = ''
  const wasOpen = menuOpen.value
  menuOpen.value = false
  if (wasOpen) nextTick(() => document.getElementById('main-content')?.focus())
})
let accountEpoch = 0
async function authenticated(user: User) {
  accountEpoch++
  setUser(user)
  const redirect = typeof route.query.redirect === 'string' ? route.query.redirect : '/'
  await router.replace(redirect.startsWith('/') && !redirect.startsWith('//') && !redirect.startsWith('/login') ? redirect : '/')
}
async function logout() {
  if (logoutBusy.value) return
  logoutBusy.value = true; logoutError.value = ''
  try {
    await clearPushOnLogout().catch(() => undefined)
    await api('/api/auth/logout', { method: 'POST' })
    accountEpoch++; setUser(null); await router.replace('/login')
  }
  catch (error) { logoutError.value = errorMessage(error) }
  finally { logoutBusy.value = false }
}
function expired() { accountEpoch++; setUser(null); void router.replace({ path: '/login', query: { redirect: route.fullPath } }) }
async function accountChanged() {
  const epoch = ++accountEpoch
  setUser(null, false)
  try {
    const result = await api<{ user: User | null }>('/api/auth/me')
    if (epoch !== accountEpoch) return
    setUser(result.user, false)
    if (!result.user) await router.replace('/login')
  } catch { if (epoch === accountEpoch) await router.replace('/login') }
}
function openMenu() { menuOpen.value = true; nextTick(() => sidebar.value?.querySelector<HTMLAnchorElement>('a')?.focus()) }
function closeMenu() { menuOpen.value = false; nextTick(() => menuButton.value?.focus()) }
function navigationKey(event: KeyboardEvent) {
  if (!menuOpen.value) return
  if (event.key === 'Escape') { event.preventDefault(); closeMenu(); return }
  if (event.key !== 'Tab') return
  const controls = sidebar.value?.querySelectorAll<HTMLElement>('a[href],button:not([disabled])')
  const first = controls?.[0], last = controls?.[controls.length - 1]
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
}
onMounted(() => { window.addEventListener('session-expired', expired); authChannel?.addEventListener('message', accountChanged) })
onUnmounted(() => { window.removeEventListener('session-expired', expired); authChannel?.removeEventListener('message', accountChanged) })
</script>

<template>
  <div v-if="retryPage" class="page-load-error" role="alert">
    <span>页面加载失败，可能是网络中断或网站已更新。请先保存当前内容，联网后重新打开。</span>
    <a class="button primary small" :href="retryPage">重新打开</a>
    <button v-if="route.name" class="text-button" @click="retryPage = ''">关闭提示</button>
  </div>
  <RouterView v-if="route.name === 'auth'" key="auth" @authenticated="authenticated" />
  <div v-else-if="!route.name && retryPage" class="startup-state"><BookOpen :size="28"/></div>
  <div v-else-if="!auth.user" class="startup-state" role="status"><span class="brand-symbol"><BookOpen :size="28"/></span><p>正在打开你的工作区…</p></div>
  <div v-else class="app-shell" @keydown="navigationKey">
    <a class="skip-link" href="#main-content">跳到主要内容</a><button v-if="menuOpen" class="menu-scrim" aria-label="关闭导航" @click="closeMenu"/>
    <aside ref="sidebar" id="workspace-navigation" class="sidebar" :class="{ open: menuOpen }" aria-label="求职工作区导航">
      <RouterLink to="/" class="brand"><span class="brand-symbol"><BookOpen :size="29" :stroke-width="1.4"/></span><span>下一程<small>YOUR NEXT CHAPTER</small></span></RouterLink>
      <RouterLink to="/resumes?upload=1" class="new-resume"><Plus :size="17"/><span>开始一份简历</span><ArrowUpRight :size="15"/></RouterLink>
      <nav class="primary-navigation"><template v-for="item in navigation" :key="item.name"><p v-if="item.group" class="nav-caption">{{ item.group }}</p><RouterLink :to="item.to" class="nav-link" :class="{ active: (route.name === item.name || item.name === 'opportunities' && route.name === 'opportunity-detail') }" :aria-current="route.name === item.name || item.name === 'opportunities' && route.name === 'opportunity-detail' ? 'page' : undefined"><component :is="item.icon" :size="18" :stroke-width="1.5"/><span>{{ item.text }}</span><span v-if="item.name === 'assistant'" class="nav-ai">AI</span></RouterLink></template></nav>
      <div class="sidebar-bottom"><div class="key-mini-card"><KeyRound :size="17" :stroke-width="1.4"/><p>连接模型服务<small>使用自己的 API Key</small></p><RouterLink to="/settings/api-keys" aria-label="设置 API Key"><ArrowRight :size="16"/></RouterLink></div><RouterLink to="/settings/api-keys" class="nav-link" :class="{ active: route.name === 'api-keys' }"><KeyRound :size="18" :stroke-width="1.5"/><span>API Key 设置</span></RouterLink><div class="account-row"><span class="avatar">{{ auth.user.name.slice(0, 1) || '我' }}</span><span class="account-name">{{ auth.user.name || '我的工作区' }}<small>个人工作区</small></span><button class="icon-button" aria-label="退出登录" :disabled="logoutBusy" @click="logout"><LogOut :size="16"/></button></div><p v-if="logoutError" class="error" role="alert">{{ logoutError }}</p></div>
    </aside>
    <div class="main-shell" :inert="menuOpen"><header class="topbar"><div class="breadcrumbs"><button ref="menuButton" class="icon-button menu-toggle" aria-label="打开导航" :aria-expanded="menuOpen" aria-controls="workspace-navigation" @click="openMenu"><Menu :size="20"/></button><span>{{ route.name === 'opportunities' || route.name === 'opportunity-detail' ? '岗位发现' : '个人空间' }}</span><i>/</i><strong>{{ route.meta.title }}</strong></div><div class="top-actions"><span class="private-label"><Building2 v-if="route.name === 'opportunities' || route.name === 'opportunity-detail'" :size="12"/><LockKeyhole v-else :size="12"/>{{ route.name === 'opportunities' || route.name === 'opportunity-detail' ? '公共岗位 · 个人记录独立' : '仅自己可见' }}</span>
      <NoticeCenter :key="auth.user.tenantId + ':' + auth.user.id" :logging-out="logoutBusy"/>
    </div></header><main id="main-content" class="content" tabindex="-1"><RouterView :key="`${auth.user.tenantId}:${auth.user.id}:${String(route.name)}`" /></main><footer class="footer"><span>下一程</span><span>真实经历，认真准备。每一步，由你确认。</span></footer></div>
  </div>
</template>

<style scoped>
.page-load-error { position: fixed; z-index: 1000; top: 1rem; left: 50%; transform: translateX(-50%); width: min(42rem, calc(100% - 2rem)); display: flex; align-items: center; flex-wrap: wrap; gap: .5rem 1rem; padding: 1rem; border-radius: .8rem; border: 1px solid var(--line); color: var(--ink); background: var(--surface); box-shadow: 0 6px 24px #25242022; }
.page-load-error span { flex: 1 1 19rem; }
.top-actions{display:flex;align-items:center;gap:12px}
@media(max-width:550px){.top-actions .private-label{display:none}}
.primary-navigation .nav-caption{margin:10px 13px 2px}
.primary-navigation .nav-link{margin:0;min-height:42px;padding:7px 13px}
@media(max-height:960px){.key-mini-card{display:none}}
</style>
