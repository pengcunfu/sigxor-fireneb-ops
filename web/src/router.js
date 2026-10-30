import { createRouter, createWebHistory } from 'vue-router'
import AppLayout from './components/AppLayout.vue'
import DocsLayout from './components/DocsLayout.vue'
import LoginView from './views/LoginView.vue'
import OverviewView from './views/OverviewView.vue'
import AppsView from './views/AppsView.vue'
import AppDetailView from './views/AppDetailView.vue'
import HostsView from './views/HostsView.vue'
import HostDetailView from './views/HostDetailView.vue'
import BackupsView from './views/BackupsView.vue'
import ProbesView from './views/ProbesView.vue'
import ProbeDetailView from './views/ProbeDetailView.vue'
import MetricRulesView from './views/MetricRulesView.vue'
import LicensesView from './views/LicensesView.vue'
import EventsView from './views/EventsView.vue'
import SettingsView from './views/SettingsView.vue'
import NotFoundView from './views/NotFoundView.vue'
import { session } from './session'

const routes = [
  {
    path: '/login',
    name: 'login',
    component: LoginView,
    meta: { public: true, title: '登录' },
  },
  {
    path: '/',
    component: AppLayout,
    children: [
      { path: '', redirect: '/overview' },
      { path: 'overview', name: 'overview', component: OverviewView, meta: { title: '概览' } },
      { path: 'apps', name: 'apps', component: AppsView, meta: { title: '应用' } },
      { path: 'apps/:id', name: 'app-detail', component: AppDetailView, meta: { title: '应用详情' } },
      { path: 'hosts', name: 'hosts', component: HostsView, meta: { title: '服务器' } },
      { path: 'hosts/:id', name: 'host-detail', component: HostDetailView, meta: { title: '服务器详情' } },
      { path: 'backups', name: 'backups', component: BackupsView, meta: { title: '备份库' } },
      { path: 'probes', name: 'probes', component: ProbesView, meta: { title: '探针' } },
      { path: 'probes/:id', name: 'probe-detail', component: ProbeDetailView, meta: { title: '探针详情' } },
      { path: 'metric-rules', name: 'metric-rules', component: MetricRulesView, meta: { title: '指标告警' } },
      { path: 'licenses', name: 'licenses', component: LicensesView, meta: { title: '授权管理' } },
      { path: 'events', name: 'events', component: EventsView, meta: { title: '事件' } },
      { path: 'settings', name: 'settings', component: SettingsView, meta: { title: '设置' } },
    ],
  },
  {
    path: '/docs',
    component: DocsLayout,
    children: [
      {
        path: '',
        name: 'docs-home',
        component: () => import('./views/DocsView.vue'),
        meta: { public: true, page: 'README.md', title: '文档' },
      },
      {
        path: 'api',
        name: 'docs-api',
        component: () => import('./views/DocsView.vue'),
        meta: { public: true, page: 'API.md', title: 'API 文档' },
      },
      {
        path: 'deploy',
        name: 'docs-deploy',
        component: () => import('./views/DocsView.vue'),
        meta: { public: true, page: 'DEPLOY.md', title: '部署文档' },
      },
      {
        path: 'openapi',
        name: 'docs-openapi',
        component: () => import('./views/OpenApiView.vue'),
        meta: { public: true, title: 'OpenAPI' },
      },
    ],
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: NotFoundView,
    meta: { public: true, title: '页面不存在' },
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    if (to.hash) return { el: to.hash, behavior: 'smooth' }
    return { top: 0 }
  },
})

router.beforeEach((to) => {
  if (!to.meta.public && !session.token) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  if (to.name === 'login' && session.token) {
    return { path: '/overview' }
  }
  return true
})

export function applyTitle(to = router.currentRoute.value) {
  const title = to.meta.title
  document.title = title ? `${title} · ${session.siteName}` : session.siteName
}

router.afterEach((to) => {
  applyTitle(to)
})

export default router
