package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mqpay/api/ent"
	"mqpay/api/ent/platformsetting"
	"mqpay/api/internal/pkg/appregex"
	"mqpay/api/internal/snowflake"
)

const SettingAppMatchRules = "app_payment_match_rules"

// AppMatchRules App 通知匹配规则（忽略 → 模板/关键词 → 清洗 → 金额）。
// 忽略词勿用裸短词（提现/账单/活动）；App 端强收款词可覆盖忽略，防营销尾巴误杀。
// 兼容旧字段 receive_keywords / outbound_keywords（读入时归一）。
type AppMatchRules struct {
	Version          int               `json:"version"`
	UpdatedAt        string            `json:"updated_at,omitempty"`
	WatchPackages    map[string]string `json:"watch_packages"`
	IgnoreKeywords   []string          `json:"ignore_keywords"`
	MatchKeywords    []string          `json:"match_keywords"`
	SanitizePatterns []string          `json:"sanitize_patterns"`
	AmountPatterns   []AmountPattern   `json:"amount_patterns"`
	Templates        []MatchTemplate   `json:"templates"`

	// 旧字段：仅反序列化兼容，写出时不带
	ReceiveKeywords  []string `json:"receive_keywords,omitempty"`
	OutboundKeywords []string `json:"outbound_keywords,omitempty"`
}

type AmountPattern struct {
	Name  string `json:"name"`
	Regex string `json:"regex"`
	Group int    `json:"group"` // 捕获组，默认 1
}

// MatchTemplate 渠道收款模板（对齐 vmq MatchRule）。
type MatchTemplate struct {
	ID                 string   `json:"id"`
	Channel            string   `json:"channel"`
	Pkg                string   `json:"pkg"`
	TitleEquals        []string `json:"title_equals"`
	TitleContains      []string `json:"title_contains"`
	ContentContainsAny []string `json:"content_contains_any"`
	MoneyFrom          string   `json:"money_from"` // title | content
}

func DefaultAppMatchRules() AppMatchRules {
	return AppMatchRules{
		Version: 5,
		WatchPackages: map[string]string{
			"wechat": "com.tencent.mm",
			"alipay": "com.eg.android.AlipayGphone",
			"dcep":   "cn.gov.pbc.dcep",
		},
		IgnoreKeywords: []string{
			// 勿用裸「提现」：营销尾巴「收钱提现免费」会误杀真收款
			"提现到账", "提现成功", "发起提现", "申请提现", "提现到", "零钱提现",
			"经营账户提现", "已打款", "转入零钱", "转入银行卡",
			"结算到账", "佣金到账",
			"你已支付", "你支付了", "付款成功", "支付成功", "已付款",
			"转账成功", "向商家付款", "付款给",
			// 勿用裸「账单」「活动」「月度」：收款通知常带「查看账单」等尾巴
			"服务通知", "对账单", "月度账单", "账单待确认", "电子账单",
			"碰一下", "0元领", "限量发放", "恢复原价",
			"昨日收款", "今日收款", "笔，总计", "笔总计",
			"红包封面", "好友推荐", "新的朋友", "语音通话", "视频通话",
			"正在通话", "表情包", "拍了拍",
		},
		MatchKeywords: []string{
			"收款助手", "收款商业版", "成功收款", "已收款", "收款到账",
			"个人收款码", "二维码收款", "收钱码",
			"向你付款", "付款给你", "扫码向你付款", "通过扫码向你付款",
			"数字钱包", "数字人民币钱包", "数字人民币",
			"收到一笔", "收款", "到账", "收钱", "入账",
		},
		SanitizePatterns: []string{
			`\[\s*\d+\s*条\s*]`,
			`\d+\s*条消息`,
			`\d+\s*条新消息`,
		},
		AmountPatterns: []AmountPattern{
			{
				Name:  "yuan",
				Regex: `(?<![0-9.])([0-9]+(?:\.[0-9]{1,2})?)\s*元(?!\s*条)`,
				Group: 1,
			},
			{
				Name:  "currency",
				Regex: `[¥￥]\s*([0-9]+(?:\.[0-9]{1,2})?)`,
				Group: 1,
			},
		},
		Templates: defaultMatchTemplates(),
	}
}

func defaultMatchTemplates() []MatchTemplate {
	return []MatchTemplate{
		{
			ID: "alipay_success_title", Channel: "alipay", Pkg: "com.eg.android.AlipayGphone",
			TitleContains: []string{"你已成功收款"}, MoneyFrom: "title",
		},
		{
			ID: "alipay_qrcode", Channel: "alipay", Pkg: "com.eg.android.AlipayGphone",
			TitleEquals: []string{"收钱码"}, MoneyFrom: "content",
		},
		{
			ID: "alipay_pay_notify", Channel: "alipay", Pkg: "com.eg.android.AlipayGphone",
			TitleEquals: []string{"收款通知"}, ContentContainsAny: []string{"通过扫码向你付款"}, MoneyFrom: "content",
		},
		// 商家「店员通」：标题固定「店员通」，金额在正文「支付宝成功收款xx元」
		{
			ID: "alipay_dianyuantong", Channel: "alipay", Pkg: "com.eg.android.AlipayGphone",
			TitleEquals: []string{"店员通"}, ContentContainsAny: []string{"成功收款"}, MoneyFrom: "content",
		},
		{
			ID: "wechat_pay", Channel: "wechat", Pkg: "com.tencent.mm",
			TitleEquals: []string{"微信支付"}, ContentContainsAny: []string{"微信支付收款", "二维码赞赏到账"}, MoneyFrom: "content",
		},
		{
			ID: "wechat_assistant", Channel: "wechat", Pkg: "com.tencent.mm",
			TitleEquals: []string{"微信收款助手"}, ContentContainsAny: []string{"微信支付收款", "收款到账", "个人收款码"}, MoneyFrom: "content",
		},
		{
			ID: "wechat_biz", Channel: "wechat", Pkg: "com.tencent.mm",
			TitleEquals: []string{"微信收款商业版"}, ContentContainsAny: []string{"收款"}, MoneyFrom: "content",
		},
		{
			ID: "dcep_notify", Channel: "dcep", Pkg: "cn.gov.pbc.dcep",
			TitleEquals: []string{"收款通知"}, ContentContainsAny: []string{"数字钱包", "数字人民币钱包"}, MoneyFrom: "content",
		},
	}
}

func (s *PlatformService) GetAppMatchRules(ctx context.Context) (AppMatchRules, error) {
	row, err := s.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(SettingAppMatchRules)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return DefaultAppMatchRules(), nil
		}
		return AppMatchRules{}, err
	}
	raw := strings.TrimSpace(row.Value)
	if raw == "" {
		return DefaultAppMatchRules(), nil
	}
	var rules AppMatchRules
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return DefaultAppMatchRules(), nil
	}
	// 旧库：version<5 / 无 templates / 仍含裸忽略词 → 一次性重置为当前默认并落库
	if matchRulesNeedV4Reset(raw, rules) {
		return s.ResetAppMatchRules(ctx)
	}
	return normalizeMatchRules(rules), nil
}

// matchRulesNeedV4Reset 判断存库 JSON 是否仍是当前默认之前形态（需自动重置；含缺店员通的 v4）。
func matchRulesNeedV4Reset(raw string, parsed AppMatchRules) bool {
	if parsed.Version > 0 && parsed.Version < 5 {
		return true
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &probe); err == nil {
		if _, ok := probe["templates"]; !ok {
			return true
		}
	}
	for _, kw := range parsed.IgnoreKeywords {
		switch strings.TrimSpace(kw) {
		case "提现", "账单", "活动", "月度":
			return true
		}
	}
	return false
}

func (s *PlatformService) SetAppMatchRules(ctx context.Context, in AppMatchRules) (AppMatchRules, error) {
	// 保存前先清洗金额正则；空列表不得静默回填默认，需明确拒绝。
	cleanedAmounts := cleanAmountPatterns(in.AmountPatterns)
	if len(cleanedAmounts) == 0 {
		return AppMatchRules{}, fmt.Errorf("%w: amount_patterns_required", ErrInvalid)
	}
	in.AmountPatterns = cleanedAmounts
	rules := normalizeMatchRules(in)
	if err := validateMatchRules(rules); err != nil {
		return AppMatchRules{}, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	rules.UpdatedAt = time.Now().Format(time.RFC3339)
	if rules.Version <= 0 {
		rules.Version = 1
	}
	// 写出时去掉兼容字段
	rules.ReceiveKeywords = nil
	rules.OutboundKeywords = nil
	b, err := json.Marshal(rules)
	if err != nil {
		return AppMatchRules{}, err
	}
	if err := s.upsertSetting(ctx, SettingAppMatchRules, string(b)); err != nil {
		return AppMatchRules{}, err
	}
	return rules, nil
}

func (s *PlatformService) ResetAppMatchRules(ctx context.Context) (AppMatchRules, error) {
	rules := DefaultAppMatchRules()
	rules.UpdatedAt = time.Now().Format(time.RFC3339)
	return s.SetAppMatchRules(ctx, rules)
}

func (s *PlatformService) upsertSetting(ctx context.Context, key, val string) error {
	row, err := s.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(key)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			id, err := snowflake.NextID()
			if err != nil {
				return err
			}
			_, err = s.db.Ent().PlatformSetting.Create().
				SetID(id).
				SetKey(key).
				SetValue(val).
				Save(ctx)
			return err
		}
		return err
	}
	_, err = s.db.Ent().PlatformSetting.UpdateOneID(row.ID).SetValue(val).Save(ctx)
	return err
}

func normalizeMatchRules(in AppMatchRules) AppMatchRules {
	def := DefaultAppMatchRules()
	out := in
	if out.Version <= 0 {
		out.Version = def.Version
	}
	if len(out.WatchPackages) == 0 {
		out.WatchPackages = def.WatchPackages
	}

	// 兼容旧 receive_keywords → match_keywords
	out.MatchKeywords = cleanStrings(out.MatchKeywords)
	if len(out.MatchKeywords) == 0 {
		out.MatchKeywords = cleanStrings(out.ReceiveKeywords)
	}
	if len(out.MatchKeywords) == 0 {
		out.MatchKeywords = def.MatchKeywords
	}

	// 忽略 + 旧 outbound 合并
	out.IgnoreKeywords = cleanStrings(append(out.IgnoreKeywords, out.OutboundKeywords...))
	out.SanitizePatterns = cleanStrings(out.SanitizePatterns)

	out.ReceiveKeywords = nil
	out.OutboundKeywords = nil

	cleaned := cleanAmountPatterns(out.AmountPatterns)
	if len(cleaned) == 0 {
		cleaned = def.AmountPatterns
	}
	out.AmountPatterns = cleaned

	// nil → 默认模板；显式空数组 → 走兼容 match_keywords
	if out.Templates == nil {
		out.Templates = append([]MatchTemplate(nil), def.Templates...)
	} else {
		out.Templates = cleanTemplates(out.Templates)
	}
	return out
}

func cleanTemplates(in []MatchTemplate) []MatchTemplate {
	out := make([]MatchTemplate, 0, len(in))
	for i, t := range in {
		t.ID = strings.TrimSpace(t.ID)
		t.Channel = strings.ToLower(strings.TrimSpace(t.Channel))
		t.Pkg = strings.TrimSpace(t.Pkg)
		if t.Channel == "" || t.Pkg == "" {
			continue
		}
		if t.ID == "" {
			t.ID = fmt.Sprintf("t%d", i+1)
		}
		t.TitleEquals = cleanStrings(t.TitleEquals)
		t.TitleContains = cleanStrings(t.TitleContains)
		t.ContentContainsAny = cleanStrings(t.ContentContainsAny)
		mf := strings.ToLower(strings.TrimSpace(t.MoneyFrom))
		if mf == "title" {
			t.MoneyFrom = "title"
		} else {
			t.MoneyFrom = "content"
		}
		out = append(out, t)
	}
	return out
}

func cleanAmountPatterns(in []AmountPattern) []AmountPattern {
	cleaned := make([]AmountPattern, 0, len(in))
	for _, p := range in {
		p.Name = strings.TrimSpace(p.Name)
		p.Regex = strings.TrimSpace(p.Regex)
		if p.Regex == "" {
			continue
		}
		if p.Group <= 0 {
			p.Group = 1
		}
		if p.Name == "" {
			p.Name = fmt.Sprintf("p%d", len(cleaned)+1)
		}
		cleaned = append(cleaned, p)
	}
	return cleaned
}

func validateMatchRules(rules AppMatchRules) error {
	if len(rules.Templates) == 0 && len(rules.MatchKeywords) == 0 {
		return fmt.Errorf("templates or match_keywords required")
	}
	if len(rules.AmountPatterns) == 0 {
		return fmt.Errorf("amount_patterns_required")
	}
	// App 使用 Java 正则（含环视）；服务端用纯 Go 的 regexp2 做同等能力校验。
	for _, p := range rules.AmountPatterns {
		if strings.TrimSpace(p.Regex) == "" {
			return fmt.Errorf("amount_patterns_required")
		}
		if err := appregex.Validate(p.Regex); err != nil {
			return fmt.Errorf("bad amount pattern %q: %v", p.Name, err)
		}
	}
	for _, pat := range rules.SanitizePatterns {
		if err := appregex.Validate(pat); err != nil {
			return fmt.Errorf("bad sanitize pattern: %v", err)
		}
	}
	for _, t := range rules.Templates {
		if len(t.TitleEquals) == 0 && len(t.TitleContains) == 0 {
			return fmt.Errorf("template %q needs title_equals or title_contains", t.ID)
		}
	}
	return nil
}

func cleanStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// TitleAllowedForChannel 校验推送 title 是否命中该渠道任一模板的标题约束。
// 无该渠道模板时放行；有模板时 title 必填，空标题一律拒绝。
func TitleAllowedForChannel(rules AppMatchRules, channel, title string) bool {
	ch := strings.ToLower(strings.TrimSpace(channel))
	list := make([]MatchTemplate, 0)
	for _, t := range rules.Templates {
		if t.Channel == ch {
			list = append(list, t)
		}
	}
	if len(list) == 0 {
		return true
	}
	t := strings.TrimSpace(title)
	if t == "" {
		return false
	}
	for _, tpl := range list {
		if templateTitleMatches(tpl, t) {
			return true
		}
	}
	return false
}

func templateTitleMatches(tpl MatchTemplate, title string) bool {
	eq := tpl.TitleEquals
	ct := tpl.TitleContains
	switch {
	case len(eq) > 0 && len(ct) > 0:
		for _, s := range eq {
			if title == s {
				return true
			}
		}
		for _, s := range ct {
			if strings.Contains(title, s) {
				return true
			}
		}
		return false
	case len(eq) > 0:
		for _, s := range eq {
			if title == s {
				return true
			}
		}
		return false
	case len(ct) > 0:
		for _, s := range ct {
			if strings.Contains(title, s) {
				return true
			}
		}
		return false
	default:
		return true
	}
}
