package rust

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// define reads a macro_rules! definition from its text and adds it at the walk's position.
func (w *walkCtx) define(fe *fileExp, v visit, ix int) {
	df := fe.head.Defs[ix]
	if !w.p.target.holds(and(v.cond, df.Cfg)) {
		return
	}
	def, err := readMacro(fe.ext, df.Start, df.End)
	if err != nil {
		w.env.fail("unreadable-definition")
		return
	}
	def.crate = w.env.unit
	sd := &scopedDef{def: def, seq: w.env.seq, scope: w.modPath(fe, v, df.Parent), cond: df.Cfg}
	w.env.defs[def.name] = append(w.env.defs[def.name], sd)
	if df.Export {
		w.env.exported[def.name] = def
	}
}

// args are an invocation's token trees (its last group's contents), with their origins.
func (fe *fileExp) args(start, end uint32) ([]tt, error) {
	var ts []tt
	var err error
	if s := fe.segAt(start); s != nil {
		ts, err = s.relex(fe.ext, start, end)
	} else {
		ts, err = lexTrees(fe.ext, start, end)
		ts = withOrigin(ts)
	}
	if err != nil {
		return nil, err
	}
	if len(ts) == 0 || ts[len(ts)-1].kind != tkGroup {
		return nil, fmt.Errorf("an invocation without its token tree")
	}
	return ts[len(ts)-1].kids, nil
}

// call expands an item-position invocation where it stands.
func (w *walkCtx) call(fe *fileExp, v visit, ix, d int) {
	c := fe.head.Calls[ix]
	if !w.p.target.holds(and(v.cond, c.Cfg)) {
		return
	}
	mod := w.modPath(fe, v, c.Parent)
	cands := w.env.resolve(c.Path, mod, w.env.seq, w.usesOf(fe, c.Parent))
	if len(cands) == 0 {
		if write := w.procMacro(fe, c.Path, c.Parent); write != nil {
			w.procCall(fe, v, ix, d, write)
			return
		}
		w.env.fail("unresolved")
		return
	}
	if d >= w.env.limit {
		w.env.fail("recursion-limit")
		return
	}
	if fe.full() {
		w.env.fail("expansion-size")
		return
	}
	args, err := fe.args(c.Start, c.End)
	if err != nil {
		w.env.fail("unreadable-invocation")
		return
	}
	call, _ := fe.origin(c.Start, c.End)
	var segs []*segment
	for _, cd := range cands {
		if !w.p.target.holds(cd.cond) {
			continue
		}
		if cd.def.splicesFile() {
			w.env.fail("include-not-read")
			return
		}
		w.env.ctxN++
		out, err := w.env.frag.apply(cd.def, args, call, w.env.ctxN, crateToken(cd.def.crate, w.env.unit))
		if err != nil {
			w.env.fail("no-matching-rule")
			return
		}
		s, ok := w.placeItems(fe, v, out, call, c.Line, c.Parent, and(c.Cfg, cd.cond), d)
		if !ok {
			return
		}
		segs = append(segs, s)
	}
	fe.byCall[span{c.Start, c.End}] = segs
	fe.expanded[span{c.Start, c.End}] = true
}

// procCall expands an item-position invocation of a procedural macro of procMacroTable where it stands: the items
// write states from its arguments.
func (w *walkCtx) procCall(fe *fileExp, v visit, ix, d int, write func([]tt) (string, error)) {
	c := fe.head.Calls[ix]
	args, err := fe.args(c.Start, c.End)
	if err != nil {
		w.env.fail("unreadable-invocation")
		return
	}
	text, err := write(args)
	if err != nil {
		w.env.fail("unreadable-proc-macro-arguments")
		return
	}
	out, err := lexTrees([]byte(text), 0, uint32(len(text)))
	if err != nil {
		w.err = fmt.Errorf("a procedural macro's stated items do not lex: %w", err)
		return
	}
	call, _ := fe.origin(c.Start, c.End)
	w.env.ctxN++
	out = ownTokens(out, call, w.env.ctxN)
	s, ok := w.placeItems(fe, v, out, call, c.Line, c.Parent, c.Cfg, d)
	if !ok {
		return
	}
	fe.byCall[span{c.Start, c.End}] = []*segment{s}
	fe.expanded[span{c.Start, c.End}] = true
}

// usesOf are the use leaves of scope parent of a file (an invocation's imports in 2018+).
func (w *walkCtx) usesOf(fe *fileExp, parent int32) []useFact {
	var out []useFact
	for _, u := range fe.head.Uses {
		if u.Parent == parent {
			out = append(out, u)
		}
	}
	return out
}

// placeItems places an expansion read as items after the file's text, reads its header facts into the file's
// expanded header (under scope parent and condition cond) and walks them.
func (w *walkCtx) placeItems(fe *fileExp, v visit, out []tt, call span, line uint32, parent int32, cond *cond, d int) (*segment, bool) {
	base := uint32(len(fe.ext)) + 1
	text, toks := placeTokens(normalizeExpansion(out), base)
	s := &segment{base: base, end: base + uint32(len(text)), call: call, line: line, toks: toks, cond: cond, depth: d + 1}
	fe.ext = append(append(fe.ext, '\n'), text...)
	fe.segs = append(fe.segs, s)
	tr, err := parseSegment(w.ctx, w.p.lang.grammar, fe, s)
	if err != nil {
		w.err = err
		return nil, false
	}
	if at := typeTurbofishes(tr.Root(), fe.ext); len(at) > 0 {
		// a turbofish in a type (`[MaybeUninit::<u8>]`, core's impl_Display!): rustc reads it as the plain generic
		// arguments, the grammar does not; its `::` is blanked in place (every token keeps its offset) and the
		// expansion is parsed again
		if err := tr.Close(); err != nil {
			w.err = err
			return nil, false
		}
		for _, i := range at {
			fe.ext[i], fe.ext[i+1] = ' ', ' '
		}
		if tr, err = parseSegment(w.ctx, w.p.lang.grammar, fe, s); err != nil {
			w.err = err
			return nil, false
		}
	}
	defer func() {
		if err := tr.Close(); err != nil && w.err == nil {
			w.err = err
		}
	}()
	if tr.Root().HasError() {
		w.env.fail("expansion-does-not-parse")
		return nil, false
	}
	h := fe.head
	n0 := [4]int{len(h.Mods), len(h.Defs), len(h.Calls), len(h.Derives)}
	if err := w.p.lang.segmentFacts(w.ctx, tr, h, parent, cond, line); err != nil {
		w.err = err
		return nil, false
	}
	w.events(fe, v, eventsOf(h, n0[0], n0[1], n0[2], n0[3]), d+1)
	return s, true
}

// typeTurbofishes are the offsets in src of the `::` of each turbofish the parse of an expansion (root) rejects, when
// every error it holds is one: an error spanning `::` then `<` (generic arguments written with a turbofish where
// the grammar reads a type, which takes them without one). Any other error: none (the expansion does not parse).
func typeTurbofishes(root treesitter.Node, src []byte) []uint32 {
	if !root.HasError() {
		return nil
	}
	var out []uint32
	other := false
	var walk func(n treesitter.Node)
	walk = func(n treesitter.Node) {
		inner := false
		for i := range n.ChildCount() {
			if c, ok := n.Child(i); ok && c.HasError() {
				inner = true
				walk(c)
			}
		}
		if inner {
			return
		}
		s, e := n.Start(), n.End()
		t := bytes.TrimLeft(src[s:e], " ")
		if !bytes.HasPrefix(t, []byte("::")) || !bytes.HasPrefix(bytes.TrimLeft(t[2:], " "), []byte("<")) {
			other = true
			return
		}
		out = append(out, e-uint32(len(t)))
	}
	walk(root)
	if other {
		return nil
	}
	return out
}

// parseSegment parses an expansion alone, in the file's scratch buffer: blank but for it, so its nodes' offsets are
// the extended text's.
func parseSegment(ctx context.Context, g *treesitter.Grammar, fe *fileExp, s *segment) (*treesitter.Tree, error) {
	return fe.scratch().parse(ctx, g, fe.ext, int(s.end), piece{at: int(s.base), text: fe.ext[s.base:s.end]})
}

// blankText is a reusable parse buffer for parts of a text parsed alone at their own offsets (an expansion, a
// macro's arguments, a cfg_select! arm): blank, but for the part (and any wrapper around it) written in while it is
// parsed. The trees keep the text as their source (treesitter.ParseScratch), so the parts of one file share one
// buffer: a buffer the length of the extended text per part grows with the text times its parts, and the trees
// kept them all (rocket 0.5.4's request.rs: 4.5 MB of expansions, a copy per expansion parsed).
type blankText struct {
	b    []byte
	read int // the bytes given to the parser so far: what the parts cost
}

// piece is text written into a blankText at an offset.
type piece struct {
	at   int
	text []byte
}

// parse parses the buffer's first n bytes with the pieces written in, and blanks them again; src is the text the
// pieces were read from (the tree's source). The parse reads from the first piece on: what is before it is blank,
// and an expansion placed after the file's text and every expansion before it costs its own length, not theirs.
func (bt *blankText) parse(ctx context.Context, g *treesitter.Grammar, src []byte, n int, pieces ...piece) (*treesitter.Tree, error) {
	for len(bt.b) < n {
		bt.b = append(bt.b, ' ')
	}
	from := n
	for _, p := range pieces {
		copy(bt.b[p.at:], p.text)
		from = min(from, p.at)
	}
	bt.read += n - from
	tr, err := treesitter.ParseScratch(ctx, g, bt.b[:n], from, src[:min(n, len(src))])
	for _, p := range pieces {
		for i := p.at; i < p.at+len(p.text); i++ {
			bt.b[i] = ' '
		}
	}
	return tr, err
}

// scratch is the file's parse buffer for its parts parsed alone.
func (fe *fileExp) scratch() *blankText {
	if fe.blank == nil {
		fe.blank = &blankText{}
	}
	return fe.blank
}

// copyHeader is a header's copy whose fact lists an expansion may extend.
func copyHeader(h *header) *header {
	c := *h
	c.Mods = append([]modFact(nil), h.Mods...)
	c.Items = append([]itemFact(nil), h.Items...)
	c.Uses = append([]useFact(nil), h.Uses...)
	c.Externs = append([]externFact(nil), h.Externs...)
	c.MacroScopes = append([]int32(nil), h.MacroScopes...)
	c.Defs = append([]macroDefFact(nil), h.Defs...)
	c.Calls = append([]macroCallFact(nil), h.Calls...)
	c.Derives = append([]deriveFact(nil), h.Derives...)
	c.Hidden = append([]hidden(nil), h.Hidden...)
	return &c
}

// stdDeriveNames are the derives rustc builds in (the Reference, "Derive": the std traits).
var stdDeriveNames = map[string]bool{"Clone": true, "Copy": true, "Debug": true, "Default": true, "PartialEq": true,
	"Eq": true, "PartialOrd": true, "Ord": true, "Hash": true}

// deriveCrate is the crate a derive path names: its first segment's (std/core for a std derive path), or for a single
// name its use import in the scope, std's derives otherwise; "" when none says.
func (w *walkCtx) deriveCrate(fe *fileExp, parent int32, path string) (crate, name string) {
	segs := strings.Split(path, "::")
	name = segs[len(segs)-1]
	if len(segs) > 1 {
		first := segs[0]
		if first == "" && len(segs) > 2 {
			first = segs[1]
		}
		if id, ok := w.env.prelude[first]; ok {
			return id, name
		}
		return first, name
	}
	for _, u := range w.usesOf(fe, parent) {
		n := u.Alias
		if n == "" && len(u.Path) > 0 {
			n = u.Path[len(u.Path)-1]
		}
		if !u.Glob && n == name && len(u.Path) >= 2 {
			first := u.Path[0]
			if id, ok := w.env.prelude[first]; ok {
				return id, u.Path[len(u.Path)-1]
			}
			return first, u.Path[len(u.Path)-1]
		}
	}
	for _, x := range fe.head.Externs { // #[macro_use] extern crate serde_derive; (2015)
		if x.MacroUse {
			if id, ok := w.env.prelude[x.Name]; ok && deriveTable[[2]string{w.p.packageName(id), name}] != nil {
				return id, name
			}
		}
	}
	if stdDeriveNames[name] {
		return "core", name
	}
	return "", name
}

// packageName is the package name of crate identity id, the name the derive table keys a crate by: a path
// dependency in the checkout is named by its library unit's identity (<package>/lib), a registry dependency by its
// package name already.
func (p *plan) packageName(id string) string {
	for _, pk := range p.pkgs {
		if pk.lib >= 0 && p.units[pk.lib].id == id {
			return pk.name
		}
	}
	return id
}

// derive expands an item's #[derive(…)]: std derives as rustc writes them, the table's third-party derives as
// declarations; the attribute stays hidden while any of its derives is unknown.
func (w *walkCtx) derive(fe *fileExp, v visit, ix, d int) {
	df := fe.head.Derives[ix]
	if !w.p.target.holds(and(v.cond, df.Cfg)) {
		return
	}
	var ts []tt
	var err error
	if s := fe.segAt(df.Start); s != nil {
		ts, err = s.relex(fe.ext, df.Start, df.End)
	} else {
		ts, err = lexTrees(fe.ext, df.Start, df.End)
	}
	if err != nil {
		w.env.fail("unreadable-derive-item")
		return
	}
	item, err := readDerived(ts)
	if err != nil {
		w.env.fail("unreadable-derive-item")
		return
	}
	if item.discr = df.Repr; item.discr == "" {
		item.discr = "isize" // Reference, "Discriminants": the type of an enum without a primitive representation's
	}
	all := map[string]bool{}
	type named struct{ crate, name string }
	var ns []named
	// a bare std name whose binding is not proven std's — a use of the file may bind it elsewhere
	// (stdDeriveShadowed, the header's own reading) or a #[macro_use] crate may export it: the std reading's impls
	// are written, but the attribute stays (or becomes) a hidden place
	handled, unproven := true, false
	for _, p := range df.Names {
		c, n := w.deriveCrate(fe, df.Parent, p)
		ns = append(ns, named{c, n})
		if c == "core" || c == "std" {
			all[n] = true
			if !strings.Contains(p, "::") && (stdDeriveShadowed(fe.head.Uses, n) || w.env.macroUseOther) {
				handled, unproven = false, true
			}
		}
	}
	for _, n := range ns {
		if n.crate != "core" && n.crate != "std" || !stdDeriveNames[n.name] {
			// a third-party derive (the table's declarations have no bodies) or an unknown one: its generated code's
			// accesses of the item's fields are no rows
			fe.generated[df.Start] = true
		}
	}
	if unproven && !fe.hides(df.AttrStart, df.AttrEnd) {
		fe.head.Hidden = append(fe.head.Hidden, hidden{Start: df.AttrStart, End: df.AttrEnd, Row: rAttrDerive})
	}
	g := &derGen{d: item, all: all}
	var b strings.Builder
	for _, n := range ns {
		switch {
		case (n.crate == "core" || n.crate == "std") && stdDeriveNames[n.name]:
			b.WriteString(stdDeriveText(n.name, item, all))
		case deriveTable[[2]string{w.p.packageName(n.crate), n.name}] != nil:
			b.WriteString(deriveTable[[2]string{w.p.packageName(n.crate), n.name}](g))
		default:
			handled = false
		}
	}
	if b.Len() == 0 {
		return
	}
	text := []byte(b.String())
	out, err := lexTrees(text, 0, uint32(len(text)))
	if err != nil {
		w.err = fmt.Errorf("a derive's expansion does not lex: %w", err)
		return
	}
	attr, _ := fe.origin(df.AttrStart, df.AttrEnd)
	w.env.ctxN++
	out = ownTokens(out, attr, w.env.ctxN)
	s, ok := w.placeItems(fe, v, out, attr, df.Line, df.Parent, df.Cfg, d)
	if !ok {
		return
	}
	fe.byCall[span{df.Start, df.End}] = append(fe.byCall[span{df.Start, df.End}], s)
	if handled {
		fe.expanded[span{df.AttrStart, df.AttrEnd}] = true
	}
}

// ownTokens marks generated tokens as an expansion's own: they stand at span at, in hygiene context ctx.
func ownTokens(ts []tt, at span, ctx uint32) []tt {
	for i := range ts {
		ts[i].org, ts[i].expanded = at, true
		if ts[i].kind == tkIdent || ts[i].kind == tkLiteral {
			ts[i].ctx = ctx
		}
		if ts[i].kind == tkGroup {
			ts[i].kids = ownTokens(ts[i].kids, at, ctx)
		}
	}
	return ts
}

// fill gives a file that defines or invokes no macro its text (the walk read none): the decl walk and bodies read it.
func (fe *fileExp) fill(content []byte) {
	if fe.ext == nil {
		fe.ext, fe.size = content, uint32(len(content))
	}
}
