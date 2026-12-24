// zcode.go 讲 ZCode app-server：帧是 {id,method,params}，带 jsonrpc:"2.0" 会被拒。
// session/create 或 session/resume → session/subscribe → session/send。取消 session/stop。
// 不设 mode: yolo。interaction/requestPermission 问人。session/requestRuntimePreferences 必须回答。

package nativeworker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/acpworker"
)

const zcodeResumeGone = -32004

type zcodeClient struct {
	w      *Worker
	launch acp.Launch
	proc   *proc

	mu        sync.Mutex
	next      int
	pending   map[int]chan rpcReply
	session   string
	done      chan error
	canceling atomic.Bool
}

func newZcode(w *Worker, launch acp.Launch) *zcodeClient {
	return &zcodeClient{w: w, launch: launch, pending: map[int]chan rpcReply{}, done: make(chan error, 1)}
}

func (c *zcodeClient) connect(ctx context.Context) error {
	p, err := startProc(c.launch, c.w.spec.Dir)
	if err != nil {
		return err
	}
	p.spare = c.w.spareListeners
	c.proc = p
	go c.readLoop()
	resumed := false
	if ptr := strings.TrimSpace(c.w.pointer); ptr != "" {
		params := map[string]any{"sessionId": ptr}
		if mcp := zcodeMCP(c.w.cfg.MCPURL, c.w.cfg.MCPToken, c.w.exe()); len(mcp) > 0 {
			params["mcpServers"] = mcp
		}
		result, err := c.request(ctx, "session/resume", params)
		if err == nil {
			if id := zcodeSessionID(result); id != "" {
				c.session = id
				resumed = true
			}
		} else if zcodeGone(err) {
			return errResume
		} else if looksTransport(err) || looksProtocol(err) {
			if looksProtocol(err) {
				return errProtocol
			}
			return err
		}
	}
	if !resumed {
		params := map[string]any{
			"workspace":   map[string]any{"workspacePath": c.w.spec.Dir, "workspaceKey": firstNonEmpty(c.w.spec.TicketID, c.w.spec.Dir)},
			"persistence": "immediate",
		}
		if mcp := zcodeMCP(c.w.cfg.MCPURL, c.w.cfg.MCPToken, c.w.exe()); len(mcp) > 0 {
			params["mcpServers"] = mcp
		}
		result, err := c.request(ctx, "session/create", params)
		if err != nil {
			if looksProtocol(err) || looksTransport(err) {
				return errProtocol
			}
			return err
		}
		id := zcodeSessionID(result)
		if id == "" {
			return errors.New("zcode session/create returned no sessionId")
		}
		c.session = id
	}
	if _, err := c.request(ctx, "session/subscribe", map[string]any{"sessionId": c.session, "deliveryKind": "desktop-continuous"}); err != nil {
		return err
	}
	return nil
}

func (c *zcodeClient) prompt(ctx context.Context, text string) error {
	c.canceling.Store(false)
	select {
	case <-c.done:
	default:
	}
	if _, err := c.request(ctx, "session/send", map[string]any{"sessionId": c.session, "content": text}); err != nil {
		return err
	}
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
		return takeExit(c.done, errors.New("zcode exited: "+c.proc.stderr.String()))
	}
}

func (c *zcodeClient) cancel() {
	c.canceling.Store(true)
	if c.session == "" || c.proc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = c.request(ctx, "session/stop", map[string]any{"sessionId": c.session})
}

func (c *zcodeClient) steer(string) (bool, string) { return false, "provider_rejected" }

func (c *zcodeClient) close() {
	if c.proc != nil {
		c.proc.close()
	}
}

func (c *zcodeClient) sid() string { return c.session }

func (c *zcodeClient) alive() bool { return c.proc != nil && !c.proc.exited() }

func (c *zcodeClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan rpcReply, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.proc.lines.write(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return r.result, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.proc.done:
		r, err := takeReply(ch, errors.New("zcode exited"))
		if err != nil {
			return nil, err
		}
		return r.result, r.err
	case <-time.After(30 * time.Second):
		return nil, errors.New("zcode " + method + " timeout")
	}
}

func (c *zcodeClient) readLoop() {
	for {
		raw, err := c.proc.lines.read()
		if err != nil {
			if looksProtocol(err) {
				c.finish(errProtocol)
				return
			}
			c.finish(errors.New("zcode stdout closed"))
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if json.Unmarshal(raw, &msg) != nil {
			c.finish(errProtocol)
			return
		}
		hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
		switch {
		case hasID && msg.Method != "":
			go c.onServer(msg.ID, msg.Method, msg.Params)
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

func (c *zcodeClient) onServer(id json.RawMessage, method string, params json.RawMessage) {
	ctx := context.Background()
	switch method {
	case "session/requestRuntimePreferences":
		c.respond(id, map[string]any{
			"nativeSearchEnhancementsEnabled":      false,
			"memoryEnabled":                        false,
			"askUserQuestionAutoResolutionEnabled": false,
			"modelContextBudgetStrategy":           "preflight-v1",
		})
	case "interaction/requestPermission":
		var p struct {
			Kind    string `json:"kind"`
			Title   string `json:"title"`
			Command string `json:"command"`
			Path    string `json:"path"`
			Tool    string `json:"tool"`
		}
		_ = json.Unmarshal(params, &p)
		req := acpworker.Approval{Kind: zcodeKind(p.Kind, p.Tool), Name: firstNonEmpty(p.Tool, p.Kind), Title: p.Title, Command: p.Command, Input: params}
		if p.Path != "" {
			req.Paths = []string{p.Path}
		}
		ok := c.w.approve(ctx, req)
		decision := "deny"
		if ok {
			decision = "allow"
		}
		c.respond(id, map[string]any{"decision": decision})
	default:
		_ = c.proc.lines.write(map[string]any{"id": json.RawMessage(id), "error": map[string]any{"code": -32601, "message": "method not supported"}})
	}
}

func zcodeKind(kind, tool string) string {
	s := strings.ToLower(kind + " " + tool)
	switch {
	case strings.Contains(s, "command") || strings.Contains(s, "shell") || strings.Contains(s, "bash"):
		return "execute"
	case strings.Contains(s, "edit") || strings.Contains(s, "write") || strings.Contains(s, "file"):
		return "edit"
	case strings.Contains(s, "read"):
		return "read"
	default:
		return "other"
	}
}

func (c *zcodeClient) onNotify(method string, params json.RawMessage) {
	if method != "session/event" {
		return
	}
	var ev struct {
		Type    string `json:"type"`
		Kind    string `json:"kind"`
		Text    string `json:"text"`
		Delta   string `json:"delta"`
		Name    string `json:"name"`
		ID      string `json:"id"`
		CallID  string `json:"callId"`
		Status  string `json:"status"`
		Output  string `json:"output"`
		Content string `json:"content"`
	}
	_ = json.Unmarshal(params, &ev)
	kind := firstNonEmpty(ev.Type, ev.Kind)
	switch kind {
	case "assistant", "message", "text", "agent_message":
		c.w.jr.say(firstNonEmpty(ev.Text, ev.Delta, ev.Content))
	case "reasoning", "thought":
		c.w.jr.think(firstNonEmpty(ev.Text, ev.Delta))
	case "tool_call", "tool":
		c.w.jr.tool(firstNonEmpty(ev.CallID, ev.ID), firstNonEmpty(ev.Name, "tool"), ev.Content)
	case "tool_result":
		c.w.jr.result(firstNonEmpty(ev.CallID, ev.ID), ev.Name, firstNonEmpty(ev.Output, ev.Text), ev.Status == "error")
	case "turn.completed", "turn_completed", "completed":
		if c.canceling.Load() {
			c.finish(context.Canceled)
			return
		}
		c.finish(nil)
	case "turn.failed", "error":
		c.finish(errors.New(firstNonEmpty(ev.Text, "zcode turn failed")))
	}
}

func (c *zcodeClient) respond(id json.RawMessage, result any) {
	_ = c.proc.lines.write(map[string]any{"id": json.RawMessage(id), "result": result})
}

func (c *zcodeClient) finish(err error) {
	select {
	case c.done <- err:
	default:
	}
}

func zcodeSessionID(raw json.RawMessage) string {
	var snap struct {
		Session struct {
			SessionID string `json:"sessionId"`
		} `json:"session"`
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(raw, &snap)
	return firstNonEmpty(snap.Session.SessionID, snap.SessionID)
}

func zcodeGone(err error) bool {
	var rpc *rpcError
	return errors.As(err, &rpc) && rpc != nil && rpc.Code == zcodeResumeGone
}
