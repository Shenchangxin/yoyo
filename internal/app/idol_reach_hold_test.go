package app

import (
	"testing"
	"time"
)

// TestReachHeld 锁住先开口的三道线：安静时段、周末、系统的全屏和勿扰。
func TestReachHeld(t *testing.T) {
	noon := time.Date(2026, 12, 2, 12, 0, 0, 0, time.Local)     // 周三
	saturday := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local) // 周六
	night := time.Date(2026, 12, 2, 23, 30, 0, 0, time.Local)

	if reachHeld(DeskConfig{}, noon, false) {
		t.Fatal("nothing set on a weekday noon: she may speak")
	}
	if !reachHeld(DeskConfig{}, noon, true) {
		t.Fatal("fullscreen or do-not-disturb must hold her")
	}
	quiet := DeskConfig{QuietStart: "22:00", QuietEnd: "07:00"}
	if !reachHeld(quiet, night, false) {
		t.Fatal("quiet hours must hold her")
	}
	if reachHeld(quiet, noon, false) {
		t.Fatal("outside quiet hours she may speak")
	}
	weekend := DeskConfig{QuietWeekend: true}
	if !reachHeld(weekend, saturday, false) {
		t.Fatal("quiet weekend must hold her on Saturday")
	}
	if reachHeld(weekend, noon, false) {
		t.Fatal("quiet weekend must not hold her on a weekday")
	}
}
