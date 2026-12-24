// classify.go 把工人失败原因收成四类：重试、新开会话、去登录、终态失败。
// afterTurn 和重启后续接共用这一份。HTTP 码按独立数字匹配，路径和 event_count=429 不算。

package superagent

import (
	"regexp"
	"strings"
	"unicode"
)

// subscriptionLimitRe 匹配 Claude 套餐窗口：hit your 5-hour / session / weekly limit。
var subscriptionLimitRe = regexp.MustCompile(`\bhit your ([1-9][0-9]*-hour|session|weekly) limit\b`)

// claudeLoginExpiryPhrase 是 Claude 登录到期且不能续期时的原文。
const claudeLoginExpiryPhrase = "login reached its time limit and cannot be renewed"

// Class 是一次失败接下来该怎么处理。
type Class int

const (
	// ClassFail 是终态失败，不重试。
	ClassFail Class = iota
	// ClassRetry 是暂时失败，可以续接。
	ClassRetry
	// ClassNewSession 是会话历史坏了或上下文满了，丢掉指针后新开。
	ClassNewSession
	// ClassLogin 是要先登录。
	ClassLogin
)

// Classify 判断 reason 属于哪一类。content_filter 即使包在 disconnect 里也是终态。
func Classify(reason string) Class {
	text := strings.ToLower(strings.TrimSpace(reason))
	if text == "" {
		return ClassFail
	}
	if strings.Contains(text, "被安全策略拒绝") {
		return ClassFail
	}
	if strings.Contains(text, "网络中断") {
		return ClassRetry
	}
	if strings.Contains(text, "上下文满了") {
		return ClassNewSession
	}
	if strings.Contains(text, "需要登录") {
		return ClassLogin
	}
	if strings.Contains(text, "套餐额度用完了") {
		return ClassFail
	}
	if quotaLimit(text) {
		return ClassFail
	}
	if strings.Contains(text, claudeLoginExpiryPhrase) {
		return ClassLogin
	}
	if loginError(text) {
		return ClassLogin
	}
	if strings.Contains(text, "content_filter") || strings.Contains(text, "content filter") {
		return ClassFail
	}
	if text == "refusal" || strings.Contains(text, "refusal") {
		return ClassFail
	}
	if strings.Contains(text, ReasonAuthRequired) || strings.Contains(text, "auth_required") {
		return ClassLogin
	}
	if text == ReasonAgentSpin || strings.Contains(text, ReasonAgentSpin) {
		return ClassFail
	}
	if newSessionError(text) {
		return ClassNewSession
	}
	if retryError(text) {
		return ClassRetry
	}
	return ClassFail
}

// FailSummary 是任务页上给人看的短句。原始 ACP 码留给诊断日志。
func FailSummary(reason string) string {
	switch Classify(reason) {
	case ClassLogin:
		return "需要登录。去 Buddy 登录后回复继续。"
	case ClassNewSession:
		return "上下文满了。下一句会新开会话。"
	case ClassRetry:
		return "网络中断，已重试。"
	}
	low := strings.ToLower(reason)
	if quotaLimit(low) {
		return "套餐额度用完了。等窗口重置后再回复继续。"
	}
	if strings.Contains(low, "refusal") || strings.Contains(low, "content_filter") || strings.Contains(low, "content filter") {
		return "被安全策略拒绝。"
	}
	if reason == "max_tokens" {
		return "输出被截断了。回复继续。"
	}
	if reason == "max_turn_requests" {
		return "这一轮次数用完了。回复继续。"
	}
	if strings.HasPrefix(strings.TrimSpace(reason), "acp:") {
		return "这一回合失败了。回复继续或换人。"
	}
	if strings.TrimSpace(reason) == "" {
		return "这一回合失败了"
	}
	return clip(reason, 200)
}

// QuotaLimit 在原因是套餐窗口用尽时为真。包在 Failed to authenticate 里也算额度，不算登录。
func QuotaLimit(reason string) bool {
	return quotaLimit(strings.ToLower(strings.TrimSpace(reason)))
}

func quotaLimit(text string) bool {
	return subscriptionLimitRe.MatchString(text)
}

func loginError(text string) bool {
	for _, part := range []string{
		"unauthorized",
		"not logged",
		"authentication required",
		"failed to authenticate",
		"please log in",
		"please login",
	} {
		if strings.Contains(text, part) {
			return true
		}
	}
	return false
}

func newSessionError(text string) bool {
	for _, part := range []string{
		"input tokens",
		"invalid conversation history",
		"empty assistant",
		"session not found",
		"context overflow",
		"context_length",
		"maximum context",
	} {
		if strings.Contains(text, part) {
			return true
		}
	}
	return strings.Contains(text, "overflow") && (strings.Contains(text, "token") || strings.Contains(text, "context"))
}

func retryError(text string) bool {
	if rateLimited(text) {
		return true
	}
	for _, code := range []string{"408", "429", "500", "502", "503", "504"} {
		if hasHTTPCode(text, code) {
			return true
		}
	}
	for _, part := range []string{
		"timeout", "timed out", "connection refused", "connection reset", "connection closed",
		"broken pipe", "temporarily", "agent exited", "process exited", "stalled",
		"eproto", "econnreset", "throttle", "dispatch failure", "stream disconnect",
		"stream disconnected",
	} {
		if strings.Contains(text, part) {
			return true
		}
	}
	if strings.Contains(text, "eof") && !strings.Contains(text, "session") {
		return true
	}
	return false
}

func rateLimited(text string) bool {
	if strings.Contains(text, "tpm") || strings.Contains(text, "rpm") {
		return true
	}
	if strings.Contains(text, "token") && strings.Contains(text, "limit") && (strings.Contains(text, "per-minute") || strings.Contains(text, "per minute") || strings.Contains(text, "rate")) {
		return true
	}
	return false
}

// hasHTTPCode 在 code 作为独立数字出现时为真。左右不能是字母数字，左边也不能是 = _ /，免得 event_count=429 和路径误伤。
func hasHTTPCode(text, code string) bool {
	for i := 0; i+len(code) <= len(text); i++ {
		if text[i:i+len(code)] != code {
			continue
		}
		if i > 0 {
			prev := rune(text[i-1])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '=' || prev == '_' || prev == '/' {
				continue
			}
		}
		if i+len(code) < len(text) {
			next := rune(text[i+len(code)])
			if unicode.IsLetter(next) || unicode.IsDigit(next) {
				continue
			}
		}
		return true
	}
	return false
}
