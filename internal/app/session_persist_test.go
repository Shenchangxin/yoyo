// 用户行先落盘、续跑不重复用户行，以及 StopTurn 的状态。

package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/runtime"
	"github.com/Shenchangxin/yoyo/internal/trace"
)

// TestUserPersistsBeforeModel 确认模型还堵着时，用户行已经在轨迹里，且只有一条。
func TestUserPersistsBeforeModel(t *testing.T) {
	a, err := Open(t.TempDir(), filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hang := &blockChat{started: make(chan struct{})}
	errc := make(chan error, 1)
	go func() {
		_, e := a.Send(context.Background(), sess.ID, "durable hello", hang, nil)
		errc <- e
	}()
	select {
	case <-hang.started:
	case <-time.After(5 * time.Second):
		t.Fatal("model was never called")
	}
	evs, err := a.Traces.Read(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var users int
	for _, ev := range evs {
		if ev.Type == trace.TypeUser {
			users++
			if ev.Payload["text"] != "durable hello" {
				t.Fatalf("text %v", ev.Payload["text"])
			}
		}
	}
	if users != 1 {
		t.Fatalf("user rows %d", users)
	}
	_ = a.Interrupt(sess.ID)
	select {
	case <-errc:
	case <-time.After(5 * time.Second):
		t.Fatal("send did not return")
	}
}

// TestOpenLeavesAnUnfinishedTurnParked 确认退出时没跑完的回合，重新打开后不进队列、也不自己开工，列表上标成中断。
func TestOpenLeavesAnUnfinishedTurnParked(t *testing.T) {
	home := t.TempDir()
	a, err := Open(home, filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Threads.MarkTurnInFlight(sess.ID, true, false)
	a.Enqueue(sess.ID, QueuedTurn{Text: "still waiting"})
	a.Close()

	b, err := Open(home, filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.Running(sess.ID) {
		t.Fatal("opened into a running turn")
	}
	queued := b.QueueList(sess.ID)
	if len(queued) != 1 || queued[0].Text != "still waiting" || queued[0].Resume {
		t.Fatalf("queue %+v", queued)
	}
	list, err := b.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	var hit SessionMeta
	for _, m := range list {
		if m.ID == sess.ID {
			hit = m
		}
	}
	if !hit.Interrupted {
		t.Fatalf("not marked interrupted: %+v", hit)
	}
}

// TestCrashResumeDoesNotDuplicateUser 确认用户行先落盘后，重新打开再以空消息继续，不会多出第二条用户事件。
func TestCrashResumeDoesNotDuplicateUser(t *testing.T) {
	home := t.TempDir()
	a, err := Open(home, filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.commitUser(sess.ID, "resume me", nil, "turn-1"); err != nil {
		t.Fatal(err)
	}
	a.Close()

	b, err := Open(home, filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	evs, err := b.Traces.Read(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if countUsers(evs) != 1 {
		t.Fatalf("persisted users %d", countUsers(evs))
	}
	if _, err := b.Send(context.Background(), sess.ID, "", runtime.HeuristicSolver{}, nil); err != nil {
		t.Fatal(err)
	}
	evs, err = b.Traces.Read(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if countUsers(evs) != 1 {
		t.Fatalf("duplicate user after continue: %d", countUsers(evs))
	}
}

// countUsers 统计轨迹里的用户事件条数。
func countUsers(evs []trace.Event) int {
	n := 0
	for _, ev := range evs {
		if ev.Type == trace.TypeUser {
			n++
		}
	}
	return n
}

// TestTrajectoryPageIsCappedWindow 确认按回合分页会标出还有更早的内容。
func TestTrajectoryPageIsCappedWindow(t *testing.T) {
	a, err := Open(t.TempDir(), filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		_ = a.Traces.Append(trace.Event{Type: trace.TypeUser, SessionID: sess.ID, Payload: map[string]any{"text": "u"}})
		_ = a.Traces.Append(trace.Event{Type: trace.TypeAssistant, SessionID: sess.ID, Payload: map[string]any{"text": "a"}})
	}
	page, err := a.TrajectoryPage(sess.ID, 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Older {
		t.Fatal("expected older")
	}
	users := 0
	for _, ev := range page.Events {
		if ev.Type == trace.TypeUser {
			users++
		}
	}
	if users != 3 {
		t.Fatalf("users %d", users)
	}
}

// TestTrajectoryOutlineAndAround 确认大纲不把 steer 算成回合，TrajectoryAround 能取到指定用户序号附近的回合。
func TestTrajectoryOutlineAndAround(t *testing.T) {
	a, err := Open(t.TempDir(), filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		_ = a.Traces.Append(trace.Event{Type: trace.TypeUser, SessionID: sess.ID, Payload: map[string]any{"text": filepath.Base(t.Name()) + string(rune('a'+i)), "id": string(rune('a' + i))}})
		_ = a.Traces.Append(trace.Event{Type: trace.TypeAssistant, SessionID: sess.ID, Payload: map[string]any{"text": "a"}})
	}
	_ = a.Traces.Append(trace.Event{Type: trace.TypeUser, SessionID: sess.ID, Source: "steer", Payload: map[string]any{"text": "nope", "name": "steer"}})
	out, err := a.TrajectoryOutline(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 6 {
		t.Fatalf("outline %d", len(out))
	}
	page, err := a.TrajectoryAround(sess.ID, out[1].Seq, 3)
	if err != nil {
		t.Fatal(err)
	}
	users := 0
	hit := false
	for _, ev := range page.Events {
		if ev.Type == trace.TypeUser {
			users++
			if ev.Seq == out[1].Seq {
				hit = true
			}
		}
	}
	if users != 3 || !hit {
		t.Fatalf("around users=%d hit=%v", users, hit)
	}
}

// TestStopTurnStates 确认空闲时 StopTurn 得到 idle，打断正在等待的发送后得到 cancelled 或 already_done。
func TestStopTurnStates(t *testing.T) {
	a, err := Open(t.TempDir(), filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sess, err := a.NewSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idle := a.StopTurn(sess.ID)
	if idle.State != "idle" {
		t.Fatalf("%s", idle.State)
	}
	hang := &blockChat{started: make(chan struct{})}
	go func() { _, _ = a.Send(context.Background(), sess.ID, "x", hang, nil) }()
	select {
	case <-hang.started:
	case <-time.After(5 * time.Second):
		t.Fatal("hang")
	}
	got := a.StopTurn(sess.ID)
	if got.State != "cancelled" && got.State != "already_done" {
		t.Fatalf("state %s", got.State)
	}
}

// TestPrepareAttachmentsImportsAndCommit 确认附件被引进会话目录，commitUser 把提及和附件元数据写进用户事件。
func TestPrepareAttachmentsImportsAndCommit(t *testing.T) {
	a, err := Open(t.TempDir(), filepath.Join("..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ws := t.TempDir()
	sess, err := a.NewSession(ws)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "novel.md")
	if err := os.WriteFile(outside, []byte("# chapter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msg, atts, err := a.prepareAttachments(sess.ID, "@skill:novel-to-game", []Attachment{{Path: outside, Name: "novel.md"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "@file:.yoyo/uploads/novel.md") {
		t.Fatalf("message %q", msg)
	}
	if err := a.commitUser(sess.ID, msg, atts, "turn-att"); err != nil {
		t.Fatal(err)
	}
	evs, err := a.Traces.Read(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var user trace.Event
	for _, ev := range evs {
		if ev.Type == trace.TypeUser {
			user = ev
		}
	}
	if user.Payload["text"] != msg {
		t.Fatalf("text %v", user.Payload["text"])
	}
	raw, ok := user.Payload["attachments"]
	if !ok {
		t.Fatal("missing attachments")
	}
	b, _ := json.Marshal(raw)
	if !strings.Contains(string(b), "novel.md") {
		t.Fatalf("attachments %s", b)
	}
}
