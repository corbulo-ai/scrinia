package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// receiverOps are the ops of body b whose value is the body's own receiver (model.ReceiverOps): its Param op of kind
// Receiver, and each Use whose one reaching definition (du, the body's stored def→use rows) is that Param, exactly.
func receiverOps(b *model.Body, du *model.DefUses, w *work) model.ReceiverOps {
	o := &b.Ops
	recv := map[uint32]bool{}
	for i, k := range o.Kind {
		w.Add(1)
		if k == model.OpParam && model.ParamKind(o.Sub[i]) == model.ParamReceiver {
			recv[uint32(i)] = true
		}
	}
	var out model.ReceiverOps
	if len(recv) == 0 {
		return out
	}
	defs := map[model.OpIx]int{} // per Use op: its definitions
	exact := map[model.OpIx]bool{}
	for k, to := range du.To {
		w.Add(1)
		defs[to]++
		exact[to] = du.Reason[k] == model.DefUseExact && recv[du.From[k]]
	}
	for i := range o.Kind {
		op := model.OpIx(i)
		if recv[uint32(i)] || o.Kind[i] == model.OpUse && defs[op] == 1 && exact[op] {
			out.Op = append(out.Op, op)
		}
	}
	return out
}
