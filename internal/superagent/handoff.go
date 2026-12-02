// handoff.go 管任务组成员之间的直接交接（direct）：成员用 orchestrator_handoff 把工作交给同组的另一个成员，不经路由。
// 拥有交接的校验、两道护栏（同一对成员来回的次数、整组一天的总数）、交接记录、越限时升级给人，
// 以及 orchestrator_handoff 工具和写进工人说明的那一段。
// 不拥有任务组的建立和放行（group.go），也不拥有改派（actions.go 的 Reassign 是路由或人换工人，这里是成员把工作交给成员）。

package superagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

// 交接的护栏。固定值，只是兜底：防止成员把活传来传去没有尽头，不是调参的旋钮。
const (
	// HandoffRoundLimit 是同一对成员连续来回最多交接几次。
	HandoffRoundLimit = 3
	// HandoffDailyLimit 是整个任务组 24 小时内成员之间最多交接几次。
	HandoffDailyLimit = 20
	// handoffKeep 是任务组最多留几条交接记录，旧的丢掉。
	handoffKeep = 100
	// handoffNoteMax 是一条交接说明最多几个字。
	handoffNoteMax = 4000
	// handoffRecordNote 是记录里留的说明最多几个字。
	handoffRecordNote = 300
)

// 交接记录的种类。member 是一次成功的交接；escalated 是被护栏拦下、升级给人的那次，它也会打断来回的计数。
const (
	HandoffMember    = "member"
	HandoffEscalated = "escalated"
)

// 被护栏拦下的原因，同时是 Handoff 返回的错误短码。
const (
	HandoffRoundLimited = "roundLimit"
	HandoffDailyLimited = "dailyLimit"
)

// Handoff 是任务组里的一条交接记录。From 和 To 是工单编号，Reason 只在 escalated 时写拦下的原因。
type Handoff struct {
	From   string
	To     string
	Kind   string
	Reason string `json:"Reason,omitempty"`
	Note   string `json:"Note,omitempty"`
	Seq    int
	At     time.Time
}

// DirectMember 在 ticketID 是还开着的 direct 任务组的成员时为真。
func (e *Engine) DirectMember(ticketID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.tickets[ticketID]
	if t == nil || t.Group == "" {
		return false
	}
	g := e.groups[t.Group]
	return g != nil && g.Direct && g.Ended == nil
}

// Handoff 让 from 把工作直接交给同组的 to：note 连同交出方的目录送到 to 那里。to 已经做完时重新打开它。
// 错误短码：empty_note、unknownTicket、selfHandoff、ticketEnded、notDirect、groupEnded、notMember、targetHeld、targetEnded、
// paused、mandate；越过护栏时返回 roundLimit 或 dailyLimit，同时把 from 记成等人处理，路由会被叫醒。
// 和上一条一模一样的交接当作重试，不再记一次。names 把 agent 编号换成写进说明的名字。
func (e *Engine) Handoff(from, to, note string, names map[string]string) error {
	note = clipRunes(strings.TrimSpace(note), handoffNoteMax)
	if note == "" {
		return errCode("empty_note")
	}
	e.mu.Lock()
	text, launch, err := e.handoff(from, to, note, names)
	e.mu.Unlock()
	if err != nil || text == "" {
		return err
	}
	switch {
	case launch && e.OnLaunch != nil:
		e.OnLaunch(to)
	case !launch && e.OnInput != nil:
		e.OnInput(to, text)
	}
	return nil
}

// handoff 是 Handoff 在锁内的部分。返回要送给 to 的正文和 to 是否要重新启动。重复的交接返回空正文。
func (e *Engine) handoff(fromID, toID, note string, names map[string]string) (string, bool, error) {
	from, to := e.tickets[fromID], e.tickets[toID]
	switch {
	case from == nil || to == nil:
		return "", false, errCode("unknownTicket")
	case fromID == toID:
		return "", false, errCode("selfHandoff")
	case from.Ended != nil:
		return "", false, errCode("ticketEnded")
	}
	g := e.groups[from.Group]
	switch {
	case g == nil || !g.Direct:
		return "", false, errCode("notDirect")
	case g.Ended != nil:
		return "", false, errCode("groupEnded")
	case to.Group != g.ID:
		return "", false, errCode("notMember")
	case to.Held != "":
		return "", false, errCode("targetHeld")
	case to.Ended != nil && !completedEnd(to.Ended):
		// 人停下的、没做成的、放下的成员不被别的成员悄悄拉起来，要不要重来由人或路由定。
		return "", false, errCode("targetEnded")
	}
	short := clipRunes(note, handoffRecordNote)
	if n := len(g.Handoffs); n > 0 {
		last := g.Handoffs[n-1]
		if last.Kind == HandoffMember && last.From == fromID && last.To == toID && last.Note == short {
			return "", false, nil
		}
	}
	now := e.now()
	// 被拦下之后，人回复了交出方，来回就从头数；人没回复之前，重试仍然是被拦下的那一次。
	if n := len(g.Handoffs); n > 0 && g.Handoffs[n-1].Kind == HandoffEscalated && humanAfter(from, g.Handoffs[n-1].Seq) {
		g.Handoffs = append(g.Handoffs, Handoff{From: fromID, To: toID, Kind: HandoffReset, Seq: e.seq, At: now})
	}
	if reason := handoffGuard(g.Handoffs, fromID, toID, now); reason != "" {
		e.escalateLocked(g, from, toID, reason, now, names)
		return "", false, errCode(reason)
	}
	launch := false
	if to.Ended != nil {
		if e.policy.Paused {
			return "", false, errCode("paused")
		}
		if !e.resume(to) {
			return "", false, errCode("mandate")
		}
		launch = true
	}
	text := handoffText(fromID, from, note, names)
	e.addNote(to, text, false)
	e.seq++
	g.Handoffs = append(g.Handoffs, Handoff{From: fromID, To: toID, Kind: HandoffMember, Note: short, Seq: e.seq, At: now})
	trimHandoffs(g)
	return text, launch, nil
}

// handoffGuard 看 from 交给 to 会不会越过护栏。返回拦下的原因，没越过时为空串。
func handoffGuard(history []Handoff, from, to string, now time.Time) string {
	if handoffRound(history, from, to) > HandoffRoundLimit {
		return HandoffRoundLimited
	}
	cutoff := now.Add(-24 * time.Hour)
	n := 0
	for _, h := range history {
		if h.Kind == HandoffMember && h.At.After(cutoff) {
			n++
		}
	}
	if n >= HandoffDailyLimit {
		return HandoffDailyLimited
	}
	return ""
}

// handoffRound 是 from 交给 to 这一次算第几次来回：记录末尾连续落在这一对成员之间的交接数加一。
// 别的成员插进来、或者人回复之后（HandoffReset），来回就从头数。被护栏拦下的记录不打断计数：
// 人没回复之前，换个说法重试仍然是同一轮来回，不能靠重试绕过上限。
func handoffRound(history []Handoff, from, to string) int {
	round := 1
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		if h.Kind == HandoffEscalated {
			continue
		}
		if h.Kind != HandoffMember || !samePair(h, from, to) {
			break
		}
		round++
	}
	return round
}

// HandoffReset 是人回复了被拦下的交出方之后写的一条记录，来回的计数从它之后重新开始。
const HandoffReset = "reset"

// humanAfter 在 t 收到过序号大于 seq 的人写的输入时为真。
func humanAfter(t *Ticket, seq int) bool {
	for _, in := range t.Inputs {
		if in.Human && in.Seq > seq {
			return true
		}
	}
	return false
}

// samePair 在 h 发生在 a 和 b 之间（不论方向）时为真。
func samePair(h Handoff, a, b string) bool {
	return (h.From == a && h.To == b) || (h.From == b && h.To == a)
}

// escalateLocked 记下一次被拦下的交接，并把 from 记成等人处理：状态变成 blocked 带问题，任务组随之要人处理，路由被叫醒。
// 调用时要已持有锁。
func (e *Engine) escalateLocked(g *Group, from *Ticket, toID, reason string, now time.Time, names map[string]string) {
	e.seq++
	g.Handoffs = append(g.Handoffs, Handoff{From: from.ID, To: toID, Kind: HandoffEscalated, Reason: reason, Seq: e.seq, At: now})
	trimHandoffs(g)
	why := fmt.Sprintf("这个任务组 24 小时内成员之间已经交接了 %d 次", HandoffDailyLimit)
	if reason == HandoffRoundLimited {
		why = fmt.Sprintf("%s 和 %s 之间来回交接已经 %d 次", from.ID, toID, HandoffRoundLimit)
	}
	summary := memberLabel(from.ID, from, names) + " 想交接给 " + toID + "，被拦下：" + why
	_ = e.reportLocked(from, Report{State: "blocked", Summary: clipRunes(summary, 300), Question: why + "，先停下。要继续就告诉我谁来收尾，或者换个做法。"})
}

// trimHandoffs 只留最近 handoffKeep 条记录。
func trimHandoffs(g *Group) {
	if n := len(g.Handoffs); n > handoffKeep {
		g.Handoffs = append([]Handoff(nil), g.Handoffs[n-handoffKeep:]...)
	}
}

// handoffText 是交给接手方的那条输入：谁交的、交了什么、它的目录（只读）。
func handoffText(fromID string, from *Ticket, note string, names map[string]string) string {
	var b strings.Builder
	b.WriteString("同组 " + memberLabel(fromID, from, names) + " 把工作交给你：\n")
	b.WriteString(note)
	if dir := strings.TrimSpace(from.Directory); dir != "" {
		b.WriteString("\n它的目录 " + dir + "，只读，不要改。要共用的产出以任务组共享目录里的 NOTES.md 为准。")
	}
	b.WriteString("\n做完用 orchestrator_report 报告。")
	return b.String()
}

// handoffReadsLocked 在 reads 后面补上把工作交给 t 的成员的目录，只读。调用时要已持有锁。
func (e *Engine) handoffReadsLocked(t *Ticket, reads []string) []string {
	g := e.groups[t.Group]
	if g == nil || !g.Direct {
		return reads
	}
	for _, h := range g.Handoffs {
		if h.Kind != HandoffMember || h.To != t.ID {
			continue
		}
		from := e.tickets[h.From]
		if from == nil {
			continue
		}
		if dir := strings.TrimSpace(from.Directory); dir != "" && !contains(reads, dir) {
			reads = append(reads, dir)
		}
	}
	return reads
}

// withHandoff 在 ticketID 属于 direct 任务组时给工具表加上 orchestrator_handoff，否则原样返回。
func (e *Executor) withHandoff(ticketID string, tools []agentloop.Tool) []agentloop.Tool {
	if e == nil || e.Engine == nil || !e.Engine.DirectMember(ticketID) {
		return tools
	}
	return append(tools, e.handoffTool(ticketID))
}

// handoffTool 是 direct 任务组成员用的 orchestrator_handoff。
func (e *Executor) handoffTool(ticketID string) agentloop.Tool {
	return agentloop.Tool{
		Name:        "orchestrator_handoff",
		Description: "把一部分工作直接交给同任务组的另一个成员，不经过路由。to 是同组工单编号，note 写交付物放在哪、对方要做什么、你已经确认了什么。交出去之后你这一份做完就报 ready，不要等对方。同一对成员来回交接和整组一天的交接都有上限，超过会停下来问人。",
		Mode:        func(agentloop.ToolCall) string { return agentloop.ModeExclusive },
		Run: func(_ context.Context, call agentloop.ToolCall) (agentloop.Result, error) {
			var body struct {
				To   string `json:"to"`
				Note string `json:"note"`
			}
			if err := json.Unmarshal([]byte(call.Arguments), &body); err != nil {
				return agentloop.Result{Text: err.Error(), IsError: true}, nil
			}
			to := strings.TrimSpace(body.To)
			err := e.Engine.Handoff(ticketID, to, body.Note, e.handoffNames(ticketID, to))
			if err == nil {
				return agentloop.Result{Text: "handed off " + to + "。你这一份做完了就报 ready，没做完就接着做，不要等对方。"}, nil
			}
			code := err.Error()
			if code == HandoffRoundLimited || code == HandoffDailyLimited {
				e.reportEscalation(ticketID)
				return agentloop.Result{Text: handoffErrorText(code, to), IsError: true, Concludes: true}, nil
			}
			return agentloop.Result{Text: handoffErrorText(code, to), IsError: true}, nil
		},
	}
}

// handoffNames 把这些工单的 agent 换成给人看的名字。
func (e *Executor) handoffNames(ids ...string) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		if t, ok := e.Engine.Ticket(id); ok {
			key := agentKey(t.Agent)
			out[key] = e.agentName(key)
		}
	}
	return out
}

// reportEscalation 把刚被拦下的交接写回主会话：引擎已经把 ticketID 记成等人处理，这里只负责让人看到。
func (e *Executor) reportEscalation(ticketID string) {
	if e.OnReport == nil {
		return
	}
	t, ok := e.Engine.Ticket(ticketID)
	if !ok {
		return
	}
	if rep, ok := lastReport(&t); ok && terminalReport(rep.State, rep.Question) {
		e.OnReport(ticketID, rep.State, rep.Summary, rep.Question)
	}
}

// handoffErrorText 把交接的错误短码换成工人能照着改的说明。
func handoffErrorText(code, to string) string {
	switch code {
	case "empty_note":
		return "note 不能空：写交付物放在哪、对方要做什么。"
	case "unknownTicket":
		return "没有工单 " + to + "。to 要填同组成员的工单编号。"
	case "selfHandoff":
		return "不能交给自己。"
	case "notDirect":
		return "这个任务组不允许成员之间直接交接。做完用 orchestrator_report 报告，由路由安排下一步。"
	case "groupEnded":
		return "任务组已经结束了，不要再交接。"
	case "notMember":
		return to + " 不在你的任务组里。只能交给同组成员。"
	case "targetHeld":
		return to + " 还在等前置任务，现在交不过去。把要交的东西写进共享目录的 NOTES.md，它开工时会读。"
	case "targetEnded":
		return to + " 已经被停下或没做成，不能直接交给它。用 orchestrator_report 报 blocked 说明情况，由人决定。"
	case "paused":
		return "工作站暂停中，做完的成员不会被重新叫起来。把要交的东西写进 NOTES.md，用 orchestrator_report 报告。"
	case "mandate":
		return to + " 的授权已经失效，不能再叫起来。用 orchestrator_report 报告，由人决定。"
	case HandoffRoundLimited:
		return "你和 " + to + " 来回交接的次数到上限了，已经停下来问人。不要再交接，也不要换个说法绕过去；等人回复。"
	case HandoffDailyLimited:
		return "这个任务组今天成员之间的交接次数到上限了，已经停下来问人。不要再交接；等人回复。"
	}
	return code
}

// writeHandoffGuide 在 ticketID 属于 direct 任务组时，往工人说明里写怎么交接、能交给谁、有哪些规矩。否则什么都不写。
func writeHandoffGuide(b *strings.Builder, e *Executor, ticketID string) {
	if e == nil || e.Engine == nil {
		return
	}
	t, ok := e.Engine.Ticket(ticketID)
	if !ok || t.Group == "" {
		return
	}
	g, ok := e.Engine.Group(t.Group)
	if !ok || !g.Direct || g.Ended != nil {
		return
	}
	var others []string
	for _, id := range g.Tickets {
		if id == ticketID {
			continue
		}
		if m, ok := e.Engine.Ticket(id); ok {
			names := map[string]string{agentKey(m.Agent): e.agentName(m.Agent)}
			others = append(others, "- "+memberLabel(id, &m, names))
		}
	}
	fmt.Fprintf(b, "这个任务组允许成员之间直接交接。你这一份里有一段要别的成员接着做（接口给前端、改动给测试）时，用 orchestrator_handoff：to 填同组工单编号，note 写交付物放在哪、对方要做什么、你已经确认了什么，不用回到路由。可以交给：\n%s\n", strings.Join(others, "\n"))
	fmt.Fprintf(b, "规矩：只能交给同组成员；交出去之后你这一份做完就报 ready，不要等对方，也不要改对方的目录；对方还在等前置任务时交不出去，把东西写进共享目录的 NOTES.md；同一对成员来回交接最多 %d 次，整组 24 小时最多 %d 次，超过会停下来问人，不要换个说法绕过去。\n", HandoffRoundLimit, HandoffDailyLimit)
}
