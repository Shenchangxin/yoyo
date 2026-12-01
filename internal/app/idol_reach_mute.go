// idol_reach_mute.go 拥有「她先开口现在被压成什么样」的只读查询，给桌宠右键菜单决定勾选和文案。
// 写入走 DeskFeedback，不在这里。

package app

import (
	"time"

	"github.com/Shenchangxin/yoyo/internal/initiative"
)

// IdolReachMute 返回这一刻先开口的压住状态。held 为真表示今天不会再开口；forever 为真表示是人点了「少说点」一直压着，要人自己放开。
// 只点了「稍后」或连续忽略后的一周，held 为真而 forever 为假。账本打不开时都为假。
func (a *App) IdolReachMute() (held, forever bool) {
	if a == nil {
		return false, false
	}
	store, err := a.deskBook()
	if err != nil {
		return false, false
	}
	mute, ok := store.Quiet(time.Now().Format("2006-01-02"))[idolReachClass]
	if !ok {
		return false, false
	}
	return true, mute.Until == initiative.Forever
}
