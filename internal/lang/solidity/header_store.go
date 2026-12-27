package solidity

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
	Head    struct{ Arith uint8 }
	Pragmas struct {
		Key, Value       []model.StrIx
		Start, End, Line []uint32
	}
	Imports struct {
		Spec, Alias      []model.StrIx
		Form             []uint8
		Members          []model.Span
		Start, End, Line []uint32
	}
	Members struct{ Name, Alias []model.StrIx }
	Decls   struct {
		Kind         []uint8
		Name         []model.StrIx
		Line, Params []uint32
	}
	Usings struct {
		Type, Text []model.StrIx
		Line       []uint32
	}
	Contracts struct {
		Kind         []uint8
		Name, Layout []model.StrIx
		Line         []uint32
		Bases, Vars  []model.Span
	}
	Bases struct{ Path []model.StrIx }
	Vars  struct {
		Name, Type  []model.StrIx
		Space, Init []uint8
		Public      []uint8
		Sight       []uint8 // varSight; no such column: not stated
		Value       []model.StrIx
	}
	Types struct {
		Owner, Name, Under []model.StrIx
		Kind, Anonymous    []uint8
		Count              []uint32
		Fields             []model.Span
	}
	Fields struct{ Name, Type []model.StrIx }
	Funcs  struct {
		Owner, Name     []model.StrIx
		Vis             []model.StrIx
		Kind            []uint8
		Virtual, Body   []uint8
		Params, Results []model.Span
		Line            []uint32
	}
	Sigs   struct{ Text []model.StrIx }
	Consts struct{ Name, Type, Value []model.StrIx }
	Gaps   struct {
		Start, End, Line []uint32
		Missing          []model.StrIx
	}
	Rows, Pending struct {
		No []uint16
		N  []int64
	}
	Unread  struct{ Text []model.StrIx }
	ABI     struct{ Name, Source []model.StrIx } // an ABI file's one row (abiHead); none for a source file
	Strings model.Strings
}

func (l *Language) headerBlob(h *header) ([]byte, error) { return headerBlobStamped(h, l.stamps()) }

// headerBlobStamped is a header's blob under the given stamps.
func headerBlobStamped(h *header, stamps store.Stamps) ([]byte, error) {
	r := &headerRecord{}
	in := model.NewInterner(&r.Strings)
	s := in.Intern
	r.Head.Arith = uint8(h.Arith)
	for _, p := range h.Pragmas {
		x := &r.Pragmas
		x.Key, x.Value = append(x.Key, s(p.Key)), append(x.Value, s(p.Value))
		x.Start, x.End, x.Line = append(x.Start, p.Start), append(x.End, p.End), append(x.Line, p.Line)
	}
	for _, im := range h.Imports {
		x := &r.Imports
		x.Spec, x.Alias, x.Form = append(x.Spec, s(im.Spec)), append(x.Alias, s(im.Alias)), append(x.Form, uint8(im.Form))
		x.Members = append(x.Members, model.Span{Off: uint32(len(r.Members.Name)), N: uint32(len(im.Members))})
		for _, m := range im.Members {
			r.Members.Name, r.Members.Alias = append(r.Members.Name, s(m.Name)), append(r.Members.Alias, s(m.Alias))
		}
		x.Start, x.End, x.Line = append(x.Start, im.Start), append(x.End, im.End), append(x.Line, im.Line)
	}
	for _, d := range h.Decls {
		r.Decls.Kind, r.Decls.Name, r.Decls.Line = append(r.Decls.Kind, uint8(d.Kind)), append(r.Decls.Name, s(d.Name)), append(r.Decls.Line, d.Line)
		r.Decls.Params = append(r.Decls.Params, uint32(d.Params))
	}
	for _, u := range h.Usings {
		r.Usings.Type, r.Usings.Text, r.Usings.Line = append(r.Usings.Type, s(u.Type)), append(r.Usings.Text, s(u.Text)), append(r.Usings.Line, u.Line)
	}
	for _, c := range h.Contracts {
		x := &r.Contracts
		x.Kind, x.Name, x.Layout, x.Line = append(x.Kind, uint8(c.Kind)), append(x.Name, s(c.Name)), append(x.Layout, s(c.Layout)), append(x.Line, c.Line)
		x.Bases = append(x.Bases, model.Span{Off: uint32(len(r.Bases.Path)), N: uint32(len(c.Bases))})
		for _, b := range c.Bases {
			r.Bases.Path = append(r.Bases.Path, s(b))
		}
		x.Vars = append(x.Vars, model.Span{Off: uint32(len(r.Vars.Name)), N: uint32(len(c.Vars))})
		for _, v := range c.Vars {
			r.Vars.Name, r.Vars.Type, r.Vars.Space = append(r.Vars.Name, s(v.Name)), append(r.Vars.Type, s(v.Type)), append(r.Vars.Space, uint8(v.Space))
			r.Vars.Init, r.Vars.Public = append(r.Vars.Init, flagByte(v.Init)), append(r.Vars.Public, flagByte(v.Public))
			r.Vars.Value, r.Vars.Sight = append(r.Vars.Value, s(v.Value)), append(r.Vars.Sight, uint8(v.Sight))
		}
	}
	for _, t := range h.Types {
		x := &r.Types
		x.Owner, x.Name, x.Under = append(x.Owner, s(t.Owner)), append(x.Name, s(t.Name)), append(x.Under, s(t.Under))
		x.Kind, x.Count = append(x.Kind, uint8(t.Kind)), append(x.Count, uint32(t.Count))
		x.Anonymous = append(x.Anonymous, flagByte(t.Anonymous))
		x.Fields = append(x.Fields, model.Span{Off: uint32(len(r.Fields.Name)), N: uint32(len(t.Fields))})
		for _, f := range t.Fields {
			r.Fields.Name, r.Fields.Type = append(r.Fields.Name, s(f.Name)), append(r.Fields.Type, s(f.Type))
		}
	}
	for _, f := range h.Funcs {
		x := &r.Funcs
		x.Owner, x.Name, x.Kind = append(x.Owner, s(f.Owner)), append(x.Name, s(f.Name)), append(x.Kind, uint8(f.Kind))
		x.Vis = append(x.Vis, s(f.Vis))
		x.Virtual, x.Body = append(x.Virtual, flagByte(f.Virtual)), append(x.Body, flagByte(f.Body))
		x.Line = append(x.Line, f.Line)
		for _, l := range []struct {
			span *[]model.Span
			sigs []sigFact
		}{{&x.Params, f.Params}, {&x.Results, f.Results}} {
			*l.span = append(*l.span, model.Span{Off: uint32(len(r.Sigs.Text)), N: uint32(len(l.sigs))})
			for _, sg := range l.sigs {
				r.Sigs.Text = append(r.Sigs.Text, s(sigText(sg)))
			}
		}
	}
	for _, c := range h.Consts {
		r.Consts.Name, r.Consts.Type, r.Consts.Value = append(r.Consts.Name, s(c.Name)), append(r.Consts.Type, s(c.Type)), append(r.Consts.Value, s(c.Value))
	}
	for _, g := range h.Gaps {
		x := &r.Gaps
		x.Start, x.End, x.Line, x.Missing = append(x.Start, g.Start), append(x.End, g.End), append(x.Line, g.Line), append(x.Missing, s(g.Missing))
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
	if a := h.ABI; a != nil {
		r.ABI.Name, r.ABI.Source = append(r.ABI.Name, s(a.Name)), append(r.ABI.Source, s(a.Source))
	}
	b := store.NewBuilder(store.KindFragment, stamps)
	if err := b.Add(secHeader, 0, 0, r); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// flagByte stores a boolean.
func flagByte(b bool) uint8 {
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
func viewHeader(out []byte) (*header, error) { return viewHeaderNamed(out, nil) }

// viewHeaderNamed reads a header record by the names its holder recorded (the stub artifact's: RecordNames; nil: the
// blob's own, store.ParseNamed).
func viewHeaderNamed(out, names []byte) (*header, error) {
	b, err := store.ParseNamed(out, names)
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
	h.Arith = arith(r.Head.Arith)
	p := &r.Pragmas
	for k := range p.Key {
		h.Pragmas = append(h.Pragmas, pragmaFact{Key: t.at(p.Key[k]), Value: t.at(p.Value[k]), Start: p.Start[k], End: p.End[k], Line: p.Line[k]})
	}
	x := &r.Imports
	for k := range x.Spec {
		im := importFact{Spec: t.at(x.Spec[k]), Alias: t.at(x.Alias[k]), Form: importForm(x.Form[k]), Start: x.Start[k], End: x.End[k], Line: x.Line[k]}
		lo, hi := t.span(x.Members[k], len(r.Members.Name))
		for j := lo; j < hi; j++ {
			im.Members = append(im.Members, memberFact{Name: t.at(r.Members.Name[j]), Alias: t.at(r.Members.Alias[j])})
		}
		h.Imports = append(h.Imports, im)
	}
	for k := range r.Decls.Kind {
		h.Decls = append(h.Decls, topDecl{Kind: declKind(r.Decls.Kind[k]), Name: t.at(r.Decls.Name[k]), Line: r.Decls.Line[k],
			Params: int(r.Decls.Params[k])})
	}
	for k := range r.Usings.Type {
		h.Usings = append(h.Usings, usingGlobal{Type: t.at(r.Usings.Type[k]), Text: t.at(r.Usings.Text[k]), Line: r.Usings.Line[k]})
	}
	c := &r.Contracts
	for k := range c.Kind {
		cf := contractFact{Kind: declKind(c.Kind[k]), Name: t.at(c.Name[k]), Layout: t.at(c.Layout[k]), Line: c.Line[k]}
		lo, hi := t.span(c.Bases[k], len(r.Bases.Path))
		for j := lo; j < hi; j++ {
			cf.Bases = append(cf.Bases, t.at(r.Bases.Path[j]))
		}
		lo, hi = t.span(c.Vars[k], len(r.Vars.Name))
		for j := lo; j < hi; j++ {
			v := varFact{Name: t.at(r.Vars.Name[j]), Type: t.at(r.Vars.Type[j]), Space: varSpace(r.Vars.Space[j]),
				Init: r.Vars.Init[j] != 0, Public: r.Vars.Public[j] != 0, Value: t.at(r.Vars.Value[j])}
			if len(r.Vars.Sight) > 0 { // none in a record whose names have no such column: not stated
				v.Sight = varSight(r.Vars.Sight[j])
			}
			cf.Vars = append(cf.Vars, v)
		}
		h.Contracts = append(h.Contracts, cf)
	}
	ty := &r.Types
	for k := range ty.Kind {
		tf := typeFact{Owner: t.at(ty.Owner[k]), Name: t.at(ty.Name[k]), Under: t.at(ty.Under[k]), Kind: declKind(ty.Kind[k]),
			Count: int(ty.Count[k]), Anonymous: ty.Anonymous[k] != 0}
		lo, hi := t.span(ty.Fields[k], len(r.Fields.Name))
		for j := lo; j < hi; j++ {
			tf.Fields = append(tf.Fields, fieldFact{Name: t.at(r.Fields.Name[j]), Type: t.at(r.Fields.Type[j])})
		}
		h.Types = append(h.Types, tf)
	}
	fx := &r.Funcs
	for k := range fx.Kind {
		f := funcFact{Owner: t.at(fx.Owner[k]), Name: t.at(fx.Name[k]), Vis: t.at(fx.Vis[k]), Kind: funcKind(fx.Kind[k]), Virtual: fx.Virtual[k] != 0,
			Body: fx.Body[k] != 0, Line: fx.Line[k]}
		for _, l := range []struct {
			span model.Span
			dst  *[]sigFact
		}{{fx.Params[k], &f.Params}, {fx.Results[k], &f.Results}} {
			lo, hi := t.span(l.span, len(r.Sigs.Text))
			for j := lo; j < hi; j++ {
				*l.dst = append(*l.dst, sigOf(t.at(r.Sigs.Text[j])))
			}
		}
		h.Funcs = append(h.Funcs, f)
	}
	for k := range r.Consts.Name {
		h.Consts = append(h.Consts, varFact{Name: t.at(r.Consts.Name[k]), Type: t.at(r.Consts.Type[k]), Space: spaceConstant,
			Value: t.at(r.Consts.Value[k])})
	}
	g := &r.Gaps
	for k := range g.Start {
		h.Gaps = append(h.Gaps, gap{Start: g.Start[k], End: g.End[k], Line: g.Line[k], Missing: t.at(g.Missing[k])})
	}
	for k := range r.Rows.No {
		h.Rows[r.Rows.No[k]] += r.Rows.N[k]
	}
	for k := range r.Pending.No {
		h.Pending[r.Pending.No[k]] += r.Pending.N[k]
	}
	for _, u := range r.Unread.Text {
		h.Unread = append(h.Unread, t.at(u))
	}
	for k := range r.ABI.Name {
		h.ABI = &abiHead{Name: t.at(r.ABI.Name[k]), Source: t.at(r.ABI.Source[k])}
	}
	return h, t.err
}
