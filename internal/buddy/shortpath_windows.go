//go:build windows

package buddy

import "golang.org/x/sys/windows"

func shortPath(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	n, err := windows.GetShortPathName(p, nil, 0)
	if err != nil || n == 0 {
		return path
	}
	buf := make([]uint16, n)
	n, err = windows.GetShortPathName(p, &buf[0], n)
	if err != nil || n == 0 {
		return path
	}
	return windows.UTF16ToString(buf[:n])
}
