package epay

import "testing"

func TestSignGolden(t *testing.T) {
	// 与 CF Worker 常见商户参数对齐的黄金向量
	params := map[string]string{
		"money":        "1.00",
		"name":         "test",
		"notify_url":   "https://example.com/n",
		"out_trade_no": "T202601010001",
		"pid":          "10001",
		"return_url":   "https://example.com/r",
		"type":         "alipay",
		"sign":         "ignored",
		"sign_type":    "MD5",
		"empty_skip":   "",
	}
	key := "test_secret_key"
	wantStr := "money=1.00&name=test&notify_url=https://example.com/n&out_trade_no=T202601010001&pid=10001&return_url=https://example.com/r&type=alipay"
	if got := SignString(params); got != wantStr {
		t.Fatalf("SignString=\n%s\nwant\n%s", got, wantStr)
	}
	sig := Sign(params, key)
	if len(sig) != 32 {
		t.Fatalf("sign len=%d", len(sig))
	}
	params["sign"] = sig
	if !Verify(params, key) {
		t.Fatal("Verify failed")
	}
	params["sign"] = "deadbeef"
	if Verify(params, key) {
		t.Fatal("Verify should fail")
	}
}

func TestYuanToFen(t *testing.T) {
	cases := map[string]int{
		"1":     100,
		"1.0":   100,
		"1.00":  100,
		"0.01":  1,
		"12.34": 1234,
	}
	for in, want := range cases {
		got, ok := YuanToFen(in)
		if !ok || got != want {
			t.Fatalf("YuanToFen(%q)=%d,%v want %d,true", in, got, ok, want)
		}
	}
	if _, ok := YuanToFen("1.001"); ok {
		t.Fatal("3 decimals should fail")
	}
	if _, ok := YuanToFen("-1"); ok {
		t.Fatal("negative should fail")
	}
}

func TestTypeToChannel(t *testing.T) {
	cases := map[string]string{
		"wxpay":  "wechat",
		"wechat": "wechat",
		"1":      "wechat",
		"alipay": "alipay",
		"rmbpay": "dcep",
		"rmb":    "dcep",
		"4":      "dcep",
		"dcep":   "dcep",
	}
	for in, want := range cases {
		got, ok := TypeToChannel(in)
		if !ok || got != want {
			t.Fatalf("TypeToChannel(%q)=%q,%v want %q", in, got, ok, want)
		}
	}
	if _, ok := TypeToChannel("qqpay"); ok {
		t.Fatal("qqpay unsupported")
	}
}
