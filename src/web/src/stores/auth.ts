import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

/**
 * 5 个权限开关（唯一来源：README §4 / B2-T2）。
 * TODO(B2-T2): 后端权限矩阵定稿后，这里的字面量应改为契约枚举，
 * 且必须与 OpenAPI 的 /api/auth/me 返回一致，不允许前端自造第 6 个。
 */
export type Permission = 'ac_cmt' | 'ac_check' | 'ac_export' | 'ac_set' | 'ac_list'

export interface CurrentUser {
  id: string
  name: string
  permissions: Record<Permission, boolean>
}

export const ALL_PERMISSIONS: readonly Permission[] = [
  'ac_cmt',
  'ac_check',
  'ac_export',
  'ac_set',
  'ac_list',
] as const

export const useAuthStore = defineStore('auth', () => {
  /** TODO(F1-T2): 改为由 GET /api/auth/me 填充；此处仅开发期占位。 */
  const user = ref<CurrentUser | null>(null)
  const loading = ref(false)

  const isAuthenticated = computed(() => user.value !== null)
  const permissions = computed(
    () => user.value?.permissions ?? ({} as Record<Permission, boolean>),
  )

  function can(permission: Permission): boolean {
    return permissions.value[permission] === true
  }

  /** 任一命中即通过（用于"ac_list 或 ac_check 都能看历史"这类页面）。 */
  function canAny(required: readonly Permission[]): boolean {
    return required.some((p) => can(p))
  }

  /** TODO(F1-T3/B1-T2): 接 POST /api/auth/login；成功后写 Cookie 由服务端负责。 */
  async function login(_id: string, _password: string): Promise<void> {
    throw new Error('TODO(F1-T3): 登录接口未接入，见 B1-T2')
  }

  /** TODO(F1-T3/B1-T2): 接 POST /api/auth/logout。 */
  async function logout(): Promise<void> {
    user.value = null
  }

  /** TODO(F1-T2): 接 GET /api/auth/me；401 时清空并跳登录。 */
  async function fetchMe(): Promise<void> {
    void loading
    throw new Error('TODO(F1-T2): /api/auth/me 未接入')
  }

  /**
   * 开发期占位用户：让壳可以点击导航而不被守卫挡住。
   * 生产构建里必须为空——真正的身份只来自服务端会话。
   */
  if (import.meta.env.DEV) {
    user.value = {
      id: 'dev',
      name: '开发预览',
      permissions: {
        ac_cmt: true,
        ac_check: true,
        ac_export: true,
        ac_set: true,
        ac_list: true,
      },
    }
  }

  return {
    user,
    loading,
    isAuthenticated,
    permissions,
    can,
    canAny,
    login,
    logout,
    fetchMe,
  }
})
