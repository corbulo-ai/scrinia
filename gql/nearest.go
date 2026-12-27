package gql

import (
	"context"
	"regexp"
	"slices"
	"strings"
)

// nearestNames is how many names an unknown function name is answered with.
const nearestNames = 5

var nameSeparators = regexp.MustCompile(`\.|::`)

// nearest are the repository functions whose names are closest to text, for a name that matches none: by edit
// distance between text and as many of the name's last parts as text has, ties by name. It is help for a mistyped
// name, not an answer: the function field stays null.
func (e *Engine) nearest(ctx context.Context, text string) ([]string, error) {
	st, err := findStep([]string{"callable"}, when{"repo": "yes"})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	type scored struct {
		name string
		d    int
	}
	want := len(nameSeparators.Split(text, -1))
	var all []scored
	for _, n := range wrap(s).results() {
		all = append(all, scored{n.Name, distance(strings.ToLower(text), strings.ToLower(lastParts(n.Name, want)))})
	}
	slices.SortFunc(all, func(a, b scored) int {
		if a.d != b.d {
			return a.d - b.d
		}
		return strings.Compare(a.name, b.name)
	})
	all = slices.CompactFunc(all, func(a, b scored) bool { return a.name == b.name })
	out := []string{}
	for _, x := range all[:min(nearestNames, len(all))] {
		out = append(out, e.short(x.name))
	}
	return out, nil
}

// lastParts are name's last n parts (split at ".", "::" and "/"), joined as written.
func lastParts(name string, n int) string {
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

// distance is the edit distance between a and b (insertions, deletions and substitutions, by byte).
func distance(a, b string) int {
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
