// lineage.go 在 KeepChildren 工人活着时记下子孙 PID 和启动时间。
// 工人退出后 Unix 上子孙会改挂到 init，Windows 上子孙会离开作业；停下时按这份名单收掉非监听残留。

package procgroup

import "time"

// Kid 是账本里记下的一个子孙。
type Kid struct {
	PID     int   `json:"pid"`
	Started int64 `json:"started"`
}

func (p *Proc) trackLineage() {
	p.noteLineage()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-p.trackStop:
			return
		case <-tick.C:
			p.noteLineage()
		}
	}
}

func (p *Proc) stopLineage() {
	if p == nil || p.trackStop == nil {
		return
	}
	select {
	case <-p.trackStop:
	default:
		close(p.trackStop)
	}
}

func (p *Proc) noteLineage() {
	if p == nil || !p.keepChildren {
		return
	}
	root := p.Pid()
	seen := map[int]int64{}
	for _, pid := range descendants(root) {
		if pid <= 0 || pid == root {
			continue
		}
		if st := startTime(pid); st != 0 {
			seen[pid] = st
		}
	}
	p.lineageMu.Lock()
	if p.lineage == nil {
		p.lineage = map[int]int64{}
	}
	for pid, st := range seen {
		p.lineage[pid] = st
	}
	kids := p.kidsLocked()
	p.lineageMu.Unlock()
	p.writeKids(kids)
}

func (p *Proc) kidsLocked() []Kid {
	out := make([]Kid, 0, len(p.lineage))
	for pid, st := range p.lineage {
		out = append(out, Kid{PID: pid, Started: st})
	}
	return out
}

func (p *Proc) snapshotLineage() map[int]int64 {
	p.lineageMu.Lock()
	defer p.lineageMu.Unlock()
	out := make(map[int]int64, len(p.lineage))
	for pid, st := range p.lineage {
		out[pid] = st
	}
	return out
}

func (p *Proc) reapLineage(spare map[int]bool) {
	if p == nil {
		return
	}
	if spare == nil {
		spare = map[int]bool{}
	}
	for pid, started := range p.snapshotLineage() {
		if spare[pid] || pid == p.Pid() {
			continue
		}
		if !processAlive(pid) {
			continue
		}
		if started != 0 && startTime(pid) != started {
			continue
		}
		for _, kid := range descendants(pid) {
			if spare[kid] {
				continue
			}
			killPID(kid)
		}
		killPID(pid)
	}
}

func reapKids(kids []Kid, spare map[int]bool) {
	if spare == nil {
		spare = map[int]bool{}
	}
	for _, kid := range kids {
		if kid.PID <= 0 || spare[kid.PID] {
			continue
		}
		if !processAlive(kid.PID) {
			continue
		}
		if kid.Started != 0 && startTime(kid.PID) != kid.Started {
			continue
		}
		for _, child := range descendants(kid.PID) {
			if spare[child] {
				continue
			}
			killPID(child)
		}
		killPID(kid.PID)
	}
}
