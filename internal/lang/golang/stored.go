package golang

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Go-owned section kinds (their layout is covered by the language version in every blob header).
const (
	secTypes  = store.SecLanguage + iota // a typesRecord: one resolve unit's result
	secStats                             // a statsRecord: translation counters
	secHeader                            // a headerRecord: one file's parse result
)

func (l *Language) stamps() store.Stamps { return store.NewStamps(uint16(ID)) }

// typesRecord is resolveRecord in the store layout.
type typesRecord struct {
	Head    typesHead
	Files   strList
	Owned   strList
	Imports importRows
	Errors  errorRows
	Library libraryRows
	Export  []byte
	Strings model.Strings
}

type typesHead struct {
	ImportPath, Dir, Variant, Config, Package, GoVersion, ExportHash model.StrIx
	Context, CgoStd, NoStd                                           uint8
}

type strList struct{ S []model.StrIx }

type importRows struct {
	Path, Kind, Unit, Basis, Compl, Reason, Detail []model.StrIx
}

type libraryRows struct {
	Module, Version, Hash, Pkg, Recv, Name, Config []model.StrIx
}

type errorRows struct {
	File    []model.StrIx
	Offset  []uint32
	Soft    []uint8
	Syntax  []uint8
	Message []model.StrIx
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func encodeTypes(r *resolveRecord) (*typesRecord, error) {
	t := &typesRecord{Export: r.ExportData}
	in := model.NewInterner(&t.Strings)
	t.Head = typesHead{ImportPath: in.Intern(r.ImportPath), Dir: in.Intern(r.Dir), Variant: in.Intern(r.Variant),
		Config: in.Intern(r.Config), Package: in.Intern(r.Package), GoVersion: in.Intern(r.GoVersion),
		ExportHash: in.Intern(r.ExportHash), Context: b2u(r.Context), CgoStd: b2u(r.CgoStd), NoStd: b2u(r.NoStd)}
	for _, f := range r.Files {
		t.Files.S = append(t.Files.S, in.Intern(f))
	}
	for _, f := range r.Owned {
		t.Owned.S = append(t.Owned.S, in.Intern(f))
	}
	for _, im := range r.Imports {
		i := &t.Imports
		i.Path, i.Kind, i.Unit = append(i.Path, in.Intern(im.Path)), append(i.Kind, in.Intern(im.Kind)), append(i.Unit, in.Intern(im.Unit))
		i.Basis, i.Compl = append(i.Basis, in.Intern(im.Basis)), append(i.Compl, in.Intern(im.Compl))
		i.Reason, i.Detail = append(i.Reason, in.Intern(im.Reason)), append(i.Detail, in.Intern(im.Detail))
	}
	for _, e := range r.Errors {
		o, err := lang.Offset32(e.Offset)
		if err != nil {
			return nil, err
		}
		er := &t.Errors
		er.File, er.Offset, er.Message = append(er.File, in.Intern(e.File)), append(er.Offset, o), append(er.Message, in.Intern(e.Message))
		er.Soft, er.Syntax = append(er.Soft, b2u(e.Soft)), append(er.Syntax, b2u(e.Syntax))
	}
	for _, l := range r.Library {
		lr := &t.Library
		lr.Module, lr.Version, lr.Hash = append(lr.Module, in.Intern(l.Module)), append(lr.Version, in.Intern(l.Version)), append(lr.Hash, in.Intern(l.Hash))
		lr.Pkg, lr.Recv, lr.Name = append(lr.Pkg, in.Intern(l.Pkg)), append(lr.Recv, in.Intern(l.Recv)), append(lr.Name, in.Intern(l.Name))
		lr.Config = append(lr.Config, in.Intern(l.Config))
	}
	return t, nil
}

// decodeTypes rebuilds the record; ExportData shares the stored bytes.
func decodeTypes(t *typesRecord) (*resolveRecord, error) {
	n := t.Strings.Len()
	s := func(i model.StrIx) (string, error) {
		if int(i) >= n {
			return "", store.ErrCorrupt
		}
		return t.Strings.At(i), nil
	}
	var err error
	str := func(i model.StrIx) string {
		v, e := s(i)
		if e != nil && err == nil {
			err = e
		}
		return v
	}
	r := &resolveRecord{ImportPath: str(t.Head.ImportPath), Dir: str(t.Head.Dir), Variant: str(t.Head.Variant),
		Config: str(t.Head.Config), Package: str(t.Head.Package), GoVersion: str(t.Head.GoVersion),
		ExportHash: str(t.Head.ExportHash), Context: t.Head.Context == 1, CgoStd: t.Head.CgoStd == 1, NoStd: t.Head.NoStd == 1,
		ExportData: t.Export}
	for _, f := range t.Files.S {
		r.Files = append(r.Files, str(f))
	}
	for _, f := range t.Owned.S {
		r.Owned = append(r.Owned, str(f))
	}
	i := &t.Imports
	for k := range i.Path {
		if k >= len(i.Kind) || k >= len(i.Unit) || k >= len(i.Basis) || k >= len(i.Compl) || k >= len(i.Reason) || k >= len(i.Detail) {
			return nil, store.ErrCorrupt
		}
		r.Imports = append(r.Imports, importRecord{Path: str(i.Path[k]), Kind: str(i.Kind[k]), Unit: str(i.Unit[k]),
			Basis: str(i.Basis[k]), Compl: str(i.Compl[k]), Reason: str(i.Reason[k]), Detail: str(i.Detail[k])})
	}
	e := &t.Errors
	for k := range e.File {
		if k >= len(e.Offset) || k >= len(e.Soft) || k >= len(e.Syntax) || k >= len(e.Message) {
			return nil, store.ErrCorrupt
		}
		r.Errors = append(r.Errors, typeError{File: str(e.File[k]), Offset: int(e.Offset[k]), Soft: e.Soft[k] == 1,
			Syntax: e.Syntax[k] == 1, Message: str(e.Message[k])})
	}
	l := &t.Library
	for k := range l.Module {
		if k >= len(l.Version) || k >= len(l.Hash) || k >= len(l.Pkg) || k >= len(l.Recv) || k >= len(l.Name) || k >= len(l.Config) {
			return nil, store.ErrCorrupt
		}
		r.Library = append(r.Library, libraryUse{Module: str(l.Module[k]), Version: str(l.Version[k]), Hash: str(l.Hash[k]),
			Pkg: str(l.Pkg[k]), Recv: str(l.Recv[k]), Name: str(l.Name[k]), Config: str(l.Config[k])})
	}
	return r, err
}

// statsRecord is stats in the store layout: one row per counter.
type statsRecord struct {
	Head    statsHead
	Rows    statsRows
	Strings model.Strings
}

type statsHead struct{ Ops, Bodies, MaxOps, Truncated int64 }

type statsRows struct {
	Group []uint8
	Key   []model.StrIx
	N     []int64
}

const (
	groupBasis uint8 = iota + 1
	groupCalls
	groupOpaque
	groupNotModeled
	groupModules
	groupRows
)

func encodeStats(s *stats) *statsRecord {
	r := &statsRecord{Head: statsHead{Ops: s.Ops, Bodies: s.Bodies, MaxOps: s.MaxOps, Truncated: s.Truncated}}
	in := model.NewInterner(&r.Strings)
	add := func(g uint8, m map[string]int64) {
		for _, k := range sortedKeys64(m) {
			r.Rows.Group, r.Rows.Key, r.Rows.N = append(r.Rows.Group, g), append(r.Rows.Key, in.Intern(k)), append(r.Rows.N, m[k])
		}
	}
	add(groupBasis, s.ByBasis)
	add(groupCalls, s.Calls)
	add(groupOpaque, s.Opaque)
	add(groupNotModeled, s.NotModeled)
	add(groupModules, s.Modules)
	rows := map[string]int64{}
	for no, n := range s.Rows {
		rows[strconv.Itoa(int(no))] = n
	}
	add(groupRows, rows)
	return r
}

func decodeStats(r *statsRecord) (*stats, error) {
	s := newStats()
	s.Ops, s.Bodies, s.MaxOps, s.Truncated = r.Head.Ops, r.Head.Bodies, r.Head.MaxOps, r.Head.Truncated
	groups := map[uint8]map[string]int64{groupBasis: s.ByBasis, groupCalls: s.Calls, groupOpaque: s.Opaque,
		groupNotModeled: s.NotModeled, groupModules: s.Modules}
	for i := range r.Rows.Group {
		if i >= len(r.Rows.Key) || i >= len(r.Rows.N) || int(r.Rows.Key[i]) >= r.Strings.Len() {
			return nil, store.ErrCorrupt
		}
		k := r.Strings.At(r.Rows.Key[i])
		if r.Rows.Group[i] == groupRows {
			no, err := strconv.ParseUint(k, 10, 16)
			if err != nil {
				return nil, store.ErrCorrupt
			}
			s.Rows[uint16(no)] += r.Rows.N[i]
			continue
		}
		m, ok := groups[r.Rows.Group[i]]
		if !ok {
			return nil, store.ErrCorrupt
		}
		m[k] += r.Rows.N[i]
	}
	return s, nil
}

// headerRecord is a parse unit's header in the store layout.
type headerRecord struct {
	Head    headerHead
	Imports strList
	Strings model.Strings
}

type headerHead struct {
	Package, Expr, NameOS, NameArch, ExprBroken, ParseError, Source model.StrIx
	Cgo, Generated                                                  uint8
}

func (l *Language) headerBlob(h *header) ([]byte, error) {
	r := &headerRecord{}
	in := model.NewInterner(&r.Strings)
	r.Head = headerHead{Package: in.Intern(h.Package), Expr: in.Intern(h.Facts.Expr), NameOS: in.Intern(h.Facts.NameOS),
		NameArch: in.Intern(h.Facts.NameArch), ExprBroken: in.Intern(h.Facts.ExprBroken), ParseError: in.Intern(h.ParseError), Source: in.Intern(h.Source),
		Cgo: b2u(h.Facts.Cgo), Generated: b2u(h.Generated)}
	for _, im := range h.Imports {
		r.Imports.S = append(r.Imports.S, in.Intern(im))
	}
	b := store.NewBuilder(store.KindFragment, l.stamps())
	if err := b.Add(secHeader, 0, 0, r); err != nil {
		return nil, err
	}
	return b.Bytes()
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
	str := func(x model.StrIx) (string, error) {
		if int(x) >= r.Strings.Len() {
			return "", store.ErrCorrupt
		}
		return r.Strings.At(x), nil
	}
	var h header
	fields := []struct {
		dst *string
		ix  model.StrIx
	}{{&h.Package, r.Head.Package}, {&h.Facts.Expr, r.Head.Expr}, {&h.Facts.NameOS, r.Head.NameOS},
		{&h.Facts.NameArch, r.Head.NameArch}, {&h.Facts.ExprBroken, r.Head.ExprBroken}, {&h.ParseError, r.Head.ParseError},
		{&h.Source, r.Head.Source}}
	for _, f := range fields {
		if *f.dst, err = str(f.ix); err != nil {
			return nil, err
		}
	}
	h.Facts.Cgo, h.Generated = r.Head.Cgo == 1, r.Head.Generated == 1
	for _, x := range r.Imports.S {
		s, err := str(x)
		if err != nil {
			return nil, err
		}
		h.Imports = append(h.Imports, s)
	}
	return &h, nil
}
