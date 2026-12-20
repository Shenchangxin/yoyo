// perm.go 拥有外部 agent 的权限请求：把调用的 kind、路径、命令和原始参数交给注入的 Approve，再按结果选选项。
// 允许时先选 allow_once，没有才选 allow_always；拒绝时选 reject_once，并在日志里把这次调用记成被拒绝；这一轮被取消时答 cancelled。
// 等得久时在工单上写「等批准：…」。
// 不拥有能力级别的对应和 Broker（app 的 Approve），也不切换 agent 的模式。

package acpworker

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
)

// attentionDelay 是审批等多久之后才在工单上写「等批准」。马上就有结果的不写，免得一闪而过。
var attentionDelay = time.Second

// Approval 是一次权限请求交给 app 判断的内容。
type Approval struct {
	// Kind 是 ACP 的种类：read、edit、delete、move、search、execute、think、fetch、switch_mode、other。
	Kind string
	// Name 是归一后的工具名，例如 shell、edit_file、orchestrator_report。
	Name string
	// Title 是 agent 给人看的说明。
	Title string
	// Paths 是调用碰到的绝对路径。
	Paths []string
	// Command 是执行类调用的命令。
	Command string
	// Input 是调用的原始参数。
	Input json.RawMessage
}

// Label 是给人看的一句：命令、路径或标题。
func (a Approval) Label() string {
	switch {
	case a.Command != "":
		return clipRunes(oneLine(a.Command), 160)
	case len(a.Paths) > 0:
		return clipRunes(a.Name+" "+strings.Join(a.Paths, "、"), 160)
	case a.Title != "":
		return clipRunes(oneLine(a.Title), 160)
	default:
		return a.Name
	}
}

// approvalOf 把合并后的调用换成 Approval。
func approvalOf(c toolCall, dir string) Approval {
	a := Approval{Kind: c.kind, Name: c.name, Title: c.title, Paths: callPaths(&c, dir), Input: c.rawInput}
	if c.kind == "execute" {
		a.Command = commandOf(&c)
	}
	return a
}

// onPermission 处理 session/request_permission。选择题先问人，不走 Approve，也不自动选第一项。
// 其余请求在 Approve 为 nil、出错或拒绝时选拒绝；对方没给允许选项时也拒绝。
func (w *Worker) onPermission(ctx context.Context, req acp.PermissionRequest) (acp.PermissionOutcome, error) {
	w.holding.Add(1)
	defer w.holding.Add(-1)
	w.touchHeard()
	if choicePermission(req) {
		return w.askChoice(ctx, req)
	}
	ap := approvalOf(w.jr.merge(req.ToolCall), w.spec.Dir)
	stop := w.waitNote(ap.Label())
	ok := false
	if w.cfg.Approve != nil {
		allowed, err := w.cfg.Approve(ctx, ap)
		ok = err == nil && allowed
	}
	stop()
	if ctx.Err() != nil {
		return acp.Cancelled(), nil
	}
	if ok {
		if out := acp.Allow(req.Options); out.Outcome != "" {
			return out, nil
		}
	}
	w.jr.deny(req.ToolCall.ToolCallID)
	return acp.Reject(req.Options), nil
}

// choicePermission 在标题或名字是 AskUserQuestion，或 allow_once 多于一个时为真。
func choicePermission(req acp.PermissionRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ToolCall.Title), "AskUserQuestion") || strings.EqualFold(strings.TrimSpace(req.ToolCall.Name), "AskUserQuestion") {
		return true
	}
	n := 0
	for _, opt := range req.Options {
		if opt.Kind == acp.PermAllowOnce {
			n++
		}
	}
	return n > 1
}

// askChoice 把选项编成 hold 表单问人。选中回对应 optionId；跳过或没人选 reject_once；整轮取消才回 cancelled。
func (w *Worker) askChoice(ctx context.Context, req acp.PermissionRequest) (acp.PermissionOutcome, error) {
	_ = w.jr.merge(req.ToolCall)
	label := strings.TrimSpace(req.ToolCall.Title)
	if label == "" {
		label = strings.TrimSpace(req.ToolCall.Name)
	}
	if label == "" {
		label = "选一项"
	}
	stop := w.waitNote(label)
	answer := ""
	var err error
	if w.cfg.Ask != nil {
		answer, err = w.cfg.Ask(ctx, choiceForm(req, label))
	}
	stop()
	if ctx.Err() != nil {
		return acp.Cancelled(), nil
	}
	if err == nil {
		if id, ok := pickedOption(answer, req.Options); ok {
			return acp.Selected(id), nil
		}
	}
	w.jr.deny(req.ToolCall.ToolCallID)
	return rejectOnce(req.Options), nil
}

// choiceForm 把 ACP 选项收成 AskDeck 表单。option id 用 optionId，hold 为真，不写建议项。
func choiceForm(req acp.PermissionRequest, label string) string {
	type option struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	opts := make([]option, 0, len(req.Options))
	for _, opt := range req.Options {
		if opt.OptionID == "" {
			continue
		}
		name := strings.TrimSpace(opt.Name)
		if name == "" {
			name = opt.OptionID
		}
		opts = append(opts, option{ID: opt.OptionID, Label: name})
	}
	prompt := label
	if prompt == "" {
		prompt = "选一项"
	}
	payload, _ := json.Marshal(map[string]any{
		"title": label,
		"hold":  true,
		"questions": []map[string]any{{
			"id":      "choice",
			"prompt":  prompt,
			"options": opts,
		}},
	})
	return string(payload)
}

// pickedOption 从 AskDeck 答复里取出 optionId。跳过、拒绝和没人作答都算没选。
func pickedOption(answer string, options []acp.PermissionOption) (string, bool) {
	answer = strings.TrimSpace(answer)
	if answer == "" || strings.Contains(answer, "nobody answered") || strings.HasPrefix(answer, "operator decision: deny") || strings.EqualFold(answer, "skip") {
		return "", false
	}
	ids := map[string]bool{}
	for _, opt := range options {
		if opt.OptionID != "" {
			ids[opt.OptionID] = true
		}
	}
	if ids[answer] {
		return answer, true
	}
	for _, line := range strings.Split(answer, "\n") {
		_, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		id, _, _ := strings.Cut(strings.TrimSpace(rest), " — ")
		id = strings.TrimSpace(id)
		if ids[id] {
			return id, true
		}
	}
	return "", false
}

// rejectOnce 选 reject_once，没有再选名字或 id 带 skip 的项，再没有才走原来的 Reject。
func rejectOnce(options []acp.PermissionOption) acp.PermissionOutcome {
	for _, opt := range options {
		if opt.Kind == acp.PermRejectOnce {
			return acp.Selected(opt.OptionID)
		}
	}
	for _, opt := range options {
		name := strings.ToLower(opt.Name + " " + opt.OptionID)
		if strings.Contains(name, "skip") {
			return acp.Selected(opt.OptionID)
		}
	}
	return acp.Reject(options)
}

// waitNote 在 attentionDelay 之后写「等批准：label」。返回的函数停掉计时；已经写过时清掉。
func (w *Worker) waitNote(label string) func() {
	if w.spec.OnAttention == nil {
		return func() {}
	}
	var mu sync.Mutex
	shown, stopped := false, false
	timer := time.AfterFunc(attentionDelay, func() {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return
		}
		shown = true
		w.spec.OnAttention("等批准：" + label)
	})
	return func() {
		timer.Stop()
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		if shown {
			w.spec.OnAttention("")
		}
	}
}
