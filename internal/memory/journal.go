// journal.go 拥有记忆的事件日志、schema 版本和快照重放。
// memory.json 仍是人能打开的数组，是读模型。memory.events.jsonl 是重放依据。
// 忘掉只记编号和正文摘要，不把正文再写进日志。不认识的 schema 拒绝写入。

package memory

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/lease"
)

const schemaVersion = 1

var (
	errSchema  = errors.New("memory schema is not this version")
	errCorrupt = errors.New("memory.json is corrupt")
)

// journalEvent 是一次已经落盘的变更。forget 没有 Item。baseline 和 absorb 带整份条目。
type journalEvent struct {
	Seq    int64    `json:"seq"`
	Schema int      `json:"schema"`
	At     string   `json:"at"`
	Op     string   `json:"op"`
	ID     string   `json:"id,omitempty"`
	Digest string   `json:"digest,omitempty"`
	Action string   `json:"action,omitempty"`
	Drop   string   `json:"drop,omitempty"`
	Drops  []string `json:"drops,omitempty"`
	Hash   string   `json:"hash,omitempty"`
	Item   *Item    `json:"item,omitempty"`
	Items  []Item   `json:"items,omitempty"`
}

func (s *Store) eventsPath() string {
	return filepath.Join(s.directory(), "memory.events.jsonl")
}

func (s *Store) schemaPath() string {
	return filepath.Join(s.directory(), "memory.schema")
}

func (s *Store) directory() string {
	if s.dir != "" {
		return s.dir
	}
	return filepath.Dir(s.path)
}

// boot 打开已有的账本。旧文件没有事件时记一条 baseline，不改写 memory.json。
// 快照损坏时：有事件就改名后重放，没有事件就留下原文件并返回错误。
func (s *Store) boot() error {
	unlock, err := s.lockFile()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.readSchema(); err != nil {
		return err
	}
	raw, err := os.ReadFile(s.path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return err
	}
	if !missing && len(bytes.TrimSpace(raw)) > 0 {
		if json.Unmarshal(raw, &s.items) != nil {
			return s.recoverCorrupt()
		}
		s.markLocked()
	}
	s.loadStats()
	s.applyStatsLocked()
	events, err := s.readEvents()
	if err != nil {
		return err
	}
	if len(events) == 0 && !missing && len(bytes.TrimSpace(raw)) > 0 {
		if err := s.writeBaseline(raw); err != nil {
			return err
		}
	} else if len(events) > 0 {
		if err := s.reconcile(events); err != nil {
			return err
		}
	}
	s.rebuildIndex()
	return nil
}

func (s *Store) lockFile() (func(), error) {
	return lease.Lock(s.path + ".lock")
}

// readSchema 读 memory.schema。文件不存在时用当前版本，还不写盘。
func (s *Store) readSchema() error {
	b, err := os.ReadFile(s.schemaPath())
	if os.IsNotExist(err) {
		if s.schema == 0 {
			s.schema = schemaVersion
		}
		return nil
	}
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	s.schema = n
	return nil
}

func (s *Store) writable() error {
	if s.lockErr != nil {
		return s.lockErr
	}
	if err := s.readSchema(); err != nil {
		return err
	}
	if s.schema != schemaVersion {
		return errSchema
	}
	return nil
}

func (s *Store) recoverCorrupt() error {
	events, err := s.readEvents()
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return errCorrupt
	}
	if err := s.quarantine("bad"); err != nil {
		return err
	}
	replayed, err := replay(events)
	if err != nil {
		return err
	}
	s.items = replayed
	s.seq = events[len(events)-1].Seq
	s.applyStatsLocked()
	if err := s.flush(); err != nil {
		return err
	}
	return nil
}

func (s *Store) reconcile(events []journalEvent) error {
	replayed, err := replay(events)
	if err != nil {
		return err
	}
	s.seq = events[len(events)-1].Seq
	if sameLedger(replayed, s.items) {
		return nil
	}
	if err := s.quarantine("conflict"); err != nil {
		return err
	}
	s.items = replayed
	s.applyStatsLocked()
	return s.flush()
}

func (s *Store) quarantine(kind string) error {
	if _, err := os.Stat(s.path); err != nil {
		return nil
	}
	dest := s.path + "." + kind + "-" + s.clock().UTC().Format("20060102T150405.000000000Z")
	return os.Rename(s.path, dest)
}

func (s *Store) writeBaseline(raw []byte) error {
	sum := sha256.Sum256(raw)
	ev := s.blankEvent("baseline", "")
	ev.Hash = hex.EncodeToString(sum[:])
	ev.Items = ledgerItems(s.items)
	rewind, err := s.appendEvent(ev)
	if err != nil {
		return err
	}
	_ = rewind
	return nil
}

// persist 先追加事件并 fsync，再写快照。快照失败就截回事件，调用方负责把内存条目退回去。
func (s *Store) persist(op, id, before, action, drop string) error {
	return s.persistGone(op, id, before, action, drop, nil)
}

func (s *Store) persistGone(op, id, before, action, drop string, extra []string) error {
	if err := s.writable(); err != nil {
		return err
	}
	ev := s.blankEvent(op, id)
	ev.Action = action
	ev.Drop = drop
	ev.Drops = extra
	if before != "" {
		ev.Digest = textDigest(before)
	}
	switch op {
	case "forget":
	case "absorb":
		ev.Items = ledgerItems(s.items)
	case "machine_file":
		ev.Items = machineLedger(s.items)
	default:
		if i := s.index(id); i >= 0 {
			cp := ledgerItem(s.items[i])
			ev.Item = &cp
		}
	}
	rewind, err := s.appendEvent(ev)
	if err != nil {
		return err
	}
	if err := s.flush(); err != nil {
		rewind()
		s.seq = ev.Seq - 1
		return err
	}
	s.noteIndex(op, id, drop)
	return nil
}

func (s *Store) blankEvent(op, id string) journalEvent {
	return journalEvent{
		Seq:    s.seq + 1,
		Schema: schemaVersion,
		At:     s.clock().UTC().Format(time.RFC3339Nano),
		Op:     op,
		ID:     id,
	}
}

func (s *Store) appendEvent(ev journalEvent) (func(), error) {
	if err := s.ensureSchemaFile(); err != nil {
		return func() {}, err
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return func() {}, err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(s.eventsPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return func() {}, err
	}
	off, err := f.Seek(0, 2)
	if err != nil {
		_ = f.Close()
		return func() {}, err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return func() {}, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return func() {}, err
	}
	if err := f.Close(); err != nil {
		return func() {}, err
	}
	s.seq = ev.Seq
	path := s.eventsPath()
	return func() {
		_ = os.Truncate(path, off)
	}, nil
}

func (s *Store) ensureSchemaFile() error {
	path := s.schemaPath()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return os.WriteFile(path, []byte(strconv.Itoa(schemaVersion)+"\n"), 0o600)
}

func (s *Store) readEvents() ([]journalEvent, error) {
	f, err := os.Open(s.eventsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []journalEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev journalEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, sc.Err()
}

func replay(events []journalEvent) ([]Item, error) {
	var items []Item
	for _, ev := range events {
		switch ev.Op {
		case "baseline", "absorb":
			items = ledgerItems(ev.Items)
		case "forget":
			items = dropID(items, ev.ID)
		case "machine_file":
			items = dropMachine(items)
			items = append(items, ledgerItems(ev.Items)...)
		case "settle":
			if ev.Item != nil {
				items = upsertItem(items, *ev.Item)
			}
			items = dropID(items, ev.Drop)
		default:
			if ev.Item != nil {
				items = upsertItem(items, *ev.Item)
			}
			items = dropID(items, ev.Drop)
			for _, id := range ev.Drops {
				items = dropID(items, id)
			}
		}
	}
	return items, nil
}

func dropID(items []Item, id string) []Item {
	if id == "" {
		return items
	}
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

func dropMachine(items []Item) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if !strings.HasPrefix(it.ID, "machine:") {
			out = append(out, it)
		}
	}
	return out
}

func upsertItem(items []Item, it Item) []Item {
	it = ledgerItem(it)
	for i := range items {
		if items[i].ID == it.ID {
			items[i] = it
			return items
		}
	}
	return append(items, it)
}

func ledgerItems(items []Item) []Item {
	out := make([]Item, len(items))
	for i, it := range items {
		out[i] = ledgerItem(it)
	}
	return out
}

func ledgerItem(it Item) Item {
	it.UsedAt = time.Time{}
	it.Back = false
	if it.History != nil {
		it.History = append([]Revision(nil), it.History...)
	}
	return it
}

func machineLedger(items []Item) []Item {
	var out []Item
	for _, it := range items {
		if strings.HasPrefix(it.ID, "machine:") {
			out = append(out, ledgerItem(it))
		}
	}
	return out
}

func cloneItems(items []Item) []Item {
	out := make([]Item, len(items))
	for i, it := range items {
		out[i] = it
		if it.History != nil {
			out[i].History = append([]Revision(nil), it.History...)
		}
	}
	return out
}

func sameLedger(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameLedgerItem(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameLedgerItem(a, b Item) bool {
	a.UsedAt, b.UsedAt = time.Time{}, time.Time{}
	a.Back, b.Back = false, false
	if a.ID != b.ID || a.Kind != b.Kind || a.Text != b.Text || a.Project != b.Project || a.ValidUntil != b.ValidUntil || a.Seen != b.Seen || a.Origin != b.Origin || a.Staging != b.Staging || a.Muted != b.Muted || a.Source != b.Source || a.State != b.State || a.Evidence != b.Evidence || a.When != b.When {
		return false
	}
	if !a.CreatedAt.Equal(b.CreatedAt) || !a.UpdatedAt.Equal(b.UpdatedAt) {
		return false
	}
	if len(a.History) != len(b.History) {
		return false
	}
	for i := range a.History {
		if a.History[i].Text != b.History[i].Text || a.History[i].Source != b.History[i].Source || !a.History[i].At.Equal(b.History[i].At) {
			return false
		}
	}
	return true
}

func textDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}
