// worker_log.go 把工人会话日志收成可落盘的 JSON，并在重启后续回工人。
// 不跑回合。回合由 Worker 负责：agentloop 代理或外部 agent 的归一化日志。

package superagent

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

type storedEvent struct {
	Type string          `json:"type"`
	Turn int             `json:"turn"`
	Step int             `json:"step"`
	Data json.RawMessage `json:"data,omitempty"`
}

// encodeLog 把事件收成 JSON，并返回其中最大的回合号。
func encodeLog(events []agentloop.Event) ([]byte, int) {
	turn := 0
	out := make([]storedEvent, 0, len(events))
	for _, ev := range events {
		if ev.Turn > turn {
			turn = ev.Turn
		}
		raw, err := json.Marshal(ev.Data)
		if err != nil || string(raw) == "null" {
			raw = nil
		}
		out = append(out, storedEvent{Type: ev.Type, Turn: ev.Turn, Step: ev.Step, Data: raw})
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, turn
	}
	return body, turn
}

// decodeLog 把 JSON 还原成事件。认不出的类型丢掉，避免重放时类型对不上。
func decodeLog(body []byte) ([]agentloop.Event, int) {
	if len(body) == 0 {
		return nil, 0
	}
	var stored []storedEvent
	if json.Unmarshal(body, &stored) != nil {
		return nil, 0
	}
	turn := 0
	var out []agentloop.Event
	for _, ev := range stored {
		if ev.Turn > turn {
			turn = ev.Turn
		}
		data, ok := decodeEventData(ev.Type, ev.Data)
		if !ok && len(ev.Data) > 0 {
			continue
		}
		out = append(out, agentloop.Event{Type: ev.Type, Turn: ev.Turn, Step: ev.Step, Data: data})
	}
	return out, turn
}

// decodeEventData 按类型还原载荷。ok 为假表示这个类型不重放。
func decodeEventData(typ string, raw json.RawMessage) (any, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	switch typ {
	case agentloop.EventUser:
		var msg agentloop.UserMessage
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventAssistant:
		var msg agentloop.Assistant
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventReasoning:
		var msg agentloop.Reasoning
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventToolResult:
		var msg agentloop.ToolResultEvent
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventSystem:
		var msg agentloop.SystemCommit
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventTurnEnd:
		var msg agentloop.TurnEnd
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventInbox:
		var msg agentloop.UserMessage
		if json.Unmarshal(raw, &msg) != nil {
			return nil, false
		}
		return msg, true
	case agentloop.EventTurnStart, agentloop.EventStepStart, agentloop.EventStepEnd:
		return nil, true
	default:
		return nil, false
	}
}

type reportArgs struct {
	State    string `json:"state"`
	Summary  string `json:"summary"`
	Question string `json:"question"`
}

// rejectedAsk 取出日志里最后一次被拒绝的「做完同时提问」。没有这种调用时 ok 为假。
func rejectedAsk(body []byte) (summary, question string, ok bool) {
	var stored []storedEvent
	if json.Unmarshal(body, &stored) != nil {
		return "", "", false
	}
	calls := map[string]reportArgs{}
	var last reportArgs
	found := false
	for _, ev := range stored {
		switch ev.Type {
		case agentloop.EventAssistant:
			var msg agentloop.Assistant
			if json.Unmarshal(ev.Data, &msg) != nil {
				continue
			}
			for _, call := range msg.ToolCalls {
				rememberReport(calls, call)
			}
		case agentloop.EventToolCall:
			var call agentloop.ToolCall
			if json.Unmarshal(ev.Data, &call) != nil {
				continue
			}
			rememberReport(calls, call)
		case agentloop.EventToolResult:
			var msg agentloop.ToolResultEvent
			if json.Unmarshal(ev.Data, &msg) != nil || msg.Name != "orchestrator_report" || msg.Text != "questionWithResult" {
				continue
			}
			args, known := calls[msg.ID]
			if !known {
				continue
			}
			last = args
			found = true
		}
	}
	if !found {
		return "", "", false
	}
	return strings.TrimSpace(last.Summary), strings.TrimSpace(last.Question), true
}

// rememberReport 记下一次带问题的 orchestrator_report。没有问题的调用不记。
func rememberReport(calls map[string]reportArgs, call agentloop.ToolCall) {
	if call.Name != "orchestrator_report" || call.ID == "" {
		return
	}
	var args reportArgs
	if json.Unmarshal([]byte(call.Arguments), &args) != nil || strings.TrimSpace(args.Question) == "" {
		return
	}
	calls[call.ID] = args
}

// askedQuestion 在 ticketID 已经记过 question 时为真。
func askedQuestion(e *Engine, ticketID, question string) bool {
	if e == nil {
		return false
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.tickets[ticketID]
	if t == nil {
		return false
	}
	for _, asg := range t.Assignments {
		for _, rep := range asg.Reports {
			if strings.TrimSpace(rep.Question) == question {
				return true
			}
		}
	}
	return false
}

// applyRejectedAsk 把日志里被拒绝的提问按 blocked 补进 ticketID，补上时返回这次的摘要和问题。
// 日志里没有被拒的提问、同一问题已经记过，或者 Report 失败时 ok 为假。
func applyRejectedAsk(e *Engine, ticketID string, body []byte) (summary, question string, ok bool) {
	summary, question, ok = rejectedAsk(body)
	if !ok || askedQuestion(e, ticketID, question) {
		return "", "", false
	}
	if e.Report(ticketID, Report{State: "blocked", Summary: summary, Question: question}) != nil {
		return "", "", false
	}
	return summary, question, true
}

// TranscriptLine 是工单会话里给人看的一行。Role 取 user、assistant、tool_call、tool_result。
// Source 是这条用户消息从哪来的。交接行的 Name 是接手的那次派工。Error 为真表示工具结果失败。
type TranscriptLine struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	Text   string `json:"text"`
	Name   string `json:"name,omitempty"`
	Source string `json:"source,omitempty"`
	Error  bool   `json:"error,omitempty"`
	// Live 为真表示这一行模型还在写，没落进日志。每次读到的都是目前写出的部分。
	Live bool `json:"live,omitempty"`
}

// stuckTurnError 返回还没被后续发言盖过去的那次错误回合。后面又有人说话或工人开口时返回 -1。
func stuckTurnError(events []agentloop.Event) int {
	last := -1
	for i, ev := range events {
		end, ok := ev.Data.(agentloop.TurnEnd)
		if ev.Type == agentloop.EventTurnEnd && ok && end.Kind == "error" && strings.TrimSpace(end.Reason) != "" {
			last = i
		}
	}
	if last < 0 {
		return -1
	}
	for _, ev := range events[last+1:] {
		switch ev.Type {
		case agentloop.EventAssistant, agentloop.EventReasoning, agentloop.EventUser, agentloop.EventToolResult, agentloop.EventToolCall:
			return -1
		}
	}
	return last
}

// lastSpoken 是日志里最近一句已经说出的话。没有助手正文时，用最近一条不是成段数据的工具结果。
func lastSpoken(body []byte) string {
	events, _ := decodeLog(body)
	lines := TranscriptLines(events)
	tool := ""
	for i := len(lines) - 1; i >= 0; i-- {
		text := strings.TrimSpace(lines[i].Text)
		if text == "" || lines[i].Role == "user" {
			continue
		}
		if lines[i].Role == "assistant" {
			return oneLine(text)
		}
		if tool == "" && lines[i].Role == "tool_result" && !strings.HasPrefix(text, "{") && !strings.HasPrefix(text, "[") {
			tool = oneLine(text)
		}
	}
	return tool
}

// spokenHit 是一张工单日志上次解开的那一句。n 和 tail 对得上就不用再解开整份日志。
type spokenHit struct {
	n    int
	tail byte
	text string
}

// noteProgress 给还没有报告的工单补上工人日志里的最近一句。只改这一次界面快照，不写回工单。
// 日志没变长时用上次的那一句。界面两秒读一次，不能每次都把几十万字节的日志解开。
func (rt *Runtime) noteProgress(view *View) {
	if rt == nil || view == nil {
		return
	}
	for i := range view.Tickets {
		if assignmentSpoken(view.Tickets[i]) {
			continue
		}
		if text := rt.cachedSpoken(view.Tickets[i].ID); text != "" {
			view.Tickets[i].Progress = text
		}
	}
}

// cachedSpoken 返回 ticket 日志里最近一句。日志长度和末尾字节没变就用上次的结果。
func (rt *Runtime) cachedSpoken(id string) string {
	body := rt.loadWorkerLog(id)
	n := len(body)
	var tail byte
	if n > 0 {
		tail = body[n-1]
	}
	rt.mu.Lock()
	hit, ok := rt.spoken[id]
	rt.mu.Unlock()
	if ok && hit.n == n && hit.tail == tail {
		return hit.text
	}
	text := lastSpoken(body)
	rt.mu.Lock()
	if rt.spoken == nil {
		rt.spoken = map[string]spokenHit{}
	}
	rt.spoken[id] = spokenHit{n: n, tail: tail, text: text}
	rt.mu.Unlock()
	return text
}

// assignmentSpoken 在这张工单已经有给人看的报告时为真。
func assignmentSpoken(row TicketRow) bool {
	for i := len(row.Assignments) - 1; i >= 0; i-- {
		if strings.TrimSpace(row.Assignments[i].Summary) != "" {
			return true
		}
		for _, line := range row.Assignments[i].Lines {
			if strings.TrimSpace(line.Summary) != "" || strings.TrimSpace(line.Question) != "" {
				return true
			}
		}
	}
	return false
}

// TranscriptLines 把工人日志收成会话行。派工包装、重试和后台完成不进对话。
// 还没被下一步领走的新消息会先出现。只有停在错误上、后面没有再开口时，才把中断原因留在末尾。
func TranscriptLines(events []agentloop.Event) []TranscriptLine {
	claimed := map[string]bool{}
	for _, ev := range events {
		msg, ok := ev.Data.(agentloop.UserMessage)
		if ev.Type == agentloop.EventUser && ok {
			if text := strings.TrimSpace(msg.Text); text != "" {
				claimed[strings.Join(strings.Fields(text), " ")] = true
			}
		}
	}
	stuck := stuckTurnError(events)
	var out []TranscriptLine
	for i, ev := range events {
		switch ev.Type {
		case agentloop.EventInbox:
			msg, ok := ev.Data.(agentloop.UserMessage)
			if !ok || msg.Source == "retry" || msg.Source == "job" {
				continue
			}
			text := strings.TrimSpace(msg.Text)
			if text == "" || text == hostRestartNote || claimed[strings.Join(strings.Fields(text), " ")] {
				continue
			}
			out = append(out, TranscriptLine{ID: lineID(i, "inbox"), Role: "user", Source: msg.Source, Text: clipRunes(text, 4000)})
		case agentloop.EventTurnEnd:
			if i != stuck {
				continue
			}
			end, _ := ev.Data.(agentloop.TurnEnd)
			out = append(out, TranscriptLine{ID: lineID(i, "error"), Role: "assistant", Text: "这一回合中断了：" + clipRunes(strings.TrimSpace(end.Reason), 300)})
		case agentloop.EventUser:
			msg, ok := ev.Data.(agentloop.UserMessage)
			if !ok {
				continue
			}
			if msg.Source == "retry" || msg.Source == "job" {
				continue
			}
			text := strings.TrimSpace(msg.Text)
			if text == hostRestartNote {
				continue
			}
			if msg.Source == "assignment" {
				text = assignmentBody(text)
			}
			if text == "" || text == hostRestartNote {
				continue
			}
			line := TranscriptLine{ID: lineID(i, "user"), Role: "user", Source: msg.Source, Text: clipRunes(text, 4000)}
			if msg.Source == "handover" {
				line.Name = strings.TrimPrefix(msg.ID, handoverPrefix)
			}
			out = append(out, line)
		case agentloop.EventReasoning:
			msg, ok := ev.Data.(agentloop.Reasoning)
			if !ok {
				continue
			}
			if text := strings.TrimSpace(msg.Text); text != "" {
				out = append(out, TranscriptLine{ID: lineID(i, "reasoning"), Role: "reasoning", Text: clipRunes(text, 4000)})
			}
		case agentloop.EventAssistant:
			msg, ok := ev.Data.(agentloop.Assistant)
			if !ok {
				continue
			}
			if text := strings.TrimSpace(msg.Text); text != "" {
				out = append(out, TranscriptLine{ID: lineID(i, "assistant"), Role: "assistant", Text: clipRunes(text, 4000)})
			}
			for j, call := range msg.ToolCalls {
				name := strings.TrimSpace(call.Name)
				if name == "" {
					continue
				}
				id := strings.TrimSpace(call.ID)
				if id == "" {
					id = lineID(i, "call") + "-" + itoa(j)
				}
				out = append(out, TranscriptLine{
					ID: id, Role: "tool_call", Name: name, Text: clipRunes(call.Arguments, transcriptClip(name, 500)),
				})
			}
		case agentloop.EventToolResult:
			msg, ok := ev.Data.(agentloop.ToolResultEvent)
			if !ok {
				continue
			}
			text := strings.TrimSpace(msg.Text)
			if text == "" {
				continue
			}
			id := strings.TrimSpace(msg.ID)
			if id == "" {
				id = lineID(i, "result")
			}
			out = append(out, TranscriptLine{ID: id, Role: "tool_result", Name: msg.Name, Text: clipRunes(text, transcriptClip(msg.Name, 1200)), Error: msg.IsError})
		}
	}
	return out
}

// transcriptClip 给计划工具留更长的参数和结果，任务页才能把步骤展开。其余工具仍用 fallback。
func transcriptClip(name string, fallback int) int {
	if name == "update_plan" {
		return 8000
	}
	return fallback
}

func lineID(i int, role string) string {
	return role + "-" + itoa(i+1)
}

// scrubRestartNotes 去掉重启说明。它不是新任务，留在日志里会让工人把已经做过的事当成不能再做。
func scrubRestartNotes(events []agentloop.Event) []agentloop.Event {
	if len(events) == 0 {
		return events
	}
	out := make([]agentloop.Event, 0, len(events))
	for _, ev := range events {
		if ev.Type == agentloop.EventUser {
			msg, ok := ev.Data.(agentloop.UserMessage)
			if ok {
				msg.Text = dropRestartLines(msg.Text)
				if strings.TrimSpace(msg.Text) == "" {
					continue
				}
				ev.Data = msg
			}
		}
		out = append(out, ev)
	}
	return out
}

// dropRestartLines 删掉和宿主重启说明完全相同的行。
func dropRestartLines(text string) string {
	var keep []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == hostRestartNote {
			continue
		}
		keep = append(keep, line)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}

// assignmentBody 去掉派工包装，只留人写过的那些话。
func assignmentBody(text string) string {
	var keep []string
	for _, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || s == hostRestartNote || strings.HasPrefix(s, "工单 ") || strings.HasPrefix(s, "工作目录 ") || strings.HasPrefix(s, groupLinePrefix) || strings.HasPrefix(s, mandatePrefix) || s == "完成后调用 orchestrator_report。" {
			continue
		}
		keep = append(keep, s)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}

// wrotePatterns 认出工具结果里写成了的文件，和任务页的 taskFiles 用同一套写法。
var wrotePatterns = []*regexp.Regexp{
	regexp.MustCompile(`^wrote \d+ citations to (.+)$`),
	regexp.MustCompile(`^replaced \d+ occurrence\(s\) in (.+)$`),
	regexp.MustCompile(`^appended \d+ bytes to (.+?) \(file is now \d+ bytes\)$`),
	regexp.MustCompile(`^moved .+ -> (.+)$`),
	regexp.MustCompile(`^(?:wrote|edited|updated|downloaded) (.+)$`),
	regexp.MustCompile(`^Created file successfully: (.+)$`),
}

// shellTool 认出命令行工具。命令输出里的 wrote 不算写过文件。
var shellTool = regexp.MustCompile(`(?i)shell|bash|command|terminal`)

// TicketFiles 是工人在 lines 里写过的文件，最近写的在前，同一个只留一次。出错的结果和命令行输出不算。
func TicketFiles(lines []TranscriptLine) []string {
	var out []string
	for _, line := range lines {
		if line.Role != "tool_result" || line.Error || shellTool.MatchString(line.Name) {
			continue
		}
		for _, row := range strings.Split(line.Text, "\n") {
			path := writtenPath(strings.TrimSpace(row))
			if path == "" {
				continue
			}
			for i, seen := range out {
				if seen == path {
					out = append(out[:i], out[i+1:]...)
					break
				}
			}
			out = append([]string{path}, out...)
		}
	}
	return out
}

// writtenPath 是 row 说写成了的文件。认不出时为空串。
func writtenPath(row string) string {
	for _, re := range wrotePatterns {
		if hit := re.FindStringSubmatch(row); hit != nil {
			return strings.TrimSpace(hit[1])
		}
	}
	return ""
}

// watchLog 在这一轮还没结束时把 w 的会话写下来，任务页才能跟着长。stop 关上后退出。
func (e *Executor) watchLog(w Worker, ticketID string, stop <-chan struct{}) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			e.storeAgent(w, ticketID)
		}
	}
}

// restoreAgent 把 ticketID 已存的日志灌进 w，并把回合号接到上次的后面。灌进去时返回真。
// 日志里有交接时只灌最后一次交接之后的那段，更早的留作前缀，新工人读不到别的 agent 留下的工具调用。
// marker 是这次派工的交接消息。日志里还没有它时，已有的全部留作前缀，w 从这条消息开始，返回假。
func (e *Executor) restoreAgent(w Worker, ticketID string, marker *agentloop.UserMessage) bool {
	if e == nil || w == nil {
		return false
	}
	var events []agentloop.Event
	turn := 0
	if e.LogLoad != nil {
		events, turn = decodeLog(e.LogLoad(ticketID))
		events = clipStoredResults(scrubRestartNotes(events))
	}
	fresh := marker != nil && !hasMessage(events, marker.ID)
	cut := lastHandover(events)
	if fresh {
		cut = len(events)
	}
	var prefix []agentloop.Event
	if cut > 0 {
		prefix, events = events[:cut], events[cut:]
	}
	e.setPrefix(ticketID, w.Session(), prefix)
	if fresh {
		w.Restore(nil, turn)
		if s := w.Session(); s != nil {
			s.Append(agentloop.EventUser, turn, 0, *marker)
		}
		return false
	}
	if len(events) == 0 {
		return false
	}
	w.Restore(events, turn)
	return true
}

// storeAgent 把交接前缀和 w 当前日志一起交给 LogSave。没有日志时不写。
// 交接之后旧工人再写不算数，它的日志已经是新工人的前缀。
func (e *Executor) storeAgent(w Worker, ticketID string) {
	if e == nil || w == nil || e.LogSave == nil || w.Session() == nil {
		return
	}
	// 先取收尾次数再取日志：这之前收尾的助手消息一定已经在日志里，落盘后才能放心撤掉它的草稿。
	settled := e.drafts.mark()
	prefix, ok := e.prefixFor(ticketID, w.Session())
	if !ok {
		return
	}
	events := w.Session().Events()
	mark := markOf(w.Session(), len(prefix), events)
	if e.unchanged(ticketID, mark) {
		// 上次写盘之后没有新事件。收尾的草稿那时已经在日志里，照常撤掉。
		e.drafts.settle(ticketID, settled)
		return
	}
	body, _ := encodeLog(append(prefix, events...))
	if len(body) == 0 {
		return
	}
	e.LogSave(ticketID, body)
	e.remember(ticketID, mark)
	e.drafts.settle(ticketID, settled)
}

// unchanged 在 mark 和 ticketID 上一次写盘的标记相同时为真。
func (e *Executor) unchanged(ticketID string, mark logMark) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	last, ok := e.saved[ticketID]
	return ok && last == mark
}

// remember 记下 ticketID 这一次写盘的标记。
func (e *Executor) remember(ticketID string, mark logMark) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.saved == nil {
		e.saved = map[string]logMark{}
	}
	e.saved[ticketID] = mark
}

// setPrefix 记下 ticketID 交接之前的日志，以及之后写日志的会话 owner。
func (e *Executor) setPrefix(ticketID string, owner *agentloop.Session, events []agentloop.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.prefix == nil {
		e.prefix = map[string]logPrefix{}
	}
	e.prefix[ticketID] = logPrefix{owner: owner, events: events}
}

// prefixFor 返回 owner 写盘时要拼在前面的日志副本。前缀属于别的会话时 ok 为假，这次不写。
func (e *Executor) prefixFor(ticketID string, owner *agentloop.Session) ([]agentloop.Event, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, has := e.prefix[ticketID]
	if !has {
		return nil, true
	}
	if p.owner != owner {
		return nil, false
	}
	return append([]agentloop.Event(nil), p.events...), true
}

// lastHandover 返回 events 里最后一条交接消息的下标。没有时为 -1。
func lastHandover(events []agentloop.Event) int {
	for i := len(events) - 1; i >= 0; i-- {
		if msg, ok := events[i].Data.(agentloop.UserMessage); ok && events[i].Type == agentloop.EventUser && msg.Source == "handover" {
			return i
		}
	}
	return -1
}

// hasMessage 在 events 里有编号为 id 的用户消息时为真。
func hasMessage(events []agentloop.Event, id string) bool {
	for _, ev := range events {
		if msg, ok := ev.Data.(agentloop.UserMessage); ok && ev.Type == agentloop.EventUser && msg.ID == id {
			return true
		}
	}
	return false
}

// passingError 在失败是暂时的网络、服务端限流或 agent 静默时为真。分类见 Classify。
func passingError(err string) bool {
	return Classify(err) == ClassRetry
}

// lastAssistantText 返回 w 最后一个回合里最后一段助手正文。那一回合没有正文时为空串。
func lastAssistantText(w Worker) string {
	if w == nil || w.Session() == nil {
		return ""
	}
	events := w.Session().Events()
	turn := -1
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if turn < 0 {
			turn = ev.Turn
		}
		if ev.Turn != turn {
			break
		}
		if msg, ok := ev.Data.(agentloop.Assistant); ok && ev.Type == agentloop.EventAssistant {
			if text := strings.TrimSpace(msg.Text); text != "" {
				return text
			}
		}
	}
	return ""
}

// lastTurnEnd 返回 w 日志里最后一次回合结束。没有时两个都是空串。
func lastTurnEnd(w Worker) (string, string) {
	if w == nil || w.Session() == nil {
		return "", ""
	}
	events := w.Session().Events()
	for i := len(events) - 1; i >= 0; i-- {
		end, ok := events[i].Data.(agentloop.TurnEnd)
		if events[i].Type == agentloop.EventTurnEnd && ok {
			return end.Kind, end.Reason
		}
	}
	return "", ""
}
