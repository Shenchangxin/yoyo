package superagent

import "testing"

func TestClassifyCoversWorkerFailures(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   Class
	}{
		{"HTTP 408 timeout", ClassRetry},
		{"status 429", ClassRetry},
		{"upstream 503", ClassRetry},
		{"read tcp: connection reset", ClassRetry},
		{"agent exited: 1 boom", ClassRetry},
		{"agent stalled", ClassRetry},
		{"bun EPROTO write", ClassRetry},
		{"ECONNRESET", ClassRetry},
		{"Kiro throttle", ClassRetry},
		{"dispatch failure", ClassRetry},
		{"stream disconnect", ClassRetry},
		{"TPM exceeded", ClassRetry},
		{"token limit per-minute", ClassRetry},
		{"input tokens overflow", ClassNewSession},
		{"invalid conversation history", ClassNewSession},
		{"empty assistant message", ClassNewSession},
		{"session not found", ClassNewSession},
		{"content_filter wrapped in stream disconnect", ClassFail},
		{"refusal", ClassFail},
		{ReasonAuthRequired + ": login", ClassLogin},
		{ReasonAgentSpin, ClassFail},
		{"id abc429def done", ClassFail},
		{"event_count=429", ClassFail},
		{"网络中断，已重试。", ClassRetry},
		{"上下文满了。下一句会新开会话。", ClassNewSession},
		{"被安全策略拒绝。", ClassFail},
		{"Failed to authenticate: this login reached its time limit and cannot be renewed. Run `claude auth login`", ClassLogin},
		{"unauthorized", ClassLogin},
		{"not logged in", ClassLogin},
		{"You've hit your 5-hour limit · resets 2pm (UTC)", ClassFail},
		{"You've hit your session limit · resets 2pm (UTC)", ClassFail},
		{"You've hit your weekly limit", ClassFail},
		{"Failed to authenticate: You've hit your 5-hour limit", ClassFail},
		{"套餐额度用完了。等窗口重置后再回复继续。", ClassFail},
	} {
		if got := Classify(tc.reason); got != tc.want {
			t.Errorf("Classify(%q) = %d, want %d", tc.reason, got, tc.want)
		}
	}
}

func TestFailSummaryHidesACPCodes(t *testing.T) {
	if got := FailSummary("acp: Internal error (-32603)"); got == "" || got == "acp: Internal error (-32603)" {
		t.Fatalf("summary = %q", got)
	}
	if got := FailSummary("content_filter"); got != "被安全策略拒绝。" {
		t.Fatalf("summary = %q", got)
	}
	if got := FailSummary("You've hit your 5-hour limit"); got != "套餐额度用完了。等窗口重置后再回复继续。" {
		t.Fatalf("quota summary = %q", got)
	}
	if got := FailSummary("Failed to authenticate: this login reached its time limit and cannot be renewed"); got != "需要登录。去 Buddy 登录后回复继续。" {
		t.Fatalf("login summary = %q", got)
	}
}
