package desktop

import (
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// itemFrame 是一批 yoyo:item 在发出去之前最多等多少。一帧里的增量合成一条消息。
	itemFrame = 16 * time.Millisecond
	// itemBurst 是不等计时器、立刻发出的条数。避免一个长回合把批次攒得太大。
	itemBurst = 32
)

// itemPump 把逐条界面事件收成一批。emit 在锁外调用。
type itemPump struct {
	mu    sync.Mutex
	items []any
	timer *time.Timer
	emit  func([]any)
}

// add 把一条放进当前批次。满 itemBurst 时立刻刷出。
func (p *itemPump) add(item any) {
	p.mu.Lock()
	p.items = append(p.items, item)
	burst := len(p.items) >= itemBurst
	if p.timer == nil {
		p.timer = time.AfterFunc(itemFrame, func() { p.flush() })
	}
	p.mu.Unlock()
	if burst {
		p.flush()
	}
}

// flush 取走当前批次并交给 emit。没有条目时什么也不做。
func (p *itemPump) flush() {
	p.mu.Lock()
	items := p.items
	p.items = nil
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.mu.Unlock()
	if len(items) == 0 || p.emit == nil {
		return
	}
	p.emit(items)
}

// emitItems 一条时保持原来的单条载荷，多条时收成 items，让页面一帧处理一批。
func emitItems(gui *application.App, items []any) {
	if gui == nil || len(items) == 0 {
		return
	}
	if len(items) == 1 {
		gui.Event.Emit("yoyo:item", items[0])
		return
	}
	gui.Event.Emit("yoyo:item", map[string]any{"items": items})
}
