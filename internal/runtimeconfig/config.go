package runtimeconfig

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"mqpay/api/ent"
	"mqpay/api/ent/platformsetting"
	"mqpay/api/internal/config"
	"mqpay/api/internal/logger"
	"mqpay/api/internal/db"
	"mqpay/api/internal/snowflake"

	"go.uber.org/fx"
)

const SettingRuntimeConfig = "runtime_config"

	// RuntimeSMTP 可后台热更新的 SMTP（直连与代理可同时配置）。
	type RuntimeSMTP struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		From     string `json:"from"`
		DevPrint bool   `json:"dev_print"`
		// ProxyURL：smtp-email-proxy 根址或 /mail；空=不用代理
		ProxyURL string `json:"proxy_url"`
		// ProxyKey：代理 ACCESS_KEY
		ProxyKey string `json:"proxy_key"`
		// Delivery：auto | direct | proxy
		Delivery string `json:"delivery"`
	}

// RuntimePay 可后台热更新的支付公开配置。
type RuntimePay struct {
	PublicBaseURL  string `json:"public_base_url"`
	LockTTLSeconds int64  `json:"lock_ttl_seconds"`
}

// RuntimeConsole 可后台热更新的 Console 业务参数。
type RuntimeConsole struct {
	DefaultFeeRateBps int   `json:"default_fee_rate_bps"`
	CodeTTLSeconds    int64 `json:"code_ttl_seconds"`
	// RegisterEnabled 用指针区分「旧 DB 未写入」与显式关闭。
	RegisterEnabled *bool `json:"register_enabled,omitempty"`
}

// RuntimeTurnstile Cloudflare Turnstile；Secret 仅服务端使用。
type RuntimeTurnstile struct {
	SiteKey   string `json:"site_key"`
	SecretKey string `json:"secret_key"`
}

// RuntimePlatformPay 平台收款模式：merchant=个人码匹配；alipay=当面付预下单。
type RuntimePlatformPay struct {
	Mode                string `json:"mode"` // merchant | alipay
	AlipayAppID         string `json:"alipay_app_id"`
	AlipayPrivateKey    string `json:"alipay_private_key"`
	AlipayPublicKey     string `json:"alipay_public_key"`
	AlipayGateway       string `json:"alipay_gateway"` // 空=正式网关
}

// RuntimeWeb 可后台热更新的 Web 挂载参数。
type RuntimeWeb struct {
	AdminBasePath string `json:"admin_base_path"` // 管理后台 URL 前缀，如 /admin_mqpay
}

type RuntimeSnapshot struct {
	SMTP        RuntimeSMTP        `json:"smtp"`
	Pay         RuntimePay         `json:"pay"`
	Console     RuntimeConsole     `json:"console"`
	Turnstile   RuntimeTurnstile   `json:"turnstile"`
	PlatformPay RuntimePlatformPay `json:"platform_pay"`
	Web         RuntimeWeb         `json:"web"`
}

// RuntimeConfigView 给管理后台：密码不明文回传。
type RuntimeConfigView struct {
		SMTP struct {
			Host        string `json:"host"`
			Port        int    `json:"port"`
			User        string `json:"user"`
			From        string `json:"from"`
			DevPrint    bool   `json:"dev_print"`
			PasswordSet bool   `json:"password_set"`
			ProxyURL    string `json:"proxy_url"`
			ProxyKeySet bool   `json:"proxy_key_set"`
			Delivery    string `json:"delivery"`
		} `json:"smtp"`
	Pay     RuntimePay `json:"pay"`
	Console struct {
		DefaultFeeRateBps int   `json:"default_fee_rate_bps"`
		CodeTTLSeconds    int64 `json:"code_ttl_seconds"`
		RegisterEnabled   bool  `json:"register_enabled"`
	} `json:"console"`
	Turnstile struct {
		SiteKey   string `json:"site_key"`
		SecretSet bool   `json:"secret_set"`
	} `json:"turnstile"`
		PlatformPay struct {
			Mode             string `json:"mode"`
			AlipayAppID      string `json:"alipay_app_id"`
			AlipayGateway    string `json:"alipay_gateway"`
			PrivateKeySet    bool   `json:"private_key_set"`
			AlipayPublicKey  string `json:"alipay_public_key"`
		} `json:"platform_pay"`
		Web struct {
			AdminBasePath string `json:"admin_base_path"`
		} `json:"web"`
		Source string `json:"source"` // env | db
	}

	type RuntimeConfigPatch struct {
		SMTP *struct {
			Host     *string `json:"host"`
			Port     *int    `json:"port"`
			User     *string `json:"user"`
			Password *string `json:"password"` // 空字符串表示不改；有值则更新
			From     *string `json:"from"`
			DevPrint *bool   `json:"dev_print"`
			ProxyURL *string `json:"proxy_url"`
			ProxyKey *string `json:"proxy_key"` // 空串不改
			Delivery *string `json:"delivery"`
		} `json:"smtp"`
		Pay *struct {
			PublicBaseURL  *string `json:"public_base_url"`
			LockTTLSeconds *int64  `json:"lock_ttl_seconds"`
		} `json:"pay"`
		Console *struct {
			DefaultFeeRateBps *int   `json:"default_fee_rate_bps"`
			CodeTTLSeconds    *int64 `json:"code_ttl_seconds"`
			RegisterEnabled   *bool  `json:"register_enabled"`
		} `json:"console"`
		Turnstile *struct {
			SiteKey   *string `json:"site_key"`
			SecretKey *string `json:"secret_key"` // 空字符串表示不改
		} `json:"turnstile"`
		PlatformPay *struct {
			Mode             *string `json:"mode"`
			AlipayAppID      *string `json:"alipay_app_id"`
			AlipayPrivateKey *string `json:"alipay_private_key"` // 空串不改
			AlipayPublicKey  *string `json:"alipay_public_key"`
			AlipayGateway    *string `json:"alipay_gateway"`
		} `json:"platform_pay"`
		Web *struct {
			AdminBasePath *string `json:"admin_base_path"`
		} `json:"web"`
	}

// RuntimeConfig 环境默认 + DB 覆盖，支持 Reload。
type RuntimeConfig struct {
	db  *db.Client
	cfg *config.Config
	log *logger.Logger

	mu     sync.RWMutex
	snap   RuntimeSnapshot
	source string
}

func NewRuntimeConfig(db *db.Client, cfg *config.Config, log *logger.Logger) *RuntimeConfig {
	rt := &RuntimeConfig{db: db, cfg: cfg, log: log, source: "env"}
	rt.snap = rt.fromEnv()
	return rt
}

func (r *RuntimeConfig) fromEnv() RuntimeSnapshot {
	c := r.cfg
	port := c.SMTP.Port
	if port <= 0 {
		port = 587
	}
	lock := c.Pay.LockTTLSeconds
	if lock <= 0 {
		lock = 300
	}
	fee := c.Console.DefaultFeeRateBps
	if fee < 0 {
		fee = 100
	}
	codeTTL := c.Console.CodeTTLSeconds
	if codeTTL <= 0 {
		codeTTL = 600
	}
		return RuntimeSnapshot{
			SMTP: RuntimeSMTP{
				Host:     c.SMTP.Host,
				Port:     port,
				User:     c.SMTP.User,
				Password: c.SMTP.Password,
				From:     c.SMTP.From,
				DevPrint: c.SMTP.DevPrint,
				ProxyURL: strings.TrimSpace(c.SMTP.ProxyURL),
				ProxyKey: c.SMTP.ProxyKey,
				Delivery: NormalizeSMTPDelivery(c.SMTP.Delivery),
			},
		Pay: RuntimePay{
			PublicBaseURL:  c.Pay.PublicBaseURL,
			LockTTLSeconds: lock,
		},
		Console: RuntimeConsole{
			DefaultFeeRateBps: fee,
			CodeTTLSeconds:    codeTTL,
			RegisterEnabled:   boolPtr(c.Console.RegisterEnabled),
		},
		Turnstile: RuntimeTurnstile{
			SiteKey:   c.Turnstile.SiteKey,
			SecretKey: c.Turnstile.SecretKey,
		},
			PlatformPay: RuntimePlatformPay{
				Mode: "merchant",
			},
			Web: RuntimeWeb{
				AdminBasePath: NormalizeAdminBasePath(c.Web.AdminBasePath),
			},
		}
	}

func boolPtr(v bool) *bool { return &v }

func derefBool(p *bool, fallback bool) bool {
	if p == nil {
		return fallback
	}
	return *p
}

// Bootstrap 注册启动钩子：MySQL 就绪后从 DB 热加载。
func Bootstrap(lc fx.Lifecycle, rt *RuntimeConfig) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			return rt.Reload(ctx)
		},
	})
}

func (r *RuntimeConfig) Reload(ctx context.Context) error {
	base := r.fromEnv()
	row, err := r.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(SettingRuntimeConfig)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			r.mu.Lock()
			r.snap = base
			r.source = "env"
			r.mu.Unlock()
			return nil
		}
		return err
	}
	var overlay RuntimeSnapshot
	if err := json.Unmarshal([]byte(row.Value), &overlay); err != nil {
		return fmt.Errorf("runtime_config json: %w", err)
	}
	// 旧库 geetest → turnstile 字段迁移（仅当新字段为空时）
	if strings.TrimSpace(overlay.Turnstile.SiteKey) == "" && strings.TrimSpace(overlay.Turnstile.SecretKey) == "" {
		var legacy struct {
			Geetest struct {
				CaptchaID  string `json:"captcha_id"`
				CaptchaKey string `json:"captcha_key"`
			} `json:"geetest"`
		}
		if json.Unmarshal([]byte(row.Value), &legacy) == nil {
			overlay.Turnstile.SiteKey = legacy.Geetest.CaptchaID
			overlay.Turnstile.SecretKey = legacy.Geetest.CaptchaKey
		}
	}
	merged := mergeRuntime(base, overlay)
	r.mu.Lock()
	r.snap = merged
	r.source = "db"
	r.mu.Unlock()
	if r.log != nil {
		r.log.Info(ctx, "runtime config reloaded", "source", "db")
	}
	return nil
}

func mergeRuntime(base, over RuntimeSnapshot) RuntimeSnapshot {
	out := base
	// DB 存完整快照；空字段回落 env
	out.SMTP.Host = firstNonEmpty(over.SMTP.Host, base.SMTP.Host)
	if over.SMTP.Port > 0 {
		out.SMTP.Port = over.SMTP.Port
	}
	out.SMTP.User = firstNonEmpty(over.SMTP.User, base.SMTP.User)
	out.SMTP.Password = over.SMTP.Password // 允许存空（表示无密码）
	if over.SMTP.Password == "" && base.SMTP.Password != "" && over.SMTP.Host == "" && over.SMTP.User == "" {
		// 旧残缺记录：保留 env 密码
		out.SMTP.Password = base.SMTP.Password
	}
		out.SMTP.From = firstNonEmpty(over.SMTP.From, base.SMTP.From)
		out.SMTP.DevPrint = over.SMTP.DevPrint
		if over.SMTP.Host == "" && over.SMTP.User == "" && over.SMTP.From == "" && over.SMTP.Port == 0 {
			out.SMTP.DevPrint = base.SMTP.DevPrint
		}
		out.SMTP.ProxyURL = firstNonEmpty(over.SMTP.ProxyURL, base.SMTP.ProxyURL)
		out.SMTP.ProxyKey = firstNonEmpty(over.SMTP.ProxyKey, base.SMTP.ProxyKey)
		if over.SMTP.ProxyKey == "" && base.SMTP.ProxyKey != "" &&
			over.SMTP.ProxyURL == "" && over.SMTP.Delivery == "" &&
			over.SMTP.Host == "" && over.SMTP.User == "" {
			out.SMTP.ProxyKey = base.SMTP.ProxyKey
		}
		out.SMTP.Delivery = NormalizeSMTPDelivery(firstNonEmpty(over.SMTP.Delivery, base.SMTP.Delivery))
		out.Pay.PublicBaseURL = firstNonEmpty(over.Pay.PublicBaseURL, base.Pay.PublicBaseURL)
	if over.Pay.LockTTLSeconds > 0 {
		out.Pay.LockTTLSeconds = over.Pay.LockTTLSeconds
	}
	if over.Console.DefaultFeeRateBps > 0 {
		out.Console.DefaultFeeRateBps = over.Console.DefaultFeeRateBps
	}
	if over.Console.CodeTTLSeconds > 0 {
		out.Console.CodeTTLSeconds = over.Console.CodeTTLSeconds
	}
	if over.Console.RegisterEnabled != nil {
		out.Console.RegisterEnabled = over.Console.RegisterEnabled
	} else {
		out.Console.RegisterEnabled = base.Console.RegisterEnabled
	}
	out.Turnstile.SiteKey = firstNonEmpty(over.Turnstile.SiteKey, base.Turnstile.SiteKey)
	out.Turnstile.SecretKey = firstNonEmpty(over.Turnstile.SecretKey, base.Turnstile.SecretKey)
	mode := strings.ToLower(strings.TrimSpace(over.PlatformPay.Mode))
	if mode == "" {
		mode = strings.ToLower(strings.TrimSpace(base.PlatformPay.Mode))
	}
	if mode != "alipay" {
		mode = "merchant"
	}
	out.PlatformPay.Mode = mode
	out.PlatformPay.AlipayAppID = firstNonEmpty(over.PlatformPay.AlipayAppID, base.PlatformPay.AlipayAppID)
	out.PlatformPay.AlipayPrivateKey = firstNonEmpty(over.PlatformPay.AlipayPrivateKey, base.PlatformPay.AlipayPrivateKey)
	out.PlatformPay.AlipayPublicKey = firstNonEmpty(over.PlatformPay.AlipayPublicKey, base.PlatformPay.AlipayPublicKey)
	out.PlatformPay.AlipayGateway = firstNonEmpty(over.PlatformPay.AlipayGateway, base.PlatformPay.AlipayGateway)
	out.Web.AdminBasePath = NormalizeAdminBasePath(firstNonEmpty(over.Web.AdminBasePath, base.Web.AdminBasePath))
	return out
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func (r *RuntimeConfig) Snapshot() RuntimeSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snap
}

func (r *RuntimeConfig) View() RuntimeConfigView {
	s := r.Snapshot()
	r.mu.RLock()
	src := r.source
	r.mu.RUnlock()
	var v RuntimeConfigView
	v.Source = src
		v.SMTP.Host = s.SMTP.Host
		v.SMTP.Port = s.SMTP.Port
		v.SMTP.User = s.SMTP.User
		v.SMTP.From = s.SMTP.From
		v.SMTP.DevPrint = s.SMTP.DevPrint
		v.SMTP.PasswordSet = strings.TrimSpace(s.SMTP.Password) != ""
		v.SMTP.ProxyURL = strings.TrimSpace(s.SMTP.ProxyURL)
		v.SMTP.ProxyKeySet = strings.TrimSpace(s.SMTP.ProxyKey) != ""
		v.SMTP.Delivery = NormalizeSMTPDelivery(s.SMTP.Delivery)
		v.Pay = s.Pay
	v.Console.DefaultFeeRateBps = s.Console.DefaultFeeRateBps
	v.Console.CodeTTLSeconds = s.Console.CodeTTLSeconds
	v.Console.RegisterEnabled = derefBool(s.Console.RegisterEnabled, true)
	v.Turnstile.SiteKey = s.Turnstile.SiteKey
	v.Turnstile.SecretSet = strings.TrimSpace(s.Turnstile.SecretKey) != ""
	mode := strings.ToLower(strings.TrimSpace(s.PlatformPay.Mode))
	if mode != "alipay" {
		mode = "merchant"
	}
	v.PlatformPay.Mode = mode
	v.PlatformPay.AlipayAppID = s.PlatformPay.AlipayAppID
		v.PlatformPay.AlipayGateway = s.PlatformPay.AlipayGateway
		v.PlatformPay.AlipayPublicKey = s.PlatformPay.AlipayPublicKey
		v.PlatformPay.PrivateKeySet = strings.TrimSpace(s.PlatformPay.AlipayPrivateKey) != ""
		v.Web.AdminBasePath = NormalizeAdminBasePath(s.Web.AdminBasePath)
		return v
	}

	// AdminBasePath 当前生效的管理后台挂载前缀（热更新）。
	func (r *RuntimeConfig) AdminBasePath() string {
		return NormalizeAdminBasePath(r.Snapshot().Web.AdminBasePath)
	}

func (r *RuntimeConfig) SMTP() RuntimeSMTP {
	return r.Snapshot().SMTP
}

func (r *RuntimeConfig) PayPublicBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(r.Snapshot().Pay.PublicBaseURL), "/")
}

func (r *RuntimeConfig) PayLockTTLSeconds() int64 {
	ttl := r.Snapshot().Pay.LockTTLSeconds
	if ttl <= 0 {
		return 300
	}
	return ttl
}

func (r *RuntimeConfig) ConsoleCodeTTLSeconds() int64 {
	ttl := r.Snapshot().Console.CodeTTLSeconds
	if ttl <= 0 {
		return 600
	}
	return ttl
}

func (r *RuntimeConfig) ConsoleDefaultFeeRateBps() int {
	fee := r.Snapshot().Console.DefaultFeeRateBps
	if fee < 0 {
		return 100
	}
	return fee
}

// RegisterEnabled 是否开放商户自助注册；默认 true。
func (r *RuntimeConfig) RegisterEnabled() bool {
	return derefBool(r.Snapshot().Console.RegisterEnabled, true)
}

func (r *RuntimeConfig) Turnstile() RuntimeTurnstile {
	return r.Snapshot().Turnstile
}

// TurnstileEnabled 已配置 Site Key + Secret 时开启注册人机验证。
func (r *RuntimeConfig) TurnstileEnabled() bool {
	t := r.Turnstile()
	return strings.TrimSpace(t.SiteKey) != "" && strings.TrimSpace(t.SecretKey) != ""
}

func (r *RuntimeConfig) PlatformPay() RuntimePlatformPay {
	return r.Snapshot().PlatformPay
}

// PlatformPayMode 返回 merchant 或 alipay。
func (r *RuntimeConfig) PlatformPayMode() string {
	mode := strings.ToLower(strings.TrimSpace(r.PlatformPay().Mode))
	if mode == "alipay" {
		return "alipay"
	}
	return "merchant"
}

// PlatformAlipayReady 当面付模式且凭据齐全。
func (r *RuntimeConfig) PlatformAlipayReady() bool {
	p := r.PlatformPay()
	return r.PlatformPayMode() == "alipay" &&
		strings.TrimSpace(p.AlipayAppID) != "" &&
		strings.TrimSpace(p.AlipayPrivateKey) != "" &&
		strings.TrimSpace(p.AlipayPublicKey) != ""
}

func (r *RuntimeConfig) ServerMode() string {
	if r.cfg == nil {
		return "local"
	}
	return r.cfg.Server.Mode
}

func (r *RuntimeConfig) Update(ctx context.Context, patch RuntimeConfigPatch) (RuntimeConfigView, error) {
	cur := r.Snapshot()
	next := cur

	if patch.SMTP != nil {
		p := patch.SMTP
		if p.Host != nil {
			next.SMTP.Host = strings.TrimSpace(*p.Host)
		}
		if p.Port != nil && *p.Port > 0 {
			next.SMTP.Port = *p.Port
		}
		if p.User != nil {
			next.SMTP.User = strings.TrimSpace(*p.User)
		}
		if p.From != nil {
			next.SMTP.From = strings.TrimSpace(*p.From)
		}
		if p.DevPrint != nil {
			next.SMTP.DevPrint = *p.DevPrint
		}
		if p.Password != nil && *p.Password != "" {
			next.SMTP.Password = *p.Password
		}
		if p.ProxyURL != nil {
			next.SMTP.ProxyURL = strings.TrimSpace(*p.ProxyURL)
		}
		if p.ProxyKey != nil && *p.ProxyKey != "" {
			next.SMTP.ProxyKey = *p.ProxyKey
		}
		if p.Delivery != nil {
			next.SMTP.Delivery = NormalizeSMTPDelivery(*p.Delivery)
		}
	}
	if patch.Pay != nil {
		if patch.Pay.PublicBaseURL != nil {
			next.Pay.PublicBaseURL = strings.TrimSpace(*patch.Pay.PublicBaseURL)
		}
		if patch.Pay.LockTTLSeconds != nil && *patch.Pay.LockTTLSeconds > 0 {
			next.Pay.LockTTLSeconds = *patch.Pay.LockTTLSeconds
		}
	}
	if patch.Console != nil {
		if patch.Console.DefaultFeeRateBps != nil && *patch.Console.DefaultFeeRateBps >= 0 {
			next.Console.DefaultFeeRateBps = *patch.Console.DefaultFeeRateBps
		}
		if patch.Console.CodeTTLSeconds != nil && *patch.Console.CodeTTLSeconds > 0 {
			next.Console.CodeTTLSeconds = *patch.Console.CodeTTLSeconds
		}
		if patch.Console.RegisterEnabled != nil {
			next.Console.RegisterEnabled = boolPtr(*patch.Console.RegisterEnabled)
		}
	}
	if patch.Turnstile != nil {
		if patch.Turnstile.SiteKey != nil {
			next.Turnstile.SiteKey = strings.TrimSpace(*patch.Turnstile.SiteKey)
		}
		if patch.Turnstile.SecretKey != nil && *patch.Turnstile.SecretKey != "" {
			next.Turnstile.SecretKey = *patch.Turnstile.SecretKey
		}
	}
	if patch.PlatformPay != nil {
		p := patch.PlatformPay
		if p.Mode != nil {
			mode := strings.ToLower(strings.TrimSpace(*p.Mode))
			if mode != "alipay" {
				mode = "merchant"
			}
			next.PlatformPay.Mode = mode
		}
		if p.AlipayAppID != nil {
			next.PlatformPay.AlipayAppID = strings.TrimSpace(*p.AlipayAppID)
		}
		if p.AlipayPublicKey != nil {
			next.PlatformPay.AlipayPublicKey = strings.TrimSpace(*p.AlipayPublicKey)
		}
		if p.AlipayGateway != nil {
			next.PlatformPay.AlipayGateway = strings.TrimSpace(*p.AlipayGateway)
		}
		if p.AlipayPrivateKey != nil && *p.AlipayPrivateKey != "" {
			next.PlatformPay.AlipayPrivateKey = *p.AlipayPrivateKey
		}
	}
	if patch.Web != nil && patch.Web.AdminBasePath != nil {
		path := NormalizeAdminBasePath(*patch.Web.AdminBasePath)
		if err := ValidateAdminBasePath(path); err != nil {
			return RuntimeConfigView{}, err
		}
		next.Web.AdminBasePath = path
	}
	if next.SMTP.Port <= 0 {
		next.SMTP.Port = 587
	}
	next.SMTP.Delivery = NormalizeSMTPDelivery(next.SMTP.Delivery)
	next.Web.AdminBasePath = NormalizeAdminBasePath(next.Web.AdminBasePath)
	b, err := json.Marshal(next)
	if err != nil {
		return RuntimeConfigView{}, err
	}
	if err := r.upsert(ctx, string(b)); err != nil {
		return RuntimeConfigView{}, err
	}
	r.mu.Lock()
	r.snap = next
	r.source = "db"
	r.mu.Unlock()
	if r.log != nil {
		r.log.Info(ctx, "runtime config updated")
	}
	return r.View(), nil
}

func (r *RuntimeConfig) upsert(ctx context.Context, val string) error {
	row, err := r.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(SettingRuntimeConfig)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			id, err := snowflake.NextID()
			if err != nil {
				return err
			}
			_, err = r.db.Ent().PlatformSetting.Create().
				SetID(id).
				SetKey(SettingRuntimeConfig).
				SetValue(val).
				Save(ctx)
			return err
		}
		return err
	}
	_, err = r.db.Ent().PlatformSetting.UpdateOneID(row.ID).SetValue(val).Save(ctx)
	return err
}

// NormalizeSMTPDelivery：auto | direct | proxy；非法值回落 auto。
func NormalizeSMTPDelivery(d string) string {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case "direct", "proxy":
		return strings.ToLower(strings.TrimSpace(d))
	default:
		return "auto"
	}
}

// NormalizeAdminBasePath 规范管理后台前缀：以 / 开头、无尾斜杠；空则默认 /admin_mqpay。
func NormalizeAdminBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/admin_mqpay"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" || p == "/" {
		return "/admin_mqpay"
	}
	return p
}

// ValidateAdminBasePath 禁止占用系统路由前缀。
func ValidateAdminBasePath(p string) error {
	p = NormalizeAdminBasePath(p)
	forbidden := []string{
		"/api", "/app", "/console", "/checkout", "/demo", "/download",
		"/healthz", "/version", "/install", "/submit", "/mapi",
	}
	for _, f := range forbidden {
		if p == f || strings.HasPrefix(p, f+"/") {
			return fmt.Errorf("admin_base_path 不能占用系统路径 %s", f)
		}
	}
	return nil
}
