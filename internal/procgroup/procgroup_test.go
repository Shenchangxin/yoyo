// procgroup_test.go 锁住 Kill 会结束整棵进程树：测试进程自己扮演父进程和孙进程。

package procgroup

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// helperEnv 告诉测试二进制该扮演哪一层。
const helperEnv = "PROCGROUP_HELPER"

// TestMain 在 helperEnv 设置时扮演父进程或孙进程，否则照常跑测试。
func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^$")
		child.Env = append(os.Environ(), helperEnv+"=child")
		if err := child.Start(); err != nil {
			fmt.Println("error", err)
			os.Exit(2)
		}
		fmt.Println("child", child.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(0)
	case "child":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "owner":
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), helperEnv+"=parent")
		out, err := cmd.StdoutPipe()
		if err != nil {
			fmt.Println("error", err)
			os.Exit(2)
		}
		p, err := Start(cmd, Options{Hide: true, KeepChildren: true})
		if err != nil {
			fmt.Println("error", err)
			os.Exit(2)
		}
		line, err := bufio.NewReader(out).ReadString('\n')
		if err != nil {
			fmt.Println("error", err)
			os.Exit(2)
		}
		fmt.Printf("worker %d %s", p.Pid(), line)
		_ = os.Stdout.Sync()
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestKillEndsGrandchild 锁住 Kill 之后主进程和它派生的孙进程都不在了。
func TestKillEndsGrandchild(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=parent")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Start(cmd, Options{Hide: true})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		_ = p.Kill()
		t.Fatal(err)
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[0] != "child" {
		_ = p.Kill()
		t.Fatalf("helper said %q", line)
	}
	grandchild, _ := strconv.Atoi(fields[1])
	if !alive(grandchild) {
		_ = p.Kill()
		t.Fatal("grandchild did not start")
	}
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("parent still running after Kill")
	}
	deadline := time.Now().Add(5 * time.Second)
	for alive(grandchild) {
		if time.Now().After(deadline) {
			t.Fatalf("grandchild %d survived Kill", grandchild)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p.ExitCode() == 0 {
		t.Fatal("a killed parent should not exit cleanly")
	}
}

func TestKillKeepLeavesSpareChild(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=parent")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Start(cmd, Options{Hide: true, KeepChildren: true})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		_ = p.KillKeep(nil)
		t.Fatal(err)
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[0] != "child" {
		_ = p.KillKeep(nil)
		t.Fatalf("helper said %q", line)
	}
	grandchild, _ := strconv.Atoi(fields[1])
	if !alive(grandchild) {
		_ = p.KillKeep(nil)
		t.Fatal("grandchild did not start")
	}
	if err := p.KillKeep([]int{grandchild}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("parent still running after KillKeep")
	}
	time.Sleep(200 * time.Millisecond)
	if !alive(grandchild) {
		t.Fatal("spare child died with the worker")
	}
	killPID(grandchild)
}

func TestKillKeepReapsAfterParentExit(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=parent")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Start(cmd, Options{Hide: true, KeepChildren: true})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		_ = p.KillKeep(nil)
		t.Fatal(err)
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[0] != "child" {
		_ = p.KillKeep(nil)
		t.Fatalf("helper said %q", line)
	}
	child, _ := strconv.Atoi(fields[1])
	if !alive(child) {
		_ = p.KillKeep(nil)
		t.Fatal("child did not start")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		p.noteLineage()
		if _, ok := p.snapshotLineage()[child]; ok {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := p.cmd.Process.Kill(); err != nil {
		_ = p.KillKeep(nil)
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		_ = p.KillKeep(nil)
		t.Fatal("parent still running")
	}
	time.Sleep(200 * time.Millisecond)
	if err := p.KillKeep(nil); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for alive(child) {
		if time.Now().After(deadline) {
			killPID(child)
			t.Fatalf("leftover child %d survived KillKeep after parent exit", child)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestKillKeepLeavesSpareAfterParentExit(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=parent")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Start(cmd, Options{Hide: true, KeepChildren: true})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		_ = p.KillKeep(nil)
		t.Fatal(err)
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[0] != "child" {
		_ = p.KillKeep(nil)
		t.Fatalf("helper said %q", line)
	}
	child, _ := strconv.Atoi(fields[1])
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		p.noteLineage()
		if _, ok := p.snapshotLineage()[child]; ok {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = p.cmd.Process.Kill()
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		_ = p.KillKeep([]int{child})
		killPID(child)
		t.Fatal("parent still running")
	}
	if err := p.KillKeep([]int{child}); err != nil {
		killPID(child)
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if !alive(child) {
		t.Fatal("spare child died after parent exit")
	}
	killPID(child)
}

func TestForceKillOwnerStopsWorkerAndLeavesSpareChild(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=owner")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(line)
	if len(fields) != 4 || fields[0] != "worker" || fields[2] != "child" {
		t.Fatalf("owner said %q", line)
	}
	worker, _ := strconv.Atoi(fields[1])
	child, _ := strconv.Atoi(fields[3])
	if !alive(worker) || !alive(child) {
		t.Fatal("worker or child did not start")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_, _ = cmd.Process.Wait()
	if runtime.GOOS != "darwin" {
		deadline := time.Now().Add(5 * time.Second)
		for alive(worker) {
			if time.Now().After(deadline) {
				killPID(worker)
				killPID(child)
				t.Fatal("worker survived owner kill")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if !alive(child) {
		t.Fatal("spare child died with the owner")
	}
	killPID(child)
	if alive(worker) {
		killPID(worker)
	}
}
