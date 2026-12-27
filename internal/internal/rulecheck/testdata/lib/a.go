package lib

import "example.com/lib/sub"

// Join joins parts with sep.
func Join(sep string, parts ...string) string { return sep }

// Copy copies src into dst.
func Copy(dst, src []byte) (int, error) { return copy(dst, src), nil }

// Each calls fn for each item.
func Each(items []string, fn func(string) bool) {
	for _, i := range items {
		fn(i)
	}
}

func internal() {}

// Find returns the first item fn accepts, or nil.
func Find(items []*Item, fn func(*Item) bool) *Item {
	for _, it := range items {
		if fn(it) {
			return it
		}
	}
	return nil
}

// Walk calls v.Visit for each number.
func Walk(ns []int, v Visitor) {
	for _, n := range ns {
		v.Visit(n)
	}
}

// Print is x's String, when x has the method.
func Print(x any) string {
	if s, ok := x.(Stringer); ok {
		return s.String()
	}
	return ""
}

// Label notes the tag's text on the item.
func Label(it *Item, tag sub.Tag) { it.Meta.Note = tag.Text }

// SetRank sets the item's rank.
func SetRank(it *Item, r int) { it.Rank = r }

// Hostname is the host's name.
func Hostname() string { return "" }
