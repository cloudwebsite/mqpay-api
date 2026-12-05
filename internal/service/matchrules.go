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

// AppMatchRules App 通知匹配规则（四步：忽略 → 匹配 → 清洗 → 金额）。
// 兼容旧字段 receive_keywords / outbound_keywords（读入时归一）。
type AppMatchRules struct {
	Version          int               `json:"version"`
	UpdatedAt        string            `json:"updated_at,omitempty"`
	WatchPackages    map[string]string `json:"watch_packages"`
	IgnoreKeywords   []string          `json:"ignore_keywords"`
	MatchKeywords    []string          `json:"match_keywords"`
	SanitizePatterns []string          `json:"sanitize_patterns"`
	AmountPatterns   []AmountPattern   `json:"amount_patterns"`

	// 旧字段：仅反序列化兼容，写出时不带
	ReceiveKeywords  []string `json:"receive_keywords,omitempty"`
	OutboundKeywords []string `json:"outbound_keywords,omitempty"`
}

type AmountPattern struct {
	Name  string `json:"name"`
	Regex string `json:"regex"`
	Group int    `json:"group"` // 捕获组，默认 1
}

func DefaultAppMatchRules() AppMatchRules {
	return AppMatchRules{
		Version: 2,
		WatchPackages: map[string]string{
			"wechat": "com.tencent.mm",
			"alipay": "com.eg.android.AlipayGphone",
			"dcep":   "cn.gov.pbc.dcep",
		},
		IgnoreKeywords: []string{
			"提现", "已打款", "转入零钱", "转入银行卡",
			"经营账户提现", "结算到账", "佣金到账",
			"你已支付", "你支付了", "付款成功", "支付成功", "已付款",
			"转账成功", "向商家付款", "付款给",
			"服务通知", "账单", "对账单", "月度", "活动",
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
	return normalizeMatchRules(rules), nil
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
	if len(rules.MatchKeywords) == 0 {
		return fmt.Errorf("match_keywords required")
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
