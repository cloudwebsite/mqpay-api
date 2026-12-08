import { createFileRoute, redirect, useNavigate } from '@tanstack/react-router'
import { App, Button, Card, Form, Input, Typography, theme } from 'antd'
import { useEffect, useState } from 'react'
import { ApiError, api } from '@/lib/api'
import { getToken, setSession } from '@/lib/auth'

export const Route = createFileRoute('/login')({
  beforeLoad: () => {
    if (getToken()) throw redirect({ to: '/' })
  },
  component: LoginPage,
})

function LoginPage() {
  const navigate = useNavigate()
  const { message } = App.useApp()
  const { token } = theme.useToken()
  const [form] = Form.useForm()
  const [setupNeeded, setSetupNeeded] = useState(false)
  const [checking, setChecking] = useState(true)

  useEffect(() => {
    let cancelled = false
    ;(async () => {
      try {
        const res = await api.setupStatus()
        if (!cancelled) setSetupNeeded(!!res.needed)
      } catch {
        if (!cancelled) setSetupNeeded(false)
      } finally {
        if (!cancelled) setChecking(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [])

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 24,
        background: token.colorBgLayout,
      }}
    >
      <Card style={{ width: 400, boxShadow: token.boxShadowTertiary }} loading={checking}>
        <div style={{ textAlign: 'center', marginBottom: 28 }}>
          <div
            style={{
              width: 40,
              height: 40,
              borderRadius: 8,
              background: token.colorPrimary,
              color: '#fff',
              display: 'inline-grid',
              placeItems: 'center',
              fontWeight: 700,
              fontSize: 18,
              marginBottom: 12,
            }}
          >
            M
          </div>
          <Typography.Title level={3} style={{ margin: 0 }}>
            MqPay Admin
          </Typography.Title>
          <Typography.Text type="secondary">
            {setupNeeded ? '首次使用，请创建管理员账号' : '平台管理后台'}
          </Typography.Text>
        </div>
        <Form
          form={form}
          layout="vertical"
          requiredMark={false}
          onFinish={async (values) => {
            try {
              if (setupNeeded) {
                if (values.password !== values.confirm) {
                  message.error('两次输入的密码不一致')
                  return
                }
                const res = await api.setup(values.username, values.password, values.name)
                setSession(res.token, res.admin)
                message.success('管理员已创建')
              } else {
                const res = await api.login(values.username, values.password)
                setSession(res.token, res.admin)
                message.success('登录成功')
              }
              await navigate({ to: '/' })
            } catch (err) {
              if (err instanceof ApiError) {
                message.error(
                  setupNeeded
                    ? err.status === 409
                      ? '已初始化，请直接登录'
                      : '创建失败，请检查输入'
                    : '用户名或密码错误',
                )
                if (setupNeeded && err.status === 409) setSetupNeeded(false)
              } else {
                message.error(setupNeeded ? '创建失败' : '登录失败')
              }
            }
          }}
        >
          {setupNeeded ? (
            <Form.Item name="name" label="显示名称">
              <Input size="large" placeholder="超级管理员（可选）" />
            </Form.Item>
          ) : null}
          <Form.Item name="username" label="用户名" rules={[{ required: true, message: '请输入用户名' }]}>
            <Input size="large" autoComplete="username" placeholder="用户名" />
          </Form.Item>
          <Form.Item
            name="password"
            label="密码"
            rules={[
              { required: true, message: '请输入密码' },
              ...(setupNeeded ? [{ min: 8, message: '密码至少 8 位' }] : []),
            ]}
          >
            <Input.Password
              size="large"
              autoComplete={setupNeeded ? 'new-password' : 'current-password'}
              placeholder={setupNeeded ? '至少 8 位' : '密码'}
            />
          </Form.Item>
          {setupNeeded ? (
            <Form.Item
              name="confirm"
              label="确认密码"
              dependencies={['password']}
              rules={[
                { required: true, message: '请再次输入密码' },
                ({ getFieldValue }) => ({
                  validator(_, value) {
                    if (!value || getFieldValue('password') === value) return Promise.resolve()
                    return Promise.reject(new Error('两次输入的密码不一致'))
                  },
                }),
              ]}
            >
              <Input.Password size="large" autoComplete="new-password" placeholder="再次输入密码" />
            </Form.Item>
          ) : null}
          <Form.Item style={{ marginBottom: 0 }}>
            <Button type="primary" htmlType="submit" size="large" block>
              {setupNeeded ? '创建并登录' : '登录'}
            </Button>
          </Form.Item>
        </Form>
      </Card>
    </div>
  )
}
