import { Button, Modal, Typography } from 'antd'
import { ShieldAlert, ShieldCheck } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { api, type ComplianceStatus } from '@/lib/api'
import { complianceCopy } from '@/lib/compliance-copy'
import { ComplianceAckDialog } from './ComplianceAckDialog'

type Props = {
  /** 外部已拉取的状态；不传则自行请求 */
  status?: ComplianceStatus | null
  onStatusChange?: (st: ComplianceStatus) => void
  /** 未确认时点击是否打开签署弹窗（go-api 单一 Admin = 可签） */
  canAcknowledge?: boolean
}

function fmtDate(iso?: string, withTime = false) {
  if (!iso) return '-'
  try {
    const d = new Date(iso)
    return withTime ? d.toLocaleString() : d.toLocaleDateString()
  } catch {
    return iso
  }
}

/** 页头徽章：已确认可复看声明；待确认可点开签署。 */
export function ComplianceStatusBadge({
  status: statusProp,
  onStatusChange,
  canAcknowledge = true,
}: Props) {
  const [local, setLocal] = useState<ComplianceStatus | null>(null)
  const [reviewOpen, setReviewOpen] = useState(false)
  const [signOpen, setSignOpen] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const st = await api.complianceStatus()
      setLocal(st)
      onStatusChange?.(st)
    } catch {
      /* 静默 */
    }
  }, [onStatusChange])

  useEffect(() => {
    if (statusProp === undefined) void refresh()
  }, [statusProp, refresh])

  useEffect(() => {
    function onChanged() {
      if (statusProp === undefined) void refresh()
    }
    window.addEventListener('mqpay-compliance-status-changed', onChanged)
    return () => window.removeEventListener('mqpay-compliance-status-changed', onChanged)
  }, [statusProp, refresh])

  const status = statusProp === undefined ? local : statusProp
  const acknowledged = !!status?.acknowledged
  const mode = acknowledged ? 'acked' : 'pending'

  const tooltip = useMemo(() => {
    if (!acknowledged) return canAcknowledge ? complianceCopy.submit : complianceCopy.badge.pending
    return complianceCopy.badge.by(
      status?.acknowledged_by_username || '-',
      fmtDate(status?.acknowledged_at, true),
    )
  }, [acknowledged, canAcknowledge, status])

  if (!status) return null

  function onBadgeClick() {
    if (!acknowledged && canAcknowledge) {
      setSignOpen(true)
      return
    }
    setReviewOpen(true)
  }

  return (
    <>
      <button
        type="button"
        className={`compliance-status-badge ${mode === 'acked' ? 'is-acked' : 'is-pending'}`}
        title={tooltip}
        onClick={onBadgeClick}
      >
        {mode === 'acked' ? (
          <ShieldCheck size={14} strokeWidth={2} />
        ) : (
          <ShieldAlert size={14} strokeWidth={2} />
        )}
        <span>{mode === 'acked' ? complianceCopy.badge.acked : complianceCopy.badge.pending}</span>
      </button>

      <ComplianceAckDialog
        open={signOpen}
        onOpenChange={setSignOpen}
        onAcknowledged={() => {
          void refresh()
          window.dispatchEvent(new Event('mqpay-compliance-status-changed'))
        }}
      />

      <Modal
        open={reviewOpen}
        title={
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            {mode === 'acked' ? (
              <ShieldCheck size={18} strokeWidth={2} color="#059669" />
            ) : (
              <ShieldAlert size={18} strokeWidth={2} color="#d97706" />
            )}
            {mode === 'acked' ? complianceCopy.review.title : complianceCopy.title}
          </span>
        }
        width={Math.min(960, typeof window !== 'undefined' ? window.innerWidth * 0.92 : 960)}
        onCancel={() => setReviewOpen(false)}
        footer={
          <Button onClick={() => setReviewOpen(false)}>{complianceCopy.review.close}</Button>
        }
      >
        <Typography.Paragraph type="secondary" style={{ marginBottom: 14 }}>
          {mode === 'acked'
            ? complianceCopy.review.metadata(
                status.acknowledged_by_username || '-',
                fmtDate(status.acknowledged_at, true),
              )
            : complianceCopy.intro}
        </Typography.Paragraph>

        <div
          style={{
            maxHeight: 384,
            overflowY: 'auto',
            border: '1px solid #e2e8f0',
            borderRadius: 8,
            background: '#f8fafc',
            padding: 20,
            marginBottom: 16,
          }}
        >
          {complianceCopy.sections.map((sec) => (
            <div key={sec.title} style={{ marginBottom: 16 }}>
              <Typography.Text strong>{sec.title}</Typography.Text>
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 6 }}>
                {sec.body}
              </Typography.Paragraph>
            </div>
          ))}
        </div>

        {mode === 'acked' ? (
          <>
            <Typography.Text strong>{complianceCopy.review.ackedTextLabel}</Typography.Text>
            <div
              style={{
                marginTop: 8,
                borderRadius: 8,
                border: '1px solid #a7f3d0',
                background: '#ecfdf5',
                padding: '12px 16px',
                color: '#065f46',
                lineHeight: 1.6,
              }}
            >
              {complianceCopy.confirmFull}
            </div>
          </>
        ) : null}
      </Modal>

      <style>{`
        .compliance-status-badge {
          display: inline-flex;
          align-items: center;
          gap: 6px;
          padding: 4px 10px;
          border-radius: 999px;
          font-size: 12px;
          font-weight: 500;
          cursor: pointer;
          user-select: none;
          line-height: 1.4;
          transition: background 0.15s ease, border-color 0.15s ease;
        }
        .compliance-status-badge.is-acked {
          border: 1px solid #a7f3d0;
          background: #ecfdf5;
          color: #047857;
        }
        .compliance-status-badge.is-acked:hover {
          background: #d1fae5;
          border-color: #6ee7b7;
        }
        .compliance-status-badge.is-pending {
          border: 1px solid #fde68a;
          background: #fffbeb;
          color: #b45309;
        }
        .compliance-status-badge.is-pending:hover {
          background: #fef3c7;
          border-color: #fcd34d;
        }
      `}</style>
    </>
  )
}
