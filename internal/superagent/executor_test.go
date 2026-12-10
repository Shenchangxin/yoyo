// executor_test.go 锁住工人槽、派工启动，以及后台命令完成后的报告。

package superagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/runtime"
)

// TestHumanSlotAndBusyLaunch 锁住普通人槽满后，人还可以多占一个，第二张普通派工会返回 ErrBusy。
func TestHumanSlotAndBusyLaunch(t *testing.T) {
	slots := NewSlots(1)
	if fresh, err := slots.Reserve("a", "launch"); err != nil || !fresh {
		t.Fatal(err, fresh)
	}
	slots.Running("a")
	if _, err := slots.Reserve("b", "launch"); !errors.Is(err, ErrBusy) || !errors.Is(err, ErrLater) {
		t.Fatal(err)
	}
	if fresh, err := slots.Reserve("c", "person"); err != nil || !fresh {
		t.Fatal(err, fresh)
	}
	if _, err := slots.Reserve("d", "person"); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	slots.Free("c")
	if slots.Used() != 1 {
		t.Fatal(slots.Used())
	}

	eng := NewEngine(autoPolicy())
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	model := scriptModel{fn: func(context.Context, agentloop.Request) (agentloop.Assistant, error) {
		once.Do(func() { close(started) })
		<-release
		return agentloop.Assistant{ToolCalls: []agentloop.ToolCall{{
			ID: "r1", Name: "orchestrator_report", Arguments: `{"state":"ready","summary":"ok"}`,
		}}}, nil
	}}
	ex := NewExecutor(eng, NewSlots(1), model)
	first := acceptOn(t, eng, "m1", "room-a")
	second := acceptOn(t, eng, "m2", "room-b")
	if err := ex.Launch(first); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("model did not start")
	}
	if err := ex.Launch(second); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	close(release)
	waitOutcome(t, eng, first, "completed")
	ticket, _ := eng.Ticket(second)
	if ticket.Ended != nil || ticket.Assignments[0].State != "pending" {
		t.Fatalf("second %+v", ticket)
	}
}

// TestLaunchReportEndsTicket 锁住接受后的派工会跑到 ready，工单以 completed 结束。
// 工人对象还留着等下一句，但这一轮已经停下：界面不再把它当成正在输出，半句草稿也不留下。
func TestLaunchReportEndsTicket(t *testing.T) {
	eng := NewEngine(autoPolicy())
	var ticketID string
	var ex *Executor
	ex = NewExecutor(eng, NewSlots(2), scriptModel{fn: func(context.Context, agentloop.Request) (agentloop.Assistant, error) {
		if ticketID != "" {
			ex.drafts.apply(ticketID, agentloop.LiveText{Turn: 1, Step: 1, Text: "写到一半"}, time.Now())
		}
		return agentloop.Assistant{ToolCalls: []agentloop.ToolCall{{
			ID: "r1", Name: "orchestrator_report", Arguments: `{"state":"ready","summary":"done"}`,
		}}}, nil
	}})
	eng.OnLaunch = func(id string) {
		ticketID = id
		if err := ex.Launch(id); err != nil {
			t.Errorf("launch %s: %v", id, err)
		}
	}
	id := accept(t, eng, "m1")
	waitOutcome(t, eng, id, "completed")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, writing := ex.LiveLine(id)
		if !ex.Executing(id) && !writing {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ex.Executing(id) {
		t.Fatal("finished round still executing")
	}
	if _, ok := ex.LiveLine(id); ok {
		t.Fatal("draft survived the finished round")
	}
	if !ex.HasAgent(id) {
		t.Fatal("builtin worker should stay for the next message")
	}
	view := (&Runtime{eng: eng, exec: ex}).View()
	if len(view.Tickets) != 1 || view.Tickets[0].Live {
		t.Fatalf("live %+v", view.Tickets)
	}
}

// TestBackgroundShellThenReport 锁住超过前台预算的命令会在完成后把输出送回，再由报告结束工单。
func TestBackgroundShellThenReport(t *testing.T) {
	eng := NewEngine(autoPolicy())
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	ex := NewExecutor(eng, NewSlots(1), scriptModel{fn: func(_ context.Context, req agentloop.Request) (agentloop.Assistant, error) {
		last := agentloop.Message{}
		if len(req.Messages) > 0 {
			last = req.Messages[len(req.Messages)-1]
		}
		if last.Role == "user" && strings.Contains(last.Text, "finished") {
			return agentloop.Assistant{ToolCalls: []agentloop.ToolCall{{
				ID: "r1", Name: "orchestrator_report", Arguments: `{"state":"ready","summary":"saw job"}`,
			}}}, nil
		}
		if last.Role == "tool" && strings.Contains(last.Text, "output") {
			return agentloop.Assistant{ToolCalls: []agentloop.ToolCall{{
				ID: "r1", Name: "orchestrator_report", Arguments: `{"state":"ready","summary":"saw output"}`,
			}}}, nil
		}
		if last.Role == "tool" && strings.Contains(last.Text, "background") {
			return agentloop.Assistant{Text: "ack"}, nil
		}
		return agentloop.Assistant{ToolCalls: []agentloop.ToolCall{{
			ID: "s1", Name: "shell", Arguments: `{"command":"echo hi"}`,
		}}}, nil
	}})
	ex.Foreground = 30 * time.Millisecond
	ex.Shell = func(context.Context, string, string) (string, error) {
		once.Do(func() { close(started) })
		<-release
		return "output", nil
	}
	eng.OnLaunch = func(id string) { _ = ex.Launch(id) }
	id := accept(t, eng, "m1")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("shell did not start")
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	waitOutcome(t, eng, id, "completed")
}

// waitOutcome 等到 eng 里 ticketID 的结束结果是 outcome。超过三秒就失败。
func waitOutcome(t *testing.T, eng *Engine, ticketID, outcome string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ticket, ok := eng.Ticket(ticketID)
		if ok && ticket.Ended != nil && ticket.Ended.Outcome == outcome {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	ticket, _ := eng.Ticket(ticketID)
	t.Fatalf("ticket %+v", ticket)
}

// TestWrittenFilesReadsTheOpenSession 锁住报告发生时，还没落盘的写入也能从当前会话里读到。
func TestWrittenFilesReadsTheOpenSession(t *testing.T) {
	eng := NewEngine(autoPolicy())
	id := accept(t, eng, "m1")
	dir := filepath.Join(t.TempDir(), "tickets", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "beijing-weather-2026-12-10.md"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("晴"), 0o644); err != nil {
		t.Fatal(err)
	}
	eng.SetDirectory(id, dir, id)
	ex := NewExecutor(eng, NewSlots(1), nil)
	ag := agentloop.New("w", nil, nil, agentloop.Options{})
	ag.Session().Append(agentloop.EventToolResult, 1, 1, agentloop.ToolResultEvent{
		ID: "c1", Name: "write_file", Text: "wrote " + name,
	})
	ex.mu.Lock()
	ex.agents[id] = ag
	ex.mu.Unlock()
	rt := &Runtime{eng: eng, exec: ex}
	got := rt.WrittenFiles(id)
	if len(got) != 1 || got[0] != name {
		t.Fatalf("%v", got)
	}
	if rt.TicketDirectory(id) != dir {
		t.Fatal(rt.TicketDirectory(id))
	}
}

// TestTicketDirsStayApart 锁住两张工单各有一个目录，坏编号写不出执行根。
func TestTicketDirsStayApart(t *testing.T) {
	ex := NewExecutor(NewEngine(autoPolicy()), nil, nil)
	ex.Root = t.TempDir()
	one, err := ex.ticketDir("tkt-1")
	if err != nil {
		t.Fatal(err)
	}
	two, err := ex.ticketDir("tkt-2")
	if err != nil {
		t.Fatal(err)
	}
	if one == two || !strings.HasSuffix(one, filepath.Join("tickets", "tkt-1")) {
		t.Fatal(one, two)
	}
	if _, err := os.Stat(two); err != nil {
		t.Fatal(err)
	}
	if _, err := ex.ticketDir("../escape"); err == nil {
		t.Fatal("escaped")
	}
}

// TestReadyWaitsForOpenPlan 锁住计划还有未完成步骤时，ready 不结束工单。
func TestReadyWaitsForOpenPlan(t *testing.T) {
	eng := NewEngine(autoPolicy())
	ex := NewExecutor(eng, NewSlots(1), nil)
	ex.Root = t.TempDir()
	id := accept(t, eng, "m1")
	dir, err := ex.ensureWorkDir(id)
	if err != nil {
		t.Fatal(err)
	}
	runtime.WritePlanFile(dir, "ticket-"+id, "1. [in_progress] 同步到目标目录\n")
	res, err := ex.reportToolWith(id, true).Run(context.Background(), agentloop.ToolCall{
		Arguments: `{"state":"ready","summary":"写好了"}`,
	})
	if err != nil || !res.IsError {
		t.Fatalf("%+v %v", res, err)
	}
	ticket, _ := eng.Ticket(id)
	if ticket.Ended != nil {
		t.Fatal("ended")
	}
	runtime.WritePlanFile(dir, "ticket-"+id, "1. [complete] 同步到目标目录\n")
	res, err = ex.reportToolWith(id, true).Run(context.Background(), agentloop.ToolCall{
		Arguments: `{"state":"ready","summary":"可以试玩了"}`,
	})
	if err != nil || res.IsError || !res.Concludes {
		t.Fatalf("%+v %v", res, err)
	}
	ticket, _ = eng.Ticket(id)
	if ticket.Ended == nil || ticket.Ended.Outcome != "completed" {
		t.Fatalf("%+v", ticket.Ended)
	}
}

// TestTurnWithoutReportContinues 锁住只回了一句、没有完成报告时，工人会被催着再做，直到写出 ready。
func TestTurnWithoutReportContinues(t *testing.T) {
	eng := NewEngine(autoPolicy())
	var mu sync.Mutex
	n := 0
	ex := NewExecutor(eng, NewSlots(1), scriptModel{fn: func(context.Context, agentloop.Request) (agentloop.Assistant, error) {
		mu.Lock()
		n++
		call := n
		mu.Unlock()
		if call == 1 {
			return agentloop.Assistant{Text: "先更新计划"}, nil
		}
		return agentloop.Assistant{ToolCalls: []agentloop.ToolCall{{
			ID: "r1", Name: "orchestrator_report", Arguments: `{"state":"ready","summary":"done"}`,
		}}}, nil
	}})
	eng.OnLaunch = func(id string) {
		if err := ex.Launch(id); err != nil {
			t.Errorf("launch %s: %v", id, err)
		}
	}
	id := accept(t, eng, "m1")
	waitOutcome(t, eng, id, "completed")
	mu.Lock()
	defer mu.Unlock()
	if n < 2 {
		t.Fatalf("calls %d", n)
	}
}

// TestReadyQuestionStaysOpen 锁住做完同时提问时，工单不结束，问题按等人记下。
func TestReadyQuestionStaysOpen(t *testing.T) {
	eng := NewEngine(autoPolicy())
	id := accept(t, eng, "m1")
	res, err := (&Executor{Engine: eng}).reportToolWith(id, true).Run(context.Background(), agentloop.ToolCall{
		Arguments: `{"state":"ready","summary":"写好了","question":"是原作吗？"}`,
	})
	if err != nil || res.IsError || res.Text != "recorded blocked" {
		t.Fatalf("%+v %v", res, err)
	}
	ticket, _ := eng.Ticket(id)
	if ticket.Ended != nil || ticket.Attention != "是原作吗？" || TicketStage(&ticket).Action != "answer" {
		t.Fatalf("ended %+v stage %+v attention %q", ticket.Ended, TicketStage(&ticket), ticket.Attention)
	}
}

// scriptModel 把测试函数当成一次模型完成。
type scriptModel struct {
	fn func(context.Context, agentloop.Request) (agentloop.Assistant, error)
}

// Complete 调用 fn。ctx 与 req 原样传进去。
func (m scriptModel) Complete(ctx context.Context, req agentloop.Request) (agentloop.Assistant, error) {
	return m.fn(ctx, req)
}
