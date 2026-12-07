package epay

import (
	"strings"
	"testing"
)

func TestIsNotifySuccessBody(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"success", true},
		{"  SUCCESS  ", true},
		{"ok", true},
		{"OK", true},
		{"{\"code\":1}", false},
		{"fail", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsNotifySuccessBody(c.in); got != c.want {
			t.Fatalf("IsNotifySuccessBody(%q)=%v want %v", c.in, got, c.want)
		}
	}
}

func TestBuildNotifyQueryStable(t *testing.T) {
	q := BuildNotifyQuery(NotifyParams{
		PID: "mq_abc", Type: "alipay", OutTradeNo: "T1", TradeNo: "9",
		Money: "1.00", ReallyMoney: "1.01", Name: "n", Sitename: "s",
	}, "secret")
	for _, part := range []string{"sign=", "sign_type=MD5", "trade_status=TRADE_SUCCESS"} {
		if !strings.Contains(q, part) {
			t.Fatalf("missing %q in %s", part, q)
		}
	}
	u := AppendQuery("https://m.example/cb", q)
	if u != "https://m.example/cb?"+q {
		t.Fatalf("append: %s", u)
	}
}
