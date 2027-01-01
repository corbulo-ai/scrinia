// Package pathlang decides which paths a pattern covers: whether all paths of a route, none of them or some, with one of each kind. A
// pattern and a route are sets of texts (languages); the answer is found by derivatives of regular expressions with intersection and
// complement (Brzozowski), so it is exact: no path is tried, every one is decided. Lookahead, as in /((?!api|_next).*), is an
// intersection with what may not, or must, follow.
package pathlang

import (
	"slices"
	"strconv"
	"strings"
)

// Lang is a set of texts.
type Lang struct {
	op   op
	set  []rune // op class: ascending ranges, lo and hi in turn
	subs []*Lang
	key  string
	null bool // the empty text is in it
}

type op uint8

const (
	opNone op = iota
	opEmpty
	opClass
	opCat
	opStar
	opOr
	opAnd
	opNot
)

var (
	none  = &Lang{op: opNone, key: "0"}
	empty = &Lang{op: opEmpty, key: "1", null: true}
	all   = not(none)
)

func class(ranges []rune) *Lang {
	if len(ranges) == 0 {
		return none
	}
	var b strings.Builder
	b.WriteByte('[')
	for _, r := range ranges {
		b.WriteString(strconv.FormatInt(int64(r), 36))
		b.WriteByte(',')
	}
	b.WriteByte(']')
	return &Lang{op: opClass, set: ranges, key: b.String()}
}

func cat(a, b *Lang) *Lang {
	switch {
	case a == none || b == none:
		return none
	case a == empty:
		return b
	case b == empty:
		return a
	case a.op == opCat: // to the right, so that equal ones are equal
		return cat(a.subs[0], cat(a.subs[1], b))
	}
	return &Lang{op: opCat, subs: []*Lang{a, b}, key: "(" + a.key + "." + b.key + ")", null: a.null && b.null}
}

func star(a *Lang) *Lang {
	if a == none || a == empty || a.op == opStar {
		if a.op == opStar {
			return a
		}
		return empty
	}
	return &Lang{op: opStar, subs: []*Lang{a}, key: "(" + a.key + ")*", null: true}
}

func not(a *Lang) *Lang {
	if a.op == opNot {
		return a.subs[0]
	}
	return &Lang{op: opNot, subs: []*Lang{a}, key: "!" + a.key, null: !a.null}
}

func or(ls ...*Lang) *Lang  { return many(opOr, none, all, "|", ls) }
func and(ls ...*Lang) *Lang { return many(opAnd, all, none, "&", ls) }

// many is the union or intersection of ls in one form for each set of them: unit changes nothing, zero decides all.
func many(o op, unit, zero *Lang, sign string, ls []*Lang) *Lang {
	var flat []*Lang
	var add func(l *Lang)
	add = func(l *Lang) {
		if l.op == o {
			for _, s := range l.subs {
				add(s)
			}
		} else if l.key != unit.key {
			flat = append(flat, l)
		}
	}
	for _, l := range ls {
		add(l)
	}
	slices.SortFunc(flat, func(a, b *Lang) int { return strings.Compare(a.key, b.key) })
	flat = slices.CompactFunc(flat, func(a, b *Lang) bool { return a.key == b.key })
	keys := make([]string, len(flat))
	null := o == opAnd
	for i, l := range flat {
		if l.key == zero.key {
			return zero
		}
		keys[i] = l.key
		if o == opAnd {
			null = null && l.null
		} else {
			null = null || l.null
		}
	}
	switch len(flat) {
	case 0:
		return unit
	case 1:
		return flat[0]
	}
	return &Lang{op: o, subs: flat, key: "(" + strings.Join(keys, sign) + ")", null: null}
}

func in(set []rune, r rune) bool {
	for i := 0; i < len(set); i += 2 {
		if r >= set[i] && r <= set[i+1] {
			return true
		}
	}
	return false
}

// after is what may follow r in the texts of l that begin with it.
func (l *Lang) after(r rune) *Lang {
	switch l.op {
	case opClass:
		if in(l.set, r) {
			return empty
		}
	case opCat:
		d := cat(l.subs[0].after(r), l.subs[1])
		if l.subs[0].null {
			d = or(d, l.subs[1].after(r))
		}
		return d
	case opStar:
		return cat(l.subs[0].after(r), l)
	case opOr, opAnd:
		ds := make([]*Lang, len(l.subs))
		for i, s := range l.subs {
			ds[i] = s.after(r)
		}
		if l.op == opOr {
			return or(ds...)
		}
		return and(ds...)
	case opNot:
		return not(l.subs[0].after(r))
	case opNone, opEmpty:
	}
	return none
}

// bounds adds the first rune of each range of l's classes, and the one after each, to out: between two neighbours every rune is treated
// alike by l.
func (l *Lang) bounds(out map[rune]bool) {
	for i := 0; i < len(l.set); i += 2 {
		out[l.set[i]], out[l.set[i+1]+1] = true, true
	}
	for _, s := range l.subs {
		s.bounds(out)
	}
}

// Covering is how much of a route a pattern covers.
type Covering uint8

// Coverings.
const (
	Unknown Covering = iota // not decided: the sets are too intricate for the work allowed
	None
	Some
	All
)

// states is the most pairs of sets looked at for one answer: the patterns of a large application need some hundreds.
const states = 20000

// Covers is how much of route pattern covers, with a path of the route it covers (None: "") and one it does not (All: "").
func Covers(pattern, route *Lang) (c Covering, inside, outside string) {
	type state struct {
		p, r *Lang
		text string
	}
	seen := map[string]bool{}
	todo := []state{{pattern, route, ""}}
	hasIn, hasOut := false, false
	for n := 0; len(todo) > 0 && !(hasIn && hasOut); n++ {
		if n > states {
			return Unknown, "", ""
		}
		s := todo[0]
		todo = todo[1:]
		if s.r.null {
			if s.p.null && !hasIn {
				hasIn, inside = true, s.text
			} else if !s.p.null && !hasOut {
				hasOut, outside = true, s.text
			}
		}
		b := map[rune]bool{}
		s.p.bounds(b)
		s.r.bounds(b)
		for _, r := range representatives(b) {
			next := state{s.p.after(r), s.r.after(r), s.text + string(r)}
			if next.r == none {
				continue
			}
			if k := next.p.key + " " + next.r.key; !seen[k] {
				seen[k] = true
				todo = append(todo, next)
			}
		}
	}
	switch {
	case hasIn && hasOut:
		return Some, inside, outside
	case hasIn:
		return All, inside, ""
	}
	return None, "", outside
}

// representatives are one rune of each part that bounds b leave whole, a readable one where the part has one.
func representatives(b map[rune]bool) []rune {
	at := make([]rune, 0, len(b)+1)
	for r := range b {
		if r <= maxRune {
			at = append(at, r)
		}
	}
	slices.Sort(at)
	var out []rune
	for i, lo := range at {
		hi := rune(maxRune)
		if i+1 < len(at) {
			hi = at[i+1] - 1
		}
		pick := lo
		for _, w := range []rune{'a', 'x', 'A', '1'} {
			if w >= lo && w <= hi {
				pick = w
				break
			}
		}
		out = append(out, pick)
	}
	// readable ones first: the first path found is the one shown
	rank := func(r rune) int {
		switch {
		case r >= 'a' && r <= 'z':
			return 0
		case r >= '0' && r <= '9', r >= 'A' && r <= 'Z':
			return 1
		case r == '/' || r == '.' || r == '-' || r == '_':
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b rune) int { return rank(a) - rank(b) })
	return out
}

const maxRune = 0x10FFFF
