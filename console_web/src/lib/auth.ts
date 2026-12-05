const TK_KEY = 'mqpay_console_tk'
const RK_KEY = 'mqpay_console_rk'
const USER_KEY = 'mqpay_console_user'

export type ConsoleUser = {
  id: string
  email?: string | null
  phone?: string | null
  fee_rate_bps: number
  adjust_direction: string
  adjust_enabled: boolean
}

export function getToken(): string | null {
  return localStorage.getItem(TK_KEY)
}

export function getRenew(): string | null {
  return localStorage.getItem(RK_KEY)
}

export function setSession(token: string, renew: string, user: ConsoleUser) {
  localStorage.setItem(TK_KEY, token)
  localStorage.setItem(RK_KEY, renew)
  localStorage.setItem(USER_KEY, JSON.stringify(user))
}

export function clearSession() {
  localStorage.removeItem(TK_KEY)
  localStorage.removeItem(RK_KEY)
  localStorage.removeItem(USER_KEY)
}

export function getCachedUser(): ConsoleUser | null {
  const raw = localStorage.getItem(USER_KEY)
  if (!raw) return null
  try {
    return JSON.parse(raw) as ConsoleUser
  } catch {
    return null
  }
}

/** access 或 refresh 任一存在即视为有会话 */
export function hasSession(): boolean {
  return !!(getToken() || getRenew())
}

/** 解析 JWT payload（不验签，仅读 exp） */
export function accessExpiresAtMs(token: string | null = getToken()): number | null {
  if (!token) return null
  const parts = token.split('.')
  if (parts.length < 2) return null
  try {
    const json = atob(parts[1].replace(/-/g, '+').replace(/_/g, '/'))
    const payload = JSON.parse(json) as { exp?: number; typ?: string }
    if (typeof payload.exp !== 'number') return null
    return payload.exp * 1000
  } catch {
    return null
  }
}

/**
 * access 缺失、已过期或即将过期（默认 60s 内）时需要用 refresh 换票。
 */
export function shouldRefreshAccess(skewSec = 60): boolean {
  const token = getToken()
  if (!token) return !!getRenew()
  const exp = accessExpiresAtMs(token)
  if (exp == null) return !!getRenew()
  return Date.now() >= exp - skewSec * 1000
}

export function loginPath(): string {
  const base = (import.meta.env.BASE_URL || '/').replace(/\/$/, '')
  return `${base}/login` || '/login'
}

export function redirectToLogin() {
  if (typeof window === 'undefined') return
  const path = loginPath()
  if (window.location.pathname.replace(/\/$/, '') === path.replace(/\/$/, '')) return
  window.location.assign(path)
}
