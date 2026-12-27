package rust

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// walker reads one tree's header facts and counts every node on its construct row.
type walker struct {
	t     *treesitter.Tree
	g     *treesitter.Grammar
	h     *header
	lines []uint32
	rowOf map[treesitter.Kind]uint16 // the kind row of every named kind
	f     struct{ name, alias, path, list, body, value, arguments, argument, left, macro treesitter.Field }
	ctx   context.Context
	extra *cond // the condition of the cfg_select! arm being read (nil outside one)
	// src is the text nodes are read from when it is the file's extended text (expansions after the file's end); fe
	// maps those offsets back to the file
	src []byte
	fe  *fileExp
	// segRoots are the roots of the expansions parsed, by segment
	segRoots map[*segment]treesitter.Node
	// stdUses are derive attributes naming std derives by bare names, held until the walk's uses are read
	stdUses []stdDeriveUse
	// externGaps are the ERROR spans of the extern types read (externTypeAt), which are no syntax gap;
	// externRows the row each extern type's counted node (by its start) is counted on
	externGaps map[[2]uint32]bool
	externRows map[uint32]uint16
	// gates are the attribute macros (by their attribute item's start) that are their item's presence condition:
	// markGates fills it per scope before the scope's items are read
	gates map[uint32]bool
	blank blankText // the parse buffer of the cfg_select! arms
}

// readHeader parses content and reads its header. A parse the runtime refuses (or a cancelled ctx) is an error:
// the unit's recorded failure.
func (l *Language) readHeader(ctx context.Context, content []byte) (h *header, err error) {
	g := l.grammar
	w, err := l.newWalker(ctx, lang.LineStarts(content))
	if err != nil {
		return nil, err
	}
	tr, err := treesitter.Parse(ctx, g, content)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	w.t = tr
	w.h.Rows[rSourceFile]++
	fileCfg, err := w.scope(tr.Root(), -1)
	if err != nil {
		return nil, err
	}
	w.h.FileCfg = fileCfg
	w.shadowedDerives(nil)
	for _, gp := range tr.Gaps() {
		if !gp.Missing && w.externGaps[[2]uint32{gp.Start, gp.End}] {
			continue // an extern type the grammar does not parse, read by externTypeAt
		}
		missing := ""
		if gp.Missing {
			missing = g.KindName(gp.Kind)
		}
		w.h.Gaps = append(w.h.Gaps, gap{Start: gp.Start, End: gp.End, Line: w.line(gp.Start), Missing: missing})
		w.h.Rows[rSyntaxGap]++
	}
	return w.h, nil
}

// newWalker is a header walker with the grammar's fields and rows bound.
func (l *Language) newWalker(ctx context.Context, lines []uint32) (*walker, error) {
	g := l.grammar
	w := &walker{g: g, h: newHeader(), lines: lines, rowOf: map[treesitter.Kind]uint16{}, ctx: ctx}
	var errs []error
	for name, dst := range map[string]*treesitter.Field{"name": &w.f.name, "alias": &w.f.alias, "path": &w.f.path,
		"list": &w.f.list, "body": &w.f.body, "value": &w.f.value, "arguments": &w.f.arguments, "argument": &w.f.argument, "left": &w.f.left,
		"macro": &w.f.macro} {
		id, err := g.Field(name)
		errs = append(errs, err)
		*dst = id
	}
	for _, r := range table {
		if r.kind == "" || r.Name != r.kind {
			continue
		}
		k, err := g.Named(r.kind)
		errs = append(errs, err)
		w.rowOf[k] = r.No
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("grammar %s: %w", g.Name(), err)
	}
	return w, nil
}

// segmentFacts reads an expansion's items (tree tr) as header facts and adds them to h under scope parent: its
// top-level facts take the scope, the condition extra and the invocation's line.
func (l *Language) segmentFacts(ctx context.Context, tr *treesitter.Tree, h *header, parent int32, extra *cond, line uint32) error {
	w, err := l.newWalker(ctx, nil)
	if err != nil {
		return err
	}
	w.t = tr
	if _, err := w.scope(tr.Root(), -1); err != nil {
		return err
	}
	w.shadowedDerives(h.Uses)
	th := w.h
	off := int32(len(h.Mods))
	par := func(p int32) int32 {
		if p < 0 {
			return parent
		}
		return p + off
	}
	top := func(p int32, c *cond) *cond {
		if p < 0 {
			return and(extra, c)
		}
		return c
	}
	for _, m := range th.Mods {
		m.Cfg, m.Parent, m.Line = top(m.Parent, m.Cfg), par(m.Parent), line
		h.Mods = append(h.Mods, m)
	}
	for _, x := range th.Items {
		x.Cfg, x.Parent, x.Line = top(x.Parent, x.Cfg), par(x.Parent), line
		h.Items = append(h.Items, x)
	}
	for _, x := range th.Uses {
		x.Cfg, x.Parent, x.Line = top(x.Parent, x.Cfg), par(x.Parent), line
		h.Uses = append(h.Uses, x)
	}
	for _, x := range th.Externs {
		x.Cfg, x.Parent, x.Line = top(x.Parent, x.Cfg), par(x.Parent), line
		h.Externs = append(h.Externs, x)
	}
	for _, x := range th.Defs {
		x.Cfg, x.Parent, x.Line = top(x.Parent, x.Cfg), par(x.Parent), line
		h.Defs = append(h.Defs, x)
	}
	for _, x := range th.Calls {
		x.Cfg, x.Parent, x.Line = top(x.Parent, x.Cfg), par(x.Parent), line
		h.Calls = append(h.Calls, x)
	}
	for _, x := range th.Derives {
		x.Cfg, x.Parent, x.Line = top(x.Parent, x.Cfg), par(x.Parent), line
		h.Derives = append(h.Derives, x)
	}
	for _, s := range th.MacroScopes {
		h.MacroScopes = append(h.MacroScopes, par(s))
	}
	h.Hidden = append(h.Hidden, th.Hidden...)
	return nil
}

func (w *walker) kind(n treesitter.Node) string { return w.g.KindName(n.Kind()) }
func (w *walker) text(n treesitter.Node) string {
	if w.src != nil {
		return string(w.src[n.Start():n.End()])
	}
	return string(w.t.Text(n))
}

// line is the 1-based line of offset off.
func (w *walker) line(off uint32) uint32 {
	if w.fe != nil && off >= w.fe.size {
		return w.fe.lineOf(w.lines, off)
	}
	return uint32(sort.Search(len(w.lines), func(i int) bool { return w.lines[i] > off }))
}

// scope reads the items of a source file or an inline module's body (parent: the module, -1 for the file). Outer
// attributes are siblings before their item; the inner attributes' cfg predicates are returned (the scope's own
// condition).
func (w *walker) scope(n treesitter.Node, parent int32) (*cond, error) {
	var pending []treesitter.Node // outer attributes not yet attached to an item
	var inner *cond
	w.markGates(n)
	for i := range n.ChildCount() {
		c, ok := n.Child(i)
		if !ok || !c.IsNamed() {
			continue
		}
		switch w.kind(c) {
		case "attribute_item":
			pending = append(pending, c)
			continue
		case "inner_attribute_item":
			inner = and(inner, w.innerAttr(c, parent))
			continue
		case "line_comment", "block_comment", "shebang":
			w.countAll(c, true)
			continue
		}
		if c.IsError() || c.IsMissing() {
			w.attrsPending(pending)
			pending = nil
			continue
		}
		if m, ok := semiMacro(c, w.kind); ok {
			if row, ok := w.rowOf[c.Kind()]; ok {
				w.h.Rows[row]++ // the statement wrapper the grammar gives `name!(…);` is counted, its call read
			}
			c = m
		}
		if err := w.item(c, pending, parent); err != nil {
			return nil, err
		}
		pending = nil
	}
	w.attrsPending(pending)
	return inner, nil
}

// item reads one item with its outer attributes: modules, use and extern crate items, and the names every other
// item declares; the item's construct rows are counted (bodies and initialisers pending, the rest translated).
func (w *walker) item(n treesitter.Node, attrs []treesitter.Node, parent int32) error {
	e := w.attrsOf(attrs, w.kind(n) != "macro_invocation")
	e.cfg = and(w.extra, e.cfg)
	e.macroUse = w.hasAttrNamed(attrs, "macro_use")
	switch w.kind(n) {
	case "mod_item":
		return w.mod(n, e, parent)
	case "use_declaration":
		w.h.Rows[rUse]++
		arg, ok := n.Field(w.f.argument)
		if !ok {
			return nil // a syntax gap stands in its place
		}
		w.use(arg, nil, useFact{Vis: w.visibility(n), Cfg: e.cfg, Parent: parent})
	case "extern_crate_declaration":
		w.h.Rows[rExternCrate]++
		x := externFact{Vis: w.visibility(n), Cfg: e.cfg, Parent: parent, Start: n.Start(), End: n.End(), Line: w.line(n.Start())}
		if nm, ok := n.Field(w.f.name); ok {
			x.Name = w.text(nm)
		}
		if al, ok := n.Field(w.f.alias); ok {
			x.Alias = w.text(al)
		}
		x.MacroUse = e.macroUse
		w.h.Externs = append(w.h.Externs, x)
	case "macro_invocation":
		if p, ok := n.Field(w.f.macro); ok && isCfgSelect(w.text(p)) {
			if arms, ok := cfgSelectArms(n, w.t.Source(), w.kind); ok {
				w.h.Rows[rMacroCall]++ // cfg_select!: its arms' items are read with their conditions
				return w.cfgSelect(arms, e.cfg, parent)
			}
		}
		if p, ok := n.Field(w.f.macro); ok && stdMacro(w.text(p)) == "thread_local" {
			w.h.Rows[stdMacroRows["thread_local"]]++ // its statics are names of the scope (R10 row 381)
			for _, s := range threadLocalNames(w.text(n)) {
				w.h.Items = append(w.h.Items, itemFact{Name: s[0], Kind: itemStatic, Vis: visOrPrivate(s[1]), Parent: parent,
					Cfg: e.cfg, Start: n.Start(), End: n.End(), Line: w.line(n.Start())})
			}
			return nil
		}
		w.h.MacroScopes = append(w.h.MacroScopes, parent)
		w.hide(n, w.rowOf[n.Kind()])
		if p, ok := n.Field(w.f.macro); ok {
			w.h.Calls = append(w.h.Calls, macroCallFact{Path: strings.Join(strings.Fields(w.text(p)), ""), Parent: parent,
				Cfg: e.cfg, Start: n.Start(), End: n.End(), Line: w.line(n.Start())})
		}
		w.countAll(n, false)
	case "foreign_mod_item":
		if body, ok := n.Field(w.f.body); ok {
			w.foreignItems(body, e, parent) // first: its extern types are counted on their own row
		}
		w.countItem(n)
	default:
		w.countItem(n)
		w.named(n, e, attrs, parent)
		w.macroFacts(n, e, attrs, parent)
	}
	return nil
}

// discriminantRepr is the integer type a repr attribute among attrs names ("" none).
func (w *walker) discriminantRepr(attrs []treesitter.Node) string {
	for _, it := range attrs {
		if _, name, _ := w.attribute(it); name != "repr" {
			continue
		}
		a, err := w.readAttr(it)
		if err != nil {
			continue // an unreadable attribute is recorded by countAttr
		}
		for _, t := range a.args {
			if t.kind == 'i' && t.text != "char" && t.text != "bool" && scalar(t.text) {
				return t.text
			}
		}
	}
	return ""
}

// macroFacts records a macro_rules! definition and the derives of a struct, enum or union.
func (w *walker) macroFacts(n treesitter.Node, e effect, attrs []treesitter.Node, parent int32) {
	switch w.kind(n) {
	case "macro_definition":
		d := macroDefFact{Parent: parent, Cfg: e.cfg, Export: w.hasAttrNamed(attrs, "macro_export"), Start: n.Start(), End: n.End(),
			Line: w.line(n.Start())}
		if nm, ok := n.Field(w.f.name); ok {
			d.Name = w.text(nm)
		}
		w.h.Defs = append(w.h.Defs, d)
	case "struct_item", "enum_item", "union_item":
		for _, it := range attrs {
			if _, name, _ := w.attribute(it); name != "derive" {
				continue
			}
			a, err := w.readAttr(it)
			if err != nil {
				continue // an unreadable derive stays hidden (recorded by countAttr)
			}
			f := deriveFact{Parent: parent, Cfg: e.cfg, Start: n.Start(), End: n.End(), Line: w.line(n.Start()), AttrStart: it.Start(),
				AttrEnd: it.End(), Repr: w.discriminantRepr(attrs)}
			for _, t := range a.args {
				if t.kind == 'i' {
					f.Names = append(f.Names, t.text)
				}
			}
			w.h.Derives = append(w.h.Derives, f)
		}
	}
}

// hasAttrNamed reports an outer attribute of the given path among attrs.
func (w *walker) hasAttrNamed(attrs []treesitter.Node, name string) bool {
	for _, it := range attrs {
		if _, n, _ := w.attribute(it); n == name {
			return true
		}
	}
	return false
}

// mod reads a module item; an inline module's body is a scope of its own.
func (w *walker) mod(n treesitter.Node, e effect, parent int32) error {
	m := modFact{Parent: parent, Vis: w.visibility(n), Start: n.Start(), End: n.End(), Line: w.line(n.Start()), MacroUse: e.macroUse}
	if nm, ok := n.Field(w.f.name); ok {
		m.Name = w.text(nm)
	}
	for _, p := range e.paths {
		m.Paths = append(m.Paths, pathFact{Path: p.path, When: p.when})
	}
	body, inline := n.Field(w.f.body)
	m.Inline = inline
	idx := int32(len(w.h.Mods))
	w.h.Mods = append(w.h.Mods, m)
	if !inline {
		w.h.Rows[rModOutOfLine]++
		w.h.Mods[idx].Cfg = e.cfg
		return nil
	}
	w.h.Rows[rMod]++
	w.h.Rows[rDeclList]++
	inner, err := w.scope(body, idx)
	if err != nil {
		return err
	}
	w.h.Mods[idx].Cfg = and(e.cfg, inner)
	return nil
}

// visOf is a visibility modifier's meaning: pub, pub(self) (its module only, as with none), or restricted.
func visOf(text string) vis {
	switch strings.Join(strings.Fields(text), "") {
	case "pub":
		return visPub
	case "pub(self)":
		return visPrivate
	}
	return visRestricted
}

// visibility is an item's visibility modifier.
func (w *walker) visibility(n treesitter.Node) vis { return visOrPrivate(w.visText(n)) }

// visText is an item's visibility modifier as written ("" for none).
func (w *walker) visText(n treesitter.Node) string {
	for i := range n.NamedChildCount() {
		c, ok := n.NamedChild(i)
		if ok && w.kind(c) == "visibility_modifier" {
			return w.text(c)
		}
	}
	return ""
}

// visOrPrivate is a written visibility modifier's meaning, private when none is written.
func visOrPrivate(text string) vis {
	if text == "" {
		return visPrivate
	}
	return visOf(text)
}

// cfgSelect reads the items of a cfg_select!'s arms, each under its arm's condition (and the invocation's own).
func (w *walker) cfgSelect(arms []cfgArm, outer *cond, parent int32) error {
	prev := w.extra
	defer func() { w.extra = prev }()
	for _, a := range arms {
		tr, err := reparseItems(w.ctx, w.g, &w.blank, w.t.Source(), a.start, a.end)
		if err != nil {
			return err
		}
		w.extra = and(outer, a.cond)
		_, err = w.scope(tr.Root(), parent)
		if cerr := tr.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// placed records the root of expansion s, parsed.
func (w *walker) placed(s *segment, root treesitter.Node) {
	if w.segRoots == nil {
		w.segRoots = map[*segment]treesitter.Node{}
	}
	w.segRoots[s] = root
}
