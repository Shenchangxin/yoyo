package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/app"
	"github.com/Shenchangxin/yoyo/internal/reach"
	"github.com/Shenchangxin/yoyo/internal/runtime"
	"github.com/Shenchangxin/yoyo/internal/trace"
)

func seedEvents(t *testing.T, a *app.App, sid string, evs ...trace.Event) {
	t.Helper()
	for _, ev := range evs {
		ev.SessionID = sid
		if err := a.Traces.AppendDurable(ev); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDeleteMessageDropsTheWholeTurnAndCleansCheckpointTails 锁住：删一条用户消息，同一回合的回复和工具往返一起走；
// 之后压缩检查点里内嵌的和 spill 里的尾部都不再带着这句话；别的回合不受影响。
func TestDeleteMessageDropsTheWholeTurnAndCleansCheckpointTails(t *testing.T) {
	a, err := app.Open(t.TempDir(), evalsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ws := t.TempDir()
	sess, err := a.NewSession(ws)
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.ID
	sp := runtime.BindSpill(a.Home.Root, ws, sid)
	sp.Put("ckpt-tail", `[{"role":"user","content":"my secret plan"},{"role":"user","content":"keep me"}]`)
	seedEvents(t, a, sid,
		trace.Event{Type: trace.TypeUser, Source: "user", TurnID: "t1", Payload: map[string]any{"text": "my secret plan", "id": sid + ":user:t1"}},
		trace.Event{Type: trace.TypeToolCall, TurnID: "t1", Payload: map[string]any{"id": "c1", "name": "read_file"}},
		trace.Event{Type: trace.TypeToolResult, TurnID: "t1", Payload: map[string]any{"id": "c1", "content": "x"}},
		trace.Event{Type: trace.TypeAssistant, TurnID: "t1", Payload: map[string]any{"text": "done", "id": "a1"}},
		trace.Event{Type: trace.TypeUser, Source: "user", TurnID: "t2", Payload: map[string]any{"text": "keep me", "id": sid + ":user:t2"}},
		trace.Event{Type: trace.TypeCompact, Source: "runtime", Payload: map[string]any{
			"kind": "checkpoint", "summary": "s", "tail_id": "ckpt-tail",
			"tail": []any{map[string]any{"role": "user", "content": "my secret plan"}, map[string]any{"role": "user", "content": "keep me"}},
		}},
	)
	res, err := a.DeleteMessage(sid, sid+":user:t1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 4 || !res.SummaryMayRetain || res.CheckpointTails != 2 {
		t.Fatalf("%+v", res)
	}
	evs, _ := a.Traces.Read(sid)
	raw := ""
	for _, ev := range evs {
		if ev.TurnID == "t1" {
			t.Fatalf("turn t1 should be gone: %+v", ev)
		}
		raw += strings.TrimSpace(strings.Join([]string{string(ev.Type)}, "")) + " "
		if ev.Type == trace.TypeCompact {
			rows, _ := ev.Payload["tail"].([]any)
			if len(rows) != 1 {
				t.Fatalf("inline tail should keep one row: %v", rows)
			}
		}
	}
	if !strings.Contains(raw, "user") || !strings.Contains(raw, "compaction") {
		t.Fatalf("other events must survive: %s", raw)
	}
	got, err := sp.Get("ckpt-tail")
	if err != nil || strings.Contains(got, "secret") || !strings.Contains(got, "keep me") {
		t.Fatalf("spill tail: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(a.Home.Sessions(), sid+".jsonl")); err != nil {
		t.Fatal(err)
	}
}

// TestDeleteMessageRetiresAReachNoteAndKeepsTheLinkSeen 锁住：删掉资讯便条后，反馈不再绑到它，链接仍算说过；简报档案不动。
func TestDeleteMessageRetiresAReachNoteAndKeepsTheLinkSeen(t *testing.T) {
	a, err := app.Open(t.TempDir(), evalsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.ID
	url := "https://e.com/a"
	rid := reach.ID(url)
	note := app.DeskNote{SessionID: sid, Kind: "speak", Slot: rid, Day: "2026-11-30", Text: "一条资讯", Class: "reach"}
	if !a.DeskPush(note) {
		t.Fatal("push")
	}
	var noteID string
	evs, _ := a.Traces.Read(sid)
	for _, ev := range evs {
		if id, _ := ev.Payload["id"].(string); id != "" {
			noteID = id
		}
	}
	if noteID == "" {
		t.Fatal("no note id")
	}
	a.UpdateReachLogForTest(func(l *reach.Log) {
		l.Keep(reach.Item{Title: "LangGraph 0.3", URL: url, Source: "HN", Topic: "AI", Tier: string(reach.TierStrong)}, time.Now())
	})
	res, err := a.DeleteMessage(sid, noteID)
	if err != nil || res.Removed != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	log := a.ReachLogForTest()
	if len(log.Sent) != 1 || !log.Sent[0].Reacted {
		t.Fatalf("the record must stay and be retired: %#v", log.Sent)
	}
	if a.DeskFeedback("reach", "used", "") && len(a.ReachLogForTest().Interests) != 0 {
		t.Fatal("feedback after deletion must not teach an interest")
	}
}

// TestDeleteMessageRefusesWhatItShouldNot 锁住：找不到、不是用户或助手正文时报错且不改文件。
func TestDeleteMessageRefusesWhatItShouldNot(t *testing.T) {
	a, err := app.Open(t.TempDir(), evalsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.ID
	seedEvents(t, a, sid, trace.Event{Type: trace.TypeToolCall, Payload: map[string]any{"id": "c1"}})
	p := filepath.Join(a.Home.Sessions(), sid+".jsonl")
	before, _ := os.ReadFile(p)
	for _, id := range []string{"c1", "nope", ""} {
		if _, err := a.DeleteMessage(sid, id); err == nil {
			t.Fatalf("%q should be refused", id)
		}
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("file changed although nothing was deleted")
	}
}
