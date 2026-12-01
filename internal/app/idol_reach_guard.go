// idol_reach_guard.go 拥有「同一位偶像同一时刻只跑一次先开口」的占位。前端每 45 秒问一次，模型调用最长 60 秒，不占位会在上一次没回来时再花一次模型请求。

package app

import "sync"

var idolReachBusy sync.Map

// claimIdolReach 给这位偶像占一个先开口的位置。已有一次在跑时返回假。成功时返回的函数必须调用一次来释放。
// idolID 是偶像 id，同一个 id 同一时刻只放行一次。
func claimIdolReach(idolID string) (release func(), ok bool) {
	if _, loaded := idolReachBusy.LoadOrStore(idolID, struct{}{}); loaded {
		return nil, false
	}
	return func() { idolReachBusy.Delete(idolID) }, true
}
