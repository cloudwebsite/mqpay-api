package secrethash

import (
	"fmt"
	"strings"
)

// NewAccessKey 生成公开 Access Key，形如 mq_ + 16 位 hex（与 API Secret 独立）。
func NewAccessKey() (string, error) {
	token, err := RandomToken(8)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("mq_%s", token), nil
}

// ValidAccessKey 校验是否为设计约定的 mq_ + 16 hex。
func ValidAccessKey(key string) bool {
	return validPrefixedKey(key, "mq_")
}

// NormalizeAccessKey 将历史 nk_ 前缀迁为 mq_；已是 mq_ 则原样返回；其它格式返回空表示需重生。
func NormalizeAccessKey(key string) string {
	key = strings.TrimSpace(key)
	if ValidAccessKey(key) {
		return key
	}
	if validPrefixedKey(key, "nk_") {
		return "mq_" + key[3:]
	}
	return ""
}

// AccessKeyLookupCandidates 开放鉴权查找：兼容尚未迁移的 nk_ 与已迁 mq_。
func AccessKeyLookupCandidates(key string) []string {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	out := []string{key}
	if validPrefixedKey(key, "nk_") {
		out = append(out, "mq_"+key[3:])
	} else if validPrefixedKey(key, "mq_") {
		out = append(out, "nk_"+key[3:])
	}
	return out
}

func validPrefixedKey(key, prefix string) bool {
	if !strings.HasPrefix(key, prefix) || len(key) != len(prefix)+16 {
		return false
	}
	for _, c := range key[len(prefix):] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
