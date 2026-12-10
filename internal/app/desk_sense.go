package app

import (
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/connector"
	"github.com/Shenchangxin/yoyo/internal/initiative"
	"github.com/Shenchangxin/yoyo/internal/memory"
	"github.com/Shenchangxin/yoyo/internal/poi"
	"github.com/Shenchangxin/yoyo/internal/reach"
)

// deskBook 返回这台机器上唯一打开的开口记录。判断、送达和反馈都经过它，两份记录不会互相盖掉对方写下的按住。
func (appHost *deskHost) deskBook() (*initiative.Store, error) {
	if appHost.app == nil || appHost.app.Home == nil {
		return nil, errString("home unavailable")
	}
	appHost.app.bookMu.Lock()
	defer appHost.app.bookMu.Unlock()
	if appHost.app.book != nil {
		return appHost.app.book, nil
	}
	store, err := initiative.Open(appHost.app.Home.Memory())
	if err != nil {
		return nil, err
	}
	appHost.app.book = store
	return store, nil
}

// assessDesk 把这一轮清点、编排台和本机状态收成要不要开口的判断。它不记成已经开口，送达由 deliverSpeaks 记。
// 记录打不开时 ok 为假，调用方就不要假装已经判断过。
func (appHost *deskHost) assessDesk(snap poi.Snapshot) (initiative.Briefing, bool) {
	store, err := appHost.app.deskBook()
	if err != nil {
		return initiative.Briefing{}, false
	}
	now := time.Now()
	facts, idle := initiative.LocalFacts(poi.DefaultRoots())
	facts = append(facts, appHost.app.reachFacts(store.Seen(), now)...)
	facts = append(facts, lineFacts(snap.Census)...)
	facts = append(facts, poiFacts(snap)...)
	facts = append(facts, appHost.app.connectorFacts()...)
	facts = append(facts, appHost.app.orchestratorFacts(now)...)
	facts = append(facts, appHost.app.routineFacts(now)...)
	facts = tagMemoryIDs(facts, appHost.app.Memory)
	allow, hold := appHost.app.reachBudget(now)
	briefing := store.Assess(initiative.Input{
		Now: now, Idle: idle, Facts: facts,
		ReachDaily: allow.Daily, ReachEvery: allow.Speak, ReachHold: hold,
	})
	appHost.app.keepBriefing(briefing, now)
	return briefing, true
}

// keepBriefing 记下最近一轮判断。界面读它，不再为了读而重跑清点。
func (appHost *deskHost) keepBriefing(b initiative.Briefing, at time.Time) {
	appHost.app.bookMu.Lock()
	appHost.app.deskSeen = b
	appHost.app.deskSeenAt = at
	appHost.app.bookMu.Unlock()
	appHost.app.saveSeen(b, at)
}

// DeskFeedback 记下人对某一类开口的反应。wrong 会忘掉对应的记忆。
// className 是这一类的名字。kind 取 used、ignore、later、wrong、mute、unmute。memoryID 只在 wrong 时使用。
func (appHost *deskHost) DeskFeedback(className, kind, memoryID string) bool {
	switch strings.TrimSpace(kind) {
	case "used", "ignore", "later", "wrong", "mute", "unmute":
	default:
		return false
	}
	store, err := appHost.app.deskBook()
	if err != nil {
		return false
	}
	forget := store.Feedback(strings.TrimSpace(className), strings.TrimSpace(memoryID), strings.TrimSpace(kind), time.Now().Format("2006-01-02"))
	// 资讯便条的反应同时回流到兴趣和冷却：用上了学兴趣，没用记一次没人点。
	if strings.TrimSpace(className) == "reach" {
		now := time.Now()
		appHost.app.updateReachLog(func(l *reach.Log) { l.React(strings.TrimSpace(kind), now) })
	}
	if forget != "" {
		appHost.app.MemoryForget(forget)
	}
	return true
}

func (appHost *deskHost) noteSchedule(id, title string) {
	store, err := appHost.app.deskBook()
	if err != nil {
		return
	}
	store.NoteSchedule(id, title, time.Now().Format("2006-01-02"))
}

func (appHost *deskHost) scheduleAllowed() bool {
	if appHost.app == nil {
		return true
	}
	appHost.app.deskMu.Lock()
	rt := appHost.app.orch
	appHost.app.deskMu.Unlock()
	if rt == nil {
		return true
	}
	return initiative.AllowSchedule(rt.View().Mode)
}

func lineFacts(c poi.Census) []initiative.Fact {
	var facts []initiative.Fact
	for _, line := range c.Lines {
		name := strings.TrimSpace(line.Name)
		if name == "" || scrubSense(name) == "" {
			continue
		}
		evidence := scrubSense(line.Evidence)
		facts = append(facts, initiative.Fact{
			ID: "line:" + strings.ToLower(name), Code: "line", Class: "line", Name: name,
			Detail: evidence, State: line.State, Sig: line.State + "|" + evidence, Rank: 5, Eligible: true,
		})
	}
	return facts
}

func poiFacts(snap poi.Snapshot) []initiative.Fact {
	var facts []initiative.Fact
	for _, name := range append(append([]string{}, snap.Added...), snap.Dropped...) {
		name = strings.TrimSpace(name)
		if name == "" || scrubSense(name) == "" || len(facts) >= 6 {
			continue
		}
		facts = append(facts, initiative.Fact{
			ID: "poi:" + strings.ToLower(name), Code: "poi", Class: "poi", Name: name,
			State: "changed", Sig: name, Rank: 7,
		})
	}
	return facts
}

func (appHost *deskHost) connectorFacts() []initiative.Fact {
	mail, calendar := false, false
	if appHost.app != nil && appHost.app.Connectors != nil {
		for _, acct := range appHost.app.Connectors.List() {
			switch acct.Kind {
			case connector.KindMail:
				mail = true
			case connector.KindCalendar:
				calendar = true
			}
		}
	}
	return []initiative.Fact{
		linkFact("mail", mail),
		linkFact("calendar", calendar),
	}
}

func linkFact(code string, linked bool) initiative.Fact {
	state := "unchecked"
	if linked {
		state = "linked"
	}
	return initiative.Fact{ID: code, Code: code, Class: code, Name: code, State: state, Sig: state, Rank: 6}
}

func (appHost *deskHost) orchestratorFacts(now time.Time) []initiative.Fact {
	if appHost.app == nil {
		return nil
	}
	appHost.app.deskMu.Lock()
	rt := appHost.app.orch
	appHost.app.deskMu.Unlock()
	if rt == nil {
		return nil
	}
	view := rt.View()
	var facts []initiative.Fact
	for _, row := range view.Queued {
		if row.Source != "calendar" || strings.TrimSpace(row.Due) == "" {
			continue
		}
		delta, ok := dayDelta(row.Due, now)
		if !ok || delta > 14 || delta < -14 {
			continue
		}
		state := "soon"
		eligible := false
		rank := 2
		if delta < 0 {
			state = "overdue"
			eligible = true
			rank = 0
		} else if delta == 0 {
			state = "due"
			eligible = true
			rank = 1
		} else {
			continue
		}
		name := scrubSense(row.Text)
		if name == "" {
			name = row.ID
		}
		facts = append(facts, initiative.Fact{
			ID: "cal:" + row.ID, Code: "calendar", Class: "calendar", Name: name,
			State: state, Sig: state + "|" + row.Due, Rank: rank, Eligible: eligible,
		})
	}
	// 等人、卡住和失败的工单由交接写进主会话，这里只作为感知，不再占一次开口。
	for _, ticket := range view.Tickets {
		if ticket.Stage == "ended" {
			continue
		}
		state := ""
		rank := 3
		if ticket.Person {
			state = "waiting"
			rank = 2
		} else if ticket.Action == "blocked" || ticket.Action == "failed" {
			state = ticket.Action
		}
		if state == "" {
			continue
		}
		name := scrubSense(ticket.Title)
		if name == "" {
			name = ticket.ID
		}
		facts = append(facts, initiative.Fact{
			ID: "ticket:" + ticket.ID, Code: "ticket", Class: "ticket", Name: name,
			State: state, Sig: state, Rank: rank,
		})
	}
	for _, src := range view.Sources {
		name := scrubSense(src.Name)
		if name == "" {
			continue
		}
		detail := scrubSense(src.Detail)
		state := src.State
		eligible := state == "error"
		if state != "error" && state != "ok" {
			continue
		}
		facts = append(facts, initiative.Fact{
			ID: "channel:" + strings.ToLower(name), Code: "channel", Class: "source", Name: name,
			Detail: detail, State: state, Sig: state, Rank: 3, Eligible: eligible,
		})
	}
	return facts
}

func dayDelta(due string, now time.Time) (int, bool) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(due))
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02", strings.TrimSpace(due), now.Location())
		if err != nil {
			return 0, false
		}
	}
	t = t.In(now.Location())
	a := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	b := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
	return int(b.Sub(a).Hours() / 24), true
}

// tagMemoryIDs 给开口事实带上对得上的记忆编号。点「不对」时才能忘掉那一条。本机清点和静音的不带。
func tagMemoryIDs(facts []initiative.Fact, store *memory.Store) []initiative.Fact {
	if store == nil {
		return facts
	}
	by := map[string]string{}
	for _, it := range store.All() {
		if it.Muted || it.Source == "machine" || strings.HasPrefix(it.ID, "machine:") || strings.TrimSpace(it.Text) == "" {
			continue
		}
		text := strings.ToLower(strings.TrimSpace(it.Text))
		if text == "" || by[text] != "" {
			continue
		}
		by[text] = it.ID
		if r := []rune(text); len(r) > 24 {
			short := string(r[:24])
			if by[short] == "" {
				by[short] = it.ID
			}
		}
	}
	for i := range facts {
		if facts[i].MemoryID != "" {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(facts[i].Name))
		if id := by[name]; id != "" {
			facts[i].MemoryID = id
		}
	}
	return facts
}

func scrubSense(text string) string {
	text = strings.TrimSpace(text)
	lower := strings.ToLower(text)
	for _, word := range []string{"secret", "token", "password", "cookie", "credential", "api_key", "apikey"} {
		if strings.Contains(lower, word) {
			return ""
		}
	}
	return text
}
