// handoff_test.go 锁住任务组成员之间的直接交接：direct 只有 split 能开；交接把说明送到接手方、记一条记录，重复的当作重试；
// 同一对成员来回超过上限、整组一天超过上限时拦下并让交出方等人处理，人没回复之前重试仍被拦，人回复之后重新数；
// 只能交给同组、没在等前置、没被停下的成员；快照来回能留住记录；orchestrator_handoff 只给 direct 成员。

package superagent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

// directPair 在 eng 上开一个 direct 的两份分工，返回任务组和两张工单。
func directPair(t *testing.T, eng *Engine) (Group, string, string) {
	t.Helper()
	req := twoParts()
	req.Direct = true
	g, _ := receiveSplit(t, eng, deskAsk("m1", "做甲和乙"), req)
	return g, g.Tickets[0], g.Tickets[1]
}

// handoffErr 返回 err 的短码，没有错误时为空串。
func handoffErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// TestDirectHandoffDeliversNote 锁住交接：说明和交出方的目录送到接手方，记一条记录，OnInput 叫醒它；
// 一模一样的第二次当作重试，不再记、不再送。
func TestDirectHandoffDeliversNote(t *testing.T) {
	eng := NewEngine(autoPolicy())
	g, a, b := directPair(t, eng)
	if !g.Direct {
		t.Fatalf("group %+v", g)
	}
	eng.SetDirectory(a, "/work/"+a, "a")
	var woke []string
	eng.OnInput = func(id, text string) { woke = append(woke, id+"|"+text) }
	if err := eng.Handoff(a, b, "接口写在 api.md", nil); err != nil {
		t.Fatal(err)
	}
	got := lastInput(eng, b)
	for _, want := range []string{"同组", a, "接口写在 api.md", "/work/" + a, "orchestrator_report"} {
		if !strings.Contains(got, want) {
			t.Fatalf("note misses %q:\n%s", want, got)
		}
	}
	if len(woke) != 1 || !strings.HasPrefix(woke[0], b+"|") {
		t.Fatalf("woke %v", woke)
	}
	if err := eng.Handoff(a, b, "接口写在 api.md", nil); err != nil {
		t.Fatalf("retry: %v", err)
	}
	after, _ := eng.Group(g.ID)
	if len(after.Handoffs) != 1 || after.Handoffs[0].Kind != HandoffMember || after.Handoffs[0].From != a || after.Handoffs[0].To != b || len(woke) != 1 {
		t.Fatalf("handoffs %+v woke %v", after.Handoffs, woke)
	}
	_, reads := eng.MemberDirs(b)
	if len(reads) != 1 || reads[0] != "/work/"+a {
		t.Fatalf("reads %v", reads)
	}
}

// TestHandoffRejectsBadTargets 锁住交接的拒绝：空说明、自己、不在组里、不是 direct、还在等前置、已经被停下的成员。
func TestHandoffRejectsBadTargets(t *testing.T) {
	eng := NewEngine(autoPolicy())
	_, a, b := directPair(t, eng)
	for _, c := range []struct{ from, to, note, want string }{
		{a, b, "  ", "empty_note"},
		{a, a, "x", "selfHandoff"},
		{a, "tkt-999", "x", "unknownTicket"},
	} {
		if got := handoffErr(eng.Handoff(c.from, c.to, c.note, nil)); got != c.want {
			t.Fatalf("%+v = %q", c, got)
		}
	}

	plain := NewEngine(autoPolicy())
	g, _ := receiveSplit(t, plain, deskAsk("m1", "做甲和乙"), twoParts())
	if g.Direct {
		t.Fatalf("direct without asking: %+v", g)
	}
	if got := handoffErr(plain.Handoff(g.Tickets[0], g.Tickets[1], "x", nil)); got != "notDirect" {
		t.Fatalf("plain = %q", got)
	}

	held := NewEngine(autoPolicy())
	req := backFront(t.TempDir())
	req.Direct = true
	hg, _ := receiveSplit(t, held, deskAsk("m1", "做 todo"), req)
	if got := handoffErr(held.Handoff(hg.Tickets[0], hg.Tickets[1], "x", nil)); got != "targetHeld" {
		t.Fatalf("held = %q", got)
	}

	if _, err := eng.StopGroup("nope", ""); err == nil {
		t.Fatal("stop unknown group")
	}
	if err := eng.stop(b, "人停下"); err != nil {
		t.Fatal(err)
	}
	if got := handoffErr(eng.Handoff(a, b, "x", nil)); got != "targetEnded" {
		t.Fatalf("stopped = %q", got)
	}
}

// TestCompareCannotBeDirect 锁住 compare 开不了 direct。
func TestCompareCannotBeDirect(t *testing.T) {
	eng := NewEngine(autoPolicy())
	if eng.Receive(deskAsk("m1", "比一比")) != "stored" {
		t.Fatal("stored")
	}
	_, _, err := eng.Split(SplitRequest{Trigger: "m1", Mode: GroupCompare, Title: "比", Brief: "同一份", Direct: true, Parts: []SplitPart{{Agent: "codex"}, {Agent: "claude"}}})
	if handoffErr(err) != "compare_direct" {
		t.Fatalf("err %v", err)
	}
	if len(eng.Groups()) != 0 {
		t.Fatalf("groups %+v", eng.Groups())
	}
}

// TestHandoffRoundLimitEscalates 锁住同一对成员来回：前三次交得过，第四次被拦下，交出方记成等人处理；
// 人没回复之前重试仍被拦，人回复之后重新数。
func TestHandoffRoundLimitEscalates(t *testing.T) {
	eng := NewEngine(autoPolicy())
	g, a, b := directPair(t, eng)
	steps := [][2]string{{a, b}, {b, a}, {a, b}}
	for i, s := range steps {
		if err := eng.Handoff(s[0], s[1], fmt.Sprintf("第 %d 次", i), nil); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if got := handoffErr(eng.Handoff(b, a, "第 3 次", nil)); got != HandoffRoundLimited {
		t.Fatalf("fourth = %q", got)
	}
	rep := lastReportOf(eng, b)
	if rep.State != "blocked" || strings.TrimSpace(rep.Question) == "" {
		t.Fatalf("report %+v", rep)
	}
	grp, _ := eng.Group(g.ID)
	if last := grp.Handoffs[len(grp.Handoffs)-1]; last.Kind != HandoffEscalated || last.Reason != HandoffRoundLimited {
		t.Fatalf("last %+v", last)
	}
	if got := handoffErr(eng.Handoff(b, a, "换个说法", nil)); got != HandoffRoundLimited {
		t.Fatalf("retry before the person answers = %q", got)
	}
	if err := eng.Say(b, "继续，你来收尾"); err != nil {
		t.Fatal(err)
	}
	if err := eng.Handoff(b, a, "人说可以了", nil); err != nil {
		t.Fatalf("after the person answered: %v", err)
	}
}

// TestHandoffDailyLimitEscalates 锁住整组一天的上限：三个成员轮着交（同一对不连着来回），交满上限之后再交被拦下。
func TestHandoffDailyLimitEscalates(t *testing.T) {
	eng := NewEngine(autoPolicy())
	req := SplitRequest{Mode: GroupSplit, Title: "三件事", Direct: true, Parts: []SplitPart{
		{Agent: "yoyo", Role: "甲", Brief: "做甲"},
		{Agent: "yoyo", Role: "乙", Brief: "做乙"},
		{Agent: "yoyo", Role: "丙", Brief: "做丙"},
	}}
	g, _ := receiveSplit(t, eng, deskAsk("m1", "做三件事"), req)
	ids := g.Tickets
	for i := 0; i < HandoffDailyLimit; i++ {
		from, to := ids[i%3], ids[(i+1)%3]
		if err := eng.Handoff(from, to, fmt.Sprintf("第 %d 次", i), nil); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	from, to := ids[HandoffDailyLimit%3], ids[(HandoffDailyLimit+1)%3]
	if got := handoffErr(eng.Handoff(from, to, "多出来的一次", nil)); got != HandoffDailyLimited {
		t.Fatalf("over the limit = %q", got)
	}
	if rep := lastReportOf(eng, from); rep.State != "blocked" {
		t.Fatalf("report %+v", rep)
	}
}

// TestHandoffSurvivesSnapshot 锁住记录和 direct 标记能存能还原，旧快照（没有这两项）读出来不是 direct。
func TestHandoffSurvivesSnapshot(t *testing.T) {
	eng := NewEngine(autoPolicy())
	g, a, b := directPair(t, eng)
	if err := eng.Handoff(a, b, "给你", nil); err != nil {
		t.Fatal(err)
	}
	snap, err := eng.Export()
	if err != nil {
		t.Fatal(err)
	}
	back := NewEngine(autoPolicy())
	back.Import(snap)
	got, ok := back.Group(g.ID)
	if !ok || !got.Direct || len(got.Handoffs) != 1 || got.Handoffs[0].To != b {
		t.Fatalf("restored %+v", got)
	}
	plain := NewEngine(autoPolicy())
	old, _ := receiveSplit(t, plain, deskAsk("m1", "做甲和乙"), twoParts())
	snap, _ = plain.Export()
	restored := NewEngine(autoPolicy())
	restored.Import(snap)
	if got, _ := restored.Group(old.ID); got.Direct || len(got.Handoffs) != 0 {
		t.Fatalf("plain %+v", got)
	}
}

// TestHandoffToolOnlyForDirectMembers 锁住 orchestrator_handoff 只给 direct 任务组的成员，说明里写明规矩；工具能跑通，交错对象时回可照着改的话。
func TestHandoffToolOnlyForDirectMembers(t *testing.T) {
	eng := NewEngine(autoPolicy())
	_, a, b := directPair(t, eng)
	ex := &Executor{Engine: eng}
	tools := ex.orchestratorTools(a, false)
	var handoff *agentloop.Tool
	for i := range tools {
		if tools[i].Name == "orchestrator_handoff" {
			handoff = &tools[i]
		}
	}
	if handoff == nil || len(tools) != 6 {
		t.Fatalf("direct member tools: %d", len(tools))
	}
	res, err := handoff.Run(context.Background(), agentloop.ToolCall{ID: "c1", Name: handoff.Name, Arguments: `{"to":"` + b + `","note":"接着做"}`})
	if err != nil || res.IsError || !strings.Contains(res.Text, b) {
		t.Fatalf("run %+v %v", res, err)
	}
	res, _ = handoff.Run(context.Background(), agentloop.ToolCall{ID: "c2", Name: handoff.Name, Arguments: `{"to":"tkt-999","note":"接着做"}`})
	if !res.IsError || !strings.Contains(res.Text, "tkt-999") {
		t.Fatalf("unknown target %+v", res)
	}

	var guide strings.Builder
	writeHandoffGuide(&guide, ex, a)
	for _, want := range []string{"orchestrator_handoff", b, "最多 3 次", "最多 20 次"} {
		if !strings.Contains(guide.String(), want) {
			t.Fatalf("guide misses %q:\n%s", want, guide.String())
		}
	}

	plain := NewEngine(autoPolicy())
	pg, _ := receiveSplit(t, plain, deskAsk("m1", "做甲和乙"), twoParts())
	pex := &Executor{Engine: plain}
	if n := len(pex.orchestratorTools(pg.Tickets[0], false)); n != 5 {
		t.Fatalf("plain member tools: %d", n)
	}
	var none strings.Builder
	writeHandoffGuide(&none, pex, pg.Tickets[0])
	if none.Len() != 0 {
		t.Fatalf("plain guide %q", none.String())
	}
}
