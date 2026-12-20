//go:build darwin

package localenv

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func listListeners(ctx context.Context) ([]Listener, error) {
	cmd := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcn")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil, err
	}
	listeners := parseLsofListeners(string(out))
	if len(listeners) == 0 {
		return listeners, nil
	}
	pids := make([]string, 0, len(listeners))
	seen := map[int]bool{}
	for _, l := range listeners {
		if !seen[l.PID] {
			seen[l.PID] = true
			pids = append(pids, strconv.Itoa(l.PID))
		}
	}
	cwdCmd := exec.CommandContext(ctx, "lsof", "-a", "-d", "cwd", "-Fpn", "-p", strings.Join(pids, ","))
	cwdOut, _ := cwdCmd.Output()
	cwds := parseLsofCwd(string(cwdOut))
	for i := range listeners {
		listeners[i].Cwd = cwds[listeners[i].PID]
		listeners[i].Addr = "127.0.0.1"
		listeners[i].Args = listeners[i].Command
	}
	return listeners, nil
}

func parseLsofListeners(out string) []Listener {
	var listeners []Listener
	pid, command := 0, ""
	seen := map[[2]int]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
			command = ""
		case 'c':
			command = line[1:]
		case 'n':
			port := portFromAddress(line[1:])
			if pid > 0 && port > 0 && !seen[[2]int{pid, port}] {
				seen[[2]int{pid, port}] = true
				listeners = append(listeners, Listener{PID: pid, Port: port, Command: command})
			}
		}
	}
	return listeners
}

func parseLsofCwd(out string) map[int]string {
	cwds := map[int]string{}
	pid := 0
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'n':
			if pid > 0 {
				cwds[pid] = line[1:]
			}
		}
	}
	return cwds
}

func portFromAddress(addr string) int {
	addr = strings.TrimSpace(addr)
	if i := strings.Index(addr, "->"); i >= 0 {
		addr = addr[:i]
	}
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return 0
	}
	port, err := strconv.Atoi(addr[i+1:])
	if err != nil || port <= 0 || port > 65535 {
		return 0
	}
	return port
}

func descendants(root int) []int {
	cmd := exec.Command("ps", "-axo", "pid=,ppid=")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	children := map[int][]int{}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		pid, _ := strconv.Atoi(fields[0])
		ppid, _ := strconv.Atoi(fields[1])
		children[ppid] = append(children[ppid], pid)
	}
	var list []int
	var walk func(int)
	walk = func(pid int) {
		for _, kid := range children[pid] {
			list = append(list, kid)
			walk(kid)
		}
	}
	walk(root)
	return list
}

func stopPID(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	err := syscall.Kill(pid, sig)
	if err == syscall.ESRCH {
		return nil
	}
	return err
}

func ownPID() int { return os.Getpid() }
