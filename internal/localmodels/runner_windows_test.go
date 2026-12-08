//go:build windows

package localmodels

import (
	"os/exec"
	"testing"

	syswindows "golang.org/x/sys/windows"
)

// TestPrepareCommandHidesPythonConsole 要求刷新目录用的 Python 不弹出控制台，同时仍在新进程组里，取消时才能整棵结束。
func TestPrepareCommandHidesPythonConsole(t *testing.T) {
	cmd := exec.Command("python", "-c", "")
	prepareCommand(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow {
		t.Fatal("HideWindow not set")
	}
	flags := cmd.SysProcAttr.CreationFlags
	if flags&syswindows.CREATE_NO_WINDOW == 0 {
		t.Fatal("CREATE_NO_WINDOW not set")
	}
	if flags&syswindows.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Fatal("CREATE_NEW_PROCESS_GROUP not set")
	}
}
