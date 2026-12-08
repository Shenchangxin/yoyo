package localmodels

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Command 是一次工具包调用。
type Command struct {
	Python string
	Dir    string
	Args   []string
	Env    []string
}

// Runner 执行一次工具包命令。onLine 收到 stdout 的每一行，可以是 nil。
type Runner interface {
	Run(ctx context.Context, cmd Command, onLine func(string)) (int, error)
}

// execRunner 用工具包自带的 Python 启动子进程。
type execRunner struct{}

func (execRunner) Run(ctx context.Context, cmd Command, onLine func(string)) (int, error) {
	proc := exec.Command(cmd.Python, cmd.Args...)
	proc.Dir = cmd.Dir
	proc.Env = cmd.Env
	prepareCommand(proc)
	stdout, err := proc.StdoutPipe()
	if err != nil {
		return 0, err
	}
	stderr, err := proc.StderrPipe()
	if err != nil {
		return 0, err
	}
	if err := proc.Start(); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			killTree(proc.Process)
		case <-done:
		}
	}()
	errBuf := &bytes.Buffer{}
	errDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(errBuf, io.LimitReader(stderr, 32<<10))
		close(errDone)
	}()
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scan.Scan() {
		if onLine != nil {
			onLine(scan.Text())
		}
	}
	scanErr := scan.Err()
	<-errDone
	waitErr := proc.Wait()
	close(done)
	if scanErr != nil && waitErr == nil {
		waitErr = scanErr
	}
	if waitErr == nil {
		return 0, nil
	}
	if ee, ok := waitErr.(*exec.ExitError); ok {
		if tail := strings.TrimSpace(errBuf.String()); tail != "" {
			return ee.ExitCode(), fmt.Errorf("%s", tail)
		}
		return ee.ExitCode(), nil
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	return 0, waitErr
}

// commandEnv 丢掉用户的 PYTHON* 和工具包自己的目录变量，再钉上这一份家目录。
// EngineMirror 是推理引擎包的镜像父目录。工具包按「这个地址/文件名」下载，文件名与引擎锁里的 name 一致。
// 必须是不带查询串和片段的 http(s) 地址。空着就仍用清单里的原地址。
const EngineMirror = "https://www.modelscope.ai/datasets/yoyo-agent/yoyo/resolve/master/engines"

func commandEnv(stateDir, toolsDir, moduleDir, region, regionFile, netDir string) []string {
	drop := map[string]bool{
		"PYTHONHOME": true, "PYTHONSTARTUP": true, "PYTHONINSPECT": true, "PYTHONPATH": true,
		"PYTHONUTF8": true, "PYTHONIOENCODING": true, "PYTHONUNBUFFERED": true,
		"LOCALMODELS_STATE": true, "LOCALMODELS_TOOLS_DIR": true,
		"LOCALMODELS_BIFROST_DIR": true, "LOCALMODELS_BIFROST_ADDR": true,
		"SIMPLEX_REGION": true, "SIMPLEX_REGION_FILE": true,
		"LOCALMODELS_ENGINE_MIRROR": true,
	}
	var env []string
	for _, item := range os.Environ() {
		key, _, ok := strings.Cut(item, "=")
		if !ok || drop[strings.ToUpper(key)] {
			continue
		}
		env = append(env, item)
	}
	env = append(env,
		"PYTHONUTF8=1",
		"PYTHONIOENCODING=utf-8",
		"PYTHONDONTWRITEBYTECODE=1",
		// 管道上的 stdout 默认整块缓冲。不关掉的话，jsonl 进度要等缓冲满才到界面。
		"PYTHONUNBUFFERED=1",
		"LOCALMODELS_STATE="+stateDir,
		"LOCALMODELS_TOOLS_DIR="+toolsDir,
	)
	if region != "cn" && region != "global" {
		region = "auto"
	}
	env = append(env, "SIMPLEX_REGION="+region)
	if regionFile != "" {
		env = append(env, "SIMPLEX_REGION_FILE="+regionFile)
	}
	if mirror := engineMirror(); mirror != "" {
		env = append(env, "LOCALMODELS_ENGINE_MIRROR="+mirror)
	}
	// -m localmodels 只在这个目录上才能找到包。netDir 里的 sitecustomize 先被加载。
	switch {
	case netDir != "" && moduleDir != "":
		env = append(env, "PYTHONPATH="+netDir+string(os.PathListSeparator)+moduleDir)
	case moduleDir != "":
		env = append(env, "PYTHONPATH="+moduleDir)
	case netDir != "":
		env = append(env, "PYTHONPATH="+netDir)
	}
	return env
}

func engineMirror() string {
	raw := strings.TrimRight(strings.TrimSpace(EngineMirror), "/")
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(u.Host, "@") {
		return ""
	}
	return raw
}

// ensureNetHook 写一个 sitecustomize：优先 IPv4，连接超时再试几次。
// 工具包从 GitHub 拉推理引擎时，一条连接超时就会放弃整次下载。
// Windows 上再包住 subprocess：目录刷新会调用 nvidia-smi，Python 自己没有控制台时，这个子进程会另开一个黑框。
func ensureNetHook(root string) string {
	dir := filepath.Join(root, "py")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	path := filepath.Join(dir, "sitecustomize.py")
	body := []byte(netHook)
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(body) {
		return dir
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return ""
	}
	return dir
}

const netHook = `import errno
import socket
import sys
import time

_getaddrinfo = socket.getaddrinfo
_connect = socket.create_connection

def _ipv4_first(host, port, family=0, type=0, proto=0, flags=0):
    if family in (0, socket.AF_UNSPEC):
        try:
            found = _getaddrinfo(host, port, socket.AF_INET, type, proto, flags)
        except socket.gaierror:
            found = []
        if found:
            return found
    return _getaddrinfo(host, port, family, type, proto, flags)

def _temporary(exc):
    win = getattr(exc, "winerror", None)
    if win in (10060, 10061, 10065):
        return True
    return exc.errno in (
        errno.ETIMEDOUT,
        errno.ECONNREFUSED,
        errno.EHOSTUNREACH,
        errno.ENETUNREACH,
    )

def _connect_retry(address, timeout=None, source_address=None, *args, **kwargs):
    delay = 0.4
    last = None
    for attempt in range(4):
        try:
            return _connect(address, timeout, source_address, *args, **kwargs)
        except OSError as exc:
            last = exc
            if not _temporary(exc) or attempt == 3:
                raise
            time.sleep(delay)
            delay = min(delay * 2, 4)
    raise last

socket.getaddrinfo = _ipv4_first
socket.create_connection = _connect_retry

if sys.platform == "win32":
    import subprocess

    _Popen = subprocess.Popen
    _CREATE_NEW_CONSOLE = 0x00000010
    _CREATE_NO_WINDOW = 0x08000000

    class _QuietPopen(_Popen):
        def __init__(self, *args, **kwargs):
            flags = int(kwargs.get("creationflags") or 0)
            if flags & _CREATE_NEW_CONSOLE == 0:
                kwargs["creationflags"] = flags | _CREATE_NO_WINDOW
            super().__init__(*args, **kwargs)

    subprocess.Popen = _QuietPopen
`
