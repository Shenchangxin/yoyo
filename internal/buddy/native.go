// native.go 判断一项能不能走原生工人：Claude/Codex 在 CLI 够新时走原生，否则仍走 ACP；ZCode 只走原生。
// 版本读不到时不当成够新。不拥有协议本身（internal/nativeworker）。

package buddy

import (
	"context"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/nativeworker"
)

// NativeKind 返回这项的原生协议名。没有时为空。
func NativeKind(id string) string { return nativeworker.Kind(id) }

func nativeAgent(id string) bool { return NativeKind(id) != "" }

// nativeInstalled 在这项能靠本机 CLI 开工时为真：ZCode 只要找到命令；Claude/Codex 在只有 CLI、没有适配器时也算装上，探测时再看版本。
func nativeInstalled(e Entry, d detection) bool {
	if !nativeAgent(e.ID) || d.CLIPath == "" {
		return false
	}
	if e.ID == "zcode" {
		return true
	}
	return d.Managed == nil && d.SystemPath == ""
}

// NativeLaunch 在 CLI 存在且版本达到下限时返回启动方式和版本。不够新或找不到时 ok 为假，调用方改走 ACP。
func (m *Manager) NativeLaunch(id string) (launch acp.Launch, secrets []string, version string, ok bool) {
	if !nativeAgent(id) {
		return acp.Launch{}, nil, "", false
	}
	settings := m.opts.Settings()
	m.mu.Lock()
	e, found := m.entryLocked(id)
	d := m.det[id]
	m.mu.Unlock()
	if !found || d.CLIPath == "" {
		return acp.Launch{}, nil, "", false
	}
	version = d.CLIVersion
	if version == "" {
		version = m.versionOf(context.Background(), d.CLIPath, []string{"--version"})
		m.mu.Lock()
		cur := m.det[id]
		cur.CLIVersion = version
		m.det[id] = cur
		m.mu.Unlock()
	}
	if !nativeworker.Eligible(id, version) {
		return acp.Launch{}, nil, version, false
	}
	item := settings.Item(id)
	l := commandFor(d.CLIPath, nil, m.nodePath)
	extraEnv := map[string]string{}
	for k, v := range item.Env {
		if !SecretLike(k) {
			extraEnv[k] = v
		}
	}
	sec, values := m.secretEnv(e, item)
	for k, v := range sec {
		extraEnv[k] = v
	}
	l.Env = m.baseEnv(nil)
	for k, v := range extraEnv {
		l.Env = setEnv(l.Env, k, v)
	}
	return l, values, version, true
}

// probeNative 用 --version 判断原生 CLI 能不能开工。够新就记在线；太旧且还有 ACP 适配器时返回假，让调用方走原来的探测。
func (m *Manager) probeNative(ctx context.Context, id string, e Entry, d detection, full bool) (handled bool, err error) {
	if !nativeAgent(id) || d.CLIPath == "" {
		return false, nil
	}
	version := d.CLIVersion
	if version == "" {
		version = m.versionOf(ctx, d.CLIPath, []string{"--version"})
		m.mu.Lock()
		cur := m.det[id]
		cur.CLIVersion = version
		m.det[id] = cur
		m.mu.Unlock()
	}
	if nativeworker.Eligible(id, version) {
		now := m.opts.Now()
		m.update(id, func(r *record) {
			r.State = StateOnline
			r.Detail = ""
			r.CheckedAt = now
			if r.Probe == nil {
				r.Probe = &probeInfo{}
			}
			r.Probe.AgentVersion = version
		})
		return true, nil
	}
	// 版本不够：Claude/Codex 若还有适配器，交给 ACP 探测。
	if id != "zcode" && (d.Managed != nil || d.SystemPath != "") {
		return false, nil
	}
	detail := m.say("读不到 "+e.Name+" 的版本。", "Could not read the "+e.Name+" version.")
	if version != "" {
		detail = m.say(e.Name+" 太旧，请升级到 "+nativeworker.Floor(id)+" 或更新。", e.Name+" is too old. Upgrade to "+nativeworker.Floor(id)+" or newer.")
	}
	m.update(id, func(r *record) {
		r.State = StateNeedsConfig
		r.Detail = detail
		r.CheckedAt = m.opts.Now()
	})
	_ = full
	_ = strings.TrimSpace(version)
	return true, nil
}
