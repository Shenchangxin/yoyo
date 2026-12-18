package localmodels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Shenchangxin/yoyo/internal/localkit"
)

const (
	CodeToolNotInstalled = "TOOL_NOT_INSTALLED"
	CodeToolFailed       = "TOOL_FAILED"
	CodeModelUnknown     = "MODEL_UNKNOWN"
	CodeHealthFailed     = "HEALTH_CHECK_FAILED"
)

// Library 是一台电脑上的本地模型库。Runner 为空时用工具包自带的 Python。
type Library struct {
	mu       sync.Mutex
	root     string
	tool     localkit.Tool
	runner   Runner
	ensure   func(context.Context) (localkit.Tool, error)
	view     View
	keys     map[string]string
	healthy  map[string]string
	overlays map[string]overlay
	jobs     map[string]*running
	speech   *lane
	tts      *lane
	// choices 是用户为每颗朗读模型选定的音色，按模型 id 记在 state/tts-voices.json。
	choices       map[string]string
	choicesLoaded bool
	kitCancel     context.CancelFunc
	// kitGate 在准备或更新工具包期间关上。这段时间不再启动新的 Python，目录刷新也不能改引擎状态。
	kitGate     chan struct{}
	toolBusy    int
	toolIdle    chan struct{}
	kitNoted    time.Time
	kitSampleAt time.Time
	kitSampleN  int64
	kitRate     int64
	noted       map[string]time.Time
	onChange    func(View, []Ready)
	rev         int64
	refreshing  bool
	refreshWait chan struct{}
	closed      bool
	closeOnce   sync.Once
	wg          sync.WaitGroup
	ctx         context.Context
	stop        context.CancelFunc
}

type overlay struct {
	state    string
	progress float64
	done     int64
	total    int64
	rate     int64
	phase    string
	step     string
	source   string
	code     string
	detail   string
}

type running struct {
	cancel context.CancelFunc
}

// Open 在 root 下建库。还没下载工具包时，第一次 Prepare 才会去取。
func Open(root string) *Library {
	return OpenWith(root, nil, nil)
}

// OpenWith 换成测试用的执行器和工具包准备函数。两者都为空时用真的工具包。
func OpenWith(root string, runner Runner, ensure func(context.Context) (localkit.Tool, error)) *Library {
	if runner == nil {
		runner = execRunner{}
	}
	ctx, stop := context.WithCancel(context.Background())
	lib := &Library{
		root: root, runner: runner, ensure: ensure, ctx: ctx, stop: stop,
		keys: map[string]string{}, healthy: map[string]string{}, overlays: map[string]overlay{}, jobs: map[string]*running{},
		view: View{Kit: KitView{State: "missing", Path: root}, Models: []Model{}},
	}
	if lib.ensure == nil {
		lib.ensure = func(ctx context.Context) (localkit.Tool, error) {
			return localkit.EnsureProgressRegion(ctx, root, lib.refreshMirrorRegion(ctx), lib.noteKit)
		}
	}
	if tool, ok := installedTool(root); ok {
		lib.tool = tool
		lib.view.Kit.State = "ready"
		if version := packageVersion(root); version != "" {
			lib.view.Kit.Version = version
		}
	} else if hadLocalInstall(root) {
		// 以前装成过。更新把目录拆坏时不能当成这台电脑从未准备过引擎，否则按钮会从「更新」变成「准备引擎」。
		lib.view.Kit.State = "failed"
	}
	lib.applyPin()
	lib.speech = newLane(lib, "speech")
	lib.tts = newLane(lib, "tts")
	return lib
}

// Root 是工具包和模型权重所在的目录。
func (l *Library) Root() string {
	if l == nil {
		return ""
	}
	return l.root
}

// Busy 在工具包或某一颗模型还在下载、加载时为真。
func (l *Library) Busy() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	busy := l.kitCancel != nil || len(l.jobs) > 0
	l.mu.Unlock()
	return busy || l.speech.busy() || l.tts.busy()
}

// OnChange 在快照变化时调用。调用发生在锁外。ready 只含探活通过的模型。
func (l *Library) OnChange(fn func(View, []Ready)) {
	l.mu.Lock()
	l.onChange = fn
	l.mu.Unlock()
}

// Status 返回当前快照。refresh 为真且工具包已就绪时再跑一次 library status。
// 工具包正在更新时不再另起 Python，避免它占着目录，也避免把“正在更新”刷回“可更新”。
func (l *Library) Status(ctx context.Context, refresh bool) (View, error) {
	if !refresh || !l.toolReady() || l.installing() {
		return l.snapshot(), nil
	}
	if err := l.refresh(ctx); err != nil {
		// 引擎包是可选项。刷新失败只留在这一份快照里，不让启动或设置页变成整页错误。
		return l.snapshot(), nil
	}
	return l.snapshot(), nil
}

// Prepare 开始下载并校验工具包。返回时任务已经记下，进度看后续的 Status。
func (l *Library) Prepare(ctx context.Context) (View, error) {
	if err := ctx.Err(); err != nil {
		return l.snapshot(), err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return View{}, errors.New("local models are closed")
	}
	if l.kitCancel != nil {
		l.mu.Unlock()
		return l.snapshot(), errors.New("JOB_RUNNING")
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	l.kitCancel = cancel
	l.kitGate = make(chan struct{})
	l.view.Kit.State = "downloading"
	l.view.Kit.Phase = "download"
	l.view.Kit.Detail = ""
	l.view.Detail = ""
	l.view.Reason = ""
	l.view.Kit.Path = l.root
	l.view.Kit.Name = localkit.EngineLabel
	l.view.Kit.Engines = localkit.EngineLabel
	if pin, err := localkit.PinFor(runtime.GOOS, runtime.GOARCH); err == nil && pin.DownloadBytes() > 0 {
		l.view.Kit.BytesTotal = pin.DownloadBytes()
	}
	l.wg.Add(1)
	l.mu.Unlock()
	l.publish()
	go l.prepare(jobCtx)
	return l.snapshot(), nil
}

func (l *Library) prepare(ctx context.Context) {
	defer l.wg.Done()
	defer l.finishInstall()
	// 先等正在读目录的 Python 退出。它的工作目录在 kit 里，不退出的话 Windows 会拒绝换目录。
	if err := l.waitToolIdle(ctx); err != nil {
		l.finishUpgrade(localkit.Tool{}, err, true)
		return
	}
	// 听写和朗读 sidecar 的工作目录在 kit 里，而且不挂在这次更新的进程树上。
	// 不先结束它们，Windows 会一直拒绝把 kit 改成 kit.retired。
	releaseKitDir(filepath.Join(l.root, "kit"))
	tool, err := l.ensure(ctx)
	cancelled := ctx.Err() != nil
	l.finishUpgrade(tool, err, cancelled)
	if err == nil && !cancelled {
		_ = l.refresh(ctx)
	}
}

// installing 在工具包正在下载或换目录时为真。
func (l *Library) installing() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.kitGate != nil
}

// finishInstall 打开大门，让等着的目录命令继续。可以重复调用。
func (l *Library) finishInstall() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kitCancel = nil
	if l.kitGate != nil {
		close(l.kitGate)
		l.kitGate = nil
	}
}

// releaseKitDir 结束仍把工具包目录当作工作目录的进程。测试换成空函数，避免碰到真的进程。
var releaseKitDir = releaseDirectory

// finishUpgrade 结束一次准备或更新。旧工具包还在时保持就绪，只把失败写在说明里。
// 这样更新失败不会把整页变成“引擎没有准备好”，按钮也不会在“更新”和“重试”之间跳。
func (l *Library) finishUpgrade(tool localkit.Tool, err error, cancelled bool) {
	if (err != nil || cancelled) && !l.toolReady() {
		if disk, ok := installedTool(l.root); ok {
			l.mu.Lock()
			if l.tool.Python == "" {
				l.tool = disk
			}
			l.mu.Unlock()
		}
	}
	l.mu.Lock()
	switch {
	case err == nil && !cancelled:
		l.tool = tool
		l.view.Available = true
		l.view.Reason = ""
		l.view.Detail = ""
		l.view.Kit.State = "ready"
		l.view.Kit.Phase = ""
		l.view.Kit.Detail = ""
		l.view.Kit.BytesPerSecond = 0
		l.view.Kit.Path = l.root
	case l.tool.Python != "":
		l.view.Available = true
		l.view.Kit.State = "ready"
		l.view.Kit.Phase = ""
		l.view.Kit.BytesPerSecond = 0
		if cancelled || err == nil {
			l.view.Reason = ""
			l.view.Detail = ""
			l.view.Kit.Detail = ""
		} else {
			l.view.Reason = kitReason(err)
			l.view.Detail = ""
			l.view.Kit.Detail = err.Error()
		}
	default:
		l.view.Available = false
		l.view.Kit.State = "failed"
		l.view.Kit.Phase = ""
		l.view.Kit.BytesPerSecond = 0
		if cancelled || err == nil {
			l.view.Reason = "CANCELLED"
			l.view.Detail = "cancelled"
			l.view.Kit.Detail = "cancelled"
		} else {
			l.view.Reason = kitReason(err)
			l.view.Detail = err.Error()
			l.view.Kit.Detail = err.Error()
		}
	}
	l.mu.Unlock()
	l.applyPin()
	l.finishInstall()
	l.publish()
}

func (l *Library) acquireTool(ctx context.Context) error {
	for {
		l.mu.Lock()
		gate := l.kitGate
		if gate == nil {
			l.toolBusy++
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-gate:
		}
	}
}

func (l *Library) releaseTool() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.toolBusy > 0 {
		l.toolBusy--
	}
	if l.toolBusy == 0 && l.toolIdle != nil {
		close(l.toolIdle)
		l.toolIdle = nil
	}
}

func (l *Library) waitToolIdle(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.toolBusy > 0 {
		if l.toolIdle == nil {
			l.toolIdle = make(chan struct{})
		}
		idle := l.toolIdle
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			l.mu.Lock()
			return ctx.Err()
		case <-idle:
		}
		l.mu.Lock()
	}
	return nil
}

func (l *Library) noteKit(p localkit.Progress) {
	l.mu.Lock()
	phaseChanged := l.view.Kit.Phase != p.Phase
	l.view.Kit.State = "downloading"
	l.view.Kit.Phase = p.Phase
	if p.Name != "" {
		l.view.Kit.Name = p.Name
		l.view.Kit.Engines = p.Name
	}
	if p.Path != "" {
		l.view.Kit.Path = p.Path
	}
	l.view.Kit.Source = p.Source
	l.view.Kit.BytesDone = p.Done
	l.view.Kit.BytesTotal = p.Total
	now := time.Now()
	if p.Phase == "download" {
		if l.kitSampleAt.IsZero() {
			l.kitSampleAt = now
			l.kitSampleN = p.Done
		} else if dt := now.Sub(l.kitSampleAt).Seconds(); dt >= 0.4 && p.Done >= l.kitSampleN {
			l.kitRate = int64(float64(p.Done-l.kitSampleN) / dt)
			l.kitSampleAt = now
			l.kitSampleN = p.Done
		}
		l.view.Kit.BytesPerSecond = l.kitRate
	} else {
		l.view.Kit.BytesPerSecond = 0
	}
	last := l.kitNoted
	if !phaseChanged && !last.IsZero() && now.Sub(last) < 200*time.Millisecond {
		l.mu.Unlock()
		return
	}
	l.kitNoted = now
	l.mu.Unlock()
	l.publish()
}

func (l *Library) finishKit(state, code, detail string) {
	l.mu.Lock()
	l.view.Kit.State = state
	l.view.Kit.Phase = ""
	l.view.Kit.Detail = detail
	if code != "" {
		l.view.Reason = code
	}
	l.mu.Unlock()
	l.publish()
}

// Download 开始下载。返回时任务已经记下，完成与否看后续的 Status。
func (l *Library) Download(ctx context.Context, id string) (View, error) {
	return l.start(ctx, Action{Name: ActionDownload, Model: id}, "downloading")
}

// Load 开始加载。没有 Force 时先卸掉其他已加载的模型。
func (l *Library) Load(ctx context.Context, id string, force bool) (View, error) {
	if !ValidModelID(id) {
		return l.snapshot(), fmt.Errorf("%s", CodeModelUnknown)
	}
	action := Action{Name: ActionLoad, Model: id, Force: force}
	if !force {
		l.mu.Lock()
		disk := map[string]string{}
		for _, model := range l.view.Models {
			disk[model.ID] = model.State
		}
		l.mu.Unlock()
		for _, model := range l.snapshot().Models {
			// 健康检查失败时目录仍是 loaded，进程可能还在。重试这颗、或改启动另一颗，都要先卸掉。
			stillUp := model.State == "loaded" || model.State == "loading" || (model.State == "failed" && disk[model.ID] == "loaded")
			if !stillUp || (model.ID == id && model.State != "failed") {
				continue
			}
			action.UnloadFirst = append(action.UnloadFirst, model.ID)
		}
	}
	return l.start(ctx, action, "loading")
}

// Unload 卸下一颗已经加载的模型。
func (l *Library) Unload(ctx context.Context, id string) (View, error) {
	if err := l.direct(ctx, Action{Name: ActionUnload, Model: id}); err != nil {
		return l.snapshot(), err
	}
	l.mu.Lock()
	delete(l.healthy, id)
	l.mu.Unlock()
	_ = l.refresh(ctx)
	return l.snapshot(), nil
}

// Remove 删除已下载的权重。
func (l *Library) Remove(ctx context.Context, id string) (View, error) {
	if err := l.direct(ctx, Action{Name: ActionRemove, Model: id}); err != nil {
		return l.snapshot(), err
	}
	l.mu.Lock()
	delete(l.healthy, id)
	delete(l.keys, id)
	l.mu.Unlock()
	_ = l.refresh(ctx)
	return l.snapshot(), nil
}

// Cancel 停掉这颗模型正在进行的下载或加载。
func (l *Library) Cancel(id string) View {
	l.mu.Lock()
	if id == "" || id == "kit" {
		if l.kitCancel != nil {
			l.kitCancel()
		}
	}
	if job := l.jobs[id]; job != nil {
		job.cancel()
	}
	l.mu.Unlock()
	return l.snapshot()
}

// Close 停掉进行中的下载和加载，再让工具包卸下聊天模型和语音 sidecar。
// llama-server 和语音 sidecar 由工具包拉起，不在 yoyo 的进程树里。只结束 Python 留不住它们，所以这里走 unload。
// 工具包没能停掉的引擎进程，再按部署目录里的 server.pid 收一次。可以重复调用。
func (l *Library) Close() {
	if l == nil {
		return
	}
	l.closeOnce.Do(l.close)
}

func (l *Library) close() {
	if l.stop != nil {
		l.stop()
	}
	l.mu.Lock()
	l.closed = true
	if l.kitCancel != nil {
		l.kitCancel()
	}
	for _, job := range l.jobs {
		job.cancel()
	}
	l.mu.Unlock()
	l.speech.cancelJobs()
	l.tts.cancelJobs()
	done := make(chan struct{})
	go func() {
		l.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	if l.toolReady() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_, _, _ = l.run(ctx, Action{Name: ActionUnloadAll}, nil)
		cancel()
		l.unloadVoice()
	}
	reapDeployments(filepath.Join(l.root, "base", "deployments"))
}

// unloadVoice 各自限时卸下听写和朗读。聊天模型的卸载已经结束，这里不再占用它的时间。
func (l *Library) unloadVoice() {
	base := filepath.Join(l.root, "base")
	for _, kind := range []string{"speech", "tts"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _, _ = l.runVoice(ctx, kind, voiceArgs(kind, base, voiceAction{Name: "unload"}), nil)
		cancel()
	}
}

func (l *Library) start(ctx context.Context, action Action, state string) (View, error) {
	if !ValidModelID(action.Model) {
		return l.snapshot(), fmt.Errorf("%s", CodeModelUnknown)
	}
	if err := ctx.Err(); err != nil {
		return l.snapshot(), err
	}
	if !l.toolReady() {
		return l.snapshot(), fmt.Errorf("%s", CodeToolNotInstalled)
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return l.snapshot(), errors.New("local models are closed")
	}
	if l.jobs[action.Model] != nil {
		l.mu.Unlock()
		return l.snapshot(), errors.New("JOB_RUNNING")
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	l.jobs[action.Model] = &running{cancel: cancel}
	l.overlays[action.Model] = overlay{state: state}
	l.wg.Add(1)
	l.mu.Unlock()
	l.publish()
	go l.job(jobCtx, action)
	return l.snapshot(), nil
}

func (l *Library) job(ctx context.Context, action Action) {
	defer l.wg.Done()
	defer func() {
		l.mu.Lock()
		delete(l.jobs, action.Model)
		l.mu.Unlock()
	}()
	tries := 1
	if action.Name == ActionDownload {
		tries = 3
	}
	var exitCode int
	var err error
	for try := 0; try < tries; try++ {
		if ctx.Err() != nil {
			break
		}
		_, exitCode, err = l.run(ctx, action, func(line string) {
			l.noteLine(action.Model, line)
		})
		if ctx.Err() != nil || (err == nil && exitCode == 0) || !transientDownload(err) {
			break
		}
		l.mu.Lock()
		cur := l.overlays[action.Model]
		cur.state = "downloading"
		cur.code = ""
		cur.detail = "连接中断，正在从已下载的部分继续"
		l.overlays[action.Model] = cur
		l.mu.Unlock()
		l.publish()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	if ctx.Err() != nil {
		l.failAndRefresh(action.Model, "CANCELLED", "cancelled")
		return
	}
	if err != nil || exitCode != 0 {
		code, detail := classifyDownloadError(err)
		l.mu.Lock()
		over := l.overlays[action.Model]
		l.mu.Unlock()
		if over.code != "" && over.code != CodeToolFailed {
			code = over.code
			if over.detail != "" {
				detail = over.detail
			}
		}
		l.failAndRefresh(action.Model, code, detail)
		return
	}
	if action.Name == ActionLoad {
		// 加载命令返回时，目录可能还写着 idle。先别拿掉「启动中」，否则界面会跳回启动前并停止轮询。
		l.finishLoad(ctx, action.Model)
		return
	}
	l.mu.Lock()
	delete(l.overlays, action.Model)
	l.mu.Unlock()
	probeCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_ = l.refresh(probeCtx)
}

// finishLoad 在目录确认 loaded 或 failed 之前，一直把这颗模型显示成启动中。
func (l *Library) finishLoad(ctx context.Context, id string) {
	deadline := time.Now().Add(30 * time.Second)
	for {
		if ctx.Err() != nil {
			l.failAndRefresh(id, "CANCELLED", "cancelled")
			return
		}
		refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_ = l.refresh(refreshCtx)
		cancel()
		if ctx.Err() != nil {
			l.failAndRefresh(id, "CANCELLED", "cancelled")
			return
		}
		state := l.modelState(id)
		switch state {
		case "loaded":
			// 遮罩还写着启动中时，探活会以为目录不是 loaded 而直接返回。先拿掉遮罩再探。
			l.clearOverlay(id)
			l.confirmLoaded(ctx, id)
			l.publish()
			return
		case "failed":
			l.clearOverlay(id)
			l.publish()
			return
		}
		if time.Now().After(deadline) {
			l.clearOverlay(id)
			l.publish()
			return
		}
		l.publish()
		timer := time.NewTimer(400 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			l.failAndRefresh(id, "CANCELLED", "cancelled")
			return
		case <-timer.C:
		}
	}
}

func (l *Library) modelState(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, model := range l.view.Models {
		if model.ID == id {
			return model.State
		}
	}
	return ""
}

func (l *Library) otherLoaded(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, model := range l.view.Models {
		if model.ID != id && model.State == "loaded" {
			return true
		}
	}
	return false
}

func (l *Library) clearOverlay(id string) {
	l.mu.Lock()
	delete(l.overlays, id)
	l.mu.Unlock()
}

func (l *Library) confirmLoaded(ctx context.Context, id string) {
	view := l.snapshot()
	var model *Model
	for i := range view.Models {
		if view.Models[i].ID == id {
			model = &view.Models[i]
			break
		}
	}
	if model == nil || model.State != "loaded" || model.BaseURL == "" {
		return
	}
	l.mu.Lock()
	known := l.healthy[id] == model.BaseURL
	l.mu.Unlock()
	if known {
		return
	}
	key := l.keyFor(id)
	if err := Probe(ctx, model.BaseURL, model.ServedModel, key); err != nil {
		l.mu.Lock()
		delete(l.healthy, id)
		l.overlays[id] = overlay{state: "failed", code: CodeHealthFailed, detail: err.Error()}
		l.mu.Unlock()
		l.publish()
		return
	}
	l.mu.Lock()
	l.healthy[id] = model.BaseURL
	delete(l.overlays, id)
	l.mu.Unlock()
}

func (l *Library) direct(ctx context.Context, action Action) error {
	if !ValidModelID(action.Model) {
		return fmt.Errorf("%s", CodeModelUnknown)
	}
	if !l.toolReady() {
		return fmt.Errorf("%s", CodeToolNotInstalled)
	}
	_, exitCode, err := l.run(ctx, action, nil)
	if err != nil {
		return err
	}
	if exitCode != 0 {
		return fmt.Errorf("%s", CodeToolFailed)
	}
	return nil
}

func (l *Library) refresh(ctx context.Context) error {
	if !l.toolReady() {
		l.mu.Lock()
		l.view.Available = false
		l.view.Reason = CodeToolNotInstalled
		l.mu.Unlock()
		l.publish()
		return fmt.Errorf("%s", CodeToolNotInstalled)
	}
	// 打开页面时的刷新和启动时的后台刷新会叠在一起。第二份请求等第一次跑完，不再另起一个 Python。
	if wait, leader := l.beginRefresh(); !leader {
		select {
		case <-wait:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer l.endRefresh()
	out, exitCode, err := l.run(ctx, Action{Name: ActionRefresh}, nil)
	if err != nil {
		return l.failRefresh(err)
	}
	if exitCode != 0 {
		return l.failRefresh(fmt.Errorf("%s", CodeToolFailed))
	}
	version, host, models, keys, err := ParseStatus([]byte(out))
	if err != nil {
		return l.failRefresh(err)
	}
	if keys == nil {
		keys = map[string]string{}
	}
	for i := range models {
		if keys[models[i].ID] != "" {
			continue
		}
		if key := readKeyFile(models[i].APIKeyFile); key != "" {
			keys[models[i].ID] = key
		}
	}
	l.mu.Lock()
	installing := l.kitGate != nil
	l.view.Available = true
	l.view.ToolVersion = version
	l.view.Host = host
	l.view.Models = models
	// 更新还没结束时，目录结果不能把“正在更新”或失败说明盖掉。那会让更新按钮一闪一闪。
	if !installing {
		preserve := l.view.Kit.Outdated && l.view.Reason == CodeToolFailed && l.view.Kit.Detail != ""
		if !preserve {
			l.view.Reason = ""
			l.view.Detail = ""
			l.view.Kit.Detail = ""
		}
		l.view.Kit.State = "ready"
	}
	for id, key := range keys {
		if key != "" {
			l.keys[id] = key
		}
	}
	l.mu.Unlock()
	if !installing {
		l.applyPin()
	}
	l.probeLoaded(ctx)
	return nil
}

// beginRefresh 记下正在刷新。已经有一份在跑时返回它的完成信号，调用方等待，不再并行跑第二份。
func (l *Library) beginRefresh() (chan struct{}, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.refreshing {
		return l.refreshWait, false
	}
	l.refreshing = true
	l.refreshWait = make(chan struct{})
	return l.refreshWait, true
}

func (l *Library) endRefresh() {
	l.mu.Lock()
	l.refreshing = false
	close(l.refreshWait)
	l.mu.Unlock()
}

// applyPin 写下钉死的工具包版本。磁盘上的摘要和 pin 不同时标成可更新，已下载的权重不动。
func (l *Library) applyPin() {
	pinned := localkit.Version
	outdated := false
	if l.toolReady() || hadLocalInstall(l.root) {
		outdated = kitOutdated(l.root)
	}
	l.mu.Lock()
	l.view.Kit.PinnedVersion = pinned
	l.view.Kit.Outdated = outdated
	l.mu.Unlock()
}

func kitOutdated(root string) bool {
	pin, err := localkit.PinFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return false
	}
	return !localkit.StampMatches(root, pin)
}

// hadLocalInstall 为真表示这台电脑上曾经准备成功过。摘要是换目录成功之后才写的。
func hadLocalInstall(root string) bool {
	_, err := os.Stat(filepath.Join(root, "kit.sha256"))
	return err == nil
}

func packageVersion(root string) string {
	var doc struct {
		Version string `json:"version"`
	}
	body, err := os.ReadFile(filepath.Join(root, "kit", "package.json"))
	if err != nil || json.Unmarshal(body, &doc) != nil {
		return ""
	}
	return strings.TrimSpace(doc.Version)
}

// retireUnanswered 把磁盘上仍写着已加载、但服务器已经不在的模型卸成未运行。
// 否则选择框和启动检查都会把它当成还占着机器。
func (l *Library) retireUnanswered(ctx context.Context) {
	if l == nil || !l.toolReady() || l.jobsRunning() {
		return
	}
	var ids []string
	for _, model := range l.snapshot().Models {
		if model.State == "failed" && model.ErrorCode == "HEALTH_CHECK_FAILED" {
			ids = append(ids, model.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	changed := false
	for _, id := range ids {
		if ctx.Err() != nil || l.jobsRunning() {
			return
		}
		if l.direct(ctx, Action{Name: ActionUnload, Model: id}) == nil {
			changed = true
		}
	}
	if changed {
		_ = l.refresh(ctx)
	}
}

func (l *Library) jobsRunning() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.jobs) > 0
}

// BackgroundRefresh 在工具包已经在磁盘上时刷新目录并探活已加载的模型。应用启动时调用。
func (l *Library) BackgroundRefresh() {
	if l == nil || !l.toolReady() {
		return
	}
	go func() {
		ctx := l.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		_, _ = l.Status(ctx, true)
		l.retireUnanswered(ctx)
	}()
}

// probeLoaded 给状态已是 loaded、但这次进程还没探活过的模型补一次检查。
func (l *Library) probeLoaded(ctx context.Context) {
	// 读磁盘上的状态。失败遮罩盖住 loaded 之后，再探活成功也要能把遮罩拿掉。
	l.mu.Lock()
	models := append([]Model(nil), l.view.Models...)
	l.mu.Unlock()
	for _, model := range models {
		if ctx.Err() != nil {
			break
		}
		if model.State != "loaded" || model.BaseURL == "" {
			continue
		}
		l.mu.Lock()
		known := l.healthy[model.ID] == model.BaseURL
		l.mu.Unlock()
		if known {
			continue
		}
		if err := Probe(ctx, model.BaseURL, model.ServedModel, l.keyFor(model.ID)); err != nil {
			l.mu.Lock()
			delete(l.healthy, model.ID)
			l.overlays[model.ID] = overlay{state: "failed", code: CodeHealthFailed, detail: err.Error()}
			l.mu.Unlock()
			continue
		}
		l.mu.Lock()
		l.healthy[model.ID] = model.BaseURL
		delete(l.overlays, model.ID)
		l.mu.Unlock()
	}
	l.publish()
}

func (l *Library) failRefresh(err error) error {
	l.mu.Lock()
	if l.kitGate != nil || l.view.Kit.State == "downloading" {
		l.mu.Unlock()
		return err
	}
	// 引擎已经在磁盘上时，一次目录刷新失败只留下说明。把状态改成失败会让商店整段消失，页面变成空白。
	keep := len(l.view.Models) > 0 || (l.tool.Python != "" && l.view.Kit.State == "ready")
	l.view.Detail = err.Error()
	l.view.Kit.Detail = err.Error()
	if !keep {
		l.view.Available = false
		l.view.Reason = CodeToolFailed
		l.view.Kit.State = "failed"
	}
	l.mu.Unlock()
	l.publish()
	return err
}

func (l *Library) run(ctx context.Context, action Action, onLine func(string)) (string, int, error) {
	if err := l.acquireTool(ctx); err != nil {
		return "", 0, err
	}
	defer l.releaseTool()
	l.mu.Lock()
	tool := l.tool
	root := l.root
	l.mu.Unlock()
	var buf strings.Builder
	code, err := l.runner.Run(ctx, Command{
		Python: tool.Python,
		Dir:    tool.ModuleDir,
		Args:   Arguments(filepath.Join(root, "base"), action),
		Env:    commandEnv(filepath.Join(root, "state"), filepath.Join(root, "tools"), tool.ModuleDir, l.childRegion(), l.regionFile(), ensureNetHook(root)),
	}, func(line string) {
		buf.WriteString(line)
		buf.WriteByte('\n')
		if onLine != nil {
			onLine(line)
		}
	})
	return buf.String(), code, err
}

func (l *Library) noteLine(id, line string) {
	var event map[string]any
	if json.Unmarshal([]byte(line), &event) != nil {
		return
	}
	// library download / load 打出 localmodels.library-event/v1。字节在 done，不在 completed。
	kind := str(event["event"])
	phase := str(event["phase"])
	step := str(event["step"])
	source := clip(str(event["source"]), 200)
	doneN := num(event["done"])
	if _, ok := event["done"]; !ok {
		doneN = num(event["completed"])
	}
	totalN := num(event["total"])
	rateN := num(event["bytes_per_second"])
	bytesOK := totalN > 0 && doneN >= 0 && doneN <= totalN
	code := str(event["code"])
	detail := first(str(event["detail"]), str(event["message"]))
	state := ""
	switch kind {
	case "progress":
		if phase == "load" || phase == "warm" {
			state = "loading"
		} else if phase == "download" || phase == "verify" || phase == "" {
			state = "downloading"
		}
	case "error":
		state = "failed"
	default:
		return
	}
	if code == "LOAD_NO_ROOM" {
		detail = explainRoom(detail, l.otherLoaded(id))
	}
	l.mu.Lock()
	cur := l.overlays[id]
	phaseChanged := phase != "" && cur.phase != phase
	stateChanged := state != "" && cur.state != state
	if state != "" {
		cur.state = state
	}
	if phase != "" {
		cur.phase = phase
	}
	if step == "engine" || step == "model" {
		cur.step = step
	}
	if source != "" {
		cur.source = source
	}
	if bytesOK {
		cur.done = int64(doneN)
		cur.total = int64(totalN)
		cur.progress = doneN / totalN
	}
	if rateN > 0 && phase == "download" {
		cur.rate = int64(rateN)
	}
	if phase == "verify" || phase == "load" || phase == "warm" {
		cur.rate = 0
	}
	if code != "" {
		cur.code = code
	}
	if detail != "" {
		cur.detail = detail
	}
	l.overlays[id] = cur
	if l.noted == nil {
		l.noted = map[string]time.Time{}
	}
	last := l.noted[id]
	now := time.Now()
	if !phaseChanged && !stateChanged && !last.IsZero() && now.Sub(last) < 200*time.Millisecond {
		l.mu.Unlock()
		return
	}
	l.noted[id] = now
	l.mu.Unlock()
	l.publish()
}

func (l *Library) failAndRefresh(id, code, detail string) {
	l.finishOverlay(id, "failed", code, detail)
	probeCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_ = l.refresh(probeCtx)
}

func (l *Library) finishOverlay(id, state, code, detail string) {
	l.mu.Lock()
	l.overlays[id] = overlay{state: state, code: code, detail: detail}
	l.mu.Unlock()
	l.publish()
}

func (l *Library) snapshot() View {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rev++
	view := l.view
	view.Rev = l.rev
	view.Models = append([]Model(nil), l.view.Models...)
	if view.Models == nil {
		view.Models = []Model{}
	}
	for i := range view.Models {
		id := view.Models[i].ID
		over, ok := l.overlays[id]
		if !ok {
			continue
		}
		override, drop := maskFailed(view.Models[i].State, over)
		if drop {
			delete(l.overlays, id)
			continue
		}
		if override && over.state != "" {
			view.Models[i].State = over.state
		}
		view.Models[i].Progress = over.progress
		view.Models[i].DoneBytes = over.done
		view.Models[i].TotalBytes = over.total
		view.Models[i].BytesPerSecond = over.rate
		view.Models[i].Phase = over.phase
		view.Models[i].Step = over.step
		view.Models[i].Source = over.source
		if over.code != "" {
			view.Models[i].ErrorCode = over.code
		}
		if over.detail != "" {
			view.Models[i].ErrorDetail = over.detail
		}
	}
	return view
}

// maskFailed 决定一份失败遮罩还能不能盖住磁盘上的状态。
// 磁盘已经回到 idle 或 absent 时不改状态，只把原因留在模型上，启动和下载按钮跟磁盘走。
// 磁盘是 loaded 时，只有健康检查失败还盖住它：进程可能还在，界面要能停止。
// 过期的启动失败如果盖在已经 loaded 的模型上，就丢掉。
// override 为真时用遮罩的状态。drop 为真时这张遮罩已经过期。
func maskFailed(disk string, over overlay) (override bool, drop bool) {
	if over.state != "failed" {
		return over.state != "", false
	}
	switch disk {
	case "idle", "absent", "":
		return false, false
	case "loaded":
		if over.code == CodeHealthFailed {
			return true, false
		}
		return false, true
	default:
		// 下载或启动还没被目录改写时，失败遮罩继续盖住，避免取消后卡片停在进行中。
		return true, false
	}
}

func (l *Library) readyFrom(view View) []Ready {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Ready
	for _, model := range view.Models {
		if model.State != "loaded" || l.healthy[model.ID] != model.BaseURL || model.BaseURL == "" {
			continue
		}
		name := model.DisplayName
		if name == "" {
			name = model.Name
		}
		out = append(out, Ready{
			LibraryID: model.ID, Name: name, ServedModel: model.ServedModel,
			BaseURL: model.BaseURL, APIKey: l.keys[model.ID], ContextTokens: int(model.ContextTokens),
		})
	}
	return out
}

func (l *Library) keyFor(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if key := l.keys[id]; key != "" {
		return key
	}
	key := readKeyFile(filepath.Join(l.root, "state", "api-key"))
	if key != "" {
		l.keys[id] = key
	}
	return key
}

func (l *Library) publish() {
	view := l.snapshot()
	ready := l.readyFrom(view)
	l.mu.Lock()
	fn := l.onChange
	l.mu.Unlock()
	if fn != nil {
		fn(view, ready)
	}
}

func (l *Library) toolReady() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.tool.Python != "" && l.tool.ModuleDir != ""
}

func installedTool(root string) (localkit.Tool, bool) {
	tool, err := localkit.Load(filepath.Join(root, "kit"))
	if err != nil {
		return localkit.Tool{}, false
	}
	if _, err := os.Stat(tool.Python); err != nil {
		return localkit.Tool{}, false
	}
	tool.Root = root
	return tool, true
}

func (l *Library) regionFile() string {
	return filepath.Join(l.root, "..", "region.json")
}

// refreshMirrorRegion 给引擎包排序。region.json 归工具包，这里只读，不删也不改。
func (l *Library) refreshMirrorRegion(ctx context.Context) string {
	if region, ok := forcedRegion(); ok {
		return region
	}
	if region, _, ok := cachedRecord(l.regionFile()); ok {
		return region
	}
	return regionName(ctx, l.regionFile())
}

// childRegion 只在环境变量或用户选定的记录上钉死 cn / global。
// 探测和回退留在 region.json 里，子进程收到 auto，才能在 ModelScope 和 Hugging Face 之间换源。
func (l *Library) childRegion() string {
	if region, ok := forcedRegion(); ok {
		return region
	}
	if region, method, ok := cachedRecord(l.regionFile()); ok && method == "user" {
		return region
	}
	return "auto"
}

func transientDownload(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	if strings.Contains(text, "checksum") || strings.Contains(text, "sha256") || strings.Contains(text, "no space") {
		return false
	}
	return strings.Contains(text, "urlopen") || strings.Contains(text, "10060") || strings.Contains(text, "timed out") || strings.Contains(text, "timeout") || strings.Contains(text, "connection")
}

// explainRoom 把工具包的 LOAD_NO_ROOM 说成这次真正缺的是内存还是显存。
// 没有别的模型在跑时，不叫用户去停一个并不存在的进程。
func explainRoom(detail string, otherRunning bool) string {
	need, have, ok := roomBytes(detail)
	switch {
	case strings.Contains(detail, "system memory") && ok:
		return fmt.Sprintf("要的是内存，不是显存。启动大约还要 %s 空闲内存，现在大约还有 %s。显卡上没有正在跑的本地模型。先关掉一些占内存的程序再试。", formatGiB(need), formatGiB(have))
	case strings.Contains(strings.ToLower(detail), "gpu") && ok && otherRunning:
		return fmt.Sprintf("显存不够。大约还要 %s，现在大约还有 %s。先停掉正在跑的模型。", formatGiB(need), formatGiB(have))
	case strings.Contains(strings.ToLower(detail), "gpu") && ok:
		return fmt.Sprintf("显存不够。大约还要 %s，现在大约还有 %s。没有别的本地模型在跑。", formatGiB(need), formatGiB(have))
	case strings.Contains(detail, "system memory"):
		return "要的是内存，不是显存。现在的空闲内存不够启动这颗模型。先关掉一些占内存的程序再试。"
	default:
		if strings.TrimSpace(detail) == "" {
			return "这颗模型现在放不下。"
		}
		return detail
	}
}

var roomBytePattern = regexp.MustCompile(`(\d+) bytes`)

func roomBytes(detail string) (need, have uint64, ok bool) {
	found := roomBytePattern.FindAllStringSubmatch(detail, 2)
	if len(found) < 2 {
		return 0, 0, false
	}
	n, err1 := strconv.ParseUint(found[0][1], 10, 64)
	h, err2 := strconv.ParseUint(found[1][1], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return n, h, true
}

func formatGiB(n uint64) string {
	gb := float64(n) / (1 << 30)
	return strconv.FormatFloat(gb, 'f', 1, 64) + " GB"
}

func classifyDownloadError(err error) (string, string) {
	if err == nil {
		return CodeToolFailed, ""
	}
	text := err.Error()
	if transientDownload(err) {
		return "NETWORK_UNAVAILABLE", "下载服务器没有在时间内应答。已经下到的部分还在，可以再试一次。"
	}
	if len(text) > 400 {
		text = text[:400]
	}
	return CodeToolFailed, text
}

func readKeyFile(path string) string {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return ""
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func kitReason(err error) string {
	var bad localkit.ChecksumError
	if errors.As(err, &bad) {
		return localkit.CodeChecksum
	}
	var unsupported localkit.ErrUnsupported
	if errors.As(err, &unsupported) {
		return "PLATFORM_UNSUPPORTED"
	}
	return CodeToolFailed
}
