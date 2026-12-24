// quota_probe.go 在空闲时向 Codex、Antigravity、Grok 要套餐窗口。Claude 只收任务中的事件，不做空闲探测。
// 探测用独立临时目录，保留 HOME，让 CLI 自己带登录态。不读钥匙串，不调未公开网页接口。

package buddy

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/procgroup"
)

const (
	quotaProbeWait  = 5 * time.Second
	quotaProbeEvery = 10 * time.Minute
	quotaStdoutCap  = 512 << 10
)

func (m *Manager) quotaLoop(ctx context.Context) {
	timer := time.NewTimer(quotaProbeWait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	m.probeQuotas(ctx)
	tick := time.NewTicker(quotaProbeEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.probeQuotas(ctx)
		}
	}
}

func (m *Manager) probeQuotas(ctx context.Context) {
	for _, id := range []string{"codex", "antigravity", "grok"} {
		if ctx.Err() != nil {
			return
		}
		m.probeQuota(ctx, id)
	}
}

func (m *Manager) probeQuota(ctx context.Context, id string) {
	m.mu.Lock()
	if m.quotaSkip[id] {
		m.mu.Unlock()
		return
	}
	d := m.det[id]
	m.mu.Unlock()
	path := firstNonEmpty(d.CLIPath, d.SystemPath)
	if path == "" {
		return
	}
	switch id {
	case "codex":
		if m.codexAPIKeyAccount() {
			return
		}
		q, err := m.probeCodexQuota(ctx, path)
		if err == nil && len(q.Windows) > 0 {
			m.setQuota(id, q)
		}
	case "antigravity":
		ver := d.CLIVersion
		if ver == "" {
			ver = d.SystemVersion
		}
		if ver != "" && compareVersion(ver, "1.5.22") < 0 {
			return
		}
		args := QuotaProbeArgs(id)
		if len(args) == 0 {
			return
		}
		out, err := m.runQuotaCmd(ctx, path, args, 25*time.Second)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unknown") || strings.Contains(err.Error(), "not found") {
				m.skipQuota(id)
			}
			return
		}
		if q, ok := ParseAntigravityQuota(out); ok {
			m.setQuota(id, q)
		}
	case "grok":
		args := QuotaProbeArgs(id)
		out, err := m.runQuotaCmd(ctx, path, args, 8*time.Second)
		if err != nil {
			m.skipQuota(id)
			return
		}
		if q, ok := ParseGrokQuota(out); ok {
			m.setQuota(id, q)
		}
	}
}

// QuotaProbeArgs 是空闲探测的参数。Antigravity 只用 usage 子命令，不用 -p /usage。
func QuotaProbeArgs(id string) []string {
	switch id {
	case "antigravity":
		return []string{"usage", "--output-format", "json"}
	case "grok":
		return []string{"usage", "--json"}
	case "codex":
		return []string{"app-server"}
	default:
		return nil
	}
}

func (m *Manager) skipQuota(id string) {
	m.mu.Lock()
	if m.quotaSkip == nil {
		m.quotaSkip = map[string]bool{}
	}
	m.quotaSkip[id] = true
	m.mu.Unlock()
}

func (m *Manager) codexAPIKeyAccount() bool {
	if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != "" {
		return true
	}
	settings := m.opts.Settings()
	item := settings.Item("codex")
	for _, name := range item.Secrets {
		if strings.EqualFold(name, "OPENAI_API_KEY") {
			return true
		}
	}
	return false
}

func (m *Manager) runQuotaCmd(ctx context.Context, path string, args []string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "yoyo-quota-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	l := commandFor(path, args, m.nodePath)
	l.Env = m.baseEnv(nil)
	if agyCommand(path) || agyCommand(l.Command) {
		l.Env = withAgyAutoUpdate(l.Env)
	}
	l.Dir = dir
	out, err := m.opts.Run(ctx, Cmd{Launch: l})
	if len(out) > quotaStdoutCap {
		out = out[:quotaStdoutCap]
	}
	return out, err
}

func (m *Manager) probeCodexQuota(ctx context.Context, path string) (QuotaView, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "yoyo-quota-*")
	if err != nil {
		return QuotaView{}, err
	}
	defer os.RemoveAll(dir)
	l := commandFor(path, []string{"app-server"}, m.nodePath)
	opts := l.Options()
	cmd := exec.CommandContext(ctx, opts.Command, opts.Args...)
	cmd.Dir = dir
	cmd.Env = m.baseEnv(nil)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return QuotaView{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return QuotaView{}, err
	}
	p, err := procgroup.Start(cmd, procgroup.Options{Hide: true})
	if err != nil {
		return QuotaView{}, err
	}
	defer p.Kill()
	enc := json.NewEncoder(stdin)
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"clientInfo": map[string]any{"name": "yoyo", "version": "1"},
	}})
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "initialized"})
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "account/rateLimits/read", "params": map[string]any{}})
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), quotaStdoutCap)
	for sc.Scan() {
		var msg struct {
			ID     any             `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		if idNum(msg.ID) != 2 {
			continue
		}
		if q, ok := ParseCodexQuota(msg.Result); ok {
			_ = stdin.Close()
			return q, nil
		}
		_ = stdin.Close()
		return QuotaView{}, nil
	}
	_ = stdin.Close()
	return QuotaView{}, sc.Err()
}

func idNum(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}
