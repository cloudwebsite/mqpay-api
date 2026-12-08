package channels

import (
	"fmt"
	"sort"
	"strings"
)

var allowed = map[string]struct{}{
	"wechat": {},
	"alipay": {},
	"dcep":   {},
}

// Canonical 归一渠道 id：别名（wx/rmbpay/数字 type）→ wechat/alipay/dcep。
func Canonical(raw string) (string, bool) {
	ch := canonicalizeOne(raw)
	_, ok := allowed[ch]
	return ch, ok
}

// Allowed 判断是否为支持渠道（含别名输入）。
func Allowed(raw string) bool {
	_, ok := Canonical(raw)
	return ok
}

	func canonicalizeOne(raw string) string {
		ch := strings.ToLower(strings.TrimSpace(raw))
		switch ch {
		case "wx", "wxpay", "1":
			return "wechat"
		case "zfb", "ali", "2":
			return "alipay"
		case "rmb", "rmbpay", "4":
			return "dcep"
		default:
			return ch
		}
	}

// Normalize 去重、校验、排序后以逗号拼接存储，如 "alipay,dcep,wechat"。
func Normalize(in []string) (string, []string, error) {
	seen := map[string]struct{}{}
	out := make([]string, 0, 3)
	for _, raw := range in {
		ch, ok := Canonical(raw)
		if !ok {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			return "", nil, fmt.Errorf("invalid channel: %s", strings.TrimSpace(raw))
		}
		if _, dup := seen[ch]; dup {
			continue
		}
		seen[ch] = struct{}{}
		out = append(out, ch)
	}
	if len(out) == 0 {
		return "", nil, fmt.Errorf("channels required")
	}
	sort.Strings(out)
	return strings.Join(out, ","), out, nil
}

// Parse 解析存储值（兼容旧单渠道）。
func Parse(stored string) []string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return nil
	}
	parts := strings.Split(stored, ",")
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, p := range parts {
		ch, ok := Canonical(p)
		if !ok {
			continue
		}
		if _, dup := seen[ch]; dup {
			continue
		}
		seen[ch] = struct{}{}
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

func Supports(stored, want string) bool {
	want, ok := Canonical(want)
	if !ok {
		return false
	}
	for _, ch := range Parse(stored) {
		if ch == want {
			return true
		}
	}
	return false
}

func Label(stored string) string {
	list := Parse(stored)
	names := make([]string, 0, len(list))
	for _, ch := range list {
		names = append(names, Name(ch))
	}
	if len(names) == 0 {
		return "—"
	}
	return strings.Join(names, " + ")
}

// Name 单渠道中文名。
func Name(ch string) string {
	ch, _ = Canonical(ch)
	switch ch {
	case "wechat":
		return "微信"
	case "alipay":
		return "支付宝"
	case "dcep":
		return "数字人民币"
	default:
		if ch == "" {
			return "—"
		}
		return ch
	}
}
