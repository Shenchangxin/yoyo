//go:build windows

// Windows 上用 ShellExecuteExW 的 runas 拉起 NSIS 辅助进程，并在安装结束后启动 Yoyo.exe。

package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Shenchangxin/yoyo/internal/osutil"
)

var (
	shell32               = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW   = shell32.NewProc("ShellExecuteExW")
	seeMaskNoCloseProcess = uint32(0x00000040)
)

type shellExecuteInfoW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         windows.HWND
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     windows.Handle
	LpIDList     uintptr
	LpClass      *uint16
	HKeyClass    windows.Handle
	DwHotKey     uint32
	HIcon        windows.Handle
	HProcess     windows.Handle
}

// hideWindow 给命令加上隐藏窗口、无控制台和新进程组。cmd 为 nil 时直接返回。
func hideWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: uint32(windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP),
	}
}

// startElevatedApply 用 ShellExecuteExW、动词 runas、SEE_MASK_NOCLOSEPROCESS 和 SW_HIDE 启动 exe，参数是 --yoyo-nsis-apply 加 spec 路径。失败返回 "update: administrator approval failed"。
func startElevatedApply(exe, spec string) error {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(nsisApplyArg + ` "` + spec + `"`)
	if err != nil {
		return err
	}
	info := shellExecuteInfoW{
		FMask:        seeMaskNoCloseProcess,
		LpVerb:       verb,
		LpFile:       file,
		LpParameters: params,
		NShow:        windows.SW_HIDE,
	}
	info.CbSize = uint32(unsafe.Sizeof(info))
	r1, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if r1 == 0 {
		return fmt.Errorf("update: administrator approval failed: %w", callErr)
	}
	if info.HProcess != 0 {
		_ = windows.CloseHandle(info.HProcess)
	}
	return nil
}

// waitForPID 等 pid 对应的进程退出。pid 小于等于 0 时睡 3 秒并返回 nil。
// OpenProcess 返回 ERROR_INVALID_PARAMETER 说明进程已经不存在，返回 nil；其他打开错误和等待超时都返回错误，调用方据此放弃安装，避免在旧进程还占着文件时开装。
// timeout 换成毫秒，结果为 0 则用 3000，交给 WaitForSingleObject。
func waitForPID(pid int, timeout time.Duration) error {
	if pid <= 0 {
		time.Sleep(3 * time.Second)
		return nil
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return nil
		}
		return fmt.Errorf("update: open parent process %d: %w", pid, err)
	}
	defer windows.CloseHandle(h)
	ms := uint32(timeout / time.Millisecond)
	if ms == 0 {
		ms = 3000
	}
	event, err := windows.WaitForSingleObject(h, ms)
	if err != nil {
		return fmt.Errorf("update: wait for parent process %d: %w", pid, err)
	}
	if event == uint32(windows.WAIT_TIMEOUT) {
		return fmt.Errorf("update: parent process %d did not exit within %s", pid, timeout)
	}
	return nil
}

// stopRunningInstances 结束 destDir 下除自己以外、镜像路径恰好是 destDir\Yoyo.exe 的进程，连同它们的子进程，返回成功结束的个数。destDir 为空（开发目录布局）时什么也不做。只比对完整路径，不会误伤别处同名的程序。
// destDir 拼上 Yoyo.exe 作为要匹配的镜像路径。
func stopRunningInstances(destDir string) int {
	if destDir == "" {
		return 0
	}
	target := filepath.Join(destDir, "Yoyo.exe")
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	self := uint32(os.Getpid())
	stopped := 0
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if entry.ProcessID == self || !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), filepath.Base(target)) {
			continue
		}
		if !hasImagePath(entry.ProcessID, target) {
			continue
		}
		cmd := exec.Command("taskkill.exe", "/F", "/T", "/PID", strconv.FormatUint(uint64(entry.ProcessID), 10))
		hideWindow(cmd)
		if cmd.Run() == nil {
			stopped++
		}
	}
	return stopped
}

// hasImagePath 报告 pid 对应进程的镜像路径是否等于 want，不分大小写。打不开进程（权限不够或已退出）时返回 false。
// want 先 filepath.Clean 再比较。
func hasImagePath(pid uint32, want string) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(windows.UTF16ToString(buf[:n])), filepath.Clean(want))
}

// runNSISInstaller 隐藏启动安装器，命令行来自 nsisCmdLine，等待结束。安装器失败时直接返回错误，不再拉起 Yoyo；成功后才 launchInstalledYoyo。
// installer 作为命令，并交给 nsisCmdLine。
// destDir 交给 nsisCmdLine，安装结束后交给 launchInstalledYoyo。
func runNSISInstaller(installer, destDir string) error {
	cmd := exec.Command(installer)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
		CmdLine:       nsisCmdLine(installer, destDir),
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := cmd.Wait(); err != nil {
		return err
	}
	launchInstalledYoyo(destDir)
	return nil
}

// launchInstalledYoyo 依次试 destDir/Yoyo.exe、ProgramFiles 下的 Yoyo\Yoyo\Yoyo.exe 和 Yoyo\Yoyo.exe，以及 LOCALAPPDATA\Programs\Yoyo\Yoyo.exe。启动第一个存在的文件。
func launchInstalledYoyo(destDir string) {
	var candidates []string
	if destDir != "" {
		candidates = append(candidates, filepath.Join(destDir, "Yoyo.exe"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates,
			filepath.Join(pf, "Yoyo", "Yoyo", "Yoyo.exe"),
			filepath.Join(pf, "Yoyo", "Yoyo.exe"),
		)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "Programs", "Yoyo", "Yoyo.exe"))
	}
	for _, p := range candidates {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		cmd := exec.Command(p)
		cmd.Dir = filepath.Dir(p)
		osutil.NoConsole(cmd)
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return
		}
	}
}
