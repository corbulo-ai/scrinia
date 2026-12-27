package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// uses builds a body's use index (model.UseTable): every value operand of every op and every argument of every
// block exit, grouped by the value used. It is a counting sort of the operand columns by value: users are visited
// in op order, then exits in block order, so each value's run is in that order.
func uses(b *model.Body, w *work) model.UseTable {
	nops := len(b.Ops.Kind)
	first := make([]uint32, nops+1)
	each := func(visit func(v, op model.OpIx, blk model.BlockIx, slot uint32)) {
		for i := 0; i < nops; i++ {
			w.Add(1)
			model.ValueOperands(b, i, func(v model.OpIx, slot uint32) { visit(v, model.OpIx(i), model.NoBlock, slot) })
		}
		for blk, sp := range b.Blocks.Args {
			w.Add(1)
			for k, v := range b.Operands[sp.Off : sp.Off+sp.N] {
				if int(v) < nops {
					visit(model.OpIx(v), model.NoOp, model.BlockIx(blk), uint32(k))
				}
			}
		}
	}
	each(func(v, _ model.OpIx, _ model.BlockIx, _ uint32) { first[v+1]++ })
	for v := 0; v < nops; v++ {
		first[v+1] += first[v]
	}
	n := first[nops]
	t := model.UseTable{Value: make([]model.OpIx, n), Op: make([]model.OpIx, n), Block: make([]model.BlockIx, n), Slot: make([]uint32, n)}
	each(func(v, op model.OpIx, blk model.BlockIx, slot uint32) {
		r := first[v]
		first[v]++
		t.Value[r], t.Op[r], t.Block[r], t.Slot[r] = v, op, blk, slot
	})
	return t
}
