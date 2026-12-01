//go:build windows

// companion_mouse_windows.go 拥有 Windows 上「哪个物理键是主键」的判断，以及父窗口尺寸的加锁读写。companion_shape_windows.go 的拖动和区域裁剪读这里。

package desktop

import "sync"

const (
	vkRButton    = 0x02
	smSwapButton = 23
)

var (
	procGetSystemMetrics = user32Cursor.NewProc("GetSystemMetrics")
	shapeParentMu        sync.Mutex
)

// primaryMouseKey 返回主键对应的物理键码。系统把左右键互换时返回右键，这样和页面里的 button 0 指同一个键。GetSystemMetrics 没加载时按左键算。
func primaryMouseKey() uintptr {
	if procReady(procGetSystemMetrics) {
		if swapped, _, _ := procGetSystemMetrics.Call(smSwapButton); swapped != 0 {
			return vkRButton
		}
	}
	return vkLButton
}

// setShapeParent 记下宠物窗口当前的宽高。整形协程和光标监听都会写，所以加锁。
// w 写入 shapeParentW。h 写入 shapeParentH。
func setShapeParent(w, h int) {
	shapeParentMu.Lock()
	shapeParentW, shapeParentH = w, h
	shapeParentMu.Unlock()
}

// shapeParent 返回记下的宠物窗口宽高。
func shapeParent() (int, int) {
	shapeParentMu.Lock()
	defer shapeParentMu.Unlock()
	return shapeParentW, shapeParentH
}
