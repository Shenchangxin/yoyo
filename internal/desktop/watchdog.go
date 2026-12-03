// 本文件拥有界面卡死看门狗：前端每 2 秒发 yoyo:alive，这里记下最后一次收到的时间。
// 窗口可见却长时间没有心跳，写一条 warn 诊断日志；查询窗口状态本身被挂住，说明 Go 的 UI 线程卡了，也写一条。
// 不拥有：心跳的发送（前端 lib/alive.ts）和卡死后的恢复。这里只留现场，不动窗口。

package desktop

import (
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Shenchangxin/yoyo/internal/diaglog"
)

const (
	// aliveEvent 是前端心跳事件名，和 frontend/src/lib/alive.ts 的 ALIVE_EVENT 一致。
	aliveEvent = "yoyo:alive"
	// watchEvery 是看门狗的检查间隔。
	watchEvery = 5 * time.Second
	// stallAfter 是窗口可见时允许的最长无心跳时间。超过算渲染进程卡住。
	stallAfter = 15 * time.Second
	// probeLimit 是窗口状态查询允许的最长耗时。超过算 Go 的 UI 线程卡住。
	probeLimit = 3 * time.Second
)

// stallKind 是卡死的类型。
type stallKind int

const (
	stallNone stallKind = iota
	stallRenderer
	stallHost
)

// String 返回写进日志的类型名。
func (k stallKind) String() string {
	switch k {
	case stallRenderer:
		return "renderer"
	case stallHost:
		return "host"
	}
	return "none"
}

// uiVerdict 是一次状态变化。Recovered 为真时 Kind 是刚结束的卡死类型，Lasted 是持续时间。
type uiVerdict struct {
	Kind      stallKind
	Recovered bool
	Lasted    time.Duration
}

// uiJudge 把观测变成状态变化，同一段卡死只报一次。不碰时钟和窗口，方便单测。
type uiJudge struct {
	kind  stallKind
	since time.Time
}

// step 根据当前观测更新状态。状态没变时返回 false。
// now 是当前时间。lastBeat 是最后一次心跳的时间。visible 为真表示窗口可见且没最小化。probeHung 为真表示窗口状态查询被挂住。
// 查询被挂住时一律算宿主卡死，因为此时 visible 是旧值。窗口不可见时前端不发心跳，不判渲染进程卡死。
func (j *uiJudge) step(now, lastBeat time.Time, visible, probeHung bool) (uiVerdict, bool) {
	next := stallNone
	switch {
	case probeHung:
		next = stallHost
	case visible && now.Sub(lastBeat) > stallAfter:
		next = stallRenderer
	}
	if next == j.kind {
		return uiVerdict{}, false
	}
	prev, since := j.kind, j.since
	j.kind = next
	if next == stallNone {
		return uiVerdict{Kind: prev, Recovered: true, Lasted: now.Sub(since)}, true
	}
	j.since = now
	return uiVerdict{Kind: next}, true
}

// uiWatch 是看门狗的共享状态。
type uiWatch struct {
	// beat 是最后一次心跳的 UnixNano。
	beat atomic.Int64
	// probeBusy 为真表示有一次窗口状态查询还没返回。同一时刻只留一个，卡住时不会越攒越多。
	probeBusy atomic.Bool
	// probeAt 是在途查询的开始时间。
	probeAt atomic.Int64
	// visible 是最近一次查询得到的结果。
	visible atomic.Bool
}

// WatchUI 监听前端心跳，并起一个看门狗协程。退出流程开始后协程自行结束。
// gui 登记 yoyo:alive 事件。
// svc 非 nil 时用 Quitting 判断是否该结束。
// win 用来查询是否可见、是否最小化。
func WatchUI(gui *application.App, svc *Service, win application.Window) {
	if gui == nil || win == nil {
		return
	}
	w := &uiWatch{}
	w.beat.Store(time.Now().UnixNano())
	gui.Event.On(aliveEvent, func(e *application.CustomEvent) {
		w.beat.Store(time.Now().UnixNano())
	})
	go w.run(svc, win)
}

// run 每 watchEvery 检查一次。
// 系统睡眠唤醒后和窗口从隐藏变成可见时，先把心跳时间重置为现在，避免把停摆的时间算成卡死。
func (w *uiWatch) run(svc *Service, win application.Window) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	var judge uiJudge
	prev := time.Now()
	wasVisible := false
	for now := range tick.C {
		if svc != nil && svc.Quitting() {
			return
		}
		if now.Sub(prev) > 3*watchEvery {
			w.beat.Store(now.UnixNano())
		}
		prev = now
		hung := w.probeBusy.Load() && now.UnixNano()-w.probeAt.Load() > int64(probeLimit)
		if !w.probeBusy.Load() {
			w.startProbe(win, now)
		}
		visible := w.visible.Load()
		if visible && !wasVisible {
			w.beat.Store(now.UnixNano())
		}
		wasVisible = visible
		if v, changed := judge.step(now, time.Unix(0, w.beat.Load()), visible, hung); changed {
			w.report(v, now)
		}
	}
}

// startProbe 在单独的协程里查询窗口状态。Wails 的窗口方法可能要切到主线程，UI 线程卡住时这个协程会一直阻塞，看门狗本身不受影响。
// win 提供 IsVisible 和 IsMinimised。
func (w *uiWatch) startProbe(win application.Window, now time.Time) {
	w.probeAt.Store(now.UnixNano())
	w.probeBusy.Store(true)
	go func() {
		w.visible.Store(win.IsVisible() && !win.IsMinimised())
		w.probeBusy.Store(false)
	}()
}

// report 把一次状态变化写进诊断日志。卡死写 warn，恢复写 info。
// v 决定消息和类型。now 用来算距最后一次心跳多久。
func (w *uiWatch) report(v uiVerdict, now time.Time) {
	silent := now.Sub(time.Unix(0, w.beat.Load())).Milliseconds()
	switch {
	case v.Recovered:
		diaglog.Info("ui stall recovered", "component", "desktop", "kind", v.Kind.String(), "lasted_ms", v.Lasted.Milliseconds())
	case v.Kind == stallHost:
		diaglog.Warn("ui stall: window query blocked, host UI thread unresponsive", "component", "desktop", "kind", v.Kind.String(), "silent_ms", silent)
	default:
		diaglog.Warn("ui stall: renderer heartbeat lost", "component", "desktop", "kind", v.Kind.String(), "silent_ms", silent)
	}
}
