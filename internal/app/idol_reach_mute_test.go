package app

import (
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/home"
)

// TestIdolReachMuteStates 锁住三种状态：没压、只压今天（稍后）、一直压（少说点），以及放开后恢复。
func TestIdolReachMuteStates(t *testing.T) {
	a := &App{Home: &home.Dir{Root: t.TempDir()}}
	if held, forever := a.IdolReachMute(); held || forever {
		t.Fatalf("fresh = %v %v", held, forever)
	}
	if !a.DeskFeedback(idolReachClass, "later", "") {
		t.Fatal("later feedback must be accepted")
	}
	if held, forever := a.IdolReachMute(); !held || forever {
		t.Fatalf("after later = %v %v", held, forever)
	}
	if !a.idolReachMuted(time.Now()) {
		t.Fatal("a muted class must stop idolReach")
	}
	a.DeskFeedback(idolReachClass, "mute", "")
	if held, forever := a.IdolReachMute(); !held || !forever {
		t.Fatalf("after mute = %v %v", held, forever)
	}
	a.DeskFeedback(idolReachClass, "unmute", "")
	if held, forever := a.IdolReachMute(); held || forever {
		t.Fatalf("after unmute = %v %v", held, forever)
	}
	var none *App
	if held, _ := none.IdolReachMute(); held {
		t.Fatal("nil app must not be held")
	}
}
