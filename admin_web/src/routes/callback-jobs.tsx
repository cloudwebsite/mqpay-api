import { createFileRoute, redirect } from '@tanstack/react-router'
import { RefreshCw, RotateCcw } from 'lucide-react'
import { App, Button, Card, Select, Space, Table, Tag, Typography } from 'antd'
import { useEffect, useState } from 'react'
import { AdminLayout } from '@/components/AdminLayout'
import { ApiError, api, type NotifyJobItem } from '@/lib/api'
import { getToken } from '@/lib/auth'
import { formatDateTime } from '@/lib/format'

const icon = { size: 14, strokeWidth: 2 }

export const Route = createFileRoute('/callback-jobs')({
  beforeLoad: () => {
    if (!getToken()) throw redirect({ to: '/login' })
  },
  component: CallbackJobsPage,
})

function statusTag(status: string) {
  if (status === 'failed') return <Tag color="error">失败</Tag>
  if (status === 'pending') return <Tag color="processing">待重试</Tag>
  if (status === 'done') return <Tag color="success">成功</Tag>
  return <Tag>{status}</Tag>
}

function CallbackJobsPage() {
  const { message } = App.useApp()
  const [status, setStatus] = useState('failed')
  const [items, setItems] = useState<NotifyJobItem[]>([])
  const [loading, setLoading] = useState(false)

  async function load(next = status) {
    setLoading(true)
    try {
      const res = await api.notifyJobs({ status: next === 'all' ? undefined : next })
      setItems(res.items)
    } catch (err) {
      message.error(err instanceof ApiError ? '加载失败' : '网络错误')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
  }, [])

  async function replay(id: string) {
    try {
      await api.replayNotifyJob(id)
      message.success('已触发重试')
      await load()
    } catch (err) {
      message.error(err instanceof ApiError ? err.message : '重试失败')
    }
  }

  return (
    <AdminLayout
      extra={
        <Space>
          <Select
            value={status}
            style={{ width: 120 }}
            options={[
              { value: 'failed', label: '失败' },
              { value: 'pending', label: '待重试' },
              { value: 'done', label: '成功' },
              { value: 'all', label: '全部' },
            ]}
            onChange={(v) => {
              setStatus(v)
              void load(v)
            }}
          />
          <Button icon={<RefreshCw {...icon} />} onClick={() => void load()}>
            刷新
          </Button>
        </Space>
      }
    >
      <Card styles={{ body: { padding: 0 } }}>
        <Table
          rowKey="id"
          size="middle"
          loading={loading}
          dataSource={items}
          scroll={{ x: 1100 }}
          pagination={{ pageSize: 20, showSizeChanger: true, style: { paddingInline: 16 } }}
          columns={[
            {
              title: '商户单号',
              dataIndex: 'out_trade_no',
              width: 200,
              render: (v: string, row: NotifyJobItem) => (
                <Typography.Text
                  copyable={{ text: v || row.order_id }}
                  style={{ fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace' }}
                >
                  {v || row.order_id}
                </Typography.Text>
              ),
            },
            {
              title: '用户',
              dataIndex: 'user_id',
              width: 180,
              render: (v: string) =>
                v ? (
                  <Typography.Text copyable={{ text: v }} style={{ fontFamily: 'ui-monospace, Menlo, monospace' }}>
                    {v}
                  </Typography.Text>
                ) : (
                  '-'
                ),
            },
            { title: '状态', dataIndex: 'status', width: 100, render: (v: string) => statusTag(v) },
            {
              title: '尝试',
              width: 90,
              render: (_: unknown, row: NotifyJobItem) => `${row.attempts}/${row.max_attempts}`,
            },
            {
              title: '最近错误',
              dataIndex: 'last_error',
              ellipsis: true,
              render: (v: string) => v || '—',
            },
            {
              title: '更新时间',
              dataIndex: 'updated_at',
              width: 170,
              render: (v: string) => formatDateTime(v),
            },
            {
              title: '操作',
              width: 110,
              fixed: 'right',
              render: (_: unknown, row: NotifyJobItem) => (
                <Button size="small" icon={<RotateCcw {...icon} />} onClick={() => void replay(row.id)}>
                  补通知
                </Button>
              ),
            },
          ]}
        />
      </Card>
    </AdminLayout>
  )
}
