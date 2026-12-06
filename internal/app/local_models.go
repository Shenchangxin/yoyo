package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/connection"
	"github.com/Shenchangxin/yoyo/internal/localmodels"
	"github.com/Shenchangxin/yoyo/internal/modelcatalog"
	"github.com/Shenchangxin/yoyo/internal/runtime"
)

// configureLocalModels 打开本机模型库，并把已探活的模型投影成聊天连接。
// 工具包还没下载时不访问网络。应用退出时卸下已加载的模型。
func (a *App) configureLocalModels() {
	runtime.CatalogWindow = func(model string) int {
		if w := localmodels.Window(model); w > 0 {
			return w
		}
		return modelcatalog.WindowFor(model)
	}
	if a == nil || a.Home == nil {
		return
	}
	root := strings.TrimSpace(a.Config.LocalModelsDir)
	if root == "" {
		root = filepath.Join(a.Home.Runtime(), "localmodels")
	}
	lib := localmodels.Open(root)
	lib.OnChange(func(_ localmodels.View, ready []localmodels.Ready) {
		a.projectLocal(ready)
	})
	a.local = lib
	// 上次进程留下的本地连接先拿掉。只有这次探活通过、正在跑的模型才会再出现在选择框里。
	a.projectLocal(nil)
	lib.BackgroundRefresh()
}

// StopLocalModels 卸下已经启动的本地模型，并收掉工具包单独拉起的引擎进程。可以重复调用。
func (a *App) StopLocalModels() {
	if a == nil {
		return
	}
	a.localMu.Lock()
	lib := a.local
	a.local = nil
	a.localMu.Unlock()
	if lib == nil {
		return
	}
	lib.OnChange(nil)
	lib.Close()
}

// closeLocalModels 在进程退出时卸下已加载的模型。
func (a *App) closeLocalModels() {
	a.StopLocalModels()
}

// LocalModelsSetRoot 把工具包和模型权重改存到 dir。目录必须是绝对路径。
// 下载或加载还在进行时拒绝。相同目录只返回当前快照。
func (a *App) LocalModelsSetRoot(dir string) (localmodels.View, error) {
	if a == nil || a.Home == nil {
		return localmodels.View{}, fmt.Errorf("local models are not running")
	}
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "." || dir == "" || !filepath.IsAbs(dir) {
		return localmodels.View{}, fmt.Errorf("download location must be an absolute path")
	}
	if a.local != nil && a.local.Busy() {
		view, _ := a.local.Status(context.Background(), false)
		return view, fmt.Errorf("JOB_RUNNING")
	}
	info, err := os.Stat(dir)
	if err == nil && !info.IsDir() {
		return localmodels.View{}, fmt.Errorf("download location is a file")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return localmodels.View{}, err
	}
	if a.local != nil && filepath.Clean(a.local.Root()) == dir {
		return a.LocalModelsStatus(context.Background(), false)
	}
	a.closeLocalModels()
	a.Config.LocalModelsDir = dir
	if err := a.SaveConfig(); err != nil {
		return localmodels.View{}, err
	}
	a.configureLocalModels()
	return a.LocalModelsStatus(context.Background(), false)
}

// LocalModelsStatus 返回目录。refresh 为真且工具包已就绪时向工具包再问一次。
func (a *App) LocalModelsStatus(ctx context.Context, refresh bool) (localmodels.View, error) {
	if a == nil || a.local == nil {
		return localmodels.View{Kit: localmodels.KitView{State: "missing"}, Models: []localmodels.Model{}}, nil
	}
	return a.local.Status(ctx, refresh)
}

// LocalModelsPrepare 下载并校验推理工具包，然后刷新目录。
func (a *App) LocalModelsPrepare(ctx context.Context) (localmodels.View, error) {
	if a == nil || a.local == nil {
		return localmodels.View{}, fmt.Errorf("local models are not running")
	}
	return a.local.Prepare(ctx)
}

// LocalModelsDownload 开始下载一颗模型。
func (a *App) LocalModelsDownload(ctx context.Context, id string) (localmodels.View, error) {
	if a == nil || a.local == nil {
		return localmodels.View{}, fmt.Errorf("local models are not running")
	}
	return a.local.Download(ctx, id)
}

// LocalModelsLoad 开始加载。force 为假时先卸掉其他已加载的模型。
func (a *App) LocalModelsLoad(ctx context.Context, id string, force bool) (localmodels.View, error) {
	if a == nil || a.local == nil {
		return localmodels.View{}, fmt.Errorf("local models are not running")
	}
	return a.local.Load(ctx, id, force)
}

// LocalModelsUnload 卸下一颗模型，并把它从选择框拿掉。
func (a *App) LocalModelsUnload(ctx context.Context, id string) (localmodels.View, error) {
	if a == nil || a.local == nil {
		return localmodels.View{}, fmt.Errorf("local models are not running")
	}
	return a.local.Unload(ctx, id)
}

// LocalModelsRemove 删除已下载的权重。
func (a *App) LocalModelsRemove(ctx context.Context, id string) (localmodels.View, error) {
	if a == nil || a.local == nil {
		return localmodels.View{}, fmt.Errorf("local models are not running")
	}
	return a.local.Remove(ctx, id)
}

// LocalModelsCancel 取消这颗模型正在进行的下载或加载。
func (a *App) LocalModelsCancel(id string) localmodels.View {
	if a == nil || a.local == nil {
		return localmodels.View{}
	}
	return a.local.Cancel(id)
}

// projectLocal 把探活通过的模型写成 vendor=local 的聊天连接，并卸下已经不在列表里的本地连接。
func (a *App) projectLocal(ready []localmodels.Ready) {
	r := a.connReg()
	if a == nil || r == nil {
		return
	}
	a.localMu.Lock()
	defer a.localMu.Unlock()
	key := readyFingerprint(ready)
	if a.localReadySet && key == a.localReady {
		return
	}
	want := map[string]localmodels.Ready{}
	for _, model := range ready {
		if strings.TrimSpace(model.LibraryID) == "" || strings.TrimSpace(model.BaseURL) == "" || strings.TrimSpace(model.ServedModel) == "" {
			continue
		}
		id := localmodels.ConnectionID(model.LibraryID)
		want[id] = model
		localmodels.NoteWindow(model.ServedModel, model.ContextTokens)
		name := strings.TrimSpace(model.Name)
		if name == "" {
			name = model.ServedModel
		}
		_, _ = r.Upsert(connection.Connection{
			ID: id, Name: name, Vendor: "local", Protocol: "openai-chat-completions",
			Endpoint: runtime.NormalizeBaseURL(model.BaseURL), Active: true,
			Capabilities: []string{connection.CapChat},
			Models:       []string{model.ServedModel},
			DefaultModel: map[string]string{connection.CapChat: model.ServedModel},
			Settings:     map[string]any{"library_id": model.LibraryID, "context_tokens": model.ContextTokens},
		}, model.APIKey)
	}
	list, err := r.List(connection.CapChat)
	if err != nil {
		return
	}
	def := r.Defaults()[connection.CapChat]
	for _, c := range list {
		if !localmodels.IsLocalConnection(c.ID) {
			continue
		}
		if _, ok := want[c.ID]; ok {
			continue
		}
		localmodels.ForgetWindow(connection.ModelFor(c, connection.CapChat))
		_ = r.Delete(c.ID)
		if def == c.ID {
			a.promoteNextChat()
		}
		a.releaseSessions(c.ID)
	}
	a.localReady = key
	a.localReadySet = true
	a.Touch("chat", "")
}

func readyFingerprint(ready []localmodels.Ready) string {
	ids := make([]string, 0, len(ready))
	byID := map[string]localmodels.Ready{}
	for _, model := range ready {
		ids = append(ids, model.LibraryID)
		byID[model.LibraryID] = model
	}
	slices.Sort(ids)
	var b strings.Builder
	for _, id := range ids {
		model := byID[id]
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\n", model.LibraryID, model.ServedModel, model.BaseURL, model.APIKey, model.ContextTokens)
	}
	return b.String()
}

// releaseSessions 把还指着这条已卸下连接的会话改到当前默认模型，避免选择框里留着一个已经没在跑的本地模型。
func (a *App) releaseSessions(connID string) {
	connID = strings.TrimSpace(connID)
	if a == nil || connID == "" {
		return
	}
	list, err := a.ListSessions()
	if err != nil {
		return
	}
	model, next := a.defaultChatSlot()
	if next == connID {
		return
	}
	for _, meta := range list {
		if meta.ConnectionID != connID {
			continue
		}
		meta.Model = model
		meta.ConnectionID = next
		_ = a.writeSession(meta)
	}
}

// promoteNextChat 在当前默认连接被卸掉之后，把剩下的第一条聊天连接设为默认。
func (a *App) promoteNextChat() {
	r := a.connReg()
	if r == nil {
		return
	}
	rest, err := r.List(connection.CapChat)
	if err != nil {
		return
	}
	for _, c := range rest {
		if !c.Active {
			continue
		}
		if err := r.SetDefault(connection.CapChat, c.ID); err == nil {
			a.promoteChatDefault(c)
		}
		return
	}
}
