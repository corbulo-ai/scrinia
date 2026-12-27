package solidity

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// arith is what a file's version pragmas decide of its arithmetic: from 0.8.0 on, solc checks integer arithmetic
// (an overflow reverts) outside unchecked blocks; below it arithmetic wraps (Solidity documentation, "Checked or
// Unchecked Arithmetic"). A file compiles with any compiler its pragmas admit, so the class is decided only when
// every admitted version is on one side of 0.8.0.
type arith uint8

const (
	arithUnstated arith = iota // no version pragma: the compiler chosen decides
	arithChecked               // every admitted version is >= 0.8.0
	arithWrapping              // every admitted version is < 0.8.0
	arithMixed                 // admitted versions on both sides: the compiler chosen decides
	arithEmpty                 // the pragmas admit no version (solc refuses the file with every compiler)
	arithUnread                // a version pragma that does not parse: undecided
)

var arithNames = map[arith]string{arithUnstated: "unstated", arithChecked: "checked", arithWrapping: "wrapping",
	arithMixed: "mixed", arithEmpty: "empty", arithUnread: "unread"}

// version is a compiler version (major, minor, patch).
type version [3]int

func (v version) less(o version) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

// span is a half-open interval [lo, hi) of versions; open is an unbounded hi.
type span struct {
	lo, hi version
	open   bool
}

func (s span) empty() bool { return !s.open && !s.lo.less(s.hi) }

func (s span) intersect(o span) span {
	r := s
	if r.lo.less(o.lo) {
		r.lo = o.lo
	}
	switch {
	case r.open:
		r.hi, r.open = o.hi, o.open
	case !o.open && o.hi.less(r.hi):
		r.hi = o.hi
	}
	return r
}

// intersect are the versions of both a and b, as intervals in order that neither overlap nor touch: their number does
// not grow with how often the same alternatives are intersected.
func intersect(a, b []span) []span {
	var out []span
	for _, x := range a {
		for _, y := range b {
			if z := x.intersect(y); !z.empty() {
				out = append(out, z)
			}
		}
	}
	slices.SortFunc(out, func(x, y span) int { return slices.Compare(x.lo[:], y.lo[:]) })
	kept := out[:0]
	for _, z := range out {
		if n := len(kept) - 1; n < 0 || !kept[n].open && kept[n].hi.less(z.lo) {
			kept = append(kept, z)
		} else if last := &kept[n]; !last.open && (z.open || last.hi.less(z.hi)) {
			last.hi, last.open = z.hi, z.open
		}
	}
	return kept
}

var everything = span{open: true}

// checkedFrom is the first version whose arithmetic is checked.
var checkedFrom = version{0, 8, 0}

// wrappingReleases are the compiler releases before 0.8.0, by minor version: 0.1.0–0.1.7, 0.2.0–0.2.2, 0.3.0–0.3.6,
// 0.4.0–0.4.26, 0.5.0–0.5.17, 0.6.0–0.6.12, 0.7.0–0.7.6 (the solc release list; no release below 0.8.0 will be added).
// A range admitting no version of these admits no wrapping compiler (">0.7.6" admits only 0.8.0 on).
var wrappingReleases = []span{{lo: version{0, 1, 0}, hi: version{0, 1, 8}}, {lo: version{0, 2, 0}, hi: version{0, 2, 3}},
	{lo: version{0, 3, 0}, hi: version{0, 3, 7}}, {lo: version{0, 4, 0}, hi: version{0, 4, 27}},
	{lo: version{0, 5, 0}, hi: version{0, 5, 18}}, {lo: version{0, 6, 0}, hi: version{0, 6, 13}},
	{lo: version{0, 7, 0}, hi: version{0, 7, 7}}}

// classify decides the arithmetic of the conjunction of a file's version ranges.
func classify(ranges []string) (arith, error) {
	if len(ranges) == 0 {
		return arithUnstated, nil
	}
	set := []span{everything}
	for _, r := range ranges {
		alts, err := parseRange(r)
		if err != nil {
			return arithUnread, err
		}
		set = intersect(set, alts)
	}
	below, above := false, false
	for _, s := range set {
		for _, w := range wrappingReleases {
			below = below || !s.intersect(w).empty()
		}
		above = above || s.open || checkedFrom.less(s.hi)
	}
	switch {
	case len(set) == 0:
		return arithEmpty, nil
	case !below && !above:
		return arithEmpty, nil
	case below && above:
		return arithMixed, nil
	case below:
		return arithWrapping, nil
	}
	return arithChecked, nil
}

// parseRange reads a version range in the npm semver syntax solc uses (Solidity documentation, "Version Pragma"):
// alternatives joined by ||, each a hyphen range "a - b" or comparators (^ ~ = > >= < <= or none) on full or
// partial versions, * and x as wildcards.
func parseRange(text string) ([]span, error) {
	text = strings.ReplaceAll(text, `"`, "")
	var out []span
	for _, alt := range strings.Split(text, "||") {
		toks := strings.Fields(alt)
		if len(toks) == 3 && toks[1] == "-" {
			lo, _, err := partial(toks[0])
			if err != nil {
				return nil, err
			}
			hi, n, err := partial(toks[2])
			if err != nil {
				return nil, err
			}
			out = append(out, span{lo: lo, hi: bump(hi, n)})
			continue
		}
		s := everything
		for i := 0; i < len(toks); i++ {
			t := toks[i]
			if isOperator(t) && i+1 < len(toks) {
				t, i = t+toks[i+1], i+1
			}
			c, err := comparator(t)
			if err != nil {
				return nil, err
			}
			s = s.intersect(c)
		}
		out = append(out, s)
	}
	return out, nil
}

func isOperator(t string) bool {
	switch t {
	case "^", "~", "=", ">", ">=", "<", "<=":
		return true
	}
	return false
}

// comparator is one comparator's span.
func comparator(t string) (span, error) {
	op := ""
	for _, o := range []string{">=", "<=", "^", "~", "=", ">", "<"} {
		if strings.HasPrefix(t, o) {
			op, t = o, t[len(o):]
			break
		}
	}
	v, n, err := partial(t)
	if err != nil {
		return span{}, err
	}
	switch op {
	case "", "=":
		if n == 0 {
			return everything, nil
		}
		return span{lo: v, hi: bump(v, n)}, nil
	case ">=":
		return span{lo: v, open: true}, nil
	case ">":
		if n == 0 {
			return span{}, nil
		}
		return span{lo: bump(v, n), open: true}, nil
	case "<":
		return span{hi: v}, nil
	case "<=":
		if n == 0 {
			return everything, nil
		}
		return span{hi: bump(v, n)}, nil
	case "~":
		if n == 0 {
			return everything, nil
		}
		return span{lo: v, hi: bump(v, min(n, 2))}, nil
	}
	// ^: the next version that changes the leftmost non-zero part of those written.
	if n == 0 {
		return everything, nil
	}
	lead := 0
	for lead < n-1 && v[lead] == 0 {
		lead++
	}
	return span{lo: v, hi: bump(v, lead+1)}, nil
}

// partial reads a full or partial version; n is how many parts are written before the first wildcard.
func partial(t string) (version, int, error) {
	var v version
	if t == "" {
		return v, 0, fmt.Errorf("an empty version")
	}
	parts := strings.Split(strings.TrimPrefix(t, "v"), ".")
	if len(parts) > 3 {
		return v, 0, fmt.Errorf("version %q has more than three parts", t)
	}
	n := 0
	for i, p := range parts {
		if p == "*" || p == "x" || p == "X" {
			break
		}
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return v, 0, fmt.Errorf("version %q: part %q is not a number", t, p)
		}
		v[i], n = x, i+1
	}
	return v, n, nil
}

// bump is the first version after every version that agrees with v in its first n parts.
func bump(v version, n int) version {
	if n == 0 || n > 3 {
		return v
	}
	var out version
	copy(out[:n], v[:n])
	out[n-1]++
	return out
}
