//go:build windows

package localmodels

import (
	"encoding/binary"
	"unsafe"

	syswindows "golang.org/x/sys/windows"
)

func processesInDir(dir string) []int {
	if dir == "" {
		return nil
	}
	snap, err := syswindows.CreateToolhelp32Snapshot(syswindows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syswindows.CloseHandle(snap)
	var entry syswindows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := syswindows.Process32First(snap, &entry); err != nil {
		return nil
	}
	var pids []int
	for {
		if cwd, ok := processCwd(entry.ProcessID); ok && dirHolds(dir, cwd) {
			pids = append(pids, int(entry.ProcessID))
		}
		entry.Size = uint32(unsafe.Sizeof(entry))
		if err := syswindows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return pids
}

func cwdForTest(pid int) string {
	cwd, ok := processCwd(uint32(pid))
	if !ok {
		return "unreadable"
	}
	return cwd
}

func processCwd(pid uint32) (string, bool) {
	if pid == 0 {
		return "", false
	}
	h, err := syswindows.OpenProcess(syswindows.PROCESS_QUERY_INFORMATION|syswindows.PROCESS_VM_READ, false, pid)
	if err != nil {
		return "", false
	}
	defer syswindows.CloseHandle(h)
	var info syswindows.PROCESS_BASIC_INFORMATION
	var ret uint32
	if err := syswindows.NtQueryInformationProcess(h, syswindows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), &ret); err != nil || info.PebBaseAddress == nil {
		return "", false
	}
	if unsafe.Sizeof(uintptr(0)) == 8 {
		var wow uintptr
		if err := syswindows.NtQueryInformationProcess(h, syswindows.ProcessWow64Information, unsafe.Pointer(&wow), uint32(unsafe.Sizeof(wow)), &ret); err == nil && wow != 0 {
			return cwd32(h, wow)
		}
	}
	return cwdNative(h, uintptr(unsafe.Pointer(info.PebBaseAddress)))
}

func cwdNative(h syswindows.Handle, peb uintptr) (string, bool) {
	// 本进程的结构体偏移不能拿来读别的进程：嵌套字段的 Offsetof 会变成 0。
	// 64 位 PEB 里 ProcessParameters 在 0x20，参数块里当前目录的 UNICODE_STRING 在 0x38。
	ptr, ok := readUint(h, peb+0x20, 8)
	if !ok || ptr == 0 {
		return "", false
	}
	return readDosPath(h, ptr+0x38, 8)
}

func cwd32(h syswindows.Handle, peb uintptr) (string, bool) {
	// 32 位进程的 PEB 里，ProcessParameters 在 0x10，当前目录的 UNICODE_STRING 在参数块的 0x24。
	ptr, ok := readUint(h, peb+0x10, 4)
	if !ok || ptr == 0 {
		return "", false
	}
	return readDosPath(h, ptr+0x24, 4)
}

func readDosPath(h syswindows.Handle, addr uintptr, ptrBytes int) (string, bool) {
	usSize := 8
	bufOff := 4
	if ptrBytes == 8 {
		usSize = 16
		bufOff = 8
	}
	raw, ok := readBytes(h, addr, usSize)
	if !ok || len(raw) < usSize {
		return "", false
	}
	length := int(binary.LittleEndian.Uint16(raw[:2]))
	if length <= 0 || length > 4096 {
		return "", false
	}
	var buffer uintptr
	if ptrBytes == 8 {
		buffer = uintptr(binary.LittleEndian.Uint64(raw[bufOff : bufOff+8]))
	} else {
		buffer = uintptr(binary.LittleEndian.Uint32(raw[bufOff : bufOff+4]))
	}
	if buffer == 0 {
		return "", false
	}
	body, ok := readBytes(h, buffer, length)
	if !ok {
		return "", false
	}
	return stripNTPath(decodeUTF16(body)), true
}

func readUint(h syswindows.Handle, addr uintptr, n int) (uintptr, bool) {
	raw, ok := readBytes(h, addr, n)
	if !ok || len(raw) < n {
		return 0, false
	}
	if n == 8 {
		return uintptr(binary.LittleEndian.Uint64(raw)), true
	}
	return uintptr(binary.LittleEndian.Uint32(raw)), true
}

func readBytes(h syswindows.Handle, addr uintptr, n int) ([]byte, bool) {
	if n <= 0 {
		return nil, false
	}
	buf := make([]byte, n)
	var got uintptr
	if err := syswindows.ReadProcessMemory(h, addr, &buf[0], uintptr(n), &got); err != nil || got == 0 {
		return nil, false
	}
	return buf[:got], true
}

func decodeUTF16(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	if len(b)%2 == 1 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return syswindows.UTF16ToString(u)
}
