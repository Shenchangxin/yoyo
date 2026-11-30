// 本文件拥有强相关便条被人从主会话删掉之后，资讯账本里的收尾。
// 不拥有删消息本身（app 层）。

package reach

// Retire 把 id 这条已发出的资讯标成「已处理」：之后「有用 / 没用」不会再绑到它身上，也不再结算。
// 记录本身留在 Sent 里：同一条链接仍然算说过，不会被重新推送。返回有没有找到这一条。
func (l *Log) Retire(id string) bool {
	for i := range l.Sent {
		if l.Sent[i].ID != id {
			continue
		}
		l.Sent[i].Reacted = true
		l.Sent[i].Settled = true
		return true
	}
	return false
}
