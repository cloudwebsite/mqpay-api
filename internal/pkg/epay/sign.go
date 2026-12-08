package epay

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"sort"
	"strings"
)

// SignString 易支付标准签名串：剔除 sign/sign_type 与空值 → key 升序 → k=v&k=v。
// 与 CF Worker epaySignString 对齐。
func SignString(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "sign" || k == "sign_type" {
			continue
		}
		if v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	return strings.Join(parts, "&")
}

// Sign md5(签名串 + 商户 key)，小写 hex。
func Sign(params map[string]string, key string) string {
	sum := md5.Sum([]byte(SignString(params) + key))
	return hex.EncodeToString(sum[:])
}

// Verify 校验易支付 MD5 签名（大小写不敏感）。
func Verify(params map[string]string, key string) bool {
	got := strings.TrimSpace(params["sign"])
	if got == "" {
		return false
	}
	want := Sign(params, key)
	a := []byte(strings.ToLower(got))
	b := []byte(strings.ToLower(want))
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}
