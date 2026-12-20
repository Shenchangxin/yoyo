//go:build !windows

package buddy

func longPath(path string) string { return path }
