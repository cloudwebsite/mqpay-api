import { createFileRoute, redirect } from '@tanstack/react-router'
import {
  CreditCard,
  KeyRound,
  LayoutDashboard,
  Mail,
  MinusCircle,
  Plus,
  RefreshCw,
  ScanLine,
  ShieldCheck,
  Store,
  Upload,
  UsersRound,
} from 'lucide-react'
import {
  App,
  Button,
  Card,
  Col,
  Form,
  Input,
  InputNumber,
  Layout,
  Menu,
  Row,
  Select,
  Space,
  Switch,
  Tabs,
  Typography,
} from 'antd'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { AdminLayout } from '@/components/AdminLayout'
import { UpdatePanel } from '@/components/UpdatePanel'
import {
  ApiError,
  api,
  type AmountPattern,
  type AppMatchRules,
  type MatchTemplate,
  type RuntimeConfigPatch,
  type UserItem,
} from '@/lib/api'
import { getToken } from '@/lib/auth'
import { formatDateTime } from '@/lib/format'

const icon = { size: 14, strokeWidth: 2 }
const menuIcon = { size: 15, strokeWidth: 2 }

type SettingsTab =
  | 'account'
  | 'smtp'
  | 'web'
  | 'pay'
  | 'console'
  | 'turnstile'
  | 'pay_user'
  | 'match_rules'
  | 'update'

const TAB_META: Record<
  SettingsTab,
  { label: string; title: string; desc: string; icon: ReactNode }
> = {
  account: {
    label: '管理员账号',
    title: '管理员账号',
    desc: '修改当前登录管理员的密码。',
    icon: <KeyRound {...menuIcon} />,
  },
  smtp: {
    label: '邮件 SMTP',
    title: '邮件 SMTP',
    desc: '直连 SMTP 与 smtp-email-proxy 代理可同时配置；auto 优先代理，失败回退直连。',
    icon: <Mail {...menuIcon} />,
  },
  web: {
    label: '后台路径',
    title: '管理后台路径',
    desc: '自定义后台 URL 前缀；保存后立即生效，请用新地址打开（旧路径失效）。',
    icon: <LayoutDashboard {...menuIcon} />,
  },
  pay: {
    label: '支付参数',
    title: '支付参数',
    desc: '公网收银台地址与金额锁 TTL。',
    icon: <CreditCard {...menuIcon} />,
  },
  console: {
    label: '商户 Console',
    title: '商户 Console',
    desc: '默认费率、验证码有效期与是否开放自助注册。',
    icon: <UsersRound {...menuIcon} />,
  },
  turnstile: {
    label: '人机验证',
    title: 'Cloudflare Turnstile',
    desc: '注册发码人机验证；Site Key 与 Secret 同时配置后启用。域名需加入 Cloudflare 主机名。',
    icon: <ShieldCheck {...menuIcon} />,
  },
  pay_user: {
    label: '收款商户',
    title: '平台收款',
    desc: '指定收款商户；可选个人码匹配或支付宝当面付。',
    icon: <Store {...menuIcon} />,
  },
  match_rules: {
    label: '匹配规则',
    title: 'App 收款通知匹配规则',
    desc: 'App 会定期拉取；保存后绑定设备的 App 在下次刷新生效。',
    icon: <ScanLine {...menuIcon} />,
  },
  update: {
    label: '系统更新',
    title: '系统更新',
    desc: '检查已签名发行清单并更新本机 mqpay-api 二进制；失败可回滚上一版。',
    icon: <Upload {...menuIcon} />,
  },
}

export const Route = createFileRoute('/settings')({
  beforeLoad: () => {
    if (!getToken()) throw redirect({ to: '/login' })
  },
  component: SystemSettingsPage,
})

function SystemSettingsPage() {
  const { message } = App.useApp()
  const [tab, setTab] = useState<SettingsTab>('smtp')
  const [payForm] = Form.useForm()
  const [rulesForm] = Form.useForm()
  const [runtimeForm] = Form.useForm()
  const [passwordForm] = Form.useForm()
  /** 表单未编辑 templates，保存时原样回传避免被服务端默认覆盖 */
  const rulesTemplatesRef = useRef<MatchTemplate[] | undefined>(undefined)
  const [savingPassword, setSavingPassword] = useState(false)
  const [loading, setLoading] = useState(false)
  const [rulesLoading, setRulesLoading] = useState(false)
  const [runtimeLoading, setRuntimeLoading] = useState(false)
  const [savingPay, setSavingPay] = useState(false)
  const [savingRules, setSavingRules] = useState(false)
  const [savingRuntime, setSavingRuntime] = useState(false)
  const [hint, setHint] = useState('')
  const [rulesHint, setRulesHint] = useState('')
  const [runtimeHint, setRuntimeHint] = useState('')
  const [runtimeSource, setRuntimeSource] = useState('')
  const [passwordSet, setPasswordSet] = useState(false)
  const [smtpProxyKeySet, setSmtpProxyKeySet] = useState(false)
  const [turnstileSecretSet, setTurnstileSecretSet] = useState(false)
  const [alipayPrivateKeySet, setAlipayPrivateKeySet] = useState(false)
  const [payMode, setPayMode] = useState('merchant')
  const [alipayReady, setAlipayReady] = useState(false)
  const [ok, setOk] = useState(false)
  const [rulesMeta, setRulesMeta] = useState('')
  const [users, setUsers] = useState<UserItem[]>([])

  async function loadRuntime() {
    setRuntimeLoading(true)
    try {
      const res = await api.runtimeConfig()
      const c = res.config
      setRuntimeHint(res.hint)
      setRuntimeSource(c.source)
      setPasswordSet(c.smtp.password_set)
      setSmtpProxyKeySet(!!c.smtp.proxy_key_set)
      setTurnstileSecretSet(!!c.turnstile?.secret_set)
      runtimeForm.setFieldsValue({
        smtp_host: c.smtp.host,
        smtp_port: c.smtp.port || 587,
        smtp_user: c.smtp.user,
        smtp_from: c.smtp.from,
        smtp_dev_print: c.smtp.dev_print,
        smtp_password: '',
        smtp_proxy_url: c.smtp.proxy_url || '',
        smtp_proxy_key: '',
        smtp_delivery: c.smtp.delivery || 'auto',
        web_admin_base_path: c.web?.admin_base_path || '/admin_mqpay',
        pay_public_base_url: c.pay.public_base_url,
        pay_lock_ttl_seconds: c.pay.lock_ttl_seconds,
        console_default_fee_rate_bps: c.console.default_fee_rate_bps,
        console_code_ttl_seconds: c.console.code_ttl_seconds,
        console_register_enabled: c.console.register_enabled !== false,
        turnstile_site_key: c.turnstile?.site_key || '',
        turnstile_secret_key: '',
        platform_pay_mode: c.platform_pay?.mode || 'merchant',
        platform_alipay_app_id: c.platform_pay?.alipay_app_id || '',
        platform_alipay_gateway: c.platform_pay?.alipay_gateway || '',
        platform_alipay_public_key: c.platform_pay?.alipay_public_key || '',
        platform_alipay_private_key: '',
      })
      setAlipayPrivateKeySet(!!c.platform_pay?.private_key_set)
      setPayMode(c.platform_pay?.mode || 'merchant')
    } catch {
      message.error('运行时配置加载失败')
    } finally {
      setRuntimeLoading(false)
    }
  }

  async function loadPay() {
    setLoading(true)
    try {
      const [settings, userRes] = await Promise.all([api.platformSettings(), api.users(200, 0)])
      setUsers(userRes.items)
      payForm.setFieldsValue({ user_id: settings.pay_user_id || undefined })
      setHint(settings.hint)
      setOk(settings.pay_user_ok)
      setPayMode(settings.pay_mode || 'merchant')
      setAlipayReady(!!settings.alipay_ready)
      await loadRuntime()
    } catch {
      message.error('加载失败')
    } finally {
      setLoading(false)
    }
  }

  async function loadRules() {
    setRulesLoading(true)
    try {
      const res = await api.matchRules()
      const r = res.rules
      rulesTemplatesRef.current = r.templates
      setRulesHint(res.hint)
      setRulesMeta(
        `v${r.version}${r.updated_at ? ` · ${formatDateTime(r.updated_at)}` : ''}`,
      )
      const packages = Object.entries(r.watch_packages || {}).map(([channel, package_name]) => ({
        channel,
        package_name,
      }))
      const matchKw = r.match_keywords?.length
        ? r.match_keywords
        : r.receive_keywords || []
      const ignoreKw = [
        ...(r.ignore_keywords || []),
        ...(r.outbound_keywords || []),
      ].filter((v, i, arr) => v && arr.indexOf(v) === i)
      rulesForm.setFieldsValue({
        version: r.version,
        match_keywords: matchKw,
        ignore_keywords: ignoreKw,
        sanitize_patterns: r.sanitize_patterns || [],
        amount_patterns: (r.amount_patterns || []).map((p) => ({
          name: p.name,
          regex: p.regex,
          group: p.group || 1,
        })),
        watch_packages: packages.length
          ? packages
          : [
              { channel: 'wechat', package_name: 'com.tencent.mm' },
              { channel: 'alipay', package_name: 'com.eg.android.AlipayGphone' },
              { channel: 'dcep', package_name: 'cn.gov.pbc.dcep' },
            ],
      })
    } catch {
      message.error('匹配规则加载失败')
    } finally {
      setRulesLoading(false)
    }
  }

  useEffect(() => {
    void loadRuntime()
    void loadPay()
    void loadRules()
  }, [])

  const userOptions = users.map((u) => ({
    value: u.id,
    label: [u.email, u.phone, u.id].filter(Boolean).join(' · '),
  }))

  const menuItems = useMemo(
    () =>
      (Object.keys(TAB_META) as SettingsTab[]).map((key) => ({
        key,
        icon: TAB_META[key].icon,
        label: TAB_META[key].label,
      })),
    [],
  )

  async function saveRuntimePatch(patch: RuntimeConfigPatch) {
    setSavingRuntime(true)
    try {
      await api.setRuntimeConfig(patch)
      message.success('已保存并热加载')
      await loadRuntime()
    } catch (err) {
      message.error(
        err instanceof ApiError ? err.detail || err.message || err.code : '保存失败',
      )
    } finally {
      setSavingRuntime(false)
    }
  }

  const meta = TAB_META[tab]
  const isRuntimeTab =
    tab === 'smtp' || tab === 'web' || tab === 'pay' || tab === 'console' || tab === 'turnstile'

  return (
    <AdminLayout
      extra={
        <Button
          icon={<RefreshCw {...icon} />}
          onClick={() => {
            void loadRuntime()
            void loadPay()
            void loadRules()
          }}
        >
          全部刷新
        </Button>
      }
    >
      <Layout
        className="settings-split"
        style={{
          background: '#fff',
          borderRadius: 12,
          border: '1px solid #f0f0f0',
          overflow: 'hidden',
          minHeight: 560,
        }}
      >
        <Layout.Sider
          width={200}
          theme="light"
          style={{
            background: '#fafafa',
            borderInlineEnd: '1px solid #f0f0f0',
          }}
        >
          <Menu
            mode="inline"
            selectedKeys={[tab]}
            items={menuItems}
            style={{ borderInlineEnd: 'none', background: 'transparent', paddingTop: 8 }}
            onClick={({ key }) => setTab(key as SettingsTab)}
          />
        </Layout.Sider>

        <Layout.Content className="settings-panel" style={{ padding: 20, background: '#fff', minWidth: 0 }}>
          <div style={{ marginBottom: 16 }}>
            <Typography.Title level={5} style={{ margin: 0 }}>
              {meta.title}
            </Typography.Title>
            <Typography.Paragraph type="secondary" style={{ margin: '6px 0 0' }}>
              {meta.desc}
              {isRuntimeTab ? (
                <>
                  {' '}
                  来源：{runtimeSource === 'db' ? '数据库' : '环境变量'}
                  {runtimeHint ? ` · ${runtimeHint}` : ''}
                </>
              ) : null}
            </Typography.Paragraph>
          </div>

          {tab === 'account' ? (
            <Card
              size="small"
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Form
                form={passwordForm}
                layout="vertical"
                style={{ maxWidth: 420 }}
                onFinish={async (values) => {
                  setSavingPassword(true)
                  try {
                    await api.changePassword(values.old_password, values.new_password)
                    message.success('密码已更新')
                    passwordForm.resetFields()
                  } catch (err) {
                    message.error(
                      err instanceof ApiError
                        ? err.code === 'invalid_old_password'
                          ? '原密码不正确'
                          : err.code === 'invalid_password'
                            ? '新密码至少 8 位'
                            : err.code
                        : '修改失败',
                    )
                  } finally {
                    setSavingPassword(false)
                  }
                }}
              >
                <Form.Item
                  name="old_password"
                  label="原密码"
                  rules={[{ required: true, message: '请输入原密码' }]}
                >
                  <Input.Password autoComplete="current-password" />
                </Form.Item>
                <Form.Item
                  name="new_password"
                  label="新密码"
                  rules={[
                    { required: true, message: '请输入新密码' },
                    { min: 8, message: '至少 8 位' },
                  ]}
                >
                  <Input.Password autoComplete="new-password" placeholder="至少 8 位" />
                </Form.Item>
                <Form.Item
                  name="confirm_password"
                  label="确认新密码"
                  dependencies={['new_password']}
                  rules={[
                    { required: true, message: '请再次输入新密码' },
                    ({ getFieldValue }) => ({
                      validator(_, value) {
                        if (!value || getFieldValue('new_password') === value) return Promise.resolve()
                        return Promise.reject(new Error('两次输入的密码不一致'))
                      },
                    }),
                  ]}
                >
                  <Input.Password autoComplete="new-password" />
                </Form.Item>
                <Button type="primary" htmlType="submit" loading={savingPassword}>
                  保存新密码
                </Button>
              </Form>
            </Card>
          ) : null}

          {tab === 'smtp' ? (
            <Card
              size="small"
              loading={runtimeLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Form
                form={runtimeForm}
                layout="vertical"
                onFinish={async (values) => {
                  const password = String(values.smtp_password || '')
                  const proxyKey = String(values.smtp_proxy_key || '')
                  await saveRuntimePatch({
                    smtp: {
                      host: values.smtp_host,
                      port: values.smtp_port,
                      user: values.smtp_user,
                      from: values.smtp_from,
                      dev_print: values.smtp_dev_print,
                      proxy_url: values.smtp_proxy_url,
                      delivery: values.smtp_delivery || 'auto',
                      ...(password ? { password } : {}),
                      ...(proxyKey ? { proxy_key: proxyKey } : {}),
                    },
                  })
                }}
              >
                <Typography.Paragraph type="secondary" style={{ marginBottom: 12 }}>
                  邮箱账号始终填下方 SMTP；代理可选填（
                  <Typography.Link
                    href="https://github.com/cloudwebsite/smtp-email-proxy"
                    target="_blank"
                    rel="noreferrer"
                  >
                    smtp-email-proxy
                  </Typography.Link>
                  ）。直连与代理配置可同时保存。
                </Typography.Paragraph>
                <Row gutter={16}>
                  <Col xs={24} md={10}>
                    <Form.Item name="smtp_host" label="Host">
                      <Input placeholder="smtp.163.com" />
                    </Form.Item>
                  </Col>
                  <Col xs={12} md={4}>
                    <Form.Item name="smtp_port" label="Port" extra="465 或 587">
                      <InputNumber min={1} max={65535} style={{ width: '100%' }} />
                    </Form.Item>
                  </Col>
                  <Col xs={12} md={10}>
                    <Form.Item name="smtp_from" label="From">
                      <Input placeholder="noreply@example.com" />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item name="smtp_user" label="User">
                      <Input autoComplete="off" />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item
                      name="smtp_password"
                      label="Password"
                      extra={passwordSet ? '已配置；留空则保持不变' : '尚未配置'}
                    >
                      <Input.Password placeholder="留空不修改" autoComplete="new-password" />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item
                      name="smtp_dev_print"
                      label="DevPrint（无 Host 时打日志）"
                      valuePropName="checked"
                    >
                      <Switch />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item
                      name="smtp_delivery"
                      label="投递方式"
                      extra="auto：有代理先代理，失败回退直连"
                    >
                      <Select
                        options={[
                          { value: 'auto', label: 'auto（代理优先，可回退直连）' },
                          { value: 'direct', label: 'direct（仅直连）' },
                          { value: 'proxy', label: 'proxy（仅代理）' },
                        ]}
                      />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={10}>
                    <Form.Item
                      name="smtp_proxy_url"
                      label="代理 URL"
                      extra="如 https://你的域名 或 …/mail；留空=不走代理"
                    >
                      <Input placeholder="https://mailproxy.example.com" />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={6}>
                    <Form.Item
                      name="smtp_proxy_key"
                      label="代理 Access Key"
                      extra={smtpProxyKeySet ? '已配置；留空则保持不变' : '对应代理 ACCESS_KEY'}
                    >
                      <Input.Password placeholder="留空不修改" autoComplete="new-password" />
                    </Form.Item>
                  </Col>
                </Row>
                <RuntimeActions
                  saving={savingRuntime}
                  onReload={async () => {
                    try {
                      await api.reloadRuntimeConfig()
                      message.success('已从数据库重新加载')
                      await loadRuntime()
                    } catch (err) {
                      message.error(err instanceof ApiError ? err.code : '重载失败')
                    }
                  }}
                />
              </Form>
            </Card>
          ) : null}

          {tab === 'web' ? (
            <Card
              size="small"
              loading={runtimeLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Form
                form={runtimeForm}
                layout="vertical"
                onFinish={async (values) => {
                  const path = String(values.web_admin_base_path || '').trim() || '/admin_mqpay'
                  setSavingRuntime(true)
                  try {
                    await api.setRuntimeConfig({ web: { admin_base_path: path } })
                    message.success(`已保存：请打开 ${path}`)
                    window.setTimeout(() => {
                      window.location.assign(`${path}/settings`)
                    }, 600)
                  } catch (err) {
                    message.error(
                      err instanceof ApiError ? err.detail || err.message || err.code : '保存失败',
                    )
                  } finally {
                    setSavingRuntime(false)
                  }
                }}
              >
                <Form.Item
                  name="web_admin_base_path"
                  label="管理后台 URL 前缀"
                  extra="默认 /admin_mqpay；勿占用 /api、/console、/app 等系统路径。保存后立即热加载。"
                  rules={[{ required: true, message: '请填写路径' }]}
                >
                  <Input placeholder="/admin_mqpay" />
                </Form.Item>
                <RuntimeActions
                  saving={savingRuntime}
                  onReload={async () => {
                    try {
                      await api.reloadRuntimeConfig()
                      message.success('已从数据库重新加载')
                      await loadRuntime()
                    } catch (err) {
                      message.error(err instanceof ApiError ? err.code : '重载失败')
                    }
                  }}
                />
              </Form>
            </Card>
          ) : null}

          {tab === 'pay' ? (
            <Card
              size="small"
              loading={runtimeLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Form
                form={runtimeForm}
                layout="vertical"
                onFinish={async (values) => {
                  await saveRuntimePatch({
                    pay: {
                      public_base_url: values.pay_public_base_url,
                      lock_ttl_seconds: values.pay_lock_ttl_seconds,
                    },
                  })
                }}
              >
                <Row gutter={16}>
                  <Col xs={24} md={16}>
                    <Form.Item
                      name="pay_public_base_url"
                      label="公网 Base URL"
                      extra="用于收银台 / 回调拼链接，如 https://pay.example.com"
                    >
                      <Input placeholder="https://pay.example.com" />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item name="pay_lock_ttl_seconds" label="金额锁 TTL（秒）">
                      <InputNumber min={30} style={{ width: '100%' }} />
                    </Form.Item>
                  </Col>
                </Row>
                <RuntimeActions
                  saving={savingRuntime}
                  onReload={async () => {
                    try {
                      await api.reloadRuntimeConfig()
                      message.success('已从数据库重新加载')
                      await loadRuntime()
                    } catch (err) {
                      message.error(err instanceof ApiError ? err.code : '重载失败')
                    }
                  }}
                />
              </Form>
            </Card>
          ) : null}

          {tab === 'console' ? (
            <Card
              size="small"
              loading={runtimeLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Form
                form={runtimeForm}
                layout="vertical"
                onFinish={async (values) => {
                  await saveRuntimePatch({
                    console: {
                      default_fee_rate_bps: values.console_default_fee_rate_bps,
                      code_ttl_seconds: values.console_code_ttl_seconds,
                      register_enabled: !!values.console_register_enabled,
                    },
                  })
                }}
              >
                <Row gutter={16}>
                  <Col xs={24} md={8}>
                    <Form.Item
                      name="console_default_fee_rate_bps"
                      label="默认费率（bps）"
                      extra="100 = 1%"
                    >
                      <InputNumber min={0} style={{ width: '100%' }} />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item name="console_code_ttl_seconds" label="验证码有效期（秒）">
                      <InputNumber min={60} style={{ width: '100%' }} />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={8}>
                    <Form.Item
                      name="console_register_enabled"
                      label="开放商户注册"
                      valuePropName="checked"
                      extra="关闭后无法自助发码/注册"
                    >
                      <Switch />
                    </Form.Item>
                  </Col>
                </Row>
                <RuntimeActions
                  saving={savingRuntime}
                  onReload={async () => {
                    try {
                      await api.reloadRuntimeConfig()
                      message.success('已从数据库重新加载')
                      await loadRuntime()
                    } catch (err) {
                      message.error(err instanceof ApiError ? err.code : '重载失败')
                    }
                  }}
                />
              </Form>
            </Card>
          ) : null}

          {tab === 'turnstile' ? (
            <Card
              size="small"
              loading={runtimeLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Form
                form={runtimeForm}
                layout="vertical"
                onFinish={async (values) => {
                  const secret = String(values.turnstile_secret_key || '')
                  await saveRuntimePatch({
                    turnstile: {
                      site_key: values.turnstile_site_key,
                      ...(secret ? { secret_key: secret } : {}),
                    },
                  })
                }}
              >
                <Row gutter={16}>
                  <Col xs={24} md={12}>
                    <Form.Item
                      name="turnstile_site_key"
                      label="Site Key"
                      extra="前端仅暴露 Site Key；Secret 仅服务端二次校验"
                    >
                      <Input placeholder="0x…" autoComplete="off" />
                    </Form.Item>
                  </Col>
                  <Col xs={24} md={12}>
                    <Form.Item
                      name="turnstile_secret_key"
                      label="Secret Key"
                      extra={turnstileSecretSet ? '已配置；留空则保持不变' : '尚未配置'}
                    >
                      <Input.Password placeholder="留空不修改" autoComplete="new-password" />
                    </Form.Item>
                  </Col>
                </Row>
                <RuntimeActions
                  saving={savingRuntime}
                  onReload={async () => {
                    try {
                      await api.reloadRuntimeConfig()
                      message.success('已从数据库重新加载')
                      await loadRuntime()
                    } catch (err) {
                      message.error(err instanceof ApiError ? err.code : '重载失败')
                    }
                  }}
                />
              </Form>
            </Card>
          ) : null}

          {tab === 'pay_user' ? (
            <Card
              size="small"
              loading={loading || runtimeLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
            >
              <Typography.Paragraph style={{ marginBottom: 16 }}>
                商户状态：
                {ok ? (
                  <Typography.Text type="success">已配置且可用</Typography.Text>
                ) : (
                  <Typography.Text type="warning">未配置或商户不可用</Typography.Text>
                )}
                {payMode === 'alipay' ? (
                  <>
                    {' · '}
                    当面付：
                    {alipayReady ? (
                      <Typography.Text type="success">凭据齐全</Typography.Text>
                    ) : (
                      <Typography.Text type="warning">未配齐</Typography.Text>
                    )}
                  </>
                ) : null}
                {hint ? (
                  <Typography.Text type="secondary"> · {hint}</Typography.Text>
                ) : null}
              </Typography.Paragraph>
              <Form
                form={payForm}
                layout="vertical"
                onFinish={async (values) => {
                  setSavingPay(true)
                  try {
                    await api.setPlatformPayUser(String(values.user_id || '').trim())
                    message.success('收款商户已保存')
                    await loadPay()
                  } catch (err) {
                    message.error(err instanceof ApiError ? err.code : '保存失败')
                  } finally {
                    setSavingPay(false)
                  }
                }}
              >
                <Row gutter={16}>
                  <Col xs={24} md={16} lg={12}>
                    <Form.Item
                      name="user_id"
                      label="收款商户"
                      extra="从商户列表选择；清空并保存可取消配置。merchant 模式使用该商户个人码。"
                    >
                      <Select
                        allowClear
                        showSearch
                        optionFilterProp="label"
                        placeholder="选择商户用户"
                        options={userOptions}
                      />
                    </Form.Item>
                  </Col>
                </Row>
                <Space>
                  <Button type="primary" htmlType="submit" loading={savingPay}>
                    保存商户
                  </Button>
                  <Button onClick={() => void loadPay()}>刷新</Button>
                </Space>
              </Form>

              <Typography.Title level={5} style={{ marginTop: 28 }}>
                收款模式
              </Typography.Title>
              <Form
                form={runtimeForm}
                layout="vertical"
                onFinish={async (values) => {
                  const mode = String(values.platform_pay_mode || 'merchant')
                  const priv = String(values.platform_alipay_private_key || '')
                  await saveRuntimePatch({
                    platform_pay: {
                      mode,
                      alipay_app_id: values.platform_alipay_app_id,
                      alipay_public_key: values.platform_alipay_public_key,
                      alipay_gateway: values.platform_alipay_gateway,
                      ...(priv ? { alipay_private_key: priv } : {}),
                    },
                  })
                  setPayMode(mode)
                  await loadPay()
                }}
              >
                <Form.Item
                  name="platform_pay_mode"
                  label="模式"
                  extra="merchant：个人码由 App 匹配入账；alipay：走支付宝当面付预下单"
                >
                  <Select
                    options={[
                      { value: 'merchant', label: 'merchant · 个人码匹配' },
                      { value: 'alipay', label: 'alipay · 支付宝当面付' },
                    ]}
                    onChange={(v) => setPayMode(String(v))}
                  />
                </Form.Item>
                {payMode === 'alipay' ? (
                  <Row gutter={16}>
                    <Col xs={24} md={12}>
                      <Form.Item name="platform_alipay_app_id" label="支付宝 AppID" rules={[{ required: true }]}>
                        <Input placeholder="应用 AppID" autoComplete="off" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item
                        name="platform_alipay_gateway"
                        label="网关"
                        extra="留空使用正式环境 openapi.alipay.com"
                      >
                        <Input placeholder="https://openapi.alipay.com/gateway.do" autoComplete="off" />
                      </Form.Item>
                    </Col>
                    <Col xs={24}>
                      <Form.Item
                        name="platform_alipay_public_key"
                        label="支付宝公钥"
                        rules={[{ required: true }]}
                        extra="普通公钥模式（非证书）"
                      >
                        <Input.TextArea rows={3} placeholder="PEM 或裸 Base64" autoComplete="off" />
                      </Form.Item>
                    </Col>
                    <Col xs={24}>
                      <Form.Item
                        name="platform_alipay_private_key"
                        label="应用私钥"
                        extra={
                          alipayPrivateKeySet ? '已配置；留空则保持不变' : 'RSA2 应用私钥，必填'
                        }
                        rules={alipayPrivateKeySet ? [] : [{ required: true, message: '请填写应用私钥' }]}
                      >
                        <Input.TextArea rows={3} placeholder="留空不修改" autoComplete="new-password" />
                      </Form.Item>
                    </Col>
                  </Row>
                ) : null}
                <RuntimeActions
                  saving={savingRuntime}
                  onReload={async () => {
                    try {
                      await api.reloadRuntimeConfig()
                      message.success('已从数据库重新加载')
                      await loadPay()
                    } catch (err) {
                      message.error(err instanceof ApiError ? err.code : '重载失败')
                    }
                  }}
                />
              </Form>
            </Card>
          ) : null}

          {tab === 'match_rules' ? (
            <Card
              size="small"
              loading={rulesLoading}
              variant="borderless"
              styles={{ body: { padding: 0 }, root: { boxShadow: 'none' } }}
              extra={<Typography.Text type="secondary">{rulesMeta}</Typography.Text>}
            >
              {rulesHint ? (
                <Typography.Paragraph type="secondary" style={{ marginTop: 0 }}>
                  {rulesHint}
                </Typography.Paragraph>
              ) : null}
              <Form
                form={rulesForm}
                layout="vertical"
                onFinish={async () => {
                  setSavingRules(true)
                  try {
                    // Tabs 未切换时子面板可能未挂载；取全量 store，避免 amount/packages 丢值
                    const values = rulesForm.getFieldsValue(true)
                    const amount_patterns = ((values.amount_patterns || []) as AmountPattern[]).filter(
                      (p) => String(p?.regex || '').trim(),
                    )
                    if (!amount_patterns.length) {
                      message.error('至少保留一条金额正则')
                      return
                    }
                    const watch_packages: Record<string, string> = {}
                    for (const row of values.watch_packages || []) {
                      const ch = String(row?.channel || '').trim()
                      const pkg = String(row?.package_name || '').trim()
                      if (!ch || !pkg) continue
                      watch_packages[ch] = pkg
                    }
                    if (!Object.keys(watch_packages).length) {
                      message.error('至少配置一个监听包名')
                      return
                    }
                    const body: AppMatchRules = {
                      version: Number(values.version) || 1,
                      match_keywords: values.match_keywords || [],
                      ignore_keywords: values.ignore_keywords || [],
                      sanitize_patterns: ((values.sanitize_patterns || []) as string[])
                        .map((s) => String(s || '').trim())
                        .filter(Boolean),
                      amount_patterns: amount_patterns.map((p) => ({
                        name: String(p.name || '').trim() || 'pattern',
                        regex: String(p.regex || '').trim(),
                        group: Number(p.group) > 0 ? Number(p.group) : 1,
                      })),
                      watch_packages,
                      templates: rulesTemplatesRef.current,
                    }
                    await api.setMatchRules(body)
                    message.success('匹配规则已保存')
                    await loadRules()
                  } catch (err) {
                    const code = err instanceof ApiError ? err.code : ''
                    message.error(
                      code.includes('amount_patterns')
                        ? '至少保留一条金额正则'
                        : code.includes('match_keywords')
                          ? '至少保留一条匹配关键词'
                          : code || '保存失败',
                    )
                  } finally {
                    setSavingRules(false)
                  }
                }}
              >
                <Form.Item name="version" hidden>
                  <Input />
                </Form.Item>

                <Tabs
                  items={[
                    {
                      key: 'keywords',
                      label: '①② 关键词',
                      forceRender: true,
                      children: (
                        <Row gutter={16}>
                          <Col xs={24} lg={12}>
                            <Form.Item
                              name="ignore_keywords"
                              label="① 忽略关键词"
                              extra="命中则忽略。勿用裸词「提现/账单/活动」（营销尾巴易误杀真收款）；用「提现到账」「账单待确认」等。含「成功收款」等明确入账句式时 App 可覆盖忽略。"
                            >
                              <Select
                                mode="tags"
                                tokenSeparators={[',', '，', '\n']}
                                placeholder="回车添加"
                              />
                            </Form.Item>
                          </Col>
                          <Col xs={24} lg={12}>
                            <Form.Item
                              name="match_keywords"
                              label="② 匹配关键词"
                              extra="须命中至少一词，才继续解析金额"
                              rules={[{ required: true, message: '至少配置一个匹配关键词' }]}
                            >
                              <Select
                                mode="tags"
                                tokenSeparators={[',', '，', '\n']}
                                placeholder="回车添加"
                              />
                            </Form.Item>
                          </Col>
                        </Row>
                      ),
                    },
                    {
                      key: 'amount',
                      label: '③④ 清洗与金额',
                      forceRender: true,
                      children: (
                        <>
                          <Typography.Text strong style={{ display: 'block', marginBottom: 4 }}>
                            ③ 文本清洗正则
                          </Typography.Text>
                          <Typography.Paragraph type="secondary" style={{ marginTop: 0, marginBottom: 8 }}>
                            取金额前去掉噪声，例如微信汇总角标 [2条]
                          </Typography.Paragraph>
                          <Form.List name="sanitize_patterns">
                            {(fields, { add, remove }) => (
                              <Space orientation="vertical" size={8} style={{ width: '100%', marginBottom: 16 }}>
                                {fields.map((field) => (
                                  <Row key={field.key} gutter={8} align="top">
                                    <Col flex="auto">
                                      <Form.Item
                                        {...field}
                                        name={[field.name]}
                                        rules={[{ required: true, message: '正则不能为空' }]}
                                        style={{ marginBottom: 0 }}
                                      >
                                        <Input
                                          placeholder="例如 \[\s*\d+\s*条\s*]"
                                          style={{ fontFamily: 'monospace' }}
                                        />
                                      </Form.Item>
                                    </Col>
                                    <Col flex="none">
                                      <Button
                                        type="text"
                                        danger
                                        icon={<MinusCircle {...icon} />}
                                        onClick={() => remove(field.name)}
                                      />
                                    </Col>
                                  </Row>
                                ))}
                                <Button
                                  type="dashed"
                                  icon={<Plus {...icon} />}
                                  onClick={() => add('')}
                                  block
                                >
                                  添加清洗正则
                                </Button>
                              </Space>
                            )}
                          </Form.List>
                          <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
                            ④ 金额正则（按顺序匹配）
                          </Typography.Text>
                          <Form.List name="amount_patterns">
                            {(fields, { add, remove }) => (
                              <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                                {fields.map((field) => (
                                  <Row key={field.key} gutter={8} align="top">
                                    <Col xs={24} sm={5}>
                                      <Form.Item
                                        {...field}
                                        name={[field.name, 'name']}
                                        rules={[{ required: true, message: '名称' }]}
                                        style={{ marginBottom: 8 }}
                                      >
                                        <Input placeholder="名称 yuan" />
                                      </Form.Item>
                                    </Col>
                                    <Col xs={24} sm={14}>
                                      <Form.Item
                                        {...field}
                                        name={[field.name, 'regex']}
                                        rules={[{ required: true, message: '正则必填' }]}
                                        style={{ marginBottom: 8 }}
                                      >
                                        <Input
                                          placeholder="正则"
                                          style={{ fontFamily: 'monospace' }}
                                        />
                                      </Form.Item>
                                    </Col>
                                    <Col xs={12} sm={3}>
                                      <Form.Item
                                        {...field}
                                        name={[field.name, 'group']}
                                        initialValue={1}
                                        style={{ marginBottom: 8 }}
                                      >
                                        <InputNumber
                                          min={1}
                                          style={{ width: '100%' }}
                                          placeholder="组"
                                        />
                                      </Form.Item>
                                    </Col>
                                    <Col xs={12} sm={2}>
                                      <Button
                                        type="text"
                                        danger
                                        icon={<MinusCircle {...icon} />}
                                        onClick={() => {
                                          if (fields.length <= 1) {
                                            message.warning('至少保留一条金额正则')
                                            return
                                          }
                                          remove(field.name)
                                        }}
                                        disabled={fields.length <= 1}
                                        title="至少保留一条金额正则"
                                      />
                                    </Col>
                                  </Row>
                                ))}
                                <Button
                                  type="dashed"
                                  icon={<Plus {...icon} />}
                                  onClick={() => add({ name: '', regex: '', group: 1 })}
                                  block
                                >
                                  添加金额规则
                                </Button>
                              </Space>
                            )}
                          </Form.List>
                        </>
                      ),
                    },
                    {
                      key: 'packages',
                      label: '监听包名',
                      forceRender: true,
                      children: (
                        <Form.List name="watch_packages">
                          {(fields, { add, remove }) => (
                            <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                              {fields.map((field) => (
                                <Row key={field.key} gutter={8}>
                                  <Col xs={24} sm={8}>
                                    <Form.Item
                                      {...field}
                                      name={[field.name, 'channel']}
                                      rules={[{ required: true, message: '渠道' }]}
                                      style={{ marginBottom: 8 }}
                                    >
                                      <Input placeholder="wechat / alipay / dcep" />
                                    </Form.Item>
                                  </Col>
                                  <Col xs={20} sm={14}>
                                    <Form.Item
                                      {...field}
                                      name={[field.name, 'package_name']}
                                      rules={[{ required: true, message: '包名' }]}
                                      style={{ marginBottom: 8 }}
                                    >
                                      <Input
                                        placeholder="com.tencent.mm"
                                        style={{ fontFamily: 'monospace' }}
                                      />
                                    </Form.Item>
                                  </Col>
                                  <Col xs={4} sm={2}>
                                    <Button
                                      type="text"
                                      danger
                                      icon={<MinusCircle {...icon} />}
                                      onClick={() => remove(field.name)}
                                      disabled={fields.length <= 1}
                                    />
                                  </Col>
                                </Row>
                              ))}
                              <Button
                                type="dashed"
                                icon={<Plus {...icon} />}
                                onClick={() => add({ channel: '', package_name: '' })}
                                block
                              >
                                添加包名
                              </Button>
                            </Space>
                          )}
                        </Form.List>
                      ),
                    },
                  ]}
                />

                <Space wrap style={{ marginTop: 8 }}>
                  <Button type="primary" htmlType="submit" loading={savingRules}>
                    保存规则
                  </Button>
                  <Button onClick={() => void loadRules()}>刷新</Button>
                  <Button
                    danger
                    onClick={async () => {
                      try {
                        await api.resetMatchRules()
                        message.success('已恢复默认规则')
                        await loadRules()
                      } catch (err) {
                        message.error(err instanceof ApiError ? err.code : '重置失败')
                      }
                    }}
                  >
                    恢复默认
                  </Button>
                </Space>
              </Form>
            </Card>
          ) : null}

          {tab === 'update' ? <UpdatePanel /> : null}
        </Layout.Content>
      </Layout>
    </AdminLayout>
  )
}

function RuntimeActions({
  saving,
  onReload,
}: {
  saving: boolean
  onReload: () => Promise<void>
}) {
  return (
    <Space wrap>
      <Button type="primary" htmlType="submit" loading={saving}>
        保存并热加载
      </Button>
      <Button icon={<RefreshCw {...icon} />} onClick={() => void onReload()}>
        重新加载
      </Button>
    </Space>
  )
}
