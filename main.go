// main 是窗口进程，用 Wails 打开主窗口，单实例 ID 是 com.yoyo.workstation。
// YOYO_WORKER=1 时不创建窗口，把 stdin 和 stdout 交给 JSON-RPC，stdout 是协议。
// YOYO_ISOLATE=1 时再启动同一可执行文件并带 YOYO_WORKER=1。健康检查超过 8 秒或失败则退回同进程。这不是安全沙箱，工作者仍握有 vault 和工具。
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/Shenchangxin/yoyo/internal/acpworker"
	"github.com/Shenchangxin/yoyo/internal/api"
	"github.com/Shenchangxin/yoyo/internal/app"
	"github.com/Shenchangxin/yoyo/internal/boot"
	"github.com/Shenchangxin/yoyo/internal/desktop"
	"github.com/Shenchangxin/yoyo/internal/diaglog"
	"github.com/Shenchangxin/yoyo/internal/home"
	"github.com/Shenchangxin/yoyo/internal/idol"
	"github.com/Shenchangxin/yoyo/internal/mcpserve"
	"github.com/Shenchangxin/yoyo/internal/remote"
	"github.com/Shenchangxin/yoyo/internal/skin"
	"github.com/Shenchangxin/yoyo/internal/update"
	"github.com/Shenchangxin/yoyo/internal/version"
	"github.com/Shenchangxin/yoyo/internal/video"
)

//go:embed all:frontend/dist
var assets embed.FS

// fail 在 err 非空时把诊断写到 stderr，并以状态 1 退出。err 为空则直接返回。
func fail(err error) {
	if err == nil {
		return
	}
	diaglog.Error("fatal", "component", "boot", "err", err)
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// attachRemoteUI 优先用磁盘上的前端（见 boot.DiskFrontend），没有时用编译进二进制的 frontend/dist。
func attachRemoteUI(node *remote.Node) {
	if node == nil {
		return
	}
	// 磁盘上有前端时直接读它，前端重新构建后进程一重启手机端就能拿到。
	if h := boot.DiskFrontend(); h != nil {
		node.UseStatic(h)
		return
	}
	sub, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return
	}
	node.UseStatic(http.FileServer(http.FS(sub)))
}

// runMCPBridge 把 stdin 和 stdout 接到 YOYO_MCP_URL 上的控制面，token 取 YOYO_MCP_TOKEN，返回进程退出码。
// 外部 agent 只会启动 stdio MCP 服务器时，把 yoyo 自己当服务器启动，走这里。stdout 是协议，错误只写 stderr。
func runMCPBridge() int {
	if err := mcpserve.RunBridge(os.Stdin, os.Stdout, os.Getenv("YOYO_MCP_URL"), os.Getenv("YOYO_MCP_TOKEN")); err != nil {
		fmt.Fprintln(os.Stderr, "yoyo mcp bridge:", err)
		return 1
	}
	return 0
}

// main 先让 update.HandleNSISHelper 处理安装器辅助进程，接管则直接返回。
// YOYO_MCP_BRIDGE=1 时只跑 runMCPBridge 然后退出：不创建窗口，不抢单实例锁，也不设 YOYO_DESKTOP。其余情况先设置 YOYO_DESKTOP=1。
// YOYO_WORKER=1 时不创建窗口：打开 App，remote.Bind 成功就用 attachRemoteUI 挂上静态页，再把 stdin 和 stdout 交给 api.ServeRPC。stdout 是协议。
// 否则 openDesktop 打开桌面服务，创建名为 Yoyo 的 Wails 应用和主窗口。单实例 ID 是 com.yoyo.workstation，第二实例启动时 desktop.Raise 已有窗口。
func main() {
	if update.HandleNSISHelper() {
		return
	}
	if os.Getenv("YOYO_MCP_BRIDGE") == "1" {
		os.Exit(runMCPBridge())
	}
	if acpworker.SteerHookRequested() {
		acpworker.RunSteerHook()
		return
	}
	_ = os.Setenv("YOYO_DESKTOP", "1")
	evals := boot.EvalsDir()
	home := os.Getenv("YOYO_HOME")
	if os.Getenv("YOYO_WORKER") == "1" {
		core, err := app.OpenManaged(home, evals, "desktop")
		if err != nil {
			fail(err)
		}
		defer core.Close()
		if node, err := remote.Bind(core); err == nil && node != nil {
			attachRemoteUI(node)
			defer node.Close()
		}
		if err := api.ServeRPC(context.Background(), core, os.Stdin, os.Stdout); err != nil {
			fail(err)
		}
		return
	}

	lg, _ := diaglog.Boot(diaglog.ProcessGUI)
	svc, core, err := openDesktop(home, evals)
	if err != nil {
		fail(err)
	}
	if core != nil {
		defer core.Close()
		if node, err := remote.Bind(core); err == nil && node != nil {
			attachRemoteUI(node)
			defer node.Close()
		}
	}
	defer svc.Close()

	var win application.Window
	ns := notifications.New()
	var wailsLog *slog.Logger
	if lg != nil {
		wailsLog = lg.WailsLogger()
	} else if core != nil && core.Log != nil {
		wailsLog = core.Log.WailsLogger()
	}
	gui := application.New(application.Options{
		Name:                        "Yoyo",
		Description:                 "Self-harnessing local agent workstation",
		DisableDefaultSignalHandler: true,
		Logger:                      wailsLog,
		// 绑定仍走默认 HTTP。事件投递换成按窗口过滤：yoyo:item 不进陪伴窗。
		Transport: desktop.NewWindowEvents(wailsLog),
		// WebView2 进程退出后的恢复失败走这里。设了处理函数后 Wails 不再另写 Logger。
		ErrorHandler: func(err error) {
			if err != nil {
				diaglog.Error("wails", "component", "wails", "err", err)
			}
		},
		WarningHandler: func(msg string) {
			if msg != "" {
				diaglog.Warn("wails", "component", "wails", "msg", msg)
			}
		},
		Services: []application.Service{
			application.NewService(svc),
			application.NewService(ns),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: skinAssetMiddleware(core, home),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		// GTK 应用 ID 与单实例相同。不设时正式版会落成 org.wails.yoyo，Flatpak 里 WebKit 辅助进程的总线名会被拒绝。
		// ProgramName 保持 Yoyo：Wayland 用它当 app_id，才能对上 Yoyo.desktop。设了 ApplicationID 后若留空，程序名会改成应用 ID，窗口图标就对不上。
		Linux: application.LinuxOptions{
			ApplicationID: "com.yoyo.workstation",
			ProgramName:   "Yoyo",
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.yoyo.workstation",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				desktop.Raise(win)
			},
		},
	})

	geom := desktop.RestoreGeometry(svc)
	cfg := svc.GetConfig()
	// 小屏机器上固定的 1080×680 会超出工作区，所以最小尺寸按主屏工作区收缩。
	minW, minH := desktop.MinSize()
	opts := application.WebviewWindowOptions{
		Title:              "Yoyo " + version.Version,
		Width:              geom.W,
		Height:             geom.H,
		MinWidth:           minW,
		MinHeight:          minH,
		BackgroundColour:   application.NewRGB(13, 15, 19),
		URL:                "/",
		Frameless:          runtime.GOOS != "darwin",
		AlwaysOnTop:        cfg.AlwaysOnTop,
		InitialPosition:    application.WindowCentered,
		UseApplicationMenu: runtime.GOOS == "darwin",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
		},
		Windows: application.WindowsWindow{
			Theme:                             application.SystemDefault,
			DisableMenu:                       true,
			DisableFramelessWindowDecorations: false,
			NonClientRegionSupport:            true,
			CustomTheme: application.ThemeSettings{
				DarkModeActive: &application.WindowTheme{
					BorderColour:   application.NewRGBPtr(34, 38, 46),
					TitleBarColour: application.NewRGBPtr(13, 15, 19),
				},
				DarkModeInactive: &application.WindowTheme{
					BorderColour:   application.NewRGBPtr(24, 27, 34),
					TitleBarColour: application.NewRGBPtr(13, 15, 19),
				},
				LightModeActive: &application.WindowTheme{
					BorderColour:   application.NewRGBPtr(220, 223, 228),
					TitleBarColour: application.NewRGBPtr(243, 244, 246),
				},
				LightModeInactive: &application.WindowTheme{
					BorderColour:   application.NewRGBPtr(228, 231, 236),
					TitleBarColour: application.NewRGBPtr(243, 244, 246),
				},
			},
		},
		Linux: application.LinuxWindow{
			Icon: desktop.AppIcon,
		},
	}
	if geom.Max && !geom.Recenter {
		opts.StartState = application.WindowStateMaximised
	} else if !geom.Refit && !geom.Recenter && (geom.X != 0 || geom.Y != 0) {
		opts.InitialPosition = application.WindowXY
		opts.X = geom.X
		opts.Y = geom.Y
	}
	win = gui.Window.NewWithOptions(opts)
	desktop.ApplyLaunchGeometry(win, geom)
	svc.Attach(gui, win)
	desktop.InstallChrome(gui, win, svc, ns)
	desktop.PersistWindow(svc, win)
	desktop.WatchSignals(gui, svc, win)
	desktop.WatchUI(gui, svc, win)
	svc.PrepareCompanion()

	if err := gui.Run(); err != nil {
		fail(err)
	}
}

// openDesktop 在 YOYO_ISOLATE=1 时调用 desktop.OpenIsolated，由它再启动同一可执行文件并带 YOYO_WORKER=1。否则在本进程 app.Open，并用 desktop.NewService 包住同一个 App。
// home 在 YOYO_ISOLATE 为 1 时传给 desktop.OpenIsolated，否则传给 app.Open。
// evals 在 YOYO_ISOLATE 为 1 时传给 desktop.OpenIsolated，否则传给 app.Open。
func openDesktop(home, evals string) (*desktop.Service, *app.App, error) {
	// 只有这个环境变量才拆进程。没设置时窗口和循环在同一个进程。
	if os.Getenv("YOYO_ISOLATE") == "1" {
		return desktop.OpenIsolated(home, evals)
	}
	core, err := app.OpenManaged(home, evals, "desktop")
	if err != nil {
		return nil, nil, err
	}
	return desktop.NewService(core), core, nil
}

// skinAssetMiddleware 返回套在静态资源上的中间件：视频媒体、角色立绘、偶像立牌，最里面是皮肤。core 为空时按 homeRoot 打开 home，取皮肤库和 idols/stands。
func skinAssetMiddleware(core *app.App, homeRoot string) func(http.Handler) http.Handler {
	var store *skin.Store
	if core != nil && core.Skins != nil {
		store = core.Skins
	} else {
		d, err := home.Open(homeRoot)
		if err == nil {
			store = skin.NewStore(d.Skins())
		}
	}
	standDir := ""
	if core != nil && core.Home != nil {
		standDir = filepath.Join(core.Home.Idols(), "stands")
	} else if d, err := home.Open(homeRoot); err == nil {
		standDir = filepath.Join(d.Idols(), "stands")
	}
	return func(next http.Handler) http.Handler {
		var eng *video.Engine
		if core != nil {
			eng = core.Video
		}
		return video.MediaAssetMiddleware(eng, video.CharacterCastMiddleware(
			video.CharacterCastRoot(homeRoot),
			idol.StandMiddleware(standDir, skin.Middleware(store, next)),
		))
	}
}
