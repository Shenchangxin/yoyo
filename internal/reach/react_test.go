package reach

import (
	"testing"
	"time"
)

func strongItem(url, title, topic string) Item {
	return Item{Title: title, URL: url, Topic: topic, Source: "HN", Tier: string(TierStrong)}
}

// TestReactUsedLearnsLikeAClick 锁住：强相关便条点「有用」，等同点开，学到兴趣并解除冷却。
func TestReactUsedLearnsLikeAClick(t *testing.T) {
	var log Log
	log.Keep(strongItem("https://e.com/a", "LangGraph 0.3 ships", "AI"), t0)
	for i := 0; i < CoolAfter; i++ {
		log.Observe("src:HN", TierWeak, t0)
	}
	if !log.Cooling("src:HN", t0) {
		t.Fatal("setup: source should be cooling")
	}
	if _, ok := log.React("used", t0.Add(time.Hour)); !ok {
		t.Fatal("react used")
	}
	if log.Cooling("src:HN", t0.Add(time.Hour)) {
		t.Fatal("used should lift the cool")
	}
	if got := log.Candidates(t0.Add(time.Hour)); len(got) != 1 || got[0] != "LangGraph" {
		t.Fatalf("candidates %v", got)
	}
	if _, ok := log.React("used", t0.Add(time.Hour)); ok {
		t.Fatal("the same note must not react twice")
	}
}

// TestReactIgnoreCoolsAfterEnoughMisses 锁住：没用一次只记一笔，攒到 DeadCool 才冷却；点过「有用」的不再被没用覆盖。
func TestReactIgnoreCoolsAfterEnoughMisses(t *testing.T) {
	var log Log
	for i := 0; i < DeadCool; i++ {
		id := string(rune('a' + i))
		log.Keep(strongItem("https://e.com/"+id, "Item "+id, "AI"), t0)
		if log.Cooling("topic:AI", t0) {
			t.Fatalf("cooled too early at %d", i)
		}
		if _, ok := log.React("ignore", t0); !ok {
			t.Fatalf("react ignore %d", i)
		}
	}
	if !log.Cooling("topic:AI", t0) || !log.Cooling("src:HN", t0) {
		t.Fatal("enough ignores should cool both")
	}
}

// TestReactSkipsOtherKindsStaleAndMedium 锁住：later、mute 不记；超过窗口不记；中等相关的通知不被便条反应认走。
func TestReactSkipsOtherKindsStaleAndMedium(t *testing.T) {
	var log Log
	med := strongItem("https://e.com/m", "Medium one", "AI")
	med.Tier = string(TierMedium)
	log.Keep(med, t0)
	if _, ok := log.React("used", t0); ok {
		t.Fatal("a medium notice is not a strong note")
	}
	log.Keep(strongItem("https://e.com/s", "Strong one", "AI"), t0)
	for _, kind := range []string{"later", "wrong", "mute", "unmute", ""} {
		if _, ok := log.React(kind, t0); ok {
			t.Fatalf("%q should not touch the ledger", kind)
		}
	}
	if _, ok := log.React("used", t0.Add(ReactWindow+time.Hour)); ok {
		t.Fatal("a reaction past the window must not bind to an old note")
	}
}
