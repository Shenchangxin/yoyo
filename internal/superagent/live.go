package superagent

// 拥有：工人这一步正在写、还没落进日志的正文。任务页读它，正文才能一个字一个字长出来。
// 不拥有：日志落盘（worker_log.go）和模型怎么流式（app 层的桥）。

import (
	"strings"
	"sync"
	"time"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

const (
	// liveCap 是一条草稿最多攒多少字节。再长的正文落盘后任务页照样能看到。
	liveCap = 64 * 1024
	// liveStale 是没有收尾的草稿多久没长就当作作废。
	liveStale = 2 * time.Minute
	// liveEndedKeep 是收尾后的草稿最多再留多久，兜底落盘一直没发生的情况。
	liveEndedKeep = 5 * time.Second
)

// liveDraft 是一张工单当前这一步已经写出的正文。
type liveDraft struct {
	turn, step int
	text       string
	at         time.Time
	// ended 为真表示这一步的助手消息已经追加进会话，只等日志落盘后撤掉。endN 是收尾的序号。
	ended bool
	endN  int
}

// liveBoard 按工单放草稿。零值可用。
type liveBoard struct {
	mu     sync.Mutex
	n      int
	drafts map[string]*liveDraft
}

// apply 把一次增量或收尾记到 ticket 的草稿上。新的一步从空白开始。
func (b *liveBoard) apply(ticket string, ev agentloop.LiveText, now time.Time) {
	if ticket == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.drafts[ticket]
	if ev.End {
		if d == nil || d.turn != ev.Turn || d.step != ev.Step || d.ended {
			return
		}
		b.n++
		d.ended = true
		d.endN = b.n
		d.at = now
		return
	}
	if d == nil || d.ended || d.turn != ev.Turn || d.step != ev.Step {
		d = &liveDraft{turn: ev.Turn, step: ev.Step}
		if b.drafts == nil {
			b.drafts = map[string]*liveDraft{}
		}
		b.drafts[ticket] = d
	}
	if len(d.text) < liveCap {
		d.text += ev.Text
	}
	d.at = now
}

// draft 返回 ticket 此刻该给人看的草稿。过期、空白的不给。
func (b *liveBoard) draft(ticket string, now time.Time) (liveDraft, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.drafts[ticket]
	if d == nil {
		return liveDraft{}, false
	}
	age := now.Sub(d.at)
	if (d.ended && age > liveEndedKeep) || age > liveStale {
		delete(b.drafts, ticket)
		return liveDraft{}, false
	}
	if strings.TrimSpace(d.text) == "" {
		return liveDraft{}, false
	}
	return *d, true
}

// mark 返回到此刻为止已经收尾的次数。落盘前先取，落盘后交给 settle。
func (b *liveBoard) mark() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.n
}

// drop 在这一轮派工离开时丢掉草稿。回合已经结束，不再把半句当成还在写。
func (b *liveBoard) drop(ticket string) {
	if ticket == "" {
		return
	}
	b.mu.Lock()
	delete(b.drafts, ticket)
	b.mu.Unlock()
}

// settle 在日志落盘之后撤掉已经收尾的草稿。只撤落盘前就已收尾的：那之后才收尾的那条，日志里还没有。
func (b *liveBoard) settle(ticket string, n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := b.drafts[ticket]; d != nil && d.ended && d.endN <= n {
		delete(b.drafts, ticket)
	}
}

// liveSink 返回 ticketID 的工人用的增量回调。
func (e *Executor) liveSink(ticketID string) func(agentloop.LiveText) {
	return func(ev agentloop.LiveText) { e.drafts.apply(ticketID, ev, time.Now()) }
}

// LiveLine 是 ticketID 的工人此刻正在写的那一行。没有时第二个值为假。
func (e *Executor) LiveLine(ticketID string) (TranscriptLine, bool) {
	if e == nil {
		return TranscriptLine{}, false
	}
	d, ok := e.drafts.draft(ticketID, time.Now())
	if !ok {
		return TranscriptLine{}, false
	}
	return TranscriptLine{
		ID:   "live-" + itoa(d.turn) + "-" + itoa(d.step),
		Role: "assistant",
		Text: clipRunes(strings.TrimSpace(d.text), 4000),
		Live: true,
	}, true
}

// withLiveLine 把正在写的那一行接在 lines 末尾。日志里最近一条助手消息已经是同一段话时不再重复。
func withLiveLine(lines []TranscriptLine, live TranscriptLine) []TranscriptLine {
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].Role != "assistant" {
			continue
		}
		if strings.TrimSpace(lines[i].Text) == live.Text {
			return lines
		}
		break
	}
	return append(lines, live)
}
