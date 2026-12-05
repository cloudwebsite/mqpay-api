package monitor

import "time"

// 与 CF Worker ONLINE_WINDOW / DEGRADED_WINDOW 对齐（秒）。
const (
	OnlineWindowSec   = 60
	DegradedWindowSec = 600
)

var (
	OnlineWindow   = time.Duration(OnlineWindowSec) * time.Second
	DegradedWindow = time.Duration(DegradedWindowSec) * time.Second
)

// State 设备心跳三态（服务端算，前端只渲染）。
type State string

const (
	Online   State = "online"
	Degraded State = "degraded"
	Offline  State = "offline"
)

// OfAge 心跳年龄（秒；<0 表示从未上报）→ 三态。
func OfAge(ageSec int64) State {
	if ageSec < 0 {
		return Offline
	}
	if ageSec <= OnlineWindowSec {
		return Online
	}
	if ageSec <= DegradedWindowSec {
		return Degraded
	}
	return Offline
}

// OfLastSeen 按最近心跳时间判定三态。
func OfLastSeen(at *time.Time, now time.Time) State {
	if at == nil || at.IsZero() {
		return Offline
	}
	age := int64(now.Sub(*at).Seconds())
	if age < 0 {
		age = 0
	}
	return OfAge(age)
}

// DeviceLabel 控制台/后台共用文案（与 CF Admin 一致）。
func DeviceLabel(s State) string {
	switch s {
	case Online:
		return "设备在线"
	case Degraded:
		return "设备异常"
	default:
		return "设备离线"
	}
}
