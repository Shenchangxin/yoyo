// 本文件拥有从实时序号环里抹掉已删除的事件。
// 不拥有删哪些事件（message_delete.go）。

package app

import "github.com/Shenchangxin/yoyo/internal/trace"

// Forget 把序号环里 sessionID 这个会话中 match 为真的事件换成一条空的墓碑，序号不动。
// 序号环要求序号连续，所以不能直接删掉一项；墓碑只留序号、会话和类型，不带正文。
// 这样界面断线重连、按序号补拉时，补不回已经删掉的消息。返回抹掉了几条。Hub 为 nil 时返回 0。
func (h *Hub) Forget(sessionID string, match func(trace.Event) bool) int {
	if h == nil || match == nil {
		return 0
	}
	h.logMu.Lock()
	defer h.logMu.Unlock()
	n := 0
	for i := range h.log {
		it := h.log[i]
		if it.ev.SessionID != sessionID || !match(it.ev) {
			continue
		}
		h.log[i] = liveItem{seq: it.seq, ev: trace.Event{
			TS:        it.ev.TS,
			Type:      trace.TypeSystem,
			Source:    "redacted",
			SessionID: sessionID,
			Seq:       it.seq,
			Payload:   map[string]any{"kind": "redacted"},
		}}
		n++
	}
	return n
}
