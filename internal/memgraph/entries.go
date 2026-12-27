package memgraph

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// entryRows are the generation's entry rows as the reader shows them, read by the first question that asks and kept for the
// held graph's life (Graph.entryRows): the manifest's table is fixed.
type entryRows struct{ rows []query.Entry }

// Entries are the generation's stored entry rows (query.Reader Entries).
func (r *reader) Entries(ctx context.Context) ([]query.Entry, error) {
	h, err := r.gr.entryRows.get(ctx, r.gr.loadEntryRows)
	if err != nil {
		return nil, err
	}
	return h.rows, nil
}

func (gr *Graph) loadEntryRows(ctx context.Context) (*entryRows, error) {
	rows, err := gr.readEntries(ctx)
	if err != nil {
		return nil, err
	}
	gr.lifeGrew(capacity.HeapBytes(rows, nil)) // held for the graph's life: a lifetime cache (life_charge.go)
	return &entryRows{rows}, nil
}

// readEntries reads the manifest's entry table (store.EntryTable) into rows: each with the function its key names,
// where the repository declares one, and its place: the registration's line for a row a wiring item states, the
// declaration of the function stating it for a row with a body and no item (a function the runner calls, a guess by
// a name, an assertion a convention reads), the handler's declaration for a row no body states, and the file alone
// (line 0) where such a row names no function.
func (gr *Graph) readEntries(ctx context.Context) ([]query.Entry, error) {
	e := &gr.g.Manifest.Entries
	if len(e.Entry) == 0 {
		return nil, nil
	}
	// a body's callable by its unit, file and row in the file: what an entry row names it by
	type body struct{ unit, file, row uint32 }
	byBody := make(map[body]uint32, len(gr.fns))
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
		if err != nil {
			return nil, fmt.Errorf("memgraph: the stored row of callable %d: %w", c, err)
		}
		byBody[body{row.Unit, row.File, row.Row}] = uint32(c)
	}
	files := &gr.g.Manifest.Files
	pathOf := make(map[[2]uint32]string, len(files.Path))
	for i, p := range files.Path {
		if files.Unit[i] != model.NoIndex {
			pathOf[[2]uint32{files.Unit[i], files.File[i]}] = files.Strings.At(p)
		}
	}
	out := make([]query.Entry, len(e.Entry))
	for i := range e.Entry {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("memgraph: reading entry row %d: %w", i, err)
		}
		row := &out[i]
		row.Kind = strings.TrimPrefix(e.Entry[i].String(), "Entry")
		row.Basis = strings.TrimPrefix(e.Basis[i].String(), "Basis")
		switch e.Runs[i] {
		case model.RunsConcurrent:
			row.Concurrent = new(bool)
			*row.Concurrent = true
		case model.RunsOnce, model.RunsInTurn:
			row.Concurrent = new(bool)
		case model.RunsUnstated: // nothing states it: Concurrent stays nil
		default:
			return nil, fmt.Errorf("memgraph: entry row %d states runs %d, which names no value", i, e.Runs[i])
		}
		row.Exact = e.Compl[i] == model.CompletenessExact
		if e.Compl[i] == model.CompletenessOpen {
			row.Open = e.Reason[i].String()
		}
		if m := e.Method[i]; m != model.MethodNone {
			row.Method = strings.TrimPrefix(m.String(), "Method")
		}
		if s := e.Path[i]; s != model.NoStr {
			row.Key, row.Keyed = e.Strings.At(s), true
		}
		row.Test = e.Class[i] == model.CodeClassTest
		handler, named := gr.entryHandler(e.Callable[i], e.Unit[i])
		if named {
			nd, err := gr.place(ctx, handler)
			if err != nil {
				return nil, fmt.Errorf("memgraph: the handler of entry row %d: %w", i, err)
			}
			row.Handler = &nd
		}
		at := handler // a row no body states is at its handler's declaration
		if e.Row[i] != model.NoIndex {
			c, ok := byBody[body{e.Unit[i], e.File[i], e.Row[i]}]
			if !ok {
				return nil, fmt.Errorf("memgraph: entry row %d is stated by row %d of file %d of unit %d, which the graph holds no body of",
					i, e.Row[i], e.File[i], e.Unit[i])
			}
			at, named = c, true
			row.Test = gr.testCode(c)
			if x := e.Item[i]; x != model.NoIndex {
				f := gr.fns[c] // its wiring items are its nodes off[5] onward (localKinds), in stored order
				if x >= f.n[5] {
					return nil, fmt.Errorf("memgraph: entry row %d names wiring item %d of a body that holds %d", i, x, f.n[5])
				}
				at = f.off[5] + x
			}
		}
		if !named {
			p, ok := pathOf[[2]uint32{e.Unit[i], e.File[i]}]
			if !ok {
				return nil, fmt.Errorf("memgraph: entry row %d names file %d of unit %d, which no file row names", i, e.File[i], e.Unit[i])
			}
			row.Path = p
			continue
		}
		nd, err := gr.place(ctx, at)
		if err != nil {
			return nil, fmt.Errorf("memgraph: the place of entry row %d: %w", i, err)
		}
		row.Path, row.Line = nd.File, nd.Line
	}
	return out, nil
}

// entryHandler is the repository callable an entry row's key names: the one of the row's unit where several units
// declare the key, the only one otherwise. ok false for a row naming no function (a zero key) and for a key the
// repository declares no body of.
func (gr *Graph) entryHandler(key model.KeyHash, unit uint32) (uint32, bool) {
	if key == (model.KeyHash{}) {
		return 0, false
	}
	cs := gr.byKey[key]
	for _, c := range cs {
		if gr.cl.Nodes.Unit[c] == unit {
			return c, true
		}
	}
	if len(cs) == 1 {
		return cs[0], true
	}
	return 0, false
}
