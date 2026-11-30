package reach

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

func TestJudgeSplitsStrongMediumWeak(t *testing.T) {
	p := Profile{Lines: []string{"开源模型"}, Candidates: []string{"Rust"}}
	cases := []struct {
		title string
		topic string
		want  Tier
	}{
		{"开源模型发布了新版本", "AI", TierStrong},
		{"A new agent framework ships", "Agent", TierMedium},
		{"Rust 1.80 is out", "", TierMedium},
		{"Ten pasta recipes", "AI", TierWeak},
	}
	for _, c := range cases {
		if got := Judge(Item{Title: c.title, Topic: c.topic}, p); got != c.want {
			t.Fatalf("%q: got %s want %s", c.title, got, c.want)
		}
	}
	if got := Judge(Item{Title: "Rust 1.80 is out"}, Profile{Interests: []string{"Rust"}}); got != TierStrong {
		t.Fatalf("established interest should be strong, got %s", got)
	}
}

func TestSourceCoolsAfterAStreakAndDoublesThenAClickLiftsIt(t *testing.T) {
	var log Log
	for i := 0; i < CoolAfter; i++ {
		if log.Cooling("src:X", t0) {
			t.Fatalf("cooled too early at %d", i)
		}
		log.Observe("src:X", TierWeak, t0)
	}
	if !log.Cooling("src:X", t0.Add(CoolBase-time.Minute)) || log.Cooling("src:X", t0.Add(CoolBase+time.Minute)) {
		t.Fatal("first cool should last CoolBase")
	}
	later := t0.Add(CoolBase + time.Hour)
	for i := 0; i < CoolAfter; i++ {
		log.Observe("src:X", "", later)
	}
	if !log.Cooling("src:X", later.Add(2*CoolBase-time.Minute)) {
		t.Fatal("second cool should be twice as long")
	}
	log.Sent = []Sent{{ID: "a", Source: "X", Topic: "AI", Title: "x", At: later.Format(time.RFC3339)}}
	log.Stats["src:X"] = log.Stats["src:X"]
	log.Observe("src:X", "", later)
	log.learn(log.Sent[0], later)
	if log.Cooling("src:X", later) {
		t.Fatal("a click should lift the cool")
	}
}

func TestUnclickedNoticesCoolTheTopicAfterADay(t *testing.T) {
	var log Log
	for i := 0; i < DeadCool; i++ {
		log.Sent = append(log.Sent, Sent{ID: string(rune('a' + i)), Source: "S", Topic: "AI", Tier: string(TierMedium), At: t0.Format(time.RFC3339)})
	}
	log.Settle(t0.Add(time.Hour))
	if log.Cooling("topic:AI", t0.Add(time.Hour)) {
		t.Fatal("should not settle before a day")
	}
	day := t0.Add(SettleAfter + time.Minute)
	log.Settle(day)
	if !log.Cooling("topic:AI", day) || !log.Cooling("src:S", day) {
		t.Fatal("five unclicked notices should cool both")
	}
}

func TestTwoDistinctClicksMakeAnEstablishedInterest(t *testing.T) {
	var log Log
	a := log.Keep(Item{Title: "LangGraph 0.3 ships", URL: "https://e.com/a", Topic: "AI", Source: "HN", Tier: string(TierMedium)}, t0)
	b := log.Keep(Item{Title: "LangGraph Studio is out", URL: "https://e.com/b", Topic: "Agent", Source: "HN", Tier: string(TierMedium)}, t0)
	if _, ok := log.Click(a, t0); !ok {
		t.Fatal("click a")
	}
	if got := log.Established(t0); len(got) != 0 {
		t.Fatalf("one click is not established: %v", got)
	}
	if got := log.Candidates(t0); len(got) != 1 || got[0] != "LangGraph" {
		t.Fatalf("candidates %v", got)
	}
	log.Click(a, t0)
	if got := log.Established(t0); len(got) != 0 {
		t.Fatalf("same item twice must not count: %v", got)
	}
	log.Click(b, t0)
	if got := log.Established(t0); len(got) != 1 || got[0] != "LangGraph" {
		t.Fatalf("established %v", got)
	}
	if got := log.Established(t0.Add(60 * 24 * time.Hour)); len(got) != 0 {
		t.Fatalf("interest should fade: %v", got)
	}
}

func TestDefaultTopicsAreNotLearned(t *testing.T) {
	got := Terms(Sent{Title: "Agents are everywhere", Topic: "AI"})
	if len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestNoticeRoomCapsPerDayAndGap(t *testing.T) {
	var log Log
	now := t0
	for i := 0; i < NoticeDaily; i++ {
		if !log.NoticeRoom(now) {
			t.Fatalf("room at %d", i)
		}
		log.Noticed(now)
		if log.NoticeRoom(now.Add(NoticeGap - time.Minute)) {
			t.Fatal("gap not respected")
		}
		now = now.Add(NoticeGap)
	}
	if log.NoticeRoom(now) {
		t.Fatal("daily cap not respected")
	}
	if !log.NoticeRoom(now.Add(24 * time.Hour)) {
		t.Fatal("next day should reset")
	}
}

func TestPlanSkipsCooledSourceAndAdvancesTheCursor(t *testing.T) {
	var log Log
	first, ok := Plan(log, nil, t0)
	if !ok || first.Name != Catalog()[0].Name || first.Advance != 0 {
		t.Fatalf("%#v %v", first, ok)
	}
	for i := 0; i < CoolAfter; i++ {
		log.Observe("src:"+first.Name, TierWeak, t0)
	}
	next, ok := Plan(log, nil, t0)
	if !ok || next.Name != Catalog()[1].Name || next.Advance != 1 {
		t.Fatalf("%#v %v", next, ok)
	}
	log.ProbeDay, log.ProbeN = t0.Format("2006-01-02"), ProbeDailyCap
	if _, ok := Plan(log, nil, t0); ok {
		t.Fatal("daily probe cap")
	}
}

func TestStretchAndAllowance(t *testing.T) {
	log := Log{Dry: 9}
	if got := log.Stretch(time.Hour); got != 4*time.Hour {
		t.Fatal(got)
	}
	a := Strong(AllowanceFor(PaceQuiet))
	if a.Daily != StrongDaily || a.Speak < StrongGap {
		t.Fatalf("%#v", a)
	}
	if b := Adapt(a, 10, 1); b.Daily != 1 || b.Speak != 2*a.Speak {
		t.Fatalf("%#v", b)
	}
	if b := Adapt(a, 3, 0); b != a {
		t.Fatal("too few samples should not change anything")
	}
}
