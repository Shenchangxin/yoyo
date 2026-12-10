package app

import (
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/memory"
)

// recallBytes 是每句话附带的旧记忆的字节上限。
const recallBytes = 600

// memoryOn 在这条会话用得上记忆时为真：有记忆库，会话的身份没有关掉记忆。
func (a *App) memoryOn(sessionID string) bool {
	if a == nil || a.Memory == nil {
		return false
	}
	p := a.sessionProfile(sessionID)
	return p == nil || p.Memory
}

// memoryRecall 是这句话可能用得上、又不在常驻画像里的旧记忆：做过的事、项目和过去的安排，以及真正写进去的那几条。没有足够相关的就是空串。
// 它跟着这一句进对话，不进系统提示，所以不动前缀缓存。人点过「别再提」的不召回。
func memoryRecall(store *memory.Store, message string, now time.Time) (string, []memRef) {
	return memoryRecallFocused(store, message, "", "", now)
}

// memoryRecallFocused 的查询是这一句，加上当前工单目标和这一步还缺的槽。底下仍是词法召回，最多 3 条、600 字节。
func memoryRecallFocused(store *memory.Store, message, goal, missing string, now time.Time) (string, []memRef) {
	if store == nil || strings.TrimSpace(message) == "" {
		return "", nil
	}
	query := strings.TrimSpace(message)
	if g := strings.TrimSpace(goal); g != "" {
		query += "\n" + g
	}
	if m := strings.TrimSpace(missing); m != "" {
		query += "\n" + m
	}
	var b strings.Builder
	var used []memRef
	var ids []string
	for _, it := range store.Recall(query, 3) {
		line := "- " + recallLabel(it, now) + it.Text + " [" + it.ID + "]\n"
		if b.Len() > 0 && b.Len()+len(line) > recallBytes {
			break
		}
		b.WriteString(line)
		used = append(used, memRefOf(it))
		ids = append(ids, it.ID)
	}
	if b.Len() == 0 {
		return "", nil
	}
	// 召回带进去的记下「用到了」，留在前排（memory/backrow.go）。
	store.MarkUsed(ids)
	return "Earlier memory that may relate to this message (dates are when it was noted; check before relying on it):\n" + strings.TrimRight(b.String(), "\n"), used
}

// recallFocus 是还开着的工单标题，以及等人或卡住时缺的那一句。没有编排台时都是空的。
func (a *App) recallFocus() (string, string) {
	if a == nil || a.orch == nil {
		return "", ""
	}
	view := a.orch.View()
	goal, missing := "", ""
	for _, ticket := range view.Tickets {
		if ticket.Stage == "ended" {
			continue
		}
		if goal == "" {
			goal = strings.TrimSpace(ticket.Title)
		}
		if missing == "" && strings.TrimSpace(ticket.Attention) != "" && (ticket.Person || ticket.Action == "blocked" || ticket.Action == "waiting") {
			missing = strings.TrimSpace(ticket.Attention)
		}
	}
	return goal, missing
}

// recallLabel 是一条旧记忆前面的日子和来历。
func recallLabel(it memory.Item, now time.Time) string {
	day := memoryDay(it)
	switch {
	case memory.Expired(it, now):
		return day + " · past plan: "
	case it.Kind == memory.KindEpisodic && (it.Source == "worker" || strings.HasPrefix(it.ID, "task:")):
		return day + " · work done: "
	case it.Kind == memory.KindEpisodic:
		return day + " · earlier: "
	case it.Kind == memory.KindProject:
		return day + " · project: "
	default:
		return day + ": "
	}
}

// memoryDay 是这一条最近一次记下或改过的那一天。
func memoryDay(it memory.Item) string {
	return it.Touched().Local().Format("2006-01-02")
}
