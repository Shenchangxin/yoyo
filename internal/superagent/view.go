// view.go 把引擎快照收成编排台的几页：标题、线程消息、最近一天的流量和执行负载。
// 不改引擎。Runtime.View 调用它。

package superagent

import (
	"sort"
	"strings"
	"time"
)

// View 是编排台一次快照。时间在 At。Health 为 ready，或带上最近一次失败。
type View struct {
	Mode        string         `json:"mode"`
	Paused      bool           `json:"paused"`
	Version     int            `json:"version"`
	Admission   AdmissionView  `json:"admission"`
	Sources     []SourceState  `json:"sources"`
	Tickets     []TicketRow    `json:"tickets"`
	Threads     []ThreadRow    `json:"threads"`
	Queued      []TriggerRow   `json:"queued"`
	Evals       []EvalRow      `json:"evals"`
	Decisions   []DecisionRow  `json:"decisions"`
	Executions  []ExecutionRow `json:"executions"`
	Problems    []ProblemRow   `json:"problems"`
	Allowed     []string       `json:"allowed"`
	Workers     int            `json:"workers"`
	Health      string         `json:"health"`
	At          string         `json:"at"`
	EvalTimeout int            `json:"evalTimeout"`
	// Prepare 是派工前在执行根里跑的命令。空着时只建工单目录。
	Prepare string `json:"prepare,omitempty"`
	// Rules 是还写在策略里的主动规则。空着时推断的工作不能自动开工。
	Rules []Rule `json:"rules,omitempty"`
	// Flow 是最近一天的到达、滤掉、已评、接单和忽略。没有到达时刻的旧触发不计入。
	Flow FlowView `json:"flow"`
	// Load 是执行器正在跑、排队和空闲的工单数。MaxWorkers 是普通槽位。
	Load LoadView `json:"load"`
	// Agents 是每个 agent 正在跑和排队的工单数，按编号排序。两样都为零的不列。
	Agents []AgentLoad `json:"agents"`
	// Groups 是任务组，新的在前。
	Groups []GroupRow `json:"groups"`
}

// GroupRow 是任务组一行。State 取 running、attention、done、failed、stopped。Done 是做完的成员数，Total 是成员数。
// Tickets 按拆分时的顺序。Recommended 是路由在对比里推荐的工单。OpenedAt 和 UpdatedAt 是 RFC3339，
// UpdatedAt 是成员最近一次变化或任务组结束的时刻。
type GroupRow struct {
	ID          string   `json:"id"`
	Mode        string   `json:"mode"`
	Title       string   `json:"title"`
	Session     string   `json:"session,omitempty"`
	Tickets     []string `json:"tickets"`
	State       string   `json:"state"`
	Done        int      `json:"done"`
	Total       int      `json:"total"`
	Winner      string   `json:"winner,omitempty"`
	Recommended string   `json:"recommended,omitempty"`
	Verdict     string   `json:"verdict,omitempty"`
	SharedDir   string   `json:"sharedDir,omitempty"`
	OpenedAt    string   `json:"openedAt,omitempty"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
	// Direct 为真表示成员之间可以直接交接。Handoffs 是交接记录，新的在前，最多 handoffShown 条。
	Direct   bool         `json:"direct,omitempty"`
	Handoffs []HandoffRow `json:"handoffs,omitempty"`
}

// handoffShown 是任务组一行最多带几条交接记录给界面。
const handoffShown = 20

// HandoffRow 是任务组里成员之间的一条交接。From 和 To 是工单编号。Kind 取 member 或 escalated，
// Reason 只在 escalated 时写拦下的原因（roundLimit 或 dailyLimit）。At 是 RFC3339。
type HandoffRow struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"`
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
	At     string `json:"at,omitempty"`
}

// AgentLoad 是一个 agent 的负载。yoyo 自带工人记在 yoyo 名下。
type AgentLoad struct {
	Agent   string `json:"agent"`
	Running int    `json:"running"`
	Queued  int    `json:"queued"`
}

// UsageRow 是外部 agent 报的用量。Used 和 Size 是 token 数，Cost 按 Currency 计。
type UsageRow struct {
	Used     int     `json:"used,omitempty"`
	Size     int     `json:"size,omitempty"`
	Cost     float64 `json:"cost,omitempty"`
	Currency string  `json:"currency,omitempty"`
}

// FlowView 是最近二十四小时的流量。Received 含 Filtered。Ignored 是这段里被忽略的决定。
type FlowView struct {
	Received int `json:"received"`
	Filtered int `json:"filtered"`
	Judged   int `json:"judged"`
	Accepted int `json:"accepted"`
	Ignored  int `json:"ignored"`
}

// LoadView 是执行器负载。Running 是正在做的工单，Queued 是还在排队的，Idle 是在等下一条触发的。
type LoadView struct {
	Running    int `json:"running"`
	Queued     int `json:"queued"`
	Idle       int `json:"idle"`
	MaxWorkers int `json:"maxWorkers"`
}

// AdmissionView 是填好默认值的三格准入。
type AdmissionView struct {
	ListedUnaddressed   string `json:"listedUnaddressed"`
	UnlistedAddressed   string `json:"unlistedAddressed"`
	UnlistedUnaddressed string `json:"unlistedUnaddressed"`
}

// SourceState 是一个来源现在的状态。State 取 unconfigured、ok 或 error。HasSecret 为真表示凭证已保存，响应里不带回密钥。
type SourceState struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	Detail    string `json:"detail"`
	Repo      string `json:"repo,omitempty"`
	Chat      string `json:"chat,omitempty"`
	App       string `json:"app,omitempty"`
	API       string `json:"api,omitempty"`
	Account   string `json:"account,omitempty"`
	HasSecret bool   `json:"hasSecret,omitempty"`
}

// TicketRow 是工单一行。Stage 是阶段名，Action 是这一阶段在等的动作。
// OpenedAt 是接单的时刻，UpdatedAt 是最近一次输入、报告或结束的时刻，都是 RFC3339，认不出时为空。
type TicketRow struct {
	ID            string          `json:"id"`
	Stage         string          `json:"stage"`
	Action        string          `json:"action"`
	Person        bool            `json:"person"`
	Origin        string          `json:"origin"`
	Outcome       string          `json:"outcome,omitempty"`
	Strength      string          `json:"strength,omitempty"`
	Sender        string          `json:"sender,omitempty"`
	Attention     string          `json:"attention,omitempty"`
	DeliveryError string          `json:"deliveryError,omitempty"`
	OriginURL     string          `json:"originUrl,omitempty"`
	Title         string          `json:"title"`
	Directory     string          `json:"directory,omitempty"`
	OpenedAt      string          `json:"openedAt,omitempty"`
	UpdatedAt     string          `json:"updatedAt,omitempty"`
	Inputs        []InputRow      `json:"inputs"`
	Follows       []FollowRow     `json:"follows"`
	Assignments   []AssignmentRow `json:"assignments"`
	// Agent 是做这张工单的 agent，yoyo 自带工人记成 yoyo。AgentPinned 为真表示人点名了它。
	Agent       string `json:"agent"`
	AgentPinned bool   `json:"agentPinned,omitempty"`
	// Usage 是外部 agent 最近一次报的用量。没报过时为空。
	Usage *UsageRow `json:"usage,omitempty"`
	// Group 是所在的任务组，Role 是分工，DependsOn 是要先做完的同组工单。Held 为 deps 时在等它们，为 deps_failed 时它们有没做成的。
	Group     string   `json:"group,omitempty"`
	Role      string   `json:"role,omitempty"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Held      string   `json:"held,omitempty"`
	// Progress 是工人日志里最近一句已经说出的话。报告还没写上时，列表用它，避免进行中的任务看起来像刚开的。
	Progress string `json:"progress,omitempty"`
	// Live 为真表示这一轮派工还在跑。工人留着等下一句，或这一轮已经说完时为假：
	// 列表不要再画呼吸点，任务页也不要按正在输出的频率去读日志。
	Live bool `json:"live,omitempty"`
	// Steer 为真表示这张工单的工人能在当前这一轮中间插话。任务页据此露出插话，否则继续排队。
	Steer bool `json:"steer,omitempty"`
	// Local 是这张工单的工人拉起、连续两次都看到的本机端口。没有时为空。
	Local []LocalPort `json:"local,omitempty"`
}

// LocalPort 是任务页上可打开的一个 localhost 端口。
type LocalPort struct {
	PID  int    `json:"pid"`
	Port int    `json:"port"`
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
}

// InputRow 是工单上的一条输入。Delivered 为假表示执行器还没领走。
type InputRow struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Human     bool   `json:"human"`
	Delivered bool   `json:"delivered"`
}

// FollowRow 是工单跟随的线程。Closed 非空表示这条线程已经关闭。
type FollowRow struct {
	Thread string `json:"thread"`
	Own    bool   `json:"own"`
	Closed string `json:"closed,omitempty"`
}

// AssignmentRow 是一次派工的摘要。Summary 是最近一次报告的正文。Lines 是这一轮里给人看的报告。Agent 是这次派工交给的 agent。
type AssignmentRow struct {
	ID      string       `json:"id"`
	State   string       `json:"state"`
	Report  string       `json:"report,omitempty"`
	Summary string       `json:"summary,omitempty"`
	Lines   []ReportLine `json:"lines,omitempty"`
	Agent   string       `json:"agent,omitempty"`
}

// ReportLine 是派工上的一条报告。进度和空正文不放进来。At 是 RFC3339，旧报告没有时为空。Need 为 login 时人要先去登录。
type ReportLine struct {
	State    string  `json:"state"`
	Summary  string  `json:"summary,omitempty"`
	Question string  `json:"question,omitempty"`
	At       string  `json:"at,omitempty"`
	Need     string  `json:"need,omitempty"`
	Finish   *Finish `json:"finish,omitempty"`
}

// ProblemRow 是总览上要人看的一条故障。Kind 取 source、unavailable、outgoing、overdue。
type ProblemRow struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
	TriggerID  string `json:"triggerId,omitempty"`
	DecisionID string `json:"decisionId,omitempty"`
	Thread     string `json:"thread,omitempty"`
	TicketID   string `json:"ticketId,omitempty"`
}

// ThreadRow 是线程一行。Queued 是还没评估的触发数。Subs 是订阅它的工单数。
// Title 是最近一条正文。Items 是这条线程上的触发，按到达顺序，最多四十条。
type ThreadRow struct {
	Key        string       `json:"key"`
	Title      string       `json:"title"`
	Queued     int          `json:"queued"`
	Subs       int          `json:"subs"`
	Followers  []string     `json:"followers"`
	Evaluating bool         `json:"evaluating"`
	Recent     bool         `json:"recent"`
	At         string       `json:"at,omitempty"`
	Sender     string       `json:"sender,omitempty"`
	Items      []TriggerRow `json:"items"`
}

// TriggerRow 是一条触发。Text 最多保留一段给人看的正文。Filtered 非空表示这条没有进入评估。
type TriggerRow struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Sender    string `json:"sender"`
	Text      string `json:"text"`
	Addressed bool   `json:"addressed"`
	Thread    string `json:"thread,omitempty"`
	At        string `json:"at,omitempty"`
	Due       string `json:"due,omitempty"`
	Filtered  string `json:"filtered,omitempty"`
	Queued    bool   `json:"queued,omitempty"`
}

// DecisionRow 是一条评估决定。Dismissed 为真时人已经把它从待处理里拿掉。
type DecisionRow struct {
	ID        string `json:"id"`
	TriggerID string `json:"triggerId"`
	Kind      string `json:"kind"`
	Reason    string `json:"reason"`
	Thread    string `json:"thread,omitempty"`
	TicketID  string `json:"ticketId,omitempty"`
	Dismissed bool   `json:"dismissed,omitempty"`
	At        string `json:"at,omitempty"`
}

// EvalRow 是一轮还没结束的评估。Deadline 是 RFC3339。
type EvalRow struct {
	ID        string `json:"id"`
	Thread    string `json:"thread"`
	Strength  string `json:"strength"`
	Deadline  string `json:"deadline,omitempty"`
	Delivered bool   `json:"delivered"`
	Triggers  int    `json:"triggers"`
}

// ExecutionRow 是一次派工。Report 是最近一次报告的状态。
type ExecutionRow struct {
	TicketID     string `json:"ticketId"`
	AssignmentID string `json:"assignmentId"`
	State        string `json:"state"`
	Report       string `json:"report,omitempty"`
}

// buildView 用 snap、sources、health、at 和 workers 拼一份快照。sources 按名字排序。工单和线程也按名字排序。
func buildView(snap Snapshot, sources []SourceState, health, at string, workers int) View {
	if health == "" {
		health = "ready"
	}
	if workers < 1 {
		workers = 3
	}
	adm := snap.Policy.Admission.Resolved()
	view := View{
		Mode:    snap.Policy.Mode,
		Paused:  snap.Policy.Paused,
		Version: snap.Policy.Version,
		Admission: AdmissionView{
			ListedUnaddressed:   adm.ListedUnaddressed,
			UnlistedAddressed:   adm.UnlistedAddressed,
			UnlistedUnaddressed: adm.UnlistedUnaddressed,
		},
		Sources:     append([]SourceState{}, sources...),
		Tickets:     []TicketRow{},
		Threads:     []ThreadRow{},
		Queued:      []TriggerRow{},
		Evals:       []EvalRow{},
		Decisions:   []DecisionRow{},
		Executions:  []ExecutionRow{},
		Problems:    []ProblemRow{},
		Agents:      []AgentLoad{},
		Groups:      []GroupRow{},
		Allowed:     allowedNames(snap.Policy.Allowed),
		Workers:     workers,
		Load:        LoadView{MaxWorkers: workers},
		EvalTimeout: int(snap.Policy.evalTimeout() / time.Second),
		Rules:       append([]Rule(nil), snap.Policy.Rules...),
		Health:      health,
		At:          at,
	}
	sort.Slice(view.Sources, func(i, j int) bool { return view.Sources[i].Name < view.Sources[j].Name })
	byID := map[string]Trigger{}
	for _, tr := range snap.Triggers {
		byID[tr.ID] = tr
	}
	for i := range snap.Tickets {
		ticket := snap.Tickets[i]
		stage := TicketStage(&ticket)
		row := ticketRow(ticket, stage, byID)
		view.Tickets = append(view.Tickets, row)
		for _, asg := range row.Assignments {
			view.Executions = append(view.Executions, ExecutionRow{
				TicketID: ticket.ID, AssignmentID: asg.ID, State: asg.State, Report: asg.Report,
			})
		}
	}
	sort.Slice(view.Tickets, func(i, j int) bool {
		ri, rj := stageRank(view.Tickets[i].Stage), stageRank(view.Tickets[j].Stage)
		if ri != rj {
			return ri < rj
		}
		if view.Tickets[i].UpdatedAt != view.Tickets[j].UpdatedAt {
			return view.Tickets[i].UpdatedAt > view.Tickets[j].UpdatedAt
		}
		return ticketOrder(view.Tickets[i].ID) > ticketOrder(view.Tickets[j].ID)
	})
	for _, row := range view.Tickets {
		switch {
		case row.Stage == "working" && row.Action == "queued":
			view.Load.Queued++
		case row.Stage == "working":
			view.Load.Running++
		case row.Stage == "idle":
			view.Load.Idle++
		}
	}
	if len(snap.Groups) > 0 {
		tickets := map[string]*Ticket{}
		for i := range snap.Tickets {
			tickets[snap.Tickets[i].ID] = &snap.Tickets[i]
		}
		updated := map[string]string{}
		for _, row := range view.Tickets {
			updated[row.ID] = row.UpdatedAt
		}
		for i := range snap.Groups {
			view.Groups = append(view.Groups, groupRow(&snap.Groups[i], tickets, updated))
		}
		sort.Slice(view.Groups, func(i, j int) bool { return groupOrder(view.Groups[i].ID) > groupOrder(view.Groups[j].ID) })
	}
	now := time.Now().UTC()
	since := now.Add(-24 * time.Hour)
	for _, th := range snap.Threads {
		items := threadItems(th.Context, byID)
		row := ThreadRow{
			Key: th.Key, Title: threadTitle(th, byID), Queued: len(th.Queued), Subs: len(th.Subs),
			Followers: append([]string{}, th.Subs...), Evaluating: th.Evaluating != nil, Items: items,
		}
		if row.Followers == nil {
			row.Followers = []string{}
		}
		for _, item := range items {
			if item.At >= row.At {
				row.At = item.At
				row.Sender = item.Sender
			}
			if inDay(item.At, since) {
				row.Recent = true
			}
		}
		view.Threads = append(view.Threads, row)
		if th.Evaluating == nil {
			continue
		}
		eval := EvalRow{
			ID: th.Evaluating.ID, Thread: th.Key, Strength: th.Evaluating.Strength,
			Delivered: !th.Evaluating.Delivered.IsZero(), Triggers: len(th.Evaluating.TriggerIDs),
		}
		if eval.Delivered {
			eval.Deadline = th.Evaluating.Deadline.UTC().Format(time.RFC3339)
			if !th.Evaluating.Deadline.After(now) {
				view.Problems = append(view.Problems, ProblemRow{
					Kind: "overdue", ID: eval.ID, Title: row.Title, Detail: eval.Deadline,
					TriggerID: th.Evaluating.Primary, Thread: th.Key,
				})
			}
		}
		view.Evals = append(view.Evals, eval)
	}
	sort.Slice(view.Threads, func(i, j int) bool {
		if view.Threads[i].At != view.Threads[j].At {
			return view.Threads[i].At > view.Threads[j].At
		}
		return view.Threads[i].Key < view.Threads[j].Key
	})
	for _, tr := range snap.Triggers {
		if inDay(tr.At.UTC().Format(time.RFC3339), since) {
			view.Flow.Received++
			if tr.Filtered != "" {
				view.Flow.Filtered++
			}
		}
		if !tr.Queued {
			continue
		}
		view.Queued = append(view.Queued, triggerRow(tr))
	}
	sort.Slice(view.Queued, func(i, j int) bool { return view.Queued[i].ID < view.Queued[j].ID })
	decisions := snap.Decisions
	if len(decisions) > 80 {
		decisions = decisions[len(decisions)-80:]
	}
	for _, d := range decisions {
		at := ""
		if !d.At.IsZero() {
			at = d.At.UTC().Format(time.RFC3339)
		}
		view.Decisions = append(view.Decisions, DecisionRow{
			ID: d.ID, TriggerID: d.TriggerID, Kind: d.Kind, Reason: d.Reason, Thread: d.Thread,
			TicketID: d.TicketID, Dismissed: d.Dismissed, At: at,
		})
		if inDay(at, since) {
			view.Flow.Judged++
			if d.Kind == "accept" {
				view.Flow.Accepted++
			}
			if d.Kind == "ignore" {
				view.Flow.Ignored++
			}
		}
		if d.Kind == "unavailable" && !d.Dismissed {
			title := d.TriggerID
			if tr, ok := byID[d.TriggerID]; ok {
				if line := oneLine(tr.Text); line != "" {
					title = line
				}
			}
			view.Problems = append(view.Problems, ProblemRow{
				Kind: "unavailable", ID: d.ID, Title: title, Detail: d.Reason,
				TriggerID: d.TriggerID, DecisionID: d.ID, Thread: d.Thread,
			})
		}
	}
	for _, src := range view.Sources {
		if src.State == "error" {
			view.Problems = append(view.Problems, ProblemRow{Kind: "source", ID: src.Name, Title: src.Name, Detail: src.Detail})
		}
	}
	for _, msg := range snap.Outbox {
		if msg.Status == "error" {
			view.Problems = append(view.Problems, ProblemRow{
				Kind: "outgoing", ID: msg.ID, Title: msg.Source, Detail: clip(msg.Text, 160), TicketID: msg.TicketID,
			})
		}
	}
	return view
}

// ticketRow 把 ticket 收成界面一行。stage 提供阶段，byID 用来找起点触发的来源地址。
func ticketRow(ticket Ticket, stage Stage, byID map[string]Trigger) TicketRow {
	undelivered := map[string]bool{}
	for _, id := range ticket.Undelivered {
		undelivered[id] = true
	}
	row := TicketRow{
		ID: ticket.ID, Stage: stage.Name, Action: stage.Action, Person: stage.Person, Origin: ticket.Origin,
		Strength: ticket.Mandate.Strength, Sender: ticket.Mandate.Sender, Attention: ticket.Attention,
		DeliveryError: ticket.DeliveryErr, Directory: ticket.Directory,
		Inputs: []InputRow{}, Follows: []FollowRow{}, Assignments: []AssignmentRow{},
		Agent: agentKey(ticket.Agent), AgentPinned: ticket.AgentPinned,
		Group: ticket.Group, Role: ticket.Role, DependsOn: append([]string(nil), ticket.DependsOn...), Held: ticket.Held,
	}
	if u := ticket.Usage; u != nil {
		row.Usage = &UsageRow{Used: u.Used, Size: u.Size, Cost: u.Cost, Currency: u.Currency}
	}
	if ticket.Ended != nil {
		row.Outcome = ticket.Ended.Outcome
	}
	opened := ticket.Opened
	if origin, ok := byID[ticket.Origin]; ok {
		row.OriginURL = originURL(origin)
		row.Title = oneLine(origin.Text)
		if opened.IsZero() {
			opened = origin.At
		}
	}
	updated := opened
	bump := func(at time.Time) {
		if at.After(updated) {
			updated = at
		}
	}
	for _, in := range ticket.Inputs {
		if tr, ok := byID[in.TriggerID]; ok {
			bump(tr.At)
		}
	}
	for _, asg := range ticket.Assignments {
		for _, rep := range asg.Reports {
			bump(rep.At)
		}
	}
	if ticket.Ended != nil {
		bump(ticket.Ended.At)
	}
	if !opened.IsZero() {
		row.OpenedAt = opened.UTC().Format(time.RFC3339)
	}
	if !updated.IsZero() {
		row.UpdatedAt = updated.UTC().Format(time.RFC3339)
	}
	if title := oneLine(ticket.Title); title != "" {
		row.Title = title
	}
	if row.Title == "" && len(ticket.Inputs) > 0 {
		row.Title = oneLine(ticket.Inputs[0].Text)
	}
	if row.Title == "" {
		row.Title = ticket.ID
	}
	for _, in := range ticket.Inputs {
		row.Inputs = append(row.Inputs, InputRow{ID: in.ID, Text: clipRunes(in.Text, 4000), Human: in.Human, Delivered: !undelivered[in.ID]})
	}
	for _, f := range ticket.Follows {
		item := FollowRow{Thread: f.Thread, Own: f.Own}
		if f.Closed != nil {
			item.Closed = f.Closed.Outcome
		}
		row.Follows = append(row.Follows, item)
	}
	for _, asg := range ticket.Assignments {
		item := AssignmentRow{ID: asg.ID, State: asg.State, Agent: agentKey(assignmentAgent(ticket, asg.ID))}
		for _, rep := range asg.Reports {
			if strings.TrimSpace(rep.Summary) == "" && strings.TrimSpace(rep.Question) == "" {
				continue
			}
			if rep.State == "progress" {
				continue
			}
			line := ReportLine{
				State: rep.State, Summary: clipRunes(rep.Summary, 4000), Question: clipRunes(rep.Question, 2000), Need: rep.Need, Finish: rep.Finish,
			}
			if !rep.At.IsZero() {
				line.At = rep.At.UTC().Format(time.RFC3339)
			}
			item.Lines = append(item.Lines, line)
		}
		if len(asg.Reports) > 0 {
			last := asg.Reports[len(asg.Reports)-1]
			item.Report = last.State
			item.Summary = clipRunes(last.Summary, 4000)
		}
		row.Assignments = append(row.Assignments, item)
	}
	return row
}

// groupRow 把 g 收成界面一行。tickets 按编号取成员，updated 是成员行的 UpdatedAt。
func groupRow(g *Group, tickets map[string]*Ticket, updated map[string]string) GroupRow {
	row := GroupRow{
		ID: g.ID, Mode: g.Mode, Title: g.Title, Session: g.Session, Tickets: append([]string{}, g.Tickets...),
		State: groupState(g, func(id string) *Ticket { return tickets[id] }), Total: len(g.Tickets),
		Winner: g.Winner, Recommended: g.Recommended, Verdict: g.Verdict, SharedDir: g.SharedDir,
	}
	if !g.Opened.IsZero() {
		row.OpenedAt = g.Opened.UTC().Format(time.RFC3339)
	}
	row.UpdatedAt = row.OpenedAt
	for _, id := range g.Tickets {
		if completedEnd(endOf(tickets[id])) {
			row.Done++
		}
		if at := updated[id]; at > row.UpdatedAt {
			row.UpdatedAt = at
		}
	}
	if g.Ended != nil && !g.Ended.At.IsZero() {
		if at := g.Ended.At.UTC().Format(time.RFC3339); at > row.UpdatedAt {
			row.UpdatedAt = at
		}
	}
	row.Direct = g.Direct
	row.Handoffs = handoffRows(g.Handoffs)
	return row
}

// handoffRows 把交接记录收成界面的行，新的在前，最多 handoffShown 条。reset 只用来重新数来回，不给界面看。
func handoffRows(history []Handoff) []HandoffRow {
	var out []HandoffRow
	for i := len(history) - 1; i >= 0 && len(out) < handoffShown; i-- {
		h := history[i]
		if h.Kind != HandoffMember && h.Kind != HandoffEscalated {
			continue
		}
		row := HandoffRow{From: h.From, To: h.To, Kind: h.Kind, Reason: h.Reason, Note: h.Note}
		if !h.At.IsZero() {
			row.At = h.At.UTC().Format(time.RFC3339)
		}
		out = append(out, row)
	}
	return out
}

// endOf 是 t 的结束记录。t 为空或还没结束时为 nil。
func endOf(t *Ticket) *End {
	if t == nil {
		return nil
	}
	return t.Ended
}

// agentLoads 把执行器记的 running 和还在排队的工单收成每个 agent 一行，按编号排序。
func agentLoads(tickets []TicketRow, running map[string]int) []AgentLoad {
	byAgent := map[string]*AgentLoad{}
	get := func(agent string) *AgentLoad {
		agent = agentKey(agent)
		if byAgent[agent] == nil {
			byAgent[agent] = &AgentLoad{Agent: agent}
		}
		return byAgent[agent]
	}
	for agent, n := range running {
		if n > 0 {
			get(agent).Running = n
		}
	}
	for _, row := range tickets {
		if row.Stage == "working" && row.Action == "queued" {
			get(row.Agent).Queued++
		}
	}
	out := make([]AgentLoad, 0, len(byAgent))
	for _, load := range byAgent {
		out = append(out, *load)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out
}

// originURL 把 GitHub 议题或拉取请求收成可打开的地址。其他来源返回空串。
func originURL(tr Trigger) string {
	if tr.Source != "github" || tr.Ref == "" {
		return ""
	}
	repo := strings.TrimPrefix(tr.Primary, "github:")
	repo = strings.TrimSuffix(repo, "/pulls")
	if i := strings.IndexAny(repo, "#!"); i >= 0 {
		repo = repo[:i]
	}
	kind := "issues"
	if strings.Contains(tr.ID, "!pr#") {
		kind = "pull"
	}
	return "https://github.com/" + repo + "/" + kind + "/" + tr.Ref
}

// allowedNames 返回允许发送者，按名字排序。allowed 为空时返回空切片。
func allowedNames(allowed map[string]bool) []string {
	out := []string{}
	for name, ok := range allowed {
		if ok && name != "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// clip 把 text 收成最多 n 个字节。n 小于 1 时返回空串。
func clip(text string, n int) string {
	if n < 1 || len(text) <= n {
		return text
	}
	return text[:n]
}

// clipRunes 把 text 收成最多 n 个字符。n 小于 1 时返回空串。
func clipRunes(text string, n int) string {
	if n < 1 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n])
}

// oneLine 取 text 的第一行，最多八十个字符。text 空白时返回空串。
func oneLine(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	return clipRunes(strings.TrimSpace(text), 80)
}

// stageRank 给 stage 一个总览排序。person 在前，ended 在后。不认识的阶段排在最后。
func stageRank(stage string) int {
	switch stage {
	case "person":
		return 0
	case "working":
		return 1
	case "idle":
		return 2
	case "ended":
		return 3
	default:
		return 4
	}
}

// inDay 判断 at 是否不早于 since。at 为空时为假。
func inDay(at string, since time.Time) bool {
	if at == "" {
		return false
	}
	parsed, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return false
	}
	return !parsed.Before(since)
}

// threadTitle 用 th 最近一条有正文的触发当标题。都没有时用 th.Key。byID 用来取正文。
func threadTitle(th Thread, byID map[string]Trigger) string {
	for i := len(th.Context) - 1; i >= 0; i-- {
		tr, ok := byID[th.Context[i]]
		if !ok {
			continue
		}
		if line := oneLine(tr.Text); line != "" {
			return line
		}
	}
	return th.Key
}

// threadItems 按 ids 的顺序收触发。byID 里没有的编号跳过。超过四十条时只留最后四十条。
func threadItems(ids []string, byID map[string]Trigger) []TriggerRow {
	rows := []TriggerRow{}
	for _, id := range ids {
		tr, ok := byID[id]
		if !ok {
			continue
		}
		rows = append(rows, triggerRow(tr))
	}
	if len(rows) > 40 {
		rows = rows[len(rows)-40:]
	}
	return rows
}

// triggerRow 把 tr 收成界面一行。正文按字符截断。
func triggerRow(tr Trigger) TriggerRow {
	at := ""
	if !tr.At.IsZero() {
		at = tr.At.UTC().Format(time.RFC3339)
	}
	thread := tr.Primary
	if thread == "" && len(tr.Threads) > 0 {
		thread = tr.Threads[0]
	}
	return TriggerRow{
		ID: tr.ID, Source: tr.Source, Sender: tr.Sender, Text: clipRunes(strings.TrimSpace(tr.Text), 240),
		Addressed: tr.Addressed, Thread: thread, At: at, Due: tr.Due, Filtered: tr.Filtered, Queued: tr.Queued,
	}
}
