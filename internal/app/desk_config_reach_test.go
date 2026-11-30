package app

import "testing"

// TestDeskReachStrongOnly 锁住资讯送法的开关：空和 notify 是默认（中等相关弹系统通知），只有 strong 才收窄。
func TestDeskReachStrongOnly(t *testing.T) {
	if (DeskConfig{}).ReachStrongOnly() {
		t.Fatal("default should let medium items notify")
	}
	if (DeskConfig{ReachNotice: "notify"}).ReachStrongOnly() {
		t.Fatal("notify should let medium items notify")
	}
	if !(DeskConfig{ReachNotice: " strong "}).ReachStrongOnly() {
		t.Fatal("strong should narrow to strong items only")
	}
}
