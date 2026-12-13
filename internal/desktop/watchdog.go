// 本文件拥有界面卡死看门狗：前端每 2 秒发 yoyo:alive，这里记下最后一次收到的时间。
// 窗口可见却长时间没有心跳，写一条 warn 诊断日志。查询窗口状态本身被挂住，说明 Go 的 UI 线程卡了，记下全部 goroutine 栈。
// 不拥有：心跳的发送（前端 lib/alive.ts）。
// 不再因为心跳中断去重载页面。Wails 在 Windows 上把每个资源响应都切到 UI 线程；
// 重载会打断还暂停着的请求（继续请求报 “The parameter is incorrect.”），大页面随即再卡一次，WebView 内存也跟着每次导航往上走。

package desktop

import (
	"runtime"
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
	// stallAfter 是已经收到过心跳之后，窗口可见时允许的最长无心跳时间。超过算渲染进程卡住。
	// 打开主界面时一次绘制会占住十几秒，15 秒就重载会把还在画的页面刷掉。
	stallAfter = 30 * time.Second
	// bootGrace 是还没收到过任何心跳时允许的沉默时间。依赖预构建和第一遍模块求值都发生在第一次心跳之前。
	bootGrace = 45 * time.Second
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
// heard 为真表示已经收到过前端心跳。还没收到时用更长的 bootGrace，避免把正在启动的页面判死。
// 查询被挂住时一律算宿主卡死，因为此时 visible 是旧值。窗口不可见时前端不发心跳，不判渲染进程卡死。
func (j *uiJudge) step(now, lastBeat time.Time, visible, probeHung, heard bool) (uiVerdict, bool) {
	limit := bootGrace
	if heard {
		limit = stallAfter
	}
	next := stallNone
	switch {
	case probeHung:
		next = stallHost
	case visible && now.Sub(lastBeat) > limit:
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
	// heard 为真表示已经收到过至少一次前端心跳。窗口刚显示时重置的时间不算。
	heard atomic.Bool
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
		w.heard.Store(true)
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
		if v, changed := judge.step(now, time.Unix(0, w.beat.Load()), visible, hung, w.heard.Load()); changed {
			w.report(v, now, svc)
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
// 不重载窗口。心跳中断多半是界面线程正在画一页大任务；重载会把这一页清掉，停止确认也一起丢掉，接着再卡一次。
// v 决定消息和类型。now 用来算距最后一次心跳多久。svc 正在退出时不再写。
func (w *uiWatch) report(v uiVerdict, now time.Time, svc *Service) {
	if svc != nil && svc.Quitting() {
		return
	}
	silent := now.Sub(time.Unix(0, w.beat.Load())).Milliseconds()
	switch {
	case v.Recovered:
		diaglog.Info("ui stall recovered", "component", "desktop", "kind", v.Kind.String(), "lasted_ms", v.Lasted.Milliseconds())
	case v.Kind == stallHost:
		diaglog.Warn("ui stall: window query blocked, host UI thread unresponsive", "component", "desktop", "kind", v.Kind.String(), "silent_ms", silent, "stacks", goroutineDump())
	default:
		diaglog.Warn("ui stall: renderer heartbeat lost", "component", "desktop", "kind", v.Kind.String(), "silent_ms", silent)
	}
}

// goroutineDump 取全部 goroutine 的栈，最长 48KB。宿主线程卡在系统调用里时，这里能看到它停在哪一次调用。
func goroutineDump() string {
	buf := make([]byte, 48<<10)
	n := runtime.Stack(buf, true)
	if n == len(buf) {
		return string(buf) + "\n…truncated"
	}
	return string(buf[:n])
}
