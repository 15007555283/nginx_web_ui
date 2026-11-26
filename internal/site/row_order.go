package site

import (
	"cmp"
	"slices"
)

// 顺序值取创建时的微秒时间，同一次保存中后添加的行依次递增。
func (s *Site) assignRowOrder(old Site, next int64) {
	byPath := make(map[string]int64, len(old.RedirectRules))
	unused := make(map[int64]bool, len(old.RedirectRules))
	for _, rule := range old.RedirectRules {
		byPath[rule.Path] = rule.SortOrder
		unused[rule.SortOrder] = true
		next = max(next, rule.SortOrder+1)
	}
	next = max(next, old.SortOrder+1)
	if len(s.RedirectRules) == 0 || s.RedirectURL != "" {
		s.SortOrder = old.SortOrder
		if s.SortOrder == 0 {
			s.SortOrder = next
			next++
		}
	}
	for _, rule := range s.RedirectRules {
		delete(unused, byPath[rule.Path])
	}
	for i := range s.RedirectRules {
		rule := &s.RedirectRules[i]
		if order, ok := byPath[rule.Path]; ok {
			rule.SortOrder = order
		} else if unused[rule.SortOrder] {
			// 路径改名时沿用原行的位置，仅接受属于该站点且尚未占用的顺序值。
			delete(unused, rule.SortOrder)
		} else {
			rule.SortOrder = next
			next++
		}
	}
	slices.SortStableFunc(s.RedirectRules, func(a, b RedirectRule) int {
		return cmp.Compare(b.SortOrder, a.SortOrder)
	})
}
