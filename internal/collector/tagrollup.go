package collector

import (
	"cmp"
	"slices"
)

// RollupTags visits each tag count when the limit is non-positive or all tags
// fit. Otherwise it visits the busiest tags up to the limit, breaking ties by
// ascending tag name, and folds the rest into one __other__ count.
func RollupTags(counts map[string]int, limit int, visit func(tag string, count int)) {
	if limit <= 0 || len(counts) <= limit {
		for tag, n := range counts {
			visit(tag, n)
		}
		return
	}

	type tagCount struct {
		tag   string
		count int
	}
	ranked := make([]tagCount, 0, len(counts))
	for tag, n := range counts {
		ranked = append(ranked, tagCount{tag, n})
	}
	slices.SortFunc(ranked, func(a, b tagCount) int {
		if a.count != b.count {
			return cmp.Compare(b.count, a.count)
		}
		return cmp.Compare(a.tag, b.tag)
	})

	for _, tc := range ranked[:limit] {
		visit(tc.tag, tc.count)
	}
	other := 0
	for _, tc := range ranked[limit:] {
		other += tc.count
	}
	if other > 0 {
		visit("__other__", other)
	}
}
