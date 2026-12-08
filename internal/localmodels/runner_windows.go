//go:build windows

package localmodels

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"github.com/Shenchangxin/yoyo/internal/osutil"
)

// prepareCommand 把工具包的 Python 放进新进程组，并且不给它分配控制台。
// Yoyo 自己没有控制台。只带 CREATE_NEW_PROCESS_GROUP 时，Windows 会为 python.exe 另开一个黑框，目录刷新结束才消失。
func prepareCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	osutil.HideConsole(cmd)
}

func killTree(proc *os.Process) {
	if proc == nil {
		return
	}
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(proc.Pid))
	osutil.HideConsole(cmd)
	_ = cmd.Run()
	_ = proc.Kill()
}
