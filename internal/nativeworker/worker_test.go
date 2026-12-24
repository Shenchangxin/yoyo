package nativeworker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/acpworker"
	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/superagent"
)

func TestMain(m *testing.M) {
	if kind := os.Getenv("YOYO_NATIVE_FAKE"); kind != "" {
		runFake(kind)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeLaunch(t *testing.T, kind string, extraEnv ...string) acp.Launch {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := append([]string{}, os.Environ()...)
	env = append(env, "YOYO_NATIVE_FAKE="+kind)
	env = append(env, extraEnv...)
	return acp.Launch{Command: exe, Env: env, Dir: t.TempDir()}
}

func testSpec(dir, agent string) superagent.WorkerSpec {
	return superagent.WorkerSpec{TicketID: "T1", Agent: agent, Dir: dir, System: "be brief"}
}

func cliVersion(kind string) string {
	switch kind {
	case "claude":
		return "2.1.200"
	case "codex":
		return "0.120.0"
	default:
		return "0.17.0"
	}
}

func openFake(t *testing.T, kind string, extraEnv ...string) *Worker {
	t.Helper()
	dir := t.TempDir()
	w := Open(Config{
		Spec:       testSpec(dir, kind),
		Kind:       kind,
		Launch:     fakeLaunch(t, kind, extraEnv...),
		CLIVersion: cliVersion(kind),
		Approve:    func(context.Context, acpworker.Approval) (bool, error) { return true, nil },
		Ask: func(_ context.Context, q string) (string, error) {
			if !strings.Contains(q, `"hold":true`) {
				t.Errorf("ask form missing hold: %s", q)
			}
			return "第二项", nil
		},
	})
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestNativeFollowupCancelRestore(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "zcode"} {
		t.Run(kind, func(t *testing.T) {
			w := openFake(t, kind)
			w.Followup(agentloop.UserMessage{Text: "hello"})
			w.WhenIdle()
			if !hasAssistant(w, kind+":") {
				t.Fatalf("%s transcript missing reply: %+v end=%+v", kind, texts(w), lastEnd(w))
			}
			w.Restore(w.Session().Events(), 1)
			if len(w.Session().Events()) == 0 || w.Session().Events()[0].Type != agentloop.EventTurnStart {
				t.Fatalf("restore lost events")
			}
		})
	}
}

func TestApprovalHoldsUntilAnswered(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "zcode"} {
		t.Run(kind, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			dir := t.TempDir()
			w := Open(Config{
				Spec:       testSpec(dir, kind),
				Kind:       kind,
				Launch:     fakeLaunch(t, kind, "YOYO_NATIVE_ASK=1"),
				CLIVersion: cliVersion(kind),
				Approve: func(context.Context, acpworker.Approval) (bool, error) {
					close(started)
					<-release
					return true, nil
				},
			})
			t.Cleanup(func() { _ = w.Close() })
			w.Followup(agentloop.UserMessage{Text: "run"})
			select {
			case <-started:
			case <-time.After(8 * time.Second):
				t.Fatal("approval was not asked")
			}
			if w.Status() != "running" {
				t.Fatal("worker finished before approval returned")
			}
			close(release)
			w.WhenIdle()
			if !hasAssistant(w, kind+":") {
				t.Fatalf("after approval: %+v end=%+v", texts(w), lastEnd(w))
			}
		})
	}
}

func TestAskDoesNotPickFirst(t *testing.T) {
	for _, kind := range []string{"claude", "codex"} {
		t.Run(kind, func(t *testing.T) {
			w := openFake(t, kind, "YOYO_NATIVE_QUESTION=1")
			w.Followup(agentloop.UserMessage{Text: "ask"})
			w.WhenIdle()
			joined := strings.Join(texts(w), "\n")
			if strings.Contains(joined, "picked:第一项") {
				t.Fatalf("%s auto-picked first: %s", kind, joined)
			}
			if !strings.Contains(joined, "第二项") {
				t.Fatalf("%s question answer missing: %s end=%+v", kind, joined, lastEnd(w))
			}
		})
	}
}

func TestResumeRejectedOpensNew(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "zcode"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			spec := testSpec(dir, kind)
			spec.Pointer = "dead"
			w := Open(Config{
				Spec:       spec,
				Kind:       kind,
				Launch:     fakeLaunch(t, kind),
				CLIVersion: cliVersion(kind),
				Approve:    func(context.Context, acpworker.Approval) (bool, error) { return true, nil },
			})
			t.Cleanup(func() { _ = w.Close() })
			w.Followup(agentloop.UserMessage{Text: "again"})
			w.WhenIdle()
			if !hasAssistant(w, kind+":") {
				t.Fatalf("%s did not recover from rejected resume: %+v end=%+v", kind, texts(w), lastEnd(w))
			}
		})
	}
}

func TestCancelStopsTurn(t *testing.T) {
	w := openFake(t, "codex", "YOYO_NATIVE_HOLD=1")
	w.Followup(agentloop.UserMessage{Text: "hold"})
	deadline := time.Now().Add(5 * time.Second)
	for w.Status() != "running" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	done := make(chan struct{})
	go func() { w.WhenIdle(); close(done) }()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("cancel did not stop the turn")
	}
}

func TestLaunchArgsHideSecretsAndBypass(t *testing.T) {
	args := LaunchArgs("claude", "sonnet", "high", "sess", `C:\tmp\mcp.json`)
	joined := strings.Join(args, " ")
	for _, bad := range []string{"bypassPermissions", "AskUserQuestion", "secret-token"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("claude args contain %s: %s", bad, joined)
		}
	}
	dir := t.TempDir()
	path, err := writeClaudeMCP(dir, "http://127.0.0.1:9/mcp", "secret-token", "yoyo.exe")
	if err != nil || path == "" {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "secret-token") {
		t.Fatal("token missing from mcp file")
	}
	if strings.Contains(strings.Join(args, " "), "secret-token") {
		t.Fatal("token leaked into argv")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Separator != '\\' && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("mcp file perm %o", info.Mode().Perm())
	}
}

func TestTurnResultSurvivesImmediateExit(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "zcode"} {
		t.Run(kind, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				w := openFake(t, kind, "YOYO_NATIVE_EXIT=1")
				w.Followup(agentloop.UserMessage{Text: "hello"})
				w.WhenIdle()
				if lastEnd(w).Kind != "completed" {
					t.Fatalf("%s run %d ended %+v texts=%+v", kind, i, lastEnd(w), texts(w))
				}
				if !hasAssistant(w, kind+":") {
					t.Fatalf("%s run %d lost the reply: %+v", kind, i, texts(w))
				}
				_ = w.Close()
			}
		})
	}
}

func TestNativeLoginExpiryAndQuota(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "zcode"} {
		t.Run(kind+" login", func(t *testing.T) {
			var auth string
			dir := t.TempDir()
			w := Open(Config{
				Spec: testSpec(dir, kind), Kind: kind,
				Launch: fakeLaunch(t, kind, "YOYO_NATIVE_LOGIN=1"), CLIVersion: cliVersion(kind),
				OnAuth: func(detail string) { auth = detail },
			})
			t.Cleanup(func() { _ = w.Close() })
			w.Followup(agentloop.UserMessage{Text: "hi"})
			w.WhenIdle()
			if lastEnd(w).Reason != superagent.ReasonAuthRequired {
				t.Fatalf("login end %+v auth=%q", lastEnd(w), auth)
			}
			if auth == "" {
				t.Fatal("OnAuth was not called")
			}
		})
		t.Run(kind+" quota", func(t *testing.T) {
			var auth string
			dir := t.TempDir()
			w := Open(Config{
				Spec: testSpec(dir, kind), Kind: kind,
				Launch: fakeLaunch(t, kind, "YOYO_NATIVE_QUOTA=1"), CLIVersion: cliVersion(kind),
				OnAuth: func(detail string) { auth = detail },
			})
			t.Cleanup(func() { _ = w.Close() })
			w.Followup(agentloop.UserMessage{Text: "hi"})
			w.WhenIdle()
			end := lastEnd(w)
			if end.Kind != "error" || superagent.Classify(end.Reason) != superagent.ClassFail || !superagent.QuotaLimit(end.Reason) {
				t.Fatalf("quota end %+v", end)
			}
			if auth != "" {
				t.Fatalf("quota called OnAuth: %q", auth)
			}
		})
	}
}

func withQuiet(t *testing.T, model, tool, tick time.Duration) {
	t.Helper()
	oldModel, oldTool, oldTick := quietModel, quietTool, quietTick
	quietModel, quietTool, quietTick = model, tool, tick
	t.Cleanup(func() { quietModel, quietTool, quietTick = oldModel, oldTool, oldTick })
}

func TestNativeStallDropsASilentSession(t *testing.T) {
	withQuiet(t, 200*time.Millisecond, time.Minute, 20*time.Millisecond)
	for _, kind := range []string{"claude", "codex", "zcode"} {
		t.Run(kind, func(t *testing.T) {
			var pointers []string
			dir := t.TempDir()
			spec := testSpec(dir, kind)
			spec.OnPointer = func(id string) { pointers = append(pointers, id) }
			w := Open(Config{
				Spec: spec, Kind: kind,
				Launch: fakeLaunch(t, kind, "YOYO_NATIVE_HOLD=1"), CLIVersion: cliVersion(kind),
			})
			t.Cleanup(func() { _ = w.Close() })
			w.Followup(agentloop.UserMessage{Text: "卡住"})
			w.WhenIdle()
			if lastEnd(w).Kind != "error" || lastEnd(w).Reason != errStalled.Error() {
				t.Fatalf("%s stall end %+v", kind, lastEnd(w))
			}
			if len(pointers) == 0 || pointers[len(pointers)-1] != "" {
				t.Fatalf("%s pointers = %v, want silent session dropped", kind, pointers)
			}
		})
	}
}

func TestNativeStallKeepsASessionThatAnswered(t *testing.T) {
	withQuiet(t, 200*time.Millisecond, time.Minute, 20*time.Millisecond)
	w := openFake(t, "claude", "YOYO_NATIVE_SPEAK_HOLD=1")
	w.Followup(agentloop.UserMessage{Text: "卡住"})
	w.WhenIdle()
	if lastEnd(w).Reason != errStalled.Error() {
		t.Fatalf("stall end %+v", lastEnd(w))
	}
	if w.pointer == "" {
		t.Fatal("answered session was dropped")
	}
}

func TestNativeStallPausesWhileHolding(t *testing.T) {
	withQuiet(t, 150*time.Millisecond, time.Minute, 20*time.Millisecond)
	started := make(chan struct{})
	release := make(chan struct{})
	dir := t.TempDir()
	w := Open(Config{
		Spec: testSpec(dir, "claude"), Kind: "claude",
		Launch: fakeLaunch(t, "claude", "YOYO_NATIVE_ASK=1"), CLIVersion: cliVersion("claude"),
		Approve: func(context.Context, acpworker.Approval) (bool, error) {
			close(started)
			<-release
			return true, nil
		},
	})
	t.Cleanup(func() { _ = w.Close() })
	w.Followup(agentloop.UserMessage{Text: "run"})
	select {
	case <-started:
	case <-time.After(8 * time.Second):
		t.Fatal("approval was not asked")
	}
	time.Sleep(400 * time.Millisecond)
	if lastEnd(w).Reason == errStalled.Error() {
		t.Fatal("stall fired while waiting for approval")
	}
	close(release)
	w.WhenIdle()
	if lastEnd(w).Kind != "completed" {
		t.Fatalf("after approval: %+v", lastEnd(w))
	}
}

func TestProtocolMuteFails(t *testing.T) {
	dir := t.TempDir()
	w := Open(Config{
		Spec:       testSpec(dir, "codex"),
		Kind:       "codex",
		Launch:     fakeLaunch(t, "mute"),
		CLIVersion: "0.120.0",
	})
	t.Cleanup(func() { _ = w.Close() })
	w.Followup(agentloop.UserMessage{Text: "hi"})
	w.WhenIdle()
	end := lastEnd(w)
	if end.Kind != "error" || !strings.Contains(end.Reason, "does not speak this protocol") {
		t.Fatalf("mute end %+v texts=%+v", end, texts(w))
	}
}

func TestVersionGates(t *testing.T) {
	if Eligible("claude", "2.1.109") || !Eligible("claude", "2.1.110") {
		t.Fatal("claude floor")
	}
	if Eligible("codex", "0.99.0") || !Eligible("codex", "0.100.0") {
		t.Fatal("codex floor")
	}
	if Eligible("claude", "") || CanSteer("zcode", "9.0.0") || CanSteer("claude", "2.0.0") {
		t.Fatal("unknown or zcode steer")
	}
	if !CanSteer("claude", "2.1.110") || !CanSteer("codex", "0.100.0") {
		t.Fatal("steer floor")
	}
}

func TestNativeSteerKeepsTurn(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		w := openFake(t, "claude", "YOYO_NATIVE_STEER=1")
		w.Followup(agentloop.UserMessage{Text: "hello"})
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if w.Steer(agentloop.UserMessage{Text: "also mention tea"}) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		w.WhenIdle()
		joined := strings.Join(texts(w), "\n")
		if !strings.Contains(joined, "also mention tea") && !strings.Contains(joined, "这是人补充的一句") {
			t.Fatalf("claude did not read steer: %s end=%+v", joined, lastEnd(w))
		}
		if lastEnd(w).Kind == "aborted" {
			t.Fatalf("steer cancelled the turn: %+v", lastEnd(w))
		}
	})
	t.Run("codex", func(t *testing.T) {
		w := openFake(t, "codex", "YOYO_NATIVE_HOLD=1")
		w.Followup(agentloop.UserMessage{Text: "hello"})
		deadline := time.Now().Add(5 * time.Second)
		steered := false
		for time.Now().Before(deadline) {
			if w.Steer(agentloop.UserMessage{Text: "also mention tea"}) {
				steered = true
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !steered {
			t.Fatal("codex steer returned false while the turn was live")
		}
		if w.Status() != "running" {
			t.Fatal("steer cancelled the turn")
		}
		time.Sleep(200 * time.Millisecond)
		if w.Status() != "running" {
			t.Fatal("steer cancelled the turn")
		}
		w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
		w.WhenIdle()
		joined := strings.Join(texts(w), "\n")
		if !strings.Contains(joined, "steer:") && !strings.Contains(joined, "also mention tea") {
			t.Fatalf("codex did not read steer: %s end=%+v", joined, lastEnd(w))
		}
	})
}

func TestNativeSteerBelowFloor(t *testing.T) {
	dir := t.TempDir()
	w := Open(Config{
		Spec: testSpec(dir, "claude"), Kind: "claude",
		Launch: fakeLaunch(t, "claude"), CLIVersion: "2.1.50",
	})
	t.Cleanup(func() { _ = w.Close() })
	if w.Caps().Steer {
		t.Fatal("old claude advertised steer")
	}
	if w.Steer(agentloop.UserMessage{Text: "later"}) {
		t.Fatal("old claude steer returned true")
	}
}

func TestNativeSkillDoesNotSteer(t *testing.T) {
	w := openFake(t, "codex", "YOYO_NATIVE_HOLD=1")
	w.Followup(agentloop.UserMessage{Text: "hello"})
	deadline := time.Now().Add(5 * time.Second)
	for w.Status() != "running" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if w.Steer(agentloop.UserMessage{Text: "skill chip", Source: "skill"}) {
		t.Fatal("skill chip steered")
	}
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w.WhenIdle()
}

func TestZcodeHasNoSteer(t *testing.T) {
	w := openFake(t, "zcode")
	if w.Caps().Steer {
		t.Fatal("zcode advertised steer")
	}
	if w.Steer(agentloop.UserMessage{Text: "later"}) {
		t.Fatal("zcode steer returned true")
	}
}

func hasAssistant(w *Worker, sub string) bool {
	for _, e := range w.Session().Events() {
		if e.Type != agentloop.EventAssistant {
			continue
		}
		if a, ok := e.Data.(agentloop.Assistant); ok && strings.Contains(a.Text, sub) {
			return true
		}
	}
	return false
}

func texts(w *Worker) []string {
	var out []string
	for _, e := range w.Session().Events() {
		if e.Type == agentloop.EventAssistant {
			if a, ok := e.Data.(agentloop.Assistant); ok && a.Text != "" {
				out = append(out, a.Text)
			}
		}
	}
	return out
}

func lastEnd(w *Worker) agentloop.TurnEnd {
	var end agentloop.TurnEnd
	for _, e := range w.Session().Events() {
		if e.Type == agentloop.EventTurnEnd {
			if v, ok := e.Data.(agentloop.TurnEnd); ok {
				end = v
			}
		}
	}
	return end
}
