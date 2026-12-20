// localenv.go 把工人拉起的本机端口挂到任务页快照上，并提供停止一个端口。
// 探测在 internal/localenv。工人停下不杀这些监听；目录回收前才停。

package app

import (
	"context"
	"path/filepath"
	"strings"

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
	for i := range view.Tickets {
		ports := found[view.Tickets[i].ID]
		if len(ports) == 0 {
			continue
		}
		rows := make([]superagent.LocalPort, 0, len(ports))
		for _, p := range ports {
			rows = append(rows, superagent.LocalPort{PID: p.PID, Port: p.Port, URL: p.URL, Name: p.Name})
		}
		view.Tickets[i].Local = rows
	}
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
	return localenv.Stop(context.Background(), pid, port)
}

func (a *App) reclaimTicketDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	localenv.StopDir(context.Background(), dir, workerPIDs(dir))
}
