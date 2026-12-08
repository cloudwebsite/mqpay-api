package db

import "testing"

func TestCheckMySQLCompat(t *testing.T) {
	cases := []struct {
		ver      string
		wantErr  bool
		wantWarn bool
	}{
		{"8.0.36", false, false},
		{"5.7.44", false, false},
		{"5.5.62", false, true},
		{"5.5.2", true, false},
		{"5.1.73", true, false},
		{"10.6.28-MariaDB", false, false},
		{"10.11.8-MariaDB-log", false, false},
		{"10.5.23-MariaDB", true, false},
		{"11.4.3-MariaDB", false, false},
	}
	for _, tc := range cases {
		warn, err := CheckMySQLCompat(tc.ver)
		if tc.wantErr && err == nil {
			t.Fatalf("%s: expected error", tc.ver)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.ver, err)
		}
		if tc.wantWarn && warn == "" {
			t.Fatalf("%s: expected warning", tc.ver)
		}
		if !tc.wantWarn && warn != "" && err == nil {
			t.Fatalf("%s: unexpected warning %q", tc.ver, warn)
		}
	}
}
