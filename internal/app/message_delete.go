// 本文件拥有从会话里手动删掉一条消息，以及随它一起要收拾的关联数据。
// 拥有：定位要删的行、整文件原子重写、压缩检查点里的尾部、资讯账本、IM 短编号、实时序号环。
// 不拥有：轨迹文件怎么重写（trace.Rewrite）、界面上的删除入口（前端）。
//
// 能删的只有用户消息和助手正文（含主会话里的简报、开口短讯）。工具调用和结果成对出现，单删一半会让回放出错，不开放。
// 删一条用户消息会把它那一整个回合一起删：回合里的回复、推理、工具往返都是为这句话产生的，留着只剩没头的回答。
// 简报档案（briefs/）、开口记录和记忆库不动：删掉简报不能让同一档简报被重新写回，删掉消息也不该悄悄改掉人没点过的记忆。

package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/reach"
	"github.com/Shenchangxin/yoyo/internal/runtime"
	"github.com/Shenchangxin/yoyo/internal/trace"
)

// MessageDeleteResult 是一次删除做了什么。界面用它写一句回执，不是为了让人再确认一遍。
// Removed 是删掉的事件数；IDs 是删掉的消息编号。
// CheckpointTails 是从压缩检查点的尾部里清掉的用户消息条数。
// SummaryMayRetain 为真表示这条消息早于某个压缩检查点：检查点的摘要是模型写的，可能仍带着它说过的意思，没法逐字抹掉。
// BriefKept 为真表示这是一封简报：档案留着，今天栏里还能看到，也不会被重新写回。
type MessageDeleteResult struct {
	Removed          int      `json:"removed"`
	IDs              []string `json:"ids,omitempty"`
	CheckpointTails  int      `json:"checkpointTails,omitempty"`
	SummaryMayRetain bool     `json:"summaryMayRetain,omitempty"`
	BriefKept        bool     `json:"briefKept,omitempty"`
}

func delStr(p map[string]any, key string) string {
	s, _ := p[key].(string)
	return strings.TrimSpace(s)
}

// DeleteMessage 删掉 sessionID 里载荷编号为 id 的那条用户消息或助手正文。
// 会话正在跑时拒绝：回合写文件的同时重写它，会丢掉刚追加的行。找不到、或不是能删的类型时返回错误，什么都不改。
func (a *App) DeleteMessage(sessionID, id string) (MessageDeleteResult, error) {
	var res MessageDeleteResult
	sessionID, id = strings.TrimSpace(sessionID), strings.TrimSpace(id)
	if a == nil || a.Traces == nil || a.Home == nil {
		return res, fmt.Errorf("trace store unavailable")
	}
	if sessionID == "" || id == "" {
		return res, fmt.Errorf("session and message id required")
	}
	if a.Running(sessionID) {
		return res, fmt.Errorf("session is running; stop it before deleting messages")
	}
	evs, err := a.Traces.Read(sessionID)
	if err != nil {
		return res, err
	}
	var target *trace.Event
	for i := range evs {
		if (evs[i].Type == trace.TypeUser || evs[i].Type == trace.TypeAssistant) && delStr(evs[i].Payload, "id") == id {
			target = &evs[i]
			break
		}
	}
	if target == nil {
		return res, fmt.Errorf("message not found or not deletable")
	}
	turn := ""
	userText := ""
	if target.Type == trace.TypeUser {
		turn = strings.TrimSpace(target.TurnID)
		userText = runtime.NormalizeUserText(delStr(target.Payload, "text"))
	}
	doomed := func(ev trace.Event) bool {
		if ev.Type == trace.TypeCompact {
			return false
		}
		if ev.Type == target.Type && delStr(ev.Payload, "id") == id {
			return true
		}
		return turn != "" && strings.TrimSpace(ev.TurnID) == turn
	}

	var notes []trace.Event
	var tailIDs []string
	cleaned := 0
	summaryMay := false
	dropped, _, err := a.Traces.Rewrite(sessionID, func(ev trace.Event) (trace.Event, trace.Edit) {
		switch {
		case doomed(ev):
			notes = append(notes, ev)
			return ev, trace.Drop
		case ev.Type == trace.TypeCompact && delStr(ev.Payload, "kind") == "checkpoint":
			// 检查点在被删的那一行之后，才可能带着它：之前的检查点早于这句话，不会提到它。
			if len(notes) == 0 {
				return ev, trace.Keep
			}
			summaryMay = true
			if userText == "" {
				return ev, trace.Keep
			}
			n := 0
			if rows, ok := ev.Payload["tail"].([]any); ok {
				kept, removed := dropUserRows(rows, userText)
				if removed > 0 {
					ev.Payload["tail"] = kept
					n += removed
				}
			}
			if tid := delStr(ev.Payload, "tail_id"); tid != "" {
				tailIDs = append(tailIDs, tid)
			}
			if n > 0 {
				cleaned += n
				return ev, trace.Modify
			}
		}
		return ev, trace.Keep
	})
	if err != nil {
		return res, err
	}
	res.Removed = dropped
	res.SummaryMayRetain = summaryMay
	res.CheckpointTails = cleaned

	// 检查点的完整尾部放在 spill 里，事件里只留精简版。两份都要清，否则回放时会从 spill 里读回这句话。
	if len(tailIDs) > 0 && userText != "" {
		meta, _ := a.GetSession(sessionID)
		if spill := runtime.BindSpill(a.Home.Root, meta.Workspace, sessionID); spill != nil {
			for _, tid := range tailIDs {
				res.CheckpointTails += cleanSpillTail(spill, tid, userText)
			}
		}
	}

	ids := map[string]bool{}
	for _, ev := range notes {
		if eid := delStr(ev.Payload, "id"); eid != "" {
			ids[eid] = true
			res.IDs = append(res.IDs, eid)
		}
		switch delStr(ev.Payload, "kind") {
		case "brief":
			res.BriefKept = true
		case "speak":
			slot := delStr(ev.Payload, "slot")
			if delStr(ev.Payload, "class") == "reach" && slot != "" {
				// 资讯便条：账本里标成已处理，反馈不再绑到它，链接也不会被重新推送。
				a.updateReachLog(func(l *reach.Log) { l.Retire(slot) })
			}
			if slot != "" {
				a.imForgetTarget(slot)
			}
		}
	}
	if a.Hub != nil {
		a.Hub.Forget(sessionID, func(ev trace.Event) bool {
			if ev.Type == trace.TypeCompact {
				return false
			}
			if ids[delStr(ev.Payload, "id")] && delStr(ev.Payload, "id") != "" {
				return true
			}
			return turn != "" && strings.TrimSpace(ev.TurnID) == turn
		})
	}
	return res, nil
}

// dropUserRows 从检查点尾部的消息行里去掉内容等于 text 的用户消息。返回留下的行和去掉了几条。
func dropUserRows(rows []any, text string) ([]any, int) {
	out := make([]any, 0, len(rows))
	removed := 0
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row != nil && fmt.Sprint(row["role"]) == string(runtime.RoleUser) {
			if content, ok := row["content"].(string); ok && runtime.NormalizeUserText(content) == text {
				removed++
				continue
			}
		}
		out = append(out, raw)
	}
	return out, removed
}

// cleanSpillTail 把 spill 里 id 这份检查点尾部去掉内容等于 text 的用户消息，写回同一个 id。返回去掉了几条。读不出、不是消息数组、或没有要去掉的时什么都不写。
func cleanSpillTail(spill *runtime.Spill, id, text string) int {
	raw, err := spill.Get(id)
	if err != nil || raw == "" {
		return 0
	}
	var rows []any
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return 0
	}
	kept, removed := dropUserRows(rows, text)
	if removed == 0 {
		return 0
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return 0
	}
	spill.Put(id, string(b))
	return removed
}

// imForgetTarget 作废指向 target 这条短讯的 IM 短编号。人之后再回 /有用 编号，不会落到一条已经删掉的消息上。
func (a *App) imForgetTarget(target string) {
	a.imh.mu.Lock()
	defer a.imh.mu.Unlock()
	a.imCodesEdit(func() bool {
		changed := false
		for code, c := range a.imh.codes {
			if c.Kind == "speak" && c.Target == target {
				delete(a.imh.codes, code)
				changed = true
			}
		}
		return changed
	})
}
