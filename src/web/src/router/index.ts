import {
  createRouter,
  createWebHistory,
  type RouteRecordRaw,
} from 'vue-router'
import type { Permission } from '@/stores/auth'
import { useAuthStore } from '@/stores/auth'

declare module 'vue-router' {
  interface RouteMeta {
    /** 无需登录即可访问 */
    public?: boolean
    /** 菜单/面包屑名称；无 title 的路由不进菜单 */
    title?: string
    /** 侧栏图标名（见 layouts/DefaultLayout.vue 的 ICONS 映射） */
    icon?: string
    /** 任一命中即可访问；缺省 = 仅需登录 */
    permission?: Permission[]
    /** 不进侧栏菜单（详情页、新建页等） */
    hidden?: boolean
  }
}

/**
 * 侧栏菜单：唯一来源。
 * 依据 supplement-v1.4 §5（权限与可见范围）与 tasks-v1 B6-T2。
 */
export const navItems = [
  { path: '/records', title: '报销记录', icon: 'Tickets' },
  { path: '/history', title: '历史记录', icon: 'Clock', permission: ['ac_list', 'ac_check'] },
  { path: '/exports', title: '导出', icon: 'Download', permission: ['ac_export'] },
] as const

export const adminItems = [
  { path: '/admin/users', title: '用户与权限', icon: 'User', permission: ['ac_set'] },
  { path: '/admin/logs', title: '操作日志', icon: 'Document', permission: ['ac_set'] },
] as const

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true, title: '登录' },
  },
  {
    path: '/',
    component: () => import('@/layouts/DefaultLayout.vue'),
    children: [
      { path: '', redirect: '/records' },
      {
        path: 'records',
        name: 'records',
        component: () => import('@/views/records/RecordListView.vue'),
        meta: {
          title: '报销记录',
          icon: 'Tickets',
          permission: ['ac_cmt', 'ac_list', 'ac_check', 'ac_set'],
        },
      },
      {
        path: 'records/new',
        name: 'record-create',
        component: () => import('@/views/records/RecordCreateView.vue'),
        meta: { title: '新建报销', permission: ['ac_cmt'], hidden: true },
      },
      {
        path: 'records/:id',
        name: 'record-detail',
        component: () => import('@/views/records/RecordDetailView.vue'),
        meta: {
          title: '报销详情',
          permission: ['ac_cmt', 'ac_list', 'ac_check', 'ac_set'],
          hidden: true,
        },
      },
      {
        path: 'history',
        name: 'history',
        component: () => import('@/views/history/HistoryView.vue'),
        meta: { title: '历史记录', icon: 'Clock', permission: ['ac_list', 'ac_check'] },
      },
      {
        path: 'exports',
        name: 'exports',
        component: () => import('@/views/exports/ExportView.vue'),
        meta: { title: '导出', icon: 'Download', permission: ['ac_export'] },
      },
      {
        path: 'admin/users',
        name: 'admin-users',
        component: () => import('@/views/admin/UserAdminView.vue'),
        meta: { title: '用户与权限', icon: 'User', permission: ['ac_set'] },
      },
      {
        path: 'admin/logs',
        name: 'admin-logs',
        component: () => import('@/views/admin/LogView.vue'),
        meta: { title: '操作日志', icon: 'Document', permission: ['ac_set'] },
      },
    ],
  },
  {
    path: '/403',
    name: 'forbidden',
    component: () => import('@/views/error/ForbiddenView.vue'),
    meta: { public: true, title: '无权限' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/views/error/NotFoundView.vue'),
    meta: { public: true, title: '页面不存在' },
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

/**
 * 路由守卫（F1-T3 的最小骨架）。
 * 真正语义以 B2-T2 的权限矩阵为准：前端隐藏只是体验，服务端每个接口必须再校验。
 */
router.beforeEach((to) => {
  const auth = useAuthStore()

  if (to.meta.public) return true

  if (!auth.isAuthenticated) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }

  const required = to.meta.permission
  if (required && !auth.canAny(required)) {
    return { name: 'forbidden' }
  }

  return true
})

router.afterEach((to) => {
  const base = '发票报销管理'
  document.title = to.meta.title ? `${to.meta.title} · ${base}` : base
})

export default router
