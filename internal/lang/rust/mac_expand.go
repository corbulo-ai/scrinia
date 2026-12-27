package rust

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Expansion: a macro's rules applied to an invocation's tokens, the result placed as text after the file's own
// (each expansion parsed alone, its offsets beyond the file's end), with the origin of every token kept so sites map
// back to the file: a token the caller wrote stands at its own span, the macro's at the invocation's.

// errNoRule is a macro whose rules none match the invocation (rustc refuses it; the index leaves it unexpanded).
var errNoRule = errors.New("no rule of the macro matches the invocation")

// fragCache checks fragments with the grammar, memoised per fragment kind and text.
type fragCache struct {
	ctx  context.Context
	g    *treesitter.Grammar
	memo map[[2]string]bool
	err  error
}

func newFragCache(ctx context.Context, g *treesitter.Grammar) *fragCache {
	return &fragCache{ctx: ctx, g: g, memo: map[[2]string]bool{}}
}

// fragWrappers place a fragment's text where the grammar reads one fragment of its kind.
var fragWrappers = map[string][2]string{
	"expr":      {"fn __f(){ let _ = (", "); }"},
	"expr_2021": {"fn __f(){ let _ = (", "); }"},
	"ty":        {"type __T = ", ";"},
	"path":      {"type __T = ", ";"},
	"pat":       {"fn __f(){ match () { ", " => {} } }"},
	"pat_param": {"fn __f(){ match () { ", " => {} } }"},
	"stmt":      {"fn __f(){ ", " ; }"},
	"item":      {"", ""},
	"meta":      {"#[", "] fn __f(){}"},
}

// check reports whether toks are exactly one fragment of kind frag.
func (c *fragCache) check(frag string, toks []tt) bool {
	text := render(toks)
	k := [2]string{frag, text}
	if v, ok := c.memo[k]; ok {
		return v
	}
	v := c.parse(frag, text)
	c.memo[k] = v
	return v
}

func (c *fragCache) parse(frag, text string) bool {
	w, ok := fragWrappers[frag]
	if !ok {
		return false
	}
	src := w[0] + text + w[1]
	tr, err := treesitter.Parse(c.ctx, c.g, []byte(src))
	if err != nil {
		if c.err == nil {
			c.err = err
		}
		return false
	}
	defer func() {
		if err := tr.Close(); err != nil && c.err == nil {
			c.err = err
		}
	}()
	root := tr.Root()
	if root.HasError() {
		return false
	}
	kind := func(n treesitter.Node) string { return c.g.KindName(n.Kind()) }
	start, end := uint32(len(w[0])), uint32(len(w[0])+len(text))
	switch frag {
	case "item":
		return oneItem(root, kind, src)
	case "stmt":
		// one statement of the block (the wrapper's own `;` an empty statement after it, or the end of a let)
		fn, ok := root.NamedChild(0)
		if !ok || fn.NamedChildCount() == 0 {
			return false
		}
		block, ok := fn.NamedChild(fn.NamedChildCount() - 1)
		if !ok || kind(block) != "block" {
			return false
		}
		n := 0
		for i := range block.NamedChildCount() {
			if ch, ok := block.NamedChild(i); ok && ch.Start() < end {
				switch kind(ch) {
				case "line_comment", "block_comment", "empty_statement", "attribute_item":
				default:
					n++
				}
			}
		}
		return n == 1
	case "expr", "expr_2021":
		// the parenthesised text is one expression: a parenthesized_expression, never a tuple
		p := findSpan(root, start-1, end+1)
		return p != nil && kind(*p) == "parenthesized_expression"
	case "ty", "path":
		ty := findSpan(root, start, end)
		if ty == nil {
			return false
		}
		if frag == "path" {
			switch kind(*ty) {
			case "type_identifier", "scoped_type_identifier", "generic_type", "primitive_type":
				return true
			}
			return false
		}
		return true
	case "pat", "pat_param":
		p := findSpan(root, start, end)
		if p == nil {
			return false
		}
		return frag == "pat" || kind(*p) != "or_pattern"
	}
	return true
}

// fragItemKinds are the grammar's statements that are items (the Reference's Item, "Items"): a let, an expression
// statement or an empty statement is none, though source_file holds them too.
var fragItemKinds = map[string]bool{"const_item": true, "macro_definition": true, "mod_item": true, "foreign_mod_item": true,
	"struct_item": true, "union_item": true, "enum_item": true, "type_item": true, "function_item": true,
	"function_signature_item": true, "impl_item": true, "trait_item": true, "use_declaration": true,
	"extern_crate_declaration": true, "static_item": true}

// oneItem reports whether root (a source_file) is one item, as rustc's item parser reads one: outer attributes, then
// one item; a macro invocation is an item when it is `path!{…}` or `path!(…);` / `path![…];` (MacroInvocationSemi:
// a brace call takes no `;`, the others need theirs). An attribute after the item is not part of it.
func oneItem(root treesitter.Node, kind func(treesitter.Node) string, src string) bool {
	n := 0
	for i := range root.NamedChildCount() {
		ch, ok := root.NamedChild(i)
		if !ok {
			return false
		}
		switch k := kind(ch); {
		case k == "line_comment" || k == "block_comment":
		case k == "attribute_item":
			if n > 0 {
				return false
			}
		case fragItemKinds[k]:
			n++
		case k == "macro_invocation": // no `;` after it: an item only with braces
			if !macroBraced(ch, kind, src) {
				return false
			}
			n++
		case k == "expression_statement": // `path!(…);`: an item with parentheses or brackets
			m, ok := ch.NamedChild(0)
			if !ok || ch.NamedChildCount() != 1 || kind(m) != "macro_invocation" || macroBraced(m, kind, src) {
				return false
			}
			n++
		default:
			return false
		}
	}
	return n == 1
}

// macroBraced reports whether macro invocation m's token tree (its last child, in src) is braced.
func macroBraced(m treesitter.Node, kind func(treesitter.Node) string, src string) bool {
	ch, ok := m.NamedChild(m.NamedChildCount() - 1)
	return ok && kind(ch) == "token_tree" && src[ch.Start()] == '{'
}

// findSpan is the outermost named node spanning exactly [start, end).
func findSpan(n treesitter.Node, start, end uint32) *treesitter.Node {
	if n.Start() == start && n.End() == end {
		return &n
	}
	for i := range n.NamedChildCount() {
		c, ok := n.NamedChild(i)
		if !ok || c.Start() > start || c.End() < end {
			continue
		}
		if r := findSpan(c, start, end); r != nil {
			return r
		}
	}
	return nil
}

// apply expands one invocation: the first rule whose matcher matches args, transcribed (ctx: the expansion's
// hygiene context; crateTok: what $crate becomes; call: the invocation's span).
func (c *fragCache) apply(def *macroDef, args []tt, call span, ctx uint32, crateTok string) ([]tt, error) {
	m := &matcher{check: c.check}
	for _, r := range def.rules {
		b, ok := m.match(r.matcher, args)
		if !ok {
			continue
		}
		tr := &transcriber{b: b, call: call, ctx: ctx, crate: crateTok}
		out := tr.run(r.transcriber, nil)
		if len(tr.errors) > 0 {
			return nil, fmt.Errorf("%s!: %s", def.name, tr.errors[0])
		}
		return out, c.err
	}
	if c.err != nil {
		return nil, c.err
	}
	return nil, fmt.Errorf("%s!: %w", def.name, errNoRule)
}

// placed is one token of an expansion's text: its span in the extended text and what it stands for.
type placed struct {
	start, end uint32
	org        span
	expanded   bool
	ctx        uint32
}

// placeTokens renders token trees as text starting at offset base, recording each token's placement.
func placeTokens(ts []tt, base uint32) ([]byte, []placed) {
	var b []byte
	var out []placed
	var walk func(ts []tt)
	put := func(text string, t tt) {
		// tokens are separated by a space, but a metavariable stays one token (`$x`, `$(`) and so does
		// `macro_rules!` (the grammar's token): a macro_rules! the expansion defines
		if len(b) > 0 && b[len(b)-1] != '$' && (text != "!" || !strings.HasSuffix(string(b), "macro_rules")) {
			b = append(b, ' ')
		}
		s := base + uint32(len(b))
		b = append(b, text...)
		out = append(out, placed{start: s, end: base + uint32(len(b)), org: t.org, expanded: t.expanded, ctx: t.ctx})
	}
	walk = func(ts []tt) {
		for _, t := range ts {
			if t.kind != tkGroup {
				put(t.text, t)
				continue
			}
			put(t.text, t)
			walk(t.kids)
			put(closer(t.text), t)
		}
	}
	walk(ts)
	return b, out
}

// withOrigin sets the origin of tokens lexed from the file itself: each stands at its own span.
func withOrigin(ts []tt) []tt {
	for i := range ts {
		ts[i].org = span{ts[i].start, ts[i].end}
		if ts[i].kind == tkGroup {
			ts[i].kids = withOrigin(ts[i].kids)
		}
	}
	return ts
}

// segment is one expansion placed in a file's extended text.
type segment struct {
	base, end uint32 // its span in the extended text
	call      span   // the invocation's span in the file
	at        span   // an invocation in a body: its span in the extended text (zero for an item's)
	line      uint32 // the invocation's line
	cond      *cond  // the condition of the definition it expanded by (a cfg-conditional macro_rules!)
	depth     int    // its expansion depth (1: of an invocation in the file's own text)
	toks      []placed
}

// origin is what a span of the extended text stands for in the file: a span of the file, and whether the span is
// (in part) the macro's own tokens (then it is the invocation's span).
func (s *segment) origin(start, end uint32) (span, bool) {
	i := sort.Search(len(s.toks), func(i int) bool { return s.toks[i].end > start })
	lo, hi := uint32(0), uint32(0)
	first := true
	for ; i < len(s.toks) && s.toks[i].start < end; i++ {
		p := s.toks[i]
		if p.expanded {
			return s.call, true
		}
		if first || p.org.start < lo {
			lo = p.org.start
		}
		if first || p.org.end > hi {
			hi = p.org.end
		}
		first = false
	}
	if first {
		return s.call, true
	}
	return span{lo, hi}, false
}

// ctxAt is the hygiene context of the token at offset off of the extended text (0: the caller's).
func (s *segment) ctxAt(off uint32) uint32 {
	i := sort.Search(len(s.toks), func(i int) bool { return s.toks[i].end > off })
	if i < len(s.toks) && s.toks[i].start <= off {
		return s.toks[i].ctx
	}
	return 0
}

// relex lexes text ext[start:end] of an expansion again (an invocation inside an expansion), each token taking
// the origin and context of the placed token it lies on.
func (s *segment) relex(ext []byte, start, end uint32) ([]tt, error) {
	ts, err := lexTrees(ext, start, end)
	if err != nil {
		return nil, err
	}
	var fix func(ts []tt) []tt
	fix = func(ts []tt) []tt {
		for i := range ts {
			j := sort.Search(len(s.toks), func(k int) bool { return s.toks[k].end > ts[i].start })
			if j < len(s.toks) && s.toks[j].start <= ts[i].start {
				p := s.toks[j]
				ts[i].org, ts[i].expanded, ts[i].ctx = p.org, p.expanded, p.ctx
			} else {
				ts[i].org, ts[i].expanded = s.call, true
			}
			if ts[i].kind == tkGroup {
				ts[i].kids = fix(ts[i].kids)
			}
		}
		return ts
	}
	return fix(ts), nil
}

// normalizeExpansion rewrites what an expansion may hold that the grammar does not read, keeping its declarations
// the same: an empty generic parameter list after `impl` (`impl<> T for X`, rustc accepts it; std's marker_impls!
// writes it when its optional bounds are absent); the toolchain's unstable const-trait forms (`const impl`,
// `const unsafe impl`, `[const] Trait`, `~const Trait`: constness is not a shape, as dirSource blanks them in its
// files); a #[doc = …] whose value is a macro call (the doc text is not a declaration).
func normalizeExpansion(ts []tt) []tt {
	out := ts[:0:0]
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		next := func(k int) string {
			if i+k < len(ts) {
				return ts[i+k].text
			}
			return ""
		}
		switch {
		case t.text == "<" && i > 0 && ts[i-1].text == "impl" && next(1) == ">":
			i++
			continue
		case t.text == "const" && t.kind == tkIdent && (next(1) == "impl" || next(1) == "unsafe" && next(2) == "impl" ||
			next(1) == "trait"):
			continue
		case t.kind == tkGroup && t.text == "[" && len(t.kids) == 1 && t.kids[0].text == "const" &&
			(i == 0 || ts[i-1].text != "#"):
			continue
		case t.text == "~" && next(1) == "const":
			i++
			continue
		case t.text == "#" && i+1 < len(ts) && ts[i+1].kind == tkGroup && ts[i+1].text == "[" && docMacro(ts[i+1].kids):
			i++
			continue
		}
		if t.kind == tkGroup {
			t.kids = normalizeExpansion(t.kids)
		}
		out = append(out, t)
	}
	return out
}

// docMacro reports an attribute's contents `doc = m!(…)`: a doc whose value a macro computes.
func docMacro(kids []tt) bool {
	return len(kids) >= 3 && kids[0].text == "doc" && kids[1].text == "=" && kids[2].kind != tkLiteral
}
