// idol_reach_book.go 拥有「偶像先开口也记进统一的开口账本」。
// 简报、资讯、审批都经 initiative.Store 记当天的打断数；她先开口同样是一次打断，不记的话，按接受率收放主动程度时就少算了这一类。

package app

import (
	"time"

	"github.com/Shenchangxin/yoyo/internal/initiative"
)

// idolReachClass 是她先开口在开口账本里的类别名。「稍后」「少说点」「用上了」都记在这一类上。
const idolReachClass = "idol-reach"

// idolReachMuted 在这一类今天被人压住时为真：点过「稍后」、「少说点」，或连续三次没理会后按住的那一周。账本打不开时为假。
// now 决定看哪一天。
func (a *App) idolReachMuted(now time.Time) bool {
	if a == nil {
		return false
	}
	store, err := a.deskBook()
	if err != nil {
		return false
	}
	_, held := store.Quiet(now.Format("2006-01-02"))[idolReachClass]
	return held
}

// noteIdolReach 在她先开口的话送到之后，把它记成一次打断。账本打不开时什么都不做，不影响这句话本身。
// 信号 id 每位偶像固定一个，账本里只留最近一天，不会随次数增长。
// idolID 是说话的偶像，now 是送到的时刻。
func (a *App) noteIdolReach(idolID string, now time.Time) {
	if a == nil || idolID == "" {
		return
	}
	store, err := a.deskBook()
	if err != nil {
		return
	}
	store.Deliver([]initiative.Signal{{
		ID: "idol-reach:" + idolID, Code: "idol-reach", Class: "idol-reach", Name: idolID, Speak: true,
	}}, now)
}
