import { createRouter, createWebHistory } from 'vue-router'
import OverviewView from './views/OverviewView.vue'
import { useSession } from './stores/session'

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: (to, _from, saved) => saved ?? (to.hash ? { el: to.hash } : { top: 0 }),
  routes: [
    { path: '/', name: 'overview', component: OverviewView },
    { path: '/login', name: 'login', component: () => import('./views/LoginView.vue'), meta: { bare: true } },
    { path: '/vms/new', name: 'add', component: () => import('./views/AddVmView.vue') },
    { path: '/vms/:vm', name: 'vm', component: () => import('./views/VmView.vue') },
    { path: '/vms/:vm/terminal', name: 'terminal', component: () => import('./views/TerminalView.vue') },
    { path: '/vms/:vm/containers/:name', name: 'container', component: () => import('./views/ContainerView.vue') },
    { path: '/containers', name: 'containers', component: () => import('./views/ContainersView.vue') },
    { path: '/alerts', name: 'alerts', component: () => import('./views/AlertsView.vue') },
    { path: '/audit', name: 'audit', component: () => import('./views/AuditView.vue') },
    { path: '/guide', name: 'guide', component: () => import('./views/GuideView.vue') },
    { path: '/settings', name: 'settings', component: () => import('./views/SettingsView.vue') },
    { path: '/more', name: 'more', component: () => import('./views/MoreView.vue') },
    { path: '/:rest(.*)*', name: 'missing', component: () => import('./views/NotFoundView.vue') },
  ],
})

router.beforeEach(async (to) => {
  const session = useSession()
  if (session.state === 'unknown') await session.check()
  if (session.state === 'out' && to.name !== 'login') return { name: 'login' }
  if (session.state === 'in' && to.name === 'login') return { name: 'overview' }
})
