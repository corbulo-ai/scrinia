package typescript

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Section kinds of the language (their layout is covered by the language version in every blob header).
const (
	secHeader  = store.SecLanguage + iota // a headerRecord: one file's parse result
	secResolve                            // a resolveRecord: one resolve unit's result
)

func (l *Language) stamps() store.Stamps { return store.NewStamps(uint16(ID)) }

// headerRecord is a header in the store layout. The parse's C-heap bytes are not stored: they are the allocator's
// usable sizes, which depend on its per-thread state (an output must be the same at every width).
type headerRecord struct {
	Head struct {
		Dialect    uint8
		CJS        uint8
		ParseError model.StrIx
	}
	Facts struct {
		Form, Dynamic   []uint8
		Ambient         []uint8
		Created         []uint8
		Spec            []model.StrIx
		Start, End, Ln  []uint32
		Row             []uint16
		Bindings, Attrs []model.Span // ranges of the binding and attribute rows
	}
	Bindings struct {
		Imported, Local []model.StrIx
		TypeOnly        []uint8
	}
	Attrs   struct{ Key, Value []model.StrIx }
	Exports struct {
		Name, Kind     []model.StrIx
		TypeOnly       []uint8
		Start, End, Ln []uint32
		Row            []uint16
	}
	Directives struct {
		Name, Value    []model.StrIx
		Start, End, Ln []uint32
	}
	Gaps struct {
		Start, End, Ln     []uint32
		Missing, Statement []model.StrIx
	}
	Ambients struct{ Module, Name, Kind, From, Import []model.StrIx }
	Types    struct {
		Of    []model.StrIx
		Names []model.Span // ranges of TypeNames
	}
	TypeNames []model.StrIx
	Rows      struct {
		No []uint16
		N  []int64
	}
	Strings model.Strings
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func (l *Language) headerBlob(h *header) ([]byte, error) {
	r := &headerRecord{}
	in := model.NewInterner(&r.Strings)
	r.Head.Dialect, r.Head.CJS, r.Head.ParseError = uint8(h.Dialect), b2u(h.CJS), in.Intern(h.ParseError)
	for _, a := range h.Ambients {
		x := &r.Ambients
		x.Module, x.Name, x.Kind = append(x.Module, in.Intern(a.Module)), append(x.Name, in.Intern(a.Name)), append(x.Kind, in.Intern(a.Kind))
		x.From, x.Import = append(x.From, in.Intern(a.From)), append(x.Import, in.Intern(a.Import))
	}
	for _, f := range h.Facts {
		x := &r.Facts
		b := model.Span{Off: uint32(len(r.Bindings.Local)), N: uint32(len(f.Bindings))}
		a := model.Span{Off: uint32(len(r.Attrs.Key)), N: uint32(len(f.Attrs))}
		x.Form, x.Dynamic, x.Spec = append(x.Form, uint8(f.Form)), append(x.Dynamic, b2u(f.Dynamic)), append(x.Spec, in.Intern(f.Spec))
		x.Ambient, x.Created = append(x.Ambient, b2u(f.Ambient)), append(x.Created, b2u(f.Created))
		x.Start, x.End, x.Ln, x.Row = append(x.Start, f.Start), append(x.End, f.End), append(x.Ln, f.Line), append(x.Row, f.Row)
		x.Bindings, x.Attrs = append(x.Bindings, b), append(x.Attrs, a)
		for _, bd := range f.Bindings {
			y := &r.Bindings
			y.Imported, y.Local, y.TypeOnly = append(y.Imported, in.Intern(bd.Imported)), append(y.Local, in.Intern(bd.Local)), append(y.TypeOnly, b2u(bd.TypeOnly))
		}
		for _, at := range f.Attrs {
			r.Attrs.Key, r.Attrs.Value = append(r.Attrs.Key, in.Intern(at.Key)), append(r.Attrs.Value, in.Intern(at.Value))
		}
	}
	for _, e := range h.Exports {
		x := &r.Exports
		x.Name, x.Kind, x.TypeOnly = append(x.Name, in.Intern(e.Name)), append(x.Kind, in.Intern(e.Kind)), append(x.TypeOnly, b2u(e.TypeOnly))
		x.Start, x.End, x.Ln, x.Row = append(x.Start, e.Start), append(x.End, e.End), append(x.Ln, e.Line), append(x.Row, e.Row)
	}
	for _, d := range h.Directives {
		x := &r.Directives
		x.Name, x.Value = append(x.Name, in.Intern(d.Name)), append(x.Value, in.Intern(d.Value))
		x.Start, x.End, x.Ln = append(x.Start, d.Start), append(x.End, d.End), append(x.Ln, d.Line)
	}
	for _, g := range h.Gaps {
		x := &r.Gaps
		x.Start, x.End, x.Ln = append(x.Start, g.Start), append(x.End, g.End), append(x.Ln, g.Line)
		x.Missing, x.Statement = append(x.Missing, in.Intern(g.Missing)), append(x.Statement, in.Intern(g.Statement))
	}
	for _, u := range h.Types {
		r.Types.Of = append(r.Types.Of, in.Intern(u.Of))
		r.Types.Names = append(r.Types.Names, model.Span{Off: uint32(len(r.TypeNames)), N: uint32(len(u.Names))})
		for _, n := range u.Names {
			r.TypeNames = append(r.TypeNames, in.Intern(n))
		}
	}
	for _, no := range sortedRows(h.Rows) {
		r.Rows.No, r.Rows.N = append(r.Rows.No, no), append(r.Rows.N, h.Rows[no])
	}
	b := store.NewBuilder(store.KindFragment, l.stamps())
	if err := b.Add(secHeader, 0, 0, r); err != nil {
		return nil, err
	}
	return b.Bytes()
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
	s := &strTable{s: &r.Strings}
	h := &header{Dialect: model.DialectID(r.Head.Dialect), CJS: r.Head.CJS == 1, ParseError: s.at(r.Head.ParseError), Rows: map[uint16]int64{}}
	a := &r.Ambients
	if n := len(a.Name); len(a.Module) != n || len(a.Kind) != n || len(a.From) != n || len(a.Import) != n {
		return nil, fmt.Errorf("%w: ambient columns differ", store.ErrCorrupt)
	}
	for k := range a.Name {
		h.Ambients = append(h.Ambients, ambient{Module: s.at(a.Module[k]), Name: s.at(a.Name[k]), Kind: s.at(a.Kind[k]),
			From: s.at(a.From[k]), Import: s.at(a.Import[k])})
	}
	x := &r.Facts
	if n := len(x.Form); len(x.Ambient) != n || len(x.Created) != n {
		return nil, fmt.Errorf("%w: fact columns differ", store.ErrCorrupt)
	}
	for k := range x.Form {
		f := fact{Form: form(x.Form[k]), Dynamic: x.Dynamic[k] == 1, Spec: s.at(x.Spec[k]), Start: x.Start[k], End: x.End[k],
			Line: x.Ln[k], Row: x.Row[k], Ambient: x.Ambient[k] == 1, Created: x.Created[k] == 1}
		for j := x.Bindings[k].Off; j < x.Bindings[k].Off+x.Bindings[k].N; j++ {
			if int(j) >= len(r.Bindings.Local) {
				return nil, store.ErrCorrupt
			}
			f.Bindings = append(f.Bindings, binding{Imported: s.at(r.Bindings.Imported[j]), Local: s.at(r.Bindings.Local[j]),
				TypeOnly: r.Bindings.TypeOnly[j] == 1})
		}
		for j := x.Attrs[k].Off; j < x.Attrs[k].Off+x.Attrs[k].N; j++ {
			if int(j) >= len(r.Attrs.Key) {
				return nil, store.ErrCorrupt
			}
			f.Attrs = append(f.Attrs, attr{Key: s.at(r.Attrs.Key[j]), Value: s.at(r.Attrs.Value[j])})
		}
		h.Facts = append(h.Facts, f)
	}
	e := &r.Exports
	for k := range e.Name {
		h.Exports = append(h.Exports, export{Name: s.at(e.Name[k]), Kind: s.at(e.Kind[k]), TypeOnly: e.TypeOnly[k] == 1,
			Start: e.Start[k], End: e.End[k], Line: e.Ln[k], Row: e.Row[k]})
	}
	d := &r.Directives
	for k := range d.Name {
		h.Directives = append(h.Directives, directive{Name: s.at(d.Name[k]), Value: s.at(d.Value[k]), Start: d.Start[k],
			End: d.End[k], Line: d.Ln[k]})
	}
	g := &r.Gaps
	for k := range g.Start {
		h.Gaps = append(h.Gaps, gap{Start: g.Start[k], End: g.End[k], Line: g.Ln[k], Missing: s.at(g.Missing[k]),
			Statement: s.at(g.Statement[k])})
	}
	for k := range r.Types.Of {
		if k >= len(r.Types.Names) || int(r.Types.Names[k].Off+r.Types.Names[k].N) > len(r.TypeNames) {
			return nil, fmt.Errorf("%w: type name columns differ", store.ErrCorrupt)
		}
		u := typeUse{Of: s.at(r.Types.Of[k])}
		for j := r.Types.Names[k].Off; j < r.Types.Names[k].Off+r.Types.Names[k].N; j++ {
			u.Names = append(u.Names, s.at(r.TypeNames[j]))
		}
		h.Types = append(h.Types, u)
	}
	for k := range r.Rows.No {
		h.Rows[r.Rows.No[k]] += r.Rows.N[k]
	}
	return h, s.err
}
