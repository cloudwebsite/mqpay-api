package appregex

import "testing"

func TestCompileLookaround(t *testing.T) {
	pat := `(?<![0-9.])([0-9]+(?:\.[0-9]{1,2})?)\s*元(?!\s*条)`
	re, err := Compile(pat)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ok, err := re.MatchString("成功收款 12.50 元")
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if !ok {
		t.Fatal("expected match")
	}
	ok, err = re.MatchString("2元条消息")
	if err != nil {
		t.Fatalf("match2: %v", err)
	}
	if ok {
		t.Fatal("expected no match for 元条 noise")
	}
}
