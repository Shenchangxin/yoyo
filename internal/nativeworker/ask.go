// ask.go 把选择题收成 AskDeck 表单。不自动选第一项；Ask 为空时按跳过处理。

package nativeworker

import (
	"context"
	"encoding/json"
	"strings"
)

type askOption struct {
	ID    string
	Label string
}

type askField struct {
	Name    string
	Title   string
	Options []askOption
}

func askForm(title string, fields []askField) string {
	if strings.TrimSpace(title) == "" {
		title = "选一项"
	}
	questions := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		opts := make([]map[string]string, 0, len(field.Options))
		for _, opt := range field.Options {
			opts = append(opts, map[string]string{"id": opt.ID, "label": opt.Label})
		}
		prompt := field.Title
		if prompt == "" {
			prompt = title
		}
		questions = append(questions, map[string]any{"id": field.Name, "prompt": prompt, "options": opts})
	}
	payload, _ := json.Marshal(map[string]any{"title": title, "hold": true, "questions": questions})
	return string(payload)
}

func (w *Worker) ask(ctx context.Context, title string, fields []askField) (string, bool) {
	if w.cfg.Ask == nil || len(fields) == 0 {
		return "", false
	}
	w.holding.Add(1)
	defer w.holding.Add(-1)
	if w.spec.OnAttention != nil {
		w.spec.OnAttention("等你选")
		defer w.spec.OnAttention("")
	}
	answer, err := w.cfg.Ask(ctx, askForm(title, fields))
	if err != nil || strings.TrimSpace(answer) == "" {
		return "", false
	}
	return strings.TrimSpace(answer), true
}

func parseAsk(answer string) string {
	answer = strings.TrimSpace(answer)
	if i := strings.Index(answer, "\n"); i >= 0 {
		answer = strings.TrimSpace(answer[:i])
	}
	if _, rest, ok := strings.Cut(answer, ":"); ok {
		return strings.TrimSpace(rest)
	}
	return answer
}

func claudeQuestions(input json.RawMessage) (string, []askField) {
	var payload struct {
		Questions []struct {
			Question string `json:"question"`
			Header   string `json:"header"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	if json.Unmarshal(input, &payload) != nil || len(payload.Questions) == 0 {
		return "", nil
	}
	var fields []askField
	title := ""
	for i, q := range payload.Questions {
		if title == "" {
			title = firstNonEmpty(q.Question, q.Header)
		}
		field := askField{Name: "q" + itoa(i+1), Title: firstNonEmpty(q.Question, q.Header)}
		for _, opt := range q.Options {
			id := firstNonEmpty(opt.Label, opt.Description)
			if id == "" {
				continue
			}
			field.Options = append(field.Options, askOption{ID: id, Label: firstNonEmpty(opt.Label, id)})
		}
		if len(field.Options) > 0 {
			fields = append(fields, field)
		}
	}
	return title, fields
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
