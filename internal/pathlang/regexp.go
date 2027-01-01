package pathlang

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
)

// The regular expressions of JavaScript, without flags, as far as a set of whole texts can state them: groups, alternatives, classes,
// quantifiers, lookahead, ^ at the beginning and $. What is not (a reference back, a look behind, \b) is an error, never read as
// something else.

// Regexp is the set of texts that JavaScript expression s matches from beginning to end.
func Regexp(s string) (*Lang, error) {
	p := &parser{in: []rune(s)}
	n, err := p.alternatives()
	if err == nil && p.at < len(p.in) {
		err = fmt.Errorf("%q is left over", string(p.in[p.at:]))
	}
	if err != nil {
		return nil, fmt.Errorf("pathlang: expression %q: %w", s, err)
	}
	return n.lang(empty)
}

type node struct {
	kind     nodeKind
	set      []rune
	subs     []*node
	min, max int // repeat; max -1: no end
}

type nodeKind uint8

const (
	kClass nodeKind = iota
	kSeq
	kAlt
	kRepeat
	kAhead    // (?=…)
	kNotAhead // (?!…)
	kEnd
)

// most is the highest count of a repetition that is written out.
const most = 100

var errInside = errors.New("a lookahead or an end inside a repetition is not read")

// lang is the set of the texts that n matches the beginning of with the rest in k.
func (n *node) lang(k *Lang) (*Lang, error) {
	switch n.kind {
	case kClass:
		return cat(class(n.set), k), nil
	case kSeq:
		for _, s := range slices.Backward(n.subs) {
			var err error
			if k, err = s.lang(k); err != nil {
				return nil, err
			}
		}
		return k, nil
	case kAlt:
		out := none
		for _, s := range n.subs {
			l, err := s.lang(k)
			if err != nil {
				return nil, err
			}
			out = or(out, l)
		}
		return out, nil
	case kAhead, kNotAhead:
		l, err := n.subs[0].lang(all)
		if err != nil {
			return nil, err
		}
		if n.kind == kNotAhead {
			l = not(l)
		}
		return and(l, k), nil
	case kEnd:
		return and(empty, k), nil
	case kRepeat:
		if b := n.subs[0].single(); b != nil {
			n = &node{kind: kRepeat, subs: []*node{b}, min: n.min, max: n.max}
		}
		if n.subs[0].looks() {
			if n.max != 1 {
				return nil, errInside
			}
			l, err := n.subs[0].lang(k)
			if err != nil || n.min == 1 {
				return l, err
			}
			return or(l, k), nil
		}
		one, err := n.subs[0].lang(empty)
		if err != nil {
			return nil, err
		}
		out := empty
		if n.max < 0 {
			out = star(one)
		}
		for i := n.max; i > n.min; i-- {
			out = or(empty, cat(one, out))
		}
		for range n.min {
			out = cat(one, out)
		}
		return cat(out, k), nil
	}
	return nil, fmt.Errorf("pathlang: node of kind %d", n.kind)
}

// single is n as one class where it is one character with lookaheads for one character before it: (?!-)[^/] is every character but
// both. nil: it is not of that form.
func (n *node) single() *node {
	for n.kind == kSeq && len(n.subs) == 1 {
		n = n.subs[0]
	}
	if n.kind == kClass {
		return n
	}
	if n.kind != kSeq || len(n.subs) < 2 {
		return nil
	}
	last := n.subs[len(n.subs)-1].single()
	if last == nil {
		return nil
	}
	set := last.set
	for _, s := range n.subs[:len(n.subs)-1] {
		if s.kind != kAhead && s.kind != kNotAhead {
			return nil
		}
		c := s.subs[0].single()
		if c == nil {
			return nil
		}
		keep := c.set
		if s.kind == kNotAhead {
			keep = invert(keep)
		}
		set = invert(ordered(append(invert(set), invert(keep)...))) // in both
	}
	return &node{kind: kClass, set: set}
}

func (n *node) looks() bool {
	return n.kind == kAhead || n.kind == kNotAhead || n.kind == kEnd || slices.ContainsFunc(n.subs, (*node).looks)
}

type parser struct {
	in []rune
	at int
}

func (p *parser) peek() rune {
	if p.at < len(p.in) {
		return p.in[p.at]
	}
	return -1
}

func (p *parser) has(s string) bool {
	r := []rune(s)
	if p.at+len(r) > len(p.in) || !slices.Equal(p.in[p.at:p.at+len(r)], r) {
		return false
	}
	p.at += len(r)
	return true
}

func (p *parser) alternatives() (*node, error) {
	alt := &node{kind: kAlt}
	for {
		s, err := p.sequence()
		if err != nil {
			return nil, err
		}
		alt.subs = append(alt.subs, s)
		if !p.has("|") {
			break
		}
	}
	if len(alt.subs) == 1 {
		return alt.subs[0], nil
	}
	return alt, nil
}

func (p *parser) sequence() (*node, error) {
	seq := &node{kind: kSeq}
	for p.at < len(p.in) && p.peek() != '|' && p.peek() != ')' {
		if p.peek() == '^' {
			if p.at != 0 {
				return nil, errors.New("^ inside is not read")
			}
			p.at++
			continue
		}
		n, err := p.term()
		if err != nil {
			return nil, err
		}
		seq.subs = append(seq.subs, n)
	}
	return seq, nil
}

func (p *parser) term() (*node, error) {
	n, err := p.atom()
	if err != nil {
		return nil, err
	}
	min, max := 1, 1
	switch {
	case p.has("*"):
		min, max = 0, -1
	case p.has("+"):
		max = -1
	case p.has("?"):
		min = 0
	case p.peek() == '{':
		end := slices.Index(p.in[p.at:], '}')
		var ok bool
		if end > 0 {
			min, max, ok = counts(string(p.in[p.at+1 : p.at+end]))
		}
		if !ok {
			return nil, errors.New("{ is not read here")
		}
		p.at += end + 1
	default:
		return n, nil
	}
	p.has("?") // as few as possible: the same whole texts
	return &node{kind: kRepeat, subs: []*node{n}, min: min, max: max}, nil
}

// counts reads {2}, {2,} and {2,5}.
func counts(s string) (min, max int, ok bool) {
	lo, hi, two := s, "", false
	for i, r := range s {
		if r == ',' {
			lo, hi, two = s[:i], s[i+1:], true
			break
		}
	}
	min, err := strconv.Atoi(lo)
	if err != nil || min > most {
		return 0, 0, false
	}
	switch {
	case !two:
		return min, min, true
	case hi == "":
		return min, -1, true
	}
	max, err = strconv.Atoi(hi)
	return min, max, err == nil && max >= min && max <= most
}

func (p *parser) atom() (*node, error) {
	switch r := p.peek(); r {
	case '(':
		p.at++
		kind := kSeq
		switch {
		case p.has("?:"):
		case p.has("?="):
			kind = kAhead
		case p.has("?!"):
			kind = kNotAhead
		case p.peek() == '?':
			return nil, errors.New("a group of this form is not read")
		}
		in, err := p.alternatives()
		if err != nil {
			return nil, err
		}
		if !p.has(")") {
			return nil, errors.New("a group has no end")
		}
		return &node{kind: kind, subs: []*node{in}}, nil
	case '[':
		p.at++
		return p.class()
	case '.':
		p.at++
		return &node{kind: kClass, set: invert([]rune{'\n', '\n', '\r', '\r', 0x2028, 0x2029})}, nil
	case '$':
		p.at++
		return &node{kind: kEnd}, nil
	case '\\':
		p.at++
		set, err := p.escape()
		return &node{kind: kClass, set: set}, err
	case '*', '+', '?', '{', '}', ']':
		return nil, fmt.Errorf("%q is not read here", string(r))
	default:
		p.at++
		return &node{kind: kClass, set: []rune{r, r}}, nil
	}
}

var (
	digits = []rune{'0', '9'}
	words  = []rune{'0', '9', 'A', 'Z', '_', '_', 'a', 'z'}
	spaces = []rune{'\t', '\r', ' ', ' ', 0xa0, 0xa0, 0x1680, 0x1680, 0x2000, 0x200a, 0x2028, 0x2029, 0x202f, 0x202f, 0x205f, 0x205f, 0x3000, 0x3000, 0xfeff, 0xfeff}
)

// escape is the set a backslash and what follows it stand for.
func (p *parser) escape() ([]rune, error) {
	r := p.peek()
	p.at++
	switch r {
	case -1:
		return nil, errors.New("a backslash is the last character")
	case 'd':
		return digits, nil
	case 'D':
		return invert(digits), nil
	case 'w':
		return words, nil
	case 'W':
		return invert(words), nil
	case 's':
		return spaces, nil
	case 'S':
		return invert(spaces), nil
	case 'n':
		return []rune{'\n', '\n'}, nil
	case 't':
		return []rune{'\t', '\t'}, nil
	case 'r':
		return []rune{'\r', '\r'}, nil
	}
	if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
		return nil, fmt.Errorf("\\%c is not read", r)
	}
	return []rune{r, r}, nil
}

func (p *parser) class() (*node, error) {
	negated := p.has("^")
	var set []rune
	for !p.has("]") {
		r := p.peek()
		if r < 0 {
			return nil, errors.New("a class has no end")
		}
		p.at++
		one := []rune{r, r}
		if r == '\\' {
			var err error
			if one, err = p.escape(); err != nil {
				return nil, err
			}
		}
		if p.peek() == '-' && p.at+1 < len(p.in) && p.in[p.at+1] != ']' && len(one) == 2 && one[0] == one[1] {
			p.at++
			hi := p.peek()
			p.at++
			if hi == '\\' {
				to, err := p.escape()
				if err != nil {
					return nil, err
				}
				if len(to) != 2 || to[0] != to[1] {
					return nil, errors.New("a range to a class is not read")
				}
				hi = to[0]
			}
			if hi < one[0] {
				return nil, errors.New("a range runs backward")
			}
			one = []rune{one[0], hi}
		}
		set = append(set, one...)
	}
	set = ordered(set)
	if negated {
		set = invert(set)
	}
	return &node{kind: kClass, set: set}, nil
}

// ordered is set with its ranges ascending and apart.
func ordered(set []rune) []rune {
	type span struct{ lo, hi rune }
	var ss []span
	for i := 0; i < len(set); i += 2 {
		ss = append(ss, span{set[i], set[i+1]})
	}
	slices.SortFunc(ss, func(a, b span) int { return int(a.lo - b.lo) })
	var out []rune
	for _, s := range ss {
		if n := len(out); n > 0 && s.lo <= out[n-1]+1 {
			out[n-1] = max(out[n-1], s.hi)
		} else {
			out = append(out, s.lo, s.hi)
		}
	}
	return out
}

func invert(set []rune) []rune {
	var out []rune
	lo := rune(0)
	for i := 0; i < len(set); i += 2 {
		if set[i] > lo {
			out = append(out, lo, set[i]-1)
		}
		lo = set[i+1] + 1
	}
	if lo <= maxRune {
		out = append(out, lo, maxRune)
	}
	return out
}
