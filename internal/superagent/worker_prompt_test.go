package superagent

import (
	"strings"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/memory"
)

// TestWorkerPromptCarriesTheOperatorProfile 锁住工人能读到操作者留下的偏好，没有画像时不写这一段。
func TestWorkerPromptCarriesTheOperatorProfile(t *testing.T) {
	e := &Executor{Profile: func() string { return "Preferences:\n- 报告用中文\n" }}
	prompt := workerPrompt(e, "C:/work/tickets/tkt-1", "tkt-1")
	if !strings.Contains(prompt, "报告用中文") || !strings.Contains(prompt, "以说明为准") {
		t.Fatalf("prompt = %q", prompt)
	}
	bare := workerPrompt(&Executor{Profile: func() string { return "  " }}, "", "tkt-2")
	if strings.Contains(bare, "操作者已经留下") {
		t.Fatalf("empty profile wrote a section: %q", bare)
	}
}

// TestParaphraseDispatchCitesThePreference 锁住派工说明在这句话没有点出原句时，仍然带上已确认的写法和编号。
func TestParaphraseDispatchCitesThePreference(t *testing.T) {
	mem, err := memory.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it := mem.Write(memory.Item{Kind: memory.KindSemantic, Text: "代码注释用中文", Source: "user"})
	ask := "按我的习惯写这段"
	if strings.Contains(ask, "注释") || strings.Contains(ask, "中文") {
		t.Fatal("the ask must not name the rule")
	}
	prompt := workerPrompt(&Executor{Profile: func() string { return mem.OperatorPin(1500) }}, "C:/work/tickets/tkt-9", "tkt-9")
	if !strings.Contains(prompt, "代码注释用中文") || !strings.Contains(prompt, "["+it.ID+"]") {
		t.Fatalf("dispatch = %s", prompt)
	}
}
