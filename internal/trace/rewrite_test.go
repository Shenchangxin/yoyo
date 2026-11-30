package trace

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestRewriteDropsAndModifiesThenRebuildsIndex 锁住：丢一行、改一行之后，文件、检查点分页和索引都对得上，没有留下临时文件。
func TestRewriteDropsAndModifiesThenRebuildsIndex(t *testing.T) {
	s := NewStore(t.TempDir())
	id := "rw"
	_ = s.Append(Event{Type: TypeUser, SessionID: id, Payload: map[string]any{"text": "a", "id": "u1"}})
	_ = s.Append(Event{Type: TypeAssistant, SessionID: id, Payload: map[string]any{"text": "b", "id": "a1"}})
	_ = s.Append(Event{Type: TypeCompact, SessionID: id, Payload: map[string]any{"kind": "checkpoint", "summary": "s"}})
	_ = s.Append(Event{Type: TypeUser, SessionID: id, Payload: map[string]any{"text": "c", "id": "u2"}})
	if _, err := s.ReadFromCheckpoint(id); err != nil {
		t.Fatal(err)
	}
	dropped, modified, err := s.Rewrite(id, func(ev Event) (Event, Edit) {
		switch {
		case ev.Payload["id"] == "u1":
			return ev, Drop
		case ev.Type == TypeCompact:
			ev.Payload["summary"] = "clean"
			return ev, Modify
		}
		return ev, Keep
	})
	if err != nil || dropped != 1 || modified != 1 {
		t.Fatalf("dropped=%d modified=%d err=%v", dropped, modified, err)
	}
	evs, err := s.Read(id)
	if err != nil || len(evs) != 3 || evs[0].Type != TypeAssistant {
		t.Fatalf("read after rewrite: %d %v", len(evs), err)
	}
	ck, err := s.ReadFromCheckpoint(id)
	if err != nil || len(ck) != 2 || ck[0].Payload["summary"] != "clean" {
		t.Fatalf("checkpoint page after rewrite: %d %v", len(ck), err)
	}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
	// 重写之后还能接着追加，索引不错位。
	if err := s.Append(Event{Type: TypeUser, SessionID: id, Payload: map[string]any{"text": "d", "id": "u3"}}); err != nil {
		t.Fatal(err)
	}
	if ck, _ = s.ReadFromCheckpoint(id); len(ck) != 3 {
		t.Fatalf("append after rewrite: %d", len(ck))
	}
}

// TestRewriteWithNothingToDoLeavesTheFileAlone 锁住：没有行被丢或被改时文件字节不变。
func TestRewriteWithNothingToDoLeavesTheFileAlone(t *testing.T) {
	s := NewStore(t.TempDir())
	id := "rw-noop"
	_ = s.Append(Event{Type: TypeUser, SessionID: id, Payload: map[string]any{"text": "a"}})
	p := filepath.Join(s.Dir, id+".jsonl")
	before, _ := os.ReadFile(p)
	dropped, modified, err := s.Rewrite(id, func(ev Event) (Event, Edit) { return ev, Keep })
	if err != nil || dropped != 0 || modified != 0 {
		t.Fatalf("dropped=%d modified=%d err=%v", dropped, modified, err)
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Fatal("file changed although nothing was edited")
	}
	if _, _, err := s.Rewrite("missing", func(ev Event) (Event, Edit) { return ev, Drop }); err != nil {
		t.Fatalf("missing session should be a no-op: %v", err)
	}
}
