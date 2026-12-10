// index.go 是进程内的词法倒排。打开时由当前条目建好，每次事件后更新。
// 词、打分和召回门槛与全量扫描相同。索引对不上当前条目时退回扫描。

package memory

import (
	"strings"
	"unicode"
)

// lexIndex 记下每条记忆的小写正文，以及每个词在这条里出现的次数。
type lexIndex struct {
	hay map[string]string
	tf  map[string]map[string]int
}

func buildLex(items []Item) *lexIndex {
	ix := &lexIndex{hay: map[string]string{}, tf: map[string]map[string]int{}}
	for _, it := range items {
		ix.set(it)
	}
	return ix
}

func (ix *lexIndex) set(it Item) {
	if ix == nil || it.ID == "" {
		return
	}
	hay := strings.ToLower(it.Text + "\n" + it.Project)
	ix.hay[it.ID] = hay
	ix.tf[it.ID] = indexTerms(hay)
}

func (ix *lexIndex) remove(id string) {
	if ix == nil || id == "" {
		return
	}
	delete(ix.hay, id)
	delete(ix.tf, id)
}

func (ix *lexIndex) covers(docs []Item) bool {
	if ix == nil {
		return false
	}
	seen := map[string]bool{}
	for _, it := range docs {
		if it.ID == "" || seen[it.ID] {
			return false
		}
		seen[it.ID] = true
		hay, ok := ix.hay[it.ID]
		if !ok || hay != strings.ToLower(it.Text+"\n"+it.Project) {
			return false
		}
	}
	return true
}

func (s *Store) rebuildIndex() {
	if !s.lexOn {
		s.lex = nil
		return
	}
	s.lex = buildLex(s.items)
}

func (s *Store) ensureIndex() {
	if !s.lexOn {
		return
	}
	if s.lex != nil && s.lex.covers(s.items) {
		return
	}
	s.rebuildIndex()
}

func (s *Store) noteIndex(op, id, drop string) {
	if !s.lexOn {
		s.lex = nil
		return
	}
	if s.lex == nil || op == "absorb" || op == "machine_file" || op == "baseline" {
		s.rebuildIndex()
		return
	}
	if drop != "" {
		s.lex.remove(drop)
	}
	if op == "forget" {
		s.lex.remove(id)
		return
	}
	if i := s.index(id); i >= 0 {
		s.lex.set(s.items[i])
	}
}

// indexTerms 是这条正文里检索可能用到的词，次数与 strings.Count 一致。
// 拉丁词再收进长度至少为 2 的子串，这样「hello」也能对上「helloworld」。
func indexTerms(hay string) map[string]int {
	tf := map[string]int{}
	add := func(term string) {
		if term == "" {
			return
		}
		if _, ok := tf[term]; ok {
			return
		}
		tf[term] = strings.Count(hay, term)
	}
	for _, term := range queryTerms(hay) {
		add(term)
	}
	for _, r := range hay {
		if cjk(r) {
			add(string(r))
		}
	}
	var word []rune
	flush := func() {
		if len(word) > 2 {
			for i := 0; i < len(word); i++ {
				for j := i + 2; j <= len(word); j++ {
					if i == 0 && j == len(word) {
						continue
					}
					add(string(word[i:j]))
				}
			}
		}
		word = word[:0]
	}
	for _, r := range hay {
		if (unicode.IsLetter(r) || unicode.IsDigit(r)) && !cjk(r) {
			word = append(word, unicode.ToLower(r))
			continue
		}
		flush()
	}
	flush()
	return tf
}
