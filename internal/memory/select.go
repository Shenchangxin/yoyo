// select.go 解析简报和偶像先开口的选择结果。
// 编号必须来自这一轮给过的列表。意图不入库。

package memory

import (
	"encoding/json"
	"strings"
)

// Selection 是一次选择：一句暂定意图，和若干记忆编号。空列表是合法的。
type Selection struct {
	Intent string
	IDs    []string
}

// ParseSelection 读模型输出的 JSON。没有 ids 字段、或编号不在 allowed 里，ok 为假。
func ParseSelection(raw string, allowed []string) (Selection, bool) {
	bodyText := extractObject(raw)
	var body struct {
		Intent string    `json:"intent"`
		IDs    *[]string `json:"ids"`
	}
	if json.Unmarshal([]byte(bodyText), &body) != nil || body.IDs == nil {
		return Selection{}, false
	}
	okID := map[string]bool{}
	for _, id := range allowed {
		if id != "" {
			okID[id] = true
		}
	}
	out := make([]string, 0, len(*body.IDs))
	seen := map[string]bool{}
	for _, id := range *body.IDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if !okID[id] {
			return Selection{}, false
		}
		seen[id] = true
		out = append(out, id)
	}
	return Selection{Intent: strings.TrimSpace(body.Intent), IDs: out}, true
}

func extractObject(raw string) string {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return raw
	}
	return raw[start : end+1]
}
