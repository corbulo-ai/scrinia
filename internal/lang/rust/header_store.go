package rust

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Section kinds of the language (their layout is covered by the language version in every blob header).
const (
	secHeader  = store.SecLanguage + iota // a headerRecord: one file's parse result
	secResolve                            // a resolveRecord: one resolve unit's result
)

// headerRecord is a header in the store layout.
type headerRecord struct {
	Head struct{ FileCfg model.StrIx }
	Mods struct {
		Name, Cfg        []model.StrIx
		Inline, Vis      []uint8
		Parent           []int32
		Start, End, Line []uint32
		Paths            []model.Span
		MacroUse         []uint8
	}
	Paths struct{ Path, When []model.StrIx }
	Items struct {
		Name, Cfg        []model.StrIx
		Kind, Vis        []uint8
		Export           []uint8
		Parent           []int32
		Start, End, Line []uint32
		Variants         []model.Span
	}
	Variants    struct{ Name []model.StrIx }
	MacroScopes struct{ Scope []int32 }
	Uses        struct {
		Segs             []model.Span
		Alias, Cfg       []model.StrIx
		Glob, Vis        []uint8
		Parent           []int32
		Start, End, Line []uint32
	}
	Segs    struct{ Text []model.StrIx }
	Externs struct {
		Name, Alias, Cfg []model.StrIx
		Vis, MacroUse    []uint8
		Parent           []int32
		Start, End, Line []uint32
	}
	Defs struct {
		Name, Cfg        []model.StrIx
		Export           []uint8
		Parent           []int32
		Start, End, Line []uint32
	}
	Calls struct {
		Path, Cfg        []model.StrIx
		Parent           []int32
		Start, End, Line []uint32
	}
	Derives struct {
		Names              []model.Span
		Cfg, Repr          []model.StrIx
		Parent             []int32
		Start, End, Line   []uint32
		AttrStart, AttrEnd []uint32
	}
	DeriveNames struct{ Text []model.StrIx }
	Attrs       struct{ Name, Text []model.StrIx }
	Gaps        struct {
		Start, End, Line []uint32
		Missing          []model.StrIx
	}
	Hidden struct {
		Start, End []uint32
		Row        []uint16
	}
	Rows, Pending struct {
		No []uint16
		N  []int64
	}
	Unread  struct{ Text []model.StrIx }
	Strings model.Strings
}

func (l *Language) headerBlob(h *header) ([]byte, error) {
	r := &headerRecord{}
	in := model.NewInterner(&r.Strings)
	s := in.Intern
	r.Head.FileCfg = s(h.FileCfg.String())
	for _, m := range h.Mods {
		x := &r.Mods
		x.Name, x.Cfg, x.Inline, x.Vis = append(x.Name, s(m.Name)), append(x.Cfg, s(m.Cfg.String())), append(x.Inline, b2u(m.Inline)), append(x.Vis, uint8(m.Vis))
		x.Parent, x.Start, x.End, x.Line = append(x.Parent, m.Parent), append(x.Start, m.Start), append(x.End, m.End), append(x.Line, m.Line)
		x.Paths, x.MacroUse = append(x.Paths, model.Span{Off: uint32(len(r.Paths.Path)), N: uint32(len(m.Paths))}), append(x.MacroUse, b2u(m.MacroUse))
		for _, p := range m.Paths {
			r.Paths.Path, r.Paths.When = append(r.Paths.Path, s(p.Path)), append(r.Paths.When, s(p.When.String()))
		}
	}
	for _, it := range h.Items {
		x := &r.Items
		x.Name, x.Cfg, x.Kind, x.Vis = append(x.Name, s(it.Name)), append(x.Cfg, s(it.Cfg.String())), append(x.Kind, uint8(it.Kind)), append(x.Vis, uint8(it.Vis))
		x.Export, x.Parent = append(x.Export, b2u(it.Export)), append(x.Parent, it.Parent)
		x.Start, x.End, x.Line = append(x.Start, it.Start), append(x.End, it.End), append(x.Line, it.Line)
		x.Variants = append(x.Variants, model.Span{Off: uint32(len(r.Variants.Name)), N: uint32(len(it.Variants))})
		for _, v := range it.Variants {
			r.Variants.Name = append(r.Variants.Name, s(v))
		}
	}
	r.MacroScopes.Scope = append(r.MacroScopes.Scope, h.MacroScopes...)
	for _, u := range h.Uses {
		x := &r.Uses
		x.Segs = append(x.Segs, model.Span{Off: uint32(len(r.Segs.Text)), N: uint32(len(u.Path))})
		for _, seg := range u.Path {
			r.Segs.Text = append(r.Segs.Text, s(seg))
		}
		x.Alias, x.Cfg, x.Glob, x.Vis = append(x.Alias, s(u.Alias)), append(x.Cfg, s(u.Cfg.String())), append(x.Glob, b2u(u.Glob)), append(x.Vis, uint8(u.Vis))
		x.Parent, x.Start, x.End, x.Line = append(x.Parent, u.Parent), append(x.Start, u.Start), append(x.End, u.End), append(x.Line, u.Line)
	}
	for _, e := range h.Externs {
		x := &r.Externs
		x.Name, x.Alias, x.Cfg, x.Vis = append(x.Name, s(e.Name)), append(x.Alias, s(e.Alias)), append(x.Cfg, s(e.Cfg.String())), append(x.Vis, uint8(e.Vis))
		x.Parent, x.Start, x.End, x.Line = append(x.Parent, e.Parent), append(x.Start, e.Start), append(x.End, e.End), append(x.Line, e.Line)
		x.MacroUse = append(x.MacroUse, b2u(e.MacroUse))
	}
	for _, d := range h.Defs {
		x := &r.Defs
		x.Name, x.Cfg, x.Export, x.Parent = append(x.Name, s(d.Name)), append(x.Cfg, s(d.Cfg.String())), append(x.Export, b2u(d.Export)), append(x.Parent, d.Parent)
		x.Start, x.End, x.Line = append(x.Start, d.Start), append(x.End, d.End), append(x.Line, d.Line)
	}
	for _, c := range h.Calls {
		x := &r.Calls
		x.Path, x.Cfg, x.Parent = append(x.Path, s(c.Path)), append(x.Cfg, s(c.Cfg.String())), append(x.Parent, c.Parent)
		x.Start, x.End, x.Line = append(x.Start, c.Start), append(x.End, c.End), append(x.Line, c.Line)
	}
	for _, d := range h.Derives {
		x := &r.Derives
		x.Names = append(x.Names, model.Span{Off: uint32(len(r.DeriveNames.Text)), N: uint32(len(d.Names))})
		for _, n := range d.Names {
			r.DeriveNames.Text = append(r.DeriveNames.Text, s(n))
		}
		x.Cfg, x.Parent, x.Repr = append(x.Cfg, s(d.Cfg.String())), append(x.Parent, d.Parent), append(x.Repr, s(d.Repr))
		x.Start, x.End, x.Line = append(x.Start, d.Start), append(x.End, d.End), append(x.Line, d.Line)
		x.AttrStart, x.AttrEnd = append(x.AttrStart, d.AttrStart), append(x.AttrEnd, d.AttrEnd)
	}
	for _, a := range h.Attrs {
		r.Attrs.Name, r.Attrs.Text = append(r.Attrs.Name, s(a.Name)), append(r.Attrs.Text, s(a.Text))
	}
	for _, g := range h.Gaps {
		x := &r.Gaps
		x.Start, x.End, x.Line, x.Missing = append(x.Start, g.Start), append(x.End, g.End), append(x.Line, g.Line), append(x.Missing, s(g.Missing))
	}
	for _, x := range h.Hidden {
		r.Hidden.Start, r.Hidden.End, r.Hidden.Row = append(r.Hidden.Start, x.Start), append(r.Hidden.End, x.End), append(r.Hidden.Row, x.Row)
	}
	for _, no := range sortedRows(h.Rows) {
		r.Rows.No, r.Rows.N = append(r.Rows.No, no), append(r.Rows.N, h.Rows[no])
	}
	for _, no := range sortedRows(h.Pending) {
		r.Pending.No, r.Pending.N = append(r.Pending.No, no), append(r.Pending.N, h.Pending[no])
	}
	for _, u := range h.Unread {
		r.Unread.Text = append(r.Unread.Text, s(u))
	}
	b := store.NewBuilder(store.KindFragment, l.stamps())
	if err := b.Add(secHeader, 0, 0, r); err != nil {
		return nil, err
	}
	return b.Bytes()
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// sortedRows returns a row-count map's row numbers in order.
func sortedRows(m map[uint16]int64) []uint16 {
	out := make([]uint16, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// strTable reads interned strings with a bounds check, keeping the first error.
type strTable struct {
	s   *model.Strings
	err error
}

func (t *strTable) at(x model.StrIx) string {
	if int(x) >= t.s.Len() {
		if t.err == nil {
			t.err = fmt.Errorf("%w: string %d outside %d", store.ErrCorrupt, x, t.s.Len())
		}
		return ""
	}
	return t.s.At(x)
}

// cond reads a stored condition.
func (t *strTable) cond(x model.StrIx) *cond {
	c, err := condText(t.at(x))
	if err != nil && t.err == nil {
		t.err = fmt.Errorf("%w: stored condition: %w", store.ErrCorrupt, err)
	}
	return c
}

// span returns the rows of a span, checked against the table's length.
func (t *strTable) span(sp model.Span, n int) (lo, hi int) {
	if int(sp.Off)+int(sp.N) > n {
		if t.err == nil {
			t.err = fmt.Errorf("%w: span %d+%d outside %d", store.ErrCorrupt, sp.Off, sp.N, n)
		}
		return 0, 0
	}
	return int(sp.Off), int(sp.Off + sp.N)
}

// viewHeader reads a parse unit's header from its output.
func viewHeader(out []byte) (*header, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secHeader)
	if !ok {
		return nil, fmt.Errorf("%w: no header section", store.ErrCorrupt)
	}
	var r headerRecord
	if err := b.View(i, secHeader, &r); err != nil {
		return nil, err
	}
	t := &strTable{s: &r.Strings}
	h := newHeader()
	h.FileCfg = t.cond(r.Head.FileCfg)
	x := &r.Mods
	for k := range x.Name {
		m := modFact{Name: t.at(x.Name[k]), Cfg: t.cond(x.Cfg[k]), Inline: x.Inline[k] == 1, Vis: vis(x.Vis[k]),
			Parent: x.Parent[k], Start: x.Start[k], End: x.End[k], Line: x.Line[k], MacroUse: x.MacroUse[k] == 1}
		lo, hi := t.span(x.Paths[k], len(r.Paths.Path))
		for j := lo; j < hi; j++ {
			m.Paths = append(m.Paths, pathFact{Path: t.at(r.Paths.Path[j]), When: t.cond(r.Paths.When[j])})
		}
		h.Mods = append(h.Mods, m)
	}
	it := &r.Items
	for k := range it.Name {
		f := itemFact{Name: t.at(it.Name[k]), Cfg: t.cond(it.Cfg[k]), Kind: itemKind(it.Kind[k]), Vis: vis(it.Vis[k]),
			Export: it.Export[k] == 1, Parent: it.Parent[k], Start: it.Start[k], End: it.End[k], Line: it.Line[k]}
		lo, hi := t.span(it.Variants[k], len(r.Variants.Name))
		for j := lo; j < hi; j++ {
			f.Variants = append(f.Variants, t.at(r.Variants.Name[j]))
		}
		h.Items = append(h.Items, f)
	}
	h.MacroScopes = append(h.MacroScopes, r.MacroScopes.Scope...)
	u := &r.Uses
	for k := range u.Segs {
		f := useFact{Alias: t.at(u.Alias[k]), Cfg: t.cond(u.Cfg[k]), Glob: u.Glob[k] == 1, Vis: vis(u.Vis[k]),
			Parent: u.Parent[k], Start: u.Start[k], End: u.End[k], Line: u.Line[k]}
		lo, hi := t.span(u.Segs[k], len(r.Segs.Text))
		for j := lo; j < hi; j++ {
			f.Path = append(f.Path, t.at(r.Segs.Text[j]))
		}
		h.Uses = append(h.Uses, f)
	}
	e := &r.Externs
	for k := range e.Name {
		h.Externs = append(h.Externs, externFact{Name: t.at(e.Name[k]), Alias: t.at(e.Alias[k]), Cfg: t.cond(e.Cfg[k]),
			Vis: vis(e.Vis[k]), Parent: e.Parent[k], Start: e.Start[k], End: e.End[k], Line: e.Line[k], MacroUse: e.MacroUse[k] == 1})
	}
	d := &r.Defs
	for k := range d.Name {
		h.Defs = append(h.Defs, macroDefFact{Name: t.at(d.Name[k]), Cfg: t.cond(d.Cfg[k]), Export: d.Export[k] == 1, Parent: d.Parent[k],
			Start: d.Start[k], End: d.End[k], Line: d.Line[k]})
	}
	c := &r.Calls
	for k := range c.Path {
		h.Calls = append(h.Calls, macroCallFact{Path: t.at(c.Path[k]), Cfg: t.cond(c.Cfg[k]), Parent: c.Parent[k],
			Start: c.Start[k], End: c.End[k], Line: c.Line[k]})
	}
	dv := &r.Derives
	for k := range dv.Names {
		f := deriveFact{Cfg: t.cond(dv.Cfg[k]), Parent: dv.Parent[k], Start: dv.Start[k], End: dv.End[k], Line: dv.Line[k],
			AttrStart: dv.AttrStart[k], AttrEnd: dv.AttrEnd[k], Repr: t.at(dv.Repr[k])}
		lo, hi := t.span(dv.Names[k], len(r.DeriveNames.Text))
		for j := lo; j < hi; j++ {
			f.Names = append(f.Names, t.at(r.DeriveNames.Text[j]))
		}
		h.Derives = append(h.Derives, f)
	}
	for k := range r.Attrs.Name {
		h.Attrs = append(h.Attrs, crateAttr{Name: t.at(r.Attrs.Name[k]), Text: t.at(r.Attrs.Text[k])})
	}
	g := &r.Gaps
	for k := range g.Start {
		h.Gaps = append(h.Gaps, gap{Start: g.Start[k], End: g.End[k], Line: g.Line[k], Missing: t.at(g.Missing[k])})
	}
	for k := range r.Hidden.Start {
		h.Hidden = append(h.Hidden, hidden{Start: r.Hidden.Start[k], End: r.Hidden.End[k], Row: r.Hidden.Row[k]})
	}
	for k := range r.Rows.No {
		h.Rows[r.Rows.No[k]] += r.Rows.N[k]
	}
	for k := range r.Pending.No {
		h.Pending[r.Pending.No[k]] += r.Pending.N[k]
	}
	for _, x := range r.Unread.Text {
		h.Unread = append(h.Unread, t.at(x))
	}
	return h, t.err
}
