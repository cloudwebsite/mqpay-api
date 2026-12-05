import {
  Alert,
  App,
  Button,
  Card,
  Collapse,
  Input,
  Modal,
  Progress,
  Radio,
  Space,
  Tag,
  Typography,
} from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ApiError,
  api,
  type UpdateCheckResult,
  type UpdateSourceConfig,
  type UpdateStatus,
} from '@/lib/api'
import {
  PHASE_TEXT,
  UPDATE_STEPS,
  isRestartConnectionError,
  isUpdateComplete,
  isUpdatePending,
  restartWaitExpired,
  sourceLabel,
  stepIndexOf,
  stepStateOf,
  supervisorLabel,
} from '@/lib/update-state'

const DEFAULT_SOURCE: UpdateSourceConfig = {
  mode: 'auto',
  repo: 'cloudwebsite/mqpay-api',
  accelerators: ['https://gh-proxy.com', 'https://ghfast.top', 'https://ghproxy.net'],
  static_base: '',
  channel: 'stable',
  supervisor: 'auto',
}

export function UpdatePanel() {
  const { message, modal } = App.useApp()
  const [status, setStatus] = useState<UpdateStatus | null>(null)
  const [checkResult, setCheckResult] = useState<UpdateCheckResult | null>(null)
  const [config, setConfig] = useState<UpdateSourceConfig | null>(null)
  const [accelsText, setAccelsText] = useState('')
  const [checking, setChecking] = useState(false)
  const [savingConfig, setSavingConfig] = useState(false)
  const [statusError, setStatusError] = useState('')
  const [connectionWaiting, setConnectionWaiting] = useState(false)
  const [pollingStopped, setPollingStopped] = useState(false)
  const [updateDone, setUpdateDone] = useState(false)
  const [showModal, setShowModal] = useState(false)
  const [modalStage, setModalStage] = useState<'confirm' | 'progress'>('confirm')
  const [dlPeak, setDlPeak] = useState(0)

  const waitingRestart = useRef(false)
  const waitStart = useRef(0)
  const disposed = useRef(false)
  const autoChecked = useRef(false)
  const rolledBackNotified = useRef(false)
  const pollTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const reloadTimer = useRef<ReturnType<typeof setTimeout> | null>(null)

  const phaseText = PHASE_TEXT[status?.phase || 'idle'] || status?.phase || '—'
  const inFlight = Boolean(
    status?.phase &&
      ['checking', 'downloading', 'applying', 'restarting', 'verifying'].includes(status.phase),
  )
  const supervisor = supervisorLabel(status?.supervisor)
  const dlPercent = useMemo(() => {
    if (status?.phase !== 'downloading') return undefined
    return Math.max(dlPeak, status.progress_percent || 0)
  }, [status?.phase, status?.progress_percent, dlPeak])

  const stepIdx = stepIndexOf(status, connectionWaiting)

  const stopWaitingIfExpired = useCallback(() => {
    if (!waitingRestart.current || !restartWaitExpired(waitStart.current, Date.now())) return false
    waitingRestart.current = false
    setConnectionWaiting(false)
    setPollingStopped(true)
    const tip = '等待服务恢复已超过 5 分钟，请检查服务状态后点击重新连接。'
    setStatusError(tip)
    message.error(tip)
    return true
  }, [message])

  const enterWaitIfNeeded = useCallback((st: UpdateStatus | null) => {
    if (!st || waitingRestart.current || updateDone || pollingStopped || disposed.current) return
    if (isUpdatePending(st) && (st.busy || st.phase !== 'checking')) {
      waitingRestart.current = true
      setPollingStopped(false)
      setStatusError('')
      waitStart.current = ['restarting', 'verifying'].includes(st.phase) ? Date.now() : 0
      setModalStage('progress')
      setShowModal(true)
    }
  }, [pollingStopped, updateDone])

  const schedulePoll = useCallback(
    (fn: () => void) => {
      if (disposed.current || pollingStopped || updateDone) return
      if (pollTimer.current) clearTimeout(pollTimer.current)
      const interval = waitingRestart.current ? 2000 : inFlight ? 1500 : 8000
      pollTimer.current = setTimeout(fn, interval)
    },
    [inFlight, pollingStopped, updateDone],
  )

  const refreshStatus = useCallback(async () => {
    if (disposed.current || pollingStopped || updateDone || stopWaitingIfExpired()) return
    try {
      const data = await api.updateStatus()
      if (disposed.current || pollingStopped || updateDone) return
      setStatus(data)
      setStatusError('')
      setConnectionWaiting(false)
      if (data.phase === 'downloading') {
        setDlPeak((peak) => Math.max(peak, data.progress_percent || 0))
      }
      enterWaitIfNeeded(data)
      if (data.phase === 'failed' || data.phase === 'rolled_back') {
        waitingRestart.current = false
        waitStart.current = 0
        setConnectionWaiting(false)
      }
      if (data.phase === 'rolled_back') {
        setModalStage('progress')
        setShowModal(true)
        if (!rolledBackNotified.current) {
          rolledBackNotified.current = true
          const why = (data.error_message || '').trim()
          message.warning(
            why
              ? `已回滚到 ${data.current_version || '上一版'}：${why}`
              : `新版本未能就绪，已回滚到 ${data.current_version || '上一版'}`,
          )
        }
      }
      if (waitingRestart.current) {
        if (isUpdateComplete(data)) {
          waitingRestart.current = false
          waitStart.current = 0
          setUpdateDone(true)
          const from = data.prev_version || '旧版本'
          message.success(`更新完成：${from} → ${data.current_version}`)
          reloadTimer.current = setTimeout(() => window.location.reload(), 3000)
          return
        }
        if (['restarting', 'verifying'].includes(data.phase)) {
          if (!waitStart.current) waitStart.current = Date.now()
        } else {
          waitStart.current = 0
        }
        if (stopWaitingIfExpired()) return
      }
    } catch (e) {
      if (disposed.current || pollingStopped || updateDone) return
      if (waitingRestart.current && isRestartConnectionError(e)) {
        if (!waitStart.current) waitStart.current = Date.now()
        setConnectionWaiting(true)
        if (stopWaitingIfExpired()) return
      } else {
        const tip =
          e instanceof ApiError
            ? e.detail || `HTTP ${e.status}`
            : String((e as Error)?.message || e)
        setStatusError(tip)
        waitingRestart.current = false
        setConnectionWaiting(false)
        setPollingStopped(true)
        return
      }
    }
    schedulePoll(() => {
      void refreshStatus()
    })
  }, [
    enterWaitIfNeeded,
    message,
    pollingStopped,
    schedulePoll,
    stopWaitingIfExpired,
    updateDone,
  ])

  const reconnectStatus = async () => {
    setPollingStopped(false)
    setStatusError('')
    waitStart.current = 0
    enterWaitIfNeeded(status)
    await refreshStatus()
  }

  const loadConfig = async () => {
    try {
      const cfg = await api.updateSourceConfig()
      setConfig({ ...DEFAULT_SOURCE, ...cfg })
      setAccelsText((cfg.accelerators || DEFAULT_SOURCE.accelerators || []).join('\n'))
    } catch {
      setConfig({ ...DEFAULT_SOURCE })
      setAccelsText((DEFAULT_SOURCE.accelerators || []).join('\n'))
    }
  }

  const doCheck = async (silent = false) => {
    if (checking || waitingRestart.current || updateDone || isUpdatePending(status)) return
    setChecking(true)
    try {
      const data = await api.updateCheck()
      const st = await api.updateStatus()
      setStatus(st)
      enterWaitIfNeeded(st)
      if (statusError || waitingRestart.current || updateDone || isUpdatePending(st)) return
      setCheckResult(data)
      if (data.has_update) {
        setModalStage('confirm')
        setShowModal(true)
      } else if (!silent) {
        message.success(`已是最新版本 ${data.current_version}`)
      }
    } catch (e) {
      if (!silent) {
        message.error(e instanceof ApiError ? e.message : '检查更新失败')
      }
      try {
        setStatus(await api.updateStatus())
      } catch {
        /* ignore */
      }
    } finally {
      setChecking(false)
    }
  }

  const doApply = async () => {
    setUpdateDone(false)
    setDlPeak(0)
    setModalStage('progress')
    try {
      const data = await api.updateApply()
      setStatus(data)
      waitingRestart.current = false
      setPollingStopped(false)
      setStatusError('')
      enterWaitIfNeeded(data)
      if (pollTimer.current) clearTimeout(pollTimer.current)
      void refreshStatus()
    } catch (e) {
      setShowModal(false)
      message.error(e instanceof ApiError ? e.message : '触发更新失败')
    }
  }

  const doRollback = () => {
    if (!status?.rollback_ready) {
      message.info('没有可回滚的上一版本（mqpay-api.prev）')
      return
    }
    modal.confirm({
      title: '回滚上一版',
      content: '将回滚到 mqpay-api.prev 并重启服务，确认继续？',
      okText: '回滚',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          const data = await api.updateRollback()
          setStatus(data)
          waitingRestart.current = true
          setPollingStopped(false)
          setStatusError('')
          waitStart.current = Date.now()
          setModalStage('progress')
          setShowModal(true)
          message.info('已回滚，等待服务重启…')
          if (pollTimer.current) clearTimeout(pollTimer.current)
          void refreshStatus()
        } catch (e) {
          message.error(e instanceof ApiError ? e.message : '回滚失败')
        }
      },
    })
  }

  const saveConfig = async () => {
    if (!config) return
    const next: UpdateSourceConfig = {
      ...config,
      accelerators: accelsText
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean),
    }
    if (next.mode === 'static' && !next.static_base) {
      message.error('静态源模式必须填写基址')
      return
    }
    if (next.channel === 'beta' && next.mode === 'accel') {
      message.error('加速镜像不支持 beta 通道')
      return
    }
    setSavingConfig(true)
    try {
      const saved = await api.saveUpdateSourceConfig(next)
      setConfig({ ...DEFAULT_SOURCE, ...saved })
      message.success('更新源配置已保存')
      setStatus(await api.updateStatus())
    } catch (e) {
      message.error(e instanceof ApiError ? e.message : '保存失败')
    } finally {
      setSavingConfig(false)
    }
  }

  useEffect(() => {
    disposed.current = false
    void (async () => {
      await loadConfig()
      if (disposed.current) return
      try {
        const st = await api.updateStatus()
        if (disposed.current) return
        setStatus(st)
        setStatusError('')
        enterWaitIfNeeded(st)
        schedulePoll(() => {
          void refreshStatus()
        })
        if (!autoChecked.current && !waitingRestart.current && !isUpdatePending(st)) {
          autoChecked.current = true
          void doCheck(true)
        }
      } catch (e) {
        setStatusError(e instanceof ApiError ? e.message : String(e))
      }
    })()
    return () => {
      disposed.current = true
      if (pollTimer.current) clearTimeout(pollTimer.current)
      if (reloadTimer.current) clearTimeout(reloadTimer.current)
    }
    // 仅挂载时跑一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (status?.phase === 'restarting') enterWaitIfNeeded(status)
  }, [enterWaitIfNeeded, status])

  return (
    <div className="space-y-3">
      <Card size="small" title="系统更新" extra={
        <Space size={8} wrap>
          <Tag color={supervisor.color}>{supervisor.text}</Tag>
          <Tag>{`源：${sourceLabel(status?.source)}`}</Tag>
        </Space>
      }>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Stat label="当前版本" value={status?.current_version || '—'} />
          <Stat
            label="最新版本"
            value={
              <Space size={6}>
                <span>{status?.latest_version || '—'}</span>
                {status?.has_update ? <Tag color="success">有新版</Tag> : null}
              </Space>
            }
          />
          <Stat
            label="状态"
            value={
              <Tag color={status?.phase === 'failed' ? 'error' : inFlight ? 'processing' : 'default'}>
                {phaseText}
              </Tag>
            }
          />
          <Stat
            label="操作"
            value={
              <Space size={8} wrap>
                <Button
                  size="small"
                  type="primary"
                  loading={checking}
                  disabled={inFlight || waitingRestart.current}
                  onClick={() => void doCheck()}
                >
                  检查更新
                </Button>
                <Button
                  size="small"
                  disabled={inFlight || !status?.rollback_ready}
                  onClick={doRollback}
                >
                  回滚上一版
                </Button>
              </Space>
            }
          />
        </div>

        {statusError ? (
          <Alert
            className="mt-3"
            type="error"
            showIcon
            message={`状态获取失败（${statusError}）`}
            action={
              <Button size="small" onClick={() => void reconnectStatus()}>
                重新连接
              </Button>
            }
            description="请确认登录态与管理员权限；5xx/网络错误多为服务重启或反代未就绪。"
          />
        ) : null}

        {status?.supervisor === 'none' ? (
          <Alert
            className="mt-3"
            type="warning"
            showIcon
            message="当前为裸进程运行"
            description="更新可执行，但新版本起不来时没有进程管理器自动拉起。建议用 systemd 或宝塔进程守护部署。"
          />
        ) : null}

        {status?.phase === 'failed' ? (
          <Alert
            className="mt-3"
            type="error"
            showIcon
            message="更新失败"
            description={status.error_message || '请查看服务日志后重试或回滚。'}
          />
        ) : null}

        {inFlight ? (
          <div style={{ marginTop: 12, padding: 12, borderRadius: 6, background: 'rgba(0,0,0,0.04)' }}>
            <div style={{ marginBottom: 8, fontSize: 13, fontWeight: 500 }}>{phaseText}</div>
            <Progress
              percent={dlPercent ?? 100}
              status="active"
              showInfo={dlPercent !== undefined}
            />
            {!pollingStopped &&
            (connectionWaiting || status?.phase === 'restarting' || status?.phase === 'verifying') ? (
              <Typography.Text type="secondary" style={{ display: 'block', marginTop: 8, fontSize: 12 }}>
                服务正在重启，请稍候。连接恢复并确认新版本就绪后本页会自动刷新。
              </Typography.Text>
            ) : null}
          </div>
        ) : null}

        {checkResult?.has_update ? (
          <Button
            className="mt-3"
            type="link"
            size="small"
            onClick={() => {
              setModalStage('confirm')
              setShowModal(true)
            }}
          >
            查看更新说明（{checkResult.current_version} → {checkResult.latest_version}）
          </Button>
        ) : null}
      </Card>

      <Collapse
        items={[
          {
            key: 'source',
            label: '更新源配置（大陆服务器默认 auto 即可）',
            children: config ? (
              <div className="space-y-4">
                <Field label="源模式">
                  <Radio.Group
                    value={config.mode}
                    optionType="button"
                    buttonStyle="solid"
                    options={[
                      { label: 'auto 自动', value: 'auto' },
                      { label: 'GitHub 直连', value: 'github' },
                      { label: '加速镜像', value: 'accel' },
                      { label: '自建静态源', value: 'static' },
                    ]}
                    onChange={(e) => setConfig({ ...config, mode: e.target.value })}
                  />
                </Field>
                {config.mode === 'github' || config.mode === 'accel' ? (
                  <Field label="发行仓库">
                    <Input
                      value={config.repo}
                      style={{ maxWidth: 360 }}
                      placeholder="owner/repo"
                      onChange={(e) => setConfig({ ...config, repo: e.target.value })}
                    />
                  </Field>
                ) : null}
                {config.mode === 'accel' || config.mode === 'auto' ? (
                  <Field label="加速镜像列表（一行一个）">
                    <Input.TextArea
                      rows={3}
                      value={accelsText}
                      style={{ maxWidth: 480 }}
                      placeholder={'https://gh-proxy.com\nhttps://ghfast.top'}
                      onChange={(e) => setAccelsText(e.target.value)}
                    />
                  </Field>
                ) : null}
                {config.mode === 'static' ? (
                  <Field label="静态源基址">
                    <Input
                      value={config.static_base}
                      style={{ maxWidth: 480 }}
                      placeholder="https://cdn.example.com/mqpay"
                      onChange={(e) => setConfig({ ...config, static_base: e.target.value })}
                    />
                  </Field>
                ) : null}
                <Field label="进程管理器（探测不准时手动指定，决定重启分流）">
                  <Radio.Group
                    value={config.supervisor || 'auto'}
                    optionType="button"
                    options={[
                      { label: 'auto 探测', value: 'auto' },
                      { label: 'systemd', value: 'systemd' },
                      { label: 'supervisord', value: 'supervisord' },
                      { label: '裸跑', value: 'none' },
                    ]}
                    onChange={(e) => setConfig({ ...config, supervisor: e.target.value })}
                  />
                </Field>
                <Field label="更新通道">
                  <Radio.Group
                    value={config.channel}
                    optionType="button"
                    options={[
                      { label: 'stable 稳定', value: 'stable' },
                      { label: 'beta 尝鲜', value: 'beta', disabled: config.mode === 'accel' },
                    ]}
                    onChange={(e) => setConfig({ ...config, channel: e.target.value })}
                  />
                </Field>
                <Button type="primary" size="small" loading={savingConfig} onClick={() => void saveConfig()}>
                  保存配置
                </Button>
              </div>
            ) : (
              <Typography.Text type="secondary">加载中…</Typography.Text>
            ),
          },
        ]}
      />

      <Modal
        open={showModal}
        title={
          modalStage === 'confirm' ? '发现新版本' : updateDone ? '更新完成' : '正在更新'
        }
        width={640}
        maskClosable={false}
        keyboard={false}
        onCancel={() => setShowModal(false)}
        footer={
          modalStage === 'confirm' ? (
            <Space>
              <Button onClick={() => setShowModal(false)}>取消</Button>
              <Button type="primary" disabled={inFlight} onClick={() => void doApply()}>
                立即更新
              </Button>
            </Space>
          ) : (
            <Typography.Text type="secondary" className="text-xs">
              在线更新进行中
            </Typography.Text>
          )
        }
      >
        {modalStage === 'confirm' ? (
          <div className="space-y-3">
            <Space wrap>
              <Tag>{checkResult?.current_version}</Tag>
              <span>→</span>
              <Tag color="success">{checkResult?.latest_version}</Tag>
              <Tag>
                {checkResult?.channel} · {sourceLabel(checkResult?.source || status?.source)}
              </Tag>
            </Space>
            <Changelog notes={checkResult?.notes} history={checkResult?.history} latest={checkResult?.latest_version} />
          </div>
        ) : (
          <div className="space-y-3">
            {updateDone ? (
              <div className="py-2 text-center">
                <div className="mb-2 text-lg font-semibold text-green-600">✓ 更新完成</div>
                <Space>
                  <Tag>{status?.prev_version || '旧版本'}</Tag>
                  <span>→</span>
                  <Tag color="success">{status?.current_version}</Tag>
                </Space>
                <Typography.Text type="secondary" className="mt-2 block text-xs">
                  页面将在 3 秒后自动刷新…
                </Typography.Text>
              </div>
            ) : null}

            {status?.phase === 'rolled_back' ? (
              <Alert
                type="warning"
                showIcon
                message="已自动回滚到上一版本"
                description={status.error_message || '新版本未能就绪。'}
                action={
                  <Button size="small" onClick={() => setShowModal(false)}>
                    关闭
                  </Button>
                }
              />
            ) : null}

            <div className="flex justify-between gap-2 pt-1">
              {UPDATE_STEPS.map((s, i) => {
                const state = stepStateOf(i, status, updateDone, connectionWaiting)
                const active = i === stepIdx && state === 'current'
                return (
                  <div key={s.key} className="flex min-w-0 flex-1 flex-col items-center gap-1.5">
                    <div
                      className={[
                        'flex h-9 w-9 items-center justify-center rounded-full border text-xs',
                        state === 'done' ? 'border-green-500 bg-green-50 text-green-600' : '',
                        state === 'current' ? 'border-blue-500 bg-blue-50 text-blue-600' : '',
                        state === 'error' ? 'border-red-500 bg-red-50 text-red-600' : '',
                        state === 'todo' ? 'border-border text-muted-foreground' : '',
                      ].join(' ')}
                    >
                      {state === 'done'
                        ? '✓'
                        : state === 'error'
                          ? '✕'
                          : active && s.key === 'downloading'
                            ? `${dlPercent ?? 0}%`
                            : i + 1}
                    </div>
                    <div className={`text-xs ${active ? 'font-medium' : 'opacity-70'}`}>{s.label}</div>
                  </div>
                )
              })}
            </div>

            {status?.phase === 'downloading' ? (
              <Progress percent={dlPercent || 0} status="active" showInfo={false} size="small" />
            ) : null}

            {!updateDone && status?.phase !== 'rolled_back' ? (
              <div className="text-center text-xs text-muted-foreground">
                {pollingStopped && statusError ? (
                  <div>
                    {statusError}
                    <div className="mt-2">
                      <Button size="small" onClick={() => void reconnectStatus()}>
                        重新连接
                      </Button>
                    </div>
                  </div>
                ) : connectionWaiting ||
                  status?.phase === 'restarting' ||
                  status?.phase === 'verifying' ? (
                  '服务正在重启，请稍候。确认新版本就绪后本页会自动刷新。'
                ) : status?.phase === 'failed' ? (
                  <div>
                    更新失败：{status.error_message}
                    <div className="mt-2 flex justify-center gap-2">
                      <Button size="small" onClick={() => void doApply()}>
                        重试
                      </Button>
                      {status.rollback_ready ? (
                        <Button size="small" danger onClick={doRollback}>
                          回滚
                        </Button>
                      ) : null}
                      <Button size="small" onClick={() => setShowModal(false)}>
                        关闭
                      </Button>
                    </div>
                  </div>
                ) : status?.phase === 'applying' ? (
                  '正在应用更新（替换二进制）…'
                ) : (
                  '更新任务正在执行，请等待结果。'
                )}
              </div>
            ) : null}
          </div>
        )}
      </Modal>
    </div>
  )
}

function Stat({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div>
      <div style={{ marginBottom: 4, fontSize: 12, opacity: 0.6 }}>{label}</div>
      <div style={{ fontSize: 15, fontWeight: 500 }}>{value}</div>
    </div>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <div style={{ marginBottom: 6, fontSize: 13, opacity: 0.75 }}>{label}</div>
      {children}
    </div>
  )
}

function Changelog({
  notes,
  history,
  latest,
}: {
  notes?: string
  history?: Array<{ version: string; notes?: string; issued_at?: string }>
  latest?: string
}) {
  const sections =
    history && history.length > 0
      ? history
      : [{ version: latest || '最新', notes: notes || '', issued_at: '' }]
  return (
    <div className="max-h-[46vh] space-y-3 overflow-auto">
      {sections.map((s, idx) => (
        <div key={`${s.version}-${idx}`} className="rounded-md bg-muted/30 p-3">
          <Space className="mb-2">
            <Tag color={idx === 0 ? 'success' : 'default'}>
              {s.version}
              {idx === 0 ? '（最新）' : ''}
            </Tag>
            {s.issued_at ? (
              <Typography.Text type="secondary" className="text-xs">
                {s.issued_at}
              </Typography.Text>
            ) : null}
          </Space>
          <pre className="m-0 whitespace-pre-wrap text-[13px] leading-relaxed">
            {(s.notes || notes || '（本版本未提供变更记录）').trim()}
          </pre>
        </div>
      ))}
    </div>
  )
}
