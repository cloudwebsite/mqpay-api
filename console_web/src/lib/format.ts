export function yuanFromCents(cents: number | null | undefined): string {
  const n = Number(cents ?? 0)
  return (n / 100).toFixed(2)
}

export function feeLabel(bps: number | null | undefined): string {
  const n = Number(bps ?? 0)
  return `${(n / 100).toFixed(2)}%`
}

/** 统一展示：YYYY-MM-DD HH:mm:ss */
export function shortTime(v: string | null | undefined): string {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return v
  const pad = (n: number) => String(n).padStart(2, '0')
  return (
    `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ` +
    `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
  )
}
