package store

import (
	"bytes"
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The value sets of a generation: the merged value postings, listed by the manifest's Values range
// table. The rows of one posting key are one set: the callables a fallback node reading that key selects from
// (model.FallbackReads). A fallback node stores the keys it reads and no value, so a reader that lists what could
// arrive at an indirect call reads the sets here (EachValuePostings: a set is the run of rows of its key, in the
// part whose range holds the key), each stored once for every node that reads it.

// SetValue is one value of a value set: a repository callable (Unit its generation unit) or, with Unit
// model.NoIndex, a callable outside the generation's units (Kind and Pkg name its unit: a library, a unit whose link
// failed).
type SetValue struct {
	Unit uint32
	Key  model.KeyHash
	Kind model.LinkUnitKind
	Pkg  string
}

// CheckValues views and checks every value-posting range part of the generation and returns how many it read; an
// absent one is skipped (its reason is in the manifest).
func (g *Generation) CheckValues(ctx context.Context) (int, error) {
	return g.EachValuePostings(ctx, func(int, *model.ValuePostings) error { return nil })
}

// EachValuePostings views and checks every value-posting range part of the generation, in key order — its columns
// agree, its rows are sorted by key and lie in the part's key range, its unit rows exist — calls f with each part's
// index in the manifest's table and its rows, and returns how many it read; an absent one is skipped.
func (g *Generation) EachValuePostings(ctx context.Context, f func(part int, p *model.ValuePostings) error) (int, error) {
	n := 0
	t := &g.Manifest.Values
	if len(t.Absent) != len(t.Addr) || len(t.Prefix) != len(t.Addr) || len(t.Depth) != len(t.Addr) {
		return 0, corrupt("value-posting table columns differ")
	}
	for i := range t.Addr {
		if t.Absent[i] != model.ReasonInvalid {
			continue
		}
		p, err := g.valuePart(ctx, i)
		if err != nil {
			return n, err
		}
		if err := f(i, p); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// valuePart views and checks value-posting range part i (not absent).
func (g *Generation) valuePart(ctx context.Context, i int) (*model.ValuePostings, error) {
	t := &g.Manifest.Values
	p := &model.ValuePostings{}
	if err := g.view(ctx, t.Addr[i], KindPortion, SecValuePostings, p); err != nil {
		return nil, err
	}
	rows := len(p.Sig)
	if len(p.Unit) != rows || len(p.Key) != rows {
		return nil, corrupt("value-posting part %d: columns differ", i)
	}
	in := KeyRange{Prefix: t.Prefix[i], Depth: t.Depth[i]}
	for r := range p.Sig {
		switch {
		case r > 0 && bytes.Compare(p.Sig[r-1][:], p.Sig[r][:]) > 0:
			return nil, corrupt("value-posting part %d: row %d is out of order", i, r)
		case !in.Contains(p.Sig[r]):
			return nil, corrupt("value-posting part %d: row %d is outside the part's key range", i, r)
		case int(p.Unit[r]) >= len(p.Units.Path):
			return nil, corrupt("value-posting part %d: row %d names unit %d of %d", i, r, p.Unit[r], len(p.Units.Path))
		}
	}
	return p, nil
}

// setValue is row r of value-posting part p as a value: its unit resolved to the generation's.
func (g *Generation) setValue(p *model.ValuePostings, r int) SetValue {
	u := p.Unit[r]
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return p.Strings.At(x)
	}
	lu := &p.Units
	v := SetValue{Unit: model.NoIndex, Key: p.Key[r], Kind: lu.Kind[u], Pkg: at(lu.Path[u])}
	if lu.Kind[u] == model.LinkUnitRepo {
		if gu, found := g.UnitOfDir(at(lu.Path[u]), at(lu.Config[u]), at(lu.Variant[u]), at(lu.Dir[u])); found {
			v.Unit = gu
		}
	}
	return v
}

// SetValues are the values of rows [lo, hi) of value-posting part p (EachValuePostings's), each with its unit
// resolved to the generation's.
func (g *Generation) SetValues(p *model.ValuePostings, lo, hi int) []SetValue {
	out := make([]SetValue, 0, hi-lo)
	for r := lo; r < hi; r++ {
		out = append(out, g.setValue(p, r))
	}
	return out
}
