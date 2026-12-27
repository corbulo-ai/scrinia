package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Body-position invocations (the Reference, "Macros By Example": a macro in expression or statement position)
// expand in the declaration walk, which walks every body for its closures: the expansion is placed as the body of
// a function, `fn __rsx_expansion() { … }`, parsed alone, and its closures declared; the body translation reads the
// same expansion — as a block in expression position, its statements spliced into the enclosing block in statement
// position (a `let` the caller names stays visible after it). std's own macro forms (vec!, format!, …) keep their
// hand translation (stdMacro).

// expansionFn is the function (or impl) an expansion in a body (or an impl or trait body) is placed in.
const expansionFn = "__rsx_expansion"

// wrapKind is what an expansion is placed in: a function's body (statements) or an impl's (associated items).
type wrapKind uint8

const (
	wrapFn wrapKind = iota
	wrapImpl
)

// expandBody expands invocation n of a body in module mod; the expansion's block, false when it does not expand
// (unresolved, std's own form, no matching rule, the recursion limit, an expansion that does not parse).
func (fw *fragWriter) expandBody(n treesitter.Node, mod string) (treesitter.Node, bool) {
	return fw.expandIn(n, mod, wrapFn)
}

// expandIn expands invocation n in module mod placed in a wrapper of kind wk; the wrapper's body.
func (fw *fragWriter) expandIn(n treesitter.Node, mod string, wk wrapKind) (treesitter.Node, bool) {
	fe := fw.fe
	if fe.env == nil {
		return treesitter.Node{}, false
	}
	p, ok := fw.child(n, "macro")
	if !ok {
		return treesitter.Node{}, false
	}
	path := strings.Join(strings.Fields(fw.w.text(p)), "")
	if stdMacro(path) != "" || isCfgSelect(path) {
		return treesitter.Node{}, false
	}
	key := span{n.Start(), n.End()}
	if segs, done := fe.byCall[key]; done {
		if len(segs) != 1 {
			return treesitter.Node{}, false
		}
		return fw.segRoot(segs[0], wk)
	}
	depth := fw.depthOf(n.Start())
	pos := n.Start()
	if s := fe.segAt(pos); s != nil {
		o, _ := fe.origin(s.call.start, s.call.end)
		pos = o.start
	}
	cands := fe.env.resolve(path, mod, fe.seqAt(pos), fe.usesIn(fw.p, mod))
	if len(cands) != 1 || cands[0].cond != nil {
		// unresolved, or a macro defined differently under conditions: a body cannot hold both (stays opaque)
		return treesitter.Node{}, false
	}
	if cands[0].def.splicesFile() {
		fe.env.fail("include-not-read")
		return treesitter.Node{}, false
	}
	if cands[0].def.builtin() {
		return treesitter.Node{}, false // rustc's own meaning, not the placeholder rule: the body translates it (stdMacro)
	}
	if depth >= fe.env.limit {
		fe.env.fail("recursion-limit")
		return treesitter.Node{}, false
	}
	if fe.full() {
		fe.env.fail("expansion-size")
		return treesitter.Node{}, false
	}
	args, err := fe.args(n.Start(), n.End())
	if err != nil {
		fe.env.fail("unreadable-invocation")
		return treesitter.Node{}, false
	}
	call, _ := fe.origin(n.Start(), n.End())
	fe.env.ctxN++
	out, err := fe.env.frag.apply(cands[0].def, args, call, fe.env.ctxN, crateToken(cands[0].def.crate, fe.env.unit))
	if err != nil {
		fe.env.fail("no-matching-rule")
		return treesitter.Node{}, false
	}
	own := func(t tt) tt { t.org, t.expanded = call, true; return t }
	body := own(tt{kind: tkGroup, text: "{", kids: out})
	wrapped := []tt{own(tt{kind: tkIdent, text: "fn"}), own(tt{kind: tkIdent, text: expansionFn}),
		own(tt{kind: tkGroup, text: "("}), body}
	if wk == wrapImpl {
		wrapped = []tt{own(tt{kind: tkIdent, text: "impl"}), own(tt{kind: tkIdent, text: expansionFn}), body}
	}
	base := uint32(len(fe.ext)) + 1
	text, toks := placeTokens(normalizeExpansion(wrapped), base)
	s := &segment{base: base, end: base + uint32(len(text)), call: call, at: key, line: fw.w.line(n.Start()), toks: toks, depth: depth + 1}
	fe.ext = append(append(fe.ext, '\n'), text...)
	fe.segs = append(fe.segs, s)
	fw.src, fw.w.src = fe.ext, fe.ext
	root, ok := fw.segRoot(s, wk)
	if !ok {
		fe.env.fail("expansion-does-not-parse")
		fe.segs = fe.segs[:len(fe.segs)-1]
		return treesitter.Node{}, false
	}
	fe.byCall[key] = []*segment{s}
	if wk == wrapFn {
		fe.bodies[key] = true
	}
	fe.expanded[key] = true
	return root, true
}

// segRoot parses a body expansion once (the tree kept until the fragment is written) and returns its block (the
// expansion function's body); false when it does not parse.
func (fw *fragWriter) segRoot(s *segment, wk wrapKind) (treesitter.Node, bool) {
	if b, done := fw.segBlocks[s]; done {
		return b.n, b.ok
	}
	tr, err := parseSegment(fw.ctx, fw.p.lang.grammar, fw.fe, s)
	if err != nil {
		fw.err = err
		return treesitter.Node{}, false
	}
	fw.trees = append(fw.trees, tr)
	fw.w.placed(s, tr.Root())
	var b segBlock
	want := "function_item"
	if wk == wrapImpl {
		want = "impl_item"
	}
	if fn, ok := tr.Root().NamedChild(0); ok && !tr.Root().HasError() && fw.w.kind(fn) == want {
		b.n, b.ok = fw.child(fn, "body")
	}
	if fw.segBlocks == nil {
		fw.segBlocks = map[*segment]segBlock{}
	}
	fw.segBlocks[s] = b
	return b.n, b.ok
}

// segBlock is a body expansion's block, parsed.
type segBlock struct {
	n  treesitter.Node
	ok bool
}

// depthOf is the expansion depth of offset off (0 in the file's own text).
func (fw *fragWriter) depthOf(off uint32) int {
	if s := fw.fe.segAt(off); s != nil {
		return s.depth
	}
	return 0
}

// usesIn are the use leaves of module mod among the file's (a body's invocations name imported macros).
func (fe *fileExp) usesIn(p *plan, mod string) []useFact {
	var out []useFact
	for _, u := range fe.head.Uses {
		scope := fe.modPath
		if u.Parent >= 0 {
			chain := append(p.inlineChain(fe.head, u.Parent), u.Parent)
			scope = modJoin(fe.modPath, inlineNames(fe.head, chain)...)
		}
		if scope == mod {
			out = append(out, u)
		}
	}
	return out
}

// bindsIn are the use leaves of module mod among the file's, and its extern crates as one-segment use leaves (a
// path through a re-export resolves by them).
func (fe *fileExp) bindsIn(p *plan, mod string) []useFact {
	out := fe.usesIn(p, mod)
	for _, x := range fe.head.Externs {
		scope := fe.modPath
		if x.Parent >= 0 {
			chain := append(p.inlineChain(fe.head, x.Parent), x.Parent)
			scope = modJoin(fe.modPath, inlineNames(fe.head, chain)...)
		}
		if scope == mod {
			out = append(out, useFact{Path: []string{x.Name}, Alias: x.Alias, Vis: x.Vis, Cfg: x.Cfg, Parent: x.Parent})
		}
	}
	return out
}
