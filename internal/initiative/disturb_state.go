package initiative

// disturbedState 把 SHQueryUserNotificationState 的值翻成「该不该压住」。不带构建标签，所有平台都能测。
// 1 屏幕锁住或会话不在前台，2 全屏程序，3 全屏 D3D，4 演示模式，6 勿扰，这几种压住。5 可以弹，7 应用内，其余未知的放行。
func disturbedState(state int32) bool {
	switch state {
	case 1, 2, 3, 4, 6:
		return true
	}
	return false
}
