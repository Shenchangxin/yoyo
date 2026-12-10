package memory

import (
	"bytes"
	"encoding/json"
	"os"
	"time"

	"github.com/Shenchangxin/yoyo/internal/lease"
)

// fileStamp 是上次读到或写下时 memory.json 的修改时间和长度。
type fileStamp struct {
	mod  time.Time
	size int64
}

// begin 拿到 memory.json 的跨进程锁并重读文件，返回放开锁的函数。调用方持有 s.mu。
// 锁拿不到或快照读不出来时，s.lockErr 记下原因，调用方不要继续写。
// 桌面和 yoyo daemon 同时开着一个 home 时，两边都会记下记忆：先重读再改，谁也不盖掉对方刚记下的。
func (s *Store) begin() func() {
	unlock, err := lease.Lock(s.path + ".lock")
	s.lockErr = err
	if err != nil {
		return unlock
	}
	if err := s.reloadLocked(true); err != nil {
		s.lockErr = err
		return unlock
	}
	s.applyStatsLocked()
	if events, err := s.readEvents(); err != nil {
		s.lockErr = err
	} else if len(events) > 0 {
		s.seq = events[len(events)-1].Seq
	}
	return unlock
}

// syncLocked 在文件被别的进程改过时重读。读的路径用它，不拿文件锁：文件是整份换掉的，读到的总是完整的一份。
func (s *Store) syncLocked() {
	_ = s.reloadLocked(false)
	s.applyStatsLocked()
}

func (s *Store) reloadLocked(force bool) error {
	st, err := os.Stat(s.path)
	if err != nil {
		return nil
	}
	stamp := fileStamp{mod: st.ModTime(), size: st.Size()}
	if !force && stamp == s.stamp {
		return nil
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		if force {
			return err
		}
		return nil
	}
	if len(bytes.TrimSpace(b)) == 0 {
		s.items = nil
		s.stamp = stamp
		s.lex = nil
		return nil
	}
	var items []Item
	if err := json.Unmarshal(b, &items); err != nil {
		if force {
			return errCorrupt
		}
		return nil
	}
	s.items = items
	s.stamp = stamp
	s.lex = nil
	return nil
}

// markLocked 记下刚写下的文件的样子，自己写的不再当成别人改的去重读。
func (s *Store) markLocked() {
	if st, err := os.Stat(s.path); err == nil {
		s.stamp = fileStamp{mod: st.ModTime(), size: st.Size()}
	}
}
