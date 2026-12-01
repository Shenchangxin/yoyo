package desktop

import (
	"sync"
	"testing"
	"unicode/utf8"

	"strings"
)

// TestCaptionLiftGivesBackWhatCaptionTook 字幕撑高窗口时被顶上去的距离，在字幕合上时要还回去，且只还一次。
func TestCaptionLiftGivesBackWhatCaptionTook(t *testing.T) {
	s := &Service{}
	s.captionLiftNote(500, 440, true)
	if got := s.captionLiftBack(440, true); got != 440 {
		t.Fatalf("字幕开着时不该还位置: got %d", got)
	}
	if got := s.captionLiftBack(440, false); got != 500 {
		t.Fatalf("字幕合上要回到 500: got %d", got)
	}
	if got := s.captionLiftBack(440, false); got != 440 {
		t.Fatalf("只能还一次: got %d", got)
	}
}

// TestCaptionLiftAccumulatesAndIgnoresClosed 字幕分两步长高时累加；字幕没开或没被顶上去时不记。
func TestCaptionLiftAccumulatesAndIgnoresClosed(t *testing.T) {
	s := &Service{}
	s.captionLiftNote(500, 470, true)
	s.captionLiftNote(470, 440, true)
	s.captionLiftNote(440, 440, true)
	s.captionLiftNote(440, 300, false)
	if got := s.captionLiftBack(440, false); got != 500 {
		t.Fatalf("累计 60 后应回到 500: got %d", got)
	}
}

// TestCompanionPulseTitleClipsToolName 工具名很长时标题也要截到 42 个字加省略号。
func TestCompanionPulseTitleClipsToolName(t *testing.T) {
	long := strings.Repeat("工", 60)
	got := companionPulseTitle("loading", "tool_call", "working", "", long, "")
	if n := utf8.RuneCountInString(got); n > 43 {
		t.Fatalf("标题没有截断: %d 个字", n)
	}
}

// TestCompanionWinConcurrent 多个协程同时读写窗口字段时，在 -race 下不应报竞争。
func TestCompanionWinConcurrent(t *testing.T) {
	s := &Service{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = s.companionWin()
				s.setCompanion(nil)
				_ = s.takeCompanion()
				s.clearCompanionIf(nil)
			}
		}()
	}
	wg.Wait()
}
