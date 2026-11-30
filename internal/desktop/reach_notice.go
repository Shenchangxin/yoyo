package desktop

import (
	"strings"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/Shenchangxin/yoyo/internal/app"
)

// installReachSink 把资讯的系统通知出口装给 app。通知总开关、窗口在前台、安静时段和周末都走 toastAllowed，不另写一套。
// 通知载荷里只放资讯编号，链接留在 app 的记录里，点开时再换。没有同进程的 App（RPC 模式）时不装，app 也就不检索中等相关的资讯。
func (s *Service) installReachSink(ns *notifications.NotificationService) {
	if s.App == nil || ns == nil {
		return
	}
	s.App.SetNoticeSink(func(n app.ReachNotice) bool {
		if !s.toastAllowed("reach") {
			return false
		}
		err := ns.SendNotification(notifications.NotificationOptions{
			ID:       "yoyo-reach-" + n.ID,
			Title:    n.Title,
			Body:     n.Body,
			ThreadID: "Yoyo",
			Data:     map[string]any{"reach": n.ID},
		})
		if err != nil {
			return false
		}
		s.noteToastSent()
		return true
	})
}

// openReachNotice 在点的是资讯通知时打开链接并记下点击，返回真，窗口不用拉起来。
// 认不出这条资讯（记录已经滚掉）时返回假，按普通通知处理：拉起窗口。
func (s *Service) openReachNotice(result notifications.NotificationResult) bool {
	id, _ := result.Response.UserInfo["reach"].(string)
	if strings.TrimSpace(id) == "" || s.App == nil {
		return false
	}
	link, ok := s.App.ReachClick(id)
	if !ok {
		return false
	}
	_ = s.App.OpenURL(link)
	return true
}
