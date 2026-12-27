package typescript

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// resolveRecord is one resolve unit's result in the store layout: its configuration, its member files with their
// header facts and the outcome of each dependency under the configuration, and its counters. Enumerations are
// stored by name. e2e mirrors this layout (its view checks it).
type resolveRecord struct {
	Head struct {
		Unit, ImportPath, Config, Algorithm, ConfigErr, ConfigReason, Extends, References, Deps model.StrIx
	}
	Files struct {
		Path, Dialect, Format, How []model.StrIx
		Owned                      []uint8
	}
	Facts struct {
		File                        []uint32
		Form, Spec, Outcome, Reason []model.StrIx
		Std, Detail, Method, Locked []model.StrIx
		Dynamic                     []uint8
		Line, Start, End            []uint32
		Bindings, Attrs, Alts       []model.Span
	}
	Bindings struct {
		Imported, Local []model.StrIx
		TypeOnly        []uint8
	}
	Attrs   struct{ Key, Value []model.StrIx }
	Alts    struct{ View, Key, Path []model.StrIx }
	Exports struct {
		File       []uint32
		Name, Kind []model.StrIx
		TypeOnly   []uint8
		Line       []uint32
	}
	Directives struct {
		File        []uint32
		Name, Value []model.StrIx
		Line        []uint32
	}
	Gaps struct {
		File               []uint32
		Line               []uint32
		Missing, Statement []model.StrIx
	}
	Decorators struct {
		File, Target []uint32
		Expr, Ref    []model.StrIx
	}
	Counts struct {
		Key []model.StrIx
		N   []int64
	}
	Strings model.Strings
}

// recordBuilder fills a resolveRecord.
type recordBuilder struct {
	r  *resolveRecord
	in *model.Interner
}

func newRecordBuilder() *recordBuilder {
	r := &resolveRecord{}
	return &recordBuilder{r: r, in: model.NewInterner(&r.Strings)}
}

func (b *recordBuilder) s(x string) model.StrIx { return b.in.Intern(x) }

// addFile adds a member file with its facts (and their outcomes), exports, directives and gaps; it returns the
// file's position.
func (b *recordBuilder) addFile(path string, h *header, format moduleFormat, hw how, owned bool, outs []outcome) uint32 {
	fi := uint32(len(b.r.Files.Path))
	f := &b.r.Files
	f.Path, f.Dialect, f.Format = append(f.Path, b.s(path)), append(f.Dialect, b.s(dialectNames[h.Dialect])), append(f.Format, b.s(formatNames[format]))
	f.How, f.Owned = append(f.How, b.s(howNames[hw])), append(f.Owned, b2u(owned))
	for k, fc := range h.Facts {
		b.addFact(fi, fc, outs[k])
	}
	for _, e := range h.Exports {
		x := &b.r.Exports
		x.File, x.Name, x.Kind = append(x.File, fi), append(x.Name, b.s(e.Name)), append(x.Kind, b.s(e.Kind))
		x.TypeOnly, x.Line = append(x.TypeOnly, b2u(e.TypeOnly)), append(x.Line, e.Line)
	}
	for _, d := range h.Directives {
		x := &b.r.Directives
		x.File, x.Name, x.Value, x.Line = append(x.File, fi), append(x.Name, b.s(d.Name)), append(x.Value, b.s(d.Value)), append(x.Line, d.Line)
	}
	for _, g := range h.Gaps {
		x := &b.r.Gaps
		x.File, x.Line = append(x.File, fi), append(x.Line, g.Line)
		x.Missing, x.Statement = append(x.Missing, b.s(g.Missing)), append(x.Statement, b.s(g.Statement))
	}
	return fi
}

func (b *recordBuilder) addFact(fi uint32, fc fact, o outcome) {
	r := b.r
	x := &r.Facts
	bs := model.Span{Off: uint32(len(r.Bindings.Local)), N: uint32(len(fc.Bindings))}
	as := model.Span{Off: uint32(len(r.Attrs.Key)), N: uint32(len(fc.Attrs))}
	al := model.Span{Off: uint32(len(r.Alts.Path)), N: uint32(len(o.alts))}
	reason := ""
	if o.reason != model.ReasonInvalid {
		reason = o.reason.String()
	}
	spec := fc.Spec
	if o.spec != "" {
		spec = o.spec // the module the configuration names (the JSX runtime's)
	}
	x.File, x.Form, x.Spec = append(x.File, fi), append(x.Form, b.s(formNames[fc.Form])), append(x.Spec, b.s(spec))
	x.Outcome, x.Reason, x.Std = append(x.Outcome, b.s(outcomeNames[o.kind])), append(x.Reason, b.s(reason)), append(x.Std, b.s(o.std))
	x.Detail, x.Method, x.Locked = append(x.Detail, b.s(o.detail)), append(x.Method, b.s(o.method)), append(x.Locked, b.s(o.locked))
	x.Dynamic, x.Line, x.Start, x.End = append(x.Dynamic, b2u(fc.Dynamic)), append(x.Line, fc.Line), append(x.Start, fc.Start), append(x.End, fc.End)
	x.Bindings, x.Attrs, x.Alts = append(x.Bindings, bs), append(x.Attrs, as), append(x.Alts, al)
	for _, bd := range fc.Bindings {
		y := &r.Bindings
		y.Imported, y.Local, y.TypeOnly = append(y.Imported, b.s(bd.Imported)), append(y.Local, b.s(bd.Local)), append(y.TypeOnly, b2u(bd.TypeOnly))
	}
	for _, a := range fc.Attrs {
		r.Attrs.Key, r.Attrs.Value = append(r.Attrs.Key, b.s(a.Key)), append(r.Attrs.Value, b.s(a.Value))
	}
	for _, a := range o.alts {
		r.Alts.View, r.Alts.Key, r.Alts.Path = append(r.Alts.View, b.s(viewNames[a.view])), append(r.Alts.Key, b.s(a.key)), append(r.Alts.Path, b.s(a.path))
	}
}

// decorator adds a decorator of owned file fi: its target declaration, expression, and the declaration its callee
// resolves to ("" when it resolves to none).
func (b *recordBuilder) decorator(fi, target uint32, expr, ref string) {
	x := &b.r.Decorators
	x.File, x.Target, x.Expr, x.Ref = append(x.File, fi), append(x.Target, target), append(x.Expr, b.s(expr)), append(x.Ref, b.s(ref))
}

// count adds a counter.
func (b *recordBuilder) count(key string, n int64) {
	b.r.Counts.Key, b.r.Counts.N = append(b.r.Counts.Key, b.s(key)), append(b.r.Counts.N, n)
}

// rowKey is the counter key of a construct row that fired.
func rowKey(no uint16) string { return "row " + strconv.Itoa(int(no)) }

// viewRecord reads a resolve unit's record from its output.
func viewRecord(out []byte) (*resolveRecord, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secResolve)
	if !ok {
		return nil, fmt.Errorf("%w: no resolve section", store.ErrCorrupt)
	}
	var r resolveRecord
	if err := b.View(i, secResolve, &r); err != nil {
		return nil, err
	}
	n := len(r.Facts.File)
	for _, l := range []int{len(r.Facts.Form), len(r.Facts.Outcome), len(r.Facts.Reason), len(r.Facts.Alts), len(r.Facts.Line)} {
		if l != n {
			return nil, fmt.Errorf("%w: resolve record columns differ", store.ErrCorrupt)
		}
	}
	if len(r.Counts.Key) != len(r.Counts.N) || len(r.Files.Path) != len(r.Files.Dialect) {
		return nil, fmt.Errorf("%w: resolve record columns differ", store.ErrCorrupt)
	}
	return &r, nil
}

// str reads an interned string of the record.
func (r *resolveRecord) str(x model.StrIx) (string, error) {
	if int(x) >= r.Strings.Len() {
		return "", fmt.Errorf("%w: string %d outside %d", store.ErrCorrupt, x, r.Strings.Len())
	}
	return r.Strings.At(x), nil
}
