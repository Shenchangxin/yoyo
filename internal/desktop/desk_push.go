package desktop

import (
	"fmt"

	"github.com/Shenchangxin/yoyo/internal/app"
	"github.com/Shenchangxin/yoyo/internal/poi"
)

// DeskPush 把简报或兴趣变化写进主会话。
func (s *Service) DeskPush(note app.DeskNote) (bool, error) {
	if s.RPC != nil {
		v, err := s.call("desk.push", map[string]any{
			"sessionId": note.SessionID,
			"kind":      note.Kind,
			"slot":      note.Slot,
			"day":       note.Day,
			"text":      note.Text,
			"chip":      note.Chip,
			"brief":     note.Brief,
			"class":     note.Class,
			"why":       note.Why,
			"name":      note.Name,
			"detail":    note.Detail,
			"state":     note.State,
			"memoryId":  note.MemoryID,
			"reason":    note.Reason,
			"refs":      note.Refs,
			"quiet":     note.Quiet,
		})
		if err != nil {
			return false, err
		}
		body, _ := v.(map[string]any)
		ok, _ := body["ok"].(bool)
		return ok, nil
	}
	if s.App == nil {
		return false, fmt.Errorf("app is not running")
	}
	return s.App.DeskPush(note), nil
}

// DeskState 返回开口门最近一轮判断，以及今天仍被按住的类别。
func (s *Service) DeskState() (app.DeskState, error) {
	if s.RPC != nil {
		return decode[app.DeskState](s.call("desk.state", nil))
	}
	if s.App == nil {
		return app.DeskState{}, fmt.Errorf("app is not running")
	}
	return s.App.DeskState(), nil
}

// DeskFeedback 记下人对某一类开口的反应。kind 取 used、ignore、later、wrong、mute、unmute。
func (s *Service) DeskFeedback(className, kind, memoryID string) (bool, error) {
	if s.RPC != nil {
		v, err := s.call("desk.feedback", map[string]any{"className": className, "kind": kind, "memoryId": memoryID})
		if err != nil {
			return false, err
		}
		body, _ := v.(map[string]any)
		ok, _ := body["ok"].(bool)
		return ok, nil
	}
	if s.App == nil {
		return false, fmt.Errorf("app is not running")
	}
	return s.App.DeskFeedback(className, kind, memoryID), nil
}

// BriefList 返回已经固定的晨间和晚间简报，新的在前。
func (s *Service) BriefList() ([]app.BriefRecord, error) {
	if s.RPC != nil {
		return decode[[]app.BriefRecord](s.call("brief.list", nil))
	}
	if s.App == nil {
		return nil, fmt.Errorf("app is not running")
	}
	return s.App.BriefList(), nil
}

// PoiRefresh 刷新兴趣库并返回这一版。
func (s *Service) PoiRefresh() (poi.Snapshot, error) {
	if s.RPC != nil {
		return decode[poi.Snapshot](s.call("poi.refresh", nil))
	}
	if s.App == nil {
		return poi.Snapshot{}, fmt.Errorf("app is not running")
	}
	return s.App.PoiRefresh(), nil
}

// PoiAck 记下这一版兴趣库已经推进过。
func (s *Service) PoiAck(sig string) (bool, error) {
	if s.RPC != nil {
		v, err := s.call("poi.ack", map[string]any{"sig": sig})
		if err != nil {
			return false, err
		}
		body, _ := v.(map[string]any)
		ok, _ := body["ok"].(bool)
		return ok, nil
	}
	if s.App == nil {
		return false, fmt.Errorf("app is not running")
	}
	return s.App.PoiAck(sig), nil
}
