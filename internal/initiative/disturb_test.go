package initiative

import "testing"

// TestDisturbedState 锁住哪几个系统通知状态要压住先开口。
func TestDisturbedState(t *testing.T) {
	for _, s := range []int32{1, 2, 3, 4, 6} {
		if !disturbedState(s) {
			t.Fatalf("state %d must hold the reach-out", s)
		}
	}
	for _, s := range []int32{0, 5, 7, 99} {
		if disturbedState(s) {
			t.Fatalf("state %d must let her speak", s)
		}
	}
}
