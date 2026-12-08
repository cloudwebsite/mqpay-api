const SCRIPT_URL = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'

type TurnstileAPI = {
  render: (
    container: string | HTMLElement,
    params: {
      sitekey: string
      theme?: 'light' | 'dark' | 'auto'
      size?: 'normal' | 'compact' | 'flexible'
      callback?: (token: string) => void
      'error-callback'?: () => void
      'expired-callback'?: () => void
    },
  ) => string
  reset: (widgetId?: string) => void
  remove: (widgetId?: string) => void
  getResponse: (widgetId?: string) => string | undefined
}

declare global {
  interface Window {
    turnstile?: TurnstileAPI
  }
}

let loading: Promise<void> | null = null

function loadScript(): Promise<void> {
  if (typeof window === 'undefined') return Promise.reject(new Error('no window'))
  if (window.turnstile) return Promise.resolve()
  if (loading) return loading

  loading = new Promise<void>((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>('script[data-mqpay-turnstile]')
    if (existing) {
      existing.addEventListener('load', () => resolve())
      existing.addEventListener('error', () => {
        loading = null
        reject(new Error('Turnstile 脚本加载失败'))
      })
      if (window.turnstile) resolve()
      return
    }
    const s = document.createElement('script')
    s.src = SCRIPT_URL
    s.async = true
    s.defer = true
    s.dataset.mqpayTurnstile = '1'
    s.onload = () => resolve()
    s.onerror = () => {
      loading = null
      reject(new Error('Turnstile 脚本加载失败，请检查网络或域名是否已加入 Cloudflare 主机名'))
    }
    document.head.appendChild(s)
  })

  return loading
}

export type TurnstileSession = {
  /** 返回当前 token；若尚未完成挑战则等待用户操作 */
  getToken: () => Promise<string>
  reset: () => void
  destroy: () => void
}

/**
 * 在容器内渲染显式 Turnstile widget，供注册发码前取 token。
 */
export async function createTurnstileSession(
  siteKey: string,
  container: HTMLElement,
): Promise<TurnstileSession> {
  await loadScript()
  if (!window.turnstile) {
    throw new Error('Turnstile 不可用')
  }

  let token = ''
  let waiters: Array<{ resolve: (t: string) => void; reject: (e: Error) => void }> = []
  let destroyed = false

  const settleWaiters = (err?: Error) => {
    const list = waiters
    waiters = []
    for (const w of list) {
      if (err) w.reject(err)
      else if (token) w.resolve(token)
      else w.reject(new Error('请完成人机验证'))
    }
  }

  const widgetId = window.turnstile.render(container, {
    sitekey: siteKey,
    theme: 'auto',
    size: 'flexible',
    callback: (t) => {
      token = t
      settleWaiters()
    },
    'error-callback': () => {
      token = ''
      settleWaiters(new Error('人机验证失败，请重试或检查域名白名单'))
    },
    'expired-callback': () => {
      token = ''
    },
  })

  return {
    getToken: () =>
      new Promise<string>((resolve, reject) => {
        if (destroyed) {
          reject(new Error('destroyed'))
          return
        }
        if (token) {
          resolve(token)
          return
        }
        waiters.push({ resolve, reject })
      }),
    reset: () => {
      token = ''
      try {
        window.turnstile?.reset(widgetId)
      } catch {
        /* ignore */
      }
    },
    destroy: () => {
      destroyed = true
      settleWaiters(new Error('destroyed'))
      try {
        window.turnstile?.remove(widgetId)
      } catch {
        /* ignore */
      }
    },
  }
}
