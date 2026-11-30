// 本文件拥有中等相关资讯的系统通知：什么时候发、点开之后记什么。
// 不拥有怎么弹通知（桌面层装一个 sink 进来）和相关度分档（reach 包）。
// 一条资讯只通知一次，不写进主会话，也不存收件箱；点开链接才算兴趣信号。

package app

import (
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/reach"
)

// ReachNotice 是一条要弹成系统通知的资讯。点开后用 ID 回来换链接，链接不放进通知的载荷里。
type ReachNotice struct {
	ID    string
	Title string
	Body  string
}

// SetNoticeSink 由桌面层装上。sink 返回真表示系统通知真的弹出去了；窗口在前台、安静时段、没有通知权限时返回假。
// 没装 sink（例如只有后台进程）时，中等相关的资讯不检索出来，也就不花这份资源。
func (a *App) SetNoticeSink(fn func(ReachNotice) bool) {
	a.noticeMu.Lock()
	a.noticeSink = fn
	a.noticeMu.Unlock()
}

func (a *App) noticeSinkFn() func(ReachNotice) bool {
	a.noticeMu.Lock()
	defer a.noticeMu.Unlock()
	return a.noticeSink
}

// noticeTick 每分钟一次：先结算发出一天仍没点开的通知，再试着把待发的中等相关资讯发出去。
// 人按住了资讯这一类、今天的通知额度用完、离上一条不够久，或者 sink 说现在不能弹，都不发，留到下一分钟，直到过期。
func (a *App) noticeTick(now time.Time) {
	log := a.readReachLog()
	if needsSettle(log, now) {
		a.updateReachLog(func(l *reach.Log) { l.Settle(now) })
		log = a.readReachLog()
	}
	item := log.Pending
	if item == nil || reach.Tier(item.Tier) != reach.TierMedium || reach.PendingStale(*item, now) {
		return
	}
	sink := a.noticeSinkFn()
	if sink == nil || a.Config.Desk.ReachStrongOnly() || !log.NoticeRoom(now) {
		return
	}
	store, err := a.deskBook()
	if err != nil {
		return
	}
	if _, held := store.Quiet(now.Format("2006-01-02"))["reach"]; held {
		return
	}
	id := reach.ID(item.URL)
	title, body := reachNoticeText(*item, a.briefChinese())
	if !sink(ReachNotice{ID: id, Title: title, Body: body}) {
		return
	}
	a.updateReachLog(func(l *reach.Log) {
		if l.Pending == nil || reach.ID(l.Pending.URL) != id {
			return
		}
		l.Keep(*l.Pending, now)
		l.Noticed(now)
		l.Pending = nil
	})
	store.Noticed(now)
}

func needsSettle(log reach.Log, now time.Time) bool {
	for _, one := range log.Sent {
		if one.Settled {
			continue
		}
		if at, err := time.Parse(time.RFC3339, one.At); err == nil && now.Sub(at) >= reach.SettleAfter {
			return true
		}
	}
	return false
}

// ReachClick 在人点开一条资讯通知时调用。返回要打开的链接。
// 这是资讯里最强的信号：来源和话题的冷却解除，点开的词记进兴趣，并算一次「用上了」。
// 链接只认自己记下的，通知载荷里被改过的编号换不到链接。
func (a *App) ReachClick(id string) (string, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false
	}
	now := time.Now()
	var link string
	var found bool
	a.updateReachLog(func(l *reach.Log) {
		if sent, ok := l.Click(id, now); ok {
			link, found = sent.URL, true
		}
	})
	if !found || link == "" {
		return "", false
	}
	if store, err := a.deskBook(); err == nil {
		store.Feedback("reach", "", "used", now.Format("2006-01-02"))
	}
	return link, true
}

// reachNoticeText 是系统通知的样子：标题是「资讯 · 来源」，正文是原标题加一小段摘要。
// 不调用模型，也不加评语：通知只做一件事，让人决定要不要点开。
func reachNoticeText(item reach.Item, zh bool) (string, string) {
	title := pick(zh, "资讯", "News")
	if src := strings.TrimSpace(item.Source); src != "" {
		title += " · " + src
	}
	body := strings.TrimSpace(item.Title)
	if snip := strings.TrimSpace(item.Snippet); snip != "" {
		body += "\n" + clipBrief(snip, 90)
	}
	return title, clipBrief(body, 160)
}
