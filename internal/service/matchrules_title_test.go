package service

import "testing"

func TestTitleAllowedForChannel(t *testing.T) {
	rules := DefaultAppMatchRules()
	if !TitleAllowedForChannel(rules, "alipay", "你已成功收款0.80元") {
		t.Fatal("official alipay title should pass")
	}
	if TitleAllowedForChannel(rules, "alipay", "张三") {
		t.Fatal("friend chat title must be rejected")
	}
	if !TitleAllowedForChannel(rules, "wechat", "微信收款助手") {
		t.Fatal("wechat assistant title should pass")
	}
	if !TitleAllowedForChannel(rules, "wechat", "") {
		t.Fatal("empty title transition should pass")
	}
	if rules.Version != 4 {
		t.Fatalf("default version want 4 got %d", rules.Version)
	}
	for _, kw := range rules.IgnoreKeywords {
		if kw == "提现" || kw == "账单" || kw == "活动" || kw == "月度" {
			t.Fatalf("bare ignore keyword still present: %q", kw)
		}
	}
}
