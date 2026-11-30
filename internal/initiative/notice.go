package initiative

import "time"

// NoteSpoken 把一条不经过主会话、直接发到系统通知的话记进当天的打断数。
// 这样用上的比例（点开的条数除以送到的条数）里分子和分母来自同一批话。
func NoteSpoken(book Book, now time.Time) Book {
	if now.IsZero() {
		now = time.Now()
	}
	return bump(cloneBook(book), now.Format("2006-01-02"), func(t *Tally) { t.Spoken++ })
}

// Noticed 记下一条系统通知已经发出。
func (s *Store) Noticed(now time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.edit(func() {
		s.book = NoteSpoken(s.book, now)
	})
}

// addDays 给 YYYY-MM-DD 加 n 天。读不出时按一直按住算。
func addDays(day string, n int) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return Forever
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}
