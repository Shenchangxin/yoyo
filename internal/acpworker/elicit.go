// elicit.go 把 ACP 表单提问收成 AskDeck 卡片，等人选完再按 schema 交回 content。
// 跳过回 decline，整轮取消回 cancel。不自动选第一项，也不走 Approve。

package acpworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/acp"
)

// elicitField 是表单里的一项。
type elicitField struct {
	Name    string
	Title   string
	Kind    string
	Options []elicitOption
	Multi   bool
}

// elicitOption 是单选或多选的一项。ID 是交回 agent 的值。
type elicitOption struct {
	ID    string
	Label string
}

// onElicit 处理 elicitation/create。表单问人；问不成或跳过则 decline。
func (w *Worker) onElicit(ctx context.Context, req acp.ElicitationRequest) (acp.ElicitationResponse, error) {
	w.holding.Add(1)
	defer w.holding.Add(-1)
	w.touchHeard()
	fields, ok := elicitFields(req.RequestedSchema)
	if !ok {
		return acp.ElicitationResponse{Action: acp.ElicitDecline}, nil
	}
	label := strings.TrimSpace(req.Message)
	if label == "" {
		label = "选一项"
	}
	stop := w.waitNote(label)
	answer := ""
	var err error
	if w.cfg.Ask != nil {
		answer, err = w.cfg.Ask(ctx, elicitForm(req.Message, fields))
	}
	stop()
	if ctx.Err() != nil {
		return acp.ElicitationResponse{Action: acp.ElicitCancel}, nil
	}
	if err != nil || skippedAsk(answer) {
		return acp.ElicitationResponse{Action: acp.ElicitDecline}, nil
	}
	content, ok := elicitContent(answer, fields)
	if !ok {
		return acp.ElicitationResponse{Action: acp.ElicitDecline}, nil
	}
	return acp.ElicitationResponse{Action: acp.ElicitAccept, Content: content}, nil
}

// elicitFields 按 schema 里的属性顺序取出能问的项。像密钥的字段整张表都不问。
func elicitFields(schema json.RawMessage) ([]elicitField, bool) {
	if len(schema) == 0 {
		return nil, false
	}
	var head struct {
		Type       string          `json:"type"`
		Properties json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(schema, &head) != nil || len(head.Properties) == 0 {
		return nil, false
	}
	if head.Type != "" && head.Type != "object" {
		return nil, false
	}
	props, err := orderedObjects(head.Properties)
	if err != nil || len(props) == 0 {
		return nil, false
	}
	var fields []elicitField
	for _, prop := range props {
		if strings.HasSuffix(prop.Name, "_custom") {
			continue
		}
		if secretField(prop.Name) {
			return nil, false
		}
		field, ok := fieldOf(prop.Name, prop.Raw)
		if !ok {
			return nil, false
		}
		fields = append(fields, field)
	}
	return fields, len(fields) > 0
}

// namedRaw 是按原文顺序留下的一个属性。
type namedRaw struct {
	Name string
	Raw  json.RawMessage
}

// orderedObjects 按 JSON 对象的书写顺序取出键。
func orderedObjects(raw json.RawMessage) ([]namedRaw, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("properties is not an object")
	}
	var out []namedRaw
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, _ := key.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		out = append(out, namedRaw{Name: name, Raw: value})
	}
	return out, nil
}

// fieldOf 把一项 schema 收成单选、多选、是否或自由输入。
func fieldOf(name string, raw json.RawMessage) (elicitField, bool) {
	var prop struct {
		Type        string          `json:"type"`
		Title       string          `json:"title"`
		Description string          `json:"description"`
		Enum        []any           `json:"enum"`
		OneOf       json.RawMessage `json:"oneOf"`
		AnyOf       json.RawMessage `json:"anyOf"`
		Items       json.RawMessage `json:"items"`
	}
	if json.Unmarshal(raw, &prop) != nil {
		return elicitField{}, false
	}
	title := strings.TrimSpace(prop.Title)
	if title == "" {
		title = strings.TrimSpace(prop.Description)
	}
	if title == "" {
		title = name
	}
	field := elicitField{Name: name, Title: title, Kind: prop.Type}
	switch prop.Type {
	case "boolean":
		field.Kind = "boolean"
		field.Options = []elicitOption{{ID: "true", Label: "Yes"}, {ID: "false", Label: "No"}}
		return field, true
	case "array":
		field.Multi = true
		field.Options = optionsOf(prop.Items)
		return field, len(field.Options) > 0
	case "number", "integer", "string", "":
		field.Options = optionsFrom(prop.Enum, prop.OneOf, prop.AnyOf)
		if field.Kind == "" {
			field.Kind = "string"
		}
		return field, true
	default:
		return elicitField{}, false
	}
}

// optionsOf 从 items 里取出多选的选项。
func optionsOf(items json.RawMessage) []elicitOption {
	if len(items) == 0 {
		return nil
	}
	var prop struct {
		Enum  []any           `json:"enum"`
		OneOf json.RawMessage `json:"oneOf"`
		AnyOf json.RawMessage `json:"anyOf"`
	}
	if json.Unmarshal(items, &prop) != nil {
		return nil
	}
	return optionsFrom(prop.Enum, prop.OneOf, prop.AnyOf)
}

// optionsFrom 把 enum、oneOf、anyOf 收成选项。
func optionsFrom(enum []any, oneOf, anyOf json.RawMessage) []elicitOption {
	if opts := constOptions(oneOf); len(opts) > 0 {
		return opts
	}
	if opts := constOptions(anyOf); len(opts) > 0 {
		return opts
	}
	var out []elicitOption
	for _, item := range enum {
		id := strings.TrimSpace(stringify(item))
		if id == "" {
			continue
		}
		out = append(out, elicitOption{ID: id, Label: id})
	}
	return out
}

// constOptions 读 [{const,title}]。
func constOptions(raw json.RawMessage) []elicitOption {
	if len(raw) == 0 {
		return nil
	}
	var items []struct {
		Const any    `json:"const"`
		Title string `json:"title"`
	}
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []elicitOption
	for _, item := range items {
		id := strings.TrimSpace(stringify(item.Const))
		if id == "" {
			continue
		}
		label := strings.TrimSpace(item.Title)
		if label == "" {
			label = id
		}
		out = append(out, elicitOption{ID: id, Label: label})
	}
	return out
}

// elicitForm 把字段编成 hold 表单。不写建议项。
func elicitForm(message string, fields []elicitField) string {
	title := strings.TrimSpace(message)
	if title == "" {
		title = "选一项"
	}
	questions := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		prompt := field.Title
		if len(fields) == 1 && strings.TrimSpace(message) != "" {
			prompt = strings.TrimSpace(message)
		}
		opts := make([]map[string]string, 0, len(field.Options))
		for _, opt := range field.Options {
			opts = append(opts, map[string]string{"id": opt.ID, "label": opt.Label})
		}
		questions = append(questions, map[string]any{
			"id":      field.Name,
			"prompt":  prompt,
			"options": opts,
		})
	}
	payload, _ := json.Marshal(map[string]any{
		"title":     title,
		"hold":      true,
		"questions": questions,
	})
	return string(payload)
}

// elicitContent 把 AskDeck 答复收成 schema 要的 content。缺必填或对不上选项时失败。
func elicitContent(answer string, fields []elicitField) (map[string]any, bool) {
	picks := parseAskPicks(answer)
	content := map[string]any{}
	for _, field := range fields {
		raw := strings.TrimSpace(picks[field.Name])
		if raw == "" && len(fields) == 1 {
			raw = strings.TrimSpace(answer)
			if i := strings.Index(raw, "\n"); i >= 0 {
				raw = strings.TrimSpace(raw[:i])
			}
			if _, rest, ok := strings.Cut(raw, ":"); ok {
				raw = strings.TrimSpace(rest)
			}
			raw, _, _ = strings.Cut(raw, " — ")
			raw = strings.TrimSpace(raw)
		}
		if raw == "" || raw == "continue with your best judgment" {
			return nil, false
		}
		value, ok := fieldValue(field, raw)
		if !ok {
			return nil, false
		}
		content[field.Name] = value
	}
	return content, true
}

// fieldValue 按字段种类把答复收成 JSON 值。
func fieldValue(field elicitField, raw string) (any, bool) {
	if len(field.Options) > 0 {
		id, ok := matchOption(field.Options, raw)
		if !ok {
			return nil, false
		}
		switch field.Kind {
		case "boolean":
			return id == "true", true
		case "array":
			return []string{id}, true
		default:
			return id, true
		}
	}
	switch field.Kind {
	case "boolean":
		switch strings.ToLower(raw) {
		case "true", "yes", "y":
			return true, true
		case "false", "no", "n":
			return false, true
		}
		return nil, false
	case "integer":
		n, err := strconv.Atoi(raw)
		return n, err == nil
	case "number":
		n, err := strconv.ParseFloat(raw, 64)
		return n, err == nil
	default:
		return raw, true
	}
}

// matchOption 用选项 id 或标签对上一项。
func matchOption(options []elicitOption, raw string) (string, bool) {
	for _, opt := range options {
		if opt.ID == raw || opt.Label == raw {
			return opt.ID, true
		}
	}
	return "", false
}

// parseAskPicks 读 “id: 值 — 标签” 行。
func parseAskPicks(answer string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(answer, "\n") {
		id, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" || strings.EqualFold(id, "note") {
			continue
		}
		value, _, _ := strings.Cut(strings.TrimSpace(rest), " — ")
		out[id] = strings.TrimSpace(value)
	}
	return out
}

// skippedAsk 在跳过、拒绝、没人作答或空答复时为真。
func skippedAsk(answer string) bool {
	answer = strings.TrimSpace(answer)
	return answer == "" || strings.Contains(answer, "nobody answered") || strings.Contains(answer, "no operator answer") || strings.HasPrefix(answer, "operator decision:") || strings.EqualFold(answer, "skip")
}

// secretField 在字段名像密钥时为真。表单提问不收集这些。
func secretField(name string) bool {
	n := strings.ToLower(name)
	for _, part := range []string{"password", "passwd", "secret", "token", "api_key", "apikey", "private_key", "credential"} {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

// stringify 把 schema 里的 const 收成字符串。
func stringify(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return x.String()
	default:
		if v == nil {
			return ""
		}
		b, _ := json.Marshal(v)
		return strings.Trim(string(b), `"`)
	}
}
