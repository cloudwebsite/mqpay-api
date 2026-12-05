import { createFileRoute } from '@tanstack/react-router'
import { Copy, RefreshCw } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { Shell } from '@/components/Shell'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { ApiError, api } from '@/lib/api'
import { requireAuth } from '@/lib/requireAuth'
import { useConfirm } from '@/components/ConfirmDialog'

export const Route = createFileRoute('/developers')({
  beforeLoad: () => requireAuth(),
  component: DevelopersPage,
})

function CredentialRow({
  label,
  hint,
  value,
  onCopy,
}: {
  label: string
  hint: string
  value: string
  onCopy: () => void
}) {
  return (
    <div className="rounded-xl border p-3">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between sm:gap-3">
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium text-foreground">{label}</div>
          <code className="mt-1 block break-all font-mono text-sm text-foreground">
            {value || '—'}
          </code>
        </div>
        {value ? (
          <Button size="sm" variant="outline" className="h-10 w-full shrink-0 sm:h-8 sm:w-auto" onClick={onCopy}>
            <Copy className="size-4" />
            复制
          </Button>
        ) : null}
      </div>
      <p className="mt-2 text-xs leading-relaxed text-muted-foreground">{hint}</p>
    </div>
  )
}

function FieldTable({
  rows,
}: {
  rows: Array<{ name: string; type: string; required?: string; desc: string }>
}) {
  return (
    <div className="overflow-x-auto rounded-xl border">
      <table className="w-full min-w-[520px] text-left text-sm">
        <thead className="bg-muted/50 text-xs text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">字段</th>
            <th className="px-3 py-2 font-medium">类型</th>
            <th className="px-3 py-2 font-medium">说明</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.name} className="border-t align-top">
              <td className="px-3 py-2">
                <code className="font-mono text-xs">{r.name}</code>
                {r.required ? (
                  <div className="mt-0.5 text-[11px] text-muted-foreground">{r.required}</div>
                ) : null}
              </td>
              <td className="px-3 py-2 text-xs text-muted-foreground">{r.type}</td>
              <td className="px-3 py-2 text-muted-foreground">{r.desc}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function DevelopersPage() {
  const confirm = useConfirm()
  const [merchantId, setMerchantId] = useState('')
  const [accessKey, setAccessKey] = useState('')
  const [secretOnce, setSecretOnce] = useState('')
  const [busy, setBusy] = useState(false)
  const origin = useMemo(() => (typeof window !== 'undefined' ? window.location.origin : ''), [])

  useEffect(() => {
    void api
      .credential()
      .then((c) => {
        setMerchantId(c.merchant_id)
        setAccessKey(c.access_key)
      })
      .catch(() => toast.error('加载凭证失败'))
  }, [])

  async function resetSecret() {
    const ok = await confirm({
      title: '重置 API Secret',
      description: '确认重置 API Secret？商户 ID 与 Access Key 保持不变，旧 Secret 立即失效。',
      confirmText: '重置',
      destructive: true,
    })
    if (!ok) return
    setBusy(true)
    try {
      const res = await api.resetCredential()
      setMerchantId(res.merchant_id)
      setAccessKey(res.access_key)
      setSecretOnce(res.api_secret)
      toast.success('已重置 Secret，请立即保存')
    } catch (err) {
      toast.error(err instanceof ApiError ? err.code : '重置失败')
    } finally {
      setBusy(false)
    }
  }

  function copyText(text: string, tip = '已复制') {
    void navigator.clipboard.writeText(text).then(
      () => toast.success(tip),
      () => toast.error('复制失败'),
    )
  }

  function copyPair() {
    copyText(`merchant_id=${merchantId}\naccess_key=${accessKey}`, '商户 ID + Key 已复制')
  }

  const createReqSample = `{
  "out_trade_no": "demo-1001",
  "amount_cents": 1000,
  "channel": "wechat",
  "notify_url": "https://your.app/notify",
  "return_url": "https://your.app/orders/demo-1001"
}`

  const createResSample = `{
  "order_id": "1234567890123456789",
  "out_trade_no": "demo-1001",
  "amount_cents": 1000,
  "pay_amount_cents": 1001,
  "adjust_offset_cents": 1,
  "channel": "wechat",
  "status": "pending",
  "account_id": "…",
  "expire_at": "2026-11-18T18:05:00+08:00",
  "expire_in": 300,
  "pay_url": "${origin || 'https://api.example.com'}/checkout/1234567890123456789",
  "qr_url": "${origin || 'https://api.example.com'}/api/v1/public/qr.png?data=…",
  "qr_content": "wxp://…",
  "pay_code": {
    "id": "…",
    "channel": "wechat",
    "code_type": "float",
    "image_url": "",
    "payload": "wxp://…",
    "display_url": "${origin || 'https://api.example.com'}/api/v1/public/qr.png?data=…"
  }
}`

  const queryResSample = `{
  "order_id": "1234567890123456789",
  "out_trade_no": "demo-1001",
  "amount_cents": 1000,
  "pay_amount_cents": 1001,
  "adjust_offset_cents": 1,
  "channel": "wechat",
  "status": "paid",
  "settle_type": "auto",
  "paid_at": "2026-11-18T18:01:22+08:00",
  "expire_at": "2026-11-18T18:05:00+08:00",
  "expire_in": 0,
  "created_at": "2026-11-18T18:00:00+08:00",
  "pay_url": "${origin || 'https://api.example.com'}/checkout/1234567890123456789",
  "pay_code": {
    "id": "…",
    "channel": "wechat",
    "code_type": "float",
    "image_url": "",
    "payload": "wxp://…",
    "display_url": "${origin || 'https://api.example.com'}/api/v1/public/qr.png?data=…"
  }
}`

  return (
    <Shell>
      <div className="mb-5 space-y-1 sm:mb-7">
        <h1 className="font-display text-2xl font-bold tracking-tight text-foreground sm:text-3xl">
          开发者 API
        </h1>
        <p className="text-sm text-muted-foreground">
          提供两套对接：Open API（JSON + 请求头签名）与易支付兼容网关（表单 / MD5）。凭证均用本页商户
          Key 与 API Secret。
        </p>
      </div>

      <div className="mb-4 grid items-stretch gap-3 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="text-lg text-foreground">商户凭证</CardTitle>
            <CardDescription>业务系统配置这两项即可识别商户；Secret 单独保管</CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <Button
              size="sm"
              variant="outline"
              className="h-10 w-full sm:h-8 sm:w-auto"
              disabled={!merchantId || !accessKey}
              onClick={copyPair}
            >
              <Copy className="size-4" />
              复制 ID + Key
            </Button>
            <CredentialRow
              label="商户 ID"
              hint="当前登录商户的唯一编号，对接时写入业务配置即可"
              value={merchantId}
              onCopy={() => copyText(merchantId, '商户 ID 已复制')}
            />
            <CredentialRow
              label="Access Key（商户 Key）"
              hint="Open API 放请求头 X-MqPay-Key；易支付兼容接口作为参数 pid（勿与上方商户 ID 混淆）"
              value={accessKey}
              onCopy={() => copyText(accessKey, 'Access Key 已复制')}
            />
            <div className="rounded-xl border border-dashed p-3">
              <div className="text-sm font-medium text-foreground">API Secret</div>
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                用于请求签名，仅在重置时显示一次，请妥善保存。
              </p>
              <Button
                className="mt-3 h-10 w-full sm:h-8 sm:w-auto"
                variant="destructive"
                size="sm"
                disabled={busy}
                onClick={() => void resetSecret()}
              >
                <RefreshCw className="size-4" />
                重置 API Secret
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-lg text-foreground">签名约定</CardTitle>
            <CardDescription>Base {origin}/api/v1/open</CardDescription>
          </CardHeader>
          <CardContent className="space-y-3 text-sm">
            <pre className="overflow-x-auto rounded-xl border bg-muted/50 p-4 font-mono text-[11px] leading-relaxed text-foreground">{`# 用 API Secret 对下方字符串做签名后放入请求头
待签名内容 =
  请求方法 + 换行 +
  请求路径 + 换行 +
  时间戳(秒) + 换行 +
  请求体摘要

请求头：
  X-MqPay-Key: ${accessKey || '<Access Key>'}
  X-MqPay-Timestamp: <unix 秒>
  X-MqPay-Sign: <签名>
  Content-Type: application/json

查询订单（GET）时请求体按空字符串计算摘要。`}</pre>
            <div className="flex flex-wrap gap-2">
              <Badge variant="secondary">时间戳有效约 5 分钟</Badge>
              <Badge variant="secondary">商户订单号不可重复</Badge>
            </div>
          </CardContent>
        </Card>
      </div>

      {secretOnce ? (
        <Alert className="mb-4 border-primary/30 bg-primary/5">
          <AlertTitle className="text-foreground">新 API Secret（仅显示一次）</AlertTitle>
          <AlertDescription className="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center">
            <code className="break-all rounded border bg-background px-2 py-1 font-mono text-sm text-foreground">
              {secretOnce}
            </code>
            <Button size="sm" variant="outline" onClick={() => copyText(secretOnce)}>
              复制
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setSecretOnce('')}>
              我已保存
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-lg text-foreground">POST /api/v1/open/orders · 创建订单</CardTitle>
          <CardDescription>
            分配收款码并锁定实付金额。可直接使用返回的 pay_url 或 pay_code.display_url 展示给用户。
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <div>
            <div className="mb-2 text-sm font-medium">请求 Body</div>
            <FieldTable
              rows={[
                { name: 'out_trade_no', type: 'string', required: '必填', desc: '商户侧订单号，同一商户下唯一' },
                { name: 'amount_cents', type: 'int', required: '必填', desc: '标价金额，单位分，例如 1000 = ¥10.00' },
                { name: 'channel', type: 'string', required: '必填', desc: 'wechat / alipay / dcep（别名 rmb、rmbpay）' },
                { name: 'notify_url', type: 'string', required: '选填', desc: '支付成功后异步回调 URL（POST JSON）' },
                { name: 'return_url', type: 'string', required: '选填', desc: '支付成功后收银台页面自动跳转的地址（http/https，最长 512）；iframe 嵌入时不跳转，改由 postMessage 通知' },
              ]}
            />
            <pre className="mt-3 overflow-x-auto rounded-xl border bg-muted/50 p-4 font-mono text-[11px] leading-relaxed">
              {createReqSample}
            </pre>
            <Button className="mt-2" size="sm" variant="outline" onClick={() => copyText(createReqSample)}>
              <Copy className="size-4" />
              复制请求示例
            </Button>
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">成功响应 200</div>
            <FieldTable
              rows={[
                { name: 'order_id', type: 'string', desc: '平台订单号' },
                { name: 'out_trade_no', type: 'string', desc: '商户订单号（回显）' },
                { name: 'amount_cents', type: 'int', desc: '标价（分）' },
                { name: 'pay_amount_cents', type: 'int', desc: '实付金额（分），付款人须按此金额支付' },
                { name: 'adjust_offset_cents', type: 'int', desc: '实付相对标价的差额（分）' },
                { name: 'channel', type: 'string', desc: 'wechat / alipay / dcep' },
                { name: 'status', type: 'string', desc: 'pending 待支付' },
                { name: 'expire_at', type: 'datetime', desc: '订单失效时间' },
                { name: 'expire_in', type: 'int', desc: '距失效剩余秒数' },
                { name: 'pay_url', type: 'string', desc: '收银台页面地址，可跳转打开' },
                { name: 'pay_code', type: 'object', desc: '收款码；展示用 pay_code.display_url' },
                { name: 'pay_code.display_url', type: 'string', desc: '可直接作为 <img src> 的二维码地址' },
                { name: 'pay_code.payload', type: 'string', desc: '原始码内容（链接等）' },
                { name: 'qr_url', type: 'string', desc: '兼容字段，等同 pay_code.display_url' },
                { name: 'account_id', type: 'string', desc: '收款设备编号' },
              ]}
            />
            <pre className="mt-3 overflow-x-auto rounded-xl border bg-muted/50 p-4 font-mono text-[11px] leading-relaxed">
              {createResSample}
            </pre>
            <Button className="mt-2" size="sm" variant="outline" onClick={() => copyText(createResSample)}>
              <Copy className="size-4" />
              复制响应示例
            </Button>
          </div>

          <div className="rounded-xl border bg-muted/30 p-3 text-sm text-muted-foreground">
            <div className="font-medium text-foreground">接入建议</div>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              <li>
                优先跳转 <code className="font-mono text-xs">pay_url</code>，或把{' '}
                <code className="font-mono text-xs">pay_code.display_url</code> 做成图片展示
              </li>
              <li>
                页面/文案务必写清 <code className="font-mono text-xs">pay_amount_cents</code> 实付金额
              </li>
              <li>
                用 <code className="font-mono text-xs">expire_at</code> /{' '}
                <code className="font-mono text-xs">expire_in</code> 做倒计时，过期后重新下单
              </li>
            </ul>
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">常见错误</div>
            <FieldTable
              rows={[
                { name: '402 insufficient_balance', type: 'error', desc: '手续费钱包余额不足' },
                { name: '409 duplicate_out_trade_no', type: 'error', desc: 'out_trade_no 重复' },
                { name: '409 no_channel_device', type: 'error', desc: '商户没有开启该支付通道的设备' },
                { name: '409 no_pay_code', type: 'error', desc: '暂无收款码（优先同金额固额码，否则任意金额码）' },
                { name: '409 channel_busy', type: 'error', desc: '渠道繁忙，请稍后重试' },
                { name: '400 invalid', type: 'error', desc: '参数不合法（渠道或金额等）' },
              ]}
            />
          </div>
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-lg text-foreground">
            GET /api/v1/open/orders/:out_trade_no · 查询订单
          </CardTitle>
          <CardDescription>按商户订单号查询状态；支付中可轮询，建议间隔 2–3 秒。</CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <div>
            <div className="mb-2 text-sm font-medium">路径参数</div>
            <FieldTable
              rows={[
                {
                  name: 'out_trade_no',
                  type: 'string',
                  required: '必填',
                  desc: '创建时传入的商户订单号（需 URL Encode）',
                },
              ]}
            />
          </div>
          <div>
            <div className="mb-2 text-sm font-medium">成功响应 200</div>
            <FieldTable
              rows={[
                { name: 'order_id', type: 'string', desc: '平台订单号' },
                { name: 'out_trade_no', type: 'string', desc: '商户订单号' },
                { name: 'amount_cents / pay_amount_cents', type: 'int', desc: '标价 / 实付（分）' },
                {
                  name: 'status',
                  type: 'string',
                  desc: 'pending 待支付 / paid 已支付 / expired 已过期 / closed 已关闭',
                },
                { name: 'settle_type', type: 'string', desc: 'auto 自动入账 / manual 人工入账' },
                { name: 'paid_at', type: 'datetime|null', desc: '支付完成时间' },
                { name: 'expire_at', type: 'datetime', desc: '失效时间' },
                { name: 'expire_in', type: 'int', desc: '剩余秒数（已过期为 0）' },
                { name: 'pay_url', type: 'string', desc: '收银台地址' },
                { name: 'pay_code', type: 'object', desc: '收款码；展示用 pay_code.display_url' },
                { name: 'created_at', type: 'datetime', desc: '创建时间' },
              ]}
            />
            <pre className="mt-3 overflow-x-auto rounded-xl border bg-muted/50 p-4 font-mono text-[11px] leading-relaxed">
              {queryResSample}
            </pre>
            <Button className="mt-2" size="sm" variant="outline" onClick={() => copyText(queryResSample)}>
              <Copy className="size-4" />
              复制响应示例
            </Button>
          </div>
          <div className="rounded-xl border bg-muted/30 p-3 text-sm text-muted-foreground">
            支付成功后若配置了 <code className="font-mono text-xs">notify_url</code>
            ，平台会向该地址发送支付结果通知；业务侧仍建议再调查询接口确认状态。
          </div>
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-lg text-foreground">收银台页面</CardTitle>
          <CardDescription>下单返回的 pay_url，可跳转或 iframe 嵌套</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3 text-sm text-muted-foreground">
          <p>
            地址形如：
            <code className="font-mono text-xs text-foreground">{origin}/checkout/订单号</code>
          </p>
          <p>页面展示实付金额与收款码，并自动刷新支付状态；过期后请重新下单。已允许跨站 iframe 嵌套。</p>
          <pre className="overflow-x-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs text-foreground">{`<iframe
  src="${origin}/checkout/订单号?embed=1"
  title="付款"
  style="width:100%;min-height:560px;border:0;border-radius:16px;"
  allow="payment *"
></iframe>`}</pre>
          <p>
            嵌套时页面会向父窗口 <code className="font-mono text-xs">postMessage</code>
            ：
            <code className="font-mono text-xs">checkout.ready</code> /
            <code className="font-mono text-xs">checkout.status</code> /
            <code className="font-mono text-xs">checkout.error</code>
            。可用 <code className="font-mono text-xs">?parent_origin=https://你的站点</code>{' '}
            限制消息目标；不传则向 <code className="font-mono text-xs">*</code> 广播。
          </p>
          <pre className="overflow-x-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs text-foreground">{`window.addEventListener('message', (e) => {
  const d = e.data;
  if (!d || d.source !== 'mqpay-checkout') return;
  if (d.type === 'checkout.status' && d.status === 'paid') {
    // 付款成功：跳转结果页 / 刷新订单（d.return_url 为下单时传入的 return_url）
  }
});`}</pre>
        </CardContent>
      </Card>

      <Card className="mb-4">
        <CardHeader>
          <CardTitle className="text-lg text-foreground">易支付兼容网关</CardTitle>
          <CardDescription>
            按常见易支付约定对接发卡站 / 插件。网关根地址为 {origin || 'https://你的域名'}
            （路径不在 /api/v1/open 下）。与上方 Open API 互不混用签名方式。
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <div className="rounded-xl border bg-muted/30 p-3 text-sm text-muted-foreground">
            <div className="font-medium text-foreground">鉴权与签名</div>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              <li>
                <code className="font-mono text-xs">pid</code> = 本页 Access Key（商户 Key），不是上方「商户
                ID」数字编号
              </li>
              <li>
                商户 KEY = API Secret：下单签名只拼进 MD5，勿放进浏览器可见参数；
                <code className="font-mono text-xs">/api.php</code> 用明文参数{' '}
                <code className="font-mono text-xs">key</code>（仅服务端调用）
              </li>
              <li>
                签名：去掉 <code className="font-mono text-xs">sign</code>、
                <code className="font-mono text-xs">sign_type</code> 与空值 → 参数名升序拼{' '}
                <code className="font-mono text-xs">k=v&amp;k=v</code> →{' '}
                <code className="font-mono text-xs">md5(签名串 + KEY)</code> 小写 hex；
                <code className="font-mono text-xs">sign_type</code> 固定 <code className="font-mono text-xs">MD5</code>
              </li>
            </ul>
            <div className="mt-3 font-medium text-foreground">接口一览</div>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              <li>
                页面 / JSON 下单：
                <code className="font-mono text-xs">/api/order/create</code>、
                <code className="font-mono text-xs">/submit.php</code>、
                <code className="font-mono text-xs">/submit</code>
              </li>
              <li>
                API 下单：
                <code className="font-mono text-xs">/mapi.php</code>（兼 <code className="font-mono text-xs">/mapi</code>）
              </li>
              <li>
                收银台轮询：
                <code className="font-mono text-xs">/api/order/status?orderId=</code>
              </li>
              <li>
                查单 / 运维：
                <code className="font-mono text-xs">/api.php?act=order|orders|query|notify</code>
                （兼 <code className="font-mono text-xs">/api</code>）；
                <code className="font-mono text-xs">refund</code> / <code className="font-mono text-xs">settle</code>{' '}
                明确不支持
              </li>
            </ul>
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">支付方式 type</div>
            <FieldTable
              rows={[
                { name: 'wxpay', type: 'string', desc: '微信；成功响应 payType=1' },
                { name: 'alipay', type: 'string', desc: '支付宝；payType=2' },
                { name: 'rmbpay', type: 'string', desc: '数字人民币（内部渠道 dcep）；payType=4' },
                { name: 'qqpay', type: '—', desc: '不支持（无收款码能力）' },
              ]}
            />
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">
              创建订单 · POST/GET /api/order/create（兼 /submit.php、/submit）
            </div>
            <FieldTable
              rows={[
                { name: 'pid', type: 'string', required: '必填', desc: '本页 Access Key（商户 Key）' },
                {
                  name: 'type',
                  type: 'string',
                  required: '必填',
                  desc: 'wxpay / alipay / rmbpay',
                },
                { name: 'out_trade_no', type: 'string', required: '必填', desc: '商户订单号，同一商户下唯一' },
                { name: 'name', type: 'string', required: '建议', desc: '商品名称（最长 128）' },
                { name: 'money', type: 'string', required: '必填', desc: '金额（元），须大于 0，最多两位小数' },
                { name: 'notify_url', type: 'string', required: '建议', desc: '支付成功异步通知地址' },
                {
                  name: 'return_url',
                  type: 'string',
                  required: '选填',
                  desc: '支付完成浏览器跳转；成功时附加与 notify 同组签名参数',
                },
                { name: 'sitename', type: 'string', required: '选填', desc: '网站名称' },
                { name: 'param', type: 'string', required: '选填', desc: '商户自定义参数，通知时原样带回' },
                { name: 'sign', type: 'string', required: '必填', desc: 'MD5 签名' },
                { name: 'sign_type', type: 'string', required: '建议', desc: '固定 MD5' },
                {
                  name: 'format',
                  type: 'string',
                  required: '选填',
                  desc: 'json 时返回结构化数据；也可请求头 Accept: application/json。参与签名时须先写入再排序',
                },
              ]}
            />
            <div className="mb-2 mt-4 text-sm font-medium">成功 JSON（format=json）</div>
            <FieldTable
              rows={[
                { name: 'code', type: 'int', desc: '1 成功 / 0 失败' },
                { name: 'msg', type: 'string', desc: '说明' },
                { name: 'data.orderId', type: 'string', desc: '平台订单号' },
                { name: 'data.outTradeNo', type: 'string', desc: '商户订单号' },
                { name: 'data.payType', type: 'int', desc: '1 微信 / 2 支付宝 / 4 数币' },
                { name: 'data.price', type: 'string', desc: '下单金额（元）' },
                { name: 'data.reallyPrice', type: 'string', desc: '实付金额（元，可能含金额微调）' },
                { name: 'data.payUrl', type: 'string', desc: '收银台绝对地址，可直接跳转' },
                { name: 'data.isAuto', type: 'int', desc: '固定 1' },
                {
                  name: 'data.payPage',
                  type: 'string',
                  desc: '收银台相对路径，形如 /checkout/{orderId}',
                },
              ]}
            />
            <pre className="mt-3 overflow-x-auto rounded-xl border bg-muted/50 p-4 font-mono text-[11px] leading-relaxed">{`{
  "code": 1,
  "msg": "成功",
  "data": {
    "orderId": "1234567890123456789",
    "outTradeNo": "202610290002",
    "payType": 2,
    "price": "1.00",
    "reallyPrice": "1.01",
    "payUrl": "${origin || 'https://api.example.com'}/checkout/1234567890123456789",
    "isAuto": 1,
    "payPage": "/checkout/1234567890123456789"
  }
}`}</pre>
            <p className="mt-2 text-xs text-muted-foreground">
              浏览器访问默认 302 跳转收银台；curl / 非浏览器 UA、或 Accept: application/json、或
              format=json 时返回上方 JSON。
            </p>
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">API 下单 · POST/GET /mapi.php（兼 /mapi）</div>
            <p className="mb-2 text-sm text-muted-foreground">
              请求参数与 create 相同（含 pid、type、money、sign 等），始终返回 JSON，便于服务端插件对接。
            </p>
            <FieldTable
              rows={[
                { name: 'code / msg', type: 'int / string', desc: '1 成功；失败时 code=0 与错误说明' },
                { name: 'trade_no', type: 'string', desc: '平台订单号' },
                { name: 'out_trade_no', type: 'string', desc: '商户订单号' },
                { name: 'money', type: 'string', desc: '下单金额（元）' },
                { name: 'payurl', type: 'string', desc: '收银台 URL（优先用于跳转）' },
                {
                  name: 'qrcode',
                  type: 'string',
                  required: '按通道',
                  desc: '收款码原始内容（非 scheme 链接时返回）',
                },
                {
                  name: 'urlscheme',
                  type: 'string',
                  required: '按通道',
                  desc: '微信 / 支付宝等 scheme 唤起链接（有则返回）',
                },
              ]}
            />
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">轮询查单 · GET /api/order/status?orderId=</div>
            <p className="mb-2 text-sm text-muted-foreground">
              供收银台或前端轮询，一般无需签名。也可用参数名 <code className="font-mono text-xs">order_id</code>。
            </p>
            <FieldTable
              rows={[
                { name: 'orderId', type: 'string', required: '必填', desc: '平台订单号' },
                {
                  name: 'data.status',
                  type: 'int',
                  desc: '0 待支付 / 1 已支付 / 2 已支付但异步通知失败 / 3 过期或关闭',
                },
                { name: 'data.truemoney', type: 'string', desc: '实付金额（元）' },
                { name: 'data.payTime', type: 'int|null', desc: '支付时间 Unix 秒；未支付可为 null' },
                { name: 'data.expireAt', type: 'int', desc: '过期时间 Unix 秒' },
                { name: 'data.now', type: 'int', desc: '服务器当前 Unix 秒' },
              ]}
            />
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">综合接口 · GET/POST /api.php?act=…</div>
            <p className="mb-2 text-sm text-muted-foreground">
              服务端调用。鉴权为明文 <code className="font-mono text-xs">pid</code> +{' '}
              <code className="font-mono text-xs">key</code>（= API Secret），勿在浏览器暴露。
            </p>
            <FieldTable
              rows={[
                {
                  name: 'act=query',
                  type: '探活',
                  desc: '返回商户是否可用；余额等为占位 0.00（免签无托管账户）',
                },
                {
                  name: 'act=order',
                  type: '查单',
                  desc: '按 trade_no 或 out_trade_no 查一笔；data 含 status/money/realmoney 等',
                },
                {
                  name: 'act=orders',
                  type: '列表',
                  desc: '分页订单；page 默认 1，limit 默认 20、最大 50',
                },
                {
                  name: 'act=notify',
                  type: '补通知',
                  desc: '对已支付且配置了 notify_url 的订单重新入队异步通知',
                },
                {
                  name: 'act=refund / settle',
                  type: '不支持',
                  desc: '返回明确错误：免签无托管资金，不做退款/结算',
                },
              ]}
            />
          </div>

          <div>
            <div className="mb-2 text-sm font-medium">异步通知（GET + MD5）</div>
            <p className="mb-2 text-sm text-muted-foreground">
              经 create / submit / mapi 创建的订单，支付成功后向{' '}
              <code className="font-mono text-xs">notify_url</code> 发 GET，查询串带签名。
              经 Open API（<code className="font-mono text-xs">/api/v1/open/orders</code>
              ）创建的订单仍为 POST JSON，与本节无关。
            </p>
            <FieldTable
              rows={[
                { name: 'pid', type: 'string', desc: 'Access Key（商户 Key）' },
                { name: 'type', type: 'string', desc: 'wxpay / alipay / rmb 等' },
                { name: 'out_trade_no', type: 'string', desc: '商户订单号' },
                { name: 'trade_no', type: 'string', desc: '平台订单号' },
                { name: 'trade_status', type: 'string', desc: 'TRADE_SUCCESS' },
                { name: 'money', type: 'string', desc: '下单金额（元）' },
                { name: 'really_money', type: 'string', desc: '实付金额（元）' },
                { name: 'name', type: 'string', desc: '商品名' },
                { name: 'sitename', type: 'string', desc: '网站名' },
                { name: 'param', type: 'string', desc: '下单时的自定义参数（若有）' },
                { name: 'sign', type: 'string', desc: 'MD5（规则同下单）' },
                { name: 'sign_type', type: 'string', desc: 'MD5' },
              ]}
            />
            <p className="mt-2 text-xs text-muted-foreground">
              商户处理成功后应只输出纯文本 <code className="font-mono text-xs">success</code>
              （也可 <code className="font-mono text-xs">ok</code>
              ）；不要回 JSON <code className="font-mono text-xs">{`{"code":1}`}</code>
              。须幂等处理重复通知。
              <code className="font-mono text-xs">return_url</code>{' '}
              会带同组参数，但不可作为唯一入账依据。
            </p>
          </div>
        </CardContent>
      </Card>
    </Shell>
  )
}
