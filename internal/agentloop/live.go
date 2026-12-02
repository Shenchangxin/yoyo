package agentloop

// 拥有：模型这一步正在写、还没落进会话的正文长什么样。
// 不拥有：怎么存、怎么展示。Options.OnLive 的接收方自己决定。

// LiveText 是模型这一步正在写的正文。
// End 为真表示这一步已经收尾：正文要么已经落进会话，要么作废。End 时 Text 为空。
type LiveText struct {
	Turn int
	Step int
	Text string
	End  bool
}
