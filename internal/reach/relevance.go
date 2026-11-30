// 本文件拥有资讯和这个人相关程度的分档、来源和话题的冷却、点击学到的兴趣词，以及每天的检索和开口额度。
// 不拥有发请求、写便条和发通知。调用方是 app 的 reach_feed.go 和 reach_notice.go。

package reach

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Tier 是一条资讯和这个人的相关程度。
// 强相关写进主会话；中等相关只发一次系统通知；弱相关不写便条、不推送，并且记进来源和话题的冷却。
type Tier string

const (
	TierStrong Tier = "strong"
	TierMedium Tier = "medium"
	TierWeak   Tier = "weak"
)

// 阈值。都是先定的值，等真实用上一段时间再按 Tally 的接受率调。
const (
	// ProbeDailyCap 是一天最多检索几次，空手而归也算。
	ProbeDailyCap = 24
	// NoticeDaily、NoticeGap 是中等相关的系统通知一天几条、两条至少隔多久。
	NoticeDaily = 3
	NoticeGap   = 90 * time.Minute
	// StrongDaily、StrongGap 是强相关写进主会话一天几条、两条至少隔多久。
	StrongDaily = 2
	StrongGap   = 3 * time.Hour
	// CoolAfter 是同一个来源或话题连续几次检索没有强、中相关结果就冷却。
	CoolAfter = 4
	// DeadCool 是通知发出去一天仍没点开的条数（减去两倍点击）到这个数就冷却。
	DeadCool = 5
	// CoolBase 是第一次冷却的时长，之后每次翻倍，最长 CoolMax。点开一次就解除。
	CoolBase = 6 * time.Hour
	CoolMax  = 48 * time.Hour
	// InterestMinItems 是点击学到的词要被点开几条不同的资讯，才算确立的兴趣。
	InterestMinItems = 2
	// InterestCap 是单个词的权重上限，InterestKeep 是最多留几个词，InterestHalfLife 是没再点开时权重减半的间隔。
	InterestCap      = 10
	InterestKeep     = 40
	InterestHalfLife = 14 * 24 * time.Hour
	// SentKeep 是留几条已经发出的资讯，用来认点击和结算没点开的。SettleAfter 是发出多久之后算没点开。
	SentKeep    = 100
	SettleAfter = 24 * time.Hour
	// PendingTTL 是待发的中等相关资讯被安静时段按住时最多留多久，过了就丢掉。
	PendingTTL = 4 * time.Hour
)

// Profile 是判断相关度用的材料。Lines 是画像短句；Interests 是点击确立的兴趣词；Candidates 是只点过一次的词。
type Profile struct {
	Lines      []string
	Interests  []string
	Candidates []string
}

// Judge 给一条结果分档。对上画像短句或确立的兴趣词是强相关；对上只点过一次的词或默认话题是中等相关；都对不上是弱相关。
func Judge(item Item, p Profile) Tier {
	text := item.Title + "\n" + item.Snippet
	for _, piece := range p.Lines {
		if containsFold(text, piece) {
			return TierStrong
		}
	}
	for _, piece := range p.Interests {
		if containsFold(text, piece) {
			return TierStrong
		}
	}
	for _, piece := range p.Candidates {
		if containsFold(text, piece) {
			return TierMedium
		}
	}
	if topicHit(text) || containsFold(text, item.Topic) {
		return TierMedium
	}
	return TierWeak
}

// Stat 是一个来源或话题的检索账。Streak 是连续没有强、中相关结果的次数；Dead 是发出后一天仍没点开的通知数；Colds 是已经冷却过几次。
type Stat struct {
	Probes int
	Strong int
	Medium int
	Weak   int
	Streak int
	Dead   int
	Clicks int
	Colds  int
	Cool   string
}

// Sent 是一条已经发出去的资讯，认点击、结算没点开的都靠它。
type Sent struct {
	ID      string
	URL     string
	Title   string
	Topic   string
	Source  string
	Line    string
	Tier    string
	At      string
	Clicked bool
	Settled bool
	Reacted bool
}

// Interest 是点击学到的一个词。Items 是点开过的不同资讯编号，最多留六个。
type Interest struct {
	Weight int
	At     string
	Items  []string
}

// Observe 把一次检索的结果记到 key（src:来源名 或 topic:话题）上。tier 为空表示什么都没取到。
func (l *Log) Observe(key string, tier Tier, now time.Time) {
	if strings.TrimSpace(key) == "" {
		return
	}
	if l.Stats == nil {
		l.Stats = map[string]Stat{}
	}
	st := l.Stats[key]
	st.Probes++
	switch tier {
	case TierStrong:
		st.Strong++
		st.Streak = 0
	case TierMedium:
		st.Medium++
		st.Streak = 0
	case TierWeak:
		st.Weak++
		st.Streak++
	default:
		st.Streak++
	}
	st.cool(now)
	l.Stats[key] = st
}

func (l *Log) dead(key string, now time.Time) {
	if l.Stats == nil {
		l.Stats = map[string]Stat{}
	}
	st := l.Stats[key]
	st.Dead++
	st.cool(now)
	l.Stats[key] = st
}

// cool 在连续落空或没人点开到了阈值时冷却：时长从 CoolBase 起每次翻倍，最长 CoolMax。
func (st *Stat) cool(now time.Time) {
	if st.Streak < CoolAfter && st.Dead-2*st.Clicks < DeadCool {
		return
	}
	d := CoolBase
	for i := 0; i < st.Colds && d < CoolMax; i++ {
		d *= 2
	}
	if d > CoolMax {
		d = CoolMax
	}
	st.Cool = now.Add(d).Format(time.RFC3339)
	st.Colds++
	st.Streak = 0
	st.Dead = 0
}

// Cooling 在 key 这一格还在冷却里时为真。
func (l Log) Cooling(key string, now time.Time) bool {
	st, ok := l.Stats[key]
	if !ok || st.Cool == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339, st.Cool)
	return err == nil && now.Before(at)
}

// ProbeRoom 在今天的检索次数还没到 ProbeDailyCap 时为真。
func (l Log) ProbeRoom(now time.Time) bool {
	if l.ProbeDay != now.Format("2006-01-02") {
		return true
	}
	return l.ProbeN < ProbeDailyCap
}

// Probed 记下一次检索。有强、中相关结果时 Dry 清零，否则加一。
func (l *Log) Probed(now time.Time, tier Tier) {
	day := now.Format("2006-01-02")
	if l.ProbeDay != day {
		l.ProbeDay = day
		l.ProbeN = 0
	}
	l.ProbeN++
	if tier == TierStrong || tier == TierMedium {
		l.Dry = 0
	} else {
		l.Dry++
	}
}

// Stretch 把检索间隔按连续落空的次数拉长：每三次落空多一倍，最多四倍。
func (l Log) Stretch(wait time.Duration) time.Duration {
	mult := 1 + l.Dry/3
	if mult > 4 {
		mult = 4
	}
	return wait * time.Duration(mult)
}

// NoticeRoom 在今天的系统通知还没到 NoticeDaily，且离上一条已经过了 NoticeGap 时为真。
func (l Log) NoticeRoom(now time.Time) bool {
	if l.NoticeDay == now.Format("2006-01-02") && l.NoticeN >= NoticeDaily {
		return false
	}
	if l.NoticeAt == "" {
		return true
	}
	at, err := time.Parse(time.RFC3339, l.NoticeAt)
	if err != nil {
		return true
	}
	return now.Sub(at) >= NoticeGap
}

// Noticed 记下一条系统通知已经发出。
func (l *Log) Noticed(now time.Time) {
	day := now.Format("2006-01-02")
	if l.NoticeDay != day {
		l.NoticeDay = day
		l.NoticeN = 0
	}
	l.NoticeN++
	l.NoticeAt = now.Format(time.RFC3339)
}

// PendingStale 在待发的资讯放了超过 PendingTTL 时为真。没有时间的旧记录按过期算。
func PendingStale(item Item, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, item.At)
	if err != nil {
		return true
	}
	return now.Sub(at) > PendingTTL
}

// Keep 记下一条已经发出的资讯，返回它的编号。
func (l *Log) Keep(item Item, now time.Time) string {
	id := ID(item.URL)
	l.Sent = append(l.Sent, Sent{
		ID: id, URL: strings.TrimSpace(item.URL), Title: item.Title, Topic: item.Topic,
		Source: item.Source, Line: item.Line, Tier: item.Tier, At: now.Format(time.RFC3339),
	})
	if len(l.Sent) > SentKeep {
		l.Sent = l.Sent[len(l.Sent)-SentKeep:]
	}
	return id
}

// Settle 结算发出超过 SettleAfter 还没点开的中等相关通知：来源和话题各记一次没人点。
// 强相关写在主会话里，点击看不到，只标记已结算。
func (l *Log) Settle(now time.Time) {
	for i := range l.Sent {
		s := &l.Sent[i]
		if s.Settled {
			continue
		}
		at, err := time.Parse(time.RFC3339, s.At)
		if err != nil || now.Sub(at) < SettleAfter {
			continue
		}
		s.Settled = true
		if s.Clicked || Tier(s.Tier) != TierMedium {
			continue
		}
		l.dead("src:"+s.Source, now)
		l.dead("topic:"+s.Topic, now)
	}
}

// Click 记下 id 这条资讯被点开了：来源和话题的冷却解除，并学到新的兴趣词。第一次点开才学。
func (l *Log) Click(id string, now time.Time) (Sent, bool) {
	for i := range l.Sent {
		if l.Sent[i].ID != id {
			continue
		}
		s := &l.Sent[i]
		if !s.Clicked {
			s.Clicked = true
			l.learn(*s, now)
		}
		return *s, true
	}
	return Sent{}, false
}

func (l *Log) learn(s Sent, now time.Time) {
	if l.Stats == nil {
		l.Stats = map[string]Stat{}
	}
	for _, key := range []string{"src:" + s.Source, "topic:" + s.Topic} {
		st := l.Stats[key]
		st.Clicks++
		st.Colds = 0
		st.Cool = ""
		st.Streak = 0
		l.Stats[key] = st
	}
	if l.Interests == nil {
		l.Interests = map[string]Interest{}
	}
	for _, term := range Terms(s) {
		in := l.Interests[term]
		in.Weight = in.effective(now) + 1
		if in.Weight > InterestCap {
			in.Weight = InterestCap
		}
		in.At = now.Format(time.RFC3339)
		have := false
		for _, id := range in.Items {
			if id == s.ID {
				have = true
			}
		}
		if !have {
			in.Items = append(in.Items, s.ID)
			if len(in.Items) > 6 {
				in.Items = in.Items[len(in.Items)-6:]
			}
		}
		l.Interests[term] = in
	}
	l.pruneInterests(now)
}

// effective 是按没再点开的天数减半之后的权重。
func (in Interest) effective(now time.Time) int {
	at, err := time.Parse(time.RFC3339, in.At)
	if err != nil {
		return in.Weight
	}
	n := int(now.Sub(at) / InterestHalfLife)
	if n < 0 {
		n = 0
	}
	if n >= 8 {
		return 0
	}
	return in.Weight >> uint(n)
}

func (l *Log) pruneInterests(now time.Time) {
	for term, in := range l.Interests {
		if in.effective(now) <= 0 {
			delete(l.Interests, term)
		}
	}
	for len(l.Interests) > InterestKeep {
		worst, low := "", 1<<30
		for term, in := range l.Interests {
			if w := in.effective(now); w < low || (w == low && term < worst) {
				worst, low = term, w
			}
		}
		delete(l.Interests, worst)
	}
}

// Established 是确立的兴趣词：权重不低于 InterestMinItems，并且被点开过至少这么多条不同的资讯。权重高的在前。
func (l Log) Established(now time.Time) []string {
	return l.interestTerms(now, true)
}

// Candidates 是只点过一次的词。它们让对得上的资讯从弱相关升到中等相关，但不会让它进主会话，也不会进兴趣库。
func (l Log) Candidates(now time.Time) []string {
	return l.interestTerms(now, false)
}

func (l Log) interestTerms(now time.Time, established bool) []string {
	type row struct {
		term string
		w    int
	}
	var rows []row
	for term, in := range l.Interests {
		w := in.effective(now)
		ok := w >= InterestMinItems && len(in.Items) >= InterestMinItems
		if ok == established && w >= 1 {
			rows = append(rows, row{term, w})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].w != rows[j].w {
			return rows[i].w > rows[j].w
		}
		return rows[i].term < rows[j].term
	})
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.term)
	}
	return out
}

// Terms 是点开一条资讯能学到的词：它对上的画像短句、非默认的话题，以及标题里像产品名的英文词（含数字或中间有大写，最多两个）。
// 默认话题（AI、Agent 之类）不学：否则点一条 AI 新闻就会把所有 AI 新闻抬成强相关。
func Terms(s Sent) []string {
	seen := map[string]bool{}
	var out []string
	add := func(term string) {
		term = strings.TrimSpace(term)
		if utf8.RuneCountInString(term) < 2 || scrub(term) == "" {
			return
		}
		key := strings.ToLower(term)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, term)
	}
	add(s.Line)
	if !defaultTopic(s.Topic) {
		add(s.Topic)
	}
	names := 0
	words := strings.FieldsFunc(s.Title, func(r rune) bool {
		return !(r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)))
	})
	for _, w := range words {
		if names < 2 && looksLikeName(w) {
			add(w)
			names++
		}
	}
	return out
}

func defaultTopic(topic string) bool {
	for _, t := range DefaultTopics {
		if strings.EqualFold(strings.TrimSpace(topic), t) {
			return true
		}
	}
	return false
}

func looksLikeName(w string) bool {
	if len(w) < 3 || len(w) > 24 {
		return false
	}
	switch strings.ToLower(w) {
	case "gpt", "gpts", "llm", "llms", "api", "apis", "sdk", "cli", "the", "and", "for":
		return false
	}
	digit, letter, inner := false, false, false
	for i, r := range w {
		switch {
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsLetter(r):
			letter = true
			if i > 0 && unicode.IsUpper(r) {
				inner = true
			}
		}
	}
	return letter && (digit || inner)
}

// Plan 在到点、没有待说的结果、今天还有检索额度时，从游标起找下一个没在冷却的来源和话题。
// Probe.Advance 是比游标多跳过了几个冷却中的来源，调用方把游标加上 Advance+1。来源或话题全在冷却时返回假。
func Plan(log Log, lines []string, now time.Time) (Probe, bool) {
	if log.Pending != nil || !Due(log, now) || !log.ProbeRoom(now) {
		return Probe{}, false
	}
	cat := Catalog()
	if len(cat) == 0 || len(DefaultTopics) == 0 {
		return Probe{}, false
	}
	for step := 0; step < len(cat); step++ {
		n := log.Cursor + step
		src := cat[slot(n, len(cat))]
		if log.Cooling("src:"+src.Name, now) {
			continue
		}
		topic := ""
		for t := 0; t < len(DefaultTopics); t++ {
			if cand := DefaultTopics[slot(n+t, len(DefaultTopics))]; !log.Cooling("topic:"+cand, now) {
				topic = cand
				break
			}
		}
		if topic == "" {
			return Probe{}, false
		}
		line := ""
		if len(lines) > 0 {
			line = lines[slot(n, len(lines))]
		}
		return Probe{
			ID: src.ID, Name: src.Name, Kind: src.Kind, URL: src.URL,
			Query: searchQuery(src, topic, line), Line: line, Topic: topic, OnTopic: src.OnTopic, Advance: step,
		}, true
	}
	return Probe{}, false
}

// Strong 把额度收到强相关能进主会话的上限：一天 StrongDaily 条，两条至少隔 StrongGap。
func Strong(a Allowance) Allowance {
	if a.Daily > StrongDaily {
		a.Daily = StrongDaily
	}
	if a.Speak < StrongGap {
		a.Speak = StrongGap
	}
	return a
}

// Adapt 按最近几天的接受率收放额度：送到至少 8 条，用上的不到 15%，一天条数减半（不低于 1），间隔翻倍。
// 样本太少不动。接受率高时不加额度：强相关本来就少，宁可漏一条。
func Adapt(a Allowance, spoken, used int) Allowance {
	if spoken < 8 || float64(used)/float64(spoken) >= 0.15 {
		return a
	}
	a.Daily /= 2
	if a.Daily < 1 {
		a.Daily = 1
	}
	a.Speak *= 2
	return a
}
