// context_clip_test.go 锁住工人会话的两道闸：单条结果截断落盘，以及按窗口整形。

package runtime

import (
	"strings"
	"testing"
)

// TestClipResultSpillsFullText 确认超长结果只留头尾和取回编号，全文能从 Spill 读回，短结果原样返回。
func TestClipResultSpillsFullText(t *testing.T) {
	spill := NewSpill(t.TempDir())
	big := strings.Repeat("x", 3*WorkerResultRunes)

	got := ClipResult(spill, "shell", big, 0)
	if len([]rune(got)) >= len([]rune(big)) {
		t.Fatalf("not clipped: %d runes", len([]rune(got)))
	}
	if !strings.Contains(got, "recall_context") || !strings.Contains(got, "name=shell") {
		t.Fatalf("missing recall hint: %q", got[:200])
	}
	ids := spill.ListIDs()
	if len(ids) != 1 {
		t.Fatalf("spilled ids %v", ids)
	}
	full, err := spill.Get(ids[0])
	if err != nil || full != big {
		t.Fatalf("spill roundtrip err=%v len=%d", err, len(full))
	}
	if short := ClipResult(spill, "shell", "ok", 0); short != "ok" {
		t.Fatalf("short result changed: %q", short)
	}
}

// TestClipResultWithoutSpill 确认没有落盘存储时只截断，不带取回编号。
func TestClipResultWithoutSpill(t *testing.T) {
	got := ClipResult(nil, "shell", strings.Repeat("y", 2*WorkerResultRunes), 0)
	if strings.Contains(got, "recall_context") {
		t.Fatal("no spill, should not advertise recall")
	}
	if !strings.Contains(got, "truncated") {
		t.Fatalf("not truncated: %d", len(got))
	}
}

// TestWorkerShapeLeavesSmallHistoryAlone 确认没超预算时消息原样发出。
func TestWorkerShapeLeavesSmallHistoryAlone(t *testing.T) {
	msgs := []Message{
		{Role: RoleSystem, Content: "sys"},
		{Role: RoleUser, Content: "go"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "a", Name: "shell", Arguments: "{}"}}},
		{Role: RoleTool, ToolCallID: "a", Name: "shell", Content: strings.Repeat("z", 2000)},
	}
	out := WorkerShape(msgs, nil, 200_000, nil, false)
	if out[3].Content != msgs[3].Content {
		t.Fatal("history under budget must be untouched")
	}
}

// TestWorkerShapeFitsWindow 确认历史超出窗口时被收到预算以内，旧结果换成带取回编号的占位，入参不变。
func TestWorkerShapeFitsWindow(t *testing.T) {
	spill := NewSpill(t.TempDir())
	msgs := []Message{{Role: RoleSystem, Content: "sys"}, {Role: RoleUser, Content: "go"}}
	for i := 0; i < 40; i++ {
		id := "c" + itoa(i)
		msgs = append(msgs,
			Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: id, Name: "shell", Arguments: "{}"}}},
			Message{Role: RoleTool, ToolCallID: id, Name: "shell", Content: strings.Repeat("word ", 2000)},
		)
	}
	original := msgs[3].Content

	out := WorkerShape(msgs, nil, 20_000, spill, false)
	if got := messagesTokens(out); got > 20_000 {
		t.Fatalf("still %d tokens for a 20000 window", got)
	}
	if msgs[3].Content != original {
		t.Fatal("caller messages were modified")
	}
	if !strings.Contains(out[3].Content, "recall_context") {
		t.Fatalf("old result not stubbed: %.80q", out[3].Content)
	}
}

// TestIsContextOverflowLlamaCpp 确认 llama.cpp 的溢出报错会被认成上下文超长。
func TestIsContextOverflowLlamaCpp(t *testing.T) {
	err := overflowErr(`openai: 400 Bad Request: {"error":{"code":400,"message":"request (880995 tokens) exceeds the available context size (200192 tokens), try increasing it","type":"exceed_context_size_error"}}`)
	if !IsContextOverflow(err) {
		t.Fatal("llama.cpp overflow not recognised")
	}
}

// overflowErr 是测试里用固定文本充当错误的类型。
type overflowErr string

func (e overflowErr) Error() string { return string(e) }
