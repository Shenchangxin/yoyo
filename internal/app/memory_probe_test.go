package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/initiative"
	"github.com/Shenchangxin/yoyo/internal/memory"
)

func TestMutedMemoryStaysOutOfBriefPoiAndReach(t *testing.T) {
	mem, err := memory.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it := mem.Write(memory.Item{Kind: memory.KindSemantic, Text: "代码注释用中文", Source: "user"})
	if !mem.SetMuted(it.ID, true) {
		t.Fatal("mute")
	}
	host := &deskHost{app: &App{Memory: mem}}
	if strings.Contains(host.briefMaterial("morning", time.Now()).b.String(), "代码注释用中文") {
		t.Fatal("brief kept a muted item")
	}
	obs, _ := host.poiObservations()
	for _, item := range obs {
		if strings.Contains(item.Name, "代码注释") {
			t.Fatal("poi kept a muted item")
		}
	}
	for _, line := range host.reachLines() {
		if strings.Contains(line, "代码注释") {
			t.Fatal("reach kept a muted item")
		}
	}
	visible := mem.Write(memory.Item{Kind: memory.KindSemantic, Text: "周报周五发", Source: "user"})
	if !strings.Contains(host.briefMaterial("morning", time.Now()).b.String(), "周报周五发") {
		t.Fatal("a live preference should be in the brief")
	}
	if ok, err := mem.Forget(visible.ID); err != nil || !ok {
		t.Fatal(err)
	}
	if strings.Contains(host.briefMaterial("morning", time.Now()).b.String(), "周报周五发") {
		t.Fatal("brief kept a forgotten item")
	}
	obs, _ = host.poiObservations()
	for _, item := range obs {
		if strings.Contains(item.Name, "周报周五发") {
			t.Fatal("poi kept a forgotten item")
		}
	}
	for _, line := range host.reachLines() {
		if strings.Contains(line, "周报周五发") {
			t.Fatal("reach kept a forgotten item")
		}
	}
}

func TestSpeakFactCarriesTheMemoryID(t *testing.T) {
	mem, err := memory.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it := mem.Write(memory.Item{Kind: memory.KindSemantic, Text: "代码注释用中文", Source: "user"})
	facts := tagMemoryIDs([]initiative.Fact{{Name: "代码注释用中文", Class: "poi"}}, mem)
	if facts[0].MemoryID != it.ID {
		t.Fatalf("%+v", facts[0])
	}
}

func TestMorningBriefKeepsTheLivePlanOnly(t *testing.T) {
	mem, err := memory.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	live := mem.Write(memory.Item{Kind: memory.KindProfile, Text: "周五要做演示", Source: "user", ValidUntil: "2099-06-01"})
	mem.Write(memory.Item{Kind: memory.KindProfile, Text: "去年的出差已经结束", Source: "user", ValidUntil: "2000-01-01"})
	quiet := mem.Write(memory.Item{Kind: memory.KindSemantic, Text: "代码注释用英文", Source: "user"})
	if !mem.SetMuted(quiet.ID, true) {
		t.Fatal("mute")
	}
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.Local)
	material := (&deskHost{app: &App{Memory: mem}}).briefMaterial("morning", now)
	packet := material.b.String()
	if !strings.Contains(packet, "周五要做演示") || strings.Contains(packet, "去年的出差") || strings.Contains(packet, "代码注释用英文") {
		t.Fatalf("packet %s", packet)
	}
	var mark string
	for id, ref := range material.refs {
		if ref.Target == live.ID {
			mark = id
		}
	}
	if mark == "" || !strings.Contains(packet, "["+mark+"]") {
		t.Fatal("the live plan has no citation")
	}
}

func TestBriefSelectionKeepsOnlyChosenLines(t *testing.T) {
	packet := "偏好 [m1] 代码注释用中文\n偏好 [m2] 周报周五发\n工单 t1 写周报\n"
	material := &briefMaterial{refs: map[string]BriefRef{
		"m1": {ID: "m1", Kind: "memory", Target: "id-zh", Label: "代码注释用中文"},
		"m2": {ID: "m2", Kind: "memory", Target: "id-fri", Label: "周报周五发"},
		"t1": {ID: "t1", Kind: "ticket", Label: "写周报"},
	}}
	got, refs := applyBriefSelection(packet, material, memory.Selection{Intent: "用写法", IDs: []string{"id-zh"}})
	if strings.Contains(got, "周报周五发") || !strings.Contains(got, "代码注释用中文") || !strings.Contains(got, "写周报") || !strings.Contains(got, "id-zh") {
		t.Fatalf("%s", got)
	}
	if _, ok := refs["m2"]; ok {
		t.Fatal("unselected memory stayed addressable")
	}
	raw := []BriefCard{{Refs: []BriefRef{{ID: "m2"}, {ID: "nope"}}}}
	if briefRefsGrounded(raw, refs) {
		t.Fatal("an invented id must fail the probe")
	}
	if kept := groundRefs(raw, refs); len(kept[0].Refs) != 0 {
		t.Fatalf("invented refs stayed %+v", kept[0].Refs)
	}
}

func TestBriefSelectionDropsInventedIDs(t *testing.T) {
	if _, ok := memory.ParseSelection(`{"intent":"提一句","ids":["not-real"]}`, []string{"m1"}); ok {
		t.Fatal("invented id was accepted")
	}
	packet := "偏好 [m1] 代码注释用中文\n工单 t1 写周报\n"
	got := withoutMemoryLines(packet)
	if strings.Contains(got, "代码注释") || !strings.Contains(got, "写周报") {
		t.Fatalf("%q", got)
	}
}
