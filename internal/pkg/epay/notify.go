package epay

import (
	"fmt"
	"net/url"
	"strings"

	"mqpay/api/internal/pkg/channels"
)

const (
	NotifyStyleEpay = "epay"
	NotifyStyleOpen = "open"
)

// ChannelToTypeName 通知/回跳用的 type 字符串（与 CF payTypeToName 对齐：数币为 rmb）。
func ChannelToTypeName(ch string) string {
	ch, _ = channels.Canonical(ch)
	switch ch {
	case "wechat":
		return "wxpay"
	case "alipay":
		return "alipay"
	case "dcep":
		return "rmb"
	default:
		return ch
	}
}

// NotifyParams 易支付异步/同步共用参数（未签名）。
type NotifyParams struct {
	PID         string
	Type        string
	OutTradeNo  string
	TradeNo     string
	Money       string
	ReallyMoney string
	Name        string
	Sitename    string
	Param       string
}

func (p NotifyParams) Map() map[string]string {
	m := map[string]string{
		"pid":          p.PID,
		"type":         p.Type,
		"out_trade_no": p.OutTradeNo,
		"trade_no":     p.TradeNo,
		"trade_status": "TRADE_SUCCESS",
		"money":        p.Money,
		"really_money": p.ReallyMoney,
		"name":         p.Name,
		"sitename":     p.Sitename,
	}
	if strings.TrimSpace(p.Param) != "" {
		m["param"] = p.Param
	}
	return m
}

// BuildNotifyQuery 签名并拼成 query string（不含前导 ?）。
func BuildNotifyQuery(p NotifyParams, key string) string {
	params := p.Map()
	sign := Sign(params, key)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	q.Set("sign", sign)
	q.Set("sign_type", "MD5")
	return q.Encode()
}

// AppendQuery 把 query 接到 URL 上。
func AppendQuery(rawURL, query string) string {
	rawURL = strings.TrimSpace(rawURL)
	query = strings.TrimSpace(query)
	if rawURL == "" || query == "" {
		return rawURL
	}
	if strings.Contains(rawURL, "?") {
		return rawURL + "&" + query
	}
	return rawURL + "?" + query
}

// IsNotifySuccessBody 默认认纯文本 success，兼认 ok；不认 JSON code=1。
func IsNotifySuccessBody(body string) bool {
	b := strings.ToLower(strings.TrimSpace(body))
	return b == "success" || b == "ok"
}

// FormatTradeNo 平台订单号字符串。
func FormatTradeNo(id int64) string {
	return fmt.Sprintf("%d", id)
}
