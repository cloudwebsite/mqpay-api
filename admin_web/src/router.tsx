import { createRouter as createTanStackRouter } from '@tanstack/react-router'
import { routeTree } from './routeTree.gen'

/** 已知一级路由名：用于从 pathname 反推可热更新的挂载前缀 */
const ROUTE_LEAVES = new Set([
  'login',
  'settings',
  'orders',
  'orphans',
  'callback-jobs',
])

/** 从当前 URL 推断后台 basepath（兼容 /admin_xxx 与 /admin_xxx/settings）。 */
function detectAdminBasepath(): string {
  const raw = window.location.pathname.replace(/\/+$/, '')
  const parts = raw.split('/').filter(Boolean)
  if (parts.length === 0) return '/'
  if (ROUTE_LEAVES.has(parts[parts.length - 1])) {
    const base = '/' + parts.slice(0, -1).join('/')
    return base === '/' ? '/' : base
  }
  return '/' + parts.join('/')
}

const basepath = detectAdminBasepath()

export function getRouter() {
  const router = createTanStackRouter({
    routeTree,
    basepath,
    scrollRestoration: true,
    defaultPreload: 'intent',
    defaultPreloadStaleTime: 0,
  })

  return router
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof getRouter>
  }
}
