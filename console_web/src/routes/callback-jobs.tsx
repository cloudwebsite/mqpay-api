import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Shell } from '@/components/Shell'
import { ApiError, api, type NotifyJobItem } from '@/lib/api'
import { shortTime } from '@/lib/format'
import { requireAuth } from '@/lib/requireAuth'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

export const Route = createFileRoute('/callback-jobs')({
  beforeLoad: () => requireAuth(),
  component: CallbackJobsPage,
})

function statusBadge(status: string) {
  if (status === 'done') return <Badge variant="secondary">成功</Badge>
  if (status === 'pending') return <Badge>待重试</Badge>
  if (status === 'failed') return <Badge variant="destructive">失败</Badge>
  return <Badge variant="outline">{status}</Badge>
}

function CallbackJobsPage() {
  const [status, setStatus] = useState('failed')
  const [items, setItems] = useState<NotifyJobItem[]>([])
  const [busy, setBusy] = useState(false)

  async function load(nextStatus = status) {
    setBusy(true)
    try {
      const res = await api.notifyJobs({ status: nextStatus === 'all' ? '' : nextStatus })
      setItems(res.items)
    } catch {
      toast.error('加载回调任务失败')
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    void load()
  }, [])

  async function replay(id: string) {
    try {
      await api.replayNotifyJob(id)
      toast.success('已触发重试')
      await load()
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : '重试失败')
    }
  }

  return (
    <Shell>
      <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="font-display text-2xl font-bold tracking-tight sm:text-3xl">回调任务</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            商户异步通知失败或待重试的任务；可手动补发
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Select
            value={status}
            onValueChange={(v) => {
              setStatus(v)
              void load(v)
            }}
          >
            <SelectTrigger className="w-36">
              <SelectValue placeholder="状态" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="failed">失败</SelectItem>
              <SelectItem value="pending">待重试</SelectItem>
              <SelectItem value="done">成功</SelectItem>
              <SelectItem value="all">全部</SelectItem>
            </SelectContent>
          </Select>
          <Button variant="outline" disabled={busy} onClick={() => void load()}>
            刷新
          </Button>
        </div>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">任务列表</CardTitle>
        </CardHeader>
        <CardContent className="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>商户单号</TableHead>
                <TableHead>状态</TableHead>
                <TableHead>尝试</TableHead>
                <TableHead>下次重试</TableHead>
                <TableHead>最近错误</TableHead>
                <TableHead>更新时间</TableHead>
                <TableHead className="w-24">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7} className="py-10 text-center text-muted-foreground">
                    {busy ? '加载中…' : '暂无回调任务'}
                  </TableCell>
                </TableRow>
              ) : (
                items.map((j) => (
                  <TableRow key={j.id}>
                    <TableCell className="font-mono text-xs">{j.out_trade_no || j.order_id}</TableCell>
                    <TableCell>{statusBadge(j.status)}</TableCell>
                    <TableCell className="tabular-nums">
                      {j.attempts}/{j.max_attempts}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {j.next_retry_at ? shortTime(j.next_retry_at) : '—'}
                    </TableCell>
                    <TableCell className="max-w-[16rem] truncate text-xs text-muted-foreground" title={j.last_error}>
                      {j.last_error || '—'}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">{shortTime(j.updated_at)}</TableCell>
                    <TableCell>
                      <Button size="sm" variant="outline" onClick={() => void replay(j.id)}>
                        补通知
                      </Button>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </Shell>
  )
}
