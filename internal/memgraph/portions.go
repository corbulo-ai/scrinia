package memgraph

import (
	"context"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A publication run's per-unit portions: what a run reads of each callable alone is one portion per
// build unit, made from that unit's own facts and stored by the caller under a key of the unit's stored inputs, so an
// edit of one unit remakes that unit's portion alone; the run's global passes read the merged portions and run over
// the generation. A portion names a callable by its key within the unit, never by a number of the generation, which
// another generation's manifest may give another unit; a fact of another unit is read when the portions are merged,
// never stored in one.

// PortionSettle settles build unit u's portion of the running publication run: the stored output when the run holds
// one under the unit's key, else mk's (stored under the key). ran reports whether mk ran. The caller keys a unit's
// portion by its stored inputs and the run's code.
type PortionSettle func(u uint32, mk func() ([]byte, error)) (out []byte, ran bool, err error)

// UsePortions has the publication run about to run settle its per-unit portions through settle (nil: each portion is
// made, nothing is reused), until UsePortions(nil).
func (gr *Graph) UsePortions(settle PortionSettle) { gr.portions, gr.netOwn = settle, nil }

// unitPortions settles the portion of every build unit holding a callable keep admits (in unit order; its callables in
// node order, made by mk) and hands each to use with whether it was made this run and the node of a callable key of
// the unit. what names the run in errors.
func (gr *Graph) unitPortions(ctx context.Context, what string, keep func(f *fnInfo) bool, mk func(cs []uint32) ([]byte, error),
	use func(u uint32, b []byte, ran bool, at func(model.KeyHash) (uint32, bool)) error) (err error) {
	byUnit := map[uint32][]uint32{}
	for c, f := range gr.fns {
		if f == nil || !keep(f) {
			continue
		}
		u := gr.cl.Nodes.Unit[c]
		byUnit[u] = append(byUnit[u], uint32(c))
	}
	units := make([]uint32, 0, len(byUnit))
	for u := range byUnit {
		units = append(units, u)
	}
	slices.Sort(units)
	// its working set is the run's while it settles the portions (run_charge.go): the callables by unit, and the
	// portion being read; what the caller settles from them it charges as its own
	work := gr.newRunCharge()
	defer func() { err = cmpErr(err, work.release()) }()
	listed := heapBytes(byUnit) + heapBytes(units)
	for _, u := range units {
		if err := ctx.Err(); err != nil {
			return err
		}
		cs := byUnit[u]
		mkU := func() ([]byte, error) { return mk(cs) }
		var b []byte
		ran := true
		var err error
		if gr.portions != nil {
			b, ran, err = gr.portions(u, mkU)
		} else {
			b, err = mkU()
		}
		if err != nil {
			return fmt.Errorf("memgraph: the %s portion of %s: %w", what, gr.buildUnitName(u), err)
		}
		at := map[model.KeyHash]uint32{}
		for _, c := range cs {
			at[gr.cl.Nodes.Key[c]] = c
		}
		if err := work.set(listed + capacity.AllocBytes(int64(cap(b))) + heapBytes(at)); err != nil {
			return err
		}
		if err := use(u, b, ran, func(k model.KeyHash) (uint32, bool) { c, ok := at[k]; return c, ok }); err != nil {
			return fmt.Errorf("memgraph: the %s portion of %s: %w", what, gr.buildUnitName(u), err)
		}
	}
	return nil
}
