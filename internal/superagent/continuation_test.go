package superagent

import (
	"strings"
	"testing"
)

// TestContinuationTextOnlyCarriesNewInputs 锁住续接时的派工正文只带还没投递的新输入，旧输入不再重灌一遍。
func TestContinuationTextOnlyCarriesNewInputs(t *testing.T) {
	eng := NewEngine(autoPolicy())
	ex := NewExecutor(eng, NewSlots(1), nil)
	id := accept(t, eng, "m1")
	first, ok := eng.Ticket(id)
	if !ok || len(first.Inputs) == 0 || strings.TrimSpace(first.Inputs[0].Text) == "" {
		t.Fatalf("ticket %+v", first)
	}
	old := first.Inputs[0].Text
	ex.ackSnapshot(id, first)

	if eng.Receive(deskHuman("m2", "再补一张图")) != "stored" {
		t.Fatal("stored")
	}
	if err := eng.Assign(id, "m2", ""); err != nil {
		t.Fatal(err)
	}
	ticket, _ := eng.Ticket(id)

	body := ex.continuationText(id, ticket, "")
	if !strings.Contains(body, "再补一张图") || strings.Contains(body, old) {
		t.Fatalf("continuation %q", body)
	}
	full := assignmentText(ticket, "", "", "")
	if !strings.Contains(full, old) || !strings.Contains(full, "再补一张图") {
		t.Fatalf("full %q", full)
	}

	_, ids := eng.PendingInputs(id)
	eng.AckInputs(id, ids)
	if body := ex.continuationText(id, ticket, ""); strings.Contains(body, old) || strings.Contains(body, "再补一张图") {
		t.Fatalf("nothing new, got %q", body)
	}
	if got := assignmentBody(ex.continuationText(id, ticket, "")); got != "" {
		t.Fatalf("the task page would show %q", got)
	}
}
