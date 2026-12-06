// worker_clip_test.go 锁住工人日志的体积控制：旧日志里的超大结果在恢复时被裁掉，没有新事件时存档不重写。

package superagent

import (
	"strings"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/runtime"
)

// TestClipStoredResultsTrimsOversized 确认超限的结果被截断，其余事件和入参不变。
func TestClipStoredResultsTrimsOversized(t *testing.T) {
	big := strings.Repeat("a", 4*runtime.WorkerResultRunes)
	events := []agentloop.Event{
		{Type: agentloop.EventUser, Data: agentloop.UserMessage{Text: "go"}},
		{Type: agentloop.EventToolResult, Data: agentloop.ToolResultEvent{ID: "1", Name: "shell", Text: big}},
		{Type: agentloop.EventToolResult, Data: agentloop.ToolResultEvent{ID: "2", Name: "shell", Text: "small"}},
	}

	out := clipStoredResults(events)
	got := out[1].Data.(agentloop.ToolResultEvent).Text
	if len(got) >= len(big)/2 {
		t.Fatalf("not clipped: %d bytes", len(got))
	}
	if out[2].Data.(agentloop.ToolResultEvent).Text != "small" {
		t.Fatal("short result changed")
	}
	if events[1].Data.(agentloop.ToolResultEvent).Text != big {
		t.Fatal("input slice was modified")
	}
}

// TestClipStoredResultsKeepsSmallLog 确认没有超限结果时返回原切片，不白白复制。
func TestClipStoredResultsKeepsSmallLog(t *testing.T) {
	events := []agentloop.Event{{Type: agentloop.EventToolResult, Data: agentloop.ToolResultEvent{ID: "1", Text: "ok"}}}
	out := clipStoredResults(events)
	if &out[0] != &events[0] {
		t.Fatal("expected the same slice back")
	}
}

// TestMarkOfDetectsGrowth 确认追加事件、换会话或前缀变了，标记都会不同。
func TestMarkOfDetectsGrowth(t *testing.T) {
	a, b := agentloop.NewSession(), agentloop.NewSession()
	a.Append(agentloop.EventUser, 1, 0, agentloop.UserMessage{Text: "hi"})
	base := markOf(a, 0, a.Events())
	if base != markOf(a, 0, a.Events()) {
		t.Fatal("same log, different mark")
	}
	a.Append(agentloop.EventUser, 1, 1, agentloop.UserMessage{Text: "more"})
	if base == markOf(a, 0, a.Events()) {
		t.Fatal("growth not detected")
	}
	if markOf(a, 0, a.Events()) == markOf(b, 0, a.Events()) {
		t.Fatal("owner change not detected")
	}
	if markOf(a, 0, a.Events()) == markOf(a, 3, a.Events()) {
		t.Fatal("prefix change not detected")
	}
}
