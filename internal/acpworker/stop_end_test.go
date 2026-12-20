package acpworker

import (
	"testing"

	"github.com/Shenchangxin/yoyo/internal/acp"
	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

func TestStopEndMapsReasons(t *testing.T) {
	for _, tc := range []struct {
		stop acp.StopReason
		want agentloop.TurnEnd
	}{
		{"", agentloop.TurnEnd{Kind: "completed"}},
		{acp.StopEndTurn, agentloop.TurnEnd{Kind: "completed"}},
		{acp.StopCancelled, agentloop.TurnEnd{Kind: "aborted", Reason: "cancelled"}},
		{acp.StopMaxTokens, agentloop.TurnEnd{Kind: "error", Reason: "max_tokens"}},
		{acp.StopMaxTurnRequests, agentloop.TurnEnd{Kind: "error", Reason: "max_turn_requests"}},
		{acp.StopRefusal, agentloop.TurnEnd{Kind: "error", Reason: "refusal"}},
		{"weird", agentloop.TurnEnd{Kind: "error", Reason: "stop_weird"}},
	} {
		if got := stopEnd(tc.stop); got != tc.want {
			t.Errorf("stopEnd(%q) = %+v, want %+v", tc.stop, got, tc.want)
		}
	}
}
