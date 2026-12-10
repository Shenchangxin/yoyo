package memory

import (
	"strings"
	"testing"
	"time"
)

func TestProbeExpiredPlanLeavesThePortrait(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.Write(Item{Kind: KindProfile, Text: "明天去上海出差", Source: "User confirmed in chat"})
	s.now = func() time.Time { return now.AddDate(0, 0, 3) }
	later := s.now()
	if strings.Contains(s.ProfilePin(0), "上海") || strings.Contains(s.OperatorPin(0), "上海") {
		t.Fatal("expired plan stayed in the portrait")
	}
	got := s.Recall("还记得上海出差吗", 3)
	if len(got) != 1 || !Expired(got[0], later) {
		t.Fatalf("%+v", got)
	}
}

func TestProbeParaphraseStaysInTheWorkerPin(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it := s.Write(Item{Kind: KindSemantic, Text: "代码注释用中文", Source: "user"})
	s.Write(Item{Kind: KindEpisodic, Text: "注释改成了中文", Source: "worker"})
	pin := s.OperatorPin(0)
	if !strings.Contains(pin, "代码注释用中文") || !strings.Contains(pin, "["+it.ID+"]") {
		t.Fatalf("pin %q", pin)
	}
	got := s.Recall("开始吧\n把这段注释改成中文", 3)
	if len(got) == 0 || !strings.Contains(got[0].Text, "注释") {
		t.Fatalf("goal did not recall %+v", got)
	}
}

func TestProbeInferredStaysOutOfTheWorkerPin(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Write(Item{Kind: KindSemantic, Text: "提交前跑一遍测试", Source: "Inferred in chat"})
	if strings.Contains(s.OperatorPin(0), "测试") {
		t.Fatal("worker saw an unconfirmed note")
	}
	profile := s.ProfilePin(0)
	if !strings.Contains(profile, "Noted") || !strings.Contains(profile, "测试") {
		t.Fatalf("profile %q", profile)
	}
}

func TestProbeForgetLeavesEveryReadPath(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it := s.Write(Item{Kind: KindSemantic, Text: "周报周五发", Source: "user"})
	if ok, err := s.Forget(it.ID); err != nil || !ok {
		t.Fatal(err)
	}
	if strings.Contains(s.ProfilePin(0), "周五") || strings.Contains(s.OperatorPin(0), "周五") || len(s.Search("周五", "", 5)) != 0 || len(s.Recall("周五的周报", 3)) != 0 {
		t.Fatal("forgotten text is still visible")
	}
	if ok, err := s.Forget("machine:host"); err != nil || ok {
		t.Fatal("machine forget should be refused")
	}
	if !s.FileMachine([]MachineFact{{ID: "machine:host", Kind: "profile", Project: "device", Text: "DESK-9"}}) {
		t.Fatal("census")
	}
	if ok, err := s.Forget("machine:host"); err != nil || ok {
		t.Fatal("machine item must stay")
	}
	if len(s.Search("DESK-9", "", 5)) != 1 {
		t.Fatal("census line disappeared")
	}
}
