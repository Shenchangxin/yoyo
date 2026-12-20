package buddy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseQuotaWindows(t *testing.T) {
	claude, ok := ParseClaudeQuota([]byte(`{"type":"rate_limit_event","rate_limit_info":{"utilization":0.25,"resetsAt":1795327200,"rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"utilization":0.25,"resetsAt":1795327200},"seven_day":{"utilization":0.5,"resetsAt":1795568400}}}}`))
	if !ok || claude.Tightest != 50 {
		t.Fatalf("claude = %+v ok=%v", claude, ok)
	}
	codex, ok := ParseCodexQuota([]byte(`{"rateLimits":{"primary":{"usedPercent":40,"resetsAt":1795327200},"secondary":{"usedPercent":10},"credits":{"hasCredits":true,"balance":"12.5"}}}`))
	if !ok || codex.Tightest != 60 || codex.Credits != "12.5" {
		t.Fatalf("codex = %+v ok=%v", codex, ok)
	}
	agy, ok := ParseAntigravityQuota([]byte(`{"command":{"data":{"groups":[{"buckets":[{"name":"fast","window":"5h","remaining_fraction":0.8}]}]}}}`))
	if !ok || agy.Tightest != 80 {
		t.Fatalf("agy = %+v ok=%v", agy, ok)
	}
	grok, ok := ParseGrokQuota([]byte("{\"status\":\"ok\",\"period\":\"month\",\"usedPercent\":15}\n"))
	if !ok || grok.Tightest != 85 {
		t.Fatalf("grok = %+v ok=%v", grok, ok)
	}
	if _, ok := ParseQuota("cursor", []byte(`{"usedPercent":1}`)); ok {
		t.Fatal("cursor should be empty")
	}
	if _, ok := ParseQuota("opencode", []byte(`{"usedPercent":1}`)); ok {
		t.Fatal("opencode should be empty")
	}
}

func TestQuotaProbeArgsNeverBillPrompt(t *testing.T) {
	for _, id := range []string{"claude", "codex", "antigravity", "grok", "cursor"} {
		joined := strings.Join(QuotaProbeArgs(id), " ")
		if strings.Contains(joined, "-p") || strings.Contains(joined, "/usage") {
			t.Fatalf("%s probe args %q", id, joined)
		}
	}
	if got := strings.Join(QuotaProbeArgs("antigravity"), " "); got != "usage --output-format json" {
		t.Fatalf("agy args %q", got)
	}
}

func TestCodexAPIKeyHidesQuota(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test-not-a-real-key")
	m := New(Options{Root: t.TempDir()})
	if !m.codexAPIKeyAccount() {
		t.Fatal("api key account not detected")
	}
}

func TestQuotaFileOmitsSecrets(t *testing.T) {
	root := t.TempDir()
	m := New(Options{Root: root})
	m.setQuota("claude", QuotaView{Windows: []QuotaWindow{{Kind: "session", Remaining: 40}}})
	raw, err := os.ReadFile(filepath.Join(root, "quota.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(string(raw))
	for _, leak := range []string{"sk-", "token", "bearer", "refresh", "password", "@"} {
		if strings.Contains(text, leak) {
			t.Fatalf("quota file leaked %q", leak)
		}
	}
}
