//go:build windows

package initiative

import (
	"syscall"
	"unsafe"
)

var procQueryNotifyState = syscall.NewLazyDLL("shell32.dll").NewProc("SHQueryUserNotificationState")

// readDisturbed 问 SHQueryUserNotificationState。
// 2 是有全屏程序，3 是全屏 D3D，4 是演示模式，6 是勿扰；1 是屏幕锁了或没人在，5 是可以弹，7 是正常的应用内。
// 屏幕锁住时也不开口，没人看。
func readDisturbed() bool {
	if procQueryNotifyState.Find() != nil {
		return false
	}
	var state int32
	hr, _, _ := procQueryNotifyState.Call(uintptr(unsafe.Pointer(&state)))
	if hr != 0 {
		return false
	}
	return disturbedState(state)
}
