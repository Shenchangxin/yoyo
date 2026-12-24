// Package nativeworker 让 Claude stream-json、Codex app-server 和 ZCode app-server 当 yoyo 工单的工人。
//
// worker.go 拥有一个原生工人：实现 superagent.Worker，第一次有活时才启动 CLI，一个后台循环一轮一轮地发提示，
// 处理取消、单轮超时、空闲回收和续接。协议分别在 claude.go、codex.go、zcode.go。
// 审批走注入的 Approve，选择题走 Ask，会话仍是 ticket-<id>。
// 不拥有安装和检测（buddy），也不拥有控制面（mcpserve）和工单状态（superagent）。
package nativeworker

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"path/filepath"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/acpworker"
	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/diaglog"
	"github.com/Shenchangxin/yoyo/internal/localenv"
	"github.com/Shenchangxin/yoyo/internal/procgroup"
	"github.com/Shenchangxin/yoyo/internal/superagent"
)

const defaultIdle = 10 * time.Minute

var (
	errTurnTimeout  = errors.New("turn timeout")
	errStalled      = errors.New("agent stalled")
	errWorkerClosed = errors.New("native worker is closed")
	errProtocol     = errors.New("does not speak this protocol")
	errResume       = errors.New("resume rejected")
	// quietModel 是没有未完成工具时，多久没有更新就认定模型请求停了。
	quietModel = 3 * time.Minute
	// quietTool 是还有工具没返回时的静默上限。
	quietTool = 12 * time.Minute
	// quietTick 是检查静默的间隔。
	quietTick = 2 * time.Second
)

// Config 是打开一个原生工人需要的全部输入。
type Config struct {
	Spec   superagent.WorkerSpec
	Kind   string
	Launch acp.Launch
	// CLIVersion 是本机 CLI 的版本，用来决定能不能插话。
	CLIVersion               string
	MCPURL                   string
	MCPToken                 string
	Exe                      string
	Model                    string
	Effort                   string
	Approve                  func(ctx context.Context, req acpworker.Approval) (bool, error)
	Ask                      func(ctx context.Context, question string) (string, error)
	TurnTimeout, IdleTimeout time.Duration
	OnAuth                   func(detail string)
	OnRun                    func(err error)
	Redact                   func(string) string
	OnClose                  func()
	Log                      func(string)
	// OnQuota 在厂商报套餐窗口时调用。阶段 3 接上。
	OnQuota func(raw []byte)
}

// Worker 是一张工单上的一个原生 agent。
type Worker struct {
	cfg  Config
	spec superagent.WorkerSpec
	sess *agentloop.Session
	jr   *journal

	busy     atomic.Bool
	usedAt   atomic.Int64
	activity atomic.Int64
	heard    atomic.Int64
	holding  atomic.Int32

	mu      sync.Mutex
	idle    *sync.Cond
	queue   []agentloop.UserMessage
	running bool
	closed  bool
	halted  bool
	turn    int
	cli     client
	pointer string
	cancel  context.CancelCauseFunc
	timer   *time.Timer
	live    bool
}

// client 是一种原生协议的一次连接。
type client interface {
	connect(ctx context.Context) error
	prompt(ctx context.Context, text string) error
	cancel()
	steer(text string) (ok bool, code string)
	close()
	sid() string
	alive() bool
}

var processes = newPool()

// Open 建一个原生工人。不启动进程，第一次 Followup 时才连接。
func Open(cfg Config) *Worker {
	cfg.Kind = Kind(cfg.Kind)
	if cfg.Kind == "" {
		cfg.Kind = Kind(cfg.Spec.Agent)
	}
	w := &Worker{cfg: cfg, spec: cfg.Spec, sess: agentloop.NewSession(), pointer: strings.TrimSpace(cfg.Spec.Pointer)}
	w.idle = sync.NewCond(&w.mu)
	w.jr = newJournal(w.sess)
	w.jr.onActivity = w.touchHeard
	w.usedAt.Store(time.Now().UnixNano())
	processes.track(w)
	return w
}

var _ superagent.Worker = (*Worker)(nil)

// Followup 把 msg 排进队列。空闲时立刻开一轮，正在跑时等这一轮结束后一起发。
func (w *Worker) Followup(msg agentloop.UserMessage) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.halted {
		return
	}
	w.queue = append(w.queue, msg)
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if !w.running {
		w.running = true
		w.busy.Store(true)
		go w.loop()
	}
}

// Steer 在当前轮已经 live、且这项能插话时注入同一轮。否则返回假，调用方改用 Followup。
func (w *Worker) Steer(msg agentloop.UserMessage) bool {
	if strings.TrimSpace(msg.Source) == "skill" {
		return false
	}
	w.mu.Lock()
	cli := w.cli
	live := w.live && w.running
	w.mu.Unlock()
	if !live || cli == nil || !CanSteer(w.cfg.Kind, w.cfg.CLIVersion) {
		return false
	}
	text := steerText(msg.Text)
	ok, code := cli.steer(text)
	if ok {
		w.sess.Append(agentloop.EventUser, w.turn, 0, agentloop.UserMessage{Text: msg.Text, Source: "steer"})
		return true
	}
	if code == "turn_ended" {
		return false
	}
	return false
}

func steerText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return text
	}
	return "这是人补充的一句，做完原来的目标。\n" + text
}

// Cancel 停下这一轮。keepInbox 为假时清掉还没发的输入。
func (w *Worker) Cancel(cause agentloop.CancelCause, keepInbox bool) {
	w.mu.Lock()
	if !keepInbox {
		w.queue = nil
	}
	cancel := w.cancel
	cli := w.cli
	w.mu.Unlock()
	if cancel != nil {
		cancel(cause)
	}
	if cli != nil {
		cli.cancel()
	}
}

// WhenIdle 阻塞到这一轮和排队的输入都跑完。
func (w *Worker) WhenIdle() {
	w.mu.Lock()
	for w.running {
		w.idle.Wait()
	}
	w.mu.Unlock()
}

// Status 返回 running 或 idle。
func (w *Worker) Status() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running {
		return "running"
	}
	return "idle"
}

// Session 返回归一化的日志。
func (w *Worker) Session() *agentloop.Session { return w.sess }

// Restore 把已存的日志灌回去，回合号接在 turn 后面。
func (w *Worker) Restore(events []agentloop.Event, turn int) {
	w.sess.Restore(events)
	w.mu.Lock()
	if turn > w.turn {
		w.turn = turn
	}
	w.mu.Unlock()
}

// Caps 是原生工人的规则：只催一次，不查计划文件。Claude/Codex 在版本够新时能插话。
func (w *Worker) Caps() superagent.WorkerCaps {
	return superagent.WorkerCaps{
		Nudges: 1, External: true, Steer: CanSteer(w.cfg.Kind, w.cfg.CLIVersion),
		TurnMinutes: int(w.cfg.TurnTimeout / time.Minute),
	}
}

// Close 在工单结束时调用。
func (w *Worker) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.queue = nil
	cancel := w.cancel
	cli := w.cli
	w.cli = nil
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	if cancel != nil {
		cancel(agentloop.CancelCause{Kind: "closed"})
	}
	if cli != nil {
		cli.close()
	}
	processes.forget(w)
	if w.cfg.OnClose != nil {
		w.cfg.OnClose()
	}
	return nil
}

func (w *Worker) loop() {
	for {
		w.mu.Lock()
		if w.closed || len(w.queue) == 0 {
			w.running = false
			w.busy.Store(false)
			w.live = false
			w.armIdleLocked()
			w.idle.Broadcast()
			w.mu.Unlock()
			return
		}
		msgs := w.queue
		w.queue = nil
		w.turn++
		turn := w.turn
		ctx, cancel := context.WithCancelCause(context.Background())
		w.cancel = cancel
		w.mu.Unlock()

		w.runTurn(ctx, turn, msgs)
		cancel(nil)

		w.mu.Lock()
		w.cancel = nil
		w.live = false
		w.mu.Unlock()
		w.usedAt.Store(time.Now().UnixNano())
	}
}

func (w *Worker) runTurn(ctx context.Context, turn int, msgs []agentloop.UserMessage) {
	w.sess.Append(agentloop.EventTurnStart, turn, 0, nil)
	for _, msg := range msgs {
		w.sess.Append(agentloop.EventUser, turn, 0, msg)
	}
	w.jr.begin(turn)
	end := w.prompt(ctx, turn, msgs)
	w.jr.finish()
	if end.Kind == "error" {
		diaglog.Warn("native worker turn failed", "component", "native", "ticket", w.spec.TicketID, "agent", w.spec.Agent, "reason", end.Reason)
	}
	w.sess.Append(agentloop.EventTurnEnd, turn, 0, end)
}

func (w *Worker) prompt(ctx context.Context, turn int, msgs []agentloop.UserMessage) agentloop.TurnEnd {
	w.heard.Store(0)
	w.touch()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(context.Canceled)
	if w.cfg.TurnTimeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeoutCause(ctx, w.cfg.TurnTimeout, errTurnTimeout)
		defer stop()
	}
	done := make(chan struct{})
	defer close(done)
	go w.watchQuiet(ctx, cancel, done)
	cli, err := w.ensure(ctx)
	if err != nil {
		return w.endFor(ctx, err)
	}
	w.mu.Lock()
	w.live = true
	w.mu.Unlock()
	text := promptText(w.spec.System, msgs, turn == 1 && w.pointer == "")
	err = cli.prompt(ctx, text)
	if errors.Is(err, errResume) {
		cli.close()
		w.mu.Lock()
		w.cli = nil
		w.pointer = ""
		w.mu.Unlock()
		if w.spec.OnPointer != nil {
			w.spec.OnPointer("")
		}
		cli, err = w.connect(ctx)
		if err == nil {
			err = cli.prompt(ctx, text)
		}
	}
	if id := cliSid(cli); id != "" {
		w.notePointer(id)
	}
	if ctx.Err() != nil || err != nil {
		return w.endFor(ctx, err)
	}
	return agentloop.TurnEnd{Kind: "completed"}
}

func promptText(system string, msgs []agentloop.UserMessage, first bool) string {
	var b strings.Builder
	if first && strings.TrimSpace(system) != "" {
		b.WriteString("<yoyo-instructions>\n")
		b.WriteString(strings.TrimSpace(system))
		b.WriteString("\n</yoyo-instructions>\n\n")
	}
	for i, msg := range msgs {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(msg.Text)
		for _, p := range msg.Parts {
			if p.URL != "" {
				b.WriteString("\n")
				b.WriteString(p.URL)
			}
		}
	}
	return b.String()
}

func cliSid(cli client) string {
	if cli == nil {
		return ""
	}
	return cli.sid()
}

func (w *Worker) ensure(ctx context.Context) (client, error) {
	w.mu.Lock()
	cli := w.cli
	w.mu.Unlock()
	if cli != nil && cli.alive() {
		return cli, nil
	}
	if cli != nil {
		cli.close()
	}
	return w.connect(ctx)
}

func (w *Worker) connect(ctx context.Context) (client, error) {
	if w.stopped() {
		return nil, errWorkerClosed
	}
	launch, err := w.launch()
	if err != nil {
		w.noteRun(err)
		return nil, err
	}
	var cli client
	switch w.cfg.Kind {
	case "claude":
		cli = newClaude(w, launch)
	case "codex":
		cli = newCodex(w, launch)
	case "zcode":
		cli = newZcode(w, launch)
	default:
		return nil, errProtocol
	}
	if err := cli.connect(ctx); err != nil {
		cli.close()
		w.noteRun(err)
		if errors.Is(err, errResume) {
			w.pointer = ""
			if w.spec.OnPointer != nil {
				w.spec.OnPointer("")
			}
			return w.connect(ctx)
		}
		return nil, err
	}
	w.noteRun(nil)
	w.mu.Lock()
	w.cli = cli
	w.mu.Unlock()
	if id := cli.sid(); id != "" {
		w.notePointer(id)
	}
	return cli, nil
}

func (w *Worker) launch() (acp.Launch, error) {
	l := w.cfg.Launch
	l.Dir = w.spec.Dir
	mcpPath := ""
	switch w.cfg.Kind {
	case "claude":
		path, err := writeClaudeMCP(w.spec.Dir, w.cfg.MCPURL, w.cfg.MCPToken, w.exe())
		if err != nil {
			return acp.Launch{}, err
		}
		mcpPath = path
		l.Args = claudeArgs(w.cfg.Model, w.cfg.Effort, w.pointer, mcpPath)
	case "codex":
		home, err := prepareCodexHome(w.spec.Dir, w.cfg.MCPURL, w.cfg.MCPToken, w.exe())
		if err != nil {
			return acp.Launch{}, err
		}
		if home != "" {
			l.Env = setEnv(l.Env, "CODEX_HOME", home)
		}
		l.Args = []string{"app-server", "--listen", "stdio://"}
	case "zcode":
		l.Args = []string{"app-server"}
	}
	if l.Command == "" {
		return acp.Launch{}, errors.New("native worker: empty command")
	}
	return l, nil
}

func claudeArgs(model, effort, resume, mcpPath string) []string {
	args := []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose", "--include-partial-messages"}
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" {
		args = append(args, "--effort", effort)
	}
	if resume != "" {
		args = append(args, "--resume", resume)
	}
	if mcpPath != "" {
		args = append(args, "--mcp-config", mcpPath)
	}
	return args
}

func (w *Worker) endFor(ctx context.Context, err error) agentloop.TurnEnd {
	if ctx.Err() != nil {
		cause := context.Cause(ctx)
		if errors.Is(cause, errTurnTimeout) {
			return agentloop.TurnEnd{Kind: "aborted", Reason: superagent.ReasonTurnTimeout}
		}
		if errors.Is(cause, errStalled) {
			fresh := w.heard.Load() == 0
			w.dropCLI()
			if fresh {
				w.forgetSession()
			}
			return agentloop.TurnEnd{Kind: "error", Reason: errStalled.Error()}
		}
		var cc agentloop.CancelCause
		if errors.As(cause, &cc) {
			return agentloop.TurnEnd{Kind: "aborted", Reason: cc.Error()}
		}
		return agentloop.TurnEnd{Kind: "aborted", Reason: "cancelled"}
	}
	if err == nil {
		err = errors.New("prompt failed")
	}
	msg := err.Error()
	if w.cfg.Redact != nil {
		msg = w.cfg.Redact(msg)
	}
	if superagent.QuotaLimit(msg) {
		return agentloop.TurnEnd{Kind: "error", Reason: msg}
	}
	if superagent.Classify(msg) == superagent.ClassLogin {
		if w.cfg.OnAuth != nil {
			w.cfg.OnAuth(msg)
		}
		return agentloop.TurnEnd{Kind: "error", Reason: superagent.ReasonAuthRequired}
	}
	if errors.Is(err, errProtocol) {
		return agentloop.TurnEnd{Kind: "error", Reason: errProtocol.Error() + ": " + msg}
	}
	return agentloop.TurnEnd{Kind: "error", Reason: msg}
}

func (w *Worker) watchQuiet(ctx context.Context, cancel context.CancelCauseFunc, done <-chan struct{}) {
	tick := time.NewTicker(quietTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-tick.C:
			if w.stalled() {
				cancel(errStalled)
				return
			}
		}
	}
}

func (w *Worker) stalled() bool {
	if w.holding.Load() > 0 {
		return false
	}
	last := w.activity.Load()
	if last == 0 {
		return false
	}
	limit := quietModel
	if w.jr.unfinished() > 0 {
		limit = quietTool
	}
	return time.Since(time.Unix(0, last)) >= limit
}

func (w *Worker) touch() { w.activity.Store(time.Now().UnixNano()) }

func (w *Worker) touchHeard() {
	w.touch()
	w.heard.Add(1)
}

func (w *Worker) dropCLI() {
	w.mu.Lock()
	cli := w.cli
	w.cli = nil
	w.mu.Unlock()
	if cli != nil {
		cli.close()
	}
}

func (w *Worker) forgetSession() {
	w.mu.Lock()
	w.pointer = ""
	w.mu.Unlock()
	if w.spec.OnPointer != nil {
		w.spec.OnPointer("")
	}
}

func (w *Worker) notePointer(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	w.mu.Lock()
	changed := w.pointer != id
	w.pointer = id
	w.mu.Unlock()
	if changed && w.spec.OnPointer != nil {
		w.spec.OnPointer(id)
	}
}

func (w *Worker) noteRun(err error) {
	if w.cfg.OnRun != nil {
		w.cfg.OnRun(err)
	}
}

func (w *Worker) stopped() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed || w.halted
}

func (w *Worker) exe() string {
	if w.cfg.Exe != "" {
		return w.cfg.Exe
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

func (w *Worker) approve(ctx context.Context, req acpworker.Approval) bool {
	w.holding.Add(1)
	defer w.holding.Add(-1)
	if w.spec.OnAttention != nil {
		w.spec.OnAttention("等批准：" + req.Label())
		defer w.spec.OnAttention("")
	}
	if w.cfg.Approve == nil {
		return false
	}
	ok, err := w.cfg.Approve(ctx, req)
	return err == nil && ok
}

func (w *Worker) armIdleLocked() {
	if w.closed || w.cli == nil {
		return
	}
	d := w.cfg.IdleTimeout
	if d <= 0 {
		d = defaultIdle
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(d, w.suspend)
}

func (w *Worker) suspend() {
	w.mu.Lock()
	if w.closed || w.running {
		w.mu.Unlock()
		return
	}
	cli := w.cli
	w.cli = nil
	w.mu.Unlock()
	if cli != nil {
		cli.close()
	}
}

func (w *Worker) halt() {
	w.mu.Lock()
	w.halted = true
	w.queue = nil
	cancel := w.cancel
	cli := w.cli
	w.cli = nil
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	if cancel != nil {
		cancel(agentloop.CancelCause{Kind: "shutdown"})
	}
	if cli != nil {
		cli.close()
	}
}

func setEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, key) {
			if !found {
				out = append(out, key+"="+value)
				found = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !found {
		out = append(out, key+"="+value)
	}
	return out
}

// CloseAll 在应用退出时停掉所有原生工人进程。
func CloseAll() { processes.closeAll() }

type pool struct {
	mu      sync.Mutex
	workers map[*Worker]bool
}

func newPool() *pool { return &pool{workers: map[*Worker]bool{}} }

func (p *pool) track(w *Worker) {
	p.mu.Lock()
	p.workers[w] = true
	p.mu.Unlock()
}

func (p *pool) forget(w *Worker) {
	p.mu.Lock()
	delete(p.workers, w)
	p.mu.Unlock()
}

func (w *Worker) spareListeners() []int {
	if w == nil {
		return nil
	}
	ports := localenv.NewDetector().PortsNow(context.Background(), localenv.Scope{TicketID: w.spec.TicketID, Dir: w.spec.Dir, WorkerPIDs: ticketWorkerPIDs(w.spec.Dir)})
	out := make([]int, 0, len(ports))
	for _, p := range ports {
		out = append(out, p.PID)
	}
	return out
}

func ticketWorkerPIDs(dir string) []int {
	dir = filepath.Clean(strings.TrimSpace(dir))
	var out []int
	for _, rec := range procgroup.Records() {
		if filepath.Clean(rec.Dir) == dir && rec.PID > 0 {
			out = append(out, rec.PID)
		}
	}
	return out
}

func (p *pool) closeAll() {
	p.mu.Lock()
	ws := make([]*Worker, 0, len(p.workers))
	for w := range p.workers {
		ws = append(ws, w)
	}
	p.mu.Unlock()
	for _, w := range ws {
		w.halt()
	}
}
