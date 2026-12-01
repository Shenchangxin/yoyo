// idol_reach_sched.go 拥有「她先开口」的后端调度：由送达循环每分钟判断一次，生成的那句存下来，等宠物窗口来取。
// 以前是宠物窗口每 45 秒自己问一次，窗口一多或重开就会重复问；现在判断只在这里发生，窗口只负责取。
// 宠物窗口取句子的同时也是心跳：超过 reachWatchTTL 没人来取（宠物被收起、在通话中、没开），就不再生成，免得偶像对着没人看的窗口花模型请求。
// 不拥有判断本身：冷却、夜间、每日上限归偶像引擎，安静时段和全屏归 idol_reach_hold.go。

package app

import (
	"encoding/json"
	"sync"
	"time"
)

// reachWatchTTL 是宠物窗口最近一次来取之后，后端还愿意替它生成多久。窗口每 20 秒来一次，留足几次丢拍的余量。
const reachWatchTTL = 90 * time.Second

// reachPendingTTL 是备好的那句最多等多久。超过这个时间没人取，就当作过期丢掉，不把几小时前的话递给刚回来的窗口。
const reachPendingTTL = 10 * time.Minute

// reachSchedule 是调度的内存状态。
type reachSchedule struct {
	mu      sync.Mutex
	watchAt time.Time
	pending map[string]any
	putAt   time.Time
	running bool
}

// watched 在宠物窗口最近来取过时为真。
func (r *reachSchedule) watched(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.watchAt.IsZero() && now.Sub(r.watchAt) < reachWatchTTL
}

// begin 占一个生成名额。已有一次在生成，或上一句还没被取走时返回假。
func (r *reachSchedule) begin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running || r.pending != nil {
		return false
	}
	r.running = true
	return true
}

// end 放掉名额。
func (r *reachSchedule) end() {
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()
}

// put 存下生成好的一句。
func (r *reachSchedule) put(m map[string]any) {
	r.mu.Lock()
	r.pending = m
	r.putAt = time.Now()
	r.mu.Unlock()
}

// take 记一次心跳，并取走存着的那句。没有时返回 nil。取走后清空，同一句只给一次。
func (r *reachSchedule) take(now time.Time) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.watchAt = now
	out := r.pending
	r.pending = nil
	if out != nil && now.Sub(r.putAt) > reachPendingTTL {
		return nil
	}
	return out
}

// takeIdolReach 是宠物窗口的取句入口。有句子时原样返回，没有时返回 due 为假。
func (a *App) takeIdolReach(now time.Time) map[string]any {
	if a == nil {
		return map[string]any{"due": false}
	}
	if m := a.reachSched.take(now); m != nil {
		return m
	}
	return map[string]any{"due": false}
}

// idolReachTick 由送达循环每分钟调一次。配置里宠物没开、没有偶像库、宠物窗口没在取、上一句还没取走、或已有一次在生成时直接返回。
// 生成在后台协程里做，模型最长要 60 秒，不能堵住送达循环。判断由 idolReach 做，它自己处理暂停、正在说话、安静时段、全屏和每日上限。
func (a *App) idolReachTick(now time.Time) {
	if a == nil || a.Idols == nil || !a.Config.CompanionEnabled {
		return
	}
	s := &a.reachSched
	if !s.watched(now) || !s.begin() {
		return
	}
	go func() {
		defer s.end()
		out, err := (&idolHost{app: a}).idolReach("", now)
		if err != nil || out == "" {
			return
		}
		var m map[string]any
		if json.Unmarshal([]byte(out), &m) != nil {
			return
		}
		if due, _ := m["due"].(bool); !due {
			return
		}
		s.put(m)
		id, _ := m["idol_id"].(string)
		a.Touch("reach", id)
	}()
}
