// mcp.go 把这张工单的控制面写进工人自己的配置：Claude 的 mcp-config 文件、Codex 的临时 CODEX_HOME、ZCode 的 session 参数。
// token 只进文件或协议帧，不进命令行参数。文件权限 0600。

package nativeworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const mcpName = "yoyo"

func mcpReady(url, token string) bool {
	return strings.TrimSpace(url) != "" && strings.TrimSpace(token) != ""
}

func bridgeEnv(url, token string) map[string]string {
	return map[string]string{
		"YOYO_MCP_BRIDGE": "1",
		"YOYO_MCP_URL":    url,
		"YOYO_MCP_TOKEN":  token,
	}
}

// writeClaudeMCP 把控制面写进 dir 下的 mcp-config.json，返回路径。url 或 token 为空时返回空路径。
func writeClaudeMCP(dir, url, token, exe string) (string, error) {
	if !mcpReady(url, token) || dir == "" {
		return "", nil
	}
	if exe == "" {
		exe, _ = os.Executable()
	}
	body := map[string]any{
		"mcpServers": map[string]any{
			mcpName: map[string]any{
				"command": exe,
				"args":    []string{},
				"env":     bridgeEnv(url, token),
			},
		},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, ".yoyo-mcp.json")
	if err := writeSecretFile(path, raw); err != nil {
		return "", err
	}
	return path, nil
}

// prepareCodexHome 建一个只属于这张工单的 CODEX_HOME，拷上用户自己的登录文件，再写入控制面。
// 不改用户主目录里的 ~/.codex。
func prepareCodexHome(dir, url, token, exe string) (string, error) {
	if dir == "" {
		return "", nil
	}
	home := filepath.Join(dir, ".yoyo-codex-home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", err
	}
	copyCodexLogin(home)
	if !mcpReady(url, token) {
		return home, nil
	}
	if exe == "" {
		exe, _ = os.Executable()
	}
	var b strings.Builder
	b.WriteString("[mcp_servers.yoyo]\n")
	b.WriteString("command = ")
	b.WriteString(tomlString(exe))
	b.WriteString("\nargs = []\n")
	b.WriteString("env = { YOYO_MCP_BRIDGE = \"1\", YOYO_MCP_URL = ")
	b.WriteString(tomlString(url))
	b.WriteString(", YOYO_MCP_TOKEN = ")
	b.WriteString(tomlString(token))
	b.WriteString(" }\n")
	if err := writeSecretFile(filepath.Join(home, "config.toml"), []byte(b.String())); err != nil {
		return "", err
	}
	return home, nil
}

func copyCodexLogin(home string) {
	src := userCodexHome()
	if src == "" || src == home {
		return
	}
	for _, name := range []string{"auth.json", "config.toml"} {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			continue
		}
		if name == "config.toml" {
			// 用户自己的 mcp_servers 不搬过来，控制面由我们写。
			raw = stripCodexMCP(raw)
		}
		_ = writeSecretFile(filepath.Join(home, name), raw)
	}
}

func userCodexHome() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

func stripCodexMCP(raw []byte) []byte {
	lines := strings.Split(string(raw), "\n")
	var out []string
	skip := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[mcp_servers") {
			skip = true
			continue
		}
		if skip {
			if strings.HasPrefix(trim, "[") {
				skip = false
			} else {
				continue
			}
		}
		out = append(out, line)
	}
	return []byte(strings.Join(out, "\n"))
}

func tomlString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func zcodeMCP(url, token, exe string) []map[string]any {
	if !mcpReady(url, token) {
		return nil
	}
	if exe == "" {
		exe, _ = os.Executable()
	}
	return []map[string]any{{
		"name":    mcpName,
		"command": exe,
		"args":    []string{},
		"env":     bridgeEnv(url, token),
	}}
}

// LaunchArgs 返回这项原生工人的命令行参数。测试用它确认 token 和 bypass 旗标不在 argv 里。
func LaunchArgs(kind, model, effort, resume, mcpPath string) []string {
	switch Kind(kind) {
	case "claude":
		return claudeArgs(model, effort, resume, mcpPath)
	case "codex":
		return []string{"app-server", "--listen", "stdio://"}
	case "zcode":
		return []string{"app-server"}
	default:
		return nil
	}
}
