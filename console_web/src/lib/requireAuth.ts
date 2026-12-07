import { redirect } from '@tanstack/react-router'
import { ensureAuth } from './api'
import { getToken, hasSession } from './auth'

/** 路由守卫：有会话则尽量刷新双 token；否则去登录页 */
export async function requireAuth() {
  if (!hasSession()) {
    throw redirect({ to: '/login' })
  }
  const ok = await ensureAuth()
  if (!ok || !getToken()) {
    throw redirect({ to: '/login' })
  }
}
