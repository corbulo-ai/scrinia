package cb

import "slices"

type Item struct {
	Kind string
	N    int
}

func byKind(a, b *Item) int {
	return len(a.Kind) - len(b.Kind)
}

func Sorted() []*Item {
	ks := []*Item{{Kind: "a", N: 1}}
	slices.SortFunc(ks, byKind)
	return ks
}

func Closure() []*Item {
	ks := []*Item{{Kind: "b", N: 2}}
	slices.SortFunc(ks, func(a, b *Item) int {
		return a.N - b.N
	})
	return ks
}
