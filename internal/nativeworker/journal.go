// journal.go 把原生协议事件写成 agentloop 日志：正文、思考、工具调用和结果。
// TranscriptLines 只从 EventAssistant.ToolCalls 读工具调用，所以每次调用都挂在一条 EventAssistant 上。
// 不拥有回合开始和结束（worker.go）。

package nativeworker

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

const (
	maxArgs   = 8000
	maxResult = 8000
)

type journal struct {
	mu         sync.Mutex
	sess       *agentloop.Session
	active     bool
	turn       int
	step       int
	text       strings.Builder
	calls      map[string]agentloop.ToolCall
	order      []string
	onActivity func()
}

func newJournal(sess *agentloop.Session) *journal {
	return &journal{sess: sess, calls: map[string]agentloop.ToolCall{}}
}

func (j *journal) begin(turn int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.active = true
	j.turn = turn
	j.step = 0
	j.text.Reset()
	j.calls = map[string]agentloop.ToolCall{}
	j.order = nil
}

func (j *journal) noteLocked() {
	if j.onActivity != nil {
		j.onActivity()
	}
}

// unfinished 是这一轮还没有结果的调用数。
func (j *journal) unfinished() int {
	if j == nil {
		return 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.order)
}

func (j *journal) finish() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushTextLocked()
	for _, id := range j.order {
		call := j.calls[id]
		j.sess.Append(agentloop.EventToolResult, j.turn, j.step, agentloop.ToolResultEvent{ID: call.ID, Name: call.Name, Text: "interrupted", IsError: true})
	}
	j.calls = map[string]agentloop.ToolCall{}
	j.order = nil
	j.active = false
}

func (j *journal) say(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.active {
		return
	}
	if j.text.Len() > 0 {
		j.text.WriteByte('\n')
	}
	j.text.WriteString(text)
	j.noteLocked()
}

func (j *journal) think(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.active {
		return
	}
	j.sess.Append(agentloop.EventReasoning, j.turn, j.step, agentloop.Reasoning{Text: text})
	j.noteLocked()
}

func (j *journal) tool(id, name, args string) {
	if id == "" {
		id = name
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.active {
		return
	}
	j.flushTextLocked()
	if _, ok := j.calls[id]; ok {
		return
	}
	if len(args) > maxArgs {
		args = args[:maxArgs]
	}
	call := agentloop.ToolCall{ID: id, Name: name, Arguments: args}
	j.calls[id] = call
	j.order = append(j.order, id)
	j.step++
	j.sess.Append(agentloop.EventAssistant, j.turn, j.step, agentloop.Assistant{ToolCalls: []agentloop.ToolCall{call}, Finish: "tool-calls"})
	j.sess.Append(agentloop.EventToolCall, j.turn, j.step, call)
	j.noteLocked()
}

func (j *journal) result(id, name, text string, isErr bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.active {
		return
	}
	call, ok := j.calls[id]
	if ok {
		name = call.Name
		delete(j.calls, id)
		j.order = dropID(j.order, id)
	}
	if name == "" {
		name = id
	}
	if len(text) > maxResult {
		text = text[len(text)-maxResult:]
	}
	j.sess.Append(agentloop.EventToolResult, j.turn, j.step, agentloop.ToolResultEvent{ID: id, Name: name, Text: text, IsError: isErr})
	j.noteLocked()
}

func (j *journal) flushTextLocked() {
	text := strings.TrimSpace(j.text.String())
	j.text.Reset()
	if text == "" {
		return
	}
	j.step++
	j.sess.Append(agentloop.EventAssistant, j.turn, j.step, agentloop.Assistant{Text: text, Finish: "stop"})
}

func dropID(ids []string, id string) []string {
	out := ids[:0]
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

func clipJSON(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case json.RawMessage:
		return string(t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(b)
	}
}
