//go:build !windows

package initiative

// readDisturbed 在非 Windows 上读不出，按没有打扰处理。
func readDisturbed() bool { return false }
