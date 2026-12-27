package memgraph

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// The matching of a call's URL template (network_expr.go) to a route's full path: a small automaton reads the template
// (a constant text byte by byte, a value or a hole as one symbol), each node once per set of automaton states it is
// reached in.
//
// The automaton is the normaliser and matcher of the network run. A call's path is what follows the
// host: a leading scheme and host ("https://h") are not compared, nor is a value standing before the path's first
// "/" (a base URL whose host nothing states); the query and the fragment are not part of the path; a trailing slash is
// not compared. A value fills one path segment, or with constant text one segment together (".../file-" + id +
// ".json"), and never holds a "/". A route's segments are constant, a parameter ({id}, {id:[0-9]+}, :id) or a
// catch-all that takes the rest of the path, none of it included ({rest...}, *, *name, **); a segment holding the
// "<dynamic>" of a prefix that is no constant is dynamic.

// pathMode is what a path automaton decides.
type pathMode uint8

const (
	modeRoute  pathMode = iota // the path matches the route from the start
	modeSuffix                 // the path, holding no value, ends with the route (its constant end after a dynamic prefix)
	modeConst                  // the path has a segment holding constant text, or is the root
)

// phase is where an automaton state is in the URL.
type phase uint8

const (
	phStart   phase = iota // nothing read
	phScheme               // in a scheme, before "://"
	phColon1               // read the scheme's ":"
	phColon2               // read ":/"
	phSlash1               // read a leading "/": the path's, or the first of "//host"
	phHost                 // in the host
	phLeadVal              // read a leading value: a base URL, before the path's first "/"
	phSeg                  // at the start of path segment i
	phConst                // in segment i, k bytes of the route's constant segment read
	phParam                // in segment i, a route parameter's
	phSkip                 // in a path segment the suffix skips
	phDone                 // matched: the rest is a catch-all's, or the query or fragment
	phText                 // (modeConst) in the path; text: a constant byte read
	phCatch                // (a matched state's sub) a catch-all took the rest of the path
)

// pstate is one automaton state. i is a node of the route trie: at a segment's start (phSeg) the node the segments
// read so far reach, in a parameter (phParam) the node whose edge it reads, in constant text (phConst) the node the
// segment leaves, buf holding its text read so far (its child is found by the whole text where the segment ends); a matched state (phDone) keeps the
// state it matched in (sub, i, k), or (sub phCatch) the catch-all node that took the rest of the path.
type pstate struct {
	ph   phase
	sub  phase
	i    uint32
	k    uint16
	buf  string // (phConst) the constant text of the segment read so far
	tmpl bool   // a route parameter or catch-all took part
	cnt  uint8  // (modeSuffix) path segments skipped, up to 1
	text bool   // (modeConst) a constant byte of the path read
}

// pathAuto reads a URL shape against the routes of a trie (none, in modeConst): one automaton for every route, each
// state at the trie node of every route sharing the segments read.
type pathAuto struct {
	a    *exprArena
	mode pathMode
	t    *routeTrie // modeSuffix: the trie of the routes' tails (routeTries)
	memo map[string][]pstate
}

// segStart is the states a path segment starting at trie node i leads to before it reads anything, in modeSuffix at
// the root also the skipping of it (a tail is entered at any count of segments skipped: its need is checked where it
// matches).
func (p *pathAuto) segStart(s pstate) []pstate {
	if p.mode == modeSuffix && s.ph == phSeg && s.i == 0 {
		return []pstate{{ph: phSkip, cnt: s.cnt}, s}
	}
	return []pstate{s}
}

// boundary visits the paths a path ending at trie node n matches: those ending at n (a parameter took part when
// tmpl), and every path under a catch-all child of n (a catch-all takes part).
func (p *pathAuto) boundary(n uint32, tmpl bool, visit func(trieEnd, bool)) {
	nd := &p.t.nodes[n]
	for _, e := range nd.ends {
		visit(e, tmpl)
	}
	for _, c := range nd.catchAlls {
		for _, e := range p.t.nodes[c].under {
			visit(e, true)
		}
	}
}

// accept visits the paths state s matches at the end of the path (the text's end, a query, a fragment), each with
// whether a parameter or catch-all took part; in modeSuffix only the tails whose need the segments skipped meet.
func (p *pathAuto) accept(s pstate, visit func(trieEnd, bool)) {
	if p.mode == modeSuffix {
		inner := visit
		visit = func(e trieEnd, tmpl bool) {
			if s.cnt >= e.need {
				inner(e, tmpl)
			}
		}
	}
	switch s.ph {
	case phDone:
		if s.sub == phCatch {
			for _, e := range p.t.nodes[s.i].under {
				visit(e, true)
			}
			return
		}
		p.accept(pstate{ph: s.sub, i: s.i, k: s.k, buf: s.buf, tmpl: s.tmpl, cnt: s.cnt}, visit)
	case phHost, phSlash1, phStart: // the root path
		if p.mode == modeRoute {
			for _, e := range p.t.nodes[0].ends {
				visit(e, false)
			}
		}
	case phLeadVal: // a value alone: one path segment
		if p.mode != modeRoute {
			return
		}
		root := &p.t.nodes[0]
		for _, c := range root.catchAlls {
			for _, e := range p.t.nodes[c].under {
				visit(e, true)
			}
		}
		for _, c := range root.params {
			for _, e := range p.t.nodes[c].ends {
				visit(e, true)
			}
		}
	case phSeg:
		if p.mode == modeSuffix && s.i == 0 {
			return
		}
		p.boundary(s.i, s.tmpl, visit)
	case phConst:
		if c, ok := p.t.nodes[s.i].consts[s.buf]; ok {
			p.boundary(c, s.tmpl, visit)
		}
	case phParam:
		p.boundary(s.i, true, visit)
	}
}

// matches reports whether state s matches some path at the end of the path.
func (p *pathAuto) matches(s pstate) bool {
	if p.mode == modeConst {
		return p.end(s)
	}
	found := false
	p.accept(s, func(trieEnd, bool) { found = true })
	return found
}

// done is the matched state of s, which matches at a query, a fragment or the text's end (matches).
func done(s pstate) pstate {
	if s.ph == phDone {
		return s
	}
	return pstate{ph: phDone, sub: s.ph, i: s.i, k: s.k, buf: s.buf, tmpl: s.tmpl, cnt: s.cnt}
}

// enterPath is the states at the path's first segment.
func (p *pathAuto) enterPath(s pstate) []pstate {
	if p.mode == modeConst {
		return []pstate{{ph: phText, text: s.text}}
	}
	return p.segStart(pstate{ph: phSeg, tmpl: s.tmpl, cnt: s.cnt})
}

// end reports whether state s (modeConst) accepts at the end of the path: constant text, or the root.
func (p *pathAuto) end(s pstate) bool {
	switch s.ph {
	case phDone, phHost, phSlash1, phStart:
		return true
	case phText: // constant text, or a path of slashes only (the root)
		return s.text || s.k == 0
	}
	return false
}

// step are the states after state s reads byte c, or (value) a value.
func (p *pathAuto) step(s pstate, c byte, value bool) []pstate {
	p.a.matchSteps++
	stop := !value && (c == '?' || c == '#')
	switch s.ph {
	case phStart:
		var out []pstate
		switch {
		case value:
			out = append(out, pstate{ph: phLeadVal}, pstate{ph: phScheme})
			if p.mode == modeConst {
				out = append(out, pstate{ph: phText, k: 1})
			}
		case c == '/':
			out = append(out, pstate{ph: phSlash1})
		case stop:
			if p.matches(s) {
				out = append(out, done(s))
			}
		default:
			out = append(out, pstate{ph: phScheme})
			for _, e := range p.enterPath(s) {
				out = append(out, p.step(e, c, false)...)
			}
		}
		return out
	case phScheme:
		switch {
		case value:
			return []pstate{s}
		case c == ':':
			return []pstate{s, {ph: phColon1}}
		case c == '/' || stop:
			return nil
		}
		return []pstate{s}
	case phColon1:
		if !value && c == '/' {
			return []pstate{{ph: phColon2}}
		}
		return nil
	case phColon2:
		if !value && c == '/' {
			return []pstate{{ph: phHost}}
		}
		return nil
	case phSlash1:
		var out []pstate
		if !value && c == '/' {
			out = append(out, pstate{ph: phHost})
		}
		for _, e := range p.enterPath(s) {
			out = append(out, p.step(e, c, value)...)
		}
		return out
	case phHost:
		switch {
		case value:
			return []pstate{s}
		case c == '/':
			return p.enterPath(s)
		case stop:
			if p.matches(s) {
				return []pstate{done(s)}
			}
			return nil
		}
		return []pstate{s}
	case phLeadVal:
		switch {
		case value:
			return []pstate{s}
		case c == '/':
			return p.enterPath(s)
		}
		// not a base URL: the value is the path's first segment's, or a part of it
		var out []pstate
		for _, e := range p.enterPath(pstate{}) {
			for _, v := range p.step(e, 0, true) {
				out = append(out, p.step(v, c, false)...)
			}
		}
		return out
	case phDone:
		return []pstate{s}
	case phText:
		switch {
		case value:
			return []pstate{{ph: phText, k: 1, text: s.text}}
		case stop:
			if p.matches(s) {
				return []pstate{done(s)}
			}
			return nil
		case c == '/':
			return []pstate{s}
		}
		return []pstate{{ph: phText, k: s.k, text: true}}
	case phSkip:
		switch {
		case value || stop:
			return nil
		case c == '/':
			cnt := s.cnt
			if cnt < 1 {
				cnt++
			}
			return p.segStart(pstate{ph: phSeg, cnt: cnt})
		}
		return []pstate{s}
	}
	if stop {
		if p.matches(s) {
			return []pstate{done(s)}
		}
		return nil
	}
	if value && p.mode == modeSuffix {
		return nil // a suffix is matched only on a path holding no value
	}
	switch s.ph {
	case phSeg:
		nd := &p.t.nodes[s.i]
		var out []pstate
		for _, x := range nd.catchAlls {
			out = append(out, pstate{ph: phDone, sub: phCatch, i: x, tmpl: true, cnt: s.cnt})
		}
		for _, x := range nd.params {
			if !value && c == '/' {
				out = append(out, p.segStart(pstate{ph: phSeg, i: x, tmpl: true, cnt: s.cnt})...)
			} else {
				out = append(out, pstate{ph: phParam, i: x, tmpl: true, cnt: s.cnt})
			}
		}
		if !value && c != '/' && len(nd.consts) > 0 {
			out = append(out, pstate{ph: phConst, i: s.i, buf: string(c), tmpl: s.tmpl, cnt: s.cnt})
		}
		return out
	case phConst:
		switch {
		case value:
			return nil
		case c == '/':
			if x, ok := p.t.nodes[s.i].consts[s.buf]; ok {
				return p.segStart(pstate{ph: phSeg, i: x, tmpl: s.tmpl, cnt: s.cnt})
			}
			return nil
		}
		return []pstate{{ph: phConst, i: s.i, buf: s.buf + string(c), tmpl: s.tmpl, cnt: s.cnt}}
	case phParam:
		if !value && c == '/' {
			return p.segStart(pstate{ph: phSeg, i: s.i, tmpl: true, cnt: s.cnt})
		}
		return []pstate{s}
	}
	return nil
}

// read are the states after reading shape e from states in.
func (p *pathAuto) read(e texpr, in []pstate) []pstate {
	if len(in) == 0 {
		return nil
	}
	key := strconv.FormatUint(uint64(e), 10) + "|" + statesKey(in)
	if out, ok := p.memo[key]; ok {
		return out
	}
	n := p.a.node(e)
	var out []pstate
	switch n.kind {
	case exprLit:
		out = in
		for i := 0; i < len(n.text) && len(out) > 0; i++ {
			out = p.stepAll(out, n.text[i], false)
		}
	case exprVal, exprHole:
		out = p.stepAll(in, 0, true)
	case exprCat:
		out = in
		for _, k := range n.kids {
			out = p.read(k, out)
		}
	}
	p.memo[key] = out
	return out
}

// stepAll are the states after each of in reads one symbol.
func (p *pathAuto) stepAll(in []pstate, c byte, value bool) []pstate {
	var out []pstate
	for _, s := range in {
		out = append(out, p.step(s, c, value)...)
	}
	return uniqueStates(out)
}

// accepts reports whether a text shape e makes is accepted (modeConst).
func (p *pathAuto) accepts(e texpr) bool {
	for _, s := range p.read(e, []pstate{{}}) {
		if p.end(s) {
			return true
		}
	}
	return false
}

// matched visits each path of the trie a text shape e makes matches, once per state it matches in, with whether it
// matches with no parameter or catch-all taking part (constant).
func (p *pathAuto) matched(e texpr, visit func(end trieEnd, constant bool)) {
	for _, s := range p.read(e, []pstate{{}}) {
		p.accept(s, func(end trieEnd, tmpl bool) { visit(end, !tmpl) })
	}
}

func uniqueStates(ss []pstate) []pstate {
	slices.SortFunc(ss, func(a, b pstate) int {
		switch {
		case a.ph != b.ph:
			return int(a.ph) - int(b.ph)
		case a.sub != b.sub:
			return int(a.sub) - int(b.sub)
		case a.i != b.i:
			return cmp.Compare(a.i, b.i)
		case a.k != b.k:
			return int(a.k) - int(b.k)
		case a.tmpl != b.tmpl:
			return boolInt(a.tmpl) - boolInt(b.tmpl)
		case a.cnt != b.cnt:
			return int(a.cnt) - int(b.cnt)
		case a.buf != b.buf:
			return strings.Compare(a.buf, b.buf)
		}
		return boolInt(a.text) - boolInt(b.text)
	})
	return slices.Compact(ss)
}

func statesKey(ss []pstate) string {
	var b strings.Builder
	for _, s := range ss {
		b.WriteString(strconv.Itoa(int(s.ph)) + "." + strconv.Itoa(int(s.sub)) + "." + strconv.FormatUint(uint64(s.i), 10) + "." + strconv.Itoa(int(s.k)) + "." +
			strconv.Itoa(boolInt(s.tmpl)) + strconv.Itoa(int(s.cnt)) + strconv.Itoa(boolInt(s.text)) + "." + strconv.Quote(s.buf) + ";")
	}
	return b.String()
}
