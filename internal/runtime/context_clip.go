// 工人会话的上下文保护。主会话有 projectChat 和检查点，工人会话没有，所以这里给它两道闸：
// 单条工具结果在进入会话之前先截断并落盘（ClipResult），每次发给模型之前再按窗口整形（WorkerShape）。
// 全文都在 Spill 里，模型用 recall_context 分页取回。

package runtime

import (
	"encoding/json"
	"fmt"

	"github.com/Shenchangxin/yoyo/internal/artifact"
)

const (
	// WorkerResultRunes 是一条工具结果进入会话时最多保留的 rune 数。更长的全文落盘，只留头尾。
	WorkerResultRunes = 16_000
	// workerShapeResultRunes 是整形时每条工具结果的上限。必须大于 WorkerResultRunes 加上提示行，
	// 否则已经截过的结果会在投影里被再截一次。
	workerShapeResultRunes = 24_000
)

// ClipResult 把超过 maxRunes 的工具结果全文写进 spill，返回提示行加头尾预览。
// 没超限时原样返回。spill 为 nil 时只截断，不给取回编号。maxRunes 不大于 0 时用 WorkerResultRunes。
// name 只写进提示行，空串按 tool 处理。
func ClipResult(spill *Spill, name, text string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = WorkerResultRunes
	}
	capped, truncated := capText(text, maxRunes)
	if !truncated {
		return text
	}
	if spill == nil {
		return capped
	}
	if name == "" {
		name = "tool"
	}
	// 编号取正文哈希：本地模型常给出重复的调用编号，用调用编号会互相覆盖。
	id := spill.Put("", text)
	return fmt.Sprintf("[truncated tool_result name=%s bytes=%d id=%s — full output saved; page it with recall_context (id, offset, limit) instead of re-running the command]\n%s", name, len(text), id, capped)
}

// WorkerShape 在副本上整形工人这一步要发给模型的消息，不改调用方的消息。
// window 是模型窗口，不大于 0 时用 UnknownModelWindow。tools 的 schema 按 token 计入预算。
// aggressive 为真时收紧保留条数和单条上限，用在溢出之后的重试。spill 为 nil 时被换掉的内容取不回来。
func WorkerShape(msgs []Message, tools []ToolJSON, window int, spill *Spill, aggressive bool) []Message {
	if len(msgs) == 0 {
		return msgs
	}
	if window <= 0 {
		window = UnknownModelWindow
	}
	overhead := 0
	if raw, err := json.Marshal(tools); err == nil {
		overhead = estimateTokens(string(raw))
	}
	opts := ShapeOpts{
		Loop:        artifact.LoopPreset{ToolResultBudget: workerShapeResultRunes},
		Spill:       spill,
		ModelWindow: window,
		Overhead:    overhead,
		Aggressive:  aggressive,
	}
	// 没超预算时不动：Shape 的微压缩会把较旧的结果全换成占位，平时用不着，还会改掉已缓存的前缀。
	if !aggressive && messagesTokens(msgs)+overhead <= effectiveBudget(opts) {
		return msgs
	}
	out, _ := Shape(msgs, opts)
	return Legalize(out)
}
