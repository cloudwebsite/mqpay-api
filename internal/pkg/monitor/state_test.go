package monitor

import (
	"testing"
	"time"
)

func TestOfAgeWindows(t *testing.T) {
	cases := []struct {
		age  int64
		want State
	}{
		{-1, Offline},
		{0, Online},
		{60, Online},
		{61, Degraded},
		{600, Degraded},
		{601, Offline},
	}
	for _, c := range cases {
		if got := OfAge(c.age); got != c.want {
			t.Fatalf("OfAge(%d)=%s want %s", c.age, got, c.want)
		}
	}
}

func TestOfLastSeenNil(t *testing.T) {
	if OfLastSeen(nil, time.Now()) != Offline {
		t.Fatal("nil last_seen should be offline")
	}
}

func TestDeviceLabel(t *testing.T) {
	if DeviceLabel(Online) != "设备在线" {
		t.Fatal(DeviceLabel(Online))
	}
	if DeviceLabel(Degraded) != "设备异常" {
		t.Fatal(DeviceLabel(Degraded))
	}
	if DeviceLabel(Offline) != "设备离线" {
		t.Fatal(DeviceLabel(Offline))
	}
}
