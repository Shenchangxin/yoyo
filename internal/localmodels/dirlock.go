package localmodels

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// releaseDirectory 结束仍把 dir 当作工作目录的进程，并等到目录不再被占用。
// Windows 不允许改名一个正被当作当前目录的文件夹。听写和朗读 sidecar 就停在 kit/modules 里。
func releaseDirectory(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return
	}
	self := os.Getpid()
	killHolders(dir, self)
	if !holdersLeft(dir, self) {
		return
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && holdersLeft(dir, self) {
		killHolders(dir, self)
		time.Sleep(50 * time.Millisecond)
	}
}

func killHolders(dir string, self int) {
	for _, pid := range processesInDir(dir) {
		if pid <= 1 || pid == self {
			continue
		}
		killPID(pid)
	}
}

func holdersLeft(dir string, self int) bool {
	for _, pid := range processesInDir(dir) {
		if pid > 1 && pid != self {
			return true
		}
	}
	return false
}

// dirHolds 为真表示 path 就是 root，或者在 root 里面。旁边的同名前缀不算，比如 kit 不包含 kit.stage。
func dirHolds(root, path string) bool {
	root = strings.TrimRight(filepath.Clean(stripNTPath(root)), `\/`)
	path = strings.TrimRight(filepath.Clean(stripNTPath(path)), `\/`)
	if root == "" || root == "." || path == "" || path == "." {
		return false
	}
	if strings.EqualFold(root, path) {
		return true
	}
	if len(path) <= len(root) || !strings.EqualFold(path[:len(root)], root) {
		return false
	}
	switch path[len(root)] {
	case '\\', '/':
		return true
	default:
		return false
	}
}

func stripNTPath(path string) string {
	path = strings.TrimSpace(path)
	for _, prefix := range []string{`\??\`, `\\?\`} {
		path = strings.TrimPrefix(path, prefix)
	}
	return path
}
