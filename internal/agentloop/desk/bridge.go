// bridge.go 把 agentloop.Completer 接到 runtime.Client。
// 它不持有会话。Host 每一轮换上这一轮的客户端；编排台也可以拿它跑工单。

package desk

import (
	"context"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/runtime"
)

// streamOpen 在一次 Complete 开始时打开实时流。
// turn 和 step 写入帧。返回的 id 记到助手消息上，界面用它把增量收成同一条。
// emit 接收每一块。end 在没有 finish 块时补结束帧，outcome 取 committed 或 abandoned。
type streamOpen func(turn, step int) (id string, emit func(runtime.StreamChunk), end func(outcome string))

// Bridge 用 runtime.Client 完成一次 agentloop 请求。OpenStream 非空且客户端实现 Streamer 时走流式。
type Bridge struct {
	Client       runtime.Client
	Model        string
	MaxTokens    int
	ShowThinking bool
	Meter        *runtime.Meter
	OnPrompt     func(prompt, completion int)
	UserParts    []runtime.ContentPart
	OpenStream   streamOpen
	// Shape 非空时在发给客户端之前整形消息，例如按窗口截掉过大的旧工具结果。返回的切片不能改动入参。
	Shape     func(msgs []runtime.Message, tools []runtime.ToolJSON) []runtime.Message
	partsUsed bool
}

// Complete 调用 Client。req 的消息和工具清单转成 runtime 的形状，Turn 和 Step 用来给这一次流编号。ctx 取消时把已说出的前缀交回去，并标成中断。
func (b *Bridge) Complete(ctx context.Context, req agentloop.Request) (agentloop.Assistant, error) {
	if b == nil || b.Client == nil {
		return agentloop.Assistant{}, errString("missing model client")
	}
	model := req.Model
	if model == "" {
		model = b.Model
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = b.MaxTokens
	}
	// Legalize 保证每个 tool_calls 后面先跟上对应的 tool 消息。工人会话在结果落盘前中断时，原始顺序会被网关拒绝。
	tools := toToolJSON(req.Tools)
	chat := runtime.ChatRequest{
		Model:        model,
		Messages:     b.withParts(b.shape(runtime.Legalize(toRuntimeMessages(req.Messages)), tools)),
		Tools:        tools,
		MaxTokens:    maxTokens,
		Temperature:  req.Temperature,
		ShowThinking: b.ShowThinking,
		// 键只钉第一段系统提示和工具清单。后面追加的对话不进键，同一条工人会话才能反复命中这段前缀。
		CacheKey: runtime.PromptCacheKey("yoyo-worker", cacheHead(req.Messages), tools),
	}
	var msg runtime.Message
	var err error
	var attemptID string
	if stream, ok := b.Client.(runtime.Streamer); ok && b.OpenStream != nil {
		var emit func(runtime.StreamChunk)
		var end func(string)
		attemptID, emit, end = b.OpenStream(req.Turn, req.Step)
		finished := false
		msg, err = stream.ChatStream(ctx, chat, func(ch runtime.StreamChunk) error {
			if ch.Type == runtime.ChunkFinish {
				finished = true
			}
			if emit != nil {
				emit(ch)
			}
			return nil
		})
		if end != nil && !finished {
			outcome := runtime.StreamOutcomeCommitted
			if err != nil {
				outcome = runtime.StreamOutcomeAbandoned
			}
			end(outcome)
		}
	} else {
		msg, err = b.Client.Chat(ctx, chat)
	}
	if b.Meter != nil {
		b.Meter.Add(msg.PromptTokens, msg.CompletionTokens)
	}
	if b.OnPrompt != nil {
		b.OnPrompt(msg.PromptTokens, msg.CompletionTokens)
	}
	out := toAssistant(msg)
	out.AttemptID = attemptID
	if err != nil && ctx.Err() != nil {
		out.Interrupted = true
	}
	return out, err
}

// toRuntimeMessages 把 msgs 转成 runtime 消息。角色、正文、工具调用和工具结果 id 原样保留。
func toRuntimeMessages(msgs []agentloop.Message) []runtime.Message {
	out := make([]runtime.Message, 0, len(msgs))
	for _, m := range msgs {
		msg := runtime.Message{
			Role:       runtime.Role(m.Role),
			Content:    m.Text,
			Name:       m.Name,
			ToolCallID: m.ToolCallID,
		}
		for _, call := range m.ToolCalls {
			msg.ToolCalls = append(msg.ToolCalls, runtime.ToolCall{
				ID: call.ID, Name: call.Name, Arguments: call.Arguments,
			})
		}
		for _, part := range m.Parts {
			msg.Parts = append(msg.Parts, runtime.ContentPart{Type: part.Type, Text: part.Text, ImageURL: part.URL, MIME: part.MIME})
		}
		out = append(out, msg)
	}
	return out
}

// withParts 把这一轮新附上的图片挂到最后一条用户消息。msgs 里没有用户消息时原样返回。只挂一次。
func (b *Bridge) withParts(msgs []runtime.Message) []runtime.Message {
	if b == nil || b.partsUsed || len(b.UserParts) == 0 {
		return msgs
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != runtime.RoleUser {
			continue
		}
		msgs[i].Parts = append(msgs[i].Parts, b.UserParts...)
		b.partsUsed = true
		break
	}
	return msgs
}

// shape 交给 Shape 整形 msgs。没有 Shape 时原样返回。
func (b *Bridge) shape(msgs []runtime.Message, tools []runtime.ToolJSON) []runtime.Message {
	if b == nil || b.Shape == nil {
		return msgs
	}
	return b.Shape(msgs, tools)
}

// cacheHead 取第一条非空系统消息。后来追加的提示留在历史里，不改这段头部，缓存键才能跨回合不变。
func cacheHead(msgs []agentloop.Message) string {
	for _, msg := range msgs {
		if msg.Role == "system" && strings.TrimSpace(msg.Text) != "" {
			return msg.Text
		}
	}
	return ""
}

// toToolJSON 把 tools 转成函数工具清单。Parameters 非空时放进 function.parameters。
func toToolJSON(tools []agentloop.ToolSchema) []runtime.ToolJSON {
	out := make([]runtime.ToolJSON, 0, len(tools))
	for _, tool := range tools {
		fn := map[string]any{"name": tool.Name, "description": tool.Description}
		if tool.Parameters != nil {
			fn["parameters"] = tool.Parameters
		}
		out = append(out, runtime.ToolJSON{Type: "function", Function: fn})
	}
	return out
}

// toAssistant 把 msg 收成 agentloop 的完成结果。Truncated 为真时结束原因是 max-tokens。
func toAssistant(msg runtime.Message) agentloop.Assistant {
	out := agentloop.Assistant{Text: msg.Content}
	for _, call := range msg.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, agentloop.ToolCall{
			ID: call.ID, Name: call.Name, Arguments: call.Arguments,
		})
	}
	if msg.Truncated {
		out.Finish = "max-tokens"
	} else if len(out.ToolCalls) > 0 {
		out.Finish = "tool-calls"
	} else if out.Text != "" || len(msg.ToolCalls) == 0 {
		out.Finish = "stop"
	}
	return out
}

// errString 是桥接层的纯文本错误。
type errString string

// Error 返回错误文本。
func (e errString) Error() string { return string(e) }
