// autopick_test.go 锁住自动挑选这一项偏好的缺省：没配置过按开启算，只有明确关掉才关。

package buddy

import "testing"

// TestAutoPickDefaultsOn 锁住没配置过时自动挑选为开，明确关掉才为关，Clone 出的副本不和原值共用指针，视图里的偏好也按这个算。
func TestAutoPickDefaultsOn(t *testing.T) {
	var s Settings
	if !s.AutoPickOn() {
		t.Fatal("auto pick is off when never configured")
	}
	if !prefsOf(s).AutoPick {
		t.Fatal("prefs report auto pick off when never configured")
	}
	off := false
	s.AutoPick = &off
	if s.AutoPickOn() || prefsOf(s).AutoPick {
		t.Fatal("auto pick is on after being turned off")
	}
	copied := s.Clone()
	*copied.AutoPick = true
	if s.AutoPickOn() {
		t.Fatal("Clone shares the AutoPick pointer")
	}
}
