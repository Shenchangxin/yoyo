package app

import (
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/home"
)

// TestNoteIdolReachCountsAsInterrupt 锁住她先开口记进统一账本：当天的打断数加一，两次就是两次。
func TestNoteIdolReachCountsAsInterrupt(t *testing.T) {
	a := &App{Home: &home.Dir{Root: t.TempDir()}}
	now := time.Now()
	a.noteIdolReach("i1", now)
	a.noteIdolReach("i2", now.Add(time.Minute))
	store, err := a.deskBook()
	if err != nil {
		t.Fatal(err)
	}
	days := store.Recent(1)
	if len(days) == 0 || days[0].Spoken != 2 {
		t.Fatalf("spoken after two reach-outs = %+v", days)
	}

	var none *App
	none.noteIdolReach("i1", now)
	a.noteIdolReach("", now)
	if got := store.Recent(1); len(got) == 0 || got[0].Spoken != 2 {
		t.Fatalf("nil app or empty id must not count: %+v", got)
	}
}
