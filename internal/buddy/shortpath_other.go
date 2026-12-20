//go:build !windows

package buddy

func shortPath(path string) string { return path }
