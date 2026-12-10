/**
 * 唯一的 HTTP 出口。
 *
 * 约束（tasks-v1 §1.2）：
 * - 前端只经 OpenAPI + 生成的 TS 类型访问后端，禁止直连数据库、禁止写死内部 URL；
 * - 本文件在 F1-T2 被替换为基于生成类型的 client，页面不得绕过它直接 fetch。
 *
 * 现状：只有传输层与错误映射，没有任何业务方法——这是刻意的，
 * 业务方法要等 api.d.ts（C0-T1）生成后按契约写。
 */

/**
 * RFC 7807 problem+json，字段与 `api/openapi.yaml` 的 `Problem` 完全一致：
 * required `[type, title, status]`，另可选 `detail` / `instance`。
 *
 * 前端按 `type` 分支（相对路径，如 `/errors/material-missing`）。
 * 这里不引入第二套 `code` / `errors` / `requestId`——那会绕开契约建码表；
 * 若确实需要，先改 OpenAPI 与设计，再回来加字段。
 */
export interface ProblemDetails {
  type?: string
  title?: string
  status?: number
  detail?: string
  instance?: string
}

export class ApiError extends Error {
  readonly status: number
  /** 契约里的错误类型（相对路径），调用方按它分支 */
  readonly type?: string
  readonly title?: string
  readonly instance?: string

  constructor(status: number, problem: ProblemDetails) {
    super(problem.detail || problem.title || `请求失败（${status}）`)
    this.name = 'ApiError'
    this.status = status
    this.type = problem.type
    this.title = problem.title
    this.instance = problem.instance
  }
}

/** TODO(F1-T2): CSRF 采用双提交 Cookie（B1-T2 定稿后对齐 Cookie 名与头名）。 */
function readCsrfToken(): string | null {
  const match = document.cookie.match(/(?:^|;\s*)csrf_token=([^;]+)/)
  return match ? decodeURIComponent(match[1]) : null
}

export interface RequestOptions extends Omit<RequestInit, 'body'> {
  body?: unknown
}

/**
 * 所有请求的入口。
 * 401 统一交由调用方（F1-T3 的守卫/拦截器）处理跳登录，这里只抛出。
 */
export async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { body, headers, ...rest } = options

  const init: RequestInit = {
    ...rest,
    credentials: 'include',
    headers: {
      Accept: 'application/json',
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      ...(headers as Record<string, string> | undefined),
    },
  }

  const csrf = readCsrfToken()
  if (csrf) {
    ;(init.headers as Record<string, string>)['X-CSRF-Token'] = csrf
  }

  if (body !== undefined) {
    init.body = JSON.stringify(body)
  }

  const response = await fetch(path, init)

  if (response.status === 204) {
    return undefined as T
  }

  const contentType = response.headers.get('content-type') ?? ''
  const isJson = contentType.includes('application/json') || contentType.includes('problem+json')
  const payload: unknown = isJson ? await response.json().catch(() => null) : null

  if (!response.ok) {
    const problem: ProblemDetails =
      payload && typeof payload === 'object' ? (payload as ProblemDetails) : {}
    throw new ApiError(response.status, { ...problem, status: response.status })
  }

  return payload as T
}
