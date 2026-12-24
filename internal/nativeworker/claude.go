// claude.go 讲 Claude Code 的 stream-json：提示走 stdin NDJSON，权限走 control_request，结果走 result。
// 不带 bypassPermissions，也不关掉 AskUserQuestion。插话在阶段 2 用 hook 的 additionalContext。

package nativeworker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/acpworker"
)

type claudeClient struct {
	w      *Worker
	launch acp.Launch
	proc   *proc

	mu        sync.Mutex
	session   string
	pending   map[string]chan json.RawMessage
	initOnce  sync.Once
	initErr   error
	result    chan claudeResult
	canceling atomic.Bool

	steerMu      sync.Mutex
	pendingSteer []string
	hooksOn      bool
}

type claudeResult struct {
	err error
}

func newClaude(w *Worker, launch acp.Launch) *claudeClient {
	return &claudeClient{w: w, launch: launch, pending: map[string]chan json.RawMessage{}, result: make(chan claudeResult, 1)}
}

func (c *claudeClient) connect(ctx context.Context) error {
	p, err := startProc(c.launch, c.w.spec.Dir)
	if err != nil {
		return err
	}
	p.spare = c.w.spareListeners
	c.proc = p
	go c.readLoop()
	if err := c.initialize(ctx); err != nil {
		if errors.Is(err, errProtocol) || looksProtocol(err) {
			return errProtocol
		}
		// 旧一点的 CLI 可能不答 initialize，仍能收 user 帧。
		c.w.log("claude initialize: " + err.Error())
	}
	if c.w.pointer != "" {
		c.session = c.w.pointer
	}
	return nil
}

func (c *claudeClient) initialize(ctx context.Context) error {
	c.initOnce.Do(func() {
		hooks := map[string]any{}
		if CanSteer(c.w.cfg.Kind, c.w.cfg.CLIVersion) {
			for _, event := range []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "Stop"} {
				hooks[event] = []any{map[string]any{"hookCallbackIds": []string{"yoyo-steer-" + event}}}
			}
			c.hooksOn = true
		}
		id := "yoyo-initialize"
		ch := c.wait(id)
		err := c.proc.lines.write(map[string]any{
			"type": "control_request", "request_id": id,
			"request": map[string]any{"subtype": "initialize", "hooks": hooks},
		})
		if err != nil {
			c.initErr = err
			return
		}
		select {
		case <-ch:
		case <-ctx.Done():
			c.initErr = ctx.Err()
		case <-c.proc.done:
			c.initErr = errProtocol
		case <-time.After(8 * time.Second):
			c.initErr = errors.New("claude initialize timeout")
		}
	})
	return c.initErr
}

func (c *claudeClient) prompt(ctx context.Context, text string) error {
	c.canceling.Store(false)
	select {
	case <-c.result:
	default:
	}
	frame := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": []map[string]string{{"type": "text", "text": text}},
		},
	}
	if err := c.proc.lines.write(frame); err != nil {
		return err
	}
	select {
	case r := <-c.result:
		return r.err
	case <-ctx.Done():
		c.cancel()
		select {
		case r := <-c.result:
			if r.err != nil {
				return r.err
			}
		case <-time.After(2 * time.Second):
		}
		return ctx.Err()
	case <-c.proc.done:
		return takeClaudeExit(c.result, errors.New("claude exited: "+c.proc.stderr.String()))
	}
}

func (c *claudeClient) cancel() {
	c.canceling.Store(true)
	if c.proc == nil {
		return
	}
	_ = c.proc.lines.write(map[string]any{
		"type": "control_request", "request_id": "yoyo-interrupt",
		"request": map[string]any{"subtype": "interrupt"},
	})
}

func (c *claudeClient) steer(text string) (bool, string) {
	if !c.hooksOn || c.proc == nil || !c.alive() {
		return false, "provider_rejected"
	}
	c.steerMu.Lock()
	c.pendingSteer = append(c.pendingSteer, text)
	c.steerMu.Unlock()
	return true, ""
}

func (c *claudeClient) takeSteer() string {
	c.steerMu.Lock()
	defer c.steerMu.Unlock()
	if len(c.pendingSteer) == 0 {
		return ""
	}
	text := strings.Join(c.pendingSteer, "\n")
	c.pendingSteer = nil
	return text
}

func (c *claudeClient) close() {
	if c.proc != nil {
		c.proc.close()
	}
}

func (c *claudeClient) sid() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

func (c *claudeClient) alive() bool { return c.proc != nil && !c.proc.exited() }

func (c *claudeClient) wait(id string) chan json.RawMessage {
	ch := make(chan json.RawMessage, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()
	return ch
}

func (c *claudeClient) readLoop() {
	for {
		raw, err := c.proc.lines.read()
		if err != nil {
			if looksProtocol(err) {
				c.finish(errProtocol)
				return
			}
			if err != io.EOF {
				c.finish(err)
			} else {
				c.finish(errors.New("claude stdout closed"))
			}
			return
		}
		c.handle(raw)
	}
}

func (c *claudeClient) handle(raw json.RawMessage) {
	var msg struct {
		Type      string          `json:"type"`
		Subtype   string          `json:"subtype"`
		SessionID string          `json:"session_id"`
		RequestID string          `json:"request_id"`
		Request   json.RawMessage `json:"request"`
		Response  json.RawMessage `json:"response"`
		Message   json.RawMessage `json:"message"`
		Result    string          `json:"result"`
		IsError   bool            `json:"is_error"`
		Error     string          `json:"error"`
		Event     json.RawMessage `json:"event"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	if msg.SessionID != "" {
		c.mu.Lock()
		c.session = msg.SessionID
		c.mu.Unlock()
	}
	switch msg.Type {
	case "control_response":
		var resp struct {
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal(msg.Response, &resp)
		id := firstNonEmpty(resp.RequestID, msg.RequestID)
		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- msg.Response
		}
	case "control_request":
		go c.onControl(msg.RequestID, msg.Request)
	case "assistant":
		c.onAssistant(msg.Message)
	case "user":
		c.onUser(msg.Message)
	case "stream_event":
		c.onStream(msg.Event)
	case "result":
		if c.canceling.Load() {
			c.finish(context.Canceled)
			return
		}
		if msg.IsError || msg.Subtype == "error" {
			reason := firstNonEmpty(msg.Error, msg.Result, "claude error")
			if c.w.pointer != "" && (strings.Contains(strings.ToLower(reason), "resume") || strings.Contains(strings.ToLower(reason), "session")) {
				c.finish(errResume)
				return
			}
			c.finish(errors.New(reason))
			return
		}
		if msg.Result != "" {
			c.w.jr.say(msg.Result)
		}
		c.finish(nil)
	case "rate_limit_event":
		if c.w.cfg.OnQuota != nil {
			c.w.cfg.OnQuota(raw)
		}
	case "system":
		if msg.Subtype == "init" && msg.SessionID != "" {
			c.mu.Lock()
			c.session = msg.SessionID
			c.mu.Unlock()
		}
	}
}

func (c *claudeClient) onAssistant(raw json.RawMessage) {
	var msg struct {
		Content []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	for _, b := range msg.Content {
		switch b.Type {
		case "text":
			c.w.jr.say(b.Text)
		case "thinking":
			c.w.jr.think(firstNonEmpty(b.Thinking, b.Text))
		case "tool_use":
			c.w.jr.tool(b.ID, b.Name, string(b.Input))
		}
	}
}

func (c *claudeClient) onUser(raw json.RawMessage) {
	var msg struct {
		Content []struct {
			Type      string          `json:"type"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
			IsError   bool            `json:"is_error"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	for _, b := range msg.Content {
		if b.Type == "tool_result" {
			c.w.jr.result(b.ToolUseID, "", clipJSON(b.Content), b.IsError)
		}
	}
}

func (c *claudeClient) onStream(raw json.RawMessage) {
	var ev struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	}
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	if ev.Delta.Type == "text_delta" {
		c.w.jr.say(ev.Delta.Text)
	}
	if ev.Delta.Type == "thinking_delta" {
		c.w.jr.think(ev.Delta.Text)
	}
}

func (c *claudeClient) onControl(id string, raw json.RawMessage) {
	var req struct {
		Subtype    string          `json:"subtype"`
		ToolName   string          `json:"tool_name"`
		Input      json.RawMessage `json:"input"`
		CallbackID string          `json:"callback_id"`
	}
	_ = json.Unmarshal(raw, &req)
	ctx := context.Background()
	switch req.Subtype {
	case "can_use_tool":
		c.answerTool(ctx, id, req.ToolName, req.Input)
	case "hook_callback":
		c.answerHook(id, req.CallbackID, raw)
	default:
		c.replyControl(id, map[string]any{})
	}
}

func (c *claudeClient) answerTool(ctx context.Context, id, name string, input json.RawMessage) {
	if strings.EqualFold(name, "AskUserQuestion") {
		title, fields := claudeQuestions(input)
		answer, ok := c.w.ask(ctx, title, fields)
		if !ok {
			c.replyTool(id, false, input, "")
			return
		}
		updated := map[string]any{}
		_ = json.Unmarshal(input, &updated)
		updated["answers"] = map[string]string{"q1": parseAsk(answer)}
		raw, _ := json.Marshal(updated)
		c.replyTool(id, true, raw, parseAsk(answer))
		return
	}
	req := claudeApproval(name, input)
	if !c.w.approve(ctx, req) {
		c.replyTool(id, false, input, "")
		return
	}
	c.replyTool(id, true, input, "")
}

func claudeApproval(name string, input json.RawMessage) acpworker.Approval {
	req := acpworker.Approval{Name: name, Title: name, Input: input, Kind: "other"}
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	switch strings.ToLower(name) {
	case "bash", "shell":
		req.Kind = "execute"
		req.Name = "shell"
		if cmd, _ := in["command"].(string); cmd != "" {
			req.Command = cmd
		}
	case "read", "read_file":
		req.Kind = "read"
		req.Paths = pathFields(in, "file_path", "path")
	case "edit", "write", "multiedit", "notebookedit":
		req.Kind = "edit"
		req.Paths = pathFields(in, "file_path", "path")
	case "glob", "grep":
		req.Kind = "search"
		req.Paths = pathFields(in, "path")
	case "webfetch", "websearch":
		req.Kind = "fetch"
	}
	return req
}

func pathFields(in map[string]any, keys ...string) []string {
	var out []string
	for _, k := range keys {
		if s, _ := in[k].(string); strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c *claudeClient) replyTool(id string, allow bool, input json.RawMessage, _ string) {
	behavior := "deny"
	if allow {
		behavior = "allow"
	}
	var updated any
	_ = json.Unmarshal(input, &updated)
	c.replyControl(id, map[string]any{"behavior": behavior, "updatedInput": updated})
}

func (c *claudeClient) answerHook(id, callback string, raw json.RawMessage) {
	var payload struct {
		Input struct {
			HookEventName string `json:"hook_event_name"`
			AgentID       string `json:"agent_id"`
		} `json:"input"`
	}
	_ = json.Unmarshal(raw, &payload)
	// 子代理 hook 不吃这句。
	if payload.Input.AgentID != "" {
		c.replyControl(id, map[string]any{})
		return
	}
	text := c.takeSteer()
	out := map[string]any{}
	if text != "" {
		switch payload.Input.HookEventName {
		case "Stop":
			out["decision"] = "block"
			out["reason"] = text
		default:
			out["hookSpecificOutput"] = map[string]any{"hookEventName": payload.Input.HookEventName, "additionalContext": text}
		}
	}
	c.replyControl(id, out)
}

func (c *claudeClient) replyControl(id string, response map[string]any) {
	if c.proc == nil {
		return
	}
	_ = c.proc.lines.write(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": id,
			"response":   response,
		},
	})
}

func (c *claudeClient) finish(err error) {
	select {
	case c.result <- claudeResult{err: err}:
	default:
	}
}

func looksProtocol(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "not json") || strings.Contains(low, "protocol") || strings.Contains(low, "unknown command")
}

func (w *Worker) log(line string) {
	if w.cfg.Log != nil {
		w.cfg.Log(line)
	}
}
