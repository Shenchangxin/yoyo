//go:build !windows

package procgroup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestSweepStopsOrphanWhenStartMatches(t *testing.T) {
	dir := t.TempDir()
	SetLedger(dir)
	t.Cleanup(func() { SetLedger("") })
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	writeRecord(Record{PID: cmd.Process.Pid, Started: startTime(cmd.Process.Pid), Owner: 1 << 30, Dir: dir})
	Sweep()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(cmd.Process.Pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("orphan still alive")
}

func TestSweepLeavesMismatchedStart(t *testing.T) {
	dir := t.TempDir()
	SetLedger(dir)
	t.Cleanup(func() { SetLedger("") })
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	writeRecord(Record{PID: cmd.Process.Pid, Started: 1, Owner: 1 << 30})
	Sweep()
	if !processAlive(cmd.Process.Pid) {
		t.Fatal("mismatched start time was killed")
	}
	if _, err := os.Stat(filepath.Join(dir, strconv.Itoa(cmd.Process.Pid)+".json")); err != nil {
		t.Fatal("mismatched record should stay")
	}
}
