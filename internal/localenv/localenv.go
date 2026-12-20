// localenv 列出工人拉起的本机监听端口。活工人从账本 PID 走子孙进程；工人退出后，工作目录落在工单目录里的监听也算。
// 连续两次扫描都在才交给界面。停止只结束监听进程。不拥有工单状态和界面。

package localenv

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Port 是任务页上的一个可打开端口。
type Port struct {
	PID  int    `json:"pid"`
	Port int    `json:"port"`
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
}

// Scope 是一张工单的探测范围。
type Scope struct {
	TicketID   string
	Dir        string
	WorkerPIDs []int
}

// Listener 是一次系统扫描看到的监听。
type Listener struct {
	PID     int
	Port    int
	Addr    string
	Command string
	Cwd     string
	Args    string
}

// Detector 记住上一轮见过的端口，第二轮才报出去。
type Detector struct {
	list  func(context.Context) ([]Listener, error)
	kids  func(int) []int
	isCDP func(context.Context, int) bool
	mu    sync.Mutex
	seen  map[string]int
}

// NewDetector 用本机探测。测试可以换 list。
func NewDetector() *Detector {
	return &Detector{
		list:  listListeners,
		kids:  descendants,
		isCDP: probeCDP,
		seen:  map[string]int{},
	}
}

// Scan 返回每张工单此刻该显示的端口。第一次见到的不报。
func (d *Detector) Scan(ctx context.Context, scopes []Scope) map[string][]Port {
	if d == nil {
		return nil
	}
	listeners, err := d.list(ctx)
	if err != nil {
		return nil
	}
	found := map[string][]Port{}
	live := map[string]bool{}
	for _, scope := range scopes {
		if strings.TrimSpace(scope.TicketID) == "" {
			continue
		}
		ports := d.portsFor(ctx, scope, listeners)
		for _, p := range ports {
			key := scope.TicketID + "\x00" + fmt.Sprintf("%d", p.Port)
			live[key] = true
			d.mu.Lock()
			d.seen[key]++
			n := d.seen[key]
			d.mu.Unlock()
			if n >= 2 {
				found[scope.TicketID] = append(found[scope.TicketID], p)
			}
		}
	}
	d.mu.Lock()
	for key := range d.seen {
		if !live[key] {
			delete(d.seen, key)
		}
	}
	d.mu.Unlock()
	return found
}

// PortsNow 立刻列出这张工单的端口，不等第二次扫描。停止和目录回收用它。
func (d *Detector) PortsNow(ctx context.Context, scope Scope) []Port {
	if d == nil {
		d = NewDetector()
	}
	listeners, err := d.list(ctx)
	if err != nil {
		return nil
	}
	return d.portsFor(ctx, scope, listeners)
}

func (d *Detector) portsFor(ctx context.Context, scope Scope, listeners []Listener) []Port {
	owned := map[int]bool{}
	for _, pid := range scope.WorkerPIDs {
		if pid <= 0 {
			continue
		}
		owned[pid] = true
		for _, kid := range d.kids(pid) {
			owned[kid] = true
		}
	}
	dir := cleanDir(scope.Dir)
	var out []Port
	seenPort := map[int]bool{}
	for _, l := range listeners {
		if l.Port <= 0 || l.PID <= 0 || seenPort[l.Port] {
			continue
		}
		if !localAddr(l.Addr) {
			continue
		}
		if ignoreCommand(l.Command) {
			continue
		}
		inTree := owned[l.PID]
		inDir := dir != "" && cwdInside(l.Cwd, dir)
		if !inTree && !inDir {
			continue
		}
		if debugPort(l) || d.isCDP(ctx, l.Port) {
			continue
		}
		seenPort[l.Port] = true
		out = append(out, Port{
			PID: l.PID, Port: l.Port,
			URL:  fmt.Sprintf("http://localhost:%d", l.Port),
			Name: l.Command,
		})
	}
	return out
}

// Stop 结束监听 pid。先温和再强制，不杀整棵工人树。
func Stop(ctx context.Context, pid, port int) error {
	if pid <= 0 || pid == ownPID() {
		return fmt.Errorf("unknown listener")
	}
	if !stillListening(pid, port) {
		return nil
	}
	if err := stopPID(pid, false); err != nil {
		return err
	}
	if waitGone(ctx, pid, port, 2*time.Second) {
		return nil
	}
	if err := stopPID(pid, true); err != nil {
		return err
	}
	if waitGone(ctx, pid, port, 2*time.Second) {
		return nil
	}
	return fmt.Errorf("port %d is still listening", port)
}

// StopDir 停掉目录里还在听的端口。工单目录回收前调用。
func StopDir(ctx context.Context, dir string, workerPIDs []int) {
	d := NewDetector()
	for _, p := range d.PortsNow(ctx, Scope{TicketID: "reclaim", Dir: dir, WorkerPIDs: workerPIDs}) {
		_ = Stop(ctx, p.PID, p.Port)
	}
}

func waitGone(ctx context.Context, pid, port int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		if !stillListening(pid, port) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return !stillListening(pid, port)
}

func stillListening(pid, port int) bool {
	listeners, err := listListeners(context.Background())
	if err != nil {
		return true
	}
	for _, l := range listeners {
		if l.PID == pid && (port <= 0 || l.Port == port) {
			return true
		}
	}
	return false
}

func cleanDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Clean(dir)
}

func cwdInside(cwd, dir string) bool {
	cwd = cleanDir(cwd)
	if cwd == "" || dir == "" {
		return false
	}
	if strings.EqualFold(cwd, dir) {
		return true
	}
	rel, err := filepath.Rel(dir, cwd)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func localAddr(addr string) bool {
	addr = strings.TrimSpace(addr)
	if addr == "" || addr == "0.0.0.0" || addr == "::" || addr == "[::]" {
		return true
	}
	ip := net.ParseIP(strings.Trim(addr, "[]"))
	return ip != nil && ip.IsLoopback()
}

func ignoreCommand(name string) bool {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	switch base {
	case "claude", "claude-agent-acp", "codex", "codex-acp", "zcode", "cursor-agent", "cursor",
		"grok", "opencode", "gemini", "yoyo", "agy", "kiro", "hermes":
		return true
	}
	return false
}

func debugPort(l Listener) bool {
	args := strings.ToLower(l.Args + " " + l.Command)
	return strings.Contains(args, "--remote-debugging-port")
}

// ListenPIDs 返回此刻在听 TCP 的进程。残留清扫留下这些进程。
func ListenPIDs() map[int]bool {
	out := map[int]bool{}
	listeners, err := listListeners(context.Background())
	if err != nil {
		return out
	}
	for _, l := range listeners {
		if l.PID > 0 {
			out[l.PID] = true
		}
	}
	return out
}

func probeCDP(ctx context.Context, port int) bool {
	if port <= 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/json/version", port), nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false
	}
	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	text := strings.ToLower(string(buf[:n]))
	return strings.Contains(text, "websocketdebuggerurl") || strings.Contains(text, "browser")
}
