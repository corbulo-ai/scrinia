package rust

import (
	"strings"
)

// Matching and transcription (the Reference, "Macros By Example": "Metavariables", "Repetitions", "Transcribing").

// bnode is what a metavariable is bound to: a fragment's token trees (depth 0), or per repetition iteration a node.
type bnode struct {
	frag string
	toks []tt
	reps []*bnode
	rep  bool
}

// fragChecker reports whether token trees are exactly one fragment of the kind (the grammar parses them whole).
type fragChecker func(frag string, toks []tt) bool

// matcher matches one rule's matcher against an invocation's token trees.
type matcher struct {
	check fragChecker
}

// match matches the elements against the whole of ts, binding metavariables.
func (m *matcher) match(els []mel, ts []tt) (map[string]*bnode, bool) {
	b := map[string]*bnode{}
	end, ok := m.seq(els, ts, 0, nil, b)
	return b, ok && end == len(ts)
}

// follow is the set of token texts that may stand right after a sequence (nil: anything; the group's end is
// always allowed).
type follow map[string]bool

// elFirst is the set of token texts an element can start with (nil: any).
func elFirst(e mel) follow {
	switch e.kind {
	case melTok:
		return follow{e.tok.text: true}
	case melGroup:
		return follow{e.tok.text: true}
	case melFrag, melRep, melCrate, melMeta:
	}
	return nil
}

// seq matches els from ts[pos:], returning the position after the match. fl is what may follow the sequence.
func (m *matcher) seq(els []mel, ts []tt, pos int, fl follow, b map[string]*bnode) (int, bool) {
	for k, e := range els {
		next := fl
		if k+1 < len(els) {
			next = elFirst(els[k+1])
		}
		var ok bool
		pos, ok = m.one(e, ts, pos, next, b)
		if !ok {
			return pos, false
		}
	}
	return pos, true
}

// one matches element e at ts[pos].
func (m *matcher) one(e mel, ts []tt, pos int, next follow, b map[string]*bnode) (int, bool) {
	switch e.kind {
	case melTok:
		if pos < len(ts) && ts[pos].kind != tkGroup && ts[pos].text == e.tok.text {
			return pos + 1, true
		}
		return pos, false
	case melGroup:
		if pos >= len(ts) || ts[pos].kind != tkGroup || ts[pos].text != e.tok.text {
			return pos, false
		}
		end, ok := m.seq(e.kids, ts[pos].kids, 0, nil, b)
		return pos + 1, ok && end == len(ts[pos].kids)
	case melFrag:
		end, ok := m.frag(e.frag, ts, pos, next)
		if !ok {
			return pos, false
		}
		b[e.name] = &bnode{frag: e.frag, toks: ts[pos:end]}
		return end, true
	case melRep:
		return m.rep(e, ts, pos, next, b)
	case melCrate, melMeta:
	}
	return pos, false
}

// rep matches a repetition greedily: as many iterations as match (one at most for ?), separated by its separator.
func (m *matcher) rep(e mel, ts []tt, pos int, next follow, b map[string]*bnode) (int, bool) {
	// what may follow an iteration: the separator, another iteration, or what follows the repetition
	var inner follow
	if next != nil && len(e.kids) > 0 && elFirst(e.kids[0]) != nil {
		inner = follow{}
		for k := range next {
			inner[k] = true
		}
		if e.sep != nil {
			inner[e.sep.text] = true
		}
		for k := range elFirst(e.kids[0]) {
			inner[k] = true
		}
	}
	var iters []map[string]*bnode
	for {
		start := pos
		if len(iters) > 0 && e.sep != nil {
			if pos >= len(ts) || ts[pos].text != e.sep.text || ts[pos].kind == tkGroup {
				break
			}
			start = pos + 1
		}
		ib := map[string]*bnode{}
		end, ok := m.seq(e.kids, ts, start, inner, ib)
		if !ok || end == start && len(e.kids) > 0 {
			break
		}
		iters = append(iters, ib)
		pos = end
		if e.op == '?' {
			break
		}
	}
	if e.op == '+' && len(iters) == 0 {
		return pos, false
	}
	for _, name := range repNames(e.kids) {
		n := &bnode{rep: true}
		for _, ib := range iters {
			n.reps = append(n.reps, ib[name])
		}
		b[name] = n
	}
	return pos, true
}

// repNames are the metavariables a repetition's body binds (at any depth).
func repNames(els []mel) []string {
	var out []string
	for _, e := range els {
		switch e.kind {
		case melFrag:
			out = append(out, e.name)
		case melGroup, melRep:
			out = append(out, repNames(e.kids)...)
		case melTok, melCrate, melMeta:
		}
	}
	return out
}

// frag matches one fragment at ts[pos], returning its end.
func (m *matcher) frag(kind string, ts []tt, pos int, next follow) (int, bool) {
	if pos > len(ts) {
		return pos, false
	}
	switch kind {
	case "tt":
		return pos + 1, pos < len(ts)
	case "ident":
		return pos + 1, pos < len(ts) && ts[pos].kind == tkIdent && ts[pos].text != "_"
	case "lifetime":
		return pos + 1, pos < len(ts) && ts[pos].kind == tkLifetime
	case "literal":
		if pos < len(ts) && (ts[pos].kind == tkLiteral || ts[pos].text == "true" || ts[pos].text == "false") {
			return pos + 1, true
		}
		if pos+1 < len(ts) && ts[pos].text == "-" && ts[pos+1].kind == tkLiteral {
			return pos + 2, true
		}
		return pos, false
	case "block":
		return pos + 1, pos < len(ts) && ts[pos].kind == tkGroup && ts[pos].text == "{"
	case "vis":
		return visEnd(ts, pos), true
	}
	if kind == "item" {
		return m.item(ts, pos, next)
	}
	// a `;` where a statement starts is the empty statement, and the parser stops there (axum's `$($stmt:stmt)*`
	// reads `a(); b;` as a(), ;, b, ;)
	if kind == "stmt" && pos < len(ts) && isSemi(ts[pos]) {
		return pos + 1, true
	}
	// an expression, type, path or pattern: as far as its grammar goes, read forward once (fragExtent), then parsed
	// whole; what follows it must continue the matcher (no other end is tried)
	if extentKinds[kind] {
		end, ok := fragExtent(kind, ts, pos)
		if !ok || end < len(ts) && next != nil && !next[ts[end].text] || !m.check(kind, ts[pos:end]) {
			return pos, false
		}
		return end, true
	}
	// a statement or an attribute's meta: the longest prefix that may be followed by what follows and that parses
	// whole (a statement's trailing `;` is decided by the item grammar)
	for end := len(ts); end > pos; end-- {
		if end < len(ts) && next != nil && !next[ts[end].text] {
			continue
		}
		// a statement is taken without its trailing `;`, but an item statement that requires one keeps it (the
		// Reference: "stmt: a Statement without the trailing semicolon (except for item statements that require
		// semicolons)")
		if kind == "stmt" && isSemi(ts[end-1]) && !m.check("item", ts[pos:end]) {
			continue
		}
		if m.check(kind, ts[pos:end]) {
			return end, true
		}
	}
	return pos, false
}

// item matches an item fragment at ts[pos] as rustc's item parser reads one: it parses one item and stops where the
// item's grammar ends — the first prefix ending in a `;` or a delimited group (itemLast) that is one whole item —
// with no backtracking: a match that what follows the fragment does not continue fails. A longer prefix that is
// also one item (`m!{}` before `;`, an item before an attribute) is never taken.
func (m *matcher) item(ts []tt, pos int, next follow) (int, bool) {
	for end := pos + 1; end <= len(ts); end++ {
		if !itemLast(ts[end-1]) || !m.check("item", ts[pos:end]) {
			continue
		}
		if end < len(ts) && next != nil && !next[ts[end].text] {
			return pos, false
		}
		return end, true
	}
	return pos, false
}

func isSemi(t tt) bool { return t.kind == tkPunct && t.text == ";" }

// itemLast reports whether t may be the last token tree of an item fragment: a `;` or a delimited group. Every
// statement of the grammar the item check parses with (tree-sitter-rust's _statement, which source_file repeats)
// ends with `;`, `)`, `]` or `}`, so text ending in any other token never parses whole as one, and is not parsed: a
// repetition of n items over L tokens would otherwise parse every one of its L prefixes per item.
func itemLast(t tt) bool {
	return t.kind == tkGroup || isSemi(t)
}

// visEnd is the end of a (possibly empty) visibility at ts[pos]: pub, pub(crate|self|super), pub(in path).
func visEnd(ts []tt, pos int) int {
	if pos >= len(ts) || ts[pos].text != "pub" || ts[pos].kind != tkIdent {
		return pos
	}
	if pos+1 < len(ts) && ts[pos+1].kind == tkGroup && ts[pos+1].text == "(" && len(ts[pos+1].kids) > 0 {
		switch ts[pos+1].kids[0].text {
		case "crate", "self", "super", "in":
			return pos + 2
		}
	}
	return pos + 1
}

// render writes token trees as text, tokens separated by spaces.
func render(ts []tt) string {
	var b strings.Builder
	var walk func(ts []tt)
	walk = func(ts []tt) {
		for _, t := range ts {
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "$") && (t.text != "!" || !strings.HasSuffix(b.String(), "macro_rules")) {
				b.WriteByte(' ')
			}
			if t.kind != tkGroup {
				b.WriteString(t.text)
				continue
			}
			b.WriteString(t.text)
			walk(t.kids)
			b.WriteString(" " + closer(t.text))
		}
	}
	walk(ts)
	return b.String()
}
