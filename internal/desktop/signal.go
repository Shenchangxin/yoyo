package desktop

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// WatchSignals 监听 Ctrl+C 和 SIGTERM。收到后停止监听并 forceQuit。Wails 默认只调用 Quit，关到托盘会把那次退出取消掉，所以这里自己收尾。
// gui 传给 forceQuit。
// svc 传给 forceQuit。
// win 传给 forceQuit。
func WatchSignals(gui *application.App, svc *Service, win application.Window) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ch
		signal.Stop(ch)
		forceQuit(gui, svc, win)
	}()
}

// forceQuit 先 BeginQuit，保存窗口几何，藏起窗口，卸下本地模型，再 gui.Quit。
// llama-server 不在本进程树上，必须在 os.Exit 之前走 library unload。模型停不下来时最多等 15 秒。
// Quit 之后再留 8 秒给其余子进程收尾，到点进程还在就 os.Exit(0)。
func forceQuit(gui *application.App, svc *Service, win application.Window) {
	if svc != nil {
		svc.BeginQuit()
	}
	saveWindowState(svc, win)
	if win != nil {
		win.Hide()
	}
	if svc != nil && svc.tray != nil {
		svc.tray.Destroy()
		svc.tray = nil
	}
	stopped := make(chan struct{})
	go func() {
		if svc != nil {
			svc.StopLocalModels()
		}
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(15 * time.Second):
	}
	if gui != nil {
		gui.Quit()
	}
	time.AfterFunc(8*time.Second, func() {
		os.Exit(0)
	})
}
