package acpworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/acp/acptest"
	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

func TestOpenCodeSteerStaysQueued(t *testing.T) {
	started := make(chan struct{}, 1)
	d := scripted(acptest.Script{OnPrompt: slowTurn(started)})
	w := newWorker(t, d, func(cfg *Config) {
		cfg.Spec.Agent = "opencode"
		cfg.AgentVersion = "1.0.0"
	})
	if w.Caps().Steer {
		t.Fatal("opencode advertised steer")
	}
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	if w.Steer(agentloop.UserMessage{Text: "补一句"}) {
		t.Fatal("opencode steer returned true")
	}
	w.Followup(agentloop.UserMessage{Text: "补一句"})
	w.Cancel(agentloop.CancelCause{Kind: "user"}, true)
	w.WhenIdle()
	if n := turnStarts(w); n != 2 {
		t.Fatalf("turns = %d, want the queued sentence after the first turn", n)
	}
}

func TestOpenCodeSteerInjectsWhenSupported(t *testing.T) {
	started := make(chan struct{}, 1)
	got := make(chan string, 1)
	d := scripted(acptest.Script{
		Meta: map[string]any{"steering": map[string]any{"supported": true}},
		OnPrompt: func(tn *acptest.Turn) acp.StopReason {
			tn.Say("还在做")
			started <- struct{}{}
			if tn.WaitCancel(time.Minute) {
				return acp.StopCancelled
			}
			return acp.StopEndTurn
		},
		OnCall: func(method string, params json.RawMessage) (any, error) {
			if method != "_session/steering" {
				return nil, nil
			}
			var in struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			_ = json.Unmarshal(params, &in)
			if len(in.Prompt) > 0 {
				got <- in.Prompt[0].Text
			}
			return map[string]any{"outcome": "injected"}, nil
		},
	})
	w := newWorker(t, d, func(cfg *Config) {
		cfg.Spec.Agent = "opencode"
		cfg.AgentVersion = "2.2.7"
	})
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	eventually(t, "opencode steer ready", func() bool { return w.Caps().Steer })
	if !w.Steer(agentloop.UserMessage{Text: "补一句"}) {
		t.Fatal("opencode steer returned false")
	}
	select {
	case text := <-got:
		if text == "" {
			t.Fatal("empty steering")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("opencode did not get steering")
	}
	if slices.Contains(d.agent(0).Calls(), "session/cancel") {
		t.Fatalf("steer cancelled the turn: %v", d.agent(0).Calls())
	}
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w.WhenIdle()
}

func TestOpenCodeSteerWithoutMetaStaysQueued(t *testing.T) {
	started := make(chan struct{}, 1)
	d := scripted(acptest.Script{OnPrompt: func(tn *acptest.Turn) acp.StopReason {
		tn.Say("还在做")
		started <- struct{}{}
		if tn.WaitCancel(time.Minute) {
			return acp.StopCancelled
		}
		return acp.StopEndTurn
	}})
	w := newWorker(t, d, func(cfg *Config) {
		cfg.Spec.Agent = "opencode"
		cfg.AgentVersion = "2.2.7"
	})
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	if w.Caps().Steer || w.Steer(agentloop.UserMessage{Text: "补一句"}) {
		t.Fatal("opencode steered without handshake support")
	}
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w.WhenIdle()
}

func TestOpenCodePromptRequiredFallsBack(t *testing.T) {
	started := make(chan struct{}, 1)
	d := scripted(acptest.Script{
		Meta: map[string]any{"steering": map[string]any{"supported": true}},
		OnPrompt: func(tn *acptest.Turn) acp.StopReason {
			tn.Say("还在做")
			started <- struct{}{}
			if tn.WaitCancel(time.Minute) {
				return acp.StopCancelled
			}
			return acp.StopEndTurn
		},
		OnCall: func(method string, params json.RawMessage) (any, error) {
			if method != "_session/steering" {
				return nil, nil
			}
			return map[string]any{"outcome": "promptRequired"}, nil
		},
	})
	w := newWorker(t, d, func(cfg *Config) {
		cfg.Spec.Agent = "opencode"
		cfg.AgentVersion = "2.3.0"
	})
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	eventually(t, "opencode steer ready", func() bool { return w.Caps().Steer })
	if w.Steer(agentloop.UserMessage{Text: "补一句"}) {
		t.Fatal("promptRequired counted as injected")
	}
	w.Followup(agentloop.UserMessage{Text: "补一句"})
	w.Cancel(agentloop.CancelCause{Kind: "user"}, true)
	w.WhenIdle()
	if n := turnStarts(w); n != 2 {
		t.Fatalf("turns = %d, want the sentence after the turn ended", n)
	}
}

func TestGrokSteerInjectsWithoutCancel(t *testing.T) {
	started := make(chan struct{}, 1)
	got := make(chan string, 1)
	d := scripted(acptest.Script{
		OnPrompt: slowTurn(started),
		OnCall: func(method string, params json.RawMessage) (any, error) {
			if method != "_x.ai/interject" {
				return nil, nil
			}
			var in struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(params, &in)
			got <- in.Text
			return map[string]any{"status": "queued"}, nil
		},
	})
	w := newWorker(t, d, func(cfg *Config) {
		cfg.Spec.Agent = "grok"
		cfg.AgentVersion = "1.0.14"
	})
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	eventually(t, "grok steer ready", func() bool { return w.Caps().Steer })
	if !w.Steer(agentloop.UserMessage{Text: "改成先写结论"}) {
		t.Fatal("grok steer returned false")
	}
	select {
	case text := <-got:
		if text == "" {
			t.Fatal("empty interject")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("grok did not get interject")
	}
	if slices.Contains(d.agent(0).Calls(), "session/cancel") {
		t.Fatalf("steer cancelled the turn: %v", d.agent(0).Calls())
	}
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w.WhenIdle()
}

func TestSteerVersionFloor(t *testing.T) {
	w := newWorker(t, scripted(acptest.Script{}), func(cfg *Config) {
		cfg.Spec.Agent = "grok"
		cfg.AgentVersion = "1.0.13"
	})
	if w.Caps().Steer {
		t.Fatal("old grok advertised steer")
	}
	w = newWorker(t, scripted(acptest.Script{}), func(cfg *Config) {
		cfg.Spec.Agent = "kiro"
		cfg.AgentVersion = ""
	})
	if w.Caps().Steer {
		t.Fatal("unknown kiro version advertised steer")
	}
}

func TestCursorUnmanagedHooksDisableSteer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	own := []byte(`{"hooks":{"postToolUse":[{"command":"echo mine"}]}}`)
	if err := os.WriteFile(filepath.Join(dir, ".cursor", "hooks.json"), own, 0o600); err != nil {
		t.Fatal(err)
	}
	w := newWorker(t, scripted(acptest.Script{}), func(cfg *Config) {
		cfg.Spec.Agent = "cursor"
		cfg.Spec.Dir = dir
		cfg.AgentVersion = "2026.10.14"
	})
	if w.Caps().Steer {
		t.Fatal("unmanaged cursor hooks still advertised steer")
	}
	got, _ := os.ReadFile(filepath.Join(dir, ".cursor", "hooks.json"))
	if string(got) != string(own) {
		t.Fatalf("unmanaged hooks changed to %s", got)
	}
}

func TestCursorManagedHooksEnableSteer(t *testing.T) {
	started := make(chan struct{}, 1)
	d := scripted(acptest.Script{OnPrompt: slowTurn(started)})
	dir := t.TempDir()
	w := newWorker(t, d, func(cfg *Config) {
		cfg.Spec.Agent = "cursor"
		cfg.Spec.Dir = dir
		cfg.AgentVersion = "2026.11.01"
	})
	w.Followup(agentloop.UserMessage{Text: "慢慢做"})
	<-started
	eventually(t, "cursor hooks", func() bool { return w.Caps().Steer })
	if !w.Steer(agentloop.UserMessage{Text: "补一句"}) {
		t.Fatal("cursor steer returned false")
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".cursor", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), steerHookMark) || !strings.Contains(string(raw), "--yoyo-steer-hook") {
		t.Fatalf("hooks = %s", raw)
	}
	if strings.Contains(string(raw), "YOYO_STEER_TOKEN") {
		t.Fatal("token leaked into hooks file")
	}
	w.Cancel(agentloop.CancelCause{Kind: "user"}, false)
	w.WhenIdle()
}
