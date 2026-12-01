package app

import "testing"

// TestClaimIdolReachAllowsOnePerIdol 同一位偶像在上一次释放前不能再占，别的偶像不受影响，释放后可以再占。
func TestClaimIdolReachAllowsOnePerIdol(t *testing.T) {
	release, ok := claimIdolReach("guard-a")
	if !ok {
		t.Fatal("第一次应该占得到")
	}
	if _, again := claimIdolReach("guard-a"); again {
		t.Fatal("上一次没释放，不该再占到")
	}
	otherRelease, other := claimIdolReach("guard-b")
	if !other {
		t.Fatal("别的偶像不该被挡住")
	}
	otherRelease()
	release()
	r, again := claimIdolReach("guard-a")
	if !again {
		t.Fatal("释放后应该能再占")
	}
	r()
}
