// Package acpworker 让任何讲 ACP 的 agent 当 yoyo 工单的工人。
//
// worker.go 拥有一个外部工人：实现 superagent.Worker，第一次有活时才连接（先 resume，再 load，都不行就新建），
// 一个后台循环一轮一轮地发提示，处理取消、单轮超时、长时间没有新动静、空闲回收、崩溃和要求登录。
// 日志归一化在 journal.go，权限在 perm.go，表单提问在 elicit.go，文件读写在 fs.go，会话参数在 prompt.go，进程上限在 pool.go，中途插话在 steer.go。
// 不拥有 agent 的安装、检测和启动方式（buddy），也不拥有控制面（mcpserve）和工单状态（superagent）。
package acpworker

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
	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/diaglog"
	"github.com/Shenchangxin/yoyo/internal/localenv"
	"github.com/Shenchangxin/yoyo/internal/procgroup"
	"github.com/Shenchangxin/yoyo/internal/superagent"
)

// defaultIdle 是空闲多久之后关掉进程。工人对象留着，下次有活再连。
const defaultIdle = 10 * time.Minute

var (
	// errTurnTimeout 是一轮超过 TurnTimeout 时取消的原因。
	errTurnTimeout = errors.New("turn timeout")
	// errStalled 是一轮里 agent 不再发更新，提示也不会自己结束。
	errStalled = errors.New("agent stalled")
	// errSpin 是连续纯打印、这一轮被认定为空转时取消的原因。
	errSpin = errors.New("agent spin")
	// errWorkerClosed 是工人已经关掉后还要连接。
	errWorkerClosed = errors.New("acp worker is closed")
	// quietModel 是没有未完成工具时，多久没有更新就认定模型请求停了。
	quietModel = 3 * time.Minute
	// quietTool 是还有工具没返回时的静默上限。长命令可以没有输出，但不能一直占着工单。
	quietTool = 12 * time.Minute
	// quietTick 是检查静默的间隔。
	quietTick = 2 * time.Second
	// promptQuiet 是 Prompt 返回后还等更新的静默时间。期间有新更新就重新计时。
	promptQuiet = 400 * time.Millisecond
	// promptQuietCap 是这段等待的上限。
	promptQuietCap = 2 * time.Second
)

// Config 是打开一个外部工人需要的全部输入。Spec 来自执行器，其余由 app 填。
type Config struct {
	Spec superagent.WorkerSpec
	// Launch 是 agent 的启动方式。Env 已经是白名单变量加这个 agent 的密钥；Dir 会换成工单目录。
	Launch acp.Launch
	// Dial 连上 agent。为 nil 时用 acp.Dial，测试换成同进程的假 agent。
	Dial func(ctx context.Context, opts acp.Options) (*acp.Client, error)
	// Version 写进 clientInfo。
	Version string
	// MCPURL 和 MCPToken 是控制面的地址和这张工单的 token。任一为空时不给 agent 配控制面。
	MCPURL, MCPToken string
	// MCPDirect 为真时控制面已经写进 agent 自己的配置。session/new 不再带这份服务器，免得盖掉 codemode 之类的设置。
	MCPDirect bool
	// Exe 是 stdio 桥要启动的 yoyo 可执行文件。为空时用 os.Executable。
	Exe string
	// Model 是人为这个 agent 选的模型。为空时用 agent 自己的默认。
	Model string
	// Effort 是人为这个 agent 选的思考强度。为空时不改。
	Effort string
	// Options 是探测到的会话设置。resume/load 不带回这些时，换模型和强度靠它。
	Options []acp.SessionConfigOption
	// HasModels 为真时换模型走 session/set_model，否则改 category 为 model 的设置。
	HasModels bool
	// Approve 决定一次权限请求。为 nil 时一律拒绝。选择题不走这里。
	Approve func(ctx context.Context, req Approval) (bool, error)
	// Ask 把选择题交给人。载荷是 AskDeck 表单 JSON。为 nil 时选择题按跳过处理，不自动选第一项。
	Ask func(ctx context.Context, question string) (string, error)
	// CheckWrite 在 fs 写入前检查路径，返回错误时不写。为 nil 时只按目录限制。
	CheckWrite func(ctx context.Context, path string) error
	// TurnTimeout 是一轮最长多久，0 表示不限。IdleTimeout 是空闲多久后关掉进程，0 时用 10 分钟。
	TurnTimeout, IdleTimeout time.Duration
	// OnAuth 在 agent 要求登录时调用，detail 打过码。
	OnAuth func(detail string)
	// OnRun 在每次连接之后调用，err 为 nil 表示连上了。
	OnRun func(err error)
	// Redact 给要写进日志的错误打码。为 nil 时原样。
	Redact func(string) string
	// OnClose 在工人 Close 之后调用一次。
	OnClose func()
	// Log 记连接诊断，可以为 nil。
	Log func(string)
	// AgentVersion 是这项 agent 的版本，用来决定能不能插话。空串或低于下限时不能插。
	AgentVersion string
}

// Worker 是一张工单上的一个外部 agent。进程可以被回收再重连，对象和日志一直留到工单结束。
type Worker struct {
	cfg  Config
	spec superagent.WorkerSpec
	sess *agentloop.Session
	jr   *journal
	pool *pool

	busy     atomic.Bool
	usedAt   atomic.Int64
	activity atomic.Int64
	heard    atomic.Int64
	holding  atomic.Int32

	mu              sync.Mutex
	idle            *sync.Cond
	queue           []agentloop.UserMessage
	running         bool
	closed          bool
	halted          bool
	turn            int
	client          *acp.Client
	sid             string
	pointer         string
	cancel          context.CancelCauseFunc
	timer           *time.Timer
	steerOK         bool
	hermesSteer     bool
	hooks           *hookRelay
	opencodeOK      bool
	opencodeStarted bool
	opencodeEnded   bool
}

// Open 建一个外部工人。不启动进程，第一次 Followup 时才连接。
func Open(cfg Config) *Worker { return open(cfg, processes) }

// open 建一个记在 p 里的工人。
func open(cfg Config, p *pool) *Worker {
	w := &Worker{cfg: cfg, spec: cfg.Spec, sess: agentloop.NewSession(), pool: p, pointer: strings.TrimSpace(cfg.Spec.Pointer)}
	w.idle = sync.NewCond(&w.mu)
	w.jr = newJournal(w.sess, cfg.Spec.Dir, w.onUsage)
	w.usedAt.Store(time.Now().UnixNano())
	p.track(w)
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

// Steer 在这项声明了插话、当前轮已经 live 时注入同一轮。否则返回假，执行器改用 Followup。
func (w *Worker) Steer(msg agentloop.UserMessage) bool {
	if strings.TrimSpace(msg.Source) == "skill" {
		return false
	}
	w.mu.Lock()
	live := w.running && w.client != nil && w.sid != ""
	c, sid := w.client, w.sid
	w.mu.Unlock()
	if !live || !w.steerCapable() || c == nil {
		return false
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return false
	}
	text = "这是人补充的一句，做完原来的目标。\n" + text
	if !w.inject(c, sid, text) {
		return false
	}
	w.sess.Append(agentloop.EventUser, w.turn, 0, agentloop.UserMessage{Text: msg.Text, Source: "steer"})
	return true
}

// Cancel 停下这一轮：取消提示，客户端会发 session/cancel。keepInbox 为假时清掉还没发的输入。
func (w *Worker) Cancel(cause agentloop.CancelCause, keepInbox bool) {
	w.mu.Lock()
	if !keepInbox {
		w.queue = nil
	}
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel(cause)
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

// Restore 把已存的日志灌回去，回合号接在 turn 后面。之后新开的会话会带上延续说明。
func (w *Worker) Restore(events []agentloop.Event, turn int) {
	w.sess.Restore(events)
	w.mu.Lock()
	if turn > w.turn {
		w.turn = turn
	}
	w.mu.Unlock()
}

// Caps 是外部工人的规则：只催一次，不查计划文件。能插话的厂商在版本够新、且这一侧准备好时 Steer 为真。
func (w *Worker) Caps() superagent.WorkerCaps {
	return superagent.WorkerCaps{Nudges: 1, External: true, Steer: w.steerCapable(), TurnMinutes: int(w.cfg.TurnTimeout / time.Minute)}
}

// Close 在工单结束时调用：取消这一轮、关掉会话和进程，再调 OnClose。重复调用只做一次。
func (w *Worker) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.queue = nil
	cancel := w.cancel
	c := w.client
	w.client, w.sid = nil, ""
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	if cancel != nil {
		cancel(agentloop.CancelCause{Kind: "closed"})
	}
	if c != nil {
		_ = c.Close()
	}
	w.disarmSteer()
	w.pool.forget(w)
	if w.cfg.OnClose != nil {
		w.cfg.OnClose()
	}
	return nil
}

// loop 一轮一轮地发队列里的消息，队列空了就停下并开始计空闲。
func (w *Worker) loop() {
	for {
		w.mu.Lock()
		if w.closed || len(w.queue) == 0 {
			w.running = false
			w.busy.Store(false)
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
		w.mu.Unlock()
		w.usedAt.Store(time.Now().UnixNano())
	}
}

// runTurn 写回合开始和这一轮的输入，发提示，再写回合结束。
func (w *Worker) runTurn(ctx context.Context, turn int, msgs []agentloop.UserMessage) {
	w.sess.Append(agentloop.EventTurnStart, turn, 0, nil)
	for _, msg := range msgs {
		w.sess.Append(agentloop.EventUser, turn, 0, msg)
	}
	w.jr.begin(turn)
	end := w.prompt(ctx, turn, msgs)
	w.jr.finish(end.Kind == "completed")
	if end.Kind == "error" {
		diaglog.Warn("acp worker turn failed", "component", "acp", "ticket", w.spec.TicketID, "agent", w.spec.Agent, "reason", end.Reason)
	}
	w.sess.Append(agentloop.EventTurnEnd, turn, 0, end)
}

// prompt 连上 agent 并发这一轮，返回回合结束。超过 TurnTimeout，或静默超过上限时取消。
func (w *Worker) prompt(ctx context.Context, turn int, msgs []agentloop.UserMessage) agentloop.TurnEnd {
	w.heard.Store(0)
	w.touch()
	w.mu.Lock()
	w.opencodeStarted, w.opencodeEnded = false, false
	w.mu.Unlock()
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
	c, sid, preface, err := w.ensure(ctx, turn)
	if err != nil {
		return w.endFor(ctx, err)
	}
	stop, err := c.Prompt(ctx, sid, promptBlocks(preface, msgs, bool(c.Caps().PromptCapabilities.Image)))
	w.mu.Lock()
	w.opencodeEnded = true
	w.mu.Unlock()
	w.settlePrompt()
	if w.jr.spun() {
		return agentloop.TurnEnd{Kind: "error", Reason: superagent.ReasonAgentSpin}
	}
	if ctx.Err() != nil || err != nil {
		return w.endFor(ctx, err)
	}
	return stopEnd(stop)
}

// settlePrompt 在 Prompt 返回后再等一小段静默，让落在 stopReason 之后的正文进日志。
func (w *Worker) settlePrompt() {
	deadline := time.Now().Add(promptQuietCap)
	last := w.activity.Load()
	for time.Now().Before(deadline) {
		time.Sleep(promptQuiet / 4)
		cur := w.activity.Load()
		if cur != last {
			last = cur
			continue
		}
		if time.Since(time.Unix(0, last)) >= promptQuiet {
			return
		}
	}
}

// watchQuiet 在这一轮不再有更新时取消 ctx。done 关上或 ctx 已取消就退出。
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

// stalled 在静默超过这一轮该等的上限时为真。等人批准或正在替 agent 读写文件时为假。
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

// touch 记下最近一次动静。回放和本轮开始也算，免得刚连上就被当成停住。
func (w *Worker) touch() { w.activity.Store(time.Now().UnixNano()) }

// touchHeard 记下 agent 这一轮确实说过话。只有全程没说过话的静默才丢掉会话编号。
func (w *Worker) touchHeard() {
	w.touch()
	w.heard.Add(1)
}

// endFor 把失败换成回合结束：取消和超时记 aborted；静默记 agent stalled 并丢掉连接；要求登录记 auth_required 并通知 Buddy；进程断开记 agent exited，下一轮重连。
func (w *Worker) endFor(ctx context.Context, err error) agentloop.TurnEnd {
	if ctx.Err() != nil {
		cause := context.Cause(ctx)
		if errors.Is(cause, errSpin) {
			return agentloop.TurnEnd{Kind: "error", Reason: superagent.ReasonAgentSpin}
		}
		if errors.Is(cause, errTurnTimeout) {
			return agentloop.TurnEnd{Kind: "aborted", Reason: superagent.ReasonTurnTimeout}
		}
		if errors.Is(cause, errStalled) {
			fresh := w.heard.Load() == 0
			w.drop()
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
	reason := err.Error()
	if superagent.QuotaLimit(reason) {
		return agentloop.TurnEnd{Kind: "error", Reason: clipRunes(w.redact(reason), 300)}
	}
	if errors.Is(err, acp.ErrAuthRequired) || superagent.Classify(reason) == superagent.ClassLogin {
		w.drop()
		if w.cfg.OnAuth != nil {
			w.cfg.OnAuth(w.redact(reason))
		}
		return agentloop.TurnEnd{Kind: "error", Reason: superagent.ReasonAuthRequired}
	}
	if errors.Is(err, acp.ErrClosed) {
		w.drop()
		if !strings.HasPrefix(reason, "agent exited") {
			reason = "agent exited: " + reason
		}
	}
	if superagent.Classify(reason) == superagent.ClassNewSession {
		w.forgetSession()
	}
	return agentloop.TurnEnd{Kind: "error", Reason: clipRunes(w.redact(reason), 300)}
}

// stopEnd 把 stopReason 换成回合结束。end_turn 和空值算做完；cancelled 中止；其余记 error，原因用稳定短码。
func stopEnd(stop acp.StopReason) agentloop.TurnEnd {
	switch stop {
	case "", acp.StopEndTurn:
		return agentloop.TurnEnd{Kind: "completed"}
	case acp.StopCancelled:
		return agentloop.TurnEnd{Kind: "aborted", Reason: "cancelled"}
	case acp.StopMaxTokens:
		return agentloop.TurnEnd{Kind: "error", Reason: "max_tokens"}
	case acp.StopMaxTurnRequests:
		return agentloop.TurnEnd{Kind: "error", Reason: "max_turn_requests"}
	case acp.StopRefusal:
		return agentloop.TurnEnd{Kind: "error", Reason: "refusal"}
	default:
		return agentloop.TurnEnd{Kind: "error", Reason: "stop_" + string(stop)}
	}
}

// ensure 返回能用的连接。进程不在或已经断了就重连；新会话要带的前言一起返回。
func (w *Worker) ensure(ctx context.Context, turn int) (*acp.Client, string, string, error) {
	w.mu.Lock()
	c, sid := w.client, w.sid
	w.mu.Unlock()
	if c != nil {
		select {
		case <-c.Done():
			w.drop()
		default:
			return c, sid, "", nil
		}
	}
	return w.connect(ctx, turn)
}

// connect 启动 agent、握手、续上或新建会话。新建时按人选的模型换一次，并返回说明块和延续说明。
func (w *Worker) connect(ctx context.Context, turn int) (*acp.Client, string, string, error) {
	if w.stopped() {
		return nil, "", "", errWorkerClosed
	}
	opts := w.cfg.Launch.Options()
	opts.Dir = w.spec.Dir
	opts.Version = w.cfg.Version
	opts.Name = w.spec.Agent
	opts.Log = w.cfg.Log
	opts.KeepChildren = true
	opts.Spare = w.spareListeners
	opts.Handler = acp.Handler{Update: w.onUpdate, Permission: w.onPermission, Elicit: w.onElicit, ReadFile: w.readFile, WriteFile: w.writeFile}
	if extra := w.prepareSteer(); len(extra) > 0 {
		opts.Env = append(append([]string{}, opts.Env...), extra...)
	}
	dial := w.cfg.Dial
	if dial == nil {
		dial = acp.Dial
	}
	c, err := dial(ctx, opts)
	if err != nil {
		w.disarmSteer()
		w.noteRun(err)
		return nil, "", "", err
	}
	caps := c.Caps()
	w.mu.Lock()
	w.opencodeOK = c.Init().SteeringSupported()
	w.mu.Unlock()
	servers := mcpServers(caps, w.cfg.MCPURL, w.cfg.MCPToken, w.exe(), w.cfg.MCPDirect)
	sid, how, resp, err := w.open(ctx, c, caps, servers, extraDirs(caps, w.spec))
	if err != nil {
		_ = c.Close()
		w.disarmSteer()
		if !errors.Is(err, acp.ErrAuthRequired) {
			w.noteRun(err)
		}
		return nil, "", "", err
	}
	preface := ""
	w.applySession(ctx, c, sid, how, resp)
	if how == "new" {
		preface = w.preface(caps, turn)
	}
	w.mu.Lock()
	closed, halted := w.closed, w.halted
	changed := sid != w.pointer
	if !closed && !halted {
		w.client, w.sid, w.pointer = c, sid, sid
	}
	w.mu.Unlock()
	if closed {
		_ = c.Close()
		return nil, "", "", errWorkerClosed
	}
	if halted {
		_ = c.Suspend()
		return nil, "", "", errWorkerClosed
	}
	w.pool.add(w)
	w.usedAt.Store(time.Now().UnixNano())
	if changed && w.spec.OnPointer != nil {
		w.spec.OnPointer(sid)
	}
	w.noteRun(nil)
	diaglog.Info("acp worker connected", "component", "acp", "ticket", w.spec.TicketID, "agent", w.spec.Agent, "session", how)
	return c, sid, preface, nil
}

// onUpdate 把会话更新写进日志，并记下这一轮还有动静。回放只刷新计时，不算 agent 回应了这次提示。
// 连续纯打印被判成空转时取消这一轮。取消放到别的 goroutine，免得读循环在写 session/cancel 时和对方堵住。
func (w *Worker) onUpdate(n acp.SessionNotification, replay bool) {
	if replay {
		w.touch()
	} else {
		w.touchHeard()
	}
	w.noteCommands(n)
	w.noteOpenCode(n, replay)
	w.jr.update(n, replay)
	if replay || !w.jr.consumeSpin() {
		return
	}
	w.mu.Lock()
	gen := w.turn
	cancel := w.cancel
	w.mu.Unlock()
	go func() {
		w.mu.Lock()
		same := w.turn == gen
		w.mu.Unlock()
		if same && cancel != nil {
			cancel(errSpin)
		}
	}()
}

// forgetSession 丢掉外部会话编号并断开当前连接。下一轮新建，而不是再续接一个已经不回话的会话。
func (w *Worker) forgetSession() {
	w.mu.Lock()
	had := w.pointer != ""
	w.pointer = ""
	w.sid = ""
	w.mu.Unlock()
	w.drop()
	if had && w.spec.OnPointer != nil {
		w.spec.OnPointer("")
	}
}

// open 先 resume、再 load（都要对方声明了才试），都不行就新建。连接断了、要求登录或已经取消时不再往下试。
func (w *Worker) open(ctx context.Context, c *acp.Client, caps acp.AgentCapabilities, servers []acp.McpServer, dirs []string) (string, string, acp.NewSessionResponse, error) {
	w.mu.Lock()
	pointer := w.pointer
	w.mu.Unlock()
	if pointer != "" {
		old := acp.LoadSessionRequest{SessionID: pointer, Cwd: w.spec.Dir, McpServers: servers, AdditionalDirectories: dirs}
		if caps.SessionCapabilities.Resume {
			err := c.ResumeSession(ctx, old)
			if err == nil {
				return pointer, "resume", acp.NewSessionResponse{}, nil
			}
			if stopTrying(err) {
				return "", "", acp.NewSessionResponse{}, err
			}
		}
		if caps.LoadSession {
			err := c.LoadSession(ctx, old)
			if err == nil {
				return pointer, "load", acp.NewSessionResponse{}, nil
			}
			if stopTrying(err) {
				return "", "", acp.NewSessionResponse{}, err
			}
		}
	}
	resp, err := c.NewSession(ctx, acp.NewSessionRequest{
		Cwd: w.spec.Dir, McpServers: servers, AdditionalDirectories: dirs, SystemPrompt: systemPrompt(caps, w.spec.System),
	})
	if err != nil {
		return "", "", resp, err
	}
	return resp.SessionID, "new", resp, nil
}

// stopTrying 在连接已断、要求登录或已经取消时为真，换一种续接方式也没用。
func stopTrying(err error) bool {
	return errors.Is(err, acp.ErrClosed) || errors.Is(err, acp.ErrAuthRequired) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// applySession 在新会话以及 resume/load 成功后，按人的选择换模型和思考强度。失败不影响这一轮。
func (w *Worker) applySession(ctx context.Context, c *acp.Client, sid, how string, resp acp.NewSessionResponse) {
	opts := resp.ConfigOptions
	if len(opts) == 0 {
		opts = w.cfg.Options
	}
	hasModels := resp.Models != nil || (how != "new" && w.cfg.HasModels)
	w.applyModel(ctx, c, sid, resp, opts, hasModels)
	w.applyEffort(ctx, c, sid, opts)
}

// applyModel 在人选了模型、且当前不是它时换一次。失败不影响这一轮。
func (w *Worker) applyModel(ctx context.Context, c *acp.Client, sid string, resp acp.NewSessionResponse, opts []acp.SessionConfigOption, hasModels bool) {
	model := strings.TrimSpace(w.cfg.Model)
	if model == "" {
		return
	}
	var err error
	switch {
	case hasModels:
		current := ""
		if resp.Models != nil {
			current = resp.Models.CurrentModelID
		}
		if current != model {
			err = c.SetModel(ctx, sid, model)
		}
	default:
		for _, opt := range opts {
			if opt.Category == "model" {
				if opt.CurrentValue != model {
					err = c.SetConfigOption(ctx, sid, opt.ID, model)
				}
				break
			}
		}
	}
	if err != nil {
		diaglog.Warn("acp worker could not switch model", "component", "acp", "agent", w.spec.Agent, "err", w.redact(err.Error()))
	}
}

// applyEffort 在人选了思考强度时下发，再读回。读回不一致只记诊断。
func (w *Worker) applyEffort(ctx context.Context, c *acp.Client, sid string, opts []acp.SessionConfigOption) {
	effort := strings.TrimSpace(w.cfg.Effort)
	if effort == "" {
		return
	}
	var target *acp.SessionConfigOption
	for i := range opts {
		cat := strings.ToLower(strings.TrimSpace(opts[i].Category))
		id := strings.ToLower(strings.TrimSpace(opts[i].ID))
		if cat == "thought_level" || cat == "effort" || id == "effort" || id == "thought_level" {
			target = &opts[i]
			break
		}
	}
	if target == nil {
		return
	}
	if target.CurrentValue == effort {
		return
	}
	got, err := c.SetConfigOptionRead(ctx, sid, target.ID, effort)
	if err != nil {
		diaglog.Warn("acp worker could not switch effort", "component", "acp", "agent", w.spec.Agent, "err", w.redact(err.Error()))
		return
	}
	for _, opt := range got {
		if opt.ID == target.ID && opt.CurrentValue != "" && opt.CurrentValue != effort {
			diaglog.Warn("acp worker effort did not stick", "component", "acp", "agent", w.spec.Agent, "want", effort, "got", opt.CurrentValue)
		}
	}
}

// preface 是新会话第一条消息前的话：对方不支持 systemPrompt 时的说明块，以及有旧日志时的延续说明。
func (w *Worker) preface(caps acp.AgentCapabilities, turn int) string {
	var parts []string
	if systemPrompt(caps, w.spec.System) == nil && strings.TrimSpace(w.spec.System) != "" {
		parts = append(parts, instructionsBlock(w.spec.System))
	}
	var prior []agentloop.Event
	for _, ev := range w.sess.Events() {
		if ev.Turn < turn {
			prior = append(prior, ev)
		}
	}
	if note := continuationNote(prior); note != "" {
		parts = append(parts, note)
	}
	return strings.Join(parts, "\n\n")
}

// drop 丢掉当前连接并停掉进程，不关会话，下一轮重连时续接。
func (w *Worker) drop() {
	w.mu.Lock()
	c := w.client
	w.client, w.sid = nil, ""
	w.mu.Unlock()
	if c != nil {
		_ = c.Suspend()
		w.pool.remove(w)
	}
	w.disarmSteer()
}

// suspend 在空闲时停掉进程，留着会话编号下次续接。正在跑时什么都不做。
func (w *Worker) suspend() {
	w.mu.Lock()
	if w.running || w.client == nil {
		w.mu.Unlock()
		return
	}
	c := w.client
	w.client, w.sid = nil, ""
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	_ = c.Suspend()
	w.pool.remove(w)
	w.disarmSteer()
	diaglog.Info("acp worker suspended", "component", "acp", "ticket", w.spec.TicketID, "agent", w.spec.Agent)
}

// stopped 在工人已经关掉或在应用退出时停下后为真，这时不再连接。
func (w *Worker) stopped() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed || w.halted
}

// halt 在应用退出时调用：取消这一轮，停掉进程，之后不再连接。不关会话，下次启动还能续接。
func (w *Worker) halt() {
	w.mu.Lock()
	w.halted = true
	w.queue = nil
	cancel := w.cancel
	c := w.client
	w.client, w.sid = nil, ""
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	if cancel != nil {
		cancel(agentloop.CancelCause{Kind: "shutdown"})
	}
	if c != nil {
		_ = c.Suspend()
	}
}

// armIdleLocked 在连着进程时开始计空闲，到点就回收。调用时要已持有锁。
func (w *Worker) armIdleLocked() {
	if w.closed || w.client == nil {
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

// onUsage 把用量交给 OnUsage。
func (w *Worker) onUsage(u acp.UsageUpdate) {
	if w.spec.OnUsage == nil {
		return
	}
	usage := superagent.Usage{Used: u.Used, Size: u.Size}
	if u.Cost != nil {
		usage.Cost, usage.Currency = u.Cost.Amount, u.Cost.Currency
	}
	w.spec.OnUsage(usage)
}

// noteRun 把连接结果交给 OnRun。
func (w *Worker) noteRun(err error) {
	if w.cfg.OnRun != nil {
		w.cfg.OnRun(err)
	}
}

// redact 用 Redact 打码。
func (w *Worker) redact(text string) string {
	if w.cfg.Redact == nil {
		return text
	}
	return w.cfg.Redact(text)
}

// spareListeners 是停下工人时要留下的监听 PID。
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

// exe 是 stdio 桥要启动的程序。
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
