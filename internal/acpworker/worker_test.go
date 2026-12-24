// worker 的测试：经同进程的假 agent 跑完整的回合，看日志、续接、取消、超时、崩溃、要求登录、换模型、权限、空闲回收和进程上限。

package acpworker

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/acp/acptest"
	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/superagent"
)

func init() {
	promptQuiet = 40 * time.Millisecond
	promptQuietCap = 250 * time.Millisecond
}

// dialer 每次连接都起一个新的同进程假 agent。script 按第几次连接给脚本。
type dialer struct {
	mu     sync.Mutex
	script func(n int) acptest.Script
	agents []*acptest.Agent
}

func scripted(s acptest.Script) *dialer {
	return &dialer{script: func(int) acptest.Script { return s }}
}

func (d *dialer) dial(ctx context.Context, opts acp.Options) (*acp.Client, error) {
	d.mu.Lock()
	r, w, a := acptest.Pipe(d.script(len(d.agents) + 1))
	d.agents = append(d.agents, a)
	d.mu.Unlock()
	return acp.Connect(ctx, r, w, opts)
}

func (d *dialer) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.agents)
}

func (d *dialer) agent(i int) *acptest.Agent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.agents[i]
}

// record 收集回调的参数，回调可能在别的 goroutine 里。
type record[T any] struct {
	mu    sync.Mutex
	items []T
}

func (r *record[T]) add(v T) {
	r.mu.Lock()
	r.items = append(r.items, v)
	r.mu.Unlock()
}

func (r *record[T]) list() []T {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]T(nil), r.items...)
}

func newWorker(t *testing.T, d *dialer, edit func(*Config)) *Worker {
	t.Helper()
	return newWorkerIn(t, newPool(maxLive), d, edit)
}

// newWorkerIn 在池 p 里建一个连到 d 的工人，测试结束时关掉。
func newWorkerIn(t *testing.T, p *pool, d *dialer, edit func(*Config)) *Worker {
	t.Helper()
	cfg := Config{
		Spec:    superagent.WorkerSpec{TicketID: "T-1", Agent: "fake", Dir: t.TempDir(), System: "按工单做事。"},
		Dial:    d.dial,
		Version: "test",
	}
	if edit != nil {
		edit(&cfg)
	}
	w := open(cfg, p)
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// run 发一条消息，等这一轮跑完，返回回合结束。
func run(w *Worker, text string) agentloop.TurnEnd {
	w.Followup(agentloop.UserMessage{Text: text})
	w.WhenIdle()
	return lastEnd(w)
}

func lastEnd(w *Worker) agentloop.TurnEnd {
	events := w.Session().Events()
	for i := len(events) - 1; i >= 0; i-- {
		if end, ok := events[i].Data.(agentloop.TurnEnd); ok && events[i].Type == agentloop.EventTurnEnd {
			return end
		}
	}
	return agentloop.TurnEnd{}
}

func turnStarts(w *Worker) int {
	n := 0
	for _, ev := range w.Session().Events() {
		if ev.Type == agentloop.EventTurnStart {
			n++
		}
	}
	return n
}

func connected(w *Worker) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.client != nil
}

// eventually 等 cond 成立，最多两秒。
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitDone(t *testing.T, a *acptest.Agent) {
	t.Helper()
	select {
	case <-a.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the agent connection is still open")
	}
}

// echoTurns 记下每一轮的提示文字，回 reply。
func echoTurns(texts *record[string], reply string) func(*acptest.Turn) acp.StopReason {
	return func(t *acptest.Turn) acp.StopReason {
		texts.add(t.Text())
		if reply != "" {
			t.Say(reply)
		}
		return acp.StopEndTurn
	}
}

// slowTurn 开始后通知 started，然后一直等到被取消。
func slowTurn(started chan<- struct{}) func(*acptest.Turn) acp.StopReason {
	return func(t *acptest.Turn) acp.StopReason {
		started <- struct{}{}
		if t.WaitCancel(time.Minute) {
			return acp.StopCancelled
		}
		return acp.StopEndTurn
	}
}

// priorTurn 是一轮已经做完的旧日志。
func priorTurn(said string) []agentloop.Event {
	s := agentloop.NewSession()
	s.Append(agentloop.EventTurnStart, 1, 0, nil)
	s.Append(agentloop.EventUser, 1, 0, agentloop.UserMessage{Text: "做三步"})
	s.Append(agentloop.EventAssistant, 1, 1, agentloop.Assistant{Text: said, Finish: "stop"})
	s.Append(agentloop.EventTurnEnd, 1, 0, agentloop.TurnEnd{Kind: "completed"})
	return s.Events()
}

var closeCaps = map[string]any{"loadSession": true, "sessionCapabilities": map[string]any{"close": map[string]any{}}}

func TestWorkerToolsTurnLandsInJournal(t *testing.T) {
	var usage record[superagent.Usage]
	var pointers record[string]
	d := scripted(acptest.Script{OnPrompt: acptest.ToolsTurn})
	w := newWorker(t, d, func(c *Config) {
		c.Spec.OnUsage = usage.add
		c.Spec.OnPointer = pointers.add
	})
	if end := run(w, "把 a 改成 b"); end.Kind != "completed" {
		t.Fatalf("turn end = %+v", end)
	}
	path := filepath.Join(w.spec.Dir, "a.txt")
	wantLines(t, superagent.TranscriptLines(w.Session().Events()),
		[3]string{"user", "", "把 a 改成 b"},
		[3]string{"assistant", "", "先看一下。"},
		[3]string{"reasoning", "", "想想怎么改"},
		[3]string{"tool_call", "edit_file", "*"},
		[3]string{"tool_result", "edit_file", "wrote " + path + "\ndiff " + path + ": 1 -> 1 lines"},
		[3]string{"tool_call", "update_plan", "*"},
		[3]string{"tool_result", "update_plan", "1. [complete] 改 a.txt\n2. [in_progress] 跑测试"},
		[3]string{"assistant", "", "改好了。"},
	)
	if got := usage.list(); len(got) != 1 || got[0] != (superagent.Usage{Used: 1200, Size: 200000, Cost: 0.02, Currency: "USD"}) {
		t.Fatalf("usage = %+v", got)
	}
	if got := pointers.list(); len(got) != 1 || got[0] != "sess-1" {
		t.Fatalf("pointers = %v", got)
	}
	if s := d.agent(0).Sessions(); len(s) != 1 || s[0].Cwd != w.spec.Dir {
		t.Fatalf("sessions = %+v", s)
	}
}

func TestWorkerInstructionsLeadFirstPromptWithoutSystemPrompt(t *testing.T) {
	var texts record[string]
	d := scripted(acptest.Script{OnPrompt: echoTurns(&texts, "好")})
	w := newWorker(t, d, nil)
	run(w, "第一条")
	run(w, "第二条")
	got := texts.list()
	if len(got) != 2 || got[0] != "<yoyo-instructions>\n按工单做事。\n</yoyo-instructions>\n\n第一条" || got[1] != "第二条" {
		t.Fatalf("prompts = %q", got)
	}
	if s := d.agent(0).Sessions(); len(s) != 1 || s[0].System != nil {
		t.Fatalf("sessions = %+v", s)
	}
}

func TestWorkerUsesSystemPromptAndExtraDirsWhenSupported(t *testing.T) {
	var texts record[string]
	d := scripted(acptest.Script{
		Caps:     map[string]any{"sessionCapabilities": map[string]any{"systemPrompt": map[string]any{}, "additionalDirectories": map[string]any{}}},
		OnPrompt: echoTurns(&texts, ""),
	})
	shared, before := t.TempDir(), t.TempDir()
	w := newWorker(t, d, func(c *Config) {
		c.Spec.Roots = []string{shared}
		c.Spec.ReadRoots = []string{before}
	})
	run(w, "开始")
	if got := texts.list(); len(got) != 1 || got[0] != "开始" {
		t.Fatalf("prompts = %q", got)
	}
	s := d.agent(0).Sessions()[0]
	if s.System == nil || s.System.Mode != "append" || s.System.Text != "按工单做事。" {
		t.Fatalf("system prompt = %+v", s.System)
	}
	if !slices.Equal(s.Dirs, []string{shared, before}) {
		t.Fatalf("additional directories = %v", s.Dirs)
	}
}

func TestWorkerGivesControlPlaneThroughBridge(t *testing.T) {
	d := scripted(acptest.Script{})
	w := newWorker(t, d, func(c *Config) {
		c.MCPURL = "http://127.0.0.1:4321/mcp"
		c.MCPToken = "tok-secret"
		c.Exe = filepath.Join("bin", "yoyo.exe")
	})
	run(w, "hi")
	servers := d.agent(0).Sessions()[0].McpServers
	if len(servers) != 1 {
		t.Fatalf("mcp servers = %+v", servers)
	}
	m := servers[0]
	if m.Name != "yoyo" || m.Command != filepath.Join("bin", "yoyo.exe") || len(m.Args) != 0 {
		t.Fatalf("bridge = %+v", m)
	}
	env := map[string]string{}
	for _, e := range m.Env {
		env[e.Name] = e.Value
	}
	if env["YOYO_MCP_BRIDGE"] != "1" || env["YOYO_MCP_URL"] != "http://127.0.0.1:4321/mcp" || env["YOYO_MCP_TOKEN"] != "tok-secret" {
		t.Fatalf("bridge env = %v", env)
	}
}

func TestMCPServersPreferHTTP(t *testing.T) {
	caps := acp.AgentCapabilities{McpCapabilities: acp.McpCapabilities{HTTP: true}}
	got := mcpServers(caps, "http://127.0.0.1:1/mcp", "tok", "yoyo.exe", false)
	if len(got) != 1 || got[0].Type != "http" || got[0].URL != "http://127.0.0.1:1/mcp" || got[0].Command != "" {
		t.Fatalf("servers = %+v", got)
	}
	if len(got[0].Headers) != 1 || got[0].Headers[0] != (acp.HTTPHeader{Name: "Authorization", Value: "Bearer tok"}) {
		t.Fatalf("headers = %+v", got[0].Headers)
	}
	if len(mcpServers(caps, "", "tok", "x", false)) != 0 || len(mcpServers(caps, "http://x", "", "x", false)) != 0 {
		t.Fatal("no control plane without both url and token")
	}
	if len(mcpServers(caps, "http://127.0.0.1:1/mcp", "tok", "yoyo.exe", true)) != 0 {
		t.Fatal("a direct config must not also be registered over ACP")
	}
}

func TestWorkerResumesThenLoadsThenStartsNew(t *testing.T) {
	caps := map[string]any{"loadSession": true, "sessionCapabilities": map[string]any{"resume": map[string]any{}}}
	for _, tc := range []struct {
		name       string
		script     acptest.Script
		want, not  []string
		newSession bool
	}{
		{"resume", acptest.Script{Caps: caps}, []string{"session/resume"}, []string{"session/load", "session/new"}, false},
		{"load", acptest.Script{Caps: caps, ResumeFails: true}, []string{"session/resume", "session/load"}, []string{"session/new"}, false},
		{"new", acptest.Script{Caps: caps, ResumeFails: true, LoadFails: true}, []string{"session/resume", "session/load", "session/new"}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var texts record[string]
			var pointers record[string]
			script := tc.script
			script.Replay = []map[string]any{chunk("old history")}
			script.OnPrompt = echoTurns(&texts, "接着做")
			d := scripted(script)
			w := newWorker(t, d, func(c *Config) {
				c.Spec.Pointer = "sess-old"
				c.Spec.OnPointer = pointers.add
			})
			w.Restore(priorTurn("上次做到第二步。"), 1)
			if end := run(w, "继续"); end.Kind != "completed" {
				t.Fatalf("turn end = %+v", end)
			}
			calls := d.agent(0).Calls()
			for _, m := range tc.want {
				if !slices.Contains(calls, m) {
					t.Fatalf("calls %v lack %s", calls, m)
				}
			}
			for _, m := range tc.not {
				if slices.Contains(calls, m) {
					t.Fatalf("calls %v include %s", calls, m)
				}
			}
			text := texts.list()[0]
			if tc.newSession {
				if got := pointers.list(); len(got) != 1 || got[0] != "sess-1" {
					t.Fatalf("pointers = %v", got)
				}
				for _, part := range []string{"<yoyo-instructions>", "原来的会话接不上了", "上次的摘要：上次做到第二步。", "继续"} {
					if !strings.Contains(text, part) {
						t.Fatalf("first prompt lacks %q:\n%s", part, text)
					}
				}
			} else {
				if got := pointers.list(); len(got) != 0 {
					t.Fatalf("pointer changed on %s: %v", tc.name, got)
				}
				if text != "继续" {
					t.Fatalf("prompt = %q", text)
				}
			}
			if turn := w.Session().Events()[len(w.Session().Events())-1].Turn; turn != 2 {
				t.Fatalf("turn after restore = %d, want 2", turn)
			}
			for _, line := range superagent.TranscriptLines(w.Session().Events()) {
				if strings.Contains(line.Text, "old history") {
					t.Fatal("replayed history leaked into the journal")
				}
			}
		})
	}
}

// TestHandoverStartsWithoutContinuationNote 锁住改派后新工人的第一条消息不说「会话接不上」：交接那一行不算之前的记录。
func TestHandoverStartsWithoutContinuationNote(t *testing.T) {
	var texts record[string]
	d := scripted(acptest.Script{OnPrompt: echoTurns(&texts, "好")})
	w := newWorker(t, d, nil)
	w.Restore(nil, 3)
	w.Session().Append(agentloop.EventUser, 3, 0, agentloop.UserMessage{ID: "handover-asg-2", Source: "handover", Text: "改由 Codex 接手"})
	if end := run(w, "派工正文"); end.Kind != "completed" {
		t.Fatalf("turn end = %+v", end)
	}
	if text := texts.list()[0]; strings.Contains(text, "原来的会话接不上了") || !strings.Contains(text, "派工正文") {
		t.Fatalf("first prompt:\n%s", text)
	}
}

func TestWorkerCancelDropsQueuedInput(t *testing.T) {
	started := make(chan struct{}, 4)
	d := scripted(acptest.Script{OnPrompt: slowTurn(started)})
	w := newWorker(t, d, nil)
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	w.Followup(agentloop.UserMessage{Text: "排队的"})
	w.Cancel(agentloop.CancelCause{Kind: "user", Reason: "换方向"}, false)
	w.WhenIdle()
	if end := lastEnd(w); end.Kind != "aborted" || end.Reason != "user: 换方向" {
		t.Fatalf("turn end = %+v", end)
	}
	if n := turnStarts(w); n != 1 {
		t.Fatalf("turns = %d, want the queued input dropped", n)
	}
	if !slices.Contains(d.agent(0).Calls(), "session/cancel") {
		t.Fatalf("calls = %v, want session/cancel", d.agent(0).Calls())
	}
	if w.Status() != "idle" {
		t.Fatalf("status = %s", w.Status())
	}
}

func TestWorkerCancelKeepsInboxForNextTurn(t *testing.T) {
	started := make(chan struct{}, 4)
	var texts record[string]
	slow := slowTurn(started)
	d := scripted(acptest.Script{OnPrompt: func(t *acptest.Turn) acp.StopReason {
		if strings.Contains(t.Text(), "慢") {
			return slow(t)
		}
		return echoTurns(&texts, "收到")(t)
	}})
	w := newWorker(t, d, nil)
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	w.Followup(agentloop.UserMessage{Text: "补一句"})
	w.Cancel(agentloop.CancelCause{Kind: "steer"}, true)
	w.WhenIdle()
	if n := turnStarts(w); n != 2 {
		t.Fatalf("turns = %d, want 2", n)
	}
	if end := lastEnd(w); end.Kind != "completed" {
		t.Fatalf("turn end = %+v", end)
	}
	if got := texts.list(); len(got) != 1 || got[0] != "补一句" {
		t.Fatalf("prompts = %q", got)
	}
}

func TestWorkerTurnTimeout(t *testing.T) {
	started := make(chan struct{}, 4)
	d := scripted(acptest.Script{OnPrompt: slowTurn(started)})
	w := newWorker(t, d, func(c *Config) { c.TurnTimeout = 80 * time.Millisecond })
	if end := run(w, "很久"); end.Kind != "aborted" || end.Reason != superagent.ReasonTurnTimeout {
		t.Fatalf("turn end = %+v", end)
	}
	if got := w.Caps(); got != (superagent.WorkerCaps{Nudges: 1, External: true}) {
		t.Fatalf("caps = %+v", got)
	}
	if got := open(Config{TurnTimeout: 3 * time.Minute}, newPool(1)).Caps().TurnMinutes; got != 3 {
		t.Fatalf("TurnMinutes = %d", got)
	}
}

// withQuiet 把静默判定收成测试能等完的间隔，结束时还原。
func withQuiet(t *testing.T, model, tool, tick time.Duration) {
	t.Helper()
	oldModel, oldTool, oldTick := quietModel, quietTool, quietTick
	quietModel, quietTool, quietTick = model, tool, tick
	t.Cleanup(func() { quietModel, quietTool, quietTick = oldModel, oldTool, oldTick })
}

// TestWorkerStallDropsASilentSession 锁住一轮从头到尾没有更新时，记成 agent stalled，丢掉连接和会话编号。
func TestWorkerStallDropsASilentSession(t *testing.T) {
	withQuiet(t, 200*time.Millisecond, time.Minute, 20*time.Millisecond)
	started := make(chan struct{}, 1)
	var pointers record[string]
	d := scripted(acptest.Script{OnPrompt: slowTurn(started)})
	w := newWorker(t, d, func(c *Config) { c.Spec.OnPointer = pointers.add })
	if end := run(w, "卡住"); end.Kind != "error" || end.Reason != errStalled.Error() {
		t.Fatalf("turn end = %+v", end)
	}
	if connected(w) {
		t.Fatal("stalled connection was kept")
	}
	if got := pointers.list(); len(got) != 2 || got[0] == "" || got[1] != "" {
		t.Fatalf("pointers = %v, want the silent session dropped", got)
	}
}

// TestWorkerStallKeepsASessionThatAnswered 锁住已经有过更新、之后又静默时，丢掉连接但留着会话编号，下一轮还能续接。
func TestWorkerStallKeepsASessionThatAnswered(t *testing.T) {
	withQuiet(t, 200*time.Millisecond, time.Minute, 20*time.Millisecond)
	var pointers record[string]
	d := scripted(acptest.Script{OnPrompt: func(t *acptest.Turn) acp.StopReason {
		t.Say("还在看")
		if t.WaitCancel(time.Minute) {
			return acp.StopCancelled
		}
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, func(c *Config) { c.Spec.OnPointer = pointers.add })
	if end := run(w, "卡住"); end.Kind != "error" || end.Reason != errStalled.Error() {
		t.Fatalf("turn end = %+v", end)
	}
	if got := pointers.list(); len(got) != 1 || got[0] == "" {
		t.Fatalf("pointers = %v, want the session kept", got)
	}
}

// TestWorkerStallWaitsOutAnOpenTool 锁住工具还没返回时不按模型静默的短上限取消。
func TestWorkerStallWaitsOutAnOpenTool(t *testing.T) {
	withQuiet(t, 40*time.Millisecond, time.Second, 10*time.Millisecond)
	started := make(chan struct{}, 1)
	d := scripted(acptest.Script{OnPrompt: func(t *acptest.Turn) acp.StopReason {
		t.Tool(map[string]any{"toolCallId": "c1", "kind": "read", "status": "in_progress", "title": "read"})
		started <- struct{}{}
		if t.WaitCancel(time.Minute) {
			return acp.StopCancelled
		}
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, nil)
	w.Followup(agentloop.UserMessage{Text: "读一下"})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("tool turn did not start")
	}
	time.Sleep(160 * time.Millisecond)
	if w.Status() != "running" {
		t.Fatalf("status = %s, an open tool was stalled on the model budget", w.Status())
	}
	w.Cancel(agentloop.CancelCause{Kind: "steer"}, false)
	w.WhenIdle()
}

// TestWorkerStallWaitsWhileApprovalIsOpen 锁住等人批准时不把这一轮当成静默。
func TestWorkerStallWaitsWhileApprovalIsOpen(t *testing.T) {
	withQuiet(t, 40*time.Millisecond, time.Second, 10*time.Millisecond)
	started := make(chan struct{}, 1)
	d := scripted(acptest.Script{OnPrompt: func(t *acptest.Turn) acp.StopReason {
		_, _ = t.Permission(map[string]any{"toolCallId": "p1", "title": "rm -rf build", "kind": "execute"}, acptest.DefaultPermOptions())
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, func(c *Config) {
		c.Approve = func(ctx context.Context, _ Approval) (bool, error) {
			started <- struct{}{}
			<-ctx.Done()
			return false, ctx.Err()
		}
	})
	w.Followup(agentloop.UserMessage{Text: "要批准"})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("approval did not open")
	}
	time.Sleep(160 * time.Millisecond)
	if w.Status() != "running" {
		t.Fatalf("status = %s, approval wait was treated as a stall", w.Status())
	}
	w.Cancel(agentloop.CancelCause{Kind: "steer"}, false)
	w.WhenIdle()
}

func TestWorkerCrashReconnectsAndLoads(t *testing.T) {
	d := &dialer{script: func(n int) acptest.Script {
		if n == 1 {
			return acptest.Script{OnPrompt: func(t *acptest.Turn) acp.StopReason {
				t.Say("about to fail")
				t.Crash(3, "boom")
				return acp.StopEndTurn
			}}
		}
		return acptest.Script{}
	}}
	var runs record[error]
	w := newWorker(t, d, func(c *Config) { c.OnRun = runs.add })
	end := run(w, "做")
	if end.Kind != "error" || !strings.HasPrefix(end.Reason, "agent exited") {
		t.Fatalf("crash turn end = %+v", end)
	}
	if connected(w) {
		t.Fatal("a dead connection was kept")
	}
	if end := run(w, "再来"); end.Kind != "completed" {
		t.Fatalf("turn after crash = %+v", end)
	}
	if d.count() != 2 {
		t.Fatalf("dials = %d, want 2", d.count())
	}
	if calls := d.agent(1).Calls(); !slices.Contains(calls, "session/load") || slices.Contains(calls, "session/new") {
		t.Fatalf("reconnect calls = %v, want session/load of the old session", calls)
	}
	if got := runs.list(); len(got) != 2 || got[0] != nil || got[1] != nil {
		t.Fatalf("OnRun = %v", got)
	}
}

func TestWorkerLoginExpiryTellsBuddy(t *testing.T) {
	d := scripted(acptest.Script{PromptError: &acp.RPCError{Code: acp.CodeInternalError, Message: "Failed to authenticate: this login reached its time limit and cannot be renewed"}})
	var auth record[string]
	w := newWorker(t, d, func(c *Config) { c.OnAuth = auth.add })
	if end := run(w, "做"); end.Kind != "error" || end.Reason != superagent.ReasonAuthRequired {
		t.Fatalf("turn end = %+v", end)
	}
	if got := auth.list(); len(got) != 1 {
		t.Fatalf("OnAuth = %q", got)
	}
}

func TestWorkerQuotaIsNotLogin(t *testing.T) {
	d := scripted(acptest.Script{PromptError: &acp.RPCError{Code: acp.CodeInternalError, Message: "Failed to authenticate: You've hit your 5-hour limit"}})
	var auth record[string]
	w := newWorker(t, d, func(c *Config) { c.OnAuth = auth.add })
	end := run(w, "做")
	if end.Kind != "error" || superagent.Classify(end.Reason) != superagent.ClassFail || !superagent.QuotaLimit(end.Reason) {
		t.Fatalf("turn end = %+v", end)
	}
	if got := auth.list(); len(got) != 0 {
		t.Fatalf("quota called OnAuth: %q", got)
	}
}

func TestWorkerAuthRequiredTellsBuddy(t *testing.T) {
	d := scripted(acptest.Script{NeedAuth: true})
	var auth record[string]
	var runs record[error]
	w := newWorker(t, d, func(c *Config) {
		c.OnAuth = auth.add
		c.OnRun = runs.add
		c.Redact = func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "required", "[redacted]") }
	})
	if end := run(w, "做"); end.Kind != "error" || end.Reason != superagent.ReasonAuthRequired {
		t.Fatalf("turn end = %+v", end)
	}
	if got := auth.list(); len(got) != 1 || !strings.Contains(got[0], "[redacted]") {
		t.Fatalf("OnAuth = %q", got)
	}
	if got := runs.list(); len(got) != 0 {
		t.Fatalf("OnRun = %v, want login failures left to OnAuth", got)
	}
	waitDone(t, d.agent(0))
}

func TestWorkerSwitchesToChosenModel(t *testing.T) {
	models := []acp.ModelInfo{{ModelID: "m1", Name: "One"}, {ModelID: "m2", Name: "Two"}}
	for model, want := range map[string]bool{"m2": true, "m1": false, "": false} {
		d := scripted(acptest.Script{Models: models})
		w := newWorker(t, d, func(c *Config) { c.Model = model })
		if end := run(w, "hi"); end.Kind != "completed" {
			t.Fatalf("model %q: turn end = %+v", model, end)
		}
		if got := slices.Contains(d.agent(0).Calls(), "session/set_model"); got != want {
			t.Fatalf("model %q: set_model sent = %v, want %v", model, got, want)
		}
	}
}

// permTurn 要一次执行命令的权限，再把得到的选择说出来。
func permTurn(options []acp.PermissionOption) func(*acptest.Turn) acp.StopReason {
	return func(t *acptest.Turn) acp.StopReason {
		out, err := t.Permission(map[string]any{"toolCallId": "p1", "title": "rm -rf build", "kind": "execute", "rawInput": map[string]any{"command": "rm -rf build"}}, options)
		if err != nil {
			t.Say("permission error: " + err.Error())
			return acp.StopEndTurn
		}
		t.Say("outcome " + out.Outcome + " " + out.OptionID)
		return acp.StopEndTurn
	}
}

func TestPermissionBridge(t *testing.T) {
	allow := func(context.Context, Approval) (bool, error) { return true, nil }
	rejectOnly := []acp.PermissionOption{{OptionID: "no", Name: "No", Kind: acp.PermRejectOnce}}
	for _, tc := range []struct {
		name    string
		options []acp.PermissionOption
		approve func(context.Context, Approval) (bool, error)
		said    string
		denied  bool
	}{
		{"nil approve denies", acptest.DefaultPermOptions(), nil, "outcome selected reject", true},
		{"approved picks allow_once", acptest.DefaultPermOptions(), allow, "outcome selected allow", false},
		{"error denies", acptest.DefaultPermOptions(), func(context.Context, Approval) (bool, error) { return true, errors.New("broker down") }, "outcome selected reject", true},
		{"no allow option rejects", rejectOnly, allow, "outcome selected no", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen record[Approval]
			d := scripted(acptest.Script{OnPrompt: permTurn(tc.options)})
			w := newWorker(t, d, func(c *Config) {
				if tc.approve != nil {
					c.Approve = func(ctx context.Context, a Approval) (bool, error) {
						seen.add(a)
						return tc.approve(ctx, a)
					}
				}
			})
			run(w, "清理")
			lines := superagent.TranscriptLines(w.Session().Events())
			wantLines(t, lines,
				[3]string{"user", "", "清理"},
				[3]string{"tool_call", "shell", `{"command":"rm -rf build"}`},
				[3]string{"tool_result", "shell", "*"},
				[3]string{"assistant", "", tc.said},
			)
			if lines[2].Error != tc.denied {
				t.Fatalf("result = %+v, denied %v", lines[2], tc.denied)
			}
			if tc.approve != nil {
				got := seen.list()
				if len(got) != 1 || got[0].Kind != "execute" || got[0].Name != "shell" || got[0].Command != "rm -rf build" || got[0].Label() != "rm -rf build" {
					t.Fatalf("approvals = %+v", got)
				}
			}
		})
	}
}

func TestPermissionWaitShowsOnTicket(t *testing.T) {
	old := attentionDelay
	attentionDelay = 10 * time.Millisecond
	t.Cleanup(func() { attentionDelay = old })
	for _, tc := range []struct {
		name  string
		delay time.Duration
		want  []string
	}{
		{"slow approval", 150 * time.Millisecond, []string{"等批准：rm -rf build", ""}},
		{"instant approval", 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var notes record[string]
			d := scripted(acptest.Script{OnPrompt: permTurn(acptest.DefaultPermOptions())})
			w := newWorker(t, d, func(c *Config) {
				c.Spec.OnAttention = notes.add
				c.Approve = func(context.Context, Approval) (bool, error) {
					time.Sleep(tc.delay)
					return true, nil
				}
			})
			run(w, "清理")
			if got := notes.list(); !slices.Equal(got, tc.want) {
				t.Fatalf("attention = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChoicePermissionWaitsForThePerson(t *testing.T) {
	options := []acp.PermissionOption{
		{OptionID: "first", Name: "First", Kind: acp.PermAllowOnce},
		{OptionID: "second", Name: "Second", Kind: acp.PermAllowOnce},
		{OptionID: "reject", Name: "Reject", Kind: acp.PermRejectOnce},
	}
	askTurn := func(title string) func(*acptest.Turn) acp.StopReason {
		return func(turn *acptest.Turn) acp.StopReason {
			out, err := turn.Permission(map[string]any{"toolCallId": "q1", "title": title, "kind": "other"}, options)
			if err != nil {
				turn.Say("permission error: " + err.Error())
				return acp.StopEndTurn
			}
			turn.Say("outcome " + out.Outcome + " " + out.OptionID)
			return acp.StopEndTurn
		}
	}
	for _, title := range []string{"AskUserQuestion", "Pick a path"} {
		t.Run(title, func(t *testing.T) {
			asked := make(chan string, 1)
			release := make(chan string)
			d := scripted(acptest.Script{OnPrompt: askTurn(title)})
			w := newWorker(t, d, func(c *Config) {
				c.Approve = func(context.Context, Approval) (bool, error) {
					t.Error("choice went to Approve")
					return true, nil
				}
				c.Ask = func(ctx context.Context, question string) (string, error) {
					asked <- question
					select {
					case ans := <-release:
						return ans, nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				}
			})
			w.Followup(agentloop.UserMessage{Text: "选"})
			var form string
			select {
			case form = <-asked:
			case <-time.After(3 * time.Second):
				t.Fatal("choice never asked")
			}
			if !strings.Contains(form, `"hold":true`) || !strings.Contains(form, `"id":"second"`) {
				t.Fatalf("form = %s", form)
			}
			time.Sleep(80 * time.Millisecond)
			if end := lastEnd(w); end.Kind != "" {
				t.Fatalf("turn ended before the person answered: %+v", end)
			}
			release <- "choice: second — Second\nnote: operator answered"
			w.WhenIdle()
			lines := superagent.TranscriptLines(w.Session().Events())
			if last := lines[len(lines)-1]; last.Text != "outcome selected second" {
				t.Fatalf("agent saw %q", last.Text)
			}
		})
	}
}

func TestChoicePermissionRejectsAndCancels(t *testing.T) {
	options := []acp.PermissionOption{
		{OptionID: "first", Name: "First", Kind: acp.PermAllowOnce},
		{OptionID: "second", Name: "Second", Kind: acp.PermAllowOnce},
		{OptionID: "reject", Name: "Reject", Kind: acp.PermRejectOnce},
	}
	turn := func(t *acptest.Turn) acp.StopReason {
		out, err := t.Permission(map[string]any{"toolCallId": "q1", "title": "AskUserQuestion", "kind": "other"}, options)
		if err != nil {
			t.Say("permission error: " + err.Error())
			return acp.StopEndTurn
		}
		t.Say("outcome " + out.Outcome + " " + out.OptionID)
		return acp.StopEndTurn
	}

	t.Run("skip", func(t *testing.T) {
		d := scripted(acptest.Script{OnPrompt: turn})
		w := newWorker(t, d, func(c *Config) {
			c.Ask = func(context.Context, string) (string, error) { return "operator decision: deny", nil }
		})
		run(w, "选")
		lines := superagent.TranscriptLines(w.Session().Events())
		if last := lines[len(lines)-1]; last.Text != "outcome selected reject" {
			t.Fatalf("agent saw %q", last.Text)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		asked := make(chan struct{}, 1)
		d := scripted(acptest.Script{OnPrompt: turn})
		w := newWorker(t, d, func(c *Config) {
			c.Ask = func(ctx context.Context, _ string) (string, error) {
				asked <- struct{}{}
				<-ctx.Done()
				return "", ctx.Err()
			}
		})
		w.Followup(agentloop.UserMessage{Text: "选"})
		<-asked
		w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
		w.WhenIdle()
		lines := superagent.TranscriptLines(w.Session().Events())
		if last := lines[len(lines)-1]; last.Text != "outcome cancelled" {
			t.Fatalf("agent saw %q", last.Text)
		}
	})
}

func TestFormElicitationWaitsForThePerson(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"dir": map[string]any{
				"type": "string",
				"oneOf": []map[string]any{
					{"const": "keep", "title": "继续写下去"},
					{"const": "stop", "title": "到此停止"},
				},
			},
		},
		"required": []string{"dir"},
	}
	asked := make(chan string, 1)
	release := make(chan string)
	d := scripted(acptest.Script{OnPrompt: func(turn *acptest.Turn) acp.StopReason {
		out, err := turn.Elicit(map[string]any{"message": "先选一个方向", "requestedSchema": schema})
		if err != nil {
			turn.Say("elicit error: " + err.Error())
			return acp.StopEndTurn
		}
		turn.Say("elicit " + out.Action + " " + stringifyContent(out.Content))
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, func(c *Config) {
		c.Approve = func(context.Context, Approval) (bool, error) {
			t.Error("elicitation went to Approve")
			return true, nil
		}
		c.Ask = func(ctx context.Context, question string) (string, error) {
			asked <- question
			select {
			case ans := <-release:
				return ans, nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	})
	w.Followup(agentloop.UserMessage{Text: "问"})
	var form string
	select {
	case form = <-asked:
	case <-time.After(3 * time.Second):
		t.Fatal("elicitation never asked")
	}
	if !strings.Contains(form, `"hold":true`) || !strings.Contains(form, `"id":"stop"`) || strings.Contains(form, `"recommended"`) {
		t.Fatalf("form = %s", form)
	}
	time.Sleep(80 * time.Millisecond)
	if end := lastEnd(w); end.Kind != "" {
		t.Fatalf("turn ended before the person answered: %+v", end)
	}
	release <- "dir: stop — 到此停止\nnote: operator answered"
	w.WhenIdle()
	lines := superagent.TranscriptLines(w.Session().Events())
	if last := lines[len(lines)-1]; last.Text != `elicit accept {"dir":"stop"}` {
		t.Fatalf("agent saw %q", last.Text)
	}
}

func TestFormElicitationDeclinesAndCancels(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"dir": map[string]any{"type": "string", "enum": []string{"keep", "stop"}},
		},
	}
	turn := func(t *acptest.Turn) acp.StopReason {
		out, err := t.Elicit(map[string]any{"message": "先选一个方向", "requestedSchema": schema})
		if err != nil {
			t.Say("elicit error: " + err.Error())
			return acp.StopEndTurn
		}
		t.Say("elicit " + out.Action)
		return acp.StopEndTurn
	}

	t.Run("skip", func(t *testing.T) {
		d := scripted(acptest.Script{OnPrompt: turn})
		w := newWorker(t, d, func(c *Config) {
			c.Ask = func(context.Context, string) (string, error) { return "operator decision: deny", nil }
		})
		run(w, "问")
		lines := superagent.TranscriptLines(w.Session().Events())
		if last := lines[len(lines)-1]; last.Text != "elicit decline" {
			t.Fatalf("agent saw %q", last.Text)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		asked := make(chan struct{}, 1)
		d := scripted(acptest.Script{OnPrompt: turn})
		w := newWorker(t, d, func(c *Config) {
			c.Ask = func(ctx context.Context, _ string) (string, error) {
				asked <- struct{}{}
				<-ctx.Done()
				return "", ctx.Err()
			}
		})
		w.Followup(agentloop.UserMessage{Text: "问"})
		<-asked
		w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
		w.WhenIdle()
		lines := superagent.TranscriptLines(w.Session().Events())
		if last := lines[len(lines)-1]; last.Text != "elicit cancel" {
			t.Fatalf("agent saw %q", last.Text)
		}
	})
}

func stringifyContent(content map[string]any) string {
	b, _ := json.Marshal(content)
	return string(b)
}

func TestPermissionCancelledWithTurn(t *testing.T) {
	asked := make(chan struct{}, 1)
	d := scripted(acptest.Script{OnPrompt: permTurn(acptest.DefaultPermOptions())})
	w := newWorker(t, d, func(c *Config) {
		c.Approve = func(ctx context.Context, _ Approval) (bool, error) {
			asked <- struct{}{}
			<-ctx.Done()
			return false, ctx.Err()
		}
	})
	w.Followup(agentloop.UserMessage{Text: "清理"})
	<-asked
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w.WhenIdle()
	if end := lastEnd(w); end.Kind != "aborted" || end.Reason != "user" {
		t.Fatalf("turn end = %+v", end)
	}
	lines := superagent.TranscriptLines(w.Session().Events())
	if last := lines[len(lines)-1]; last.Text != "outcome cancelled" {
		t.Fatalf("agent saw %q, want a cancelled outcome", last.Text)
	}
}

func TestWorkerIdleSuspendKeepsSession(t *testing.T) {
	var pointers record[string]
	d := scripted(acptest.Script{Caps: closeCaps})
	w := newWorker(t, d, func(c *Config) {
		c.IdleTimeout = 30 * time.Millisecond
		c.Spec.OnPointer = pointers.add
	})
	run(w, "一")
	eventually(t, "the idle process to stop", func() bool { return !connected(w) && w.pool.size() == 0 })
	waitDone(t, d.agent(0))
	if slices.Contains(d.agent(0).Calls(), "session/close") {
		t.Fatal("idle suspend closed the session")
	}
	if end := run(w, "二"); end.Kind != "completed" {
		t.Fatalf("turn after suspend = %+v", end)
	}
	if d.count() != 2 || !slices.Contains(d.agent(1).Calls(), "session/load") {
		t.Fatalf("dials = %d, second calls = %v", d.count(), d.agent(1).Calls())
	}
	if got := pointers.list(); len(got) != 1 {
		t.Fatalf("pointers = %v, want the session kept", got)
	}
}

func TestPoolStopsLeastRecentlyUsedIdleWorker(t *testing.T) {
	p := newPool(1)
	d1, d2 := scripted(acptest.Script{}), scripted(acptest.Script{})
	w1 := newWorkerIn(t, p, d1, nil)
	w2 := newWorkerIn(t, p, d2, nil)
	run(w1, "一")
	if p.size() != 1 {
		t.Fatalf("live = %d", p.size())
	}
	run(w2, "二")
	eventually(t, "the older idle worker to stop", func() bool { return !connected(w1) })
	waitDone(t, d1.agent(0))
	if !connected(w2) || p.size() != 1 {
		t.Fatalf("w2 connected %v, live %d", connected(w2), p.size())
	}
}

func TestPoolNeverStopsBusyWorkers(t *testing.T) {
	p := newPool(1)
	started := make(chan struct{}, 4)
	d1, d2 := scripted(acptest.Script{OnPrompt: slowTurn(started)}), scripted(acptest.Script{})
	w1 := newWorkerIn(t, p, d1, nil)
	w2 := newWorkerIn(t, p, d2, nil)
	w1.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	run(w2, "二")
	time.Sleep(30 * time.Millisecond)
	if !connected(w1) || p.size() != 2 {
		t.Fatalf("busy worker stopped: connected %v, live %d", connected(w1), p.size())
	}
	w1.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w1.WhenIdle()
}

func TestCloseEndsSessionOnce(t *testing.T) {
	d := scripted(acptest.Script{Caps: closeCaps})
	var closes record[bool]
	w := newWorker(t, d, func(c *Config) { c.OnClose = func() { closes.add(true) } })
	run(w, "一")
	_ = w.Close()
	_ = w.Close()
	if n := len(closes.list()); n != 1 {
		t.Fatalf("OnClose ran %d times", n)
	}
	if !slices.Contains(d.agent(0).Calls(), "session/close") {
		t.Fatalf("calls = %v, want session/close", d.agent(0).Calls())
	}
	w.Followup(agentloop.UserMessage{Text: "二"})
	w.WhenIdle()
	if turnStarts(w) != 1 || w.pool.size() != 0 || d.count() != 1 {
		t.Fatalf("closed worker ran again: turns %d, live %d, dials %d", turnStarts(w), w.pool.size(), d.count())
	}
}

func TestCloseAllHaltsWithoutReconnecting(t *testing.T) {
	started := make(chan struct{}, 4)
	d := scripted(acptest.Script{Caps: closeCaps, OnPrompt: slowTurn(started)})
	w := newWorker(t, d, nil)
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	w.pool.closeAll()
	w.WhenIdle()
	if end := lastEnd(w); end.Kind != "aborted" || end.Reason != "shutdown" {
		t.Fatalf("turn end = %+v", end)
	}
	w.Followup(agentloop.UserMessage{Text: "再来"})
	w.WhenIdle()
	if d.count() != 1 || turnStarts(w) != 1 {
		t.Fatalf("worker ran after CloseAll: dials %d, turns %d", d.count(), turnStarts(w))
	}
	waitDone(t, d.agent(0))
	if slices.Contains(d.agent(0).Calls(), "session/close") {
		t.Fatal("CloseAll closed the session")
	}
	fresh := newWorkerIn(t, w.pool, scripted(acptest.Script{}), nil)
	if end := run(fresh, "新的"); end.Kind != "completed" {
		t.Fatalf("a worker opened after CloseAll = %+v", end)
	}
}

// shellCall 发一条已经完成的执行类调用。
func shellCall(t *acptest.Turn, id, cmd string) {
	t.Tool(map[string]any{
		"toolCallId": id,
		"title":      cmd,
		"kind":       "execute",
		"status":     "completed",
		"rawInput":   map[string]any{"command": cmd},
	})
}

func TestWorkerStopsPrintProbeSpin(t *testing.T) {
	d := scripted(acptest.Script{OnPrompt: func(turn *acptest.Turn) acp.StopReason {
		for i := 1; i <= probeStreakLimit+2; i++ {
			shellCall(turn, "p"+strconv.Itoa(i), `node -e "console.log('real`+strconv.Itoa(i)+`')"`)
			if turn.Ctx.Err() != nil {
				return acp.StopCancelled
			}
		}
		turn.Say("还在")
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, nil)
	if end := run(w, "做完就报告"); end.Kind != "error" || end.Reason != superagent.ReasonAgentSpin {
		t.Fatalf("turn end = %+v", end)
	}
}

func TestWorkerAllowsRealCommandBetweenProbes(t *testing.T) {
	d := scripted(acptest.Script{OnPrompt: func(turn *acptest.Turn) acp.StopReason {
		for i := 1; i < probeStreakLimit; i++ {
			shellCall(turn, "p"+strconv.Itoa(i), `node -e "console.log('real`+strconv.Itoa(i)+`')"`)
		}
		shellCall(turn, "work", "node verify_viewport.js plan.html out.json")
		turn.Say("验证跑完了")
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, nil)
	if end := run(w, "做完就报告"); end.Kind != "completed" {
		t.Fatalf("turn end = %+v", end)
	}
}

func TestWorkerSkipsACPWhenMCPDirect(t *testing.T) {
	d := scripted(acptest.Script{})
	w := newWorker(t, d, func(c *Config) {
		c.MCPURL = "http://127.0.0.1:4321/mcp"
		c.MCPToken = "tok-secret"
		c.MCPDirect = true
	})
	run(w, "hi")
	if servers := d.agent(0).Sessions()[0].McpServers; len(servers) != 0 {
		t.Fatalf("direct config was also registered over ACP: %+v", servers)
	}
}

func TestOverflowForgetsSessionPointer(t *testing.T) {
	var pointers record[string]
	n := 0
	d := &dialer{script: func(i int) acptest.Script {
		n = i
		if i == 1 {
			return acptest.Script{PromptError: &acp.RPCError{Code: acp.CodeInternalError, Message: "input tokens overflow"}}
		}
		return acptest.Script{OnPrompt: func(turn *acptest.Turn) acp.StopReason {
			turn.Say("新会话接着做")
			return acp.StopEndTurn
		}}
	}}
	w := newWorker(t, d, func(c *Config) {
		c.Spec.Pointer = "sess-old"
		c.Spec.OnPointer = pointers.add
	})
	if end := run(w, "继续"); end.Kind != "error" || !strings.Contains(end.Reason, "input tokens") {
		t.Fatalf("turn end = %+v", end)
	}
	if got := pointers.list(); len(got) == 0 || got[len(got)-1] != "" {
		t.Fatalf("pointers = %v, want the last one empty", got)
	}
	if end := run(w, "再继续"); end.Kind != "completed" {
		t.Fatalf("second turn = %+v", end)
	}
	_ = n
	var calls []string
	for i := 0; i < d.count(); i++ {
		calls = append(calls, d.agent(i).Calls()...)
	}
	if !slices.Contains(calls, "session/new") {
		t.Fatalf("calls %v lack session/new", calls)
	}
}

func TestLateChunkAfterPromptLandsInJournal(t *testing.T) {
	d := scripted(acptest.Script{
		OnPrompt: func(turn *acptest.Turn) acp.StopReason {
			turn.Say("先说一句")
			return acp.StopEndTurn
		},
		AfterPrompt: func(turn *acptest.Turn) {
			time.Sleep(10 * time.Millisecond)
			turn.Say("补上的一句")
		},
	})
	w := newWorker(t, d, nil)
	if end := run(w, "说"); end.Kind != "completed" {
		t.Fatalf("turn end = %+v", end)
	}
	var text string
	for _, line := range superagent.TranscriptLines(w.Session().Events()) {
		if line.Role == "assistant" {
			text += line.Text
		}
	}
	if !strings.Contains(text, "补上的一句") {
		t.Fatalf("journal missed the late chunk: %q", text)
	}
}

func TestWorkerSwitchesModelAfterLoad(t *testing.T) {
	models := []acp.ModelInfo{{ModelID: "m1", Name: "One"}, {ModelID: "m2", Name: "Two"}}
	d := scripted(acptest.Script{Caps: closeCaps, Models: models})
	w := newWorker(t, d, func(c *Config) {
		c.IdleTimeout = 30 * time.Millisecond
		c.Model = "m2"
		c.HasModels = true
	})
	if end := run(w, "一"); end.Kind != "completed" {
		t.Fatalf("first turn = %+v", end)
	}
	eventually(t, "the idle process to stop", func() bool { return !connected(w) && w.pool.size() == 0 })
	waitDone(t, d.agent(0))
	if end := run(w, "二"); end.Kind != "completed" {
		t.Fatalf("second turn = %+v", end)
	}
	calls := d.agent(1).Calls()
	if !slices.Contains(calls, "session/load") || !slices.Contains(calls, "session/set_model") {
		t.Fatalf("resume calls = %v, want load and set_model", calls)
	}
}

func TestWorkerSendsEffortAfterNew(t *testing.T) {
	opts := []acp.SessionConfigOption{{
		ID: "effort", Category: "thought_level", CurrentValue: "low",
		Options: []byte(`[{"value":"low","name":"Low"},{"value":"high","name":"High"}]`),
	}}
	d := scripted(acptest.Script{ConfigOptions: opts})
	w := newWorker(t, d, func(c *Config) {
		c.Effort = "high"
		c.Options = opts
	})
	if end := run(w, "想"); end.Kind != "completed" {
		t.Fatalf("turn = %+v", end)
	}
	if !slices.Contains(d.agent(0).Calls(), "session/set_config_option") {
		t.Fatalf("calls = %v, want set_config_option", d.agent(0).Calls())
	}
}

func TestWorkerSendsImageOnlyWhenCapable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(path, []byte("png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(image bool) []acp.ContentBlock {
		var got []acp.ContentBlock
		caps := map[string]any{"loadSession": true}
		if image {
			caps["promptCapabilities"] = map[string]any{"image": true}
		}
		d := scripted(acptest.Script{Caps: caps, OnPrompt: func(turn *acptest.Turn) acp.StopReason {
			got = append([]acp.ContentBlock(nil), turn.Prompt...)
			return acp.StopEndTurn
		}})
		w := newWorker(t, d, nil)
		w.Followup(agentloop.UserMessage{Text: "看这张图", Parts: []agentloop.Part{{Type: "image", URL: path, MIME: "image/png"}}})
		w.WhenIdle()
		return got
	}
	with := check(true)
	if len(with) < 2 || with[1].Type != "image" || with[1].Data == "" {
		t.Fatalf("capable prompt = %+v", with)
	}
	without := check(false)
	for _, block := range without {
		if block.Type == "image" {
			t.Fatalf("image sent without capability: %+v", without)
		}
	}
}

// size 返回活着的进程数。只给测试看空闲回收和进程上限，生产代码不需要它。
func (p *pool) size() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.live)
}
