package store

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// fileRowKey and censusRowKey order the rows of an aggregate portion: its tables are sorted by them, one row per key.
func fileRowKey(f *model.AggregateFiles, i int) uint32 {
	return uint32(f.Lang[i])<<8 | uint32(f.Class[i])
}

func censusRowKey(c *model.CallCensus, i int) uint32 {
	return uint32(c.Lang[i])<<16 | uint32(c.Class[i])<<8 | uint32(c.Kind[i])
}

// CheckAggregate checks an aggregate portion: its unit table names its own unit in row 0, and its counter tables
// are well formed (CheckAggregateRows).
func CheckAggregate(p *model.AggregatePortion) error {
	u := &p.Units
	if n := len(u.Path); n == 0 || len(u.Config) != n || len(u.Variant) != n || len(u.Dir) != n || len(u.Kind) != n ||
		u.Kind[0] != model.LinkUnitRepo {
		return corrupt("aggregate portion does not name its unit")
	}
	for i := range u.Path {
		for _, x := range []model.StrIx{u.Path[i], u.Config[i], u.Variant[i], u.Dir[i]} {
			if x != model.NoStr && int(x) >= p.Strings.Len() {
				return corrupt("aggregate portion unit table names a missing string")
			}
		}
	}
	if m := &p.Metrics; len(m.Kind) != len(m.Class) || len(m.Params) != len(m.Class) || len(m.FanOut) != len(m.Class) {
		return corrupt("aggregate portion function metric columns differ")
	}
	if err := checkUnitEdges(p); err != nil {
		return err
	}
	if err := checkEffects(p); err != nil {
		return err
	}
	if _, err := demandEntries(&p.Demand, &p.Strings); err != nil {
		return err
	}
	if t := &p.Tests; len(t.Role) != len(t.Callable) || len(t.Asserts) != len(t.Callable) || len(t.Doubles) != len(t.Callable) ||
		len(t.Sleeps) != len(t.Callable) {
		return corrupt("aggregate portion test shape columns differ")
	}
	return CheckAggregateRows(&p.Files, &p.Calls)
}

// checkUnitEdges checks the unit edge rows: equal columns, targets in the unit table and never the unit itself,
// rows strictly ascending by (class, target, node), and the site ranges covering the site table in order with the
// counts the rows state.
func checkUnitEdges(p *model.AggregatePortion) error {
	e, s := &p.Edges, &p.EdgeSites
	n := len(e.Class)
	if len(e.Target) != n || len(e.Node) != n || len(e.NodeType) != n || len(e.Exact) != n || len(e.Dispatch) != n || len(e.Imported) != n || len(e.Off) != n+1 ||
		len(s.Op) != len(s.Callable) || len(s.Exact) != len(s.Callable) {
		return corrupt("aggregate portion unit edge columns differ")
	}
	if e.Off[0] != 0 || int(e.Off[n]) != len(s.Callable) {
		return corrupt("aggregate portion unit edge sites do not cover the site table")
	}
	for i := 0; i < n; i++ {
		if e.Target[i] == 0 || int(e.Target[i]) >= len(p.Units.Path) {
			return corrupt("aggregate portion unit edge names target %d of %d units", e.Target[i], len(p.Units.Path))
		}
		if e.Off[i+1] < e.Off[i] || uint64(e.Off[i+1]-e.Off[i]) != e.Exact[i]+e.Dispatch[i] {
			return corrupt("aggregate portion unit edge %d has %d sites for %d exact and %d dispatch", i, int64(e.Off[i+1])-int64(e.Off[i]), e.Exact[i], e.Dispatch[i])
		}
		if i == 0 {
			continue
		}
		if c := cmpEdgeKey(e, i-1, i); c >= 0 {
			return corrupt("aggregate portion unit edges are not one row per key in key order")
		}
	}
	return nil
}

func cmpEdgeKey(e *model.UnitEdges, a, b int) int {
	if e.Class[a] != e.Class[b] {
		return cmp.Compare(e.Class[a], e.Class[b])
	}
	if e.Target[a] != e.Target[b] {
		return cmp.Compare(e.Target[a], e.Target[b])
	}
	return bytes.Compare(e.Node[a][:], e.Node[b][:])
}

// CheckAggregateRows checks the counter tables of an aggregate portion or of the generation aggregate: equal column
// lengths, and each table strictly ascending by its key (one row per key, in key order).
func CheckAggregateRows(f *model.AggregateFiles, c *model.CallCensus) error {
	if n := len(f.Lang); len(f.Class) != n || len(f.Files) != n || len(f.Lines) != n || len(f.NonBlank) != n {
		return corrupt("aggregate file row columns differ")
	}
	if n := len(c.Lang); len(c.Class) != n || len(c.Kind) != n || len(c.Calls) != n || len(c.Sites) != n {
		return corrupt("aggregate call census columns differ")
	}
	for i := 1; i < len(f.Lang); i++ {
		if fileRowKey(f, i-1) >= fileRowKey(f, i) {
			return corrupt("aggregate file rows are not one row per key in key order")
		}
	}
	for i := 1; i < len(c.Lang); i++ {
		if censusRowKey(c, i-1) >= censusRowKey(c, i) {
			return corrupt("aggregate call census rows are not one row per key in key order")
		}
	}
	return nil
}

// AggregateBlob encodes an aggregate portion as its KindAggregate blob.
func AggregateBlob(p *model.AggregatePortion) ([]byte, error) {
	if err := CheckAggregate(p); err != nil {
		return nil, err
	}
	b := NewBuilder(KindAggregate, NewStamps(0))
	if err := b.Add(SecAggregate, 0, 0, p); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// viewAggregate views the aggregate portion of a KindAggregate blob, checked.
func viewAggregate(b *Blob, a Addr) (*model.AggregatePortion, error) {
	i, ok := b.First(SecAggregate)
	if !ok || b.Kind != KindAggregate {
		return nil, corrupt("blob %s is not a %v blob", a, KindAggregate)
	}
	p := &model.AggregatePortion{}
	if err := b.View(i, SecAggregate, p); err != nil {
		return nil, err
	}
	return p, CheckAggregate(p)
}

// aggregates reads the counters of the aggregate portion of every unit that has one, in unit order: the manifest's
// fold reads them, and their number per unit is bounded by the key vocabulary (languages × classes × kinds), never
// by the unit's files or calls. Each blob's counters are copied and the blob released before the next is opened.
func (pb Publication) aggregates(ctx context.Context, links *LinkResult) ([]*GenerationAggregate, [][]DemandEntry, error) {
	var out []*GenerationAggregate
	var demand [][]DemandEntry
	for u, a := range links.Aggregate {
		if links.AggregateAbsent[u] != model.ReasonInvalid {
			continue // its counters are unknown: the unit table carries the reason
		}
		m, err := pb.Source.Open(ctx, pb.Project, a)
		if err != nil {
			return nil, nil, &run.ToolError{Err: fmt.Errorf("aggregate portion of unit %d: %w", u, err)}
		}
		p, err := viewAggregate(m.Blob, a)
		if err != nil {
			return nil, nil, errors.Join(fmt.Errorf("aggregate portion of unit %d: %w", u, err), m.Close())
		}
		d, err := demandEntries(&p.Demand, &p.Strings) // strings copied out of the blob before it is released
		if err != nil {
			return nil, nil, errors.Join(fmt.Errorf("aggregate portion of unit %d: %w", u, err), m.Close())
		}
		demand = append(demand, d)
		cp := &GenerationAggregate{
			Files: model.AggregateFiles{Lang: slices.Clone(p.Files.Lang), Class: slices.Clone(p.Files.Class), Files: slices.Clone(p.Files.Files),
				Lines: slices.Clone(p.Files.Lines), NonBlank: slices.Clone(p.Files.NonBlank)},
			Calls: model.CallCensus{Lang: slices.Clone(p.Calls.Lang), Class: slices.Clone(p.Calls.Class), Kind: slices.Clone(p.Calls.Kind),
				Calls: slices.Clone(p.Calls.Calls), Sites: slices.Clone(p.Calls.Sites)},
			Counts: p.Counts,
		}
		if err := m.Close(); err != nil {
			return nil, nil, err
		}
		out = append(out, cp)
	}
	return out, demand, nil
}

// foldAggregates sums the units' counters by key into the generation aggregate, through the bounded merge (merge:
// one cursor per unit): each unit's tables are sorted by key, so equal keys arrive together and the output is in
// key order with one row per key.
func foldAggregates(ps []*GenerationAggregate) GenerationAggregate {
	var out GenerationAggregate
	for _, p := range ps {
		out.Counts.Exported += p.Counts.Exported
		out.Counts.TestFiles += p.Counts.TestFiles
		out.Counts.TestFilesWithoutCase += p.Counts.TestFilesWithoutCase
		out.Counts.TestCases += p.Counts.TestCases
	}
	lens := make([]int, len(ps))
	for i, p := range ps {
		lens[i] = len(p.Files.Lang)
	}
	f := &out.Files
	merge(lens, func(a, b cursor) bool {
		return fileRowKey(&ps[a.run].Files, a.row) < fileRowKey(&ps[b.run].Files, b.row)
	}, func(c cursor) {
		in := &ps[c.run].Files
		if n := len(f.Lang); n == 0 || fileRowKey(f, n-1) != fileRowKey(in, c.row) {
			f.Lang, f.Class = append(f.Lang, in.Lang[c.row]), append(f.Class, in.Class[c.row])
			f.Files, f.Lines, f.NonBlank = append(f.Files, 0), append(f.Lines, 0), append(f.NonBlank, 0)
		}
		n := len(f.Lang) - 1
		f.Files[n], f.Lines[n], f.NonBlank[n] = f.Files[n]+in.Files[c.row], f.Lines[n]+in.Lines[c.row], f.NonBlank[n]+in.NonBlank[c.row]
	})
	for i, p := range ps {
		lens[i] = len(p.Calls.Lang)
	}
	cs := &out.Calls
	merge(lens, func(a, b cursor) bool {
		return censusRowKey(&ps[a.run].Calls, a.row) < censusRowKey(&ps[b.run].Calls, b.row)
	}, func(c cursor) {
		in := &ps[c.run].Calls
		if n := len(cs.Lang); n == 0 || censusRowKey(cs, n-1) != censusRowKey(in, c.row) {
			cs.Lang, cs.Class, cs.Kind = append(cs.Lang, in.Lang[c.row]), append(cs.Class, in.Class[c.row]), append(cs.Kind, in.Kind[c.row])
			cs.Calls, cs.Sites = append(cs.Calls, 0), append(cs.Sites, 0)
		}
		n := len(cs.Lang) - 1
		cs.Calls[n], cs.Sites[n] = cs.Calls[n]+in.Calls[c.row], cs.Sites[n]+in.Sites[c.row]
	})
	return out
}

// Aggregate views unit u's aggregate portion; an *AbsentError with the reason when the unit has none.
func (g *Generation) Aggregate(ctx context.Context, u uint32) (*model.AggregatePortion, error) {
	t := &g.Manifest.Units
	if int(u) >= len(t.Aggregate) || int(u) >= len(t.AggregateAbsent) {
		return nil, corrupt("no unit %d", u)
	}
	if r := t.AggregateAbsent[u]; r != model.ReasonInvalid {
		return nil, &AbsentError{What: fmt.Sprintf("aggregate portion of unit %d", u), Reason: r}
	}
	p := &model.AggregatePortion{}
	if err := g.view(ctx, t.Aggregate[u], KindAggregate, SecAggregate, p); err != nil {
		return nil, err
	}
	return p, CheckAggregate(p)
}

// PrintAggregate writes the counter tables of an aggregate portion (a unit's, or the generation aggregate) under
// title, one line per row in key order: the notation -explain and the aggregate fixtures share. Languages print as
// their numbers (the model names no language).
func PrintAggregate(w io.Writer, title string, f *model.AggregateFiles, c *model.CallCensus) error {
	if _, err := fmt.Fprintf(w, "aggregate %s\n", title); err != nil {
		return err
	}
	for i := range f.Lang {
		if _, err := fmt.Fprintf(w, "  files lang %d %v: files %d lines %d non-blank %d\n", f.Lang[i], f.Class[i], f.Files[i], f.Lines[i], f.NonBlank[i]); err != nil {
			return err
		}
	}
	for i := range c.Lang {
		if _, err := fmt.Fprintf(w, "  calls lang %d %v %v: rows %d sites %d\n", c.Lang[i], c.Class[i], c.Kind[i], c.Calls[i], c.Sites[i]); err != nil {
			return err
		}
	}
	return nil
}

// PrintFunctionMetrics writes the function metric rows of a unit's aggregate portion, one line per callable in
// unit-wide callable order, each named by names (the callables' names in that order).
func PrintFunctionMetrics(w io.Writer, m *model.FunctionMetrics, names []string) error {
	if len(names) != len(m.Class) {
		return corrupt("%d function metric rows but %d callable names", len(m.Class), len(names))
	}
	for i := range m.Class {
		if _, err := fmt.Fprintf(w, "  callable %s: %v %v params %d fan-out %d\n", names[i], m.Class[i], m.Kind[i], m.Params[i], m.FanOut[i]); err != nil {
			return err
		}
	}
	return nil
}

// PrintUnitEdges writes the unit edge rows of a unit's aggregate portion, one line per row in key order: the class,
// the target (a unit by path, configuration and variant; a node by its kind and the package of its interface, or
// the repository unit of that package the build holds), the
// counts, whether it is imported, and the callables of its sites in site order (names: the unit's callables' names
// in unit-wide order).
func PrintUnitEdges(w io.Writer, p *model.AggregatePortion, names []string) error {
	e, s := &p.Edges, &p.EdgeSites
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return p.Strings.At(x)
	}
	for i := range e.Class {
		t := e.Target[i]
		var target string
		switch k := p.Units.Kind[t]; k {
		case model.LinkUnitDispatch:
			target = "interface node of " + str(p.Units.Path[t])
		case model.LinkUnitFallback:
			target = "fallback node"
		case model.LinkUnitRepo:
			target = fmt.Sprintf("%s [%s] %s", str(p.Units.Path[t]), str(p.Units.Config[t]), str(p.Units.Variant[t]))
			if e.Node[i] != (model.KeyHash{}) {
				target = "interface node of " + target
			}
		case model.LinkUnitInvalid, model.LinkUnitLibrary, model.LinkUnitMissing, model.LinkUnitOpaque, model.LinkUnitFailed:
			target = fmt.Sprintf("%v %s", k, str(p.Units.Path[t]))
		}
		var sites []string
		for r := e.Off[i]; r < e.Off[i+1]; r++ {
			if int(s.Callable[r]) >= len(names) {
				return corrupt("unit edge site names callable %d of %d", s.Callable[r], len(names))
			}
			sites = append(sites, names[s.Callable[r]])
		}
		if _, err := fmt.Fprintf(w, "  edge %v -> %s: exact %d dispatch %d imported %d sites %v\n", e.Class[i], target, e.Exact[i], e.Dispatch[i],
			e.Imported[i], sites); err != nil {
			return err
		}
	}
	return nil
}
