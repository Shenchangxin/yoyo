package localmodels

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// reapDeployments 结束部署目录里还活着的推理引擎。
// 工具包用 nohup 拉起 llama-server，它不挂在 yoyo 进程树上。只认 server.pid，并且镜像名必须是引擎，避免误杀复用了这个编号的别的进程。
func reapDeployments(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "server.pid"))
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil || pid <= 1 {
			continue
		}
		image, ok := processImage(pid)
		if !ok || !engineProcess(image) {
			continue
		}
		killPID(pid)
	}
}

// engineProcess 报告路径是不是本工具包会拉起的推理引擎。
func engineProcess(path string) bool {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
	switch base {
	case "llama-server", "llama-cli", "polystrata", "strata", "whisper-server", "whisper-cli":
		return true
	default:
		return false
	}
}
