// Package app 是桌面、HTTP 和命令行共用的应用对象。桌面发送和会话 overlay 都进入 agentloop 代理。
package app

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/agentloop/desk"
	"github.com/Shenchangxin/yoyo/internal/artifact"
	"github.com/Shenchangxin/yoyo/internal/browser"
	"github.com/Shenchangxin/yoyo/internal/buddy"
	"github.com/Shenchangxin/yoyo/internal/capability"
	"github.com/Shenchangxin/yoyo/internal/computeruse"
	"github.com/Shenchangxin/yoyo/internal/connector"
	"github.com/Shenchangxin/yoyo/internal/diaglog"
	"github.com/Shenchangxin/yoyo/internal/eval"
	"github.com/Shenchangxin/yoyo/internal/evolve"
	"github.com/Shenchangxin/yoyo/internal/home"
	"github.com/Shenchangxin/yoyo/internal/idol"
	"github.com/Shenchangxin/yoyo/internal/im"
	"github.com/Shenchangxin/yoyo/internal/inbox"
	"github.com/Shenchangxin/yoyo/internal/initiative"
	"github.com/Shenchangxin/yoyo/internal/journal"
	"github.com/Shenchangxin/yoyo/internal/kernel"
	"github.com/Shenchangxin/yoyo/internal/learn"
	"github.com/Shenchangxin/yoyo/internal/localmodels"
	"github.com/Shenchangxin/yoyo/internal/mcpserve"
	"github.com/Shenchangxin/yoyo/internal/memory"
	"github.com/Shenchangxin/yoyo/internal/observe"
	"github.com/Shenchangxin/yoyo/internal/pages"
	"github.com/Shenchangxin/yoyo/internal/personal"
	"github.com/Shenchangxin/yoyo/internal/plugin/mcp"
	wasm "github.com/Shenchangxin/yoyo/internal/plugin/wasm"
	"github.com/Shenchangxin/yoyo/internal/poi"
	"github.com/Shenchangxin/yoyo/internal/profile"
	"github.com/Shenchangxin/yoyo/internal/project"
	"github.com/Shenchangxin/yoyo/internal/runtime"
	"github.com/Shenchangxin/yoyo/internal/safeguard"
	"github.com/Shenchangxin/yoyo/internal/schedule"
	"github.com/Shenchangxin/yoyo/internal/session"
	"github.com/Shenchangxin/yoyo/internal/skin"
	"github.com/Shenchangxin/yoyo/internal/superagent"
	"github.com/Shenchangxin/yoyo/internal/trace"
	"github.com/Shenchangxin/yoyo/internal/update"
	"github.com/Shenchangxin/yoyo/internal/vault"
	"github.com/Shenchangxin/yoyo/internal/version"
	"github.com/Shenchangxin/yoyo/internal/video"
)

// runSlot 是一个会话正在跑或刚跑完的槽。cancel 留给 StopTurn。
type runSlot struct {
	cancel   context.CancelFunc
	started  time.Time
	lastTool string
	// done 在模型循环返回时立刻置位。槽还留在表里，所以第二次发送仍然入队，
	// 回合后的 StageACE 和线程索引可以做完。Running 此时已经为假：界面见过 turn_end，迟到的轮询不能把转圈重新点亮。
	done bool
}

// MCPServerConfig 是一个 MCP 服务的名字、命令、参数或 HTTP 端点。
type MCPServerConfig struct {
	Name     string   `yaml:"name" json:"name"`
	Command  string   `yaml:"command" json:"command"`
	Args     []string `yaml:"args" json:"args"`
	Endpoint string   `yaml:"endpoint,omitempty" json:"endpoint,omitempty"`
}

// Config 是写进配置文件的应用设置。
type Config struct {
	Provider       string `yaml:"provider" json:"provider"`
	Model          string `yaml:"model" json:"model"`
	BaseURL        string `yaml:"base_url" json:"base_url"`
	Workspace      string `yaml:"workspace" json:"workspace"`
	VideoWorkspace string `yaml:"video_workspace" json:"video_workspace"`
	// LocalModelsDir 是引擎工具包和模型权重的目录。空则用 runtime/localmodels。
	LocalModelsDir          string            `yaml:"local_models_dir,omitempty" json:"local_models_dir,omitempty"`
	AutoAllow               bool              `yaml:"auto_allow" json:"auto_allow"`
	MaxBudgetUSD            float64           `yaml:"max_budget_usd" json:"max_budget_usd"`
	USDPerMTok              float64           `yaml:"usd_per_mtok" json:"usd_per_mtok"`
	Models                  []string          `yaml:"models" json:"models"`
	MCP                     []MCPServerConfig `yaml:"mcp" json:"mcp"`
	CloseToTray             bool              `yaml:"close_to_tray" json:"close_to_tray"`
	CompanionEnabled        bool              `yaml:"companion_enabled" json:"companion_enabled"`
	UpdateURL               string            `yaml:"update_url" json:"update_url"`
	UpdateAutoCheck         bool              `yaml:"update_auto_check" json:"update_auto_check"`
	Locale                  string            `yaml:"locale" json:"locale"`
	Keymap                  map[string]string `yaml:"keymap" json:"keymap"`
	AlwaysOnTop             bool              `yaml:"always_on_top" json:"always_on_top"`
	StartAtLogin            bool              `yaml:"start_at_login" json:"start_at_login"`
	NotificationsEnabled    bool              `yaml:"notifications_enabled" json:"notifications_enabled"`
	NotifyWhenUnfocusedOnly bool              `yaml:"notify_when_unfocused_only" json:"notify_when_unfocused_only"`
	UIScale                 float64           `yaml:"ui_scale" json:"ui_scale"`
	ShowThinking            bool              `yaml:"show_thinking" json:"show_thinking"`
	TranscriptView          string            `yaml:"transcript_view" json:"transcript_view"`
	CollapseTiming          string            `yaml:"collapse_timing" json:"collapse_timing"`
	UpdateChannel           string            `yaml:"update_channel" json:"update_channel"`
	Theme                   string            `yaml:"theme" json:"theme"`
	PaletteDark             string            `yaml:"palette_dark" json:"palette_dark"`
	PaletteLight            string            `yaml:"palette_light" json:"palette_light"`
	Skin                    string            `yaml:"skin" json:"skin"`
	GateMode                string            `yaml:"gate_mode" json:"gate_mode"`
	// CrashResume 为真时，重新打开后会把队列里剩下的回合接着跑。配置文件里没有该键时保持默认的真。
	CrashResume          bool                `yaml:"crash_resume" json:"crash_resume"`
	SessionRetentionDays int                 `yaml:"session_retention_days" json:"session_retention_days"`
	SearchURL            string              `yaml:"search_url" json:"search_url"`
	SearchKey            string              `yaml:"search_key" json:"search_key"`
	ContextWindow        int                 `yaml:"context_window" json:"context_window"`
	Packs                map[string]PackPref `yaml:"packs,omitempty" json:"packs,omitempty"`
	Skills               SkillsConfig        `yaml:"skills,omitempty" json:"skills,omitempty"`
	Log                  LogConfig           `yaml:"log,omitempty" json:"log,omitempty"`
	Paused               bool                `yaml:"paused" json:"paused"`
	Desk                 DeskConfig          `yaml:"desk,omitempty" json:"desk,omitempty"`
	Buddies              BuddiesConfig       `yaml:"buddies,omitempty" json:"buddies,omitempty"`
}

// SkillsConfig 是技能自动调用的可选设置。AutoInvoke 取 off、hint 或 on，默认 on。
type SkillsConfig struct {
	AutoInvoke         string `yaml:"auto_invoke,omitempty" json:"auto_invoke,omitempty"`
	CatalogBudgetChars int    `yaml:"catalog_budget_chars,omitempty" json:"catalog_budget_chars,omitempty"`
}

// LogConfig 是诊断日志的级别、调试分类、滚动上限和 OTEL 端点。
type LogConfig struct {
	Level        string   `yaml:"level,omitempty" json:"level,omitempty"`
	Debug        []string `yaml:"debug,omitempty" json:"debug,omitempty"`
	MaxSizeMB    int      `yaml:"max_size_mb,omitempty" json:"max_size_mb,omitempty"`
	MaxFiles     int      `yaml:"max_files,omitempty" json:"max_files,omitempty"`
	MaxAgeDays   int      `yaml:"max_age_days,omitempty" json:"max_age_days,omitempty"`
	OTELEndpoint string   `yaml:"otel_endpoint,omitempty" json:"otel_endpoint,omitempty"`
}

// App 是桌面、HTTP 和命令行共用的应用对象，持有内核、会话、队列和 Hub。
type App struct {
	Home         *home.Dir
	Kernel       *kernel.Context
	CAS          *artifact.Store
	Refs         *artifact.Refs
	Traces       *trace.Store
	Caps         *capability.Broker
	Gate         *capability.Gate
	Hub          *Hub
	Threads      *session.Manager
	Vault        *vault.Store
	Journal      *journal.Log
	WASM         *wasm.Host
	MCP          *mcp.Host
	Eval         *eval.Engine
	Evolve       *evolve.Engine
	Archive      *evolve.Archive
	Config       Config
	BundledEvals string
	wasmPub      ed25519.PublicKey

	mu   sync.Mutex
	runs map[string]*runSlot

	reachSched reachSchedule

	deskMu sync.Mutex
	desk   *desk.Host
	orch   *superagent.Runtime
	// orchShut 在 Close 停掉编排之后为真。关闭途中还会有工人回调进来，不能让它们把数据库重新打开。
	orchShut bool

	briefMu     sync.Mutex
	briefSig    string
	briefCached TodayBrief
	briefBusy   bool

	reachMu sync.Mutex
	// noticeSink 是桌面层装上的系统通知出口，见 reach_notice.go。
	noticeMu   sync.Mutex
	noticeSink func(ReachNotice) bool

	bookMu   sync.Mutex
	book     *initiative.Store
	deskOnce sync.Once
	deskStop chan struct{}
	// deskDone 在送达循环真正退出后关闭。stopDeskLoop 等它，Close 返回后就不会再有迟到的写盘。
	deskDone   chan struct{}
	deskSeen   initiative.Briefing
	deskSeenAt time.Time

	// clock 记着每一档简报最近一次去写的时刻和是否还在写。只在内存里。
	clockMu sync.Mutex
	clock   map[string]briefTry
	// routines 是跑完、还没经过开口门送到的例行结果。
	routineMu sync.Mutex
	routines  []routineResult
	// imh 是 IM 主通道：绑定、短编号、安静时段里攒着的消息。
	imh imHomeBox

	// words 是每条主会话里当事人最近亲手写的几句话。路由记忆时拿它核对：不出自这几句的，不算当事人说的。
	wordsMu sync.Mutex
	words   map[string][]string

	shapeMu   sync.Mutex
	lastShape map[string]runtime.ShapeReport
	usageMu   sync.Mutex
	lastUsage map[string]any

	queueMu sync.Mutex
	queue   map[string][]QueuedTurn
	steers  map[string][]string

	askMu  sync.Mutex
	askAns map[string]string

	Memory     *memory.Store
	Poi        *poi.Store
	Schedule   *schedule.Service
	Projects   *project.Store
	Inbox      *inbox.Store
	Connectors *connector.Broker
	Personal   *personal.Engine
	Pages      pages.Catalog
	Learn      *learn.Store
	// learnView 记着每段学习对话里学习者正在看的阅读位置：会话 id 对 learnViewport。只在内存里。
	learnView  sync.Map
	Profiles   *profile.Store
	Browser    *browser.Host
	Computer   *computeruse.Host
	Observe    *observe.Tracer
	Log        *diaglog.Logger
	Video      *video.Engine
	Skins      *skin.Store
	Idols      *idol.Store
	IM         *im.Runtime
	imLaneMu   sync.Mutex
	imLanes    map[string]*sync.Mutex
	idolMu     sync.Mutex
	idolCancel context.CancelFunc
	schedStop  chan struct{}
	updateStop chan struct{}
	upd        *updateState
	updMu      sync.Mutex // 护着 upd 的惰性创建，见 updLoad 和 updEnsure。

	evalMu     sync.Mutex
	lastEval   eval.RunReport
	evolveMu   sync.Mutex
	lastEvolve evolve.CycleResult

	stateMu    sync.Mutex
	stateEpoch int64
	stateSubs  map[chan StateChange]struct{}

	agentWatch sync.Map
	agentSess  sync.Map

	// buddies 管外部 agent 的目录、安装、探测和登录；buddyMu 护着 Config.Buddies 的读写。
	buddies *buddy.Manager
	// local 是本机推理工具包和已启动的聊天模型。localMu 护着投影指纹，进度事件不重复写连接库。
	local         *localmodels.Library
	localMu       sync.Mutex
	localReady    string
	localReadySet bool
	buddyMu       sync.Mutex
	// control 是外部工人调 orchestrator_* 的控制面，第一次登记时才监听本机回环地址。
	control *mcpserve.Server
	// buddyDial 换掉连 agent 的方式，探测、健康检查和外部工人都用它；nil 时启动真进程。测试换成同进程的假 agent。
	buddyDial func(ctx context.Context, opts acp.Options) (*acp.Client, error)
	// buddyLog 记着每项最后写进诊断日志的状态。
	buddyLog buddyStates
	// lead 是这个进程在选主里的位置：谁跑后台、跟读到哪里。见 lead.go。
	lead leadBox

	// memWrites 是这一轮路由记下或改口、还没写成回执的记忆，按会话。memPinSig 是每条会话上一次给人看过的常驻画像。见 memory_seen.go。
	memSeenMu sync.Mutex
	memWrites map[string][]memWrote
	memPinSig map[string]string
}

// Open 打开数据根目录并装配应用对象。
// tcb fiber 里依次 Provide cas、journal、eval、vault、capability。同名已经注册则失败返回，不覆盖。
// CrashResume 为真时，restoreRuns 之后对队列里还有回合的会话调用 resumeCrashed。
// root 传给 home.Open。
// bundledEvals 传给 eval.NewEngine，并写入 BundledEvals。
func Open(root, bundledEvals string) (*App, error) {
	return openAt(root, bundledEvals, "")
}

// openAt 是 Open 和 OpenManaged 共用的装配。role 为空时后台在这里就跑起来；否则等选主，见 lead.go。
func openAt(root, bundledEvals, role string) (*App, error) {
	h, err := home.Open(root)
	if err != nil {
		return nil, err
	}
	j, err := journal.Open(h.Journal())
	if err != nil {
		return nil, err
	}
	arch, err := evolve.OpenArchive(h.Archive())
	if err != nil {
		return nil, err
	}
	cfg := Config{
		Provider:             "openai",
		Model:                "gpt-4.1-mini",
		BaseURL:              "https://api.openai.com/v1",
		Workspace:            "",
		AutoAllow:            false,
		NotificationsEnabled: true,
		CompanionEnabled:     true,
		UpdateAutoCheck:      true,
		UIScale:              1,
		UpdateChannel:        string(update.DefaultChannel),
		Theme:                "system",
		CrashResume:          true,
		SessionRetentionDays: 30,
		GateMode:             capability.GateManual,
	}
	if b, err := os.ReadFile(h.Config()); err == nil {
		raw := map[string]any{}
		_ = yaml.Unmarshal(b, &raw)
		_ = yaml.Unmarshal(b, &cfg)
		if _, ok := raw["notifications_enabled"]; !ok {
			cfg.NotificationsEnabled = true
		}
		if _, ok := raw["companion_enabled"]; !ok {
			cfg.CompanionEnabled = true
		}
		cfg.UIScale = snapUIScale(cfg.UIScale)
		if cfg.UpdateChannel == "" {
			cfg.UpdateChannel = string(update.DefaultChannel)
		}
		if _, ok := raw["update_auto_check"]; !ok {
			cfg.UpdateAutoCheck = true
		}
		if cfg.GateMode == "" {
			cfg.GateMode = capability.GateManual
		}
		if _, ok := raw["crash_resume"]; !ok {
			cfg.CrashResume = true
		}
		if _, ok := raw["session_retention_days"]; !ok {
			cfg.SessionRetentionDays = 30
		}
	}
	cfg.NormalizeAppearance()
	filledDefault := applyDefaultWorkspace(h, &cfg)
	filledVideo := applyDefaultVideoWorkspace(h, &cfg)
	k := kernel.New()
	allow := []capability.Level{capability.ReadWorkspace, capability.WriteWorkspace}
	if cfg.AutoAllow {
		allow = append(allow, capability.Shell)
	}
	gate := capability.NewGate()
	a := &App{
		Home:         h,
		Kernel:       k,
		CAS:          artifact.NewStore(h.CAS()),
		Refs:         artifact.NewRefs(h.Refs()),
		Traces:       trace.NewStore(h.Sessions()),
		Gate:         gate,
		Hub:          NewHub(),
		Threads:      session.NewManager(h.Sessions()),
		Vault:        vault.New(h.Root),
		Journal:      j,
		WASM:         wasm.NewHost(),
		MCP:          mcp.NewHost(),
		Eval:         eval.NewEngine(bundledEvals),
		Archive:      arch,
		Config:       cfg,
		BundledEvals: bundledEvals,
		runs:         map[string]*runSlot{},
		lastShape:    map[string]runtime.ShapeReport{},
		askAns:       map[string]string{},
		Skins:        skin.NewStore(h.Skins()),
	}
	opened := false
	defer func() {
		if !opened {
			_ = a.Close()
		}
	}()
	idols, err := idol.Open(h.Idols())
	if err != nil {
		return nil, err
	}
	a.Idols = idols
	a.attachLogger()
	a.Hub.Overflow = filepath.Join(h.Sessions(), "_overflow")
	a.MCP.Roots = []string{a.Workspace()}
	if a.Log != nil {
		a.MCP.StderrDir = filepath.Join(a.Home.Logs(), "mcp")
	}
	a.initQueue()
	a.loadKeymapFile()
	for _, srv := range cfg.MCP {
		if srv.Name == "" {
			continue
		}
		if srv.Endpoint != "" {
			if err := a.MCP.StartHTTP(srv.Name, srv.Endpoint); err != nil {
				diaglog.Error("mcp start http failed", "component", "mcp", "name", srv.Name, "err", err)
			} else {
				diaglog.Info("mcp started", "component", "mcp", "name", srv.Name, "transport", "http")
			}
			continue
		}
		if srv.Command == "" {
			continue
		}
		if err := a.MCP.Start(srv.Name, srv.Command, srv.Args); err != nil {
			diaglog.Error("mcp start failed", "component", "mcp", "name", srv.Name, "err", err)
		} else {
			diaglog.Info("mcp started", "component", "mcp", "name", srv.Name, "transport", "stdio")
		}
	}
	a.Caps = capability.NewBroker(capability.AutoPolicy{Allow: allow}, a.approve)
	a.restoreRuns()
	a.Gate.SetOnOffer(func(o capability.Offer) {
		ev := trace.Event{
			TS:        time.Now().UTC(),
			Type:      trace.TypeApproval,
			Source:    "gate",
			SessionID: o.Request.SessionID,
			Payload: map[string]any{
				"id": o.ID, "action": o.Request.Action, "command": o.Request.Command,
				"path": o.Request.Path, "level": string(o.Request.Level),
			},
		}
		if a.Traces != nil && o.Request.SessionID != "" {
			_ = a.Traces.Append(ev)
		}
		a.Hub.Publish(ev)
		if a.Threads != nil && o.Request.SessionID != "" && a.Gate != nil {
			var offers []session.PendingApproval
			for _, p := range a.Gate.Pending() {
				if p.Request.SessionID != o.Request.SessionID {
					continue
				}
				offers = append(offers, session.PendingApproval{
					ID: p.ID, Action: p.Request.Action, Level: string(p.Request.Level),
					Path: p.Request.Path, Command: p.Request.Command,
				})
			}
			a.Threads.SetApprovals(o.Request.SessionID, offers)
		}
		a.imApproval(o)
	})
	a.Evolve = &evolve.Engine{
		CAS:       a.CAS,
		Refs:      a.Refs,
		Eval:      a.Eval,
		Journal:   a.Journal,
		Archive:   a.Archive,
		Kernel:    a.Kernel,
		TrialRoot: h.EvalRuns(),
	}
	if k := os.Getenv("YOYO_WASM_PUBKEY"); k != "" {
		if pub, err := wasm.ParseKey(k); err == nil {
			a.wasmPub = pub
		}
	}
	if _, err := a.Kernel.Plugin("tcb", func(c *kernel.Context) error {
		if err := c.Provide("cas", a.CAS); err != nil {
			return err
		}
		if err := c.Provide("journal", a.Journal); err != nil {
			return err
		}
		if err := c.Provide("eval", a.Eval); err != nil {
			return err
		}
		if err := c.Provide("vault", a.Vault); err != nil {
			return err
		}
		return c.Provide("capability", a.Caps)
	}); err != nil {
		return nil, err
	}
	if err := a.Seed(); err != nil {
		return nil, err
	}
	if filledDefault || filledVideo {
		_ = a.SaveConfig()
	}
	a.lead.role = role
	if err := a.openPersonal(); err != nil {
		return nil, err
	}
	if err := a.openIM(); err != nil {
		return nil, err
	}
	if err := a.openVideo(); err != nil {
		return nil, err
	}
	a.configurePwsh()
	a.configureBuddies()
	if a.crashResume() {
		a.resumeCrashed()
	}
	a.SweepExpiredSessions()
	a.sealBriefs()
	a.configureLocalModels()
	go a.warmModelCatalog()
	a.startUpdateLoop()
	diaglog.Info("app open", "component", "boot", "home", h.Root, "isolated", isolated(), "isolation_kind", isolationKind(), "crash_resume", a.crashResume())
	opened = true
	return a, nil
}

// approve 按门禁模式决定能力请求：跳过、自动放行只读、自动允许，或交给 Gate 询问。会话级同意会记进该会话的能力。
// ctx 传给 Gate.Ask。
// req 用来读 Level、Action、ForceAsk 和 SessionID，并传给 RequestUnsafe 和 Gate.Ask。
func (a *App) approve(ctx context.Context, req capability.Request) (capability.Decision, error) {
	mode := capability.ParseGateMode(a.Config.GateMode)
	if mode == capability.GateSkip && !capability.NeverAlways(req.Level) && !capability.NeverAlwaysAction(req.Action) && !req.ForceAsk {
		return capability.Always, nil
	}
	if mode == capability.GateAutoSafe {
		if unsafe, why := safeguard.RequestUnsafe(req); unsafe {
			return capability.Deny, fmt.Errorf("autosafe: %s", why)
		}
		if req.Level == capability.ReadWorkspace || req.Level == capability.ReadConnector {
			if !req.ForceAsk {
				return capability.Once, nil
			}
		}
	}
	if a.Config.AutoAllow && !req.ForceAsk {
		if capability.NeverAlways(req.Level) || capability.NeverAlwaysAction(req.Action) {
			return capability.Once, nil
		}
		return capability.Always, nil
	}
	dec, err := a.Gate.Ask(ctx, req)
	if err != nil {
		return dec, err
	}
	if dec == capability.Session && req.SessionID != "" && a.Threads != nil {
		caps := append(a.Threads.Caps(req.SessionID), string(req.Level))
		a.Threads.SetCaps(req.SessionID, caps)
		a.Threads.SetApprovals(req.SessionID, nil)
	}
	return dec, nil
}

// Interrupt 调用 StopTurn 取消正在跑的回合。它不把文本留到下一次模型调用。
// sessionID 传给 StopTurn。
func (a *App) Interrupt(sessionID string) error {
	a.StopTurn(sessionID)
	return nil
}

// RememberShape 记下该会话最近一次上下文形状。
// sessionID 用作 lastShape 的键。
func (a *App) RememberShape(sessionID string, r runtime.ShapeReport) {
	a.shapeMu.Lock()
	a.lastShape[sessionID] = r
	a.shapeMu.Unlock()
}

// ContextUsage 在会话仍在跑且现场形状有数字时返回现场值，否则重新测量。
// sessionID 先 TrimSpace；空串不读 lastShape。非空时传给 Running，并用作 lastShape 的键，最后传给 measureSessionContext。
func (a *App) ContextUsage(sessionID string) runtime.ShapeReport {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID != "" && a.Running(sessionID) {
		a.shapeMu.Lock()
		live := a.lastShape[sessionID]
		a.shapeMu.Unlock()
		if live.Tokens > 0 || live.PrefixTokens > 0 || live.Window > 0 {
			return live
		}
	}
	return a.measureSessionContext(sessionID)
}

// RememberUsage 记下最近一次用量快照。
// snap 赋给 lastUsage。
func (a *App) RememberUsage(snap map[string]any) {
	a.usageMu.Lock()
	a.lastUsage = snap
	a.usageMu.Unlock()
}

// LastUsage 返回用量快照的副本。还没有时返回空 map。
func (a *App) LastUsage() map[string]any {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	if a.lastUsage == nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for k, v := range a.lastUsage {
		out[k] = v
	}
	return out
}

// Health 返回 harness、模型、隔离、工作区、保险库和最近评测等状态。
func (a *App) Health() map[string]any {
	return map[string]any{
		"ok":                    true,
		"harness":               a.ActiveHash(),
		"model":                 a.Config.Model,
		"version":               version.Version,
		"usage":                 a.LastUsage(),
		"budget_usd":            a.Config.MaxBudgetUSD,
		"update":                update.Current(""),
		"isolated":              isolated(),
		"isolation_kind":        isolationKind(),
		"models":                a.Config.Models,
		"chat_providers":        a.ListChatProviders(),
		"chat_configured":       a.ChatConfigured(),
		"workspace_ready":       WorkspaceReady(a.Config.Workspace),
		"video_workspace":       a.VideoWorkspace(),
		"video_workspace_ready": WorkspaceReady(a.VideoWorkspace()),
		"vault":                 a.Vault.Status(),
		"update_channel":        string(update.DefaultChannel),
		"isolation":             a.IsolationReport(),
		"gate_mode":             capability.ParseGateMode(a.Config.GateMode),
		"paused":                a.Config.Paused,
		"last_eval":             a.LastEval(),
		"last_evolve":           a.LastEvolve(),
		"video":                 a.VideoStatus(),
	}
}

// ResolveApproval 按决定结案一条审批，不附带回答文本。
// id 传给 ResolveApprovalAnswer。
// decision 传给 ResolveApprovalAnswer。
func (a *App) ResolveApproval(id, decision string) error {
	return a.ResolveApprovalAnswer(id, decision, "")
}

// ResolveApprovalAnswer 先存下回答，再把 always、session、once 或 allow 交给 Gate，并向 Hub 发布结果。
// id 在 answer 非空时用作 askAns 的键，并用来匹配 Pending 里的 Offer，再传给 Gate.Resolve。
// decision 为 always、session、once 或 allow 时映射成对应决定，其余用 Deny。
// answer 非空时写入 askAns。
func (a *App) ResolveApprovalAnswer(id, decision, answer string) error {
	if answer != "" {
		a.askMu.Lock()
		if a.askAns == nil {
			a.askAns = map[string]string{}
		}
		a.askAns[id] = answer
		a.askMu.Unlock()
	}
	d := capability.Deny
	switch decision {
	case "always":
		d = capability.Always
	case "session":
		d = capability.Session
	case "once", "allow":
		d = capability.Once
	}
	sessionID := ""
	if a.Gate != nil {
		for _, o := range a.Gate.Pending() {
			if o.ID == id {
				sessionID = o.Request.SessionID
				break
			}
		}
	}
	if err := a.Gate.Resolve(id, d); err != nil {
		return err
	}
	diaglog.Info("approval resolved", "component", "policy", "id", id, "decision", decision, "session_id", sessionID)
	if sessionID != "" {
		ev := trace.Event{
			TS:        time.Now().UTC(),
			Type:      trace.TypeApproval,
			Source:    "user",
			SessionID: sessionID,
			Payload:   map[string]any{"id": id, "decision": decision},
		}
		if a.Traces != nil {
			_ = a.Traces.Append(ev)
		}
		if a.Hub != nil {
			a.Hub.Publish(ev)
		}
	}
	return nil
}

// NormalizeAppearance 补上主题的空值，并拒绝不认识的 id。调色板固定为深色 ink、浅色 neutral。
func (c *Config) NormalizeAppearance() {
	if c == nil {
		return
	}
	c.Provider = strings.TrimSpace(c.Provider)
	c.Model = strings.TrimSpace(c.Model)
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	switch c.Theme {
	case "dark", "light", "system":
	default:
		c.Theme = "system"
	}
	c.PaletteDark = "ink"
	c.PaletteLight = "neutral"
	c.UIScale = snapUIScale(c.UIScale)
	c.Skin = skin.NormalizeSkinID(c.Skin)
}

// SaveConfig 规范化外观后把配置写成 YAML，并刷新快捷键文件和日志。
func (a *App) SaveConfig() error {
	a.Config.NormalizeAppearance()
	b, err := yaml.Marshal(a.Config)
	if err != nil {
		return err
	}
	if err := os.WriteFile(a.Home.Config(), b, 0o644); err != nil {
		return err
	}
	a.markConfig()
	a.writeKeymapFile()
	a.attachLogger()
	a.Touch("config", "")
	if a.Observe != nil {
		a.Observe.SetEndpoint(a.otelEndpoint())
	}
	return nil
}

// Close 停掉调度和更新循环，关闭视频、MCP、WASM 和日志，再卸下内核。
// 外部 agent 进程在编排落盘关掉之后再停，停下时的中断不会写成工单结果，下次启动续接。
func (a *App) Close() error {
	a.stopLead()
	a.stopOrchestrator()
	a.closeBuddyWorkers()
	a.closeLocalModels()
	a.stopDeskLoop()
	a.stopSchedule()
	a.stopPersonal()
	if a.updateStop != nil {
		select {
		case <-a.updateStop:
		default:
			close(a.updateStop)
		}
	}
	if a.IM != nil {
		a.IM.Close()
	}
	a.closeBuddies()
	diaglog.Info("app close", "component", "boot")
	if a.Video != nil {
		_ = a.Video.Close()
	}
	if a.Computer != nil {
		_ = a.Computer.Close()
	}
	_ = a.MCP.Close()
	_ = a.WASM.Close()
	if a.Log != nil {
		_ = a.Log.Close()
	}
	err := a.Kernel.Dispose()
	// 租约最后才放：编排落盘、例行停拍之后，另一个进程才接得过去。
	a.releaseLead()
	return err
}

// attachLogger 按配置打开诊断日志；目录和进程与当前默认日志相同则只更新选项。
func (a *App) attachLogger() {
	if a == nil || a.Home == nil {
		return
	}
	proc := diaglog.DetectProcess()
	if proc == "" {
		proc = diaglog.ProcessGUI
	}
	opt := diaglog.Options{
		Dir:        a.Home.Logs(),
		Process:    proc,
		Version:    version.Version,
		DebugCats:  append([]string(nil), a.Config.Log.Debug...),
		MaxFiles:   a.Config.Log.MaxFiles,
		MaxAgeDays: a.Config.Log.MaxAgeDays,
	}
	if a.Config.Log.MaxSizeMB > 0 {
		opt.MaxSize = int64(a.Config.Log.MaxSizeMB) << 20
	}
	if a.Config.Log.Level != "" {
		switch strings.ToLower(a.Config.Log.Level) {
		case "debug":
			opt.Level = slog.LevelDebug
		case "warn", "warning":
			opt.Level = slog.LevelWarn
		case "error":
			opt.Level = slog.LevelError
		default:
			opt.Level = slog.LevelInfo
		}
	}
	if env := os.Getenv(diaglog.EnvDebug); env != "" {
		opt.DebugCats = diaglog.ParseDebug(env)
	}
	if def := diaglog.Default(); def != nil && def.Dir() == opt.Dir && def.Process() == proc {
		def.Apply(opt)
		a.Log = def
		return
	}
	lg, err := diaglog.Open(opt)
	if err != nil {
		return
	}
	a.Log = lg
}

// Workspace 返回配置里的工作区绝对路径；空则用 home 里的工作区，再不行用当前目录。
func (a *App) Workspace() string {
	if a.Config.Workspace != "" {
		if p, err := filepath.Abs(a.Config.Workspace); err == nil {
			return p
		}
	}
	if a.Home != nil {
		p := a.Home.Workspace()
		_ = os.MkdirAll(p, 0o755)
		return p
	}
	wd, _ := os.Getwd()
	return wd
}

// VideoWorkspace 返回视频工作区绝对路径；没配置则用 home 的视频目录，再不行退回 Workspace。
func (a *App) VideoWorkspace() string {
	if a != nil && strings.TrimSpace(a.Config.VideoWorkspace) != "" {
		if p, err := filepath.Abs(a.Config.VideoWorkspace); err == nil {
			_ = os.MkdirAll(p, 0o755)
			return p
		}
	}
	if a != nil && a.Home != nil {
		p := a.Home.VideoWorkspace()
		_ = os.MkdirAll(p, 0o755)
		return p
	}
	return a.Workspace()
}

// StagingPath 返回更新包的暂存路径。
func (a *App) StagingPath() string {
	return filepath.Join(a.Home.Updates(), update.StagingName())
}

// ApplyStagedUpdate 把已暂存的更新应用到给定可执行文件。
// exe 传给 ApplyUpdate。
func (a *App) ApplyStagedUpdate(exe string) error {
	return a.ApplyUpdate(exe)
}

// restoreRuns 读取每个 .run.json：恢复授权模式和会话能力，把 steer 放回内存；回合仍在飞或有 ResumeText 时，在队列头插入一次 resume，并清掉 in-flight。它不看 CrashResume。
func (a *App) restoreRuns() {
	if a.Threads == nil || a.Home == nil {
		return
	}
	entries, err := os.ReadDir(a.Home.Sessions())
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".run.json") {
			continue
		}
		id := strings.TrimSuffix(name, ".run.json")
		st := a.Threads.Load(id)
		if a.Caps != nil {
			a.Caps.ApplyAuthMode(id, st.AuthMode)
			if len(st.SessionCaps) > 0 {
				var lv []capability.Level
				for _, c := range st.SessionCaps {
					lv = append(lv, capability.Level(c))
				}
				a.Caps.RestoreSession(id, lv)
			}
		}
		if len(st.Steers) > 0 {
			a.queueMu.Lock()
			a.steers[id] = append(a.steers[id], st.Steers...)
			a.queueMu.Unlock()
		}
		if st.ResumeInFlight || strings.TrimSpace(st.ResumeText) != "" {
			a.Threads.PrependQueue(id, session.QueuedTurn{ID: "q-resume", Plan: st.ResumePlan, Resume: true})
			a.Threads.MarkTurnInFlight(id, false, false)
		}
	}
}

// resumeCrashed 对队列里还有回合的会话打日志并异步 kickQueue。日志写明跳过高风险授权，函数本身不改授权表。
func (a *App) resumeCrashed() {
	if a.Threads == nil || a.Home == nil {
		return
	}
	entries, err := os.ReadDir(a.Home.Sessions())
	if err != nil {
		return
	}
	var ids []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".run.json") {
			continue
		}
		id := strings.TrimSuffix(name, ".run.json")
		if len(a.Threads.QueueList(id)) > 0 {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		diaglog.Warn("crash resume skips high-risk grants", "component", "policy", "session_id", id)
		diaglog.Warn("crash resume", "component", "runtime", "session_id", id)
		go a.kickQueue(id)
	}
}
