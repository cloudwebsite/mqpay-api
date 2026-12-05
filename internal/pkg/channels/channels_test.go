package channels

import (
	"testing"
)

func TestCanonicalAliases(t *testing.T) {
	cases := map[string]string{
		"wechat": "wechat",
		"wx":     "wechat",
		"wxpay":  "wechat",
		"1":      "wechat",
		"alipay": "alipay",
		"zfb":    "alipay",
		"ali":    "alipay",
		"2":      "alipay",
		"dcep":   "dcep",
		"rmb":    "dcep",
		"rmbpay": "dcep",
		"4":      "dcep",
	}
	for in, want := range cases {
		got, ok := Canonical(in)
		if !ok || got != want {
			t.Fatalf("Canonical(%q)=%q,%v want %q,true", in, got, ok, want)
		}
	}
	if _, ok := Canonical("qq"); ok {
		t.Fatal("qq should be rejected")
	}
}

func TestNormalizeIncludesDcep(t *testing.T) {
	joined, list, err := Normalize([]string{"dcep", "wechat", "rmbpay", "alipay"})
	if err != nil {
		t.Fatal(err)
	}
	if joined != "alipay,dcep,wechat" {
		t.Fatalf("joined=%q", joined)
	}
	if len(list) != 3 {
		t.Fatalf("list=%v", list)
	}
}

func TestLabelDcep(t *testing.T) {
	if got := Label("dcep,wechat"); got != "数字人民币 + 微信" {
		t.Fatalf("Label=%q", got)
	}
	if Name("rmbpay") != "数字人民币" {
		t.Fatalf("Name(rmbpay)=%q", Name("rmbpay"))
	}
}
