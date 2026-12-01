package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCompanionStateRoundTrip 锁住读写：没有文件是零值，写了能读回，文件坏了当作没有记录。
func TestCompanionStateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "companion.json")
	if got := readCompanionState(p); got != (companionState{}) {
		t.Fatalf("missing file = %+v", got)
	}
	want := companionState{X: 120, Y: 340, Placed: true, Hidden: true}
	if err := writeCompanionState(p, want); err != nil {
		t.Fatal(err)
	}
	if got := readCompanionState(p); got != want {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readCompanionState(p); got != (companionState{}) {
		t.Fatalf("corrupt file = %+v", got)
	}
}

// TestCompanionRestorePos 锁住哪些记下的位置不能用，以及能用时一定落在屏幕里。
func TestCompanionRestorePos(t *testing.T) {
	boxes := []hitBox{{0, 0, 1920, 1080}}
	if _, _, ok := companionRestorePos(companionState{X: 100, Y: 200}, boxes, 0, 0, 1920, 1080); ok {
		t.Fatal("never dragged: must fall back to the default corner")
	}
	if _, _, ok := companionRestorePos(companionState{X: -10000, Y: 5, Placed: true}, boxes, 0, 0, 1920, 1080); ok {
		t.Fatal("hidden sentinel must not be restored")
	}
	if _, _, ok := companionRestorePos(companionState{X: 5000, Y: 5000, Placed: true}, boxes, 0, 0, 1920, 1080); ok {
		t.Fatal("a spot on an unplugged monitor must not be restored")
	}
	x, y, ok := companionRestorePos(companionState{X: 100, Y: 200, Placed: true}, boxes, 0, 0, 1920, 1080)
	if !ok || x != 100 || y != 200 {
		t.Fatalf("inside = %d,%d,%v", x, y, ok)
	}
	x, y, ok = companionRestorePos(companionState{X: 1800, Y: 900, Placed: true}, boxes, 0, 0, 1920, 1080)
	if !ok {
		t.Fatal("mostly on screen must be restored")
	}
	if x+companionW > 1920 || y+companionIdleH > 1080 {
		t.Fatalf("restored outside the screen: %d,%d", x, y)
	}
}

// TestCompanionStatePersists 锁住整条链：记位置、写盘、收起、新实例读回、重置。
func TestCompanionStatePersists(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("YOYO_HOME", dir)
	path := filepath.Join(dir, "companion.json")

	s := &Service{}
	s.noteCompanionPos(300, 400)
	s.flushCompanionState()
	if got := readCompanionState(path); !got.Placed || got.X != 300 || got.Y != 400 || got.Hidden {
		t.Fatalf("after drag = %+v", got)
	}

	s.setCompanionHidden(true)
	if got := readCompanionState(path); !got.Hidden || got.X != 300 || got.Y != 400 {
		t.Fatalf("after hide = %+v", got)
	}

	next := &Service{}
	next.restoreCompanionHidden()
	if !next.companionDismissed.Load() {
		t.Fatal("a hidden pet must stay hidden after a restart")
	}

	next.setCompanionHidden(false)
	next.clearCompanionPos()
	if got := readCompanionState(path); got != (companionState{}) {
		t.Fatalf("after show + reset = %+v", got)
	}

	fresh := &Service{}
	fresh.restoreCompanionHidden()
	if fresh.companionDismissed.Load() {
		t.Fatal("a shown pet must come back after a restart")
	}
}

// TestNoteCompanionPosSkips 锁住不该记的几种情形：通话中、藏起来的哨兵坐标，以及字幕顶上去的那段要还回去。
func TestNoteCompanionPosSkips(t *testing.T) {
	t.Setenv("YOYO_HOME", t.TempDir())

	call := &Service{}
	call.companionCall.Store(true)
	call.noteCompanionPos(100, 200)
	if call.savedCompanion().Placed {
		t.Fatal("the call card geometry must not be remembered")
	}

	hidden := &Service{}
	hidden.noteCompanionPos(-32000, -32000)
	if hidden.savedCompanion().Placed {
		t.Fatal("the hidden sentinel must not be remembered")
	}

	lifted := &Service{}
	lifted.companionCaption.Store(true)
	lifted.companionLift.Store(30)
	lifted.noteCompanionPos(100, 200)
	lifted.flushCompanionState()
	if got := lifted.savedCompanion(); got.Y != 230 {
		t.Fatalf("idle y with caption lift = %d, want 230", got.Y)
	}
}
