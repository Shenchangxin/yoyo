// route_autopick_test.go 锁住路由按任务挑 agent 的三条规矩：自动挑选缺省开启，没点名时路由能从名单里挑；
// 人点了名的单不能被填成 yoyo 或留空而落回自带工人；continue 没填 agent 而人点了名时，按点名的改派。

package app

import (
	"strings"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/acp/acptest"
)

// setAutoPick 把自动挑选写成 on；nil 表示回到没配置过的缺省。
func setAutoPick(a *App, on *bool) {
	a.buddyMu.Lock()
	a.Config.Buddies.AutoPick = on
	a.buddyMu.Unlock()
}

// TestAutoPickPicksForUnmentioned 锁住自动挑选缺省开启：人没 @ 时，说明里让路由按名单挑并附上可派名单，
// 路由填名单里的 agent 能开单，但不算点名。
func TestAutoPickPicksForUnmentioned(t *testing.T) {
	a, _ := openAgentsApp(t, acptest.Script{Caps: fakeCaps, OnPrompt: quietTurn}, "fake")
	setAutoPick(a, nil)
	rt := a.orchestrator()

	note := a.intakeDesk("s1", "t1", "写个 hello.txt")
	for _, want := range []string{"挑最合适的能派的 agent", "可派的 agent：\nyoyo ", "fake Fake"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note lacks %q:\n%s", want, note)
		}
	}
	got := route(t, a, map[string]any{"trigger": "desk:s1:t1", "action": "accept", "title": "hello", "brief": "在工单目录写 hello.txt。", "agent": "fake"})
	if got != "accepted desk:s1:t1 for fake" {
		t.Fatalf("route = %q", got)
	}
	row, ok := ticketFor(rt, "desk:s1:t1")
	if !ok || row.Agent != "fake" || row.AgentPinned {
		t.Fatalf("row %+v ok=%v", row, ok)
	}
}

// TestRouteMentionedAgentNeverFallsToYoyo 锁住人点了名的单：agent 填 yoyo 被拒，说明点名的是谁，也不开单；
// 留空时仍按点名的 agent 开单。
func TestRouteMentionedAgentNeverFallsToYoyo(t *testing.T) {
	a, _ := openAgentsApp(t, acptest.Script{Caps: fakeCaps, OnPrompt: quietTurn}, "fake")
	setAutoPick(a, nil)
	rt := a.orchestrator()

	a.intakeDesk("s1", "t1", "@agent:fake 写个 hello.txt")
	got := route(t, a, map[string]any{"trigger": "desk:s1:t1", "action": "accept", "title": "hello", "brief": "在工单目录写 hello.txt。", "agent": "yoyo"})
	if !strings.Contains(got, "人点了 fake，不能交给 yoyo 或留空") {
		t.Fatalf("yoyo = %q", got)
	}
	if _, ok := ticketFor(rt, "desk:s1:t1"); ok {
		t.Fatal("a rejected item opened a ticket")
	}

	got = route(t, a, map[string]any{"trigger": "desk:s1:t1", "action": "accept", "title": "hello", "brief": "在工单目录写 hello.txt。"})
	if got != "accepted desk:s1:t1 for fake" {
		t.Fatalf("empty agent = %q", got)
	}
	if row, ok := ticketFor(rt, "desk:s1:t1"); !ok || row.Agent != "fake" || !row.AgentPinned {
		t.Fatalf("row %+v ok=%v", row, ok)
	}
}

// TestRouteContinueFollowsMention 锁住 continue 没填 agent、而这一轮人只点了一个和工单现在不同的 agent 时，按点名的改派。
func TestRouteContinueFollowsMention(t *testing.T) {
	skipFunctionalInCI(t)
	testModelKey(t)
	a, f := openAgentsApp(t, acptest.Script{Caps: fakeCaps, OnPrompt: quietTurn}, "fake", "other")
	rt := a.orchestrator()

	a.intakeDesk("s1", "t1", "@agent:fake 写个 hello.txt")
	if got := route(t, a, map[string]any{"trigger": "desk:s1:t1", "action": "accept", "title": "hello", "brief": "在工单目录写 hello.txt。"}); got != "accepted desk:s1:t1 for fake" {
		t.Fatalf("accept = %q", got)
	}
	row, _ := ticketFor(rt, "desk:s1:t1")
	waitFor(t, "fake worker", func() bool { return len(f.prompted()) >= 1 })

	a.intakeDesk("s1", "t2", "@agent:other 换 other 接着写")
	got := route(t, a, map[string]any{"trigger": "desk:s1:t2", "action": "continue", "ticket": row.ID, "brief": "接着写 hello.txt。"})
	if got != "reassigned "+row.ID+" to other" {
		t.Fatalf("continue = %q", got)
	}
	row, _ = ticketFor(rt, "desk:s1:t1")
	if row.Agent != "other" || !row.AgentPinned {
		t.Fatalf("row %+v", row)
	}
}
