package reach

import "testing"

// TestRetireKeepsTheLinkSeenButStopsFeedbackBinding 锁住：删掉便条之后，反馈不再绑到它，链接仍留在账里不会重发。
func TestRetireKeepsTheLinkSeenButStopsFeedbackBinding(t *testing.T) {
	var log Log
	id := log.Keep(strongItem("https://e.com/a", "LangGraph 0.3 ships", "AI"), t0)
	if !log.Retire(id) {
		t.Fatal("retire should find the note")
	}
	if log.Retire("reach:missing") {
		t.Fatal("unknown id should not be found")
	}
	if len(log.Sent) != 1 || log.Sent[0].ID != id {
		t.Fatalf("the record must stay so the link is never pushed again: %#v", log.Sent)
	}
	if _, ok := log.React("used", t0); ok {
		t.Fatal("a retired note must not take feedback")
	}
	if got := log.Candidates(t0); len(got) != 0 {
		t.Fatalf("a deleted note must not teach an interest: %v", got)
	}
}
