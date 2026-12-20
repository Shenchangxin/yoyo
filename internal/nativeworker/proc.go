// proc.go 拥有原生工人进程的启动和停下：按 Launch 起进程、接上标准输入输出、记下账本，关掉时结束整棵树。
// 不拥有协议握手和回合。

package nativeworker

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/procgroup"
)

// proc 是一个已经启动的原生 CLI。
type proc struct {
	p      *procgroup.Proc
	stdin  io.WriteCloser
	stdout io.ReadCloser
	lines  *lineRW
	stderr *tailBuf
	done   chan struct{}
	spare  func() []int
}

func startProc(launch acp.Launch, dir string) (*proc, error) {
	opts := launch.Options()
	if dir != "" {
		opts.Dir = dir
	}
	cmd := exec.Command(opts.Command, opts.Args...)
	cmd.Dir = opts.Dir
	cmd.Env = opts.Env
	if opts.CmdLine != "" {
		setCmdLine(cmd, opts.CmdLine)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	p, err := procgroup.Start(cmd, procgroup.Options{Hide: true, KeepChildren: true})
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, err
	}
	pr := &proc{p: p, stdin: stdin, stdout: stdout, lines: newLineRW(stdout, stdin), stderr: newTail(4000), done: make(chan struct{})}
	go pr.drain(stderr)
	go func() {
		_ = p.Wait()
		close(pr.done)
	}()
	return pr, nil
}

func (p *proc) drain(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		p.stderr.add(sc.Text())
	}
}

func (p *proc) close() {
	if p == nil {
		return
	}
	_ = p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
	}
	p.stop()
	<-p.done
}

func (p *proc) kill() {
	if p == nil {
		return
	}
	_ = p.stdin.Close()
	p.stop()
	<-p.done
}

func (p *proc) stop() {
	if p == nil || p.p == nil {
		return
	}
	var spare []int
	if p.spare != nil {
		spare = p.spare()
	}
	_ = p.p.KillKeep(spare)
}

func (p *proc) exited() bool {
	if p == nil {
		return true
	}
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// tailBuf 留下 stderr 末尾若干字节。
type tailBuf struct {
	mu  sync.Mutex
	max int
	b   strings.Builder
}

func newTail(max int) *tailBuf { return &tailBuf{max: max} }

func (t *tailBuf) add(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.b.Len() > 0 {
		t.b.WriteByte('\n')
	}
	t.b.WriteString(line)
	if t.b.Len() > t.max {
		s := t.b.String()
		t.b.Reset()
		t.b.WriteString(s[len(s)-t.max:])
	}
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
}

func writeSecretFile(path string, data []byte) error {
	if err := os.MkdirAll(dirOf(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func dirOf(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i < 0 {
		return "."
	}
	return path[:i]
}
