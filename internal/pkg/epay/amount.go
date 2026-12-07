package epay

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"mqpay/api/internal/pkg/channels"
)

var yuanRe = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)

// YuanToFen 元字符串 → 分；非法返回 ok=false。
func YuanToFen(yuan string) (int, bool) {
	yuan = strings.TrimSpace(yuan)
	if !yuanRe.MatchString(yuan) {
		return 0, false
	}
	parts := strings.SplitN(yuan, ".", 2)
	yuanPart, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, false
	}
	fen := yuanPart * 100
	if len(parts) == 2 {
		dec := parts[1]
		for len(dec) < 2 {
			dec += "0"
		}
		d, err := strconv.Atoi(dec[:2])
		if err != nil {
			return 0, false
		}
		fen += d
	}
	return fen, true
}

// FenToYuan 分 → 元（两位小数）。
func FenToYuan(fen int) string {
	sign := ""
	if fen < 0 {
		sign = "-"
		fen = -fen
	}
	return fmt.Sprintf("%s%d.%02d", sign, fen/100, fen%100)
}

// TypeToChannel 易支付 type / 别名 → 内部渠道（rmbpay→dcep）。
func TypeToChannel(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	// 不支持 QQ（无收款码能力）；与 CF/Android 白名单一致
	low := strings.ToLower(raw)
	if low == "qqpay" || low == "qq" || low == "3" {
		return "", false
	}
	return channels.Canonical(raw)
}

// ChannelToPayType 内部渠道 → 易支付数字 type（展示用）。
func ChannelToPayType(ch string) int {
	ch, _ = channels.Canonical(ch)
	switch ch {
	case "wechat":
		return 1
	case "alipay":
		return 2
	case "dcep":
		return 4
	default:
		return 0
	}
}
