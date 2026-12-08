import { App, Button, Input, Modal, Space, Typography } from 'antd'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ApiError, api } from '@/lib/api'
import { complianceCopy } from '@/lib/compliance-copy'

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  onAcknowledged?: () => void
}

export function ComplianceAckDialog({ open, onOpenChange, onAcknowledged }: Props) {
  const { message } = App.useApp()
  const [segments, setSegments] = useState(['', '', '', ''])
  const [submitting, setSubmitting] = useState(false)
  const composing = useRef([false, false, false, false])
  const inputRefs = useRef<Array<HTMLInputElement | null>>([null, null, null, null])

  useEffect(() => {
    if (open) {
      setSegments(['', '', '', ''])
      setTimeout(() => inputRefs.current[0]?.focus(), 50)
    }
  }, [open])

  const allValid = useMemo(
    () => complianceCopy.expected.every((exp, i) => segments[i] === exp),
    [segments],
  )

  function blockPaste() {
    message.warning(complianceCopy.pasteBlocked)
  }

  function onSegChange(idx: number, value: string) {
    if (!composing.current[idx] && value.length - (segments[idx]?.length || 0) > 1) {
      message.warning(complianceCopy.pasteBlocked)
      return
    }
    setSegments((prev) => {
      const next = [...prev]
      next[idx] = value
      return next
    })
  }

  async function handleSubmit() {
    if (!allValid || submitting) return
    setSubmitting(true)
    try {
      await api.complianceAcknowledge({
        segment1: segments[0],
        segment2: segments[1],
        segment3: segments[2] + segments[3],
      })
      message.success('合规声明已确认，感谢您的合规承诺')
      onOpenChange(false)
      onAcknowledged?.()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'text_mismatch') {
        message.error('确认文字输入有误，请检查后重试')
      } else {
        message.error('提交失败，请稍后重试')
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Modal
      open={open}
      title={complianceCopy.title}
      width={Math.min(960, typeof window !== 'undefined' ? window.innerWidth * 0.92 : 960)}
      maskClosable={false}
      keyboard={false}
      closable={false}
      onCancel={() => onOpenChange(false)}
      footer={
        <Space>
          <Button disabled={submitting} onClick={() => onOpenChange(false)}>
            {complianceCopy.cancel}
          </Button>
          <Button type="primary" disabled={!allValid || submitting} loading={submitting} onClick={() => void handleSubmit()}>
            {complianceCopy.submit}
          </Button>
        </Space>
      }
    >
      <Typography.Paragraph type="secondary" style={{ marginBottom: 12 }}>
        {complianceCopy.intro}
      </Typography.Paragraph>

      <div
        style={{
          maxHeight: 320,
          overflowY: 'auto',
          border: '1px solid #e5e7eb',
          borderRadius: 8,
          background: '#f8fafc',
          padding: 16,
          marginBottom: 16,
        }}
      >
        {complianceCopy.sections.map((sec) => (
          <div key={sec.title} style={{ marginBottom: 12 }}>
            <Typography.Text strong>{sec.title}</Typography.Text>
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
              {sec.body}
            </Typography.Paragraph>
          </div>
        ))}
      </div>

      <Typography.Text strong>{complianceCopy.confirmLabel}</Typography.Text>
      <div
        style={{
          marginTop: 8,
          marginBottom: 10,
          borderRadius: 8,
          border: '1px solid #fde68a',
          background: '#fffbeb',
          padding: '10px 14px',
          color: '#92400e',
          userSelect: 'none',
          lineHeight: 1.6,
        }}
        onCopy={(e) => e.preventDefault()}
        onCut={(e) => e.preventDefault()}
        onContextMenu={(e) => e.preventDefault()}
      >
        {complianceCopy.confirmFull}
      </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 4 }}>
        {complianceCopy.expected.map((_, idx) => (
          <span key={idx} style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
            <Input
              ref={(el) => {
                inputRefs.current[idx] = el?.input ?? null
              }}
              value={segments[idx]}
              maxLength={complianceCopy.maxLengths[idx]}
              placeholder={`（${complianceCopy.maxLengths[idx]}字）`}
              autoComplete="off"
              spellCheck={false}
              style={{
                width: idx === 0 ? 220 : idx === 3 ? 240 : 150,
                borderColor:
                  segments[idx] === complianceCopy.expected[idx]
                    ? '#22c55e'
                    : segments[idx] && !complianceCopy.expected[idx].startsWith(segments[idx])
                      ? '#ef4444'
                      : undefined,
              }}
              onPaste={(e) => {
                e.preventDefault()
                blockPaste()
              }}
              onDrop={(e) => {
                e.preventDefault()
                blockPaste()
              }}
              onContextMenu={(e) => e.preventDefault()}
              onCompositionStart={() => {
                composing.current[idx] = true
              }}
              onCompositionEnd={(e) => {
                composing.current[idx] = false
                onSegChange(idx, (e.target as HTMLInputElement).value)
              }}
              onChange={(e) => onSegChange(idx, e.target.value)}
            />
            {idx < 3 ? (
              <Typography.Text type="secondary">{idx === 2 ? '、' : '，'}</Typography.Text>
            ) : null}
          </span>
        ))}
      </div>
      <Typography.Paragraph type="secondary" style={{ marginTop: 8, marginBottom: 0, fontSize: 12 }}>
        {complianceCopy.punctuationHint}
      </Typography.Paragraph>
    </Modal>
  )
}
