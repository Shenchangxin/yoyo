//go:build !windows

package localmodels

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func cwdForTest(pid int) string {
	switch runtime.GOOS {
	case "linux":
		cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
		if err != nil {
			return "unreadable"
		}
		return cwd
	default:
		return "unreadable"
	}
}

func processesInDir(dir string) []int {
	switch runtime.GOOS {
	case "linux":
		return processesFromProc(dir)
	case "darwin":
		return processesFromLsof(dir)
	default:
		return nil
	}
}

func processesFromProc(dir string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 {
			continue
		}
		cwd, err := os.Readlink("/proc/" + entry.Name() + "/cwd")
		if err != nil || !dirHolds(dir, cwd) {
			continue
		}
		pids = append(pids, pid)
	}
	return pids
}

func processesFromLsof(dir string) []int {
	out, err := exec.Command("lsof", "-n", "-P", "-a", "-d", "cwd", "-F", "pn").Output()
	if err != nil {
		return nil
	}
	var pids []int
	var pid int
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'n':
			if pid > 1 && dirHolds(dir, line[1:]) {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}
