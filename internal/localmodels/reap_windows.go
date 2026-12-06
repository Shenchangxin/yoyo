//go:build windows

package localmodels

import (
	"os/exec"
	"strconv"

	syswindows "golang.org/x/sys/windows"

	"github.com/Shenchangxin/yoyo/internal/osutil"
)

func processImage(pid int) (string, bool) {
	h, err := syswindows.OpenProcess(syswindows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", false
	}
	defer syswindows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := syswindows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", false
	}
	return syswindows.UTF16ToString(buf[:n]), true
}

func killPID(pid int) {
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	osutil.NoConsole(cmd)
	_ = cmd.Run()
}
