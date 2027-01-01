// Package spelling finds the names that a name nobody has was probably meant to be.
package spelling

import (
	"slices"
	"strings"
)

// Shown is how many names an unknown one is answered with.
const Shown = 5

// Apart is how many letters a name may differ in and still be taken for text spelled wrong.
func Apart(text string) int { return max(2, len(text)/4) }

// Near is a name and how far it is from the one asked.
type Near struct {
	Name string
	D    int
}

// Nearest are the nearest names of all, no further than most, each once.
func Nearest(all []Near, most int) []string {
	all = slices.DeleteFunc(all, func(n Near) bool { return n.D > most })
	slices.SortFunc(all, func(a, b Near) int {
		if a.D != b.D {
			return a.D - b.D
		}
		return strings.Compare(a.Name, b.Name)
	})
	all = slices.CompactFunc(all, func(a, b Near) bool { return a.Name == b.Name })
	out := []string{}
	for _, n := range all[:min(Shown, len(all))] {
		out = append(out, n.Name)
	}
	return out
}

// Text is the end of a sentence that says a name is not there: the names near it.
func Text(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "; near: " + strings.Join(names, ", ")
}

// LastParts are name's last n parts (split at ".", "::" and "/"), joined as written.
func LastParts(name string, n int) string {
	for i := len(name) - 1; i >= 0; i-- {
		c := name[i]
		if c != '.' && c != '/' && c != ':' || c == ':' && i > 0 && name[i-1] == ':' {
			continue // not a separator, or the second colon of "::", counted at its first
		}
		n--
		if n == 0 {
			return strings.TrimPrefix(name[i+1:], ":")
		}
	}
	return name
}

// Distance is the edit distance between a and b (insertions, deletions and substitutions, by byte).
func Distance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := prev[j-1]
			if a[i-1] != b[j-1] {
				c++
			}
			cur[j] = min(c, prev[j]+1, cur[j-1]+1)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
