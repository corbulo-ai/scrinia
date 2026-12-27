package memgraph

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// ValueAt names a question's subject by position: the held value nodes of the ops of kind ("Call", "Return", …)
// on line of file, inside the smallest callable whose span holds the line. kind may end in "/n" to pick the n-th
// such op in body order. It fails with store.ErrNotFound when no callable holds the line or no op matches.
func (gr *Graph) ValueAt(ctx context.Context, file string, line uint32, kind string) ([]uint32, error) {
	kind, nth, picked := strings.Cut(kind, "/")
	n := -1
	if picked {
		var err error
		if n, err = strconv.Atoi(nth); err != nil {
			return nil, fmt.Errorf("value index %q: %w", nth, err)
		}
	}
	c, ok, err := gr.Enclosing(ctx, file, line)
	if err != nil {
		return nil, err
	}
	if !ok || !gr.Fn(c) {
		return nil, fmt.Errorf("%w: no callable with a body holds %s:%d", store.ErrNotFound, file, line)
	}
	row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
	if err != nil {
		return nil, err
	}
	o := &gr.fns[c].b.Ops
	var out []uint32
	for i, k := range o.Kind {
		if k.String() != kind {
			continue
		}
		l, err := gr.g.Line(ctx, row, o.Site[i])
		if err != nil {
			return nil, err
		}
		if l != line {
			continue
		}
		v, ok := gr.Value(c, uint32(i))
		if !ok {
			return nil, fmt.Errorf("memgraph: op %d of %s:%d has no held value node", i, file, line)
		}
		out = append(out, v)
	}
	if len(out) == 0 || n >= len(out) {
		return nil, fmt.Errorf("%w: no %s op on %s:%d (index %d of %d)", store.ErrNotFound, kind, file, line, n, len(out))
	}
	if n >= 0 {
		return out[n : n+1], nil
	}
	return out, nil
}

// Callables names callables by declaration: the held callables of file whose stored name in their unit is name
// ("f", "T.M", "f.func1"). It fails with store.ErrNotFound when none is.
func (gr *Graph) Callables(ctx context.Context, file, name string) ([]uint32, error) {
	nodes, err := gr.FileCallables(ctx, file)
	if err != nil {
		return nil, err
	}
	var out []uint32
	for _, c := range nodes {
		row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
		if err != nil {
			return nil, err
		}
		if row.Name == name {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no callable %s in %s", store.ErrNotFound, name, file)
	}
	return out, nil
}
