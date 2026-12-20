//go:build windows

package procgroup

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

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
