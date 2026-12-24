// fake.go 是测试进程自扮的原生 CLI。YOYO_NATIVE_FAKE 为 claude、codex 或 zcode 时由 TestMain 进来，不跑测试。

package nativeworker

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

func runFake(kind string) {
	switch kind {
	case "claude":
		fakeClaude()
	case "codex":
		fakeCodex()
	case "zcode":
		fakeZcode()
	case "mute":
		fmt.Println("this is not a protocol")
		os.Exit(2)
	default:
		os.Exit(2)
	}
}

func fakeEnv(name string) bool { return os.Getenv(name) == "1" }

func fakeClaude() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 8<<20)
	session := "claude-sess-1"
	resumeDead := false
	if hasArg("--resume") {
		if argAfter("--resume") == "dead" {
			resumeDead = true
		} else {
			session = argAfter("--resume")
		}
	}
	writeJSON(map[string]any{"type": "system", "subtype": "init", "session_id": session})
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		typ, _ := msg["type"].(string)
		switch typ {
		case "control_request":
			id, _ := msg["request_id"].(string)
			req, _ := msg["request"].(map[string]any)
			sub, _ := req["subtype"].(string)
			if sub == "initialize" {
				writeJSON(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": map[string]any{"commands": []any{}}}})
			}
			if sub == "interrupt" {
				writeJSON(map[string]any{"type": "result", "subtype": "error", "is_error": true, "error": "interrupted", "session_id": session})
			}
		case "control_response":
			// 工人对权限或提问的答复。假 CLI 在发出请求后自己读。
		case "user":
			if resumeDead {
				writeJSON(map[string]any{"type": "result", "subtype": "error", "is_error": true, "error": "resume session not found", "session_id": ""})
				return
			}
			text := claudeUserText(msg)
			if fakeEnv("YOYO_NATIVE_ASK") {
				writeJSON(map[string]any{"type": "control_request", "request_id": "ask-1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "Bash", "input": map[string]any{"command": "echo hi"},
				}})
				if !waitClaudeAllow(in) {
					writeJSON(map[string]any{"type": "assistant", "session_id": session, "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "denied"}}}})
					writeJSON(map[string]any{"type": "result", "subtype": "success", "result": "denied", "session_id": session})
					continue
				}
			}
			if fakeEnv("YOYO_NATIVE_QUESTION") {
				writeJSON(map[string]any{"type": "control_request", "request_id": "q-1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "AskUserQuestion",
					"input": map[string]any{"questions": []map[string]any{{
						"question": "选哪个？",
						"options":  []map[string]any{{"label": "第一项"}, {"label": "第二项"}},
					}}},
				}})
				picked := waitClaudeAnswer(in)
				writeJSON(map[string]any{"type": "assistant", "session_id": session, "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "picked:" + picked}}}})
				writeJSON(map[string]any{"type": "result", "subtype": "success", "result": "picked:" + picked, "session_id": session})
				continue
			}
			if fakeEnv("YOYO_NATIVE_SPEAK_HOLD") {
				writeJSON(map[string]any{"type": "assistant", "session_id": session, "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "claude:working"}}}})
				time.Sleep(30 * time.Second)
			}
			if fakeEnv("YOYO_NATIVE_HOLD") {
				time.Sleep(30 * time.Second)
			}
			if fakeEnv("YOYO_NATIVE_STEER") {
				var ctx string
				for i := 0; i < 40 && ctx == ""; i++ {
					writeJSON(map[string]any{"type": "control_request", "request_id": "hook-1", "request": map[string]any{
						"subtype": "hook_callback", "callback_id": "yoyo-steer-PreToolUse",
						"input": map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash"},
					}})
					ctx = waitClaudeHook(in)
					if ctx == "" {
						time.Sleep(50 * time.Millisecond)
					}
				}
				text = text + "|" + ctx
			}
			if fakeEnv("YOYO_NATIVE_LOGIN") {
				writeJSON(map[string]any{"type": "result", "subtype": "error", "is_error": true, "error": "Failed to authenticate: this login reached its time limit and cannot be renewed", "session_id": session})
				continue
			}
			if fakeEnv("YOYO_NATIVE_QUOTA") {
				writeJSON(map[string]any{"type": "result", "subtype": "error", "is_error": true, "error": "Failed to authenticate: You've hit your 5-hour limit", "session_id": session})
				continue
			}
			writeJSON(map[string]any{"type": "assistant", "session_id": session, "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "claude:" + text}}}})
			writeJSON(map[string]any{"type": "result", "subtype": "success", "result": "", "session_id": session})
			if fakeEnv("YOYO_NATIVE_EXIT") {
				os.Exit(0)
			}
		}
	}
}

func waitClaudeAllow(in *bufio.Scanner) bool {
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if msg["type"] != "control_response" {
			continue
		}
		resp, _ := msg["response"].(map[string]any)
		inner, _ := resp["response"].(map[string]any)
		behavior, _ := inner["behavior"].(string)
		return behavior == "allow"
	}
	return false
}

func waitClaudeAnswer(in *bufio.Scanner) string {
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if msg["type"] != "control_response" {
			continue
		}
		resp, _ := msg["response"].(map[string]any)
		inner, _ := resp["response"].(map[string]any)
		updated, _ := inner["updatedInput"].(map[string]any)
		if answers, ok := updated["answers"].(map[string]any); ok {
			if s, _ := answers["q1"].(string); s != "" {
				return s
			}
		}
		behavior, _ := inner["behavior"].(string)
		return behavior
	}
	return ""
}

func waitClaudeHook(in *bufio.Scanner) string {
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) && in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if msg["type"] != "control_response" {
			continue
		}
		resp, _ := msg["response"].(map[string]any)
		inner, _ := resp["response"].(map[string]any)
		if spec, ok := inner["hookSpecificOutput"].(map[string]any); ok {
			if s, _ := spec["additionalContext"].(string); s != "" {
				return s
			}
		}
		return ""
	}
	return ""
}

func claudeUserText(msg map[string]any) string {
	m, _ := msg["message"].(map[string]any)
	content, _ := m["content"].([]any)
	var parts []string
	for _, c := range content {
		item, _ := c.(map[string]any)
		if s, _ := item["text"].(string); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

func fakeCodex() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 8<<20)
	thread := "thread-1"
	turn := "turn-1"
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": 0, "error": map[string]any{"code": -32700, "message": "parse"}})
			continue
		}
		method, _ := msg["method"].(string)
		id := msg["id"]
		params, _ := msg["params"].(map[string]any)
		switch method {
		case "initialize":
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"ok": true}})
		case "initialized":
		case "thread/resume":
			tid, _ := params["threadId"].(string)
			if tid == "dead" {
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32000, "message": "thread not found"}})
				continue
			}
			thread = tid
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"thread": map[string]any{"id": thread}}})
		case "thread/start":
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"thread": map[string]any{"id": thread}}})
		case "turn/start":
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"turn": map[string]any{"id": turn}}})
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/started", "params": map[string]any{"turn": map[string]any{"id": turn}}})
			text := codexInputText(params)
			if fakeEnv("YOYO_NATIVE_ASK") {
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "item/commandExecution/requestApproval", "params": map[string]any{"command": "echo hi"}})
				if !waitCodexDecision(in, 99) {
					writeJSON(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"delta": "denied"}})
					writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turn, "status": "completed"}}})
					continue
				}
			}
			if fakeEnv("YOYO_NATIVE_QUESTION") {
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": 98, "method": "mcpServer/elicitation/request", "params": map[string]any{
					"message":         "选哪个？",
					"requestedSchema": map[string]any{"properties": map[string]any{"choice": map[string]any{"title": "选哪个？", "enum": []string{"第一项", "第二项"}}}},
				}})
				picked := waitCodexElicit(in, 98)
				text = "picked:" + picked
			}
			if fakeEnv("YOYO_NATIVE_SPEAK_HOLD") {
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"delta": "codex:working"}})
				time.Sleep(30 * time.Second)
			}
			if fakeEnv("YOYO_NATIVE_HOLD") {
				extra, interrupted := holdCodex(in, id)
				if interrupted {
					continue
				}
				text = text + extra
			}
			if fakeEnv("YOYO_NATIVE_LOGIN") {
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turn, "status": "failed", "error": "Failed to authenticate: this login reached its time limit and cannot be renewed"}}})
				continue
			}
			if fakeEnv("YOYO_NATIVE_QUOTA") {
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turn, "status": "failed", "error": "Failed to authenticate: You've hit your 5-hour limit"}}})
				continue
			}
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"delta": "codex:" + text}})
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turn, "status": "completed"}}})
			if fakeEnv("YOYO_NATIVE_EXIT") {
				os.Exit(0)
			}
		case "turn/steer":
			text := codexInputText(params)
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"ok": true}})
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"delta": "steer:" + text}})
		case "turn/interrupt":
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"ok": true}})
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turn, "status": "interrupted"}}})
		default:
			if id != nil {
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
			}
		}
	}
}

func holdCodex(in *bufio.Scanner, _ any) (string, bool) {
	deadline := time.Now().Add(30 * time.Second)
	var extra string
	for time.Now().Before(deadline) && in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		method, _ := msg["method"].(string)
		id := msg["id"]
		params, _ := msg["params"].(map[string]any)
		switch method {
		case "turn/steer":
			extra = codexInputText(params)
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"ok": true}})
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"delta": "steer:" + extra}})
		case "turn/interrupt":
			writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"ok": true}})
			writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": "turn-1", "status": "interrupted"}}})
			return extra, true
		}
	}
	return extra, false
}

func waitCodexDecision(in *bufio.Scanner, want int) bool {
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if intID(msg["id"]) != want {
			continue
		}
		result, _ := msg["result"].(map[string]any)
		dec, _ := result["decision"].(string)
		return dec == "accept"
	}
	return false
}

func waitCodexElicit(in *bufio.Scanner, want int) string {
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if intID(msg["id"]) != want {
			continue
		}
		result, _ := msg["result"].(map[string]any)
		if result["action"] != "accept" {
			return "declined"
		}
		content, _ := result["content"].(map[string]any)
		if s, _ := content["choice"].(string); s != "" {
			return s
		}
		return "accepted"
	}
	return ""
}

func fakeZcode() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 8<<20)
	session := "zcode-sess-1"
	for in.Scan() {
		line := in.Bytes()
		if strings.Contains(string(line), `"jsonrpc"`) {
			writeJSON(map[string]any{"id": 0, "error": map[string]any{"code": -32600, "message": "jsonrpc not allowed"}})
			continue
		}
		var msg map[string]any
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		method, _ := msg["method"].(string)
		id := msg["id"]
		params, _ := msg["params"].(map[string]any)
		switch method {
		case "session/create":
			writeJSON(map[string]any{"id": 50, "method": "session/requestRuntimePreferences", "params": map[string]any{}})
			if !waitZcodePrefs(in) {
				writeJSON(map[string]any{"id": id, "error": map[string]any{"code": -32022, "message": "runtime preferences missing"}})
				continue
			}
			if mode, _ := params["mode"].(string); mode == "yolo" {
				writeJSON(map[string]any{"id": id, "error": map[string]any{"code": -32602, "message": "yolo refused by test"}})
				continue
			}
			writeJSON(map[string]any{"id": id, "result": map[string]any{"session": map[string]any{"sessionId": session}}})
		case "session/resume":
			sid, _ := params["sessionId"].(string)
			if _, has := params["mode"]; has {
				writeJSON(map[string]any{"id": id, "error": map[string]any{"code": -32602, "message": "Unrecognized key: mode"}})
				continue
			}
			if sid == "dead" {
				writeJSON(map[string]any{"id": id, "error": map[string]any{"code": -32004, "message": "Session not found"}})
				continue
			}
			session = sid
			writeJSON(map[string]any{"id": id, "result": map[string]any{"session": map[string]any{"sessionId": session}}})
		case "session/subscribe":
			writeJSON(map[string]any{"id": id, "result": map[string]any{"eventSeq": 1}})
		case "session/send":
			writeJSON(map[string]any{"id": id, "result": map[string]any{"ok": true}})
			text, _ := params["content"].(string)
			if fakeEnv("YOYO_NATIVE_ASK") {
				writeJSON(map[string]any{"id": 77, "method": "interaction/requestPermission", "params": map[string]any{"kind": "command", "command": "echo hi", "title": "run"}})
				if !waitZcodeAllow(in, 77) {
					writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "assistant", "text": "denied"}})
					writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "turn.completed"}})
					continue
				}
			}
			if fakeEnv("YOYO_NATIVE_SPEAK_HOLD") {
				writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "assistant", "text": "zcode:working"}})
				time.Sleep(30 * time.Second)
			}
			if fakeEnv("YOYO_NATIVE_HOLD") {
				time.Sleep(30 * time.Second)
			}
			if fakeEnv("YOYO_NATIVE_LOGIN") {
				writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "turn.failed", "text": "Failed to authenticate: this login reached its time limit and cannot be renewed"}})
				continue
			}
			if fakeEnv("YOYO_NATIVE_QUOTA") {
				writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "turn.failed", "text": "Failed to authenticate: You've hit your 5-hour limit"}})
				continue
			}
			writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "assistant", "text": "zcode:" + text}})
			writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "turn.completed"}})
			if fakeEnv("YOYO_NATIVE_EXIT") {
				os.Exit(0)
			}
		case "session/stop":
			writeJSON(map[string]any{"id": id, "result": map[string]any{"ok": true}})
			writeJSON(map[string]any{"method": "session/event", "params": map[string]any{"type": "turn.completed"}})
		default:
			if id != nil && method != "" {
				writeJSON(map[string]any{"id": id, "result": map[string]any{}})
			}
		}
	}
}

func waitZcodePrefs(in *bufio.Scanner) bool {
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if intID(msg["id"]) != 50 {
			continue
		}
		result, _ := msg["result"].(map[string]any)
		auto, _ := result["askUserQuestionAutoResolutionEnabled"].(bool)
		return result != nil && !auto
	}
	return false
}

func waitZcodeAllow(in *bufio.Scanner, want int) bool {
	for in.Scan() {
		var msg map[string]any
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		if intID(msg["id"]) != want {
			continue
		}
		result, _ := msg["result"].(map[string]any)
		dec, _ := result["decision"].(string)
		return dec == "allow"
	}
	return false
}

func writeJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	_ = enc.Encode(v)
}

func hasArg(flag string) bool {
	for _, a := range os.Args {
		if a == flag {
			return true
		}
	}
	return false
}

func argAfter(flag string) string {
	for i, a := range os.Args {
		if a == flag && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

func intID(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case json.Number:
		n, _ := t.Int64()
		return int(n)
	default:
		return 0
	}
}

func codexInputText(params map[string]any) string {
	input, _ := params["input"].([]any)
	var parts []string
	for _, item := range input {
		m, _ := item.(map[string]any)
		if s, _ := m["text"].(string); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}
