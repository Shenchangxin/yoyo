// stats.go 把「用到了」单独放在 memory.stats.json。
// MarkUsed 只改这个文件，不重写 memory.json。排序仍读这份使用时间。

package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type statsFile struct {
	Used map[string]time.Time `json:"used"`
}

func (s *Store) statsPath() string {
	return filepath.Join(s.directory(), "memory.stats.json")
}

func (s *Store) loadStats() {
	s.stats = map[string]time.Time{}
	b, err := os.ReadFile(s.statsPath())
	if err != nil {
		return
	}
	var body statsFile
	if json.Unmarshal(b, &body) != nil || body.Used == nil {
		return
	}
	s.stats = body.Used
}

func (s *Store) applyStatsLocked() {
	if st, err := os.Stat(s.statsPath()); err != nil {
		if s.stats == nil {
			s.stats = map[string]time.Time{}
		}
	} else {
		stamp := fileStamp{mod: st.ModTime(), size: st.Size()}
		if s.stats == nil || stamp != s.statsStamp {
			s.loadStats()
			s.statsStamp = stamp
		}
	}
	for i := range s.items {
		if at, ok := s.stats[s.items[i].ID]; ok && !at.IsZero() {
			s.items[i].UsedAt = at
		}
	}
}

func (s *Store) rememberUsage(id string, at time.Time) {
	if s.stats == nil {
		s.stats = map[string]time.Time{}
	}
	if id == "" || at.IsZero() {
		return
	}
	s.stats[id] = at
}

func (s *Store) saveStats() error {
	if s.stats == nil {
		s.stats = map[string]time.Time{}
	}
	for _, it := range s.items {
		if !it.UsedAt.IsZero() && it.ID != "" {
			if prev, ok := s.stats[it.ID]; !ok || it.UsedAt.After(prev) {
				s.stats[it.ID] = it.UsedAt
			}
		}
	}
	b, err := json.MarshalIndent(statsFile{Used: s.stats}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.statsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.statsPath()); err != nil {
		return err
	}
	if st, err := os.Stat(s.statsPath()); err == nil {
		s.statsStamp = fileStamp{mod: st.ModTime(), size: st.Size()}
	}
	return nil
}
