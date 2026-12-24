// ledger.go 记下 ACP 子进程：PID、启动时间和工单目录。正常结束删记录。启动时扫残留，主人已死且启动时间仍对得上才停。

package procgroup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Shenchangxin/yoyo/internal/localenv"
)

// Record 是一条还在跑的工人进程。Kids 是 KeepChildren 期间见过的子孙，工人退出后用来收掉改挂或离开作业的残留。
type Record struct {
	PID     int    `json:"pid"`
	Started int64  `json:"started"`
	Owner   int    `json:"owner"`
	Dir     string `json:"dir,omitempty"`
	Kids    []Kid  `json:"kids,omitempty"`
}

var (
	ledgerMu  sync.Mutex
	ledgerDir string
)

// SetLedger 指定账本目录，通常是 <YOYO_HOME>/buddies/.running。空串关掉记账。
func SetLedger(dir string) {
	ledgerMu.Lock()
	ledgerDir = strings.TrimSpace(dir)
	ledgerMu.Unlock()
}

func (p *Proc) noteStart() {
	if p == nil || p.Pid() <= 0 {
		return
	}
	dir := ""
	if p.cmd != nil {
		dir = p.cmd.Dir
	}
	p.started = startTime(p.Pid())
	writeRecord(Record{PID: p.Pid(), Started: p.started, Owner: os.Getpid(), Dir: dir})
}

func (p *Proc) writeKids(kids []Kid) {
	if p == nil || p.Pid() <= 0 || p.ledgerGone.Load() {
		return
	}
	dir := ""
	if p.cmd != nil {
		dir = p.cmd.Dir
	}
	started := p.started
	if started == 0 {
		started = startTime(p.Pid())
	}
	writeRecord(Record{PID: p.Pid(), Started: started, Owner: os.Getpid(), Dir: dir, Kids: kids})
}

func (p *Proc) noteStop() {
	if p == nil {
		return
	}
	p.ledgerGone.Store(true)
	removeRecord(p.Pid())
}

func writeRecord(rec Record) {
	dir := currentLedger()
	if dir == "" || rec.PID <= 0 {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	raw, err := json.Marshal(rec)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, strconv.Itoa(rec.PID)+".json"), raw, 0o600)
}

func removeRecord(pid int) {
	dir := currentLedger()
	if dir == "" || pid <= 0 {
		return
	}
	_ = os.Remove(filepath.Join(dir, strconv.Itoa(pid)+".json"))
}

func currentLedger() string {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	return ledgerDir
}

// Sweep 停掉主人已经不在、启动时间仍匹配的残留进程。对不上的记录留到下次，避免 PID 复用误杀。
func Sweep() {
	dir := currentLedger()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	self := os.Getpid()
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			continue
		}
		var rec Record
		if json.Unmarshal(raw, &rec) != nil || rec.PID <= 0 {
			continue
		}
		if rec.Owner == self || processAlive(rec.Owner) {
			continue
		}
		alive := processAlive(rec.PID)
		if alive && rec.Started != 0 && startTime(rec.PID) != rec.Started {
			continue
		}
		killLeftover(rec)
		_ = os.Remove(filepath.Join(dir, ent.Name()))
	}
}

// killLeftover 停掉残留工人和它的子孙，留下正在听端口的进程。工人停下不杀本地服务。
func killLeftover(rec Record) {
	spare := localenv.ListenPIDs()
	for _, kid := range descendants(rec.PID) {
		if spare[kid] {
			continue
		}
		killPID(kid)
	}
	reapKids(rec.Kids, spare)
	if spare[rec.PID] {
		return
	}
	if processAlive(rec.PID) {
		killPID(rec.PID)
	}
}

// Records 返回账本里还记着的工人。调用方自己判断进程是否还活着。
func Records() []Record {
	dir := currentLedger()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Record
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			continue
		}
		var rec Record
		if json.Unmarshal(raw, &rec) != nil || rec.PID <= 0 {
			continue
		}
		out = append(out, rec)
	}
	return out
}

// DirHeld 在账本里还有活着的进程占用 dir 时为真。
func DirHeld(dir string) bool {
	dir = strings.TrimSpace(dir)
	led := currentLedger()
	if dir == "" || led == "" {
		return false
	}
	entries, err := os.ReadDir(led)
	if err != nil {
		return false
	}
	want := filepath.Clean(dir)
	for _, ent := range entries {
		raw, err := os.ReadFile(filepath.Join(led, ent.Name()))
		if err != nil {
			continue
		}
		var rec Record
		if json.Unmarshal(raw, &rec) != nil {
			continue
		}
		if filepath.Clean(rec.Dir) == want && processAlive(rec.PID) {
			return true
		}
	}
	return false
}

// WaitFree 短重试等到 dir 不再被账本里的进程占用。超时返回假。
func WaitFree(dir string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if !DirHeld(dir) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}
