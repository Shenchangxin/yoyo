package app

import (
	"testing"
	"time"
)

// TestReachScheduleTakeIsHeartbeat 锁住取句即心跳：没人取过不生成，取过后在 TTL 内生成，过了 TTL 又停。
func TestReachScheduleTakeIsHeartbeat(t *testing.T) {
	var s reachSchedule
	now := time.Now()
	if s.watched(now) {
		t.Fatal("nobody has taken yet: must not generate")
	}
	s.take(now)
	if !s.watched(now.Add(reachWatchTTL - time.Second)) {
		t.Fatal("a recent take must keep generation on")
	}
	if s.watched(now.Add(reachWatchTTL + time.Second)) {
		t.Fatal("no take for a while: generation must stop")
	}
}

// TestReachScheduleOneAtATime 锁住名额：生成中不再开第二次，上一句没取走也不再生成，取走后才放行。
func TestReachScheduleOneAtATime(t *testing.T) {
	var s reachSchedule
	now := time.Now()
	if !s.begin() {
		t.Fatal("first begin must pass")
	}
	if s.begin() {
		t.Fatal("a second run must wait")
	}
	s.put(map[string]any{"due": true, "caption": "hi"})
	s.end()
	if s.begin() {
		t.Fatal("an untaken line must block the next one")
	}
	got := s.take(now)
	if got == nil || got["caption"] != "hi" {
		t.Fatalf("take = %v", got)
	}
	if s.take(now) != nil {
		t.Fatal("the same line must be handed out once")
	}
	if !s.begin() {
		t.Fatal("after the take the next line may be generated")
	}
}

// TestTakeIdolReachShape 锁住取句入口：没有句子时返回 due 为假，nil 的 App 也不崩。
func TestTakeIdolReachShape(t *testing.T) {
	a := &App{}
	if got := a.takeIdolReach(time.Now()); got["due"] != false {
		t.Fatalf("empty take = %v", got)
	}
	a.reachSched.put(map[string]any{"due": true, "speak": "x"})
	if got := a.takeIdolReach(time.Now()); got["due"] != true || got["speak"] != "x" {
		t.Fatalf("take = %v", got)
	}
	var none *App
	if got := none.takeIdolReach(time.Now()); got["due"] != false {
		t.Fatalf("nil app take = %v", got)
	}
}

// TestIdolReachTickNoopWhenUnwatched 锁住没人取、或宠物没开时，调度什么都不做。
func TestIdolReachTickNoopWhenUnwatched(t *testing.T) {
	a := &App{}
	a.idolReachTick(time.Now())
	a.Config.CompanionEnabled = true
	a.idolReachTick(time.Now())
	if a.reachSched.running {
		t.Fatal("nothing may start without a watcher and an idol store")
	}
}
