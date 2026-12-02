// view_handoff_test.go 测任务组一行带出去的交接记录：顺序、reset 过滤和条数上限。
// 不测护栏本身（handoff_test.go）。

package superagent

import (
	"fmt"
	"testing"
	"time"
)

// TestHandoffRows 看交接记录收成界面行时新的在前、reset 不外露，说明和原因原样带出。
func TestHandoffRows(t *testing.T) {
	at := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	history := []Handoff{
		{From: "tkt-1", To: "tkt-2", Kind: HandoffMember, Note: "接口定好了", Seq: 1, At: at},
		{From: "tkt-2", To: "tkt-1", Kind: HandoffEscalated, Reason: HandoffRoundLimited, Seq: 2, At: at.Add(time.Minute)},
		{From: "tkt-2", To: "tkt-1", Kind: HandoffReset, Seq: 3, At: at.Add(2 * time.Minute)},
		{From: "tkt-2", To: "tkt-3", Kind: HandoffMember, Note: "请补测试", Seq: 4},
	}
	rows := handoffRows(history)
	if len(rows) != 3 {
		t.Fatalf("rows %d, want 3 (reset skipped): %+v", len(rows), rows)
	}
	if rows[0].To != "tkt-3" || rows[0].Note != "请补测试" || rows[0].At != "" {
		t.Fatalf("newest row %+v", rows[0])
	}
	if rows[1].Kind != HandoffEscalated || rows[1].Reason != HandoffRoundLimited || rows[1].At != "2026-12-02T08:01:00Z" {
		t.Fatalf("escalated row %+v", rows[1])
	}
	if rows[2].From != "tkt-1" || rows[2].Note != "接口定好了" {
		t.Fatalf("oldest row %+v", rows[2])
	}
}

// TestHandoffRowsLimit 看超过上限时只留最近的 handoffShown 条，空记录返回空。
func TestHandoffRowsLimit(t *testing.T) {
	if rows := handoffRows(nil); len(rows) != 0 {
		t.Fatalf("empty history gave %+v", rows)
	}
	var history []Handoff
	for i := 0; i < handoffShown+5; i++ {
		history = append(history, Handoff{From: "tkt-1", To: "tkt-2", Kind: HandoffMember, Note: fmt.Sprint(i), Seq: i + 1})
	}
	rows := handoffRows(history)
	if len(rows) != handoffShown {
		t.Fatalf("rows %d, want %d", len(rows), handoffShown)
	}
	if want := fmt.Sprint(handoffShown + 4); rows[0].Note != want {
		t.Fatalf("newest note %q, want %q", rows[0].Note, want)
	}
	if want := fmt.Sprint(5); rows[len(rows)-1].Note != want {
		t.Fatalf("oldest kept note %q, want %q", rows[len(rows)-1].Note, want)
	}
}
