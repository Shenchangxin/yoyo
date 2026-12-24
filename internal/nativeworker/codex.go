// codex.go 讲 Codex app-server：initialize → thread/resume 或 thread/start → turn/start。
// 取消用 turn/interrupt，插话用 turn/steer。审批问人，不一律 accept。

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

type codexClient struct {
	w      *Worker
	launch acp.Launch
	proc   *proc

	mu        sync.Mutex
	next      int
	pending   map[int]chan rpcReply
	thread    string
	turn      string
	done      chan error
	canceling atomic.Bool
}

type rpcReply struct {
	result json.RawMessage
	err    error
}

func newCodex(w *Worker, launch acp.Launch) *codexClient {
	return &codexClient{w: w, launch: launch, pending: map[int]chan rpcReply{}, done: make(chan error, 1)}
}

func (c *codexClient) connect(ctx context.Context) error {
	p, err := startProc(c.launch, c.w.spec.Dir)
	if err != nil {
		return err
	}
	p.spare = c.w.spareListeners
	c.proc = p
	go c.readLoop()
	_, err = c.request(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "yoyo", "title": "yoyo", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true},
	})
	if err != nil {
		if looksProtocol(err) || errors.Is(err, io.EOF) || looksTransport(err) {
			return errProtocol
		}
		return err
	}
	_ = c.proc.lines.write(map[string]any{"jsonrpc": "2.0", "method": "initialized"})
	resumed := false
	if ptr := strings.TrimSpace(c.w.pointer); ptr != "" {
		result, err := c.request(ctx, "thread/resume", map[string]any{"threadId": ptr, "cwd": c.w.spec.Dir})
		if err == nil {
			if id := threadID(result); id != "" {
				c.thread = id
				resumed = true
			}
		} else if looksTransport(err) {
			return err
		}
	}
	if !resumed {
		params := map[string]any{"cwd": c.w.spec.Dir}
		if c.w.cfg.Model != "" {
			params["model"] = c.w.cfg.Model
		}
		result, err := c.request(ctx, "thread/start", params)
		if err != nil {
			if c.w.pointer != "" {
				return errResume
			}
			return err
		}
		id := threadID(result)
		if id == "" {
			return errors.New("codex thread/start returned no thread ID")
		}
		c.thread = id
	}
	return nil
}

func (c *codexClient) prompt(ctx context.Context, text string) error {
	c.canceling.Store(false)
	select {
	case <-c.done:
	default:
	}
	params := map[string]any{
		"threadId": c.thread,
		"input":    []map[string]any{{"type": "text", "text": text}},
	}
	if c.w.cfg.Effort != "" {
		params["effort"] = c.w.cfg.Effort
	}
	result, err := c.request(ctx, "turn/start", params)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.turn = turnID(result)
	c.mu.Unlock()
	select {
	case err := <-c.done:
		return err
	case <-ctx.Done():
		c.cancel()
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
		}
		return ctx.Err()
	case <-c.proc.done:
		return takeExit(c.done, errors.New("codex exited: "+c.proc.stderr.String()))
	}
}

func (c *codexClient) cancel() {
	c.canceling.Store(true)
	c.mu.Lock()
	thread, turn := c.thread, c.turn
	c.mu.Unlock()
	if thread == "" || c.proc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = c.request(ctx, "turn/interrupt", map[string]any{"threadId": thread, "turnId": turn})
}

func (c *codexClient) steer(text string) (bool, string) {
	if !CanSteer("codex", c.w.cfg.CLIVersion) {
		return false, "provider_rejected"
	}
	c.mu.Lock()
	thread, turn := c.thread, c.turn
	c.mu.Unlock()
	if thread == "" || turn == "" {
		return false, "turn_not_started"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_, err := c.request(ctx, "turn/steer", map[string]any{
		"threadId": thread, "expectedTurnId": turn,
		"input": []map[string]any{{"type": "text", "text": text}},
	})
	if err != nil {
		if ctx.Err() != nil {
			return false, "timeout"
		}
		low := strings.ToLower(err.Error())
		if strings.Contains(low, "ended") || strings.Contains(low, "no active") {
			return false, "turn_ended"
		}
		return false, "provider_rejected"
	}
	return true, ""
}

func (c *codexClient) close() {
	if c.proc != nil {
		c.proc.close()
	}
}

func (c *codexClient) sid() string { return c.thread }

func (c *codexClient) alive() bool { return c.proc != nil && !c.proc.exited() }

func (c *codexClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan rpcReply, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	raw, _ := json.Marshal(params)
	if err := c.proc.lines.write(rpcMsg{JSONRPC: "2.0", ID: rpcID(id), Method: method, Params: raw}); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return r.result, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.proc.done:
		r, err := takeReply(ch, errors.New("codex exited"))
		if err != nil {
			return nil, err
		}
		return r.result, r.err
	}
}

func (c *codexClient) readLoop() {
	for {
		raw, err := c.proc.lines.read()
		if err != nil {
			if looksProtocol(err) {
				c.failPending(errProtocol)
				c.finish(errProtocol)
				return
			}
			c.failPending(errors.New("codex stdout closed"))
			c.finish(errors.New("codex stdout closed"))
			return
		}
		var msg rpcMsg
		if json.Unmarshal(raw, &msg) != nil || (msg.JSONRPC == "" && msg.Method == "" && len(msg.ID) == 0) {
			c.failPending(errProtocol)
			c.finish(errProtocol)
			return
		}
		hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
		switch {
		case hasID && msg.Method != "":
			go c.onServer(msg)
		case hasID:
			id := parseID(msg.ID)
			c.mu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if ch != nil {
				if msg.Error != nil {
					ch <- rpcReply{err: msg.Error}
				} else {
					ch <- rpcReply{result: msg.Result}
				}
			}
		default:
			c.onNotify(msg.Method, msg.Params)
		}
	}
}

func (c *codexClient) onNotify(method string, params json.RawMessage) {
	switch method {
	case "turn/started":
		if id := turnID(params); id != "" {
			c.mu.Lock()
			c.turn = id
			c.mu.Unlock()
		}
	case "item/agentMessage/delta", "item/reasoning/delta":
		var p struct {
			Delta string `json:"delta"`
			Text  string `json:"text"`
		}
		_ = json.Unmarshal(params, &p)
		text := firstNonEmpty(p.Delta, p.Text)
		if strings.Contains(method, "reasoning") {
			c.w.jr.think(text)
		} else {
			c.w.jr.say(text)
		}
	case "item/started", "item/completed":
		c.onItem(method, params)
	case "turn/completed":
		if c.canceling.Load() {
			c.finish(context.Canceled)
			return
		}
		var p struct {
			Turn struct {
				Status string `json:"status"`
				Error  string `json:"error"`
			} `json:"turn"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal(params, &p)
		status := firstNonEmpty(p.Turn.Status, p.Status)
		if status == "failed" || status == "error" {
			c.finish(errors.New(firstNonEmpty(p.Turn.Error, "codex turn failed")))
			return
		}
		c.finish(nil)
	case "account/rateLimits/updated":
		if c.w.cfg.OnQuota != nil {
			c.w.cfg.OnQuota(params)
		}
	}
}

func (c *codexClient) onItem(method string, params json.RawMessage) {
	var p struct {
		Item struct {
			ID      string          `json:"id"`
			Type    string          `json:"type"`
			Text    string          `json:"text"`
			Command string          `json:"command"`
			Status  string          `json:"status"`
			Output  json.RawMessage `json:"aggregatedOutput"`
		} `json:"item"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	switch p.Item.Type {
	case "agentMessage", "agent_message":
		if method == "item/completed" && p.Item.Text != "" {
			c.w.jr.say(p.Item.Text)
		}
	case "commandExecution", "command_execution":
		if method == "item/started" {
			c.w.jr.tool(p.Item.ID, "shell", p.Item.Command)
		} else {
			c.w.jr.result(p.Item.ID, "shell", clipJSON(p.Item.Output), p.Item.Status == "failed")
		}
	case "fileChange", "file_change":
		if method == "item/started" {
			c.w.jr.tool(p.Item.ID, "edit_file", clipJSON(params))
		} else {
			c.w.jr.result(p.Item.ID, "edit_file", p.Item.Status, p.Item.Status == "failed")
		}
	}
}

func (c *codexClient) onServer(msg rpcMsg) {
	ctx := context.Background()
	switch msg.Method {
	case "item/commandExecution/requestApproval", "execCommandApproval":
		var p struct {
			Command string `json:"command"`
			Reason  string `json:"reason"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		ok := c.w.approve(ctx, acpworker.Approval{Kind: "execute", Name: "shell", Title: firstNonEmpty(p.Reason, p.Command), Command: p.Command, Input: msg.Params})
		c.reply(msg.ID, map[string]any{"decision": decision(ok)})
	case "item/fileChange/requestApproval", "applyPatchApproval":
		ok := c.w.approve(ctx, acpworker.Approval{Kind: "edit", Name: "edit_file", Title: "file change", Input: msg.Params})
		c.reply(msg.ID, map[string]any{"decision": decision(ok)})
	case "item/permissions/requestApproval":
		ok := c.w.approve(ctx, acpworker.Approval{Kind: "other", Name: "permissions", Title: "permissions", Input: msg.Params})
		if ok {
			c.reply(msg.ID, map[string]any{"permissions": json.RawMessage(msg.Params), "scope": "turn"})
		} else {
			c.reply(msg.ID, map[string]any{"permissions": map[string]any{}, "scope": "turn"})
		}
	case "mcpServer/elicitation/request":
		c.onElicit(ctx, msg)
	default:
		_ = c.proc.lines.write(rpcMsg{JSONRPC: "2.0", ID: msg.ID, Error: &rpcError{Code: -32601, Message: "method not supported"}})
	}
}

func (c *codexClient) onElicit(ctx context.Context, msg rpcMsg) {
	var p struct {
		Message string `json:"message"`
		Schema  struct {
			Properties map[string]struct {
				Title string   `json:"title"`
				Enum  []string `json:"enum"`
			} `json:"properties"`
		} `json:"requestedSchema"`
	}
	_ = json.Unmarshal(msg.Params, &p)
	var fields []askField
	for name, prop := range p.Schema.Properties {
		field := askField{Name: name, Title: firstNonEmpty(prop.Title, name)}
		for _, opt := range prop.Enum {
			field.Options = append(field.Options, askOption{ID: opt, Label: opt})
		}
		if len(field.Options) > 0 {
			fields = append(fields, field)
		}
	}
	answer, ok := c.w.ask(ctx, p.Message, fields)
	if !ok {
		c.reply(msg.ID, map[string]any{"action": "decline"})
		return
	}
	content := map[string]any{}
	if len(fields) == 1 {
		content[fields[0].Name] = parseAsk(answer)
	}
	c.reply(msg.ID, map[string]any{"action": "accept", "content": content})
}

func (c *codexClient) reply(id json.RawMessage, result any) {
	raw, _ := json.Marshal(result)
	_ = c.proc.lines.write(rpcMsg{JSONRPC: "2.0", ID: id, Result: raw})
}

func (c *codexClient) failPending(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, ch := range c.pending {
		ch <- rpcReply{err: err}
		delete(c.pending, id)
	}
}

func (c *codexClient) finish(err error) {
	select {
	case c.done <- err:
	default:
	}
}

func decision(ok bool) string {
	if ok {
		return "accept"
	}
	return "decline"
}

func threadID(raw json.RawMessage) string {
	var r struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		ThreadID string `json:"threadId"`
		ID       string `json:"id"`
	}
	_ = json.Unmarshal(raw, &r)
	return firstNonEmpty(r.Thread.ID, r.ThreadID, r.ID)
}

func turnID(raw json.RawMessage) string {
	var r struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
		TurnID string `json:"turnId"`
		ID     string `json:"id"`
	}
	_ = json.Unmarshal(raw, &r)
	return firstNonEmpty(r.Turn.ID, r.TurnID, r.ID)
}

func looksTransport(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "exited") || strings.Contains(low, "closed") || strings.Contains(low, "broken pipe")
}
