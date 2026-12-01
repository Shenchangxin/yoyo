package app

import (
	"testing"
	"time"
)

// TestReachPendingExpires 锁住备好的那句会过期：超过 reachPendingTTL 没人取，取到的是空，而且这一句也被清掉，不会留到下次。
func TestReachPendingExpires(t *testing.T) {
	var s reachSchedule
	s.put(map[string]any{"due": true, "caption": "old"})
	late := time.Now().Add(reachPendingTTL + time.Minute)
	if got := s.take(late); got != nil {
		t.Fatalf("an expired line must not be handed out: %v", got)
	}
	if !s.begin() {
		t.Fatal("after the expired line is dropped the next one may be generated")
	}
	s.end()

	s.put(map[string]any{"due": true, "caption": "fresh"})
	if got := s.take(time.Now().Add(time.Minute)); got == nil || got["caption"] != "fresh" {
		t.Fatalf("a fresh line must be handed out: %v", got)
	}
}
