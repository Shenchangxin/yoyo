// disturb.go 拥有「现在是不是不该被打扰」的系统侧判断：全屏程序、演示模式、系统的勿扰（专注助手）。
// 只问系统一个状态值，不开进程、不读窗口标题。不拥有安静时段和周末，那两项归 DeskConfig。

package initiative

// Disturbed 在系统说现在不该弹东西时为真：有程序全屏、正在演示，或开着勿扰。读不出时为假，宁可开口也不因为读不出就永远沉默。
func Disturbed() bool {
	return readDisturbed()
}
