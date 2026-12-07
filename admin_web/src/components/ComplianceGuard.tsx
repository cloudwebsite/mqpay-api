import { Alert, Button } from 'antd'
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { api, type ComplianceStatus } from '@/lib/api'
import { ComplianceAckDialog } from './ComplianceAckDialog'

/** 登录后布局内挂载：未确认时提示并可打开强制确认弹窗。 */
export function ComplianceGuard({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<ComplianceStatus | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const st = await api.complianceStatus()
      setStatus(st)
      if (!st.acknowledged) setDialogOpen(true)
    } catch {
      /* 由接口门禁兜底 */
    }
  }, [])

  useEffect(() => {
    void refresh()
  }, [refresh])

  useEffect(() => {
    function onRequired() {
      setDialogOpen(true)
    }
    function onChanged() {
      void refresh()
    }
    window.addEventListener('mqpay-compliance-required', onRequired)
    window.addEventListener('mqpay-compliance-status-changed', onChanged)
    return () => {
      window.removeEventListener('mqpay-compliance-required', onRequired)
      window.removeEventListener('mqpay-compliance-status-changed', onChanged)
    }
  }, [refresh])

  return (
    <>
      {status && !status.acknowledged ? (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 16 }}
          message="合规声明待确认"
          description="支付与交易相关功能在首次启用前需阅读并确认合规使用声明。未确认前相关写操作将被拦截。"
          action={
            <Button size="small" type="primary" onClick={() => setDialogOpen(true)}>
              立即确认
            </Button>
          }
        />
      ) : null}
      {children}
      <ComplianceAckDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        onAcknowledged={() => {
          void refresh()
          window.dispatchEvent(new Event('mqpay-compliance-status-changed'))
        }}
      />
    </>
  )
}
