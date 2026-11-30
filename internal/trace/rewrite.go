// 本文件拥有按事件改写一个会话文件：丢掉指定的行，或把某几行改写成别的样子。
// 不拥有该丢哪些行（调用方决定）和关联数据的清理（app 层）。

package trace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Edit 是 Rewrite 里对一行的处理。
type Edit int

const (
	// Keep 原样保留这一行。
	Keep Edit = iota
	// Drop 丢掉这一行。
	Drop
	// Modify 用 fn 返回的事件替换这一行。
	Modify
)

// Rewrite 把每个事件交给 fn，丢掉 Drop 的，用返回值替换 Modify 的，其余原样留下，再整文件重写。
// 写到同目录的临时文件，Sync 之后改名覆盖，中途失败不会留下写了一半的会话。
// 没有任何一行被丢或被改时不碰文件。写完后丢掉旧索引和本进程的写入位置，重建索引：
// 另一个进程的 ForeignSince 看到文件变短或变了，会把位置挪到文件尾，不补发。
// 读不出的行（JSON 无效或超过单行上限）和 Replace 一样不会带进新文件。
// 返回丢了几行、改了几行。
func (s *Store) Rewrite(sessionID string, fn func(Event) (Event, Edit)) (dropped, modified int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	evs, err := s.readRangeLocked(sessionID, 0, 0)
	if err != nil || len(evs) == 0 {
		return 0, 0, err
	}
	kept := make([]Event, 0, len(evs))
	for _, ev := range evs {
		out, act := fn(ev)
		switch act {
		case Drop:
			dropped++
		case Modify:
			modified++
			kept = append(kept, out)
		default:
			kept = append(kept, ev)
		}
	}
	if dropped == 0 && modified == 0 {
		return 0, 0, nil
	}
	p := s.path(sessionID)
	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, 0, err
	}
	enc := json.NewEncoder(f)
	for i := range kept {
		ev := kept[i]
		ev.Seq = 0
		if ev.ItemKind == "" {
			ev.ItemKind = ItemKindOf(ev.Type)
		}
		if ev.TS.IsZero() {
			ev.TS = time.Now().UTC()
		}
		if err := enc.Encode(ev); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return 0, 0, err
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return 0, 0, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return 0, 0, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		_ = os.Remove(tmp)
		return 0, 0, err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return 0, 0, err
	}
	s.forgetLocalLocked(sessionID)
	s.dropIndexLocked(sessionID)
	s.mem[sessionID] = s.rebuildIndexLocked(sessionID)
	return dropped, modified, nil
}
