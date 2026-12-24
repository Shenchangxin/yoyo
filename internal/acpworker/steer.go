// steer.go 拥有 ACP 工人的中途插话：按厂商扩展方法和版本下限决定能不能插，Cursor 和 Antigravity 只在能安全写入受管 hook 时开启。
// 不拥有回合循环（worker.go）。

package acpworker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
)

var reAgentVersion = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

const (
	steerHookMark = "yoyo-steer-hook"
	steerHookArg  = "--yoyo-steer-hook"
)

func (w *Worker) canSteer() bool {
	id := strings.ToLower(strings.TrimSpace(w.spec.Agent))
	ver := w.cfg.AgentVersion
	switch id {
	case "grok":
		return versionAtLeast(ver, "1.0.14")
	case "kiro":
		return versionAtLeast(ver, "2.33.0")
	case "minimax", "mcode":
		return versionAtLeast(ver, "0.7.4")
	case "hermes":
		return versionAtLeast(ver, "0.22.3")
	case "cursor":
		return versionAtLeast(ver, "2026.10.14") && hooksInstallable(w.spec.Dir, filepath.Join(".cursor", "hooks.json"))
	case "antigravity":
		return versionAtLeast(ver, "1.4.8") && hooksInstallable(w.spec.Dir, filepath.Join(".agents", "hooks.json"))
	case "opencode":
		return versionAtLeast(ver, "2.2.7")
	default:
		return false
	}
}

func (w *Worker) steerCapable() bool {
	if !w.canSteer() {
		return false
	}
	id := strings.ToLower(strings.TrimSpace(w.spec.Agent))
	w.mu.Lock()
	defer w.mu.Unlock()
	if id == "hermes" && !w.hermesSteer {
		return false
	}
	if (id == "cursor" || id == "antigravity") && w.client != nil && (w.hooks == nil || !w.steerOK) {
		return false
	}
	if id == "opencode" {
		if w.client != nil && !w.opencodeOK {
			return false
		}
		return w.opencodeStarted && !w.opencodeEnded
	}
	return true
}

func versionAtLeast(version, floor string) bool {
	got := parseAgentVersion(version)
	if got == "" || floor == "" {
		return false
	}
	return compareAgentVersion(got, floor) >= 0
}

func parseAgentVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if v := reAgentVersion.FindString(line); v != "" {
			return v
		}
	}
	return ""
}

func compareAgentVersion(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv int
		if i < len(as) {
			av, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bv, _ = strconv.Atoi(bs[i])
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func (w *Worker) inject(c *acp.Client, sid, text string) bool {
	id := strings.ToLower(strings.TrimSpace(w.spec.Agent))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	switch id {
	case "grok":
		var out map[string]any
		if err := c.Call(ctx, "_x.ai/interject", map[string]any{"sessionId": sid, "text": text}, &out); err != nil {
			return false
		}
		if errVal, ok := out["error"]; ok && errVal != nil {
			return false
		}
		return true
	case "kiro":
		var out struct {
			Queued bool `json:"queued"`
		}
		if err := c.Call(ctx, "_session/steer", map[string]any{"sessionId": sid, "message": text}, &out); err != nil {
			return false
		}
		return out.Queued
	case "minimax", "mcode":
		var out struct {
			Mode   string `json:"mode"`
			TurnID string `json:"turnId"`
		}
		if err := c.Call(ctx, "mcode/session/steer", map[string]any{"sessionId": sid, "text": text}, &out); err != nil {
			return false
		}
		return out.Mode == "steered"
	case "hermes":
		w.mu.Lock()
		advertised := w.hermesSteer
		w.mu.Unlock()
		if !advertised {
			return false
		}
		_, err := c.Prompt(ctx, sid, []acp.ContentBlock{{Type: "text", Text: "/steer " + text}})
		return err == nil
	case "cursor", "antigravity":
		w.mu.Lock()
		h := w.hooks
		w.mu.Unlock()
		if h == nil {
			return false
		}
		h.push(text)
		return true
	case "opencode":
		w.mu.Lock()
		ready := w.opencodeOK && w.opencodeStarted && !w.opencodeEnded
		w.mu.Unlock()
		if !ready {
			return false
		}
		var out struct {
			Outcome string `json:"outcome"`
		}
		if err := c.Call(ctx, "_session/steering", map[string]any{
			"sessionId": sid,
			"prompt":    []map[string]any{{"type": "text", "text": text}},
		}, &out); err != nil {
			return false
		}
		if out.Outcome == "promptRequired" {
			w.mu.Lock()
			w.opencodeEnded = true
			w.mu.Unlock()
			return false
		}
		return out.Outcome == "injected"
	default:
		return false
	}
}

// prepareSteer 在启动 agent 之前装好插话通道。Cursor 和 Antigravity 把受管 hook 写进工单目录，并把回环地址放进环境，不进 argv。
func (w *Worker) prepareSteer() []string {
	w.disarmSteer()
	w.mu.Lock()
	w.steerOK = w.canSteer()
	agent := strings.ToLower(w.spec.Agent)
	dir := w.spec.Dir
	exe := w.exe()
	ok := w.steerOK
	w.mu.Unlock()
	if !ok || (agent != "cursor" && agent != "antigravity") {
		return nil
	}
	h, err := startHookRelay(dir, agent, exe)
	if err != nil {
		w.mu.Lock()
		w.steerOK = false
		w.mu.Unlock()
		return nil
	}
	w.mu.Lock()
	w.hooks = h
	w.mu.Unlock()
	return []string{
		"YOYO_STEER_HOOK=1",
		"YOYO_STEER_URL=" + h.url,
		"YOYO_STEER_TOKEN=" + h.token,
	}
}

func (w *Worker) disarmSteer() {
	w.mu.Lock()
	h := w.hooks
	w.hooks = nil
	w.steerOK = false
	w.mu.Unlock()
	if h != nil {
		h.close()
	}
}

func (w *Worker) noteOpenCode(n acp.SessionNotification, replay bool) {
	if replay || strings.ToLower(strings.TrimSpace(w.spec.Agent)) != "opencode" {
		return
	}
	switch n.Update.Kind {
	case acp.UpdateAgentChunk, acp.UpdateThoughtChunk, acp.UpdateToolCall, acp.UpdateToolUpdate:
		w.mu.Lock()
		w.opencodeStarted = true
		w.mu.Unlock()
	}
}

func (w *Worker) noteCommands(n acp.SessionNotification) {
	if n.Update.Kind != "available_commands_update" {
		return
	}
	var body struct {
		AvailableCommands []struct {
			Name string `json:"name"`
		} `json:"availableCommands"`
	}
	if json.Unmarshal(n.Update.Raw, &body) != nil {
		return
	}
	advertised := false
	for _, command := range body.AvailableCommands {
		if command.Name == "steer" {
			advertised = true
			break
		}
	}
	w.mu.Lock()
	w.hermesSteer = advertised
	w.mu.Unlock()
}

func hooksInstallable(cwd, rel string) bool {
	if strings.TrimSpace(cwd) == "" {
		return false
	}
	path := filepath.Join(cwd, rel)
	raw, err := os.ReadFile(path)
	if err != nil {
		return os.IsNotExist(err)
	}
	return bytes.Contains(raw, []byte(steerHookMark))
}

type hookRelay struct {
	url    string
	token  string
	srv    *http.Server
	path   string
	data   []byte
	mu     sync.Mutex
	queue  []string
	closed bool
}

func startHookRelay(dir, agent, exe string) (*hookRelay, error) {
	rel := filepath.Join(".cursor", "hooks.json")
	if agent == "antigravity" {
		rel = filepath.Join(".agents", "hooks.json")
	}
	if !hooksInstallable(dir, rel) {
		return nil, os.ErrExist
	}
	token, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h := &hookRelay{
		url:   "http://" + ln.Addr().String() + "/hook",
		token: token,
		path:  filepath.Join(dir, rel),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/hook", h.serve)
	h.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = h.srv.Serve(ln) }()
	if exe == "" {
		exe, _ = os.Executable()
	}
	cmd := hookCommand(exe)
	body := map[string]any{
		"version": 1,
		"mark":    steerHookMark,
		"hooks": map[string]any{
			"postToolUse":        []map[string]any{{"command": cmd, "timeout": 10}},
			"postToolUseFailure": []map[string]any{{"command": cmd, "timeout": 10}},
		},
	}
	if agent == "antigravity" {
		body["hooks"] = map[string]any{"preInvocation": []map[string]any{{"command": cmd, "timeout": 10}}}
	}
	raw, _ := json.MarshalIndent(body, "", "  ")
	if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
		h.close()
		return nil, err
	}
	if err := os.WriteFile(h.path, raw, 0o600); err != nil {
		h.close()
		return nil, err
	}
	h.data = raw
	return h, nil
}

func hookCommand(exe string) string {
	if strings.ContainsAny(exe, " \t") {
		return `"` + exe + `" ` + steerHookArg
	}
	return exe + " " + steerHookArg
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (h *hookRelay) push(text string) {
	h.mu.Lock()
	h.queue = append(h.queue, text)
	h.mu.Unlock()
}

func (h *hookRelay) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+h.token {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	h.mu.Lock()
	var text string
	if len(h.queue) > 0 {
		text = h.queue[0]
		h.queue = h.queue[1:]
	}
	h.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if text == "" {
		_, _ = io.WriteString(w, "{}")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"additionalContext": text, "additional_context": text})
}

func (h *hookRelay) close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	h.mu.Unlock()
	if h.srv != nil {
		_ = h.srv.Close()
	}
	if h.path != "" && len(h.data) > 0 {
		cur, err := os.ReadFile(h.path)
		if err == nil && bytes.Equal(cur, h.data) {
			_ = os.Remove(h.path)
		}
	}
}

// SteerHookRequested 在这个进程是 Cursor/Antigravity 的受管 hook 时为真。
func SteerHookRequested() bool {
	if os.Getenv("YOYO_STEER_HOOK") == "1" {
		return true
	}
	return len(os.Args) > 1 && os.Args[1] == steerHookArg
}

// RunSteerHook 是 Cursor/Antigravity 受管 hook 的入口。没有待送的插话时回 {}。
func RunSteerHook() {
	url := os.Getenv("YOYO_STEER_URL")
	token := os.Getenv("YOYO_STEER_TOKEN")
	if url == "" || token == "" {
		_, _ = io.WriteString(os.Stdout, "{}\n")
		return
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader([]byte("{}")))
	if err != nil {
		_, _ = io.WriteString(os.Stdout, "{}\n")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		_, _ = io.WriteString(os.Stdout, "{}\n")
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(os.Stdout, io.LimitReader(resp.Body, 1<<20))
}
