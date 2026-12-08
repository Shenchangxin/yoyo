package localmodels

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestNetHookKeepsRetryAndHidesWindowsChildren 锁住 sitecustomize 仍会重试超时的连接，并且在 Windows 上给子进程带上 CREATE_NO_WINDOW。
func TestNetHookKeepsRetryAndHidesWindowsChildren(t *testing.T) {
	if !strings.Contains(netHook, "socket.create_connection = _connect_retry") {
		t.Fatal("connection retry hook missing")
	}
	if !strings.Contains(netHook, `sys.platform == "win32"`) || !strings.Contains(netHook, "0x08000000") {
		t.Fatal("windows child console suppression missing")
	}
	if runtime.GOOS != "windows" {
		return
	}
	py, err := exec.LookPath("python")
	if err != nil {
		t.Skip("python not on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sitecustomize.py"), []byte(netHook), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py, "-P", "-s", "-c", "import subprocess; proc = subprocess.Popen([__import__('sys').executable, '-c', 'pass'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL); raise SystemExit(proc.wait())")
	cmd.Env = append(os.Environ(), "PYTHONPATH="+dir)
	prepareCommand(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sitecustomize did not run under -P -s: %v\n%s", err, out)
	}
	probe := exec.Command(py, "-P", "-s", "-c", `
import subprocess
seen = {}
base = subprocess.Popen.__bases__[0]
def stop(self, *args, **kwargs):
    seen["flags"] = kwargs.get("creationflags")
    raise OSError("stop")
base.__init__ = stop
try:
    subprocess.Popen(["nvidia-smi"])
except OSError:
    pass
flags = int(seen.get("flags") or 0)
raise SystemExit(0 if flags & 0x08000000 else 1)
`)
	probe.Env = append(os.Environ(), "PYTHONPATH="+dir)
	prepareCommand(probe)
	out, err = probe.CombinedOutput()
	if err != nil {
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		t.Fatalf("child creationflags missing CREATE_NO_WINDOW (exit %s): %v\n%s", strconv.Itoa(code), err, out)
	}
}
