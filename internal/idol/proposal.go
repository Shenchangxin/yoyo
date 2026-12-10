// proposal.go 把偶像的后台抽取收成提案。人点头之后才进入可召回的记忆。
// 同一句拒绝过就不再问。同一段对话重复巩固不另起一条相反的提案。

package idol

import (
	"strings"
	"time"
)

// addProposals 把这一轮抽出的句子收成待确认的提案，不改 Memories。
func (st *State) addProposals(idol Idol, written []newMemory, shown []Memory, now time.Time) []Proposal {
	var added []Proposal
	for n, w := range written {
		if n >= maxNewMemories {
			break
		}
		text := strings.TrimSpace(w.Text)
		if text == "" || strings.EqualFold(text, "NONE") || fleetingMood(text) {
			continue
		}
		if r := []rune(text); len(r) > maxMemoryLength {
			text = string(r[:maxMemoryLength])
		}
		if st.proposalClosed(text) {
			continue
		}
		var supers []string
		for _, k := range w.Supersedes {
			if k < 1 || k > len(shown) {
				continue
			}
			supers = append(supers, shown[k-1].ID)
		}
		if st.replacePending(idol.ID, text, supers) {
			continue
		}
		p := Proposal{
			ID: newID(), Text: text, IdolID: idol.ID, Supersedes: supers,
			Scope: strings.TrimSpace(w.Scope), From: strings.TrimSpace(w.From), Until: strings.TrimSpace(w.Until),
			At: now, Status: "pending", Source: "对话",
		}
		st.Proposals = append(st.Proposals, p)
		added = append(added, p)
	}
	return added
}

func (st *State) proposalClosed(text string) bool {
	for _, p := range st.Proposals {
		if p.Text == text && (p.Status == "pending" || p.Status == "refused") {
			return true
		}
	}
	return false
}

// replacePending 在已有提案要取代同一条旧记忆时，只更新那一条，不另起相反的一句。
func (st *State) replacePending(idolID, text string, supers []string) bool {
	if len(supers) == 0 {
		return false
	}
	for i := range st.Proposals {
		p := &st.Proposals[i]
		if p.IdolID != idolID || p.Status != "pending" || !overlapIDs(p.Supersedes, supers) {
			continue
		}
		p.Text = text
		p.Supersedes = supers
		return true
	}
	return false
}

func overlapIDs(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x != "" && x == y {
				return true
			}
		}
	}
	return false
}

func fleetingMood(text string) bool {
	t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "用户"))
	switch t {
	case "今天很累", "很累", "累了", "困了", "饿了", "无聊", "今天心情不好", "心情不好":
		return true
	default:
		return false
	}
}

// acceptProposal 把待确认的提案写进记忆，并按编号取代它点名的旧记忆。
func (st *State) acceptProposal(id string, now time.Time) (Memory, bool) {
	i := proposalAt(st.Proposals, id)
	if i < 0 || st.Proposals[i].Status != "pending" {
		return Memory{}, false
	}
	p := st.Proposals[i]
	idol, _ := st.idol(p.IdolID)
	m := Memory{
		ID: newID(), Text: p.Text, SourceIdol: p.IdolID, CircleID: idol.CircleID, At: now,
		Scope: p.Scope, From: p.From, Until: p.Until,
	}
	st.Memories = append(st.Memories, m)
	for _, old := range p.Supersedes {
		for j := range st.Memories {
			if st.Memories[j].ID == old && st.Memories[j].SupersededBy == "" && st.Memories[j].ID != m.ID {
				st.Memories[j].SupersededBy = m.ID
			}
		}
	}
	st.Proposals[i].Status = "accepted"
	return m, true
}

// refuseProposal 拒绝一条提案。同一句以后不再问。
func (st *State) refuseProposal(id string) bool {
	i := proposalAt(st.Proposals, id)
	if i < 0 || st.Proposals[i].Status != "pending" {
		return false
	}
	st.Proposals[i].Status = "refused"
	return true
}

func proposalAt(list []Proposal, id string) int {
	id = strings.TrimSpace(id)
	for i := range list {
		if list[i].ID == id {
			return i
		}
	}
	return -1
}

// ProposalsFor 返回这位偶像还等着确认的提案。
func (st State) ProposalsFor(idolID string) []Proposal {
	var out []Proposal
	for _, p := range st.Proposals {
		if p.Status != "pending" {
			continue
		}
		if idolID != "" && p.IdolID != idolID {
			continue
		}
		out = append(out, p)
	}
	return out
}
