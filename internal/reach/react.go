// 本文件拥有人对主会话里强相关便条的反应怎么回流到兴趣和冷却。
// 不拥有便条怎么写，也不拥有开口门的计数（那在 initiative）。

package reach

import "time"

// ReactWindow 是一条强相关便条发出多久之内，还能认作「最近一条」的反应对象。
// 便条一天最多 StrongDaily 条、间隔 StrongGap，三天里不会有别的便条顶替它；过了窗口的反应不再记到资讯上。
const ReactWindow = 3 * 24 * time.Hour

// React 把人对强相关便条的反应记到最近一条还没反应过的便条上，返回这一条。
// used 当作点开：来源和话题的冷却解除，并学到兴趣词。
// ignore 当作没人点：来源和话题各记一次，攒够会冷却。
// 其余反应（later、wrong、mute、unmute）不碰资讯这本账。
// 反馈只带类别，不带资讯编号，所以按「最近一条」认；没有这样的一条时返回假。
func (l *Log) React(kind string, now time.Time) (Sent, bool) {
	if kind != "used" && kind != "ignore" {
		return Sent{}, false
	}
	for i := len(l.Sent) - 1; i >= 0; i-- {
		s := &l.Sent[i]
		if Tier(s.Tier) != TierStrong || s.Reacted || s.Clicked {
			continue
		}
		at, err := time.Parse(time.RFC3339, s.At)
		if err != nil || now.Sub(at) > ReactWindow {
			return Sent{}, false
		}
		s.Reacted = true
		if kind == "used" {
			l.Click(s.ID, now)
		} else {
			l.dead("src:"+s.Source, now)
			l.dead("topic:"+s.Topic, now)
		}
		return *s, true
	}
	return Sent{}, false
}
