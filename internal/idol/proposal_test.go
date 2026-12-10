package idol

import (
	"context"
	"strings"
	"testing"
	"time"
)

type selectorBrain struct{ raw string }

func (b selectorBrain) Chat(context.Context, string, string, []Msg) (string, error) {
	return b.raw, nil
}

func (selectorBrain) Paint(context.Context, string) ([]byte, error) { return nil, errf("no") }

func TestProposalWaitsForAYes(t *testing.T) {
	st := &State{}
	idol := Idol{ID: "a", Name: "灯"}
	st.Idols = []Idol{idol}
	shown := []Memory{{ID: "old", Text: "用户难过时想独处", SourceIdol: "a"}}
	st.Memories = shown
	added := st.addProposals(idol, []newMemory{{Text: "用户周五有面试", Supersedes: []int{1}}}, shown, time.Now())
	if len(added) != 1 || len(st.holding(idol, true)) != 1 {
		t.Fatalf("added %d holding %d", len(added), len(st.holding(idol, true)))
	}
	again := st.addProposals(idol, []newMemory{{Text: "用户周五有面试"}}, shown, time.Now())
	if len(again) != 0 || len(st.ProposalsFor("a")) != 1 {
		t.Fatal("same sentence was proposed twice")
	}
	if mood := st.addProposals(idol, []newMemory{{Text: "用户今天心情不好"}}, nil, time.Now()); len(mood) != 0 {
		t.Fatal("a passing mood became a proposal")
	}
	added[0].Scope = "面试前"
	added[0].From = "2026-06-01"
	added[0].Until = "2026-06-05"
	st.Proposals[0] = added[0]
	if _, ok := st.acceptProposal(added[0].ID, time.Now()); !ok {
		t.Fatal("accept")
	}
	held := st.holding(idol, true)
	if len(held) != 1 || !strings.Contains(held[0].Text, "面试") || held[0].Scope != "面试前" || held[0].Until != "2026-06-05" {
		t.Fatalf("%+v", held)
	}
	shownText := formatMemories(st, idol, held)
	if !strings.Contains(shownText, "面试前") || !strings.Contains(shownText, "2026-06-01 到 2026-06-05") {
		t.Fatalf("recall %s", shownText)
	}
	if st.refuseProposal(added[0].ID) {
		t.Fatal("accepted proposal should not be refused")
	}
}

func TestOpeningSelectorOnAndOff(t *testing.T) {
	now := time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC)
	st := &State{User: UserCard{Timezone: "UTC"}, Idols: []Idol{{ID: "a", Name: "灯"}}}
	st.Memories = []Memory{
		{ID: "alone", Text: "用户难过时想独处", SourceIdol: "a", At: now.Add(-48 * time.Hour)},
		{ID: "interview", Text: "用户周五有面试", SourceIdol: "a", At: now.Add(-2 * time.Hour)},
	}
	lexical := st.reachMemories(st.Idols[0], "在吗", now)
	offText := formatMemories(st, st.Idols[0], lexical)
	if !strings.Contains(offText, "面试") || !strings.Contains(offText, "独处") {
		t.Fatalf("selector off %s", offText)
	}
	eng := &Engine{Brain: selectorBrain{raw: "不是 JSON"}}
	if _, ok := eng.chooseMemories(context.Background(), "在吗", lexical); ok {
		t.Fatal("a bad selection must fall back to the lexical set")
	}
	eng.Brain = selectorBrain{raw: `{"intent":"问问面试还在不在","ids":["interview"]}`}
	got, ok := eng.chooseMemories(context.Background(), "在吗", lexical)
	if !ok || len(got) != 1 || got[0].ID != "interview" {
		t.Fatalf("%+v %v", got, ok)
	}
	onText := formatMemories(st, st.Idols[0], got)
	if !strings.Contains(onText, "面试") || strings.Contains(onText, "独处") {
		t.Fatalf("selector on %s", onText)
	}
}

func TestChooseOpeningPrefersTheLiveInterview(t *testing.T) {
	mems := []Memory{
		{ID: "alone", Text: "用户难过时想独处"},
		{ID: "interview", Text: "用户周五有面试"},
	}
	eng := &Engine{Brain: selectorBrain{raw: `{"intent":"问问面试还在不在","ids":["interview"]}`}}
	got, ok := eng.chooseMemories(context.Background(), "在吗", mems)
	if !ok || len(got) != 1 || got[0].ID != "interview" {
		t.Fatalf("%+v %v", got, ok)
	}
	eng.Brain = selectorBrain{raw: `{"intent":"编的","ids":["nope"]}`}
	if _, ok := eng.chooseMemories(context.Background(), "在吗", mems); ok {
		t.Fatal("invented id")
	}
	st := &State{Idols: []Idol{{ID: "a", Name: "灯"}, {ID: "b", Name: "真乃"}}}
	text := formatMemories(st, st.Idols[0], []Memory{{ID: "c", Text: "用户养了一只猫", SourceIdol: "b", At: time.Now()}})
	if !strings.Contains(text, "听真乃说的") {
		t.Fatalf("%s", text)
	}
}

func TestRefusedProposalIsNotAskedAgain(t *testing.T) {
	st := &State{Idols: []Idol{{ID: "a"}}}
	added := st.addProposals(st.Idols[0], []newMemory{{Text: "用户养了一只猫"}}, nil, time.Now())
	if !st.refuseProposal(added[0].ID) {
		t.Fatal("refuse")
	}
	if again := st.addProposals(st.Idols[0], []newMemory{{Text: "用户养了一只猫"}}, nil, time.Now()); len(again) != 0 {
		t.Fatal("asked again")
	}
}
