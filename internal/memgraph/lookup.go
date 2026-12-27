package memgraph

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The stored-table lookups that the lookup questions read (step 4.12, ticket 2.15): no traversal, the
// rows as stored. file(path) and its scan read the manifest's file table; aggregate reads a unit's aggregate portion
// (held once at load); function(slice) is a callable's own values and derived head; get(file:line) the callable
// enclosing a line. Every lookup fails loudly on a row it cannot resolve: nothing is skipped.

// ErrAggregateAbsent is returned for a unit whose aggregate portion is not stored (its aggregate step failed).
var ErrAggregateAbsent = errors.New("memgraph: the unit's aggregate portion is absent")

// Pointer is the generation the graph holds: its project, repository, commit and manifest address.
func (gr *Graph) Pointer() store.Pointer { return gr.g.Pointer }

// Coverage is the generation's coverage table (per stage, label and count), as stored in its manifest.
func (gr *Graph) Coverage() []query.CoverageRow {
	t := &gr.g.Manifest.Coverage
	out := make([]query.CoverageRow, len(t.Stage))
	for i := range t.Stage {
		out[i] = query.CoverageRow{Stage: t.Stage[i].String(), Label: gr.g.Manifest.Strings.At(t.Label[i]), N: t.N[i]}
	}
	return out
}

// BuildUnits are the generation's build units in unit order (the aggregate lookup's keys).
func (gr *Graph) BuildUnits() ([]query.Unit, error) {
	t := &gr.g.Manifest.Units
	str := &gr.g.Manifest.Strings
	out := make([]query.Unit, gr.g.UnitCount())
	for u := range out {
		p, cfg, err := gr.g.UnitName(uint32(u))
		if err != nil {
			return nil, fmt.Errorf("memgraph: unit %d: %w", u, err)
		}
		if u >= len(t.Variant) || int(t.Variant[u]) >= str.Len() {
			return nil, fmt.Errorf("memgraph: unit %d names no variant", u)
		}
		out[u] = query.Unit{Path: p, Config: cfg, Variant: str.At(t.Variant[u])}
	}
	return out, nil
}

// Files scans the manifest's file table in its order (path, then unit).
func (gr *Graph) Files() ([]query.FileRow, error) {
	units, err := gr.BuildUnits()
	if err != nil {
		return nil, err
	}
	t := &gr.g.Manifest.Files
	out := make([]query.FileRow, len(t.Path))
	for i := range t.Path {
		var unit *query.Unit
		if t.Unit[i] != model.NoIndex {
			if int(t.Unit[i]) >= len(units) {
				return nil, fmt.Errorf("memgraph: file row %d names unit %d of %d", i, t.Unit[i], len(units))
			}
			unit = &units[t.Unit[i]]
		}
		out[i] = query.FileRow{Path: t.Strings.At(t.Path[i]), Unit: unit, Class: t.Class[i].String(),
			Lines: t.Lines[i], NonBlank: t.NonBlank[i]}
	}
	return out, nil
}

// File is file(path): the file table's rows for path (one per unit owning it); none when no file has the path.
func (gr *Graph) File(path string) ([]query.FileRow, error) {
	all, err := gr.Files()
	if err != nil {
		return nil, err
	}
	var out []query.FileRow
	for _, r := range all {
		if r.Path == path {
			out = append(out, r)
		}
	}
	return out, nil
}

// Aggregate is aggregate(unit): the unit's stored aggregate portion.
func (gr *Graph) Aggregate(unit query.Unit) (*model.AggregatePortion, error) {
	units, err := gr.BuildUnits()
	if err != nil {
		return nil, err
	}
	for u, p := range units {
		if p != unit {
			continue
		}
		if gr.aggs[u] == nil {
			return nil, fmt.Errorf("%w: %v", ErrAggregateAbsent, unit)
		}
		return gr.aggs[u], nil
	}
	return nil, fmt.Errorf("memgraph: no unit %v", unit)
}

// Head is a callable's derived head (cyclomatic complexity, nesting, lines, status): the function(slice) lookup's
// metrics part. A node that is no callable with a body is an error.
func (gr *Graph) Head(n uint32) (model.DerivedHead, error) {
	if int(n) >= len(gr.Kinds) || gr.Kinds[n] != KindCallable || !gr.Fn(n) {
		return model.DerivedHead{}, fmt.Errorf("memgraph: node %d is no callable with a body", n)
	}
	return gr.fns[n].d.Head, nil
}

// Inside is function(slice)'s values: the value nodes callable n owns, in node order.
func (gr *Graph) Inside(n uint32) ([]uint32, error) {
	if int(n) >= len(gr.Kinds) || gr.Kinds[n] != KindCallable || !gr.Fn(n) {
		return nil, fmt.Errorf("memgraph: node %d is no callable with a body", n)
	}
	f := gr.fns[n] // its values are its own range, the first of its local kinds (nodeColumns)
	gr.Stats.LookupSteps.Add(int64(f.n[0]))
	var out []uint32
	for i := uint32(0); i < f.n[0]; i++ {
		out = append(out, f.value(i))
	}
	return out, nil
}

// FileCallables are the repository callables with a body declared in the file at path, in node order.
func (gr *Graph) FileCallables(_ context.Context, path string) ([]uint32, error) {
	spans := gr.fileSpans(path)
	out := make([]uint32, len(spans))
	for i, s := range spans {
		out[i] = s.node
	}
	return out, nil
}

// Enclosing is get(file:line) for callables: the callable with a body whose span (its first line and the lines its
// derived head states) holds line and is the smallest such; ok is false when none does. A callable of the file whose
// span is not known (its derived facts are absent) is an error: it may be the one.
func (gr *Graph) Enclosing(_ context.Context, path string, line uint32) (n uint32, ok bool, err error) {
	spans := gr.fileSpans(path)
	for _, s := range spans {
		if !s.known {
			return 0, false, fmt.Errorf("memgraph: callable %d of %s states no span: its derived facts are absent", s.node, path)
		}
	}
	n, ok = innermost(spans, line)
	return n, ok, nil
}

// innermost is the smallest known span of spans holding line. Of equal spans, one the program writes is inner to one
// its language declares (gr.synthetic): a module's initialiser scope spans its whole file, so a file holding one
// function and nothing else gives both the same lines, and a place in it names the function.
func innermost(spans []callableSpan, line uint32) (n uint32, ok bool) {
	best, bestSynthetic := uint32(0), false
	for _, s := range spans {
		if !s.known || line < s.first || s.last < line {
			continue
		}
		size := s.last - s.first
		if !ok || size < best || (size == best && bestSynthetic && !s.synthetic) {
			n, ok, best, bestSynthetic = s.node, true, size, s.synthetic
		}
	}
	return n, ok
}

// callableSpan is a callable's lines: known only when its derived head states them (DerivedHead.Lines, ≥ 1 on every
// complete head: structureColumns); synthetic when its language declares it (gr.synthetic).
type callableSpan struct {
	node, first, last uint32
	known, synthetic  bool
}

// fileSpans are the spans of the repository callables with a body declared in the file at path (any of its rows),
// in node order: each callable's first line and its derived head's lines, from the file → callables table made at
// load (gr.fileCallables).
func (gr *Graph) fileSpans(path string) []callableSpan {
	var cs []uint32
	for _, r := range gr.fileRows(path) {
		cs = append(cs, gr.fileCallables[gr.fileBase+r]...)
	}
	slices.Sort(cs) // a path of several rows: each row's callables are in node order, the rows' are disjoint
	gr.Stats.LookupSteps.Add(int64(len(cs)))
	var out []callableSpan
	for _, c := range cs {
		f := gr.fns[c]
		s := callableSpan{node: c, first: f.line, synthetic: gr.isSynthetic(c)}
		if h := f.d.Head; h.Status == model.DeriveComplete {
			s.last, s.known = f.line+h.Lines-1, true
		}
		out = append(out, s)
	}
	return out
}

// CallableIndex is a repository callable's unit-wide index: its row of the unit's FunctionMetrics and TestShapes.
func (gr *Graph) CallableIndex(n uint32) (uint32, error) {
	if int(n) >= len(gr.cl.Nodes.Unit) || gr.cl.Nodes.Unit[n] == model.NoIndex {
		return 0, fmt.Errorf("memgraph: node %d is no repository callable", n)
	}
	return gr.cl.Nodes.Row[n], nil
}
