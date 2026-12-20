// localenv.go 把工人拉起的本机端口挂到任务页快照上，并提供停止一个端口。
// 探测在 internal/localenv。工人停下不杀这些监听；目录回收前才停。
// 扫描不挡 OrchestratorView：后台按两秒一轮写入缓存，快照只读缓存。

package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/localenv"
	"github.com/Shenchangxin/yoyo/internal/procgroup"
	"github.com/Shenchangxin/yoyo/internal/superagent"
)

func (a *App) localDetector() *localenv.Detector {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.localPorts == nil {
		a.localPorts = localenv.NewDetector()
	}
	return a.localPorts
}

func (a *App) attachLocalPorts(view *superagent.View) {
	if a == nil || view == nil || len(view.Tickets) == 0 {
		return
	}
	a.startLocalPortLoop()
	a.localPortMu.Lock()
	cache := a.localPortCache
	a.localPortMu.Unlock()
	if len(cache) == 0 {
		return
	}
	for i := range view.Tickets {
		ports := cache[view.Tickets[i].ID]
		if len(ports) == 0 {
			continue
		}
		view.Tickets[i].Local = ports
	}
}

func (a *App) startLocalPortLoop() {
	if a == nil {
		return
	}
	a.localPortMu.Lock()
	if a.localPortStop != nil {
		a.localPortMu.Unlock()
		return
	}
	stop := make(chan struct{})
	a.localPortStop = stop
	a.localPortMu.Unlock()
	go a.localPortLoop(stop)
}

func (a *App) stopLocalPortLoop() {
	if a == nil {
		return
	}
	a.localPortMu.Lock()
	stop := a.localPortStop
	a.localPortStop = nil
	a.localPortCache = nil
	a.localPortMu.Unlock()
	if stop == nil {
		return
	}
	select {
	case <-stop:
	default:
		close(stop)
	}
}

func (a *App) localPortLoop(stop <-chan struct{}) {
	a.scanLocalPorts()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			a.scanLocalPorts()
		}
	}
}

func (a *App) runningOrchestrator() *superagent.Runtime {
	if a == nil {
		return nil
	}
	a.deskMu.Lock()
	rt := a.orch
	a.deskMu.Unlock()
	return rt
}

func (a *App) scanLocalPorts() {
	if a == nil {
		return
	}
	rt := a.runningOrchestrator()
	if rt == nil {
		return
	}
	view := rt.View()
	if len(view.Tickets) == 0 {
		a.localPortMu.Lock()
		a.localPortCache = nil
		a.localPortMu.Unlock()
		return
	}
	d := a.localDetector()
	if d == nil {
		return
	}
	scopes := make([]localenv.Scope, 0, len(view.Tickets))
	for _, t := range view.Tickets {
		if strings.TrimSpace(t.Directory) == "" {
			continue
		}
		scopes = append(scopes, localenv.Scope{TicketID: t.ID, Dir: t.Directory, WorkerPIDs: workerPIDs(t.Directory)})
	}
	found := d.Scan(context.Background(), scopes)
	cache := make(map[string][]superagent.LocalPort, len(found))
	for id, ports := range found {
		if len(ports) == 0 {
			continue
		}
		rows := make([]superagent.LocalPort, 0, len(ports))
		for _, p := range ports {
			rows = append(rows, superagent.LocalPort{PID: p.PID, Port: p.Port, URL: p.URL, Name: p.Name})
		}
		cache[id] = rows
	}
	a.localPortMu.Lock()
	a.localPortCache = cache
	a.localPortMu.Unlock()
}

func workerPIDs(dir string) []int {
	dir = filepath.Clean(strings.TrimSpace(dir))
	var out []int
	for _, rec := range procgroup.Records() {
		if filepath.Clean(rec.Dir) == dir && rec.PID > 0 {
			out = append(out, rec.PID)
		}
	}
	return out
}

// StopLocalPort 停掉 ticketID 上的一个监听。pid 和 port 都要对上。
func (a *App) StopLocalPort(ticketID string, pid, port int) error {
	if a == nil {
		return errString("app is not running")
	}
	view := a.OrchestratorView()
	var dir string
	for _, t := range view.Tickets {
		if t.ID == ticketID {
			dir = t.Directory
			break
		}
	}
	if dir == "" {
		return errString("unknown ticket")
	}
	ports := a.localDetector().PortsNow(context.Background(), localenv.Scope{TicketID: ticketID, Dir: dir, WorkerPIDs: workerPIDs(dir)})
	ok := false
	for _, p := range ports {
		if p.PID == pid && p.Port == port {
			ok = true
			break
		}
	}
	if !ok {
		return errString("unknown listener")
	}
	if err := localenv.Stop(context.Background(), pid, port); err != nil {
		return err
	}
	a.scanLocalPorts()
	return nil
}

func (a *App) reclaimTicketDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	localenv.StopDir(context.Background(), dir, workerPIDs(dir))
}
