//go:build windows

package localenv

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	afInet                   = 2
	afInet6                  = 23
	tcpTableOwnerPIDListener = 3
	mibTCPStateListen        = 2
)

var (
	modIPHelper             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIPHelper.NewProc("GetExtendedTcpTable")
	modNTDLL                = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryInformation  = modNTDLL.NewProc("NtQueryInformationProcess")
)

func listListeners(context.Context) ([]Listener, error) {
	var out []Listener
	v4, err := tcp4Listeners()
	if err != nil {
		return nil, err
	}
	out = append(out, v4...)
	v6, _ := tcp6Listeners()
	out = append(out, v6...)
	for i := range out {
		out[i].Command = processImage(out[i].PID)
		out[i].Cwd = processCwd(out[i].PID)
		out[i].Args = processArgs(out[i].PID)
	}
	return out, nil
}

func tcp4Listeners() ([]Listener, error) {
	buf, err := extendedTCPTable(afInet)
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, nil
	}
	n := int(binary.LittleEndian.Uint32(buf[:4]))
	const rowSize = 24
	var out []Listener
	for i := 0; i < n; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		state := binary.LittleEndian.Uint32(row[0:4])
		if state != mibTCPStateListen {
			continue
		}
		addr := binary.LittleEndian.Uint32(row[4:8])
		port := ntohs(binary.LittleEndian.Uint32(row[8:12]))
		pid := int(binary.LittleEndian.Uint32(row[20:24]))
		out = append(out, Listener{PID: pid, Port: port, Addr: ipv4(addr)})
	}
	return out, nil
}

func tcp6Listeners() ([]Listener, error) {
	buf, err := extendedTCPTable(afInet6)
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, nil
	}
	n := int(binary.LittleEndian.Uint32(buf[:4]))
	const rowSize = 56
	var out []Listener
	for i := 0; i < n; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		state := binary.LittleEndian.Uint32(row[48:52])
		if state != mibTCPStateListen {
			continue
		}
		port := ntohs(binary.LittleEndian.Uint32(row[20:24]))
		pid := int(binary.LittleEndian.Uint32(row[52:56]))
		out = append(out, Listener{PID: pid, Port: port, Addr: ipv6(row[0:16])})
	}
	return out, nil
}

func extendedTCPTable(family uint32) ([]byte, error) {
	var size uint32
	_, _, _ = procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDListener, 0)
	if size == 0 {
		size = 64 * 1024
	}
	buf := make([]byte, size)
	r, _, err := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDListener, 0)
	if r == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
		buf = make([]byte, size)
		r, _, err = procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDListener, 0)
	}
	if r != 0 {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("GetExtendedTcpTable: %d", r)
	}
	return buf[:size], nil
}

func ntohs(v uint32) int {
	p := uint16(v)
	return int(p>>8 | p<<8)
}

func ipv4(addr uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", byte(addr), byte(addr>>8), byte(addr>>16), byte(addr>>24))
}

func ipv6(b []byte) string {
	if len(b) < 16 {
		return ""
	}
	ip := make(net.IP, 16)
	copy(ip, b)
	return ip.String()
}

func processImage(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [windows.MAX_PATH]uint16
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}

func processCwd(pid int) string {
	params := processParameters(pid)
	if params == nil {
		return ""
	}
	// RTL_USER_PROCESS_PARAMETERS.CurrentDirectory.DosPath 在 64 位上是 0x38。
	return readUnicode(params.handle, params.base+0x38)
}

func processArgs(pid int) string {
	params := processParameters(pid)
	if params == nil {
		return ""
	}
	return readUnicode(params.handle, params.base+0x70)
}

type procParams struct {
	handle windows.Handle
	base   uintptr
}

func processParameters(pid int) *procParams {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		return nil
	}
	var pbi struct {
		Reserved1       uintptr
		PebBaseAddress  uintptr
		Reserved2       [2]uintptr
		UniqueProcessID uintptr
		Reserved3       uintptr
	}
	var n uint32
	r, _, _ := procNtQueryInformation.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&pbi)), uintptr(unsafe.Sizeof(pbi)), uintptr(unsafe.Pointer(&n)))
	if r != 0 || pbi.PebBaseAddress == 0 {
		windows.CloseHandle(h)
		return nil
	}
	var params uintptr
	if !readMem(h, pbi.PebBaseAddress+0x20, unsafe.Pointer(&params), unsafe.Sizeof(params)) || params == 0 {
		windows.CloseHandle(h)
		return nil
	}
	return &procParams{handle: h, base: params}
}

func readUnicode(h windows.Handle, addr uintptr) string {
	var us struct {
		Length    uint16
		MaxLength uint16
		_         uint32
		Buffer    uintptr
	}
	if !readMem(h, addr, unsafe.Pointer(&us), unsafe.Sizeof(us)) || us.Buffer == 0 || us.Length == 0 {
		windows.CloseHandle(h)
		return ""
	}
	buf := make([]uint16, us.Length/2)
	ok := readMem(h, us.Buffer, unsafe.Pointer(&buf[0]), uintptr(us.Length))
	windows.CloseHandle(h)
	if !ok {
		return ""
	}
	return strings.TrimRight(windows.UTF16ToString(buf), "\\/")
}

func readMem(h windows.Handle, addr uintptr, dest unsafe.Pointer, size uintptr) bool {
	var n uintptr
	return windows.ReadProcessMemory(h, addr, (*byte)(dest), size, &n) == nil && n == size
}

func descendants(root int) []int {
	if root <= 0 {
		return nil
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	children := map[uint32][]uint32{}
	if windows.Process32First(snap, &pe) != nil {
		return nil
	}
	for {
		children[pe.ParentProcessID] = append(children[pe.ParentProcessID], pe.ProcessID)
		if windows.Process32Next(snap, &pe) != nil {
			break
		}
	}
	var out []int
	var walk func(uint32)
	walk = func(pid uint32) {
		for _, kid := range children[pid] {
			out = append(out, int(kid))
			walk(kid)
		}
	}
	walk(uint32(root))
	return out
}

func stopPID(pid int, force bool) error {
	if !force {
		cmd := windows.StringToUTF16Ptr(fmt.Sprintf("taskkill /PID %d", pid))
		var si windows.StartupInfo
		var pi windows.ProcessInformation
		si.Cb = uint32(unsafe.Sizeof(si))
		if windows.CreateProcess(nil, cmd, nil, nil, false, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi) == nil {
			_, _ = windows.WaitForSingleObject(pi.Process, 2000)
			windows.CloseHandle(pi.Process)
			windows.CloseHandle(pi.Thread)
			return nil
		}
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func ownPID() int { return os.Getpid() }
