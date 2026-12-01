// companion_persist.go 拥有桌宠位置和收起状态的落盘：home 目录下的 companion.json。
// 位置只在人拖过之后才记，没拖过就一直跟着默认的右下角走；拖动时按 800 毫秒去抖，不会每一拍都写盘。
// 不拥有窗口本身，也不碰 Config：这两项是窗口状态，不是设置，不走配置补丁和 RPC。

package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Shenchangxin/yoyo/internal/winsize"
)

// companionSaveDelay 是位置变化之后等多久再写盘。拖动过程中每次变化都会把计时推后。
const companionSaveDelay = 800 * time.Millisecond

// companionState 是落盘的内容。X、Y 是宠物空闲形态下窗口的左上角；Placed 为假表示没被人拖过，用默认位置。
// Hidden 为真表示上次是人把宠物收起的，下次启动保持收起。
type companionState struct {
	X      int  `json:"x"`
	Y      int  `json:"y"`
	Placed bool `json:"placed,omitempty"`
	Hidden bool `json:"hidden,omitempty"`
}

// companionPersistence 是挂在 Service 上的内存副本和去抖计时器。第一次用到时才从文件读。
type companionPersistence struct {
	mu            sync.Mutex
	st            companionState
	loaded        bool
	timer         *time.Timer
	hiddenApplied atomic.Bool
}

// companionStatePath 和主窗口的 window.json 放在同一个目录。取不到目录时返回空串，此时不落盘。
func companionStatePath(svc *Service) string {
	p := windowStatePath(svc)
	if p == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "companion.json")
}

// readCompanionState 读文件。文件不存在或内容坏了都返回零值，等于没有记录。
func readCompanionState(path string) companionState {
	var st companionState
	if path == "" {
		return st
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return st
	}
	if json.Unmarshal(b, &st) != nil {
		return companionState{}
	}
	return st
}

// writeCompanionState 先写临时文件再改名，读的人不会看到写到一半的内容。path 为空时什么都不做。
func writeCompanionState(path string, st companionState) error {
	if path == "" {
		return nil
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// companionRestorePos 判断记下的位置还能不能用：没拖过、藏起来的哨兵坐标、整块落在现有屏幕之外（比如拔掉了那块显示器）都不用。
// 能用时再夹进最近的工作区，返回夹过的坐标。
func companionRestorePos(st companionState, boxes []hitBox, vx, vy, vw, vh int) (int, int, bool) {
	if !st.Placed || winsize.HiddenSentinel(st.X, st.Y) {
		return 0, 0, false
	}
	if winsize.LostOffscreen(st.X, st.Y, companionW, companionIdleH, vx, vy, vw, vh) {
		return 0, 0, false
	}
	x, y := clampCompanionTo(st.X, st.Y, companionW, companionIdleH, companionPad, boxes, vx, vy, vw, vh)
	return x, y, true
}

// stateLocked 返回内存副本，第一次调用时从文件读。调用方要持有 mu。
func (s *Service) companionStateLocked() *companionState {
	p := &s.companionStore
	if !p.loaded {
		p.st = readCompanionState(companionStatePath(s))
		p.loaded = true
	}
	return &p.st
}

// savedCompanion 返回记下的状态副本。
func (s *Service) savedCompanion() companionState {
	p := &s.companionStore
	p.mu.Lock()
	defer p.mu.Unlock()
	return *s.companionStateLocked()
}

// companionStart 是新建宠物窗口时的起点：记过位置且还在屏幕上就用它，否则回到默认的右下角。
func (s *Service) companionStart() (int, int) {
	vx, vy, vw, vh := virtualScreen()
	if x, y, ok := companionRestorePos(s.savedCompanion(), companionWorkBoxes(), vx, vy, vw, vh); ok {
		return x, y
	}
	return companionOrigin()
}

// noteCompanionPos 记下人拖到的新位置，去抖后写盘。通话中的窗口是通话尺寸、藏起来的哨兵坐标都不记。
// 字幕撑开时窗口可能被顶上去，把顶上去的那段加回来，记的始终是空闲形态下的位置。位置没变不重复写。
func (s *Service) noteCompanionPos(x, y int) {
	if s == nil || s.companionCall.Load() || winsize.HiddenSentinel(x, y) {
		return
	}
	if s.companionCaption.Load() {
		y += int(s.companionLift.Load())
	}
	p := &s.companionStore
	p.mu.Lock()
	defer p.mu.Unlock()
	st := s.companionStateLocked()
	if st.Placed && st.X == x && st.Y == y {
		return
	}
	st.X, st.Y, st.Placed = x, y, true
	if p.timer == nil {
		p.timer = time.AfterFunc(companionSaveDelay, s.flushCompanionState)
	} else {
		p.timer.Reset(companionSaveDelay)
	}
}

// flushCompanionState 立刻把内存副本写盘，并撤掉还没到点的计时。
func (s *Service) flushCompanionState() {
	p := &s.companionStore
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
	}
	if !p.loaded {
		return
	}
	_ = writeCompanionState(companionStatePath(s), p.st)
}

// setCompanionHidden 记下人把宠物收起或叫回来。状态没变不写；变了立刻写，同时带上还没写出去的位置。
func (s *Service) setCompanionHidden(hidden bool) {
	if s == nil {
		return
	}
	p := &s.companionStore
	// 人已经明确收起或叫回过，启动时的恢复就不该再覆盖这个决定。
	p.hiddenApplied.Store(true)
	p.mu.Lock()
	defer p.mu.Unlock()
	st := s.companionStateLocked()
	if st.Hidden == hidden {
		return
	}
	st.Hidden = hidden
	_ = writeCompanionState(companionStatePath(s), *st)
}

// clearCompanionPos 忘掉记下的位置，下次回到默认的右下角。人点「重置位置」时用。
func (s *Service) clearCompanionPos() {
	if s == nil {
		return
	}
	p := &s.companionStore
	p.mu.Lock()
	defer p.mu.Unlock()
	st := s.companionStateLocked()
	if !st.Placed && st.X == 0 && st.Y == 0 {
		return
	}
	st.X, st.Y, st.Placed = 0, 0, false
	_ = writeCompanionState(companionStatePath(s), *st)
}

// restoreCompanionHidden 在启动后第一次同步宠物前调用一次：上次是人收起的，这次就保持收起。
func (s *Service) restoreCompanionHidden() {
	if s == nil || !s.companionStore.hiddenApplied.CompareAndSwap(false, true) {
		return
	}
	if s.savedCompanion().Hidden {
		s.companionDismissed.Store(true)
	}
}
