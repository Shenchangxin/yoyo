package localmodels

import "sync"

// 上下文窗口按服务端模型名登记。ModelContextWindowFor 先问这里，再问云端目录。
var (
	windowMu sync.Mutex
	windows  = map[string]int{}
)

// NoteWindow 记下这颗已启动模型的上下文长度。tokens 不是正数时删掉旧值。
func NoteWindow(model string, tokens int) {
	windowMu.Lock()
	defer windowMu.Unlock()
	if tokens <= 0 {
		delete(windows, model)
		return
	}
	windows[model] = tokens
}

// Window 返回已登记的上下文长度。没有时返回 0，调用方继续用云端目录。
func Window(model string) int {
	windowMu.Lock()
	defer windowMu.Unlock()
	return windows[model]
}

// ForgetWindow 在模型卸下时丢掉它的窗口。
func ForgetWindow(model string) {
	NoteWindow(model, 0)
}
