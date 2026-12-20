// quota.go 拥有厂商套餐剩余额度：解析 Claude/Codex/Antigravity/Grok 的窗口，按 agent 存在 quota.json。
// 没有快照就当未知，不显示 0%。Cursor、OpenCode、Gemini、Copilot 不报。不拥有工人协议（nativeworker）和界面。

package buddy

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// QuotaWindow 是一个套餐窗口。Remaining 是剩余百分比 0–100。
type QuotaWindow struct {
	Kind      string `json:"kind"`
	Label     string `json:"label,omitempty"`
	Remaining int    `json:"remaining"`
	ResetsAt  string `json:"resetsAt,omitempty"`
}

// QuotaView 是界面上的套餐剩余。没有窗口时整项不出现。
type QuotaView struct {
	Windows  []QuotaWindow `json:"windows"`
	Credits  string        `json:"credits,omitempty"`
	Tightest int           `json:"tightest"`
}

type quotaFile struct {
	Agents map[string]QuotaView `json:"agents"`
}

func quotaSupported(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "claude", "codex", "antigravity", "grok":
		return true
	default:
		return false
	}
}

func (m *Manager) quotaPath() string {
	if m.opts.Root == "" {
		return ""
	}
	return filepath.Join(m.opts.Root, "quota.json")
}

func (m *Manager) loadQuota() {
	path := m.quotaPath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file quotaFile
	if json.Unmarshal(raw, &file) != nil || file.Agents == nil {
		return
	}
	m.mu.Lock()
	if m.quota == nil {
		m.quota = map[string]QuotaView{}
	}
	for id, q := range file.Agents {
		if quotaSupported(id) && len(q.Windows) > 0 {
			m.quota[id] = q
		}
	}
	m.mu.Unlock()
}

func (m *Manager) saveQuota() {
	path := m.quotaPath()
	if path == "" {
		return
	}
	m.mu.Lock()
	file := quotaFile{Agents: map[string]QuotaView{}}
	for id, q := range m.quota {
		file.Agents[id] = q
	}
	m.mu.Unlock()
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0o600)
}

func (m *Manager) setQuota(id string, q QuotaView) {
	if !quotaSupported(id) || len(q.Windows) == 0 {
		return
	}
	q.Tightest = tightestRemaining(q.Windows)
	m.mu.Lock()
	if m.quota == nil {
		m.quota = map[string]QuotaView{}
	}
	m.quota[id] = q
	m.mu.Unlock()
	m.saveQuota()
	m.publish(id)
}

func (m *Manager) quotaOf(id string) *QuotaView {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.quota[id]
	if !ok || len(q.Windows) == 0 {
		return nil
	}
	cp := q
	cp.Windows = append([]QuotaWindow(nil), q.Windows...)
	return &cp
}

// NoteQuota 收下任务中厂商报的套餐窗口。解析不出窗口时保持原样。
func (m *Manager) NoteQuota(id string, raw []byte) {
	if m == nil || !quotaSupported(id) {
		return
	}
	var q QuotaView
	var ok bool
	switch strings.ToLower(id) {
	case "claude":
		q, ok = ParseClaudeQuota(raw)
	case "codex":
		q, ok = ParseCodexQuota(raw)
	default:
		return
	}
	if ok {
		m.setQuota(id, q)
	}
}

func tightestRemaining(windows []QuotaWindow) int {
	best := 100
	for _, w := range windows {
		if w.Remaining < best {
			best = w.Remaining
		}
	}
	return best
}

func remainingFromUsed(used float64, scale float64) (int, bool) {
	if math.IsNaN(used) || math.IsInf(used, 0) || used < 0 {
		return 0, false
	}
	pct := used * scale
	if pct > 100 {
		pct = 100
	}
	left := int(math.Round(100 - pct))
	if left < 0 {
		left = 0
	}
	return left, true
}

func remainingFromFraction(frac float64) (int, bool) {
	if math.IsNaN(frac) || math.IsInf(frac, 0) || frac < 0 {
		return 0, false
	}
	if frac > 1 {
		frac = 1
	}
	return int(math.Round(frac * 100)), true
}

func resetText(sec int64) string {
	if sec <= 0 {
		return ""
	}
	if sec > 1e12 {
		sec = sec / 1000
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

// ParseClaudeQuota 读 Claude stream-json 的 rate_limit_event。utilization 是 0–1。
func ParseClaudeQuota(raw []byte) (QuotaView, bool) {
	var wrap struct {
		Info json.RawMessage `json:"rate_limit_info"`
	}
	payload := raw
	if json.Unmarshal(raw, &wrap) == nil && len(wrap.Info) > 0 {
		payload = wrap.Info
	}
	var info struct {
		RateLimitType  string   `json:"rateLimitType"`
		Utilization    *float64 `json:"utilization"`
		ResetsAt       *int64   `json:"resetsAt"`
		UnifiedWindows map[string]struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    *int64   `json:"resetsAt"`
		} `json:"unifiedWindows"`
	}
	if json.Unmarshal(payload, &info) != nil {
		return QuotaView{}, false
	}
	var windows []QuotaWindow
	add := func(name string, util *float64, reset *int64) {
		kind := claudeQuotaKind(name)
		if kind == "" || util == nil {
			return
		}
		left, ok := remainingFromUsed(*util, 100)
		if !ok {
			return
		}
		w := QuotaWindow{Kind: kind, Remaining: left}
		if reset != nil {
			w.ResetsAt = resetText(*reset)
		}
		windows = append(windows, w)
	}
	if len(info.UnifiedWindows) > 0 {
		for name, win := range info.UnifiedWindows {
			add(name, win.Utilization, win.ResetsAt)
		}
	} else {
		add(info.RateLimitType, info.Utilization, info.ResetsAt)
	}
	if len(windows) == 0 {
		return QuotaView{}, false
	}
	return QuotaView{Windows: windows, Tightest: tightestRemaining(windows)}, true
}

func claudeQuotaKind(name string) string {
	switch name {
	case "five_hour":
		return "session"
	case "seven_day":
		return "weekly"
	case "seven_day_opus":
		return "weekly_opus"
	case "seven_day_sonnet":
		return "weekly_sonnet"
	default:
		return ""
	}
}

// ParseCodexQuota 读 Codex account/rateLimits。usedPercent 是 0–100。
func ParseCodexQuota(raw []byte) (QuotaView, bool) {
	var wrap struct {
		RateLimits json.RawMessage `json:"rateLimits"`
	}
	payload := raw
	if json.Unmarshal(raw, &wrap) == nil && len(wrap.RateLimits) > 0 {
		payload = wrap.RateLimits
	}
	var snap struct {
		Primary   *codexQuotaWindow `json:"primary"`
		Secondary *codexQuotaWindow `json:"secondary"`
		Credits   *struct {
			HasCredits bool    `json:"hasCredits"`
			Balance    *string `json:"balance"`
		} `json:"credits"`
		PlanType *string `json:"planType"`
	}
	if json.Unmarshal(payload, &snap) != nil {
		return QuotaView{}, false
	}
	var windows []QuotaWindow
	add := func(kind string, w *codexQuotaWindow) {
		if w == nil || w.UsedPercent == nil {
			return
		}
		left, ok := remainingFromUsed(*w.UsedPercent, 1)
		if !ok {
			return
		}
		row := QuotaWindow{Kind: kind, Remaining: left}
		if w.ResetsAt != nil {
			row.ResetsAt = resetText(*w.ResetsAt)
		}
		windows = append(windows, row)
	}
	add("session", snap.Primary)
	add("weekly", snap.Secondary)
	if len(windows) == 0 {
		return QuotaView{}, false
	}
	out := QuotaView{Windows: windows, Tightest: tightestRemaining(windows)}
	if snap.Credits != nil && snap.Credits.HasCredits && snap.Credits.Balance != nil {
		out.Credits = strings.TrimSpace(*snap.Credits.Balance)
	}
	return out, true
}

type codexQuotaWindow struct {
	UsedPercent *float64 `json:"usedPercent"`
	ResetsAt    *int64   `json:"resetsAt"`
}

// ParseAntigravityQuota 读 agy usage --output-format json。remaining_fraction 是 0–1。
func ParseAntigravityQuota(raw []byte) (QuotaView, bool) {
	var env struct {
		NumTurns int `json:"num_turns"`
		Command  *struct {
			Data *struct {
				Groups []struct {
					Buckets []struct {
						Name              string   `json:"name"`
						Window            string   `json:"window"`
						RemainingFraction *float64 `json:"remaining_fraction"`
						ResetTime         any      `json:"reset_time"`
						Disabled          bool     `json:"disabled"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if json.Unmarshal(raw, &env) != nil || env.NumTurns > 0 || env.Command == nil || env.Command.Data == nil {
		return QuotaView{}, false
	}
	var windows []QuotaWindow
	for _, g := range env.Command.Data.Groups {
		for _, b := range g.Buckets {
			if b.Disabled || b.RemainingFraction == nil {
				continue
			}
			left, ok := remainingFromFraction(*b.RemainingFraction)
			if !ok {
				continue
			}
			kind := "other"
			switch strings.ToLower(strings.TrimSpace(b.Window)) {
			case "5h", "5_hour", "five_hour", "session":
				kind = "session"
			case "week", "weekly", "7d", "seven_day":
				kind = "weekly"
			}
			windows = append(windows, QuotaWindow{Kind: kind, Label: b.Name, Remaining: left, ResetsAt: flexReset(b.ResetTime)})
		}
	}
	if len(windows) == 0 {
		return QuotaView{}, false
	}
	return QuotaView{Windows: windows, Tightest: tightestRemaining(windows)}, true
}

// ParseGrokQuota 读 grok usage --json。usedPercent 是 0–100。
func ParseGrokQuota(raw []byte) (QuotaView, bool) {
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			continue
		}
		var resp struct {
			Status      string   `json:"status"`
			Period      string   `json:"period"`
			UsedPercent *float64 `json:"usedPercent"`
			ResetsAt    any      `json:"resetsAt"`
		}
		if json.Unmarshal([]byte(line), &resp) != nil || resp.Status != "ok" || resp.UsedPercent == nil {
			continue
		}
		left, ok := remainingFromUsed(*resp.UsedPercent, 1)
		if !ok {
			continue
		}
		kind := "monthly"
		period := strings.ToLower(strings.TrimSpace(resp.Period))
		if strings.Contains(period, "week") || period == "7d" {
			kind = "weekly"
		} else if strings.Contains(period, "hour") || strings.Contains(period, "session") || period == "5h" {
			kind = "session"
		}
		w := QuotaWindow{Kind: kind, Remaining: left, ResetsAt: flexReset(resp.ResetsAt)}
		return QuotaView{Windows: []QuotaWindow{w}, Tightest: left}, true
	}
	return QuotaView{}, false
}

func flexReset(v any) string {
	switch t := v.(type) {
	case float64:
		return resetText(int64(t))
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return ""
		}
		if parsed, err := time.Parse(time.RFC3339, s); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
		return s
	default:
		return ""
	}
}

// ParseQuota 按 agent 解析一份厂商输出。不报的 agent 返回空。
func ParseQuota(id string, raw []byte) (QuotaView, bool) {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "claude":
		return ParseClaudeQuota(raw)
	case "codex":
		return ParseCodexQuota(raw)
	case "antigravity":
		return ParseAntigravityQuota(raw)
	case "grok":
		return ParseGrokQuota(raw)
	default:
		return QuotaView{}, false
	}
}
