// companion_state.go 拥有宠物窗口句柄的加锁读写、字幕撑开后位置的回落、工作区缓存，以及光标监听的节奏常量。不创建窗口，也不调用系统 API。companion.go 通过这里的函数取窗口。

package desktop

import (
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// companionWatchBusy 是宠物可见时光标监听的间隔。
	companionWatchBusy = 8 * time.Millisecond
	// companionWatchIdle 是宠物没有窗口或不可见时的间隔，只用来等它回来。
	companionWatchIdle = 150 * time.Millisecond
	// companionCursorPushGap 是两次把光标推给页面的最短间隔，约 60Hz，眼睛跟随看不出差别。
	companionCursorPushGap = 16 * time.Millisecond
	// companionScreenTTL 是屏幕工作区缓存的有效期。显示器变化最迟这么久后被看到。
	companionScreenTTL = 2 * time.Second
	// companionPinEvery 是空闲时每隔多少拍把位置夹回工作区，8 毫秒一拍约 256 毫秒一次。
	companionPinEvery = 32
)

var (
	workBoxMu sync.Mutex
	workBoxes []hitBox
	workBoxAt time.Time
)

// companionWorkBoxes 返回每块屏幕的工作区，带两秒缓存。光标监听每秒要夹几十次位置，每次都向系统要一遍屏幕列表太贵。取不到时不缓存。
func companionWorkBoxes() []hitBox {
	workBoxMu.Lock()
	defer workBoxMu.Unlock()
	if workBoxes != nil && time.Since(workBoxAt) < companionScreenTTL {
		return workBoxes
	}
	live := companionWorkBoxesLive()
	if live != nil {
		workBoxes, workBoxAt = live, time.Now()
	}
	return live
}

// companionWin 在读锁下取出宠物窗口。没有窗口时返回 nil。光标监听、整形协程、界面线程和关闭钩子都走这里，不再直接读字段。
func (s *Service) companionWin() application.Window {
	s.companionMu.RLock()
	defer s.companionMu.RUnlock()
	return s.companion
}

// setCompanion 在写锁下换上新的宠物窗口。
// win 写入 companion。
func (s *Service) setCompanion(win application.Window) {
	s.companionMu.Lock()
	s.companion = win
	s.companionMu.Unlock()
}

// takeCompanion 在写锁下取走宠物窗口并清空字段，返回取走的窗口。
func (s *Service) takeCompanion() application.Window {
	s.companionMu.Lock()
	win := s.companion
	s.companion = nil
	s.companionMu.Unlock()
	return win
}

// clearCompanionIf 只在字段还是 win 时清空。窗口关闭钩子用它，避免把已经换上的新窗口清掉。
// win 与当前字段相同才清空。
func (s *Service) clearCompanionIf(win application.Window) {
	s.companionMu.Lock()
	if s.companion == win {
		s.companion = nil
	}
	s.companionMu.Unlock()
}

// captionLiftBack 在字幕合上时，把字幕撑开期间被顶上去的那段还给 y，让宠物回到原来的位置。字幕开着时原样返回 y。
// y 是窗口当前的纵坐标。on 为真表示字幕开着。
func (s *Service) captionLiftBack(y int, on bool) int {
	if on {
		return y
	}
	if lift := int(s.companionLift.Swap(0)); lift > 0 {
		return y + lift
	}
	return y
}

// captionLiftNote 在字幕开着、窗口因为变高被夹到更靠上的位置时，记下又被顶上去多少，供字幕合上时还回去。
// y 是夹之前的纵坐标，ny 是夹之后的。on 为真才记。
func (s *Service) captionLiftNote(y, ny int, on bool) {
	if on && ny < y {
		s.companionLift.Add(int32(y - ny))
	}
}
