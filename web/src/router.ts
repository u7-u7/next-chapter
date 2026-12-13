import { createRouter, createWebHistory } from 'vue-router'
import { auth, ensureAuth } from './lib/auth'

const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: () => ({ top: 0 }),
  routes: [
    { path: '/login', name: 'auth', component: () => import('./pages/AuthPage.vue'), meta: { title: '欢迎来到下一程', public: true } },
    { path: '/', name: 'home', component: () => import('./pages/HomePage.vue'), meta: { title: '工作台' } },
    { path: '/assistant', name: 'assistant', component: () => import('./pages/ConversationPage.vue'), props: { kind: 'chat' }, meta: { title: '求职助手' } },
    { path: '/resumes', name: 'resumes', component: () => import('./pages/DocumentsPage.vue'), props: { kind: 'resume' }, meta: { title: '我的简历' } },
    { path: '/materials', name: 'materials', component: () => import('./pages/MaterialsPage.vue'), meta: { title: '经历与匹配' } },
    { path: '/templates', name: 'templates', component: () => import('./pages/TemplatesPage.vue'), meta: { title: '简历模板' } },
    { path: '/opportunities', name: 'opportunities', component: () => import('./pages/OpportunitiesPage.vue'), meta: { title: '岗位大全' } },
    { path: '/opportunities/:id', name: 'opportunity-detail', component: () => import('./pages/OpportunitiesPage.vue'), props: true, meta: { title: '岗位详情' } },
    { path: '/jobs', name: 'jobs', component: () => import('./pages/DocumentsPage.vue'), props: { kind: 'job' }, meta: { title: '目标岗位' } },
    { path: '/rewrite', name: 'rewrite', component: () => import('./pages/RewritePage.vue'), meta: { title: '简历优化' } },
    { path: '/interview', name: 'interview', component: () => import('./pages/ConversationPage.vue'), props: { kind: 'interview' }, meta: { title: '模拟面试' } },
    { path: '/applications', name: 'applications', component: () => import('./pages/ApplicationsPage.vue'), meta: { title: '求职管理表' } },
    { path: '/settings/api-keys', name: 'api-keys', component: () => import('./pages/ApiKeysPage.vue'), meta: { title: 'API Key' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})
router.beforeEach(async to => {
  try { await ensureAuth() }
  catch { if (!to.meta.public) return { path: '/login', query: { redirect: to.fullPath } }; return true }
  if (!to.meta.public && !auth.user) return { path: '/login', query: { redirect: to.fullPath } }
  if (to.name === 'auth' && auth.user) return '/'
  return true
})
router.afterEach((to, _from, failure) => { if (!failure) document.title = `${String(to.meta.title || '求职助手')} · 下一程` })
export default router
