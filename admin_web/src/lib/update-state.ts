import type { UpdateStatus } from './api'

export const RESTART_WAIT_TIMEOUT = 5 * 60 * 1000

export const PHASE_TEXT: Record<string, string> = {
  idle: '空闲',
  checking: '检查更新中',
  downloading: '下载新版本中',
  applying: '应用更新中',
  restarting: '重启服务中',
  verifying: '新版本健康检查中',
  rolled_back: '已回滚上一版本',
  failed: '更新失败',
}

export const UPDATE_STEPS = [
  { key: 'downloading', label: '下载新版本' },
  { key: 'applying', label: '应用更新' },
  { key: 'restarting', label: '重启服务' },
] as const

export function isUpdatePending(st: UpdateStatus | null): boolean {
  if (!st) return false
  if (st.busy) return true
  if (st.phase === 'failed' || st.phase === 'rolled_back') return false
  return (
    ['checking', 'downloading', 'applying', 'restarting', 'verifying'].includes(st.phase) ||
    Boolean(st.target_version && st.target_version !== st.current_version)
  )
}

export function isUpdateComplete(st: UpdateStatus): boolean {
  return (
    !st.busy &&
    st.phase === 'idle' &&
    Boolean(st.target_version && st.current_version === st.target_version)
  )
}

export function isRestartConnectionError(err: unknown): boolean {
  if (!(err instanceof Error)) return false
  const status = (err as { status?: number }).status
  if (status && [502, 503, 504].includes(status)) return true
  // fetch 网络中断常见文案
  const msg = String(err.message || '')
  return /failed to fetch|network|aborted|timeout/i.test(msg) || status === 0
}

export function restartWaitExpired(start: number, now: number): boolean {
  return start > 0 && now - start >= RESTART_WAIT_TIMEOUT
}

export function sourceLabel(source?: string): string {
  if (!source) return '—'
  if (source === 'github') return 'GitHub 直连'
  if (source.startsWith('static:')) return `自建源 ${source.slice(7)}`
  return `加速镜像 ${source}`
}

export function supervisorLabel(kind?: string): { color: string; text: string } {
  switch (kind) {
    case 'docker':
      return { color: 'blue', text: 'Docker / 容器' }
    case 'none':
      return { color: 'gold', text: '裸进程（无管理器）' }
    case 'systemd':
      return { color: 'green', text: 'systemd' }
    case 'supervisord':
    case 'pm2':
      return { color: 'green', text: kind }
    default:
      return { color: 'default', text: kind || '未知' }
  }
}

export function stepIndexOf(st: UpdateStatus | null, connectionWaiting: boolean): number {
  const ph = st?.phase || ''
  const order = [...UPDATE_STEPS.map((s) => s.key), 'verifying']
  let idx = order.indexOf(ph)
  if (idx < 0 && st?.busy && (ph === 'checking' || !ph)) idx = 0
  const pct = st?.progress_percent || 0
  if (ph === 'downloading' && pct >= 100) {
    idx = Math.max(idx, order.indexOf('applying'))
  }
  if (connectionWaiting || ph === 'restarting' || ph === 'verifying') {
    idx = Math.max(idx, order.indexOf('restarting'))
  }
  if (ph === 'rolled_back') idx = order.indexOf('restarting')
  if (idx < 0) return -1
  return Math.min(idx, UPDATE_STEPS.length - 1)
}

export type StepState = 'done' | 'current' | 'todo' | 'error'

export function stepStateOf(
  i: number,
  st: UpdateStatus | null,
  updateDone: boolean,
  connectionWaiting: boolean,
): StepState {
  if (updateDone) return 'done'
  const idx = stepIndexOf(st, connectionWaiting)
  const ph = st?.phase
  if (ph === 'failed') {
    if (i === Math.max(idx, 0)) return 'error'
    return i < idx ? 'done' : 'todo'
  }
  if (ph === 'rolled_back') {
    const last = UPDATE_STEPS.length - 1
    if (i < last) return 'done'
    if (i === last) return 'error'
    return 'todo'
  }
  if (i < idx) return 'done'
  if (i === idx) return 'current'
  return 'todo'
}
