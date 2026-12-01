// idol_reach_hold.go 拥有「这一刻要不要压住她先开口」：安静时段、周末，以及系统侧的全屏和勿扰。
// 偶像引擎自己管冷却、夜间、每日上限和等用户回话，这里只补用户在设置里划的线和系统状态。

package app

import (
	"time"

	"github.com/Shenchangxin/yoyo/internal/initiative"
)

// reachDisturbed 是系统侧的打扰检测。测试里换成假的。
var reachDisturbed = initiative.Disturbed

// reachHeld 在这一刻不该让她先开口时为真。安静时段和周末沿用系统通知的规则：安静时段全压，周末只放审批和出错，先开口不是这两类，所以也压住。
// desk 是设置里的节奏，now 是当前时间，disturbed 是系统侧的检测结果。
func reachHeld(desk DeskConfig, now time.Time, disturbed bool) bool {
	if desk.HoldToast("reach", now.In(time.Local)) {
		return true
	}
	return disturbed
}
