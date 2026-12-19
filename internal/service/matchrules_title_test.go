package service

import (
	"encoding/json"
	"testing"
)

func TestTitleAllowedForChannel(t *testing.T) {
	rules := DefaultAppMatchRules()
	if !TitleAllowedForChannel(rules, "alipay", "你已成功收款0.80元") {
		t.Fatal("official alipay title should pass")
	}
	if !TitleAllowedForChannel(rules, "alipay", "店员通") {
		t.Fatal("alipay dianyuantong title should pass")
	}
	if TitleAllowedForChannel(rules, "alipay", "张三") {
		t.Fatal("friend chat title must be rejected")
	}
	if !TitleAllowedForChannel(rules, "wechat", "微信收款助手") {
		t.Fatal("wechat assistant title should pass")
	}
	if TitleAllowedForChannel(rules, "wechat", "") {
		t.Fatal("empty title must be rejected when channel has templates")
	}
	if rules.Version != 5 {
		t.Fatalf("default version want 5 got %d", rules.Version)
	}
	found := false
	for _, tpl := range rules.Templates {
		if tpl.ID == "alipay_dianyuantong" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("missing alipay_dianyuantong template")
	}
	for _, kw := range rules.IgnoreKeywords {
		if kw == "提现" || kw == "账单" || kw == "活动" || kw == "月度" {
			t.Fatalf("bare ignore keyword still present: %q", kw)
		}
	}
}

func TestMatchRulesNeedV4Reset(t *testing.T) {
	old := `{"version":2,"ignore_keywords":["提现","账单"],"match_keywords":["收款"]}`
	var parsed AppMatchRules
	if err := json.Unmarshal([]byte(old), &parsed); err != nil {
		t.Fatal(err)
	}
	if !matchRulesNeedV4Reset(old, parsed) {
		t.Fatal("v2 with bare ignore should need reset")
	}
	v4 := `{"version":4,"ignore_keywords":["提现到账"],"templates":[{"id":"t1","channel":"wechat","pkg":"com.tencent.mm","title_equals":["微信收款助手"]}]}`
	var v4Parsed AppMatchRules
	if err := json.Unmarshal([]byte(v4), &v4Parsed); err != nil {
		t.Fatal(err)
	}
	if !matchRulesNeedV4Reset(v4, v4Parsed) {
		t.Fatal("v4 without dianyuantong should need reset to v5")
	}
	fresh, err := json.Marshal(DefaultAppMatchRules())
	if err != nil {
		t.Fatal(err)
	}
	if matchRulesNeedV4Reset(string(fresh), DefaultAppMatchRules()) {
		t.Fatal("v5 default should not need reset")
	}
}
