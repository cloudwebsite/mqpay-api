import { clearSession, getToken } from './auth'

export class ApiError extends Error {
  status: number
  code: string
  detail?: string
  constructor(status: number, code: string, detail?: string) {
    super(detail || code)
    this.status = status
    this.code = code
    this.detail = detail
  }
}

async function request<T>(method: string, path: string, body?: unknown, auth = true): Promise<T> {
  const headers: Record<string, string> = {}
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (auth) {
    const token = getToken()
    if (token) headers.Authorization = `Bearer ${token}`
  }
  const res = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await res.text()
  let data: any = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = { error: text }
    }
  }
  if (!res.ok) {
    if (res.status === 401 && auth) clearSession()
    const code = data?.error || `http_${res.status}`
    if (res.status === 403 && code === 'compliance_required') {
      window.dispatchEvent(new CustomEvent('mqpay-compliance-required'))
    }
    throw new ApiError(res.status, code, data?.message)
  }
  return data as T
}

export type ComplianceStatus = {
  acknowledged: boolean
  acknowledged_at?: string
  acknowledged_by_admin_id?: string
  acknowledged_by_username?: string
  version?: string
}

export type LoginResult = {
  token: string
  admin: { id: string; username: string; name?: string }
}

export type UserItem = {
  id: string
  email?: string | null
  phone?: string | null
  fee_rate_bps: number
  status: string
  adjust_direction: string
}

export type OrderItem = {
  id: string
  user_id?: string
  out_trade_no: string
  amount_cents: number
  pay_amount_cents: number
  channel: string
  status: string
  settle_type: string
  paid_at?: string | null
}

export type OrphanItem = {
  id: string
  user_id: string
  account_id: string
  channel: string
  pay_amount_cents: number
  reported_at: string
  status: string
}

export type NotifyJobItem = {
  id: string
  user_id: string
  order_id: string
  out_trade_no: string
  notify_url: string
  status: string
  attempts: number
  max_attempts: number
  next_retry_at?: string | null
  last_error?: string
  created_at: string
  updated_at: string
}

export type AmountPattern = {
  name: string
  regex: string
  group: number
}

export type MatchTemplate = {
  id: string
  channel: string
  pkg: string
  title_equals?: string[]
  title_contains?: string[]
  content_contains_any?: string[]
  money_from?: 'title' | 'content'
}

export type AppMatchRules = {
  version: number
  updated_at?: string
  watch_packages: Record<string, string>
  ignore_keywords: string[]
  match_keywords: string[]
  /** @deprecated 读入兼容 */
  receive_keywords?: string[]
  /** @deprecated 读入兼容，并入 ignore */
  outbound_keywords?: string[]
  sanitize_patterns: string[]
  amount_patterns: AmountPattern[]
  /** v4 主匹配路径；表单未编辑时原样回传 */
  templates?: MatchTemplate[]
}

export type RuntimeConfigView = {
  source: string
  smtp: {
    host: string
    port: number
    user: string
    from: string
    dev_print: boolean
    password_set: boolean
    proxy_url: string
    proxy_key_set: boolean
    delivery: string
  }
  pay: {
    public_base_url: string
    lock_ttl_seconds: number
  }
  console: {
    default_fee_rate_bps: number
    code_ttl_seconds: number
    register_enabled: boolean
  }
  turnstile: {
    site_key: string
    secret_set: boolean
  }
  platform_pay: {
    mode: string
    alipay_app_id: string
    alipay_gateway: string
    alipay_public_key: string
    private_key_set: boolean
  }
  web: {
    admin_base_path: string
  }
}

export type RuntimeConfigPatch = {
  smtp?: {
    host?: string
    port?: number
    user?: string
    password?: string
    from?: string
    dev_print?: boolean
    proxy_url?: string
    proxy_key?: string
    delivery?: string
  }
  pay?: {
    public_base_url?: string
    lock_ttl_seconds?: number
  }
  console?: {
    default_fee_rate_bps?: number
    code_ttl_seconds?: number
    register_enabled?: boolean
  }
  turnstile?: {
    site_key?: string
    secret_key?: string
  }
  platform_pay?: {
    mode?: string
    alipay_app_id?: string
    alipay_private_key?: string
    alipay_public_key?: string
    alipay_gateway?: string
  }
  web?: {
    admin_base_path?: string
  }
}

export const api = {
  login: (username: string, password: string) =>
    request<LoginResult>('POST', '/api/v1/admin/login', { username, password }, false),
  setupStatus: () => request<{ needed: boolean }>('GET', '/api/v1/admin/setup', undefined, false),
  setup: (username: string, password: string, name?: string) =>
    request<LoginResult>(
      'POST',
      '/api/v1/admin/setup',
      { username, password, ...(name ? { name } : {}) },
      false,
    ),
  changePassword: (old_password: string, new_password: string) =>
    request<{ ok: boolean }>('POST', '/api/v1/admin/me/password', { old_password, new_password }),
  complianceStatus: () => request<ComplianceStatus>('GET', '/api/v1/admin/compliance/status'),
  complianceAcknowledge: (body: { segment1: string; segment2: string; segment3: string }) =>
    request<{ already_acknowledged: boolean }>('POST', '/api/v1/admin/compliance/acknowledge', body),
  users: (limit = 50, offset = 0) =>
    request<{ items: UserItem[] }>(`GET`, `/api/v1/admin/users?limit=${limit}&offset=${offset}`),
  createUser: (body: { email?: string; phone?: string; password: string; fee_rate_bps?: number }) =>
    request<{
      user: UserItem
      access_key: string
      api_secret: string
    }>('POST', '/api/v1/admin/users', body),
  updateUser: (
    id: string,
    body: { email?: string | null; phone?: string | null; password?: string; status?: string },
  ) =>
    request<{
      id: string
      email?: string | null
      phone?: string | null
      status: string
      fee_rate_bps: number
    }>('POST', `/api/v1/admin/users/${id}`, body),
  setPassword: (id: string, password: string) =>
    request<{ id: string; ok: boolean }>('POST', `/api/v1/admin/users/${id}/password`, { password }),
  setFee: (id: string, fee_rate_bps: number) =>
    request<{ id: string; fee_rate_bps: number }>('POST', `/api/v1/admin/users/${id}/fee-rate`, {
      fee_rate_bps,
    }),
  recharge: (id: string, amount_cents: number, remark?: string) =>
    request<{ balance_cents: number }>('POST', `/api/v1/admin/users/${id}/recharge`, {
      amount_cents,
      remark,
    }),
  platformSettings: () =>
    request<{
      pay_user_id: string
      pay_user_email?: string | null
      pay_user_phone?: string | null
      pay_user_ok: boolean
      hint: string
      pay_mode?: string
      alipay_ready?: boolean
    }>('GET', '/api/v1/admin/platform-settings'),
  setPlatformPayUser: (user_id: string) =>
    request<{
      ok: boolean
      pay_user_id: string
      pay_user_ok: boolean
    }>('POST', '/api/v1/admin/platform-settings/pay-user', { user_id }),
  matchRules: () =>
    request<{ rules: AppMatchRules; hint: string }>('GET', '/api/v1/admin/platform-settings/match-rules'),
  setMatchRules: (rules: AppMatchRules) =>
    request<{ ok: boolean; rules: AppMatchRules }>('PUT', '/api/v1/admin/platform-settings/match-rules', rules),
  resetMatchRules: () =>
    request<{ ok: boolean; rules: AppMatchRules }>(
      'POST',
      '/api/v1/admin/platform-settings/match-rules/reset',
    ),
  runtimeConfig: () =>
    request<{ config: RuntimeConfigView; hint: string }>('GET', '/api/v1/admin/platform-settings/runtime'),
  setRuntimeConfig: (body: RuntimeConfigPatch) =>
    request<{ ok: boolean; config: RuntimeConfigView }>(
      'PUT',
      '/api/v1/admin/platform-settings/runtime',
      body,
    ),
  reloadRuntimeConfig: () =>
    request<{ ok: boolean; config: RuntimeConfigView }>(
      'POST',
      '/api/v1/admin/platform-settings/runtime/reload',
    ),
  createAccount: (body: { user_id: string; channels?: string[]; channel?: string; name?: string }) =>
    request<any>('POST', '/api/v1/admin/accounts', body),
  createPayCode: (body: {
    account_id: string
    channel: string
    code_type?: string
    amount_cents?: number
    image_url?: string
    payload?: string
  }) => request<any>('POST', '/api/v1/admin/pay-codes', body),
  orders: (status?: string) =>
    request<{ items: OrderItem[] }>(
      'GET',
      `/api/v1/admin/orders${status ? `?status=${encodeURIComponent(status)}` : ''}`,
    ),
  manualPay: (id: string, body: { remark: string; channel?: string; pay_amount?: string }) =>
    request<{ order_id: string; status: string }>('POST', `/api/v1/admin/orders/${id}/manual-pay`, body),
  setOrderStatus: (
    id: string,
    body: { status: 'paid' | 'closed' | 'expired'; remark: string; channel?: string; pay_amount?: string },
  ) =>
    request<{ order_id: string; status: string }>('POST', `/api/v1/admin/orders/${id}/status`, body),
  orphans: () => request<{ items: OrphanItem[] }>('GET', '/api/v1/admin/orphans'),
  bindOrphan: (id: string, body: { order_id: string; remark: string }) =>
    request<{ order_id: string; status: string }>('POST', `/api/v1/admin/orphans/${id}/bind`, body),
  ignoreOrphan: (id: string, remark?: string) =>
    request<{ ok: boolean; id: string }>('POST', `/api/v1/admin/orphans/${id}/ignore`, {
      remark: remark || 'ignored',
    }),
  notifyJobs: (params?: { status?: string; user_id?: string }) => {
    const qs = new URLSearchParams()
    if (params?.status) qs.set('status', params.status)
    if (params?.user_id) qs.set('user_id', params.user_id)
    const q = qs.toString()
    return request<{ items: NotifyJobItem[] }>('GET', `/api/v1/admin/notify-jobs${q ? `?${q}` : ''}`)
  },
  replayNotifyJob: (id: string) =>
    request<{ ok: boolean; job: NotifyJobItem }>('POST', `/api/v1/admin/notify-jobs/${id}/replay`, {}),
  updateStatus: () => request<UpdateStatus>('GET', '/api/v1/admin/update/status'),
  updateCheck: () => request<UpdateCheckResult>('POST', '/api/v1/admin/update/check'),
  updateApply: () => request<UpdateStatus>('POST', '/api/v1/admin/update/apply'),
  updateRollback: () => request<UpdateStatus>('POST', '/api/v1/admin/update/rollback'),
  updateSourceConfig: () => request<UpdateSourceConfig>('GET', '/api/v1/admin/update/source'),
  saveUpdateSourceConfig: (body: UpdateSourceConfig) =>
    request<UpdateSourceConfig>('PUT', '/api/v1/admin/update/source', body),
}

export type ReleaseNoteEntry = {
  version: string
  channel?: string
  notes?: string
  issued_at?: string
}

export type UpdateStatus = {
  phase: string
  current_version: string
  target_version?: string
  latest_version?: string
  has_update: boolean
  notes?: string
  source?: string
  mode?: string
  channel?: string
  error_message?: string
  supervisor: string
  progress_percent?: number
  busy?: boolean
  history?: ReleaseNoteEntry[]
  checked_at?: string
  prev_version?: string
  rollback_ready?: boolean
}

export type UpdateCheckResult = {
  current_version: string
  latest_version: string
  has_update: boolean
  notes: string
  channel: string
  source: string
  history?: ReleaseNoteEntry[]
}

export type UpdateSourceConfig = {
  mode: string
  repo: string
  accelerators?: string[]
  static_base?: string
  channel: string
  supervisor?: string
}
