// Package api 把 HTTP、WebSocket 和换行分隔的 JSON-RPC 接到应用核心上。
// 工作者进程调用 ServeRPC 时，stdout 只写协议帧。
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/app"
	"github.com/Shenchangxin/yoyo/internal/diaglog"
	"github.com/Shenchangxin/yoyo/internal/idol"
	"github.com/Shenchangxin/yoyo/internal/runtime"
	"github.com/Shenchangxin/yoyo/internal/skin"
	"github.com/Shenchangxin/yoyo/internal/trace"
	"github.com/Shenchangxin/yoyo/internal/video"
)

// Handler 组装 HTTP 路由：个人、页面、视频、偶像、会话、审批、工作区、技能、包、评测、进化、皮肤、远程配对和配置。
// /rpc 与 /api/rpc 走 handleRPC，/ws 与 /api/ws 走 handleWS。会话事件流在 /api/sessions/{id}/events。
// static 非空时挂到 /，并套上角色立绘和立牌中间件；a.Skins 非空时再挂皮肤资源。static 为空时根路径返回纯文本 yoyo api。
func Handler(a *app.App, static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mountPersonal(mux, a)
	mountIM(mux, a)
	mountOrchestrator(mux, a)
	mountSurfaces(mux, a)
	mountVideo(mux, a)
	mountIdol(mux, a)
	mux.HandleFunc("/rpc", handleRPC(a))
	mux.HandleFunc("/api/rpc", handleRPC(a))
	mux.HandleFunc("/ws", handleWS(a))
	mux.HandleFunc("/api/ws", handleWS(a))
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		restRPC(a, w, r, "health", nil)
	})
	mux.HandleFunc("/api/remote/status", func(w http.ResponseWriter, r *http.Request) {
		restRPC(a, w, r, "remote.status", nil)
	})
	mux.HandleFunc("/api/remote/pair", func(w http.ResponseWriter, r *http.Request) {
		restRPC(a, w, r, "remote.pair.begin", nil)
	})
	mux.HandleFunc("/api/remote/approve", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		restRPC(a, w, r, "remote.pair.approve", body)
	})
	mux.HandleFunc("/api/remote/deny", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		restRPC(a, w, r, "remote.pair.deny", body)
	})
	mux.HandleFunc("/api/remote/revoke", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		restRPC(a, w, r, "remote.revoke", body)
	})
	mux.HandleFunc("/api/remote/disable", func(w http.ResponseWriter, r *http.Request) {
		restRPC(a, w, r, "remote.disable", nil)
	})
	mux.HandleFunc("/api/running", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ids": a.RunningIDs(), "runs": a.RunningStatus()})
	})
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			if err := a.ApplyConfigPatch(b); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		writeJSON(w, a.Config)
	})
	mux.HandleFunc("/api/provider/test", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if r.Method == http.MethodPost {
			var body struct {
				ID string `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if strings.TrimSpace(body.ID) != "" {
				id = strings.TrimSpace(body.ID)
			}
		}
		writeJSON(w, a.TestChatProvider(id))
	})
	mux.HandleFunc("/api/providers", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var body struct {
				app.ChatProviderIn
				APIKey string `json:"api_key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			out, err := a.UpsertChatProvider(body.ChatProviderIn, body.APIKey)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, out)
		default:
			writeJSON(w, a.ListChatProviders())
		}
	})
	mux.HandleFunc("/api/providers/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/providers/")
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) == 0 || parts[0] == "" {
			http.NotFound(w, r)
			return
		}
		id := parts[0]
		if len(parts) > 1 && parts[1] == "default" {
			if err := a.SetDefaultChatProvider(id); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if len(parts) > 1 && parts[1] == "test" {
			writeJSON(w, a.TestChatProvider(id))
			return
		}
		if r.Method == http.MethodDelete {
			if err := a.DeleteChatProvider(id); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/mcp/replace", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Servers []app.MCPServerConfig `json:"servers"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := a.ReplaceMCP(body.Servers); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				Workspace string `json:"workspace"`
				Channel   string `json:"channel"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.NewSessionOn(body.Workspace, body.Channel)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			writeJSON(w, m)
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q != "" {
			list, err := a.SearchSessions(q, r.URL.Query().Get("archived") == "1")
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			writeJSON(w, list)
			return
		}
		list, err := a.ListSessions()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, list)
	})
	mux.HandleFunc("/api/session/main", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			ID    string `json:"id"`
			Adopt bool   `json:"adopt"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Adopt {
			if err := a.AdoptMainSession(body.ID); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		m, err := a.MainSession()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, m)
	})
	mux.HandleFunc("/api/sessions/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
		parts := strings.Split(rest, "/")
		id := parts[0]
		if len(parts) > 1 && parts[1] == "events" {
			serveSSE(w, r, a, id)
			return
		}
		if len(parts) > 1 && parts[1] == "context" {
			writeJSON(w, a.ContextUsage(id))
			return
		}
		if len(parts) > 1 && parts[1] == "inventory" {
			writeJSON(w, a.ContextInventory(id))
			return
		}
		if len(parts) > 1 && parts[1] == "plan" && r.Method == http.MethodPost {
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionPlan(id, body.Text)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "restore" && r.Method == http.MethodPost {
			var body struct {
				From string `json:"from"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			note, err := a.RestoreSessionFiles(id, body.From)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"note": note})
			return
		}
		if len(parts) > 1 && parts[1] == "pin" && r.Method == http.MethodPost {
			var body struct {
				Kind   string `json:"kind"`
				Key    string `json:"key"`
				Pinned *bool  `json:"pinned"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			on := true
			if body.Pinned != nil {
				on = *body.Pinned
			}
			m, err := a.ContextPin(id, body.Kind, body.Key, on)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "running" {
			writeJSON(w, map[string]any{"running": a.Running(id)})
			return
		}
		if len(parts) > 1 && parts[1] == "interrupt" && r.Method == http.MethodPost {
			writeJSON(w, a.StopTurn(id))
			return
		}
		if len(parts) > 1 && parts[1] == "retry" && r.Method == http.MethodPost {
			if err := a.RetrySession(id); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if len(parts) > 1 && parts[1] == "fork" && r.Method == http.MethodPost {
			var body struct {
				From string `json:"from"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			var m app.SessionMeta
			var err error
			if strings.TrimSpace(body.From) != "" {
				m, err = a.ForkSessionFrom(id, body.From)
			} else {
				m, err = a.ForkSession(id)
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "title" && r.Method == http.MethodPost {
			var body struct {
				Title string `json:"title"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if err := a.RenameSession(id, body.Title); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if resolved, err := a.ResolveSessionID(id); err == nil {
			id = resolved
		}
		if len(parts) > 1 && parts[1] == "dump" {
			dump, err := a.DumpSession(id)
			if err != nil {
				http.Error(w, err.Error(), 404)
				return
			}
			writeJSON(w, dump)
			return
		}
		if len(parts) > 1 && parts[1] == "trajectory" {
			if len(parts) > 2 && parts[2] == "page" {
				before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
				turns, _ := strconv.Atoi(r.URL.Query().Get("turns"))
				page, err := a.TrajectoryPage(id, before, turns)
				if err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				writeJSON(w, page)
				return
			}
			if len(parts) > 2 && parts[2] == "outline" {
				turns, err := a.TrajectoryOutline(id)
				if err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				writeJSON(w, turns)
				return
			}
			if len(parts) > 2 && parts[2] == "around" {
				seq, _ := strconv.ParseInt(r.URL.Query().Get("seq"), 10, 64)
				turns, _ := strconv.Atoi(r.URL.Query().Get("turns"))
				page, err := a.TrajectoryAround(id, seq, turns)
				if err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				writeJSON(w, page)
				return
			}
			evs, err := a.Trajectory(id)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			writeJSON(w, evs)
			return
		}
		if len(parts) > 1 && parts[1] == "live" {
			after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
			if len(parts) > 2 && parts[2] == "sync" {
				writeJSON(w, a.LiveSync(id, after))
				return
			}
			writeJSON(w, a.LiveSince(id, after))
			return
		}
		if len(parts) > 1 && parts[1] == "trace" {
			tr, err := a.SessionTrace(id)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			writeJSON(w, tr)
			return
		}
		if len(parts) > 2 && parts[1] == "spill" {
			blob, err := a.SpillBlob(id, parts[2])
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					http.Error(w, "not found", 404)
					return
				}
				http.Error(w, err.Error(), 500)
				return
			}
			writeJSON(w, blob)
			return
		}
		if len(parts) > 1 && parts[1] == "messages" && r.Method == http.MethodPost {
			var body struct {
				Text        string           `json:"text"`
				Async       bool             `json:"async"`
				Plan        bool             `json:"plan"`
				RequestID   string           `json:"request_id"`
				Attachments []app.Attachment `json:"attachments"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Async {
				if err := a.StartSendOpts(id, body.Text, body.Plan, app.WithRequestID(body.Attachments, body.RequestID)); err != nil {
					if errors.Is(err, app.ErrQueued) {
						writeJSON(w, map[string]any{"ok": true, "queued": true})
						return
					}
					http.Error(w, err.Error(), http.StatusConflict)
					return
				}
				writeJSON(w, map[string]any{"ok": true, "async": true})
				return
			}
			out, err := a.SendOpts(r.Context(), id, body.Text, nil, a.Hub.Publish, body.Plan)
			if err != nil {
				writeAppErr(w, err)
				return
			}
			writeJSON(w, map[string]any{"text": out})
			return
		}
		if len(parts) > 2 && parts[1] == "messages" && r.Method == http.MethodDelete {
			res, err := a.DeleteMessage(id, parts[2])
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, res)
			return
		}
		if r.Method == http.MethodDelete {
			if err := a.DeleteSession(id); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if len(parts) > 1 && parts[1] == "archive" && r.Method == http.MethodPost {
			var body struct {
				Archived *bool `json:"archived"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			archived := true
			if body.Archived != nil {
				archived = *body.Archived
			}
			m, err := a.ArchiveSession(id, archived)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "pin" && r.Method == http.MethodPost {
			var body struct {
				Pinned bool `json:"pinned"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.PinSession(id, body.Pinned)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "export" {
			text, err := a.ExportSession(id)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"markdown": text})
			return
		}
		if len(parts) > 1 && parts[1] == "steer" && r.Method == http.MethodPost {
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if err := a.Steer(id, body.Text); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if len(parts) > 2 && parts[1] == "queue" && parts[2] == "steer" && r.Method == http.MethodPost {
			var body struct {
				ID string `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			var err error
			if body.ID == "" {
				err = a.SteerQueue(id)
			} else {
				err = a.SteerQueued(id, body.ID)
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if len(parts) > 1 && parts[1] == "queue" {
			if r.Method == http.MethodDelete {
				ok := a.QueueCancel(id, r.URL.Query().Get("id"))
				writeJSON(w, map[string]any{"ok": ok})
				return
			}
			if r.Method == http.MethodPost {
				var body struct {
					ID    string `json:"id"`
					Delta int    `json:"delta"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				writeJSON(w, map[string]any{"ok": a.QueueReorder(id, body.ID, body.Delta)})
				return
			}
			writeJSON(w, a.QueueList(id))
			return
		}
		if len(parts) > 1 && parts[1] == "compact" && r.Method == http.MethodPost {
			var body struct {
				Focus string `json:"focus"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			note, err := a.CompactSessionFocus(id, body.Focus)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"note": note})
			return
		}
		if len(parts) > 1 && parts[1] == "model" && r.Method == http.MethodPost {
			var body struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionModel(id, body.Model)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "auth" && r.Method == http.MethodPost {
			var body struct {
				Mode string `json:"mode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionAuthMode(id, body.Mode)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "profile" && r.Method == http.MethodPost {
			var body struct {
				Profile string `json:"profile_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionProfile(id, body.Profile)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "page" && r.Method == http.MethodPost {
			var body struct {
				Page string `json:"page_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionPage(id, body.Page)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "workspace" && r.Method == http.MethodPost {
			var body struct {
				Workspace string `json:"workspace"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionWorkspace(id, body.Workspace)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "isolate" && r.Method == http.MethodPost {
			var body struct {
				Isolate bool `json:"isolate"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionIsolate(id, body.Isolate)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "worktree" && r.Method == http.MethodPost {
			m, err := a.ApplySessionWorktree(id)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		if len(parts) > 1 && parts[1] == "skills" && r.Method == http.MethodPost {
			var body struct {
				Names []string `json:"names"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m, err := a.SetSessionPinnedSkills(id, body.Names)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, m)
			return
		}
		m, err := a.GetSession(id)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		writeJSON(w, m)
	})
	mux.HandleFunc("/api/approvals", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				ID       string `json:"id"`
				Decision string `json:"decision"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if err := a.ResolveApproval(body.ID, body.Decision); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		writeJSON(w, a.Gate.Pending())
	})
	mux.HandleFunc("/api/mcp/start", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := a.StartMCP(body.Name, body.Command, body.Args); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "tools": a.MCP.Tools()})
	})
	mux.HandleFunc("/api/mcp/stop", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := a.StopMCP(body.Name); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/fs/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ws := q.Get("workspace")
		if ws == "" {
			ws = a.Workspace()
		}
		writeJSON(w, runtime.FuzzySearch(ws, q.Get("q"), 40))
	})
	mux.HandleFunc("/api/workspace/tree", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		if ws == "" {
			ws = a.Workspace()
		}
		writeJSON(w, runtime.ListTree(ws, 4000))
	})
	mux.HandleFunc("/api/skills", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		if name := strings.TrimSpace(r.URL.Query().Get("name")); name != "" {
			sk := a.GetSkill(ws, name)
			if sk == nil {
				http.Error(w, "unknown skill", 404)
				return
			}
			writeJSON(w, sk)
			return
		}
		writeJSON(w, a.ListSkills(ws))
	})
	mux.HandleFunc("/api/skills/market", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				Slug string `json:"slug"`
				Op   string `json:"op"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Op == "uninstall" {
				if err := a.UninstallMarketSkill(body.Slug); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				writeJSON(w, map[string]any{"ok": true})
				return
			}
			out, err := a.InstallMarketSkill(body.Slug)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, out)
			return
		}
		c, err := a.SkillMarket(r.URL.Query().Get("refresh") == "1", r.URL.Query().Get("hub"), r.URL.Query().Get("q"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, c)
	})
	mux.HandleFunc("/api/models/catalog", func(w http.ResponseWriter, r *http.Request) {
		restRPC(a, w, r, "models.catalog", map[string]any{"refresh": r.URL.Query().Get("refresh") == "1"})
	})
	mux.HandleFunc("/api/packs", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		if r.Method == http.MethodPost {
			var body struct {
				ID     string `json:"id"`
				Op     string `json:"op"`
				Path   string `json:"path"`
				Scope  string `json:"scope"`
				Enable *bool  `json:"enabled"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch strings.ToLower(strings.TrimSpace(body.Op)) {
			case "uninstall":
				if err := a.UninstallPack(body.ID); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				writeJSON(w, map[string]any{"ok": true})
			case "enable":
				on := true
				if body.Enable != nil {
					on = *body.Enable
				}
				if err := a.EnablePack(body.ID, body.Scope, on); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				writeJSON(w, map[string]any{"ok": true})
			case "update":
				m, err := a.UpdatePack(body.ID)
				if err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				writeJSON(w, m)
			default:
				m, err := a.InstallPack(body.ID, body.Path)
				if err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				writeJSON(w, m)
			}
			return
		}
		writeJSON(w, a.ListPacks(ws))
	})
	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		var err error
		switch body.Kind {
		case "editor":
			err = a.OpenInEditor(body.Path)
		case "terminal":
			err = a.OpenWorkspaceTerminal(body.Path)
		case "url":
			err = a.OpenURL(body.Path)
		case "reveal":
			err = a.RevealPath(body.Path)
		default:
			err = a.OpenPath(body.Path)
		}
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/about", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.Health())
	})
	mux.HandleFunc("/api/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				Events []diaglog.FrontendEvent `json:"events"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if a.Log != nil {
				_ = a.Log.AppendFrontend(body.Events)
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		writeJSON(w, a.Logs(80))
	})
	mux.HandleFunc("/api/journal", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.JournalTail(80))
	})
	mux.HandleFunc("/api/logs/export", func(w http.ResponseWriter, r *http.Request) {
		path, err := a.ExportDiagnostics("")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"path": path})
	})
	mux.HandleFunc("/api/logs/diagnose", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Session string `json:"session"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		note, err := a.DiagnoseSession(body.Session, 80)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"text": note})
	})
	mux.HandleFunc("/api/doctor", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.Doctor())
	})
	mux.HandleFunc("/api/key/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.VaultStatus())
	})
	mux.HandleFunc("/api/harness", func(w http.ResponseWriter, r *http.Request) {
		st, err := a.HarnessState()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, st)
	})
	mux.HandleFunc("/api/harness/lineage", func(w http.ResponseWriter, r *http.Request) {
		lin, err := a.HarnessLineage()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, lin)
	})
	mux.HandleFunc("/api/harness/reveal", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hash string `json:"hash"`
		}
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		} else {
			body.Hash = r.URL.Query().Get("hash")
		}
		if err := a.RevealHarness(body.Hash); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/harness/checkout", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hash string `json:"hash"`
			L3   bool   `json:"l3"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := a.CheckoutOpts(body.Hash, app.CheckoutOpts{ConfirmL3: body.L3}); err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"active": a.ActiveHash()})
	})
	mux.HandleFunc("/api/harness/rollback", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Rollback(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"active": a.ActiveHash()})
	})
	mux.HandleFunc("/api/harness/diff", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		d, err := a.DiffDetail(q.Get("a"), q.Get("b"))
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, d)
	})
	mux.HandleFunc("/api/playbook", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				ID      string `json:"id"`
				Helpful bool   `json:"helpful"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			pb, err := a.RatePlaybook(body.ID, body.Helpful)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, pb)
			return
		}
		pb, err := a.Playbook()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, pb)
	})
	mux.HandleFunc("/api/workspace/diff", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		d, err := a.WorkspaceDiff(ws)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"diff": d})
	})
	mux.HandleFunc("/api/workspace/hunks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				Workspace string   `json:"workspace"`
				IDs       []string `json:"ids"`
				Snapshot  string   `json:"snapshot"`
				Reverse   bool     `json:"reverse"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			var err error
			if body.Reverse {
				err = a.ReverseWorkspaceHunks(body.Workspace, body.IDs, body.Snapshot)
			} else {
				err = a.ApplyWorkspaceHunks(body.Workspace, body.IDs)
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		ws := r.URL.Query().Get("workspace")
		h, err := a.WorkspaceHunks(ws)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, h)
	})
	mux.HandleFunc("/api/workspace/page", func(w http.ResponseWriter, r *http.Request) {
		u, err := a.PreviewPageURL(r.URL.Query().Get("workspace"), r.URL.Query().Get("path"))
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"url": u})
	})
	mux.HandleFunc("/api/workspace/file", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		path := r.URL.Query().Get("path")
		prev, err := a.PreviewWorkspaceFile(ws, path)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, prev)
	})
	mux.HandleFunc("POST /api/workspace/present", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Workspace string   `json:"workspace"`
			Paths     []string `json:"paths"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"paths": a.PresentFiles(body.Workspace, body.Paths)})
	})
	mux.HandleFunc("/api/workspace/blob", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		path := r.URL.Query().Get("path")
		blob, err := a.ReadWorkspaceBlob(ws, path)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, blob)
	})
	mux.HandleFunc("/api/eval/safety", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalTimeout)
		defer cancel()
		rep, err := a.RunEvalOpts(ctx, nil, true)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Snapshot string `json:"snapshot"`
		}
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalTimeout)
		defer cancel()
		var (
			rep any
			err error
		)
		if strings.TrimSpace(body.Snapshot) != "" {
			rep, err = a.RunEvalAt(ctx, nil, body.Snapshot)
		} else {
			rep, err = a.RunEval(ctx, nil)
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/best", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			N      int      `json:"n"`
			Models []string `json:"models"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalSuiteTimeout)
		defer cancel()
		if len(body.Models) > 0 {
			rep, err := a.BestOfModels(ctx, body.Models, nil)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			writeJSON(w, rep)
			return
		}
		rep, err := a.BestOfN(ctx, body.N, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/tb", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalTimeout)
		defer cancel()
		rep, err := a.RunEvalTB(ctx, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/sealed", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalSuiteTimeout)
		defer cancel()
		rep, err := a.RunEvalSealed(ctx, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/transfer", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalSuiteTimeout)
		defer cancel()
		rep, err := a.RunEvalTransfer(ctx, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/index", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalSuiteTimeout)
		defer cancel()
		rep, err := a.RunEvalIndex(ctx, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/behavior", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalTimeout)
		defer cancel()
		rep, err := a.RunEvalBehavior(ctx, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/eval/last", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.LastEval())
	})
	mux.HandleFunc("/api/evolve/last", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.LastEvolve())
	})
	mux.HandleFunc("/api/eval/baselines", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			N      int     `json:"n"`
			Sealed bool    `json:"sealed"`
			MaxUSD float64 `json:"max_usd"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		ctx, cancel := context.WithTimeout(r.Context(), app.EvalSuiteTimeout)
		defer cancel()
		rep, err := a.SearchBaselines(ctx, nil, body.N, app.EvolveRun{Sealed: body.Sealed, MaxUSD: body.MaxUSD, Baselines: body.N})
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("/api/evolve", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			K         int     `json:"k"`
			Rounds    int     `json:"rounds"`
			Promote   bool    `json:"promote"`
			Sealed    bool    `json:"sealed"`
			Behavior  bool    `json:"behavior"`
			Index     bool    `json:"index"`
			Baselines int     `json:"baselines"`
			MaxUSD    float64 `json:"max_usd"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), app.EvolveTimeout(body.Rounds))
		defer cancel()
		res, err := a.EvolveWith(ctx, nil, nil, app.EvolveRun{
			K: body.K, Rounds: body.Rounds, PromoteActive: body.Promote, Sealed: body.Sealed,
			Behavior: body.Behavior, IndexTransfer: body.Index, Baselines: body.Baselines, MaxUSD: body.MaxUSD,
		})
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("/api/archive", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.ArchiveList())
	})
	mux.HandleFunc("/api/plugins", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.PluginList())
	})
	mux.HandleFunc("/api/update/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.UpdateStatus())
	})
	mux.HandleFunc("/api/update", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				Exe string `json:"exe"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			out, err := applyUpdateResult(a.ApplyStagedUpdate(body.Exe))
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, out)
			return
		}
		writeJSON(w, a.CheckUpdate())
	})
	mux.HandleFunc("/api/key", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var body struct {
			Value string `json:"value"`
		}
		_ = json.Unmarshal(b, &body)
		a.SetDefaultKey(body.Value)
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/skins", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			id := strings.TrimSpace(r.URL.Query().Get("id"))
			if id != "" && r.URL.Query().Get("resolve") != "" {
				restRPC(a, w, r, "skins.resolve", map[string]any{"id": id, "mode": r.URL.Query().Get("mode")})
				return
			}
			if id != "" {
				restRPC(a, w, r, "skins.get", map[string]any{"id": id})
				return
			}
			restRPC(a, w, r, "skins.list", nil)
		case http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(b, &body)
			op, _ := body["op"].(string)
			switch strings.TrimSpace(op) {
			case "import", "":
				if _, has := body["dark"]; has && op != "import" {
					restRPC(a, w, r, "skins.save", body)
					return
				}
				if op == "" && body["id"] != nil && body["mode"] != nil {
					restRPC(a, w, r, "skins.resolve", body)
					return
				}
				restRPC(a, w, r, "skins.import", body)
			case "save":
				restRPC(a, w, r, "skins.save", body)
			case "activate":
				restRPC(a, w, r, "skins.activate", body)
			case "delete":
				restRPC(a, w, r, "skins.delete", body)
			case "export":
				restRPC(a, w, r, "skins.export", body)
			case "resolve":
				restRPC(a, w, r, "skins.resolve", body)
			case "get":
				restRPC(a, w, r, "skins.get", body)
			default:
				http.Error(w, "unknown op", 400)
			}
		default:
			http.Error(w, "method", http.StatusMethodNotAllowed)
		}
	})
	if a != nil && a.Skins != nil {
		mux.Handle(skin.AssetPrefix, skin.Handler(a.Skins))
	}
	if static != nil {
		if a != nil && a.Video != nil {
			if dir := a.Video.CharacterCastDir(); dir != "" {
				static = video.CharacterCastMiddleware(dir, static)
			}
		}
		if a != nil && a.Home != nil {
			static = idol.StandMiddleware(filepath.Join(a.Home.Idols(), "stands"), static)
		}
		mux.Handle("/", static)
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("yoyo api\n"))
		})
	}
	return mux
}

// serveSSE 把 Hub 里该会话的事件写成 SSE。响应头是 text/event-stream，不缓存。订阅在函数返回时取消。上下文结束或通道关闭则停下。不支持 Flusher 时返回 500。
// w 断言成 http.Flusher，失败时写 500。成功则设置 text/event-stream、no-cache、keep-alive，并把事件交给 writeSSENotice。
// sessionID 传给 Hub.Subscribe。
func serveSSE(w http.ResponseWriter, r *http.Request, a *app.App, sessionID string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "sse unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch, unsub := a.Hub.Subscribe(sessionID)
	defer unsub()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			writeSSENotice(w, ev)
			flusher.Flush()
		}
	}
}

// writeSSENotice 把 trace.Event 经 app.NoticeOf 编成 JSON，写成一行 data: 事件。
// ev 传给 app.NoticeOf，结果编成 JSON 后写成 data 行。
func writeSSENotice(w http.ResponseWriter, ev trace.Event) {
	b, _ := json.Marshal(app.NoticeOf(ev))
	fmt.Fprintf(w, "data: %s\n\n", b)
}

// writeJSON 把 v 编码成 JSON，Content-Type 为 application/json。编码错误被忽略。
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// writeJSONStatus 先写 status，再把 v 编码成 JSON。
func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeAppErr 遇到 L3 错误时写 403，正文带 l3、surfaces、from、to。遇到 runtime.ErrBudget 时写 429，正文带 budget、used、cap。其余错误写 500 和错误文本。
// err 先交给 app.AsL3，是则写 403。再按 runtime.ErrBudget 判断，是则写 429。都不是则用 err.Error 写 500。
func writeAppErr(w http.ResponseWriter, err error) {
	if e, ok := app.AsL3(err); ok {
		writeJSONStatus(w, 403, map[string]any{"error": e.Error(), "l3": true, "surfaces": e.Surfaces, "from": e.From, "to": e.To})
		return
	}
	var b runtime.ErrBudget
	if errors.As(err, &b) {
		writeJSONStatus(w, 429, map[string]any{"error": b.Error(), "budget": true, "used": b.Used, "cap": b.Cap})
		return
	}
	http.Error(w, err.Error(), 500)
}

// restRPC 把 params 编成 JSON，用 ID 为 1 的 RPCRequest 调用 Dispatch。错误码 403 和 429 原样作为 HTTP 状态，其余错误是 500。成功时写出 Result。
// w 在参数编码失败时写 400，Dispatch 返回错误时写错误文本，成功时把 Result 交给 writeJSON。
// method 写入 RPCRequest 的 Method 后传给 Dispatch。
func restRPC(a *app.App, w http.ResponseWriter, r *http.Request, method string, params any) {
	raw := []byte("{}")
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		raw = b
	}
	res := Dispatch(r.Context(), a, RPCRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: raw})
	if res.Error != nil {
		code := 500
		if res.Error.Code == 403 {
			code = 403
		}
		if res.Error.Code == 429 {
			code = 429
		}
		http.Error(w, res.Error.Message, code)
		return
	}
	writeJSON(w, res.Result)
}
