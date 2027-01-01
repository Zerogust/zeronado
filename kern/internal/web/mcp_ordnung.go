package web

import (
	"cmp"
	"slices"
)

func sortiere(namen []string, m map[string]uint32) {
	slices.SortFunc(namen, func(a, b string) int {
		return cmp.Or(cmp.Compare(m[b], m[a]), cmp.Compare(a, b))
	})
}
