# MqPay API · 免签支付自建后端（个人收款码 / 易支付兼容）

**MqPay API** 是开源的 **免签支付自建服务端**：用个人 **微信 / 支付宝 / 数字人民币** 收款码承接订单，App 监听收款通知后自动匹配入账，并回调商户系统。适合 **发卡站对接支付**、自有业务小流量收款、不想申请微信/支付宝官方商户号的场景。

支持 **易支付兼容网关**（`submit` / `mapi` / `api.php`）与 **Open API**（JSON + 签名），内置商户控制台与运营后台。数据库可选 **SQLite** 或 **MySQL**。

> MqPay 非官方支付接口；仅限授权设备；请合法合规自用，风险自担。管理后台首次使用支付与交易相关功能前须确认合规声明。

## 你能用来做什么

| 长尾场景 | 本仓能力 |
|---|---|
| 自建免签支付 / 个人码收款系统 | 下单 → 收银台 → 到账匹配 → 商户回调 |
| 易支付兼容对接发卡站 / 插件 | `/api/order/create`、`/submit.php`、`/mapi.php`、查单与 GET+MD5 通知 |
| 微信支付宝数字人民币三通道 | 多设备、多收款码、金额微调防撞单 |
| 不想上云服务器也能试 | SQLite 单机跑通；生产再切 MySQL |
| 商户自助与运营管理 | Console 开发者文档 + Admin 配置 / 更新 |

配套：监控 App [`mqpay-android`](https://github.com/cloudwebsite/mqpay-android) · 边缘版 [`mqpay-cf-worker`](https://github.com/cloudwebsite/mqpay-cf-worker)

## 依赖

- Go 1.26+
- **MySQL 8** 或 **SQLite**（`DB_DRIVER` 切换，同一套 Ent schema）
- Node 20+（改前端时）

## 数据库选型

| 场景 | `DB_DRIVER` | 说明 |
|---|---|---|
| 本机试用 / 演示 / 单商户小流量 | `sqlite` | 设 `DB_SQLITE_PATH=./data/app.db`；单连接 + WAL |
| 生产多商户、多实例 | `mysql` | 填 `MYSQL_*`；默认驱动 |

不做 MySQL↔SQLite 自动迁库；换库请自行导出导入。

## 本地启动

```bash
cp .env.example .env
# 免 MySQL 试用：DB_DRIVER=sqlite
make run          # 默认 :8088；WEB_DEV=false 读内嵌，改前端可设 WEB_DEV=true
# 或 go run ./cmd/server
```

| 入口 | 默认 |
|---|---|
| 落地页 / 公开试付 | http://127.0.0.1:8088/ |
| 商户控制台 | http://127.0.0.1:8088/console/ |
| 运营后台 | http://127.0.0.1:8088/admin_mqpay/ |

```bash
go test ./...
go build -o bin/mqpay-api ./cmd/server
```

商户对接说明：登录控制台 → **开发者 API**（Open API + 易支付兼容地址一览）。

CI：`.github/workflows/ci.yml`（测试 + linux amd64/arm64；推送 `v*` tag 发 Release）。

## 关键词（便于检索）

免签支付、个人收款码支付、易支付兼容接口、发卡站支付对接、微信支付宝数字人民币收款监听、自建支付网关、Open API 下单回调、SQLite/MySQL 支付后端。

## 赞赏支持

如果项目对你有帮助，欢迎微信扫码赞赏（自愿，不影响功能使用）。

<p align="center">
  <img src="./赞赏码.png" alt="微信赞赏码" width="240" />
</p>

## Issues

使用中遇到问题、部署报错或功能建议，请到本仓开 [Issues](https://github.com/cloudwebsite/mqpay-api/issues)：

- 尽量写清环境（SQLite/MySQL、版本号）、复现步骤与相关日志（勿贴密钥 / `.env`）
- 提问前可先搜是否已有同类 Issue
