package memgraph

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// mapFn maps call-layer node c's facts and counts its nodes.
func (gr *Graph) mapFn(ctx context.Context, c uint32) (*fnInfo, error) {
	row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
	if err != nil {
		return nil, err
	}
	f := &fnInfo{mem: map[memKey]uint32{}, params: map[uint32]uint32{}, recv: model.NoIndex, rest: model.NoIndex,
		line: row.Line, fileOrd: row.File}
	if f.b, err = gr.g.Body(ctx, row); err != nil {
		return nil, err
	}
	if f.d, err = gr.g.Derived(ctx, row); err != nil {
		return nil, err
	}
	if f.x, err = gr.g.Across(ctx, row); err != nil {
		return nil, err
	}
	if f.accessStored, err = gr.g.StoresIn(ctx, row.Part, &model.AcrossFacts{}, "AcrossFacts.Access.Call"); err != nil {
		return nil, fmt.Errorf("memgraph: whether part %d stores the effect directions: %w", row.Part, err)
	}
	f.absent = f.d.Head.Status != model.DeriveComplete || f.x.Head.Status != model.DeriveComplete
	o := &f.b.Ops
	for i, k := range o.Kind {
		if k != model.OpParam {
			continue
		}
		if model.ParamKind(o.Sub[i]) == model.ParamReceiver {
			f.recv = uint32(i)
		} else {
			f.params[uint32(o.B[i])] = uint32(i)
			f.positions = append(f.positions, uint32(o.B[i]))
			if model.ParamKind(o.Sub[i]) == model.ParamRest {
				f.rest = uint32(o.B[i])
			}
		}
	}
	sort.Slice(f.positions, func(i, j int) bool { return f.positions[i] < f.positions[j] })
	nmerges := 0
	if f.d.Head.Status == model.DeriveComplete {
		nmerges = len(f.d.Merges.Block)
		f.n[10] = uint32(len(f.d.Preds.Kind))
	}
	f.n[0] = uint32(len(o.Kind) + nmerges)
	f.n[1] = uint32(len(f.b.Blocks.Succs) + 1)
	if f.x.Head.Status == model.DeriveComplete {
		x := f.x
		add := func(k model.MemNodeKind, ref, part uint32) {
			mk := memKey{k, ref, part}
			if _, ok := f.mem[mk]; !ok {
				f.mem[mk] = uint32(len(f.mem))
				f.keys = append(f.keys, mk)
			}
		}
		for r := range x.Hops.Use {
			add(x.Hops.Kind[r], x.Hops.Ref[r], x.Hops.Partition[r])
		}
		for r := range x.Prev.Def {
			add(x.Prev.Kind[r], x.Prev.Ref[r], x.Prev.Partition[r])
			add(model.MemDef, uint32(x.Prev.Def[r]), x.Prev.Partition[r])
		}
		for r := range x.MemMerges.Block {
			add(model.MemMerge, uint32(r), x.MemMerges.Partition[r])
			sp := x.MemMerges.In[r]
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				add(x.MemIn.Kind[k], x.MemIn.Ref[k], x.MemMerges.Partition[r])
			}
		}
		for r := range x.CallPairs.Partition {
			add(x.CallPairs.Kind[r], x.CallPairs.Ref[r], x.CallPairs.Partition[r])
		}
		f.n[2] = uint32(len(f.mem))
		f.n[3] = uint32(len(x.Objects.Kind))
		f.n[4] = uint32(len(x.Sets.Root))
		f.n[5] = uint32(len(x.Wiring.Op))
		if err := handlerOpsValid(&x.Wiring, f.b); err != nil {
			return nil, fmt.Errorf("%w: call-layer node %d: %w", store.ErrCorrupt, c, err)
		}
		f.n[6] = uint32(len(x.WiringMerges.Block))
		f.passed = passedCells(x)
		f.n[8], f.n[9] = uint32(len(f.passed)), uint32(len(x.Values.Members))
	}
	slots := uint32(0)
	for blk, e := range f.b.Blocks.Exit {
		if e == model.ExitReturn && f.b.Blocks.Args[blk].N > slots {
			slots = f.b.Blocks.Args[blk].N
		}
	}
	f.n[7] = slots
	return f, nil
}

func (f *fnInfo) value(i uint32) uint32 { return f.off[0] + i }

func (f *fnInfo) block(b model.BlockIx) uint32 {
	if b == model.NoBlock {
		return f.off[1] + f.n[1] - 1
	}
	return f.off[1] + uint32(b)
}

// callableOf is f's callable (its call-layer node). It is read at a block node: every callable has one, while one with
// no node of another kind (no value, no memory: an empty body) has the next callable's nodes where its own would be.
func (gr *Graph) callableOf(f *fnInfo) uint32 { return gr.Owner[f.block(model.NoBlock)] }

func (f *fnInfo) memNode(k model.MemNodeKind, ref, part uint32) uint32 {
	return f.off[2] + f.mem[memKey{k, ref, part}]
}

// handlerOpsValid checks the wiring rows' HandlerOp column: one per row, each the row's own op, a call op of the
// body (for a decorator's registration the call applying the decorator), an element write (for an element of a
// list router, the write storing it), or, for a keyed item, the member write of an object literal the call is passed
// (a provider's value prop).
func handlerOpsValid(w *model.AcrossWiring, b *model.Body) error {
	if len(w.HandlerOp) != len(w.Op) {
		return fmt.Errorf("%d wiring rows, %d HandlerOp", len(w.Op), len(w.HandlerOp))
	}
	for r, h := range w.HandlerOp {
		if h == w.Op[r] {
			continue
		}
		keyed := r < len(w.Kind) && (w.Kind[r] == model.ItemProvide || w.Kind[r] == model.ItemInject)
		if int(h) >= len(b.Ops.Kind) || b.Ops.Kind[h] != model.OpCall && b.Ops.Kind[h] != model.OpElemWrite &&
			(!keyed || b.Ops.Kind[h] != model.OpFieldWrite) {
			return fmt.Errorf("wiring row %d: HandlerOp %d is no call or element write op of the body", r, h)
		}
	}
	return nil
}
