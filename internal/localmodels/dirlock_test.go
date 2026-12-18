package localmodels

import (
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Shenchangxin/yoyo/internal/osutil"
)

func TestDirHoldsIgnoresSiblingPrefixes(t *testing.T) {
	root := filepath.Join("C:", "Users", "scx", ".yoyo", "runtime", "localmodels", "kit")
	if !dirHolds(root, root+string(filepath.Separator)+"modules") {
		t.Fatal("modules is inside the kit")
	}
	if dirHolds(root, root+".stage") || dirHolds(root, root+".retired") {
		t.Fatal("stage and retired are beside the kit")
	}
	if !dirHolds(root, `\??\`+root) {
		t.Fatal("nt path is the same directory")
	}
	if dirHolds("", root) || dirHolds(root, "") {
		t.Fatal("empty path is not inside")
	}
}

func TestProcessesInDirFindsTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("ping", "-n", "30", "127.0.0.1")
	} else {
		cmd = exec.Command("sleep", "30")
	}
	cmd.Dir = dir
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	osutil.NoConsole(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, pid := range processesInDir(dir) {
			if pid == cmd.Process.Pid {
				return
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("pid %d cwd is not %s (read %q)", cmd.Process.Pid, dir, cwdForTest(cmd.Process.Pid))
		}
		time.Sleep(30 * time.Millisecond)
	}
}
