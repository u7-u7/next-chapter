<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteUpdate, useRoute } from 'vue-router'
import { useCareerScope } from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
import { useTheme } from '@/composables/useTheme'
import { careerGroups, careerPages } from './catalog'
import './career.css'

const route = useRoute()
const { currentTheme, setTheme } = useTheme()
const menuOpen = ref(false)
const menuButton = ref<HTMLButtonElement | null>(null)
const menuClose = ref<HTMLButtonElement | null>(null)
const sidebar = ref<HTMLElement | null>(null)
const main = ref<HTMLElement | null>(null)
const { guard: scope, changed: scopeChanged, reload: reloadScope } = useCareerScope(() => {
  if (menuOpen.value) enterMain()
})
onBeforeRouteUpdate(() => scope.ensureCurrent())
const page = computed(() => careerPages.find(item => item.id === route.meta.careerId) || careerPages[0]!)
watch([() => route.path, () => route.fullPath], ([path], [previousPath]) => {
  // In-page query and fragment changes do not interrupt normal form focus.
  if (menuOpen.value || path !== previousPath) enterMain()
})

let mobileViewport: MediaQueryList | undefined
onMounted(() => {
  mobileViewport = window.matchMedia('(max-width: 900px)')
  mobileViewport.addEventListener('change', handleViewportChange)
})
onBeforeUnmount(() => mobileViewport?.removeEventListener('change', handleViewportChange))

function enterMain() {
  menuOpen.value = false
  void nextTick(() => main.value?.focus())
}
function handleViewportChange(event: MediaQueryListEvent) {
  if (!event.matches && menuOpen.value) enterMain()
}
function openMenu() {
  menuOpen.value = true
  void nextTick(() => menuClose.value?.focus())
}
function closeMenu() {
  menuOpen.value = false
  void nextTick(() => menuButton.value?.focus())
}
function handleMenuKeys(event: KeyboardEvent) {
  if (!menuOpen.value) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeMenu()
    return
  }
  if (event.key !== 'Tab') return
  const lastLink = sidebar.value?.querySelector<HTMLAnchorElement>('.career-sidebar-bottom a')
  const first = menuClose.value
  if (!first || !lastLink) return
  const boundary = event.shiftKey ? first : lastLink
  if (document.activeElement === boundary) {
    event.preventDefault()
    const target = event.shiftKey ? lastLink : first
    target.focus()
  }
}
function handleCurrentPageLink(event: MouseEvent, path: string) {
  if (!menuOpen.value || route.fullPath !== path) return
  if (event.button === 0 && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) enterMain()
}
function toggleTheme() { setTheme(currentTheme.value === 'dark' ? 'light' : 'dark') }
</script>

<template>
  <div class="career-app">
    <a v-show="!menuOpen" class="career-skip" href="#career-main" @click.prevent="enterMain">跳到主要内容</a>
    <div v-if="menuOpen" class="career-menu-scrim" aria-hidden="true" @click="closeMenu" />
    <div ref="sidebar" id="career-navigation" class="career-sidebar" :class="{ 'is-open': menuOpen }"
      :role="menuOpen ? 'dialog' : 'complementary'" :aria-modal="menuOpen || undefined"
      aria-label="Career 导航" @keydown="handleMenuKeys">
      <button v-if="menuOpen" ref="menuClose" type="button" class="career-icon-button career-menu-close" aria-label="关闭导航" @click="closeMenu">×</button>
      <RouterLink to="/career/dashboard" class="career-brand" @click="handleCurrentPageLink($event, '/career/dashboard')"><span class="career-brand-mark">W<span>✦</span></span><span>WeKnora <b>Career</b><small>有依据地成长</small></span></RouterLink>
      <nav aria-label="职业成长模块">
        <section v-for="group in careerGroups" :key="group" class="career-nav-group">
          <h2>{{ group }}</h2>
          <RouterLink v-for="item in careerPages.filter(p => p.group === group)" :key="item.id" :to="`/career/${item.id}`" class="career-nav-link" :class="{ active: page.id === item.id }" :aria-current="page.id === item.id ? 'page' : undefined" @click="handleCurrentPageLink($event, `/career/${item.id}`)">
            <span class="career-nav-icon" aria-hidden="true">{{ item.icon }}</span><span>{{ item.short }}</span><span v-if="!['dashboard', 'profile', 'resumes', 'jobs', 'resume-analysis', 'match'].includes(item.id)" class="career-nav-dot" title="规划原型" />
          </RouterLink>
        </section>
      </nav>
      <div class="career-sidebar-bottom"><span class="career-badge">D2 · 来源基础</span><p>真实信息 · 证据优先 · 由你确认</p><RouterLink to="/platform/knowledge-bases">← 返回 WeKnora</RouterLink></div>
    </div>
    <div class="career-main-shell" :inert="menuOpen">
      <header class="career-topbar">
        <div class="career-breadcrumb"><button ref="menuButton" type="button" class="career-icon-button career-menu-toggle" :aria-expanded="menuOpen" aria-controls="career-navigation" aria-label="打开导航" @click="openMenu">☰</button><span>职业成长</span><span aria-hidden="true">/</span><strong>{{ page.short }}</strong></div>
        <div class="career-top-actions"><span class="career-private"><span aria-hidden="true">◈</span> 个人空间</span><button class="career-icon-button" :aria-label="currentTheme === 'dark' ? '切换浅色主题' : '切换深色主题'" @click="toggleTheme">{{ currentTheme === 'dark' ? '☀' : '☾' }}</button><RouterLink class="career-avatar" to="/career/profile" aria-label="打开个人档案">我</RouterLink></div>
      </header>
      <main ref="main" id="career-main" class="career-content" tabindex="-1" :aria-label="page.title"><CareerScopeNotice v-if="scopeChanged" @reload="reloadScope" /><RouterView v-else :key="page.id" /></main>
      <footer class="career-footer">WeKnora Career · D2 私有来源基础，不是完整产品<span>让每一次成长，都有迹可循。</span></footer>
    </div>
  </div>
</template>
