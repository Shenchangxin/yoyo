package superagent

import (
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

// TestLiveBoardGrowsThenSettles 锁住草稿一路长、收尾后仍可见、落盘之后才撤掉。
func TestLiveBoardGrowsThenSettles(t *testing.T) {
	var b liveBoard
	now := time.Now()
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, Text: "你"}, now)
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, Text: "好"}, now)
	d, ok := b.draft("t1", now)
	if !ok || d.text != "你好" {
		t.Fatalf("draft %+v ok=%v", d, ok)
	}
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, End: true}, now)
	if _, ok := b.draft("t1", now); !ok {
		t.Fatal("ended draft must stay until the log is saved")
	}
	b.settle("t1", b.mark())
	if _, ok := b.draft("t1", now); ok {
		t.Fatal("settled draft must be gone")
	}
}

// TestLiveBoardDropForgetsTheRound 锁住这一轮离开时，没收尾的草稿也一起丢掉。
func TestLiveBoardDropForgetsTheRound(t *testing.T) {
	var b liveBoard
	now := time.Now()
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, Text: "写到一半"}, now)
	b.drop("t1")
	if _, ok := b.draft("t1", now); ok {
		t.Fatal("dropped draft must be gone")
	}
}

// TestLiveBoardKeepsDraftEndedAfterSave 锁住落盘之后才收尾的那一条不会被这次落盘撤掉。
func TestLiveBoardKeepsDraftEndedAfterSave(t *testing.T) {
	var b liveBoard
	now := time.Now()
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, Text: "写到一半"}, now)
	saved := b.mark()
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, End: true}, now)
	b.settle("t1", saved)
	if _, ok := b.draft("t1", now); !ok {
		t.Fatal("draft ended after the save is not in the log yet")
	}
}

// TestLiveBoardNewStepStartsBlank 锁住新的一步从空白开始，不接在上一步后面。
func TestLiveBoardNewStepStartsBlank(t *testing.T) {
	var b liveBoard
	now := time.Now()
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, Text: "第一步"}, now)
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, End: true}, now)
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 2, Text: "第二步"}, now)
	d, ok := b.draft("t1", now)
	if !ok || d.text != "第二步" || d.step != 2 {
		t.Fatalf("draft %+v ok=%v", d, ok)
	}
}

// TestLiveBoardDropsStaleDraft 锁住长时间没长的草稿不再给人看。
func TestLiveBoardDropsStaleDraft(t *testing.T) {
	var b liveBoard
	now := time.Now()
	b.apply("t1", agentloop.LiveText{Turn: 1, Step: 1, Text: "断了"}, now)
	if _, ok := b.draft("t1", now.Add(liveStale+time.Second)); ok {
		t.Fatal("stale draft must be dropped")
	}
}

// TestWithLiveLine 锁住正在写的那一行接在末尾，日志里已经是同一段话时不重复。
func TestWithLiveLine(t *testing.T) {
	live := TranscriptLine{ID: "live-1-1", Role: "assistant", Text: "你好", Live: true}
	got := withLiveLine([]TranscriptLine{{ID: "user-1", Role: "user", Text: "hi"}}, live)
	if len(got) != 2 || !got[1].Live {
		t.Fatalf("%+v", got)
	}
	saved := []TranscriptLine{{ID: "assistant-2", Role: "assistant", Text: "你好"}}
	if got := withLiveLine(saved, live); len(got) != 1 {
		t.Fatalf("duplicate %+v", got)
	}
}
