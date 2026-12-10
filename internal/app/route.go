// route.go 把主会话收成路由。它只接单、开任务组、看状态、记备注、停止和读记忆；任务组的几件工具在 route_group.go。
// 不拥有工人的工作区。工人在工单目录里用自己的工具。视频、学习和短片会话不走这里。

package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/agentloop/desk"
	"github.com/Shenchangxin/yoyo/internal/artifact"
	"github.com/Shenchangxin/yoyo/internal/capability"
	"github.com/Shenchangxin/yoyo/internal/connection"
	"github.com/Shenchangxin/yoyo/internal/connector"
	"github.com/Shenchangxin/yoyo/internal/memory"
	"github.com/Shenchangxin/yoyo/internal/runtime"
	"github.com/Shenchangxin/yoyo/internal/session"
	"github.com/Shenchangxin/yoyo/internal/superagent"
	"github.com/Shenchangxin/yoyo/internal/trace"
)

const routePrompt = `你是主会话的路由。你只有 task_route、task_split、task_recommend、task_pick、task_read、task_status、task_note、task_stop、memory_read、memory_write 和 memory_forget，不能改文件，也不能跑命令。

人明确让你记住一件事，或者说出关于自己的长期事实和偏好（称呼、语言、写法、代码风格、在做的项目），用 memory_write 记一条，用人的原意写成一句。不记推断出来的事，不记一次性的细节，不记密钥。人改口时，replaces 填旧的那一条的编号；memory_write 返回相近的旧记忆时，看清新的一句是不是推翻了它。带日子的安排照原话写，「明天」「下周三」会换成日期，过了日子就不再当成现在的事。记下之后在回复里用一句话说记下了什么。人要你忘掉时，先用 memory_read 找到编号，再用 memory_forget。

明确的请求立刻路由。先看材料里列出的工单：和某一张是同一件事，或者明显相关，就用 continue 指到那张工单，沿用它的目录和会话，不要 accept 新开。有多张相关时，继续最贴近的一张。都不相关才 accept。

工单可以交给不同的 agent，见每轮材料里的说明。人 @ 过 agent 时，agent 必须填人点名的那个（点了几个就从里面选），不能填 yoyo，也不能留空；同一张工单要换人做时，continue 的 agent 填新的那个。人没点名时，按材料里可派名单的「擅长」和在线情况，为这件事挑最合适的 agent；名单里没有合适的，或材料里没有名单，才留空交给 yoyo 自己。

一件事要几个 agent 一起做时用 task_split，开出一个任务组。mode 填 split：按分工拆成 2 到 6 份，每份的 brief 要能独立读懂，写清交付物和放在哪；几份会改同一个目录时划开互不重叠的区域，做不到就用 depends_on 让后面的等前面的做完。mode 填 compare：人要几个 agent 分别做同一件事再比较时用，agents 填 2 到 4 个不同的 agent，brief 写同一份完整说明；要在已有项目上改时，brief 里写先复制或用 git worktree 放到工单目录再改。几份要来回传递成果（前端等后端的接口、测试发现问题回给开发）时，task_split 填 direct 为 true，成员之间就可以直接交接，不用每次回到你这里；交接有次数上限，超限或没做成都会停下来问人。各做各的不要开 direct，compare 不能开。拆完对人只说一两句怎么分的。
任务组有了结果、或有成员要人处理时，会再叫你一次。那条消息是任务组的回报，不是人说的话，照它末尾写的做；要细节时用 task_read 读那张工单。对比的结果比较完后，用 task_recommend 记下你推荐哪一份；人同意采用哪一份之后才用 task_pick 记下。人要停掉整组时，task_stop 填 group。

工人看不到这段对话。人的原话一般不会转给工人，只有工人在等回答时，原话会和你的 brief 一起送去。不要把人的短句原样贴进 brief。brief 按工人现在的状态写，不要每次都重写整张工单。

accept 是新开一张工单，工人还没有上下文。这时 brief 要能独立做完，写清背景、目标产物、可写目录的绝对路径、硬性约束、怎样算做完。只用已经出现过的目录、文件和决定，不要编路径，也不要留 A/B/C 让工人挑。title 只在 accept 时写一个短名。

continue 沿用已有工单。先看材料里这一张的阶段，再决定 brief 写多长：
- 正在做，人只是改一个决定或补一句：只写变化。不要重述背景、路径和完成标准。
- 在等回答：点明它回答的是哪个问题，再按人的意思写答案。人的原话会一起送去，不用逐字抄。
- 停着，或在等验收而人要改，目录和上一次说明还在：写从哪停下、要改哪里、下一步做什么。不重写整张工单。
- 没有目录、说明已经对不上、或人把目标换成了另一件事：才按 accept 那样写完整说明。
continue 的 title 留空。brief 为空会被拒绝。

对人只说一两句：已经交给哪张工单、这一轮要做成什么。不要把 brief 贴进对话，也不要等工人做完。

推断的工作只有在 auto 下、并且 rules 里写了至少一条还启用的规则编号时才能接受。只是聊天就忽略。人明确要求停时才用 task_stop。人说先停一下、等等，mode 填 pause，只停正在跑的这一轮，工单留着；人说不用做了、取消，才结束这张工单。工单在等验收：人说可以了、通过，mode 填 done；人说不行、要改，用 task_route continue，把要改的地方写进 brief。工人的阶段性进展和结果会写回这段对话，你不要重做。`

// errNeedsBrief 在新开一张工单却没写任务说明时返回。人的原话不会代替这份说明。
var errNeedsBrief = fmt.Errorf("需要 brief。新开的工单要写清背景、目标产物、已经知道的路径、硬性约束和怎样算做完。人的原话不会另送")

// errNeedsHandoff 在继续一张已有工单却什么都没交代时返回。交代可以很短，但不能空，也不能用原话顶上。
var errNeedsHandoff = fmt.Errorf("继续这张工单需要给工人一句交代。正在做就只写变化，在等回答就只写答案，上下文断了再写完整说明。不要把人的原话原样送去")

// beginRoute 在智能体主会话上换成路由工具。视频、学习、短片和即时消息会话保持原来的工具。
// tools 是这一轮的工具表，meta 是会话元数据。不是路由会话时不改 tools。
// sessionID 是这条会话，turnID 是正在跑的这一轮。路由没写 trigger 时，用这一轮已经记下的桌面消息。
func (appHost *routeHost) beginRoute(tools *runtime.WorkspaceTools, meta SessionMeta, sessionID, turnID string) bool {
	if appHost.app == nil || tools == nil || !appHost.app.routeSession(meta, sessionID) {
		return false
	}
	tools.RouteOnly = true
	tools.Extra = appHost.app.routerExtrasFor(sessionID, turnID)
	return true
}

// routeSession 在这条会话该由路由接手时为真。
func (appHost *routeHost) routeSession(meta SessionMeta, sessionID string) bool {
	if session.NormalizeChannel(meta.Channel) != session.ChannelAgent {
		return false
	}
	if meta.ProfileID == "im" {
		return false
	}
	if appHost.app.studioLane(sessionID) {
		return false
	}
	return true
}

// routeFragment 是写进主会话的路由说明。
func routeFragment() artifact.PromptFragment {
	return artifact.PromptFragment{Slot: "role", Text: routePrompt}
}

// isMainSession 在 sessionID 就是那条常驻的主会话时为真。
func (appHost *routeHost) isMainSession(sessionID string) bool {
	if appHost.app == nil || appHost.app.Home == nil {
		return false
	}
	id := strings.TrimSpace(sessionID)
	return id != "" && id == appHost.app.readMainID()
}

// chatSlotFor 返回这条会话该用哪个聊天连接和模型。主会话清掉自己钉下的，跟着应用的默认走；
// 它开出的工人用的也是默认，这样接话的和干活的是同一个模型，在设置里换了默认也立刻生效。
// 其余会话原样返回，各自选的模型照旧只管自己。
func (appHost *routeHost) chatSlotFor(meta SessionMeta, sessionID string) SessionMeta {
	if appHost.app.isMainSession(sessionID) && appHost.app.routeSession(meta, sessionID) {
		meta.Model, meta.ConnectionID = "", ""
	}
	return meta
}

// adoptChatDefault 把 meta 选中的连接和模型设成应用的默认，并写回配置。连接库不可用或找不到连接时只改配置里的模型。
// 只在主会话上换模型时调用：那里换的是 yoyo 的模型，不是某一段对话的。
func (appHost *routeHost) adoptChatDefault(meta SessionMeta) {
	model := strings.TrimSpace(meta.Model)
	if appHost.app == nil || model == "" {
		return
	}
	r := appHost.app.connReg()
	if r == nil {
		appHost.app.Config.Model = model
		_ = appHost.app.SaveConfig()
		return
	}
	c, err := appHost.app.resolveChatConnection(meta)
	if err != nil || strings.TrimSpace(c.ID) == "" {
		appHost.app.Config.Model = model
		_ = appHost.app.SaveConfig()
		return
	}
	if c.DefaultModel == nil {
		c.DefaultModel = map[string]string{}
	}
	c.DefaultModel[connection.CapChat] = model
	if !slices.Contains(c.Models, model) {
		c.Models = append([]string{model}, c.Models...)
	}
	out, err := r.Upsert(c, "")
	if err != nil {
		return
	}
	if err := r.SetDefault(connection.CapChat, out.ID); err != nil {
		return
	}
	appHost.app.promoteChatDefault(out)
}

// compactOptsFor 是这条会话做检查点时的参数。路由的会话是一段长期对话，不是一件写代码的任务，摘要用对话的形状：
// 人先后提过什么、定下了什么、还有什么没了结。其余会话用默认的目标、文件、决定。
func (appHost *routeHost) compactOptsFor(routing bool) runtime.CompactOpts {
	if !routing {
		return runtime.CompactOpts{}
	}
	return runtime.CompactOpts{Profile: runtime.ConversationProfile()}
}

// intakeDesk 把这一轮桌面消息记成明确触发。已经落到同一条具体线程上的，告诉路由只能停止。
// 主会话上的新请求先列出最近工单，由路由判断是继续原目录，还是新开。人 @ 过的 agent 核对后记在触发上，并写进说明。
func (appHost *routeHost) intakeDesk(sessionID, turnID, text string) string {
	text = strings.TrimSpace(text)
	if appHost.app == nil || text == "" || strings.TrimSpace(turnID) == "" {
		return ""
	}
	appHost.app.heard(sessionID, text)
	rt := appHost.app.orchestrator()
	if rt == nil {
		return ""
	}
	id := deskTriggerID(sessionID, turnID)
	agents, agentNote := appHost.app.agentIntake(text)
	_, reached := rt.Receive(superagent.Trigger{
		ID: id, Source: "desk", Threads: []string{"desk:" + sessionID}, Primary: "desk:" + sessionID,
		Human: true, Addressed: true, Sender: "operator", Text: text, Channel: "desk", Agents: agents,
	})
	if len(reached) > 0 {
		return "这条消息已经交给工单 " + strings.Join(reached, ", ") + "。不要再接受。只有人明确要求停止时才用 task_stop。"
	}
	line := "这条桌面消息的触发编号是 " + id + "。task_route 和 task_split 的 trigger 不填就是这一条，不必把编号抄回去。先看最近的工单和它现在的阶段。同一件事或明显相关就用 task_route，action 用 continue，ticket 填那张工单，不要新开目录。都不相关才 accept。accept 要写完整 brief。continue 的 brief 看阶段：正在做就只写变化，在等回答就只写答案，停着就写下一步，上下文断了才写完整说明。人的原话不要原样送去，brief 留空会被拒绝。title 只在 accept 时写短名，continue 留空。只是聊天就忽略。不要改文件，也不要等工人做完。"
	if roster := appHost.app.taskRoster(rt); roster != "" {
		line += "\n最近工单：\n" + roster
	}
	if rules := enabledRuleLine(rt); rules != "" {
		line += " 推断接受时 rules 只能从这些编号里选：" + rules
	}
	if agentNote != "" {
		line += "\n" + agentNote
	}
	return line
}

// enabledRuleLine 把还启用的规则编号拼成一行。
func enabledRuleLine(rt *superagent.Runtime) string {
	if rt == nil {
		return ""
	}
	var ids []string
	for _, rule := range rt.View().Rules {
		if rule.Enabled && strings.TrimSpace(rule.ID) != "" {
			ids = append(ids, rule.ID)
		}
	}
	return strings.Join(ids, ", ")
}

// ruleParam 从一项路由参数里取出规则编号。字符串和数组都可以。
func ruleParam(raw any) []string {
	switch v := raw.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []string{strings.TrimSpace(v)}
	case []any:
		var out []string
		for _, item := range v {
			text, ok := item.(string)
			if ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
		return out
	default:
		return nil
	}
}

// routerExtrasFor 是主会话仅有的十一件工具。写记忆时拿 sessionID 这条会话里当事人最近写的话核对出处；
// 在这里开出的任务组有了结果时唤醒 sessionID。turnID 是这一轮的编号。
// task_route 和 task_split 没写 trigger 时，用 desk:sessionID:turnID 那条已经记下的桌面消息。
// sessionID 或 turnID 为空时不补，调用方必须自己带 trigger。
func (appHost *routeHost) routerExtrasFor(sessionID, turnID string) map[string]runtime.ExtraTool {
	return map[string]runtime.ExtraTool{
		"task_route":     appHost.app.routeTool(sessionID, turnID),
		"task_split":     appHost.app.splitTool(sessionID, turnID),
		"task_recommend": appHost.app.recommendTool(),
		"task_pick":      appHost.app.pickTool(),
		"task_read":      appHost.app.readTool(),
		"task_status":    appHost.app.statusTool(),
		"task_note":      appHost.app.noteTool(),
		"task_stop":      appHost.app.stopTool(),
		"memory_read":    appHost.app.memoryTool(),
		"memory_write":   appHost.app.memoryWriteTool(sessionID),
		"memory_forget":  appHost.app.memoryForgetTool(),
	}
}

// heardMax 是每条会话留几句当事人的话，heardRunes 是每句留多长。
const (
	heardMax   = 3
	heardRunes = 2000
)

// heard 记下当事人在 sessionID 里亲手写的一句话，只留最近 heardMax 句。
func (appHost *routeHost) heard(sessionID, text string) {
	if appHost.app == nil || sessionID == "" || strings.TrimSpace(text) == "" {
		return
	}
	if r := []rune(text); len(r) > heardRunes {
		text = string(r[:heardRunes])
	}
	appHost.app.wordsMu.Lock()
	defer appHost.app.wordsMu.Unlock()
	if appHost.app.words == nil {
		appHost.app.words = map[string][]string{}
	}
	lines := append(appHost.app.words[sessionID], text)
	if len(lines) > heardMax {
		lines = lines[len(lines)-heardMax:]
	}
	appHost.app.words[sessionID] = lines
}

// heardIn 是当事人在 sessionID 里最近写的几句话。
func (appHost *routeHost) heardIn(sessionID string) []string {
	if appHost.app == nil || sessionID == "" {
		return nil
	}
	appHost.app.wordsMu.Lock()
	defer appHost.app.wordsMu.Unlock()
	return append([]string(nil), appHost.app.words[sessionID]...)
}

// routeTool 接受、忽略、停止或挂接触发。一次可以有多项。
// sessionID 和 turnID 是正在跑的这一轮。某项没写 trigger 时，用这一轮的桌面消息。
func (appHost *routeHost) routeTool(sessionID, turnID string) runtime.ExtraTool {
	return routeExtra("task_route", "路由一条或多项触发。items 里每项有 action、ticket、title、brief、reason、rules、agent，trigger 不填就是这一轮这条桌面消息。action 取 accept、continue、ignore、stop、attach。同一件事用 continue 并填 ticket。brief 不能空，人的原话不会另送。accept 要写完整说明。continue 按工单阶段写：正在做只写变化，在等回答只写答案，停着写下一步，上下文断了才写完整说明。title 只在 accept 时作为短名。推断接受时 rules 是启用的规则编号。agent 是交给谁：accept 时用它开单，continue 时和工单现在的不同就改派。", map[string]any{
		"items": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"trigger": map[string]any{"type": "string", "description": "不填就是这一轮这条桌面消息。要处理别的触发时才填材料里给的编号。"},
					"action":  map[string]any{"type": "string", "enum": []string{"accept", "continue", "ignore", "stop", "attach"}},
					"ticket":  map[string]any{"type": "string"},
					"title":   map[string]any{"type": "string", "description": "只在 accept 时填写的短名。不要写成任务说明。"},
					"brief":   map[string]any{"type": "string", "description": "交给工人的交代。accept 写完整说明。continue 按阶段伸缩：正在做只写变化，在等回答只写答案，停着写下一步，上下文断了才写完整说明。不要把人的原话原样放进来。留空会被拒绝。"},
					"reason":  map[string]any{"type": "string"},
					"rules":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"agent":   map[string]any{"type": "string", "description": "交给哪个 agent 的编号。只能填人在这条消息里 @ 过的，或 yoyo；材料里说了默认 agent 或自动挑选时按材料来。留空按材料里的缺省。"},
				},
				"required": []string{"action"},
			},
		},
	}, false, func(args map[string]any) (string, error) {
		rt := appHost.app.orchestrator()
		if rt == nil {
			return "", fmt.Errorf("orchestrator unavailable")
		}
		raw, _ := json.Marshal(args["items"])
		var items []map[string]any
		if json.Unmarshal(raw, &items) != nil || len(items) == 0 {
			items = []map[string]any{args}
		}
		var b strings.Builder
		for _, item := range items {
			line, err := appHost.app.routeOne(rt, sessionID, turnID, item)
			if err != nil {
				fmt.Fprintf(&b, "%s\n", err.Error())
				continue
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return strings.TrimSpace(b.String()), nil
	})
}

// routeOne 执行一项路由。rt 是编排运行时，item 是这一项的参数。
// sessionID 和 turnID 是正在跑的这一轮。item 没写 trigger、而这一项又要落到一条触发上时，用它们对应的那条桌面消息。
func (appHost *routeHost) routeOne(rt *superagent.Runtime, sessionID, turnID string, item map[string]any) (string, error) {
	trigger := strParam(item, "trigger")
	action := strParam(item, "action")
	title := strParam(item, "title")
	reason := strParam(item, "reason")
	ticket := strParam(item, "ticket")
	if reason == "" {
		reason = title
	}
	brief := strings.TrimSpace(strParam(item, "brief"))
	agent := strParam(item, "agent")
	if routeNeedsTrigger(action, ticket) {
		var err error
		trigger, err = appHost.app.bindRouteTrigger(rt, sessionID, turnID, trigger)
		if err != nil {
			return "", err
		}
	}
	switch action {
	case "accept":
		if brief == "" {
			return "", errNeedsBrief
		}
		if ticket != "" {
			if line, err := appHost.app.switchAgent(rt, ticket, trigger, agent, brief); line != "" || err != nil {
				return line, err
			}
			if err := rt.Act("assign", ticket, trigger, brief, ""); err != nil {
				return "", err
			}
			return "attached " + trigger + " to " + ticket, nil
		}
		pick, pinned, err := appHost.routeTicketAgent(rt, trigger, agent)
		if err != nil {
			return "", err
		}
		rules := ruleParam(item["rules"])
		if err := rt.DecideBriefFor(trigger, "accept", title, brief, rules, pick, pinned); err != nil {
			return "", err
		}
		if pick != "" {
			return "accepted " + trigger + " for " + pick, nil
		}
		return "accepted " + trigger, nil
	case "continue", "attach":
		if ticket == "" {
			return "", fmt.Errorf("continue needs ticket")
		}
		if brief == "" {
			return "", errNeedsHandoff
		}
		if line, err := appHost.app.switchAgent(rt, ticket, trigger, agent, brief); line != "" || err != nil {
			return line, err
		}
		// 工人在等一个答案时，人的原话就是答案，路径和数值转述会走样。原话和交代一起送过去。
		kind := "assign"
		if waitsForAnswer(rt, ticket) {
			kind = "attach"
		}
		if err := rt.Act(kind, ticket, trigger, brief, ""); err != nil {
			return "", err
		}
		return "continued " + ticket, nil
	case "ignore":
		if err := rt.Decide(trigger, "ignore", reason); err != nil {
			return "", err
		}
		return "ignored " + trigger, nil
	case "stop":
		if ticket != "" {
			if err := rt.Act("stop", ticket, "", "", reason); err != nil {
				return "", err
			}
			return "stopped " + ticket, nil
		}
		if err := rt.Decide(trigger, "stop", reason); err != nil {
			return "", err
		}
		return "stopped " + trigger, nil
	default:
		return "", fmt.Errorf("bad action %s", action)
	}
}

// routeNeedsTrigger 在这一项要落到一条触发上时为真。
// action 是 stop 且 ticket 已经指到工单时，停的是工单，不看触发。
// 认不出的 action 为假，好让后面报 bad action，而不是先报缺 trigger。
func routeNeedsTrigger(action, ticket string) bool {
	switch action {
	case "accept", "continue", "attach", "ignore":
		return true
	case "stop":
		return strings.TrimSpace(ticket) == ""
	default:
		return false
	}
}

// bindRouteTrigger 定下这一项用哪条触发。rt 是编排运行时。given 是路由填的编号，非空就原样用它。
// given 为空时，用这一轮桌面消息 desk:sessionID:turnID。这条编号在 intakeDesk 时已经记下，模型不必再抄回来。
// sessionID 或 turnID 为空、这条触发不存在、或已经路由过时，返回路由能照着改的说明。
func (appHost *routeHost) bindRouteTrigger(rt *superagent.Runtime, sessionID, turnID, given string) (string, error) {
	if given = strings.TrimSpace(given); given != "" {
		return given, nil
	}
	id := deskTriggerID(sessionID, turnID)
	if id == "" {
		return "", fmt.Errorf("缺 trigger。trigger 要填这一轮材料里给的编号")
	}
	exists, settled := rt.TriggerState(id)
	if !exists {
		return "", fmt.Errorf("缺 trigger。这一轮没有待路由的桌面消息")
	}
	if settled {
		return "", fmt.Errorf("这条消息已经路由过了。要改就对那张工单用 task_route continue")
	}
	return id, nil
}

// deskTriggerID 是 sessionID 这一轮 turnID 的桌面触发编号，和 intakeDesk 收下消息时用的是同一个。
// sessionID 或 turnID 去掉空白后为空时返回空串，不拼出半条编号。
func deskTriggerID(sessionID, turnID string) string {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(turnID) == "" {
		return ""
	}
	return "desk:" + sessionID + ":" + turnID
}

// waitsForAnswer 在 ticketID 停在等人回答一个问题时为真。
func waitsForAnswer(rt *superagent.Runtime, ticketID string) bool {
	if rt == nil {
		return false
	}
	for _, row := range rt.View().Tickets {
		if row.ID == ticketID {
			return row.Stage != "ended" && row.Action == "answer"
		}
	}
	return false
}

// statusTool 列出最近的工单，包含已经停下或做完的。
func (appHost *routeHost) statusTool() runtime.ExtraTool {
	return routeExtra("task_status", "列出最近的工单，包含已经停下或做完的。没有参数。", map[string]any{}, true, func(map[string]any) (string, error) {
		rt := appHost.app.orchestrator()
		if rt == nil {
			return "", fmt.Errorf("orchestrator unavailable")
		}
		text := appHost.app.taskRoster(rt)
		if text == "" {
			return "没有工单", nil
		}
		return text, nil
	})
}

// taskRoster 把最近八张工单收成路由能对照的几行。新的在前。交给外部 agent 的写明是谁，任务组成员写明在哪一组、负责什么。
func (appHost *routeHost) taskRoster(rt *superagent.Runtime) string {
	if rt == nil {
		return ""
	}
	view := rt.View()
	groups := map[string]superagent.GroupRow{}
	for _, g := range view.Groups {
		groups[g.ID] = g
	}
	rows := append([]superagent.TicketRow(nil), view.Tickets...)
	sort.Slice(rows, func(i, j int) bool {
		return ticketNum(rows[i].ID) > ticketNum(rows[j].ID)
	})
	if len(rows) > 8 {
		rows = rows[:8]
	}
	var b strings.Builder
	for _, ticket := range rows {
		title := strings.TrimSpace(ticket.Title)
		if title == "" {
			title = "未命名"
		}
		fmt.Fprintf(&b, "%s %s %s\n", ticket.ID, ticketSituation(ticket), title)
		if ticket.Agent != "" && ticket.Agent != superagent.YoyoAgent {
			fmt.Fprintf(&b, "  agent %s（%s）\n", ticket.Agent, firstNonEmpty(appHost.app.buddyName(ticket.Agent), ticket.Agent))
		}
		if g, ok := groups[ticket.Group]; ok {
			b.WriteString(groupRosterLine(g, ticket))
		}
		if dir := strings.TrimSpace(ticket.Directory); dir != "" {
			fmt.Fprintf(&b, "  目录 %s\n", dir)
		}
		if ask := strings.TrimSpace(ticket.Attention); ask != "" {
			fmt.Fprintf(&b, "  在等回答 %s\n", clipBrief(ask, 160))
		}
		if summary := lastTicketSummary(ticket); summary != "" {
			fmt.Fprintf(&b, "  最近 %s\n", clipBrief(summary, 180))
		}
	}
	return strings.TrimSpace(b.String())
}

// groupRosterLine 是名单里任务组成员的那一行「任务组 grp-7（分工，1/3 做完） · 后端」，挂着的成员再加一行在等什么。
func groupRosterLine(g superagent.GroupRow, ticket superagent.TicketRow) string {
	line := fmt.Sprintf("  任务组 %s（%s，%d/%d 做完）", g.ID, groupModeWord(g.Mode), g.Done, g.Total)
	if role := strings.TrimSpace(ticket.Role); role != "" {
		line += " · " + role
	}
	line += "\n"
	switch ticket.Held {
	case superagent.HeldDeps:
		line += "  等 " + strings.Join(ticket.DependsOn, "、") + " 做完才开工\n"
	case superagent.HeldDepsFailed:
		line += "  前置没做成，挂着\n"
	}
	return line
}

// ticketSituation 用阶段告诉路由该写多长的交代。
func ticketSituation(ticket superagent.TicketRow) string {
	if ticket.Stage == "ended" {
		return ticketState(ticket)
	}
	switch ticket.Action {
	case "answer":
		return "在等回答"
	case "review":
		return "等你验收"
	case "blocked", "failed":
		return "卡住了"
	case "delivery":
		return "结果没送出"
	case "queued":
		return "还没开始"
	}
	switch ticket.Stage {
	case "working":
		return "正在做"
	case "idle":
		return "停着"
	case "person":
		return "在等人"
	default:
		return ticketState(ticket)
	}
}

// lastTicketSummary 取最近一次派工留给人看的那句。
func lastTicketSummary(ticket superagent.TicketRow) string {
	for i := len(ticket.Assignments) - 1; i >= 0; i-- {
		if text := strings.TrimSpace(ticket.Assignments[i].Summary); text != "" {
			return text
		}
	}
	return ""
}

func ticketNum(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "tkt-"))
	if err != nil {
		return 0
	}
	return n
}

func ticketState(ticket superagent.TicketRow) string {
	if ticket.Stage != "ended" {
		return "进行中"
	}
	switch ticket.Outcome {
	case "stopped":
		return "已打断"
	case "failed", "dropped":
		return "没做成"
	default:
		return "做完了"
	}
}

// noteTool 给工单记一条内部备注。
func (appHost *routeHost) noteTool() runtime.ExtraTool {
	return routeExtra("task_note", "给 ticket 记一条内部备注 text。这不会发给人。", map[string]any{
		"ticket": map[string]any{"type": "string"},
		"text":   map[string]any{"type": "string"},
	}, false, func(args map[string]any) (string, error) {
		rt := appHost.app.orchestrator()
		if rt == nil {
			return "", fmt.Errorf("orchestrator unavailable")
		}
		if err := rt.Act("note", strParam(args, "ticket"), "", strParam(args, "text"), ""); err != nil {
			return "", err
		}
		return "noted", nil
	})
}

// stopTool 停下或收掉一张工单，或者停掉整个任务组。mode 为 pause 时只停正在跑的这一轮；done 时人验收通过；其余结束工单。
func (appHost *routeHost) stopTool() runtime.ExtraTool {
	return routeExtra("task_stop", "停下或收掉 ticket。mode 取 pause：只停正在跑的这一轮，工单留着，人再说一句就接着做；done：工单在等验收，人说通过，记成做完了；stop 或不填：结束这张工单，记成已打断。人要停掉整个任务组时填 group、不填 ticket：没结束的成员都停下。reason 写给人看的原因。", map[string]any{
		"ticket": map[string]any{"type": "string"},
		"group":  map[string]any{"type": "string", "description": "要停掉的任务组编号。填了就停整组，ticket 和 mode 不看。"},
		"mode":   map[string]any{"type": "string", "enum": []string{"stop", "pause", "done"}},
		"reason": map[string]any{"type": "string"},
	}, false, func(args map[string]any) (string, error) {
		rt := appHost.app.orchestrator()
		if rt == nil {
			return "", fmt.Errorf("orchestrator unavailable")
		}
		if group := strParam(args, "group"); group != "" {
			if err := rt.Act("stopGroup", "", "", group, strParam(args, "reason")); err != nil {
				return "", groupActError(err, group, "")
			}
			return "stopped group " + group, nil
		}
		ticket := strParam(args, "ticket")
		switch strParam(args, "mode") {
		case "pause":
			if err := rt.Act("pause", ticket, "", "", ""); err != nil {
				if err.Error() == "notRunning" {
					return ticket + " 现在没有在跑，没有要停的这一轮。", nil
				}
				return "", err
			}
			return "paused " + ticket, nil
		case "done":
			if err := rt.Act("accept", ticket, "", "", strParam(args, "reason")); err != nil {
				if err.Error() == "notReview" {
					return ticket + " 现在不在等验收。还在做就等它报做完；要它改就用 task_route continue。", nil
				}
				return "", err
			}
			return "accepted " + ticket, nil
		}
		reason := strParam(args, "reason")
		if reason == "" {
			reason = "stopped"
		}
		if err := rt.Act("stop", ticket, "", "", reason); err != nil {
			return "", err
		}
		return "stopped", nil
	})
}

// memoryTool 按词查找记忆。每行是编号、种类、最近记下的日子和正文，忘掉或改口时用这个编号。过去的安排标出来。
func (appHost *routeHost) memoryTool() runtime.ExtraTool {
	return routeExtra("memory_read", "按 query 查找已经留下的记忆。每行是编号、种类、最近记下的日子和正文；已经过去的安排会标出来。", map[string]any{
		"query": map[string]any{"type": "string"},
	}, true, func(args map[string]any) (string, error) {
		if appHost.app.Memory == nil {
			return "没有记忆", nil
		}
		items := appHost.app.Memory.Search(strParam(args, "query"), memory.Kind(""), 8)
		if len(items) == 0 {
			return "没有匹配的记忆", nil
		}
		now := time.Now()
		var b strings.Builder
		for _, item := range items {
			past := ""
			if memory.Expired(item, now) {
				past = "（已经过去）"
			}
			fmt.Fprintf(&b, "%s %s %s %s%s\n", item.ID, item.Kind, memoryDay(item), item.Text, past)
		}
		return strings.TrimSpace(b.String()), nil
	})
}

// inferredSource 是路由记下、却不出自当事人原话的记忆的来源。界面上是「对话里记下」，工人看不到。
const inferredSource = "Inferred in chat"

// memoryWriteTool 把人说出的事实或偏好留下。改口时换掉旧的那一条。
// 正文大半出自当事人在这条会话里最近写的话时，来源记成本人确认，界面上就是「你说的」；
// 否则是路由的转述或推断，可能来自工人报告这类别处的内容，记成 inferredSource。
func (appHost *routeHost) memoryWriteTool(sessionID string) runtime.ExtraTool {
	return routeExtra("memory_write", "记下人说出的一条长期事实或偏好。kind 取 profile（关于这个人）、semantic（偏好和写法）或 project（在做的项目）。text 用人的原意写成一句；带日子的照原话写，「明天」「下周三」会换成日期。人改口时 replaces 填旧的那一条的编号。不记推断、一次性细节和密钥。", map[string]any{
		"kind":     map[string]any{"type": "string", "enum": []string{"profile", "semantic", "project"}},
		"text":     map[string]any{"type": "string"},
		"replaces": map[string]any{"type": "string", "description": "人改口时，被换掉的那条旧记忆的编号。"},
	}, false, func(args map[string]any) (string, error) {
		if appHost.app.Memory == nil {
			return "", fmt.Errorf("没有记忆库")
		}
		kind := memory.Kind(strParam(args, "kind"))
		switch kind {
		case memory.KindProfile, memory.KindSemantic, memory.KindProject:
		default:
			kind = memory.KindProfile
		}
		text := strParam(args, "text")
		source := "User confirmed in chat"
		if !memory.Grounded(text, appHost.app.heardIn(sessionID)) {
			source = inferredSource
		}
		origin := ""
		if sessionID != "" {
			origin = "session:" + sessionID
		}
		kept := appHost.app.Memory.Keep(memory.Item{Kind: kind, Text: text, Source: source, Origin: origin}, strParam(args, "replaces"))
		if kept.Err != nil {
			return "", kept.Err
		}
		appHost.app.noteMemoryWrite(sessionID, kept)
		if kept.Action != "refused" {
			appHost.app.touchPoi()
		}
		return memoryReceipt(kept), nil
	})
}

// memoryReceipt 告诉路由这一次写成了什么：新记下、已经记着、改了哪一句，以及可能被这一句推翻的旧记忆。
func memoryReceipt(kept memory.Kept) string {
	it := kept.Item
	var b strings.Builder
	switch {
	case kept.Action == "refused":
		return "没有记：正文是空的、像密钥，或者 replaces 指的编号不存在"
	case kept.Action == "same" || (kept.Action == "merged" && kept.Before == it.Text):
		b.WriteString("已经记着 " + it.ID + "：" + it.Text)
	case kept.Action == "merged" || kept.Action == "replaced":
		b.WriteString("改好了 " + it.ID + "：" + kept.Before + " → " + it.Text)
	default:
		b.WriteString("记下了 " + it.ID + "：" + it.Text)
	}
	if it.ValidUntil != "" {
		b.WriteString("（到 " + it.ValidUntil + " 为止，过了就当成过去的事）")
	}
	if it.Source == inferredSource {
		b.WriteString("\n这句不是人的原话，记成了你的推断，工人看不到。要记成人说的，就照人的原话写。")
	}
	if vague := memory.Vague(it.Text); len(vague) > 0 {
		b.WriteString("\n「" + strings.Join(vague, "」「") + "」换算不成日子。人说了具体哪天，就写具体哪天。")
	}
	if len(kept.Related) > 0 {
		b.WriteString("\n相近的旧记忆。新的一句要是推翻了其中一条，再调一次 memory_write，把 replaces 填成那一条的编号，或者用 memory_forget 忘掉它；说的是两件事就不用管：")
		for _, old := range kept.Related {
			b.WriteString("\n" + old.ID + " " + old.Text)
		}
	}
	return b.String()
}

// memoryForgetTool 按编号忘掉一条。本机清点每一轮都会重写，不从这里忘。
func (appHost *routeHost) memoryForgetTool() runtime.ExtraTool {
	return routeExtra("memory_forget", "按 id 忘掉一条记忆。id 来自 memory_read。本机清点出来的条目不能从这里忘。", map[string]any{
		"id": map[string]any{"type": "string"},
	}, false, func(args map[string]any) (string, error) {
		id := strParam(args, "id")
		if strings.HasPrefix(id, "machine:") {
			return "这是本机清点出来的，每一轮都会重写，不从这里忘", nil
		}
		if !appHost.app.MemoryForget(id) {
			return "", fmt.Errorf("没有编号为 %s 的记忆", id)
		}
		return "忘掉了 " + id, nil
	})
}

// routeExtra 组装一件路由工具。readOnly 为真时不要求独占。
func routeExtra(name, desc string, props map[string]any, readOnly bool, fn func(map[string]any) (string, error)) runtime.ExtraTool {
	return runtime.ExtraTool{
		ReadOnly:  readOnly,
		Exclusive: !readOnly,
		JSON: runtime.ToolJSON{Type: "function", Function: map[string]any{
			"name":        name,
			"description": desc,
			"parameters": map[string]any{
				"type":       "object",
				"properties": props,
			},
		}},
		Call: func(argsJSON string) runtime.ToolResult {
			var args map[string]any
			_ = json.Unmarshal([]byte(argsJSON), &args)
			text, err := fn(args)
			if err != nil {
				return runtime.ToolResult{Content: err.Error(), Err: err}
			}
			return runtime.ToolResult{Content: text}
		},
	}
}

// mountWorker 把工作区工具登记到这张工单的代理上。会话授权是 full，避免每条命令都问人。
func (appHost *routeHost) mountWorker(reg *agentloop.Registry, agent *agentloop.Agent, dir, ticketID string) (func() int, func(time.Duration)) {
	id := "ticket-" + ticketID
	if appHost.app != nil {
		appHost.app.applySessionAuth(id, capability.AuthFull)
	}
	home := ""
	var caps *capability.Broker
	if appHost.app != nil {
		caps = appHost.app.Caps
		if appHost.app.Home != nil {
			home = appHost.app.Home.Root
		}
	}
	var roots []string
	if appHost.app != nil {
		roots = appHost.app.namedWorkRoots(ticketID, home)
	}
	tools := &runtime.WorkspaceTools{Workspace: dir, Home: home, SessionID: id, Caps: caps, Roots: roots}
	// 落盘存储让超长的工具结果只留头尾，全文用 recall_context 取回。目录与 liveModel 里整形用的一致。
	tools.Spill = runtime.BindSpill(home, dir, id)
	if appHost.app != nil {
		// 工人说明要求 @skill 时先 load_skill；不接上技能，这个工具找不到任何技能。
		tools.Skills, tools.SkillDirs, tools.SkillMeta = runtime.MapSkills(appHost.app.collectSkills(""))
		tools.SkillAutoInvoke = runtime.NormalizeAutoInvoke(appHost.app.Config.Skills.AutoInvoke)
		tools.SkillCatalogBudget = appHost.app.Config.Skills.CatalogBudgetChars
	}
	return desk.MountWorkspace(reg, agent, tools)
}

// namedWorkRoots 从这张工单已经交给工人的说明里取出可写目录。家目录和过浅的路径不放进来。
// 任务组成员另加共享目录：它在执行根下，说明里写了也会被当成家目录里的路径挡掉。
func (appHost *routeHost) namedWorkRoots(ticketID, home string) []string {
	if appHost.app == nil {
		return nil
	}
	rt := appHost.app.orchestrator()
	if rt == nil {
		return nil
	}
	var b strings.Builder
	for _, text := range rt.TicketTexts(ticketID) {
		b.WriteString(text)
		b.WriteByte('\n')
	}
	roots := runtime.NamedRoots(b.String(), home)
	if shared, _ := rt.MemberDirs(ticketID); shared != "" && !slices.Contains(roots, shared) {
		roots = append(roots, shared)
	}
	return roots
}

// relayNotice 把一条通知写进指定的桌面会话。它不开始新的路由回合。
func (appHost *routeHost) relayNotice(sessionID, text string) {
	if appHost.app == nil || appHost.app.Traces == nil || strings.TrimSpace(sessionID) == "" || strings.TrimSpace(text) == "" {
		return
	}
	// 界面按 id 合并同一条助手消息。每条通知要有自己的 id，否则后一条会把前一条盖掉。
	now := time.Now().UTC()
	sum := sha256.Sum256([]byte(sessionID + "\n" + text + "\n" + now.Format(time.RFC3339Nano)))
	ev := trace.Event{
		TS:        now,
		Type:      trace.TypeAssistant,
		Source:    "notice",
		SessionID: sessionID,
		Payload:   map[string]any{"text": strings.TrimSpace(text), "id": "notice:" + sessionID + ":" + hex.EncodeToString(sum[:6])},
	}
	if err := appHost.app.Traces.AppendDurable(ev); err != nil {
		return
	}
	if appHost.app.Hub != nil {
		appHost.app.Hub.Publish(ev)
	}
}

// relayReport 把需要人看的报告写进正在看这张工单的桌面会话。
// 做完、失败、放下和打断会带上已经报过的阶段性进展，并写进记忆。会话写不进去时，记忆仍然留下。
// 同一段正文只写一次。后来跟上的会话优先，没有时才回到开工那一条。
// 外部 agent 做的工单在载荷里写上 agent 和名字；要先登录时加上 need；任务组成员写上 group 和 role。
func (appHost *routeHost) relayReport(ticketID, state, summary, question string) {
	if appHost.app == nil {
		return
	}
	// 进行中只留在任务页。主会话只收结束、终止，以及要人接手的报告。
	if strings.TrimSpace(question) == "" && state == "working" {
		return
	}
	text := strings.TrimSpace(summary)
	if q := strings.TrimSpace(question); q != "" && !strings.Contains(text, q) {
		if text != "" {
			text += "\n\n"
		}
		text += q
	}
	if taskEndedState(state) {
		if rt := appHost.app.orchestrator(); rt != nil {
			extra := strings.TrimSpace(rt.StagedProgress(ticketID))
			if extra != "" && !strings.Contains(text, extra) {
				if text != "" {
					text = extra + "\n" + text
				} else {
					text = extra
				}
			}
		}
		appHost.app.rememberTask(ticketID, state, text)
	}
	if appHost.app.Traces == nil || text == "" {
		return
	}
	rt := appHost.app.orchestrator()
	if rt == nil {
		return
	}
	// 交给人的最后一步：报告后面接上价格、截止和要打开的页面，主会话的交接卡和 IM 主通道读到的是同一段。
	finish := rt.TicketFinish(ticketID)
	if finish != nil && strings.TrimSpace(question) != "" {
		text = finishText(text, finish)
	} else {
		finish = nil
	}
	sids := rt.DeskAudiences(ticketID)
	if len(sids) == 0 {
		// GitHub、飞书、邮件来的工单没有跟着的桌面会话。要人看的报告仍然回到主会话，不然只能去任务页翻。
		if meta, ok := appHost.app.savedMain(); ok && meta.ID != "" {
			sids = []string{meta.ID}
		}
	}
	if len(sids) == 0 {
		return
	}
	sum := sha256.Sum256([]byte(ticketID + "\n" + state + "\n" + text))
	id := "handoff:" + ticketID + ":" + hex.EncodeToString(sum[:8])
	kind := "handoff"
	if strings.TrimSpace(question) == "" && (state == "ready" || state == "waiting" || state == "stopped") {
		kind = "status"
	}
	appHost.app.imTicket(ticketID, state, text, question, id)
	extra := map[string]any{}
	if agent, ok := rt.TicketAgent(ticketID); ok && agent != superagent.YoyoAgent {
		extra["agent"] = agent
		extra["agentName"] = firstNonEmpty(appHost.app.buddyName(agent), agent)
	}
	if finish != nil {
		extra["finish"] = finishPayload(finish)
	}
	if need := rt.TicketNeed(ticketID); need != "" {
		extra["need"] = need
	}
	if group, role := rt.TicketGroup(ticketID); group != "" {
		extra["group"] = group
		if role != "" {
			extra["role"] = role
		}
	}
	if files := handoffFiles(rt.TicketDirectory(ticketID), rt.WrittenFiles(ticketID)); len(files) > 0 {
		extra["files"] = files
	}
	for _, sid := range sids {
		if sid == "" || appHost.app.traceHasID(sid, id) {
			continue
		}
		payload := map[string]any{
			"text": text, "id": id, "kind": kind, "ticket": ticketID, "state": state,
		}
		for k, v := range extra {
			payload[k] = v
		}
		ev := trace.Event{
			Type:      trace.TypeAssistant,
			Source:    "worker",
			SessionID: sid,
			Payload:   payload,
		}
		if err := appHost.app.Traces.AppendDurable(ev); err != nil {
			continue
		}
		if appHost.app.Hub != nil {
			appHost.app.Hub.Publish(ev)
		}
	}
}

// handoffAsk 从还等人的工单上取出最后一段该给人看的报告。没有正文时不算。
func handoffAsk(row superagent.TicketRow) (state, summary, question string, ok bool) {
	if !row.Person || row.Stage == "ended" {
		return "", "", "", false
	}
	var line superagent.ReportLine
	found := false
	for _, asg := range row.Assignments {
		for _, ln := range asg.Lines {
			line = ln
			found = true
		}
	}
	state = row.Action
	if found {
		summary = line.Summary
		question = line.Question
		if line.State != "" {
			state = line.State
		}
	}
	if strings.TrimSpace(question) == "" {
		question = row.Attention
	}
	if strings.TrimSpace(summary) == "" && strings.TrimSpace(question) == "" {
		return "", "", "", false
	}
	if state == "" {
		state = "blocked"
	}
	return state, summary, question, true
}

// handoffFiles 把工人写过的路径收成主会话能打开的成品。相对路径按工单目录补全，只留已经落在磁盘上的文件。
// 工单自己的目录里，即使用命令写出来、工具结果没报路径，也一并带上。别的目录只认工具点名并且确实存在的文件。
func handoffFiles(dir string, claimed []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		out = append(out, path)
	}
	for _, path := range claimed {
		add(existingDeliverable(dir, path))
	}
	if ticketFolder(dir) {
		for _, path := range folderDeliverables(dir) {
			add(path)
		}
	}
	return keyDeliverables(out)
}

// existingDeliverable 把 path 收成已经存在的普通文件。相对路径接到 dir 上。认不出或还没写出来时为空串。
func existingDeliverable(dir, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || strings.ContainsAny(path, "\r\n") {
		return ""
	}
	abs := path
	if !filepath.IsAbs(path) {
		if strings.TrimSpace(dir) == "" {
			return ""
		}
		abs = filepath.Join(dir, path)
	}
	abs = filepath.Clean(abs)
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return abs
}

// ticketFolder 在 dir 是某张工单自己的工作目录时为真。人点名的项目目录不是，避免把整个仓库扫进汇报。
func ticketFolder(dir string) bool {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "" || dir == "." {
		return false
	}
	return strings.EqualFold(filepath.Base(filepath.Dir(dir)), "tickets")
}

// folderDeliverables 列出工单目录里能交给人的成品。截图目录、依赖和点开头的目录不进去。
func folderDeliverables(dir string) []string {
	var out []string
	type item struct {
		path  string
		depth int
	}
	queue := []item{{path: dir}}
	seen := 0
	for len(queue) > 0 && len(out) < 32 && seen < 200 {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur.path)
		if err != nil {
			continue
		}
		var dirs []string
		for _, ent := range entries {
			seen++
			name := ent.Name()
			path := filepath.Join(cur.path, name)
			if ent.IsDir() {
				if cur.depth >= 3 || skipDeliverableFolder(name) {
					continue
				}
				dirs = append(dirs, path)
				continue
			}
			info, err := ent.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			if keptDeliverable(path) && !skippedDeliverable(path) {
				out = append(out, path)
			}
		}
		for _, path := range dirs {
			queue = append(queue, item{path: path, depth: cur.depth + 1})
		}
	}
	return out
}

func skipDeliverableFolder(name string) bool {
	switch strings.ToLower(name) {
	case "qa", "node_modules", "assets", ".git":
		return true
	default:
		return strings.HasPrefix(name, ".")
	}
}

// keyDeliverables 从工人写过的路径里留下能打开的成品。qa 截图、assets 和依赖不算。网页和文稿排在前面，最多 6 个。
func keyDeliverables(paths []string) []string {
	var pages, docs, rest []string
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" || skippedDeliverable(path) || !keptDeliverable(path) {
			continue
		}
		switch {
		case deliverableKind(path, ".html", ".htm", ".xhtml"):
			pages = append(pages, path)
		case deliverableKind(path, ".md", ".markdown", ".txt", ".pdf", ".docx"):
			docs = append(docs, path)
		default:
			rest = append(rest, path)
		}
	}
	out := uniqueDeliverables(append(append(pages, docs...), rest...))
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

// deliverableKey 把路径写成可比较的形式：斜杠统一、去掉开头的 ./、不分大小写。
func deliverableKey(path string) string {
	slash := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(path), "\\", "/"))
	return strings.TrimPrefix(slash, "./")
}

// sameDeliverable 在两个写法指向同一个文件时为真：完全相同，或较短的那个是较长路径结尾的那一段。
func sameDeliverable(a, b string) bool {
	if a == b {
		return true
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}
	return strings.HasSuffix(long, "/"+short)
}

// uniqueDeliverables 把指向同一个文件的相对路径、绝对路径收成一个，留更完整的写法，顺序不变。
func uniqueDeliverables(paths []string) []string {
	out := make([]string, 0, len(paths))
	keys := make([]string, 0, len(paths))
	for _, path := range paths {
		key := deliverableKey(path)
		at := -1
		for i, have := range keys {
			if sameDeliverable(have, key) {
				at = i
				break
			}
		}
		switch {
		case at < 0:
			out = append(out, path)
			keys = append(keys, key)
		case len(key) > len(keys[at]):
			out[at] = path
			keys[at] = key
		}
	}
	return out
}

func keptDeliverable(path string) bool {
	return deliverableKind(path, ".html", ".htm", ".xhtml", ".md", ".markdown", ".txt", ".pdf", ".docx", ".pptx", ".xlsx", ".csv")
}

func deliverableKind(path string, exts ...string) bool {
	low := strings.ToLower(path)
	for _, ext := range exts {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return false
}

func skippedDeliverable(path string) bool {
	slash := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	for _, dir := range []string{"/qa/", "/node_modules/", "/assets/", "/.git/"} {
		if strings.Contains(slash, dir) {
			return true
		}
	}
	return false
}

// taskEndedState 在这份结果该留下记忆时为真。卡住和普通进度都不算结束。
func taskEndedState(state string) bool {
	switch state {
	case "ready", "failed", "dropped", "stopped":
		return true
	default:
		return false
	}
}

// rememberTask 把工单的结果写成一条情景。同一张工单再写一次会换掉原来的。
func (appHost *routeHost) rememberTask(ticketID, state, text string) {
	if appHost.app == nil || appHost.app.Memory == nil || strings.TrimSpace(ticketID) == "" {
		return
	}
	label := ticketID
	if rt := appHost.app.orchestrator(); rt != nil {
		if name := rt.TicketLabel(ticketID); name != "" {
			label = name
		}
	}
	line := label
	body := strings.TrimSpace(text)
	if body != "" && body != label {
		line = label + "：" + body
	}
	switch state {
	case "failed":
		line = "没做成。" + line
	case "dropped":
		line = "放下了。" + line
	case "stopped":
		line = "停下了。" + line
	}
	appHost.app.Memory.Write(memory.Item{
		ID:     "task:" + ticketID,
		Kind:   memory.KindEpisodic,
		Text:   clipTaskMemory(line),
		Source: "worker",
		Origin: "ticket:" + ticketID,
		State:  state,
	})
}

// clipTaskMemory 把记忆收成最多四百个字。
func clipTaskMemory(text string) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) > 400 {
		return string(r[:400])
	}
	return string(r)
}

// connectorTriggers 把邮件和日历收成推断触发。没有真实正文的占位行不收。
func (appHost *routeHost) connectorTriggers() []superagent.Trigger {
	if appHost.app == nil || appHost.app.Connectors == nil {
		return nil
	}
	var out []superagent.Trigger
	for _, acct := range appHost.app.Connectors.List() {
		if acct.Kind != connector.KindMail && acct.Kind != connector.KindCalendar {
			continue
		}
		rows, err := appHost.app.Connectors.Read(acct.ID, "")
		if err != nil {
			continue
		}
		n := 0
		for _, row := range rows {
			if n >= 8 || strings.Contains(row["note"], "no live token") {
				continue
			}
			itemID := strings.TrimSpace(row["id"])
			subject := strings.TrimSpace(row["subject"])
			if subject == "" {
				subject = strings.TrimSpace(row["title"])
			}
			body := strings.TrimSpace(row["body"])
			if itemID == "" || (subject == "" && body == "") {
				continue
			}
			// 带工单标记的回信交回那张工单，不再当成新邮件评估。见 mail_alias.go。
			if acct.Kind == connector.KindMail && appHost.app.mailReply(acct, row, itemID, subject, body) {
				continue
			}
			text := subject
			if body != "" {
				if text != "" {
					text += "\n"
				}
				text += body
			}
			source := string(acct.Kind)
			thread := source + ":" + acct.ID
			due := strings.TrimSpace(row["start"])
			if due == "" {
				due = strings.TrimSpace(row["due"])
			}
			out = append(out, superagent.Trigger{
				ID: source + ":" + acct.ID + ":" + itemID, Source: source,
				Threads: []string{thread}, Primary: thread, Human: true,
				Addressed: strings.Contains(text, "@"), Sender: acct.Label, Text: text, Channel: source, Due: due,
			})
			n++
		}
	}
	return out
}

// orchestratorPrepare 在执行根里跑准备命令。env 原样追加，调用方不要放进钥匙。
func orchestratorPrepare(root string) func(ctx context.Context, work, command string, env map[string]string) (string, error) {
	return func(ctx context.Context, work, command string, env map[string]string) (string, error) {
		command = strings.TrimSpace(command)
		if command == "" {
			return "", nil
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		var cmd *exec.Cmd
		if goruntime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", command)
		} else {
			cmd = exec.CommandContext(ctx, "sh", "-c", command)
		}
		if strings.TrimSpace(work) == "" {
			work = root
		}
		if work != "" {
			cmd.Dir = work
		}
		cmd.Env = os.Environ()
		for key, value := range env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		out, err := cmd.CombinedOutput()
		text := string(out)
		if len(text) > 8000 {
			text = text[:8000]
		}
		return text, err
	}
}
