// cursor_mcp.go 按 Cursor Buddy 分存 MCP OAuth。权威副本在 vault，落盘 0600。不写用户自己的 ~/.cursor。
// 工人用独立 CURSOR_DATA_DIR，从该 agent 的库播种；跑的过程中把 Cursor 写回的 mcp-auth.json 合并回来。
// 没 token 的条目不能覆盖已有登录。

package buddy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"
)

const (
	cursorMCPAuthFile = "mcp-auth.json"
	cursorMCPVaultKey = "cursor-mcp-auth"
)

var cursorMCPMu sync.Mutex

// CursorMCPView 是缺登录时给界面的就地说明。
type CursorMCPView struct {
	Servers []string `json:"servers"`
	Command string   `json:"command"`
	Dir     string   `json:"dir"`
}

func cursorMCPSafeID(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *Manager) cursorMCPDir(id string) string {
	safe := cursorMCPSafeID(id)
	if m == nil || m.opts.Root == "" || safe == "" {
		return ""
	}
	return filepath.Join(m.opts.Root, "cursor-mcp", safe)
}

func (m *Manager) cursorMCPStorePath(id string) string {
	dir := m.cursorMCPDir(id)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, cursorMCPAuthFile)
}

func (m *Manager) cursorMCPVaultName(id string) string {
	safe := cursorMCPSafeID(id)
	if safe == "" {
		return ""
	}
	return "buddy." + safe + "." + cursorMCPVaultKey
}

func (m *Manager) cursorMCPLoginDir(id string) string {
	dir := m.cursorMCPDir(id)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "login")
}

// PrepareCursorMCP 给 Cursor 工人准备独立数据目录，并从该 agent 的库播种。返回 CURSOR_DATA_DIR。
func (m *Manager) PrepareCursorMCP(id, ticketDir string) (string, error) {
	if m == nil || ticketDir == "" {
		return "", nil
	}
	if err := m.ensureCursorMCPStore(id); err != nil {
		return "", err
	}
	_ = os.MkdirAll(m.cursorMCPLoginDir(id), 0o700)
	if src := m.cursorMCPSource(id); src != "" {
		_ = m.mergeCursorMCPFile(id, src)
	}
	_ = m.seedCursorMCPLogin(id)
	dataDir := filepath.Join(ticketDir, ".cursor-data")
	project := filepath.Join(dataDir, "projects", cursorSlugifyPath(ticketDir))
	if err := os.MkdirAll(project, 0o700); err != nil {
		return "", err
	}
	if err := copyFile0600(m.cursorMCPStorePath(id), filepath.Join(project, cursorMCPAuthFile)); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return dataDir, nil
}

// SyncCursorMCP 把工人写回的 mcp-auth.json 合并进该 agent 的库。
func (m *Manager) SyncCursorMCP(id, ticketDir string) {
	if m == nil || ticketDir == "" {
		return
	}
	project := filepath.Join(ticketDir, ".cursor-data", "projects", cursorSlugifyPath(ticketDir), cursorMCPAuthFile)
	_ = m.mergeCursorMCPFile(id, project)
}

// CursorMCPNeed 列出这个 agent 还缺登录的 MCP 服务器，并给出在常驻目录要跑的命令。
func (m *Manager) CursorMCPNeed(id string) *CursorMCPView {
	if m == nil {
		return nil
	}
	_ = m.ensureCursorMCPStore(id)
	return m.cursorMCPNeedView(id)
}

func (m *Manager) cursorMCPNeedView(id string) *CursorMCPView {
	servers := cursorMCPServersNeedingLogin(m.cursorMCPStorePath(id))
	if len(servers) == 0 {
		return nil
	}
	dir := m.cursorMCPLoginDir(id)
	return &CursorMCPView{Servers: servers, Command: cursorMCPLoginCommand(dir, m.cursorMCPDataDir(id), servers[0]), Dir: dir}
}

func (m *Manager) cursorMCPDataDir(id string) string {
	return filepath.Join(m.cursorMCPDir(id), "cursor-data")
}

func (m *Manager) seedCursorMCPLogin(id string) error {
	work := m.cursorMCPLoginDir(id)
	data := m.cursorMCPDataDir(id)
	project := filepath.Join(data, "projects", cursorSlugifyPath(work))
	if err := os.MkdirAll(project, 0o700); err != nil {
		return err
	}
	return copyFile0600(m.cursorMCPStorePath(id), filepath.Join(project, cursorMCPAuthFile))
}

func (m *Manager) cursorMCPSource(id string) string {
	item := m.opts.Settings().Item(id)
	for _, v := range item.Env {
		v = strings.TrimSpace(v)
		if filepath.IsAbs(v) && strings.EqualFold(filepath.Base(v), cursorMCPAuthFile) {
			if st, err := os.Stat(v); err == nil && !st.IsDir() {
				return v
			}
		}
	}
	return ""
}

func (m *Manager) ensureCursorMCPStore(id string) error {
	path := m.cursorMCPStorePath(id)
	if path == "" {
		return nil
	}
	cursorMCPMu.Lock()
	defer cursorMCPMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if raw, err := m.readCursorMCPVault(id); err == nil && len(raw) > 0 {
		return writeFile0600(path, raw)
	}
	if _, err := os.Stat(path); err == nil {
		return m.writeCursorMCPVault(id, path)
	}
	return writeFile0600(path, []byte("{}\n"))
}

func (m *Manager) mergeCursorMCPFile(id, projectAuth string) error {
	raw, err := os.ReadFile(projectAuth)
	if err != nil {
		return err
	}
	local, err := parseCursorMCPEntries(raw)
	if err != nil {
		return nil
	}
	if err := m.ensureCursorMCPStore(id); err != nil {
		return err
	}
	cursorMCPMu.Lock()
	defer cursorMCPMu.Unlock()
	store := m.cursorMCPStorePath(id)
	curRaw, err := os.ReadFile(store)
	if err != nil {
		curRaw = []byte("{}")
	}
	target, err := parseCursorMCPEntries(curRaw)
	if err != nil {
		target = map[string]json.RawMessage{}
	}
	if !mergeCursorMCPEntries(target, local) {
		return nil
	}
	data, err := json.MarshalIndent(target, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile0600(store, data); err != nil {
		return err
	}
	return m.writeCursorMCPVaultBytes(id, data)
}

func mergeCursorMCPEntries(target, local map[string]json.RawMessage) bool {
	changed := false
	for name, entry := range local {
		current, ok := target[name]
		if ok && (cursorJSONEqual(current, entry) || (cursorMCPEntryHasLogin(current) && !cursorMCPEntryHasLogin(entry))) {
			continue
		}
		target[name] = entry
		changed = true
	}
	return changed
}

func parseCursorMCPEntries(data []byte) (map[string]json.RawMessage, error) {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	if entries == nil {
		entries = map[string]json.RawMessage{}
	}
	return entries, nil
}

func cursorMCPEntryHasLogin(entry json.RawMessage) bool {
	var parsed struct {
		Tokens *struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(entry, &parsed) != nil {
		return false
	}
	return parsed.Tokens != nil && (parsed.Tokens.AccessToken != "" || parsed.Tokens.RefreshToken != "")
}

func cursorMCPServersNeedingLogin(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	entries, err := parseCursorMCPEntries(raw)
	if err != nil {
		return nil
	}
	var names []string
	for name, entry := range entries {
		if !cursorMCPEntryHasLogin(entry) {
			names = append(names, name)
		}
	}
	return names
}

func cursorJSONEqual(a, b json.RawMessage) bool {
	var av, bv any
	if json.Unmarshal(a, &av) != nil || json.Unmarshal(b, &bv) != nil {
		return string(a) == string(b)
	}
	aj, _ := json.Marshal(av)
	bj, _ := json.Marshal(bv)
	return string(aj) == string(bj)
}

func cursorSlugifyPath(path string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range path {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func cursorMCPLoginCommand(loginDir, dataDir, server string) string {
	server = strings.TrimSpace(server)
	if runtime.GOOS == "windows" {
		return "powershell -NoProfile -Command \"Set-Location -LiteralPath '" + loginDir + "'; $env:CURSOR_DATA_DIR='" + dataDir + "'; cursor-agent mcp login " + server + "\""
	}
	return "cd " + loginDir + " && CURSOR_DATA_DIR=" + dataDir + " cursor-agent mcp login " + server
}

func (m *Manager) readCursorMCPVault(id string) ([]byte, error) {
	if m.opts.Vault == nil {
		return nil, os.ErrNotExist
	}
	name := m.cursorMCPVaultName(id)
	if name == "" {
		return nil, os.ErrNotExist
	}
	s, err := m.opts.Vault.GetStored(name)
	if err != nil || strings.TrimSpace(s) == "" {
		return nil, os.ErrNotExist
	}
	return []byte(s), nil
}

func (m *Manager) writeCursorMCPVault(id, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return m.writeCursorMCPVaultBytes(id, raw)
}

func (m *Manager) writeCursorMCPVaultBytes(id string, raw []byte) error {
	if m.opts.Vault == nil {
		return nil
	}
	name := m.cursorMCPVaultName(id)
	if name == "" {
		return nil
	}
	m.opts.Vault.Set(name, string(raw))
	return nil
}

func copyFile0600(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFile0600(dst, raw)
}

func writeFile0600(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func isCursorAgent(id, command string) bool {
	if strings.EqualFold(strings.TrimSpace(id), "cursor") {
		return true
	}
	base := strings.ToLower(filepath.Base(command))
	return strings.Contains(base, "cursor-agent")
}
