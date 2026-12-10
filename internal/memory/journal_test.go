package memory

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReplayMatchesTheSnapshot(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := s.Keep(Item{Kind: KindSemantic, Text: "代码注释用中文", Source: "user"}, "")
	if first.Err != nil || first.Action != "added" {
		t.Fatal(first.Err)
	}
	swapped := s.Keep(Item{Kind: KindSemantic, Text: "代码注释用英文", Source: "user"}, first.Item.ID)
	if swapped.Err != nil || swapped.Action != "replaced" {
		t.Fatalf("%+v", swapped)
	}
	if _, ok := s.Edit(first.Item.ID, "代码注释仍用英文"); !ok {
		t.Fatal("edit")
	}
	if !s.SetMuted(first.Item.ID, true) {
		t.Fatal("mute")
	}
	if _, ok := s.Revert(first.Item.ID); !ok {
		t.Fatal("revert")
	}
	s.SetMuted(first.Item.ID, false)
	other := s.Keep(Item{Kind: KindSemantic, Text: "报告先写结论", Source: "user"}, "")
	if other.Err != nil {
		t.Fatal(other.Err)
	}
	if ok, err := s.Forget(other.Item.ID); err != nil || !ok {
		t.Fatal(err)
	}
	if !s.FileMachine([]MachineFact{{ID: "machine:host", Kind: "profile", Project: "device", Text: "DESK"}}) {
		t.Fatal("census")
	}
	events, err := s.readEvents()
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := replay(events)
	if err != nil {
		t.Fatal(err)
	}
	if !sameLedger(replayed, s.All()) {
		t.Fatalf("replay %+v\nstore %+v", replayed, s.All())
	}
	for _, ev := range events {
		if ev.Op != "forget" {
			continue
		}
		raw, _ := os.ReadFile(s.eventsPath())
		if strings.Contains(string(raw), "报告先写结论") && ev.Item != nil {
			t.Fatal("forget event kept the body")
		}
	}
	var sawForget bool
	for _, ev := range events {
		if ev.Op == "forget" {
			sawForget = true
			if ev.Item != nil || ev.ID == "" || ev.Digest == "" {
				t.Fatalf("tombstone %+v", ev)
			}
		}
	}
	if !sawForget {
		t.Fatal("no tombstone")
	}
}

func TestMarkUsedLeavesTheLedgerBytes(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it := s.Write(Item{Kind: KindEpisodic, Text: "首页改版做完了", Source: "worker"})
	before, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !s.MarkUsed([]string{it.ID}) {
		t.Fatal("mark")
	}
	after, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("MarkUsed rewrote memory.json")
	}
	var used time.Time
	for _, item := range s.All() {
		if item.ID == it.ID {
			used = item.UsedAt
		}
	}
	if used.IsZero() {
		t.Fatal("usage was not kept in memory")
	}
}

func TestCorruptSnapshotReplaysWhenEventsExist(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	it := s.Write(Item{Kind: KindProfile, Text: "叫我阿杰", Source: "user"})
	if it.ID == "" {
		t.Fatal("write")
	}
	if err := os.WriteFile(s.Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Search("阿杰", "", 5)
	if len(got) != 1 || got[0].Text != "叫我阿杰" {
		t.Fatalf("%+v", got)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "memory.json.bad-*"))
	if len(matches) != 1 {
		t.Fatalf("bad snapshot %v", matches)
	}
}

func TestCorruptSnapshotWithoutEventsStays(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("expected an error")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "{" {
		t.Fatalf("file changed %q %v", b, err)
	}
}

func TestUnknownSchemaRefusesWrites(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "memory.schema"), []byte("9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	kept := again.Keep(Item{Kind: KindProfile, Text: "新的一句", Source: "user"}, "")
	if kept.Err == nil || kept.Item.ID != "" {
		t.Fatalf("%+v", kept)
	}
	_ = s
}

func TestLockFailureDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(blocker, "memory.json")
	kept := s.Keep(Item{Kind: KindProfile, Text: "不该写下", Source: "user"}, "")
	if kept.Err == nil {
		t.Fatal("expected a lock error")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.json")); err == nil && strings.Contains(string(b), "不该写下") {
		t.Fatal("wrote through a failed lock")
	}
}

func TestTwoStoresDoNotShareASeq(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.Write(Item{Kind: KindProfile, Text: "第一句", Source: "user"}).ID == "" {
		t.Fatal("a")
	}
	if b.Write(Item{Kind: KindProfile, Text: "第二句", Source: "user"}).ID == "" {
		t.Fatal("b")
	}
	events, err := a.readEvents()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, ev := range events {
		if seen[ev.Seq] {
			t.Fatalf("duplicate seq %d", ev.Seq)
		}
		seen[ev.Seq] = true
	}
	if len(a.All()) != 2 || len(b.Search("", "", 10)) != 2 {
		t.Fatalf("a %d b %d", len(a.All()), len(b.All()))
	}
}

func TestIndexMatchesTheScan(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.Write(Item{Kind: KindSemantic, Text: "代码注释用中文", Source: "user"})
	s.Write(Item{Kind: KindEpisodic, Text: "首页改版：标题换成新的", Source: "worker"})
	s.Write(Item{Kind: KindProject, Text: "helloworld shipping notes", Project: "yoyo", Source: "user"})
	docs := s.All()
	for _, q := range []string{"注释 中文", "hello", "首页 改版", "yoyo"} {
		scan := rank(docs, q, now, true, nil)
		indexed := rank(docs, q, now, true, buildLex(docs))
		if len(scan) != len(indexed) {
			t.Fatalf("%s len %d %d", q, len(scan), len(indexed))
		}
		for i := range scan {
			if scan[i].item.ID != indexed[i].item.ID || scan[i].score != indexed[i].score {
				t.Fatalf("%s [%d] scan %s %v index %s %v", q, i, scan[i].item.ID, scan[i].score, indexed[i].item.ID, indexed[i].score)
			}
		}
	}
	s.lexOn = false
	off := s.Search("注释", "", 5)
	s.lexOn = true
	on := s.Search("注释", "", 5)
	if len(off) != len(on) || off[0].ID != on[0].ID {
		t.Fatalf("off %+v on %+v", off, on)
	}
}

func TestParseSelectionRejectsInventedIDs(t *testing.T) {
	if _, ok := ParseSelection(`{"intent":"问问面试","ids":["m-real"]}`, []string{"m-real"}); !ok {
		t.Fatal("known id")
	}
	if _, ok := ParseSelection(`{"intent":"","ids":[]}`, []string{"m-real"}); !ok {
		t.Fatal("empty is valid")
	}
	if _, ok := ParseSelection(`{"intent":"编的","ids":["nope"]}`, []string{"m-real"}); ok {
		t.Fatal("invented id")
	}
	if _, ok := ParseSelection(`{"cards":[]}`, []string{"m-real"}); ok {
		t.Fatal("missing ids")
	}
}
