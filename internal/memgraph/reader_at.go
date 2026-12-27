package memgraph

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The positional stored primitives: at(file:line) and inside(callable), read from the held file nodes,
// the callables' held first lines and derived heads, and the ops' sites decoded against their file's line starts.

// filePath is p as a repository-relative file path with its manifest rows: a path that is not relative is refused,
// as is one no file row has.
func (r *reader) filePath(p string) (clean string, rows []uint32, err error) {
	if p == "" {
		return "", nil, query.Refuse(query.InvalidArguments, errors.New("no path given"))
	}
	if !filepath.IsLocal(p) {
		return "", nil, query.Refuse(query.PathNotRelative, fmt.Errorf("path %q is not relative to the repository root", p))
	}
	clean = path.Clean(filepath.ToSlash(p))
	if rows = r.gr.fileRows(clean); len(rows) == 0 {
		return "", nil, query.Refuse(query.FileNotFound, fmt.Errorf("no file %s in generation %s", clean, r.gr.g.Pointer.Manifest))
	}
	return clean, rows, nil
}

// At answers at(path:line). Its result is every op of a callable spanning the line whose site starts on it, each
// value carrying its column (col: two ops of one line, as two closures written on it hold, are told apart); the
// innermost callable whose span holds the line is a node of the answer, not of its result (the line's operations are the list). A callable of the file whose span is not known (its derived
// facts are absent) is an absent break, and its ops are read too; so are the absent facts of the file's units. A line
// no callable spans is an empty answer, complete: the spans are stored.
func (r *reader) At(ctx context.Context, p string, line uint32) (*query.Section, error) {
	if line == 0 {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("line %d: lines count from 1", line))
	}
	p, rows, err := r.filePath(p)
	if err != nil {
		return nil, err
	}
	gr := r.gr
	d, here := &Desc{Name: string(query.AskAt), Ask: query.AskAt}, gr.absentFor(rows)
	cols := map[uint32]uint32{}
	res, err := gr.observed(ctx, d, func(*liveCounters) (*Result, error) {
		res := &Result{Desc: d, Ends: map[uint32][]string{}, Breaks: gr.absentBreaks(func(a unitAbsence) bool {
			return here(a) && (whole(a) || slices.ContainsFunc(a.places, func(p [2]uint32) bool { return p[0] <= line && line <= p[1] }))
		})}
		spans := gr.fileSpans(p)
		var fn []uint32
		if c, ok := innermost(spans, line); ok {
			fn = append(fn, c)
		}
		for _, s := range spans {
			if s.known && (line < s.first || s.last < line) {
				continue
			}
			f := gr.fns[s.node]
			if !s.known {
				res.Breaks = append(res.Breaks, ResBreak{At: s.node, Kind: "absent", Reason: absentOr(f.d.Head.Reason),
					Detail: "its span is not known", Paths: 1, Far: s.node, NoneStored: true})
			}
			t, err := gr.lineTableOf(ctx, s.node)
			if err != nil {
				return nil, err
			}
			for i := range f.b.Ops.Kind {
				if l, c := lineCol(t.starts, t.origin+f.b.Ops.Site[i].Start); l == line {
					v := f.value(uint32(i))
					res.Starts, cols[v] = append(res.Starts, v), c
				}
			}
		}
		res.Nodes = append(slices.Clone(fn), res.Starts...)
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	s, err := gr.Section(ctx, res)
	if err != nil {
		return nil, err
	}
	for i := range s.Nodes {
		nd := &s.Nodes[i]
		m, err := gr.NodeOf(nd.ID)
		if err != nil {
			return nil, err
		}
		if c, ok := cols[m]; ok {
			nd.Attrs = gr.sortedAttrs(append(nd.Attrs, query.Attr{Name: "col", Value: strconv.FormatUint(uint64(c), 10)}))
		}
	}
	return s, nil
}

// Inside answers inside(callable): neighbours over owns, forward, from a repository callable with a body; each
// value at an op carries its line and column, and each value and block its index in the callable (ix). The values a
// callable owns are its own rows, so the absent facts of its unit, and its own absent derived facts (no merge of
// them is held), are its breaks.
func (r *reader) Inside(ctx context.Context, handle string) (*query.Section, error) {
	gr := r.gr
	n, err := gr.nodeOfHandle(handle)
	if err != nil {
		return nil, err
	}
	if gr.Kinds[n] != KindCallable || !gr.Fn(n) {
		return nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s names no repository callable with a body", handle))
	}
	unit := gr.unitBase + gr.cl.Nodes.Unit[n]
	breaks := gr.absentBreaks(func(a unitAbsence) bool { return a.node == unit })
	f := gr.fns[n]
	if f.d.Head.Status != model.DeriveComplete {
		breaks = append(breaks, ResBreak{At: n, Kind: "absent", Reason: absentOr(f.d.Head.Reason),
			Detail: "its derived facts are absent: no merge of them is held", Paths: 1, Far: n, NoneStored: true})
	}
	s, err := r.neighbours(ctx, query.AskInside, []uint32{n}, []string{FamilyName(FamOwns)}, query.Forward, breaks)
	if err != nil {
		return nil, err
	}
	t, err := gr.lineTableOf(ctx, n)
	if err != nil {
		return nil, err
	}
	for i := range s.Nodes {
		nd := &s.Nodes[i]
		m, err := gr.NodeOf(nd.ID)
		if err != nil {
			return nil, err
		}
		if m == n || gr.Owner[m] != n { // n itself, or a break's node (an absent unit): no index inside n's body
			continue
		}
		ix := gr.Local(m)
		nd.Attrs = append(nd.Attrs, query.Attr{Name: "ix", Value: strconv.FormatUint(uint64(ix), 10)})
		if gr.Kinds[m] == KindValue && ix < uint32(len(f.b.Ops.Kind)) {
			line, col := lineCol(t.starts, t.origin+f.b.Ops.Site[ix].Start)
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "line", Value: strconv.FormatUint(uint64(line), 10)},
				query.Attr{Name: "col", Value: strconv.FormatUint(uint64(col), 10)})
		}
		nd.Attrs = r.gr.sortedAttrs(nd.Attrs)
	}
	return s, nil
}

// lineTableOf is callable c's line table: the file offset its body sites count from and its file's line starts.
func (gr *Graph) lineTableOf(ctx context.Context, c uint32) (*lineTable, error) {
	row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
	if err != nil {
		return nil, err
	}
	origin, starts, err := gr.g.Origin(ctx, row)
	if err != nil {
		return nil, err
	}
	return &lineTable{origin: origin, starts: starts}, nil
}
