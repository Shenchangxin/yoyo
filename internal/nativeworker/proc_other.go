//go:build !windows

package nativeworker

import "os/exec"

func setCmdLine(cmd *exec.Cmd, line string) {}
