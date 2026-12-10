// memory_select.go 让简报在叫写作模型之前，用已经配置的对话模型选记忆编号。
// 选不中、超时或编号不在材料里，就退回原来的词法材料。空列表不再把记忆写进这封简报。
// 暂定意图只放进这一次的材料，不写入 memory.json。

package app

import (
	"context"
	"sort"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
	"github.com/Shenchangxin/yoyo/internal/memory"
)

const briefSelectPrompt = `你在决定这封简报要不要用已经记下的记忆。只输出一个 JSON 对象：{"intent":"一句暂定意图","ids":["编号"]}。
ids 里的编号必须来自下面的列表。最近的对话和这一档要办的事优先于记下的句子；两边冲突时不要选旧的那条。没有该用的就输出 {"intent":"","ids":[]}。不要编造编号。这次判断不要写成新的事实。`

// selectBrief 用当前模型在这封简报的记忆候选里点编号。失败时 ok 为假，调用方保持原来的材料。
func (appHost *deskHost) selectBrief(ctx context.Context, material *briefMaterial) (memory.Selection, bool) {
	if appHost == nil || appHost.app == nil || material == nil || len(material.refs) == 0 {
		return memory.Selection{}, false
	}
	var ids []string
	var lines []string
	for _, ref := range material.refs {
		if ref.Kind != "memory" || strings.TrimSpace(ref.Target) == "" {
			continue
		}
		ids = append(ids, ref.Target)
		lines = append(lines, ref.Target+" "+ref.Label)
	}
	if len(ids) == 0 {
		return memory.Selection{}, false
	}
	sort.Strings(lines)
	out, err := liveModel{app: appHost.app}.Complete(ctx, agentloop.Request{
		Messages: []agentloop.Message{
			{Role: "system", Text: briefSelectPrompt},
			{Role: "user", Text: strings.Join(lines, "\n")},
		},
		MaxTokens:   200,
		Temperature: 0.2,
	})
	if err != nil {
		return memory.Selection{}, false
	}
	return memory.ParseSelection(out.Text, ids)
}

// applyBriefSelection 只留下这次选中的记忆行，并收窄后面能引用的编号。
// 空列表拿掉全部记忆行。没选中的编号不再算材料，简报引用它时会被丢掉。
func applyBriefSelection(packet string, material *briefMaterial, sel memory.Selection) (string, map[string]BriefRef) {
	chosen := map[string]bool{}
	for _, id := range sel.IDs {
		chosen[id] = true
	}
	refs := map[string]BriefRef{}
	if material != nil {
		for id, ref := range material.refs {
			if ref.Kind == "memory" && !chosen[ref.Target] {
				continue
			}
			refs[id] = ref
		}
	}
	var b strings.Builder
	for _, line := range strings.Split(packet, "\n") {
		if id, ok := memoryLineID(line); ok {
			ref, known := refs[id]
			if !known || ref.Kind != "memory" {
				continue
			}
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	if len(sel.IDs) > 0 {
		b.WriteString("\n这一轮准备用到的记忆：" + strings.Join(sel.IDs, " "))
		if sel.Intent != "" {
			b.WriteString("\n暂定：" + sel.Intent)
		}
	}
	return b.String(), refs
}

// memoryLineID 在这一行是记忆材料时返回方括号里的编号。
func memoryLineID(line string) (string, bool) {
	trim := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trim, "偏好 "), strings.HasPrefix(trim, "本人说过 "), strings.HasPrefix(trim, "记下的档案 "), strings.HasPrefix(trim, "记下的项目 "), strings.HasPrefix(trim, "经历 "):
	default:
		return "", false
	}
	i := strings.Index(trim, "[")
	j := strings.Index(trim, "]")
	if i < 0 || j <= i {
		return "", false
	}
	return trim[i+1 : j], true
}

// briefRefsGrounded 在每张卡引用的编号都来自这次材料时为真。编出来的编号算这封简报没通过。
func briefRefsGrounded(cards []BriefCard, known map[string]BriefRef) bool {
	for _, card := range cards {
		for _, ref := range card.Refs {
			id := strings.Trim(strings.TrimSpace(ref.ID), "[]")
			if _, ok := known[id]; !ok {
				return false
			}
		}
	}
	return true
}

// withoutMemoryLines 拿掉材料里的记忆行。工单、日程和本机感知留着。
func withoutMemoryLines(packet string) string {
	var b strings.Builder
	for _, line := range strings.Split(packet, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "偏好 ") || strings.HasPrefix(trim, "本人说过 ") || strings.HasPrefix(trim, "记下的档案 ") || strings.HasPrefix(trim, "记下的项目 ") || strings.HasPrefix(trim, "经历 ") {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return b.String()
}
