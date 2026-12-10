// choose.go 在她先开口之前选记忆编号。模型就是这一轮已经在用的对话模型。
// 失败或编号不在候选里时，退回词法召回。空列表表示这一轮不带记忆。

package idol

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Shenchangxin/yoyo/internal/memory"
)

const selectInstructions = `你在决定她先开口时要不要提起已经记下的事。只输出 JSON：{"intent":"一句暂定意图","ids":["编号"]}。
先看边界和承诺，再看偏好。当前这句话和最近的对话优先于候选；两边冲突时不要选旧的那条。ids 必须来自候选。没有该提的就输出 {"intent":"","ids":[]}。不要编造编号。意图不要写成新的事实。当天的累和心情不要选。`

func (e *Engine) chooseMemories(ctx context.Context, query string, mems []Memory) ([]Memory, bool) {
	if e == nil || e.Brain == nil || len(mems) == 0 {
		return nil, false
	}
	var ids []string
	var b strings.Builder
	b.WriteString("当前：\n")
	b.WriteString(strings.TrimSpace(query))
	b.WriteString("\n\n候选：\n")
	for _, m := range mems {
		if m.ID == "" {
			continue
		}
		ids = append(ids, m.ID)
		fmt.Fprintf(&b, "%s %s\n", m.ID, m.Text)
	}
	if len(ids) == 0 {
		return nil, false
	}
	raw, err := e.Brain.Chat(ctx, "select", "", []Msg{
		{Role: "system", Content: selectInstructions},
		{Role: "user", Content: b.String()},
	})
	if err != nil {
		return nil, false
	}
	sel, ok := memory.ParseSelection(raw, ids)
	if !ok {
		return nil, false
	}
	if len(sel.IDs) == 0 {
		return nil, true
	}
	by := map[string]Memory{}
	for _, m := range mems {
		by[m.ID] = m
	}
	var out []Memory
	for _, id := range sel.IDs {
		if m, ok := by[id]; ok {
			out = append(out, m)
		}
	}
	return out, true
}

// AcceptProposal 把一条待确认的提案写进记忆。
func (e *Engine) AcceptProposal(id string, now time.Time) (Memory, error) {
	if e == nil || e.Store == nil {
		return Memory{}, errf("no store")
	}
	if now.IsZero() {
		now = time.Now()
	}
	var got Memory
	err := e.Store.Update(func(st *State) error {
		m, ok := st.acceptProposal(id, now)
		if !ok {
			return errf("proposal not pending")
		}
		got = m
		return nil
	})
	return got, err
}

// RefuseProposal 拒绝一条提案，同一句不再问。
func (e *Engine) RefuseProposal(id string) error {
	if e == nil || e.Store == nil {
		return errf("no store")
	}
	return e.Store.Update(func(st *State) error {
		if !st.refuseProposal(id) {
			return errf("proposal not pending")
		}
		return nil
	})
}
