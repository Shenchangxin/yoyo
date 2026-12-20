package localenv

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const helperEnv = "YOYO_LOCALENV_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "listen":
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Println(ln.Addr().(*net.TCPAddr).Port)
		_ = os.Stdout.Sync()
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	case "cdp":
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			os.Exit(2)
		}
		fmt.Println(ln.Addr().(*net.TCPAddr).Port)
		_ = os.Stdout.Sync()
		mux := http.NewServeMux()
		mux.HandleFunc("/json/version", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"Browser":"Chrome","webSocketDebuggerUrl":"ws://127.0.0.1/devtools"}`))
		})
		_ = http.Serve(ln, mux)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestScanFindsTicketListenerOnThisMachine(t *testing.T) {
	dir := t.TempDir()
	cmd, port := startHelper(t, dir, "listen")
	defer cmd.Process.Kill()

	d := NewDetector()
	scope := Scope{TicketID: "tkt-1", Dir: dir, WorkerPIDs: []int{cmd.Process.Pid}}
	first := d.Scan(context.Background(), []Scope{scope})
	if len(first["tkt-1"]) != 0 {
		t.Fatalf("first scan should hide a fresh port: %+v", first)
	}
	var got []Port
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got = d.Scan(context.Background(), []Scope{scope})["tkt-1"]
		if len(got) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(got) == 0 {
		t.Fatal("Windows/local scan listed no ports; empty implementation is not allowed")
	}
	if got[0].Port != port || got[0].URL != fmt.Sprintf("http://localhost:%d", port) {
		t.Fatalf("port = %+v want %d", got[0], port)
	}

	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(d.Scan(context.Background(), []Scope{scope})["tkt-1"]) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("closed listener still listed")
}

func TestScanFindsPythonHTTPServer(t *testing.T) {
	py, err := exec.LookPath("python")
	if err != nil {
		t.Skip("python not on PATH")
	}
	dir := t.TempDir()
	cmd := exec.Command(py, "-m", "http.server", "0", "--bind", "127.0.0.1")
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	// http.server 把地址写到 stderr。端口 0 时有的版本不支持，退回系统分配后再扫。
	_ = stdout
	deadline := time.Now().Add(5 * time.Second)
	var port int
	for time.Now().Before(deadline) {
		for _, l := range mustListeners(t) {
			if l.PID == cmd.Process.Pid {
				port = l.Port
				break
			}
		}
		if port > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if port == 0 {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		cmd = exec.Command(py, "-m", "http.server", "8766", "--bind", "127.0.0.1")
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Process.Kill()
		port = 8766
		time.Sleep(400 * time.Millisecond)
	}
	d := NewDetector()
	scope := Scope{TicketID: "tkt-py", Dir: dir, WorkerPIDs: []int{cmd.Process.Pid}}
	_ = d.Scan(context.Background(), []Scope{scope})
	var got []Port
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got = d.Scan(context.Background(), []Scope{scope})["tkt-py"]
		if len(got) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(got) == 0 {
		t.Fatal("python http.server was not listed")
	}
	if got[0].URL != fmt.Sprintf("http://localhost:%d", got[0].Port) {
		t.Fatalf("url = %s", got[0].URL)
	}
}

func mustListeners(t *testing.T) []Listener {
	t.Helper()
	got, err := listListeners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCDPPortIsNotOpenable(t *testing.T) {
	dir := t.TempDir()
	cmd, port := startHelper(t, dir, "cdp")
	defer cmd.Process.Kill()
	d := NewDetector()
	scope := Scope{TicketID: "tkt-cdp", Dir: dir, WorkerPIDs: []int{cmd.Process.Pid}}
	_ = d.Scan(context.Background(), []Scope{scope})
	time.Sleep(300 * time.Millisecond)
	got := d.Scan(context.Background(), []Scope{scope})["tkt-cdp"]
	for _, p := range got {
		if p.Port == port {
			t.Fatalf("CDP port listed as openable: %+v", p)
		}
	}
}

func TestStopLeavesSiblingProcess(t *testing.T) {
	dir := t.TempDir()
	listener, port := startHelper(t, dir, "listen")
	defer listener.Process.Kill()
	worker := exec.Command(os.Args[0], "-test.run=^$")
	worker.Env = append(os.Environ(), helperEnv+"=listen")
	worker.Dir = t.TempDir()
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	defer worker.Process.Kill()

	if err := Stop(context.Background(), listener.Process.Pid, port); err != nil {
		t.Fatal(err)
	}
	if stillListening(listener.Process.Pid, port) {
		t.Fatal("listener still up")
	}
	if worker.ProcessState != nil && worker.ProcessState.Exited() {
		t.Fatal("stop killed the sibling worker")
	}
	if err := worker.Process.Signal(os.Interrupt); err != nil {
		// Windows Interrupt may fail; alive check below.
	}
	if !pidAlive(worker.Process.Pid) {
		t.Fatal("sibling worker is gone")
	}
}

func startHelper(t *testing.T, dir, kind string) (*exec.Cmd, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"="+kind)
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 32)
	n, err := stdout.Read(buf)
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	var port int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(buf[:n])), "%d", &port); err != nil || port <= 0 {
		_ = cmd.Process.Kill()
		t.Fatalf("helper port %q: %v", buf[:n], err)
	}
	return cmd, port
}
