// worker_clip.go 管工人日志的体积：重启恢复时裁掉旧日志里已经写坏的超大工具结果，
// 存档时没有新事件就不再整份重写。

package superagent

import (
	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/runtime"
)

// logMark 记下上一次写盘时日志的样子。事件只会追加，所以条数和末尾序号都没变就是没有新内容。
// owner 和 prefix 一起比，是因为换了写日志的会话或交接前缀变了，同样的条数也不是同一份日志。
type logMark struct {
	owner  *agentloop.Session
	events int
	seq    int
	prefix int
}

// markOf 返回 events 加上前缀 prefix 条之后的日志标记。
func markOf(owner *agentloop.Session, prefix int, events []agentloop.Event) logMark {
	m := logMark{owner: owner, events: len(events), prefix: prefix}
	if n := len(events); n > 0 {
		m.seq = events[n-1].Seq
	}
	return m
}

// clipStoredResults 把 events 里超过 runtime.WorkerResultRunes 的工具结果截成头尾。
// 旧版本没有这道限制，一条结果可以有两兆字节，灌回会话后每次请求都会超出本地模型的窗口。
// 全文没有落盘过，这里只能截断；没超限的事件和其余事件原样保留。返回的切片是新的，入参不改。
func clipStoredResults(events []agentloop.Event) []agentloop.Event {
	var out []agentloop.Event
	for i, ev := range events {
		res, ok := ev.Data.(agentloop.ToolResultEvent)
		if ev.Type != agentloop.EventToolResult || !ok {
			continue
		}
		text := runtime.ClipResult(nil, res.Name, res.Text, runtime.WorkerResultRunes)
		if text == res.Text {
			continue
		}
		if out == nil {
			out = append([]agentloop.Event(nil), events...)
		}
		res.Text = text
		out[i].Data = res
	}
	if out == nil {
		return events
	}
	return out
}
