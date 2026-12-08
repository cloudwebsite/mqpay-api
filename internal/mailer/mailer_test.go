package mailer

import "testing"

func TestNormalizeProxyMailURL(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"https://mail.example.com", "https://mail.example.com/mail"},
		{"https://mail.example.com/", "https://mail.example.com/mail"},
		{"https://mail.example.com/mail", "https://mail.example.com/mail"},
		{"https://mail.example.com/mail/", "https://mail.example.com/mail"},
		{"https://mail.example.com/api/mail", "https://mail.example.com/api/mail"},
	}
	for _, c := range cases {
		got := normalizeProxyMailURL(c.in)
		if got != c.want {
			t.Fatalf("in=%q got=%q want=%q", c.in, got, c.want)
		}
	}
}
