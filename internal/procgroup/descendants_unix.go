//go:build !windows

package procgroup

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func unixDescendants(root int) []int {
	if kids := procDescendants(root); len(kids) > 0 {
		return kids
	}
	return psDescendants(root)
}

func procDescendants(root int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	children := map[int][]int{}
	for _, ent := range entries {
		pid, err := strconv.Atoi(ent.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile("/proc/" + ent.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(raw)
		i := strings.LastIndex(s, ")")
		if i < 0 {
			continue
		}
		fields := strings.Fields(s[i+2:])
		if len(fields) < 2 {
			continue
		}
		ppid, _ := strconv.Atoi(fields[1])
		children[ppid] = append(children[ppid], pid)
	}
	return walkKids(root, children)
}

func psDescendants(root int) []int {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	children := map[int][]int{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, _ := strconv.Atoi(fields[0])
		ppid, _ := strconv.Atoi(fields[1])
		children[ppid] = append(children[ppid], pid)
	}
	return walkKids(root, children)
}

func walkKids(root int, children map[int][]int) []int {
	var out []int
	var walk func(int)
	walk = func(pid int) {
		for _, kid := range children[pid] {
			out = append(out, kid)
			walk(kid)
		}
	}
	walk(root)
	return out
}
