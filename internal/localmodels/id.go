// Package localmodels 监督本机的 localmodels 工具包。
// 它执行 library 的 status、download、load 和 unload，以及 speech、tts 这两条本地语音命令。
// 推理引擎和语音 sidecar 都不链进本进程。已通过探活的聊天模型由 app 投影成聊天连接。
package localmodels

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// modelIDPattern 与 Linger 的 ValidModelID 相同。拒绝以 - 开头，避免被当成参数。
var modelIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,159}$`)

// ValidModelID 报告 id 能否交给 localmodels library。
func ValidModelID(id string) bool {
	return modelIDPattern.MatchString(id)
}

// ConnectionID 是这颗库模型对应的聊天连接 id。用摘要是因为库 id 含有冒号，Windows 文件名放不下。
func ConnectionID(libraryID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(libraryID)))
	return "local." + hex.EncodeToString(sum[:8])
}

// IsLocalConnection 报告 id 是不是本地模型投影出来的连接。
func IsLocalConnection(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), "local.")
}
