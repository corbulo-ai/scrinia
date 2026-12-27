package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The receiver attributes, held from the derived per-body Receiver ops (model.ReceiverOps, which derive stores) and,
// for a closure, the stored capture rows (FamCapture):
//   - receiver (on a value): whether the value is its callable's own receiver — the Receiver Param, or a use it
//     exactly defines: yes or no;
//   - ownReceiver (on a call): whether the call's receiver operand is such a value: yes or no;
//   - ownInstance (on a value): whether the value is the code's own instance — its callable's own receiver or, in
//     a closure, the receiver its maker captures (each capture followed through the one definition of the parent's
//     captured local): yes or no;
//   - internalCall (on a call): whether the call runs on the code's own instance — it has no receiver, or its
//     receiver is ownInstance: yes or no;
//   - receiverWritten (on a call of a named function with a receiver): whether the source writes the receiver at the call
//     (this.f(), s.f()) or the language supplies it (Solidity's f(), super.f(), B.f(), a modifier): yes or no. In Solidity a
//     written this is a message the contract sends itself, in which the caller is the contract. Read from the stored sites:
//     a supplied receiver has the site of the whole callee, a written one lies inside it.
//
// A body whose derived facts are absent holds none of them (undecided, never no).
func init() {
	registerAttrs(
		&heldAttr{Name: "receiver", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok && f.d != nil {
					visit(yesNoOf(isReceiverOp(f, i)))
				}
			}},
		&heldAttr{Name: "ownReceiver", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok && f.d != nil && isCallOp(f.b.Ops.Kind[i]) {
					r := f.b.Ops.B[i]
					visit(yesNoOf(r != model.NoOperand && isReceiverOp(f, uint32(r))))
				}
			}},
		// ownInstance and internalCall join the stored capture rows: tested after the load holds them (Joined)
		&heldAttr{Name: "ownInstance", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Joined: true,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if is, known := gr.ownInstance(n); known {
					visit(yesNoOf(is))
				}
			}},
		&heldAttr{Name: "internalCall", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Joined: true,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok && f.d != nil && isCallOp(f.b.Ops.Kind[i]) {
					r := f.b.Ops.B[i]
					if r == model.NoOperand {
						visit(yesNoOf(true))
						return
					}
					if is, known := gr.ownInstance(f.value(uint32(r))); known {
						visit(yesNoOf(is))
					}
				}
			}},
		&heldAttr{Name: "receiverWritten", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok {
					if written, known := receiverWritten(f.b, i); known {
						visit(yesNoOf(written))
					}
				}
			}},
	)
}

// receiverWritten reports whether the source writes the receiver of op i, known where it is a call of a named function with one.
func receiverWritten(b *model.Body, i uint32) (written, known bool) {
	o := &b.Ops
	if o.Kind[i] != model.OpCall {
		return false, false
	}
	ref, recv := uint32(o.A[i]), o.B[i]
	if recv == model.NoOperand || ref >= uint32(len(o.Kind)) || uint32(recv) >= uint32(len(o.Kind)) || o.Kind[ref] != model.OpFuncRef {
		return false, false
	}
	callee, at := o.Site[ref], o.Site[recv]
	return at != callee && at.Start >= callee.Start && at.End <= callee.End, true
}

// isCallOp reports whether op kind k is a call with a receiver slot (OpCall, OpOpaqueCall).
func isCallOp(k model.OpKind) bool { return k == model.OpCall || k == model.OpOpaqueCall }

// isReceiverOp reports whether op i of f is one of its body's stored Receiver ops.
func isReceiverOp(f *fnInfo, i uint32) bool {
	ops := f.d.Receiver.Op
	k := sort.Search(len(ops), func(j int) bool { return uint32(ops[j]) >= i })
	return k < len(ops) && uint32(ops[k]) == i
}

// ownInstance reports whether value n is its callable's own receiver, or, in a closure, the receiver its maker
// captures: a use whose one exact definition (Derived.DefUse) is a capture op is followed to the one definition of
// the parent's captured local (its FamCapture row), and so on up the makers. known is false where a body on the way
// has no derived facts.
func (gr *Graph) ownInstance(n uint32) (is, known bool) {
	for seen := map[uint32]bool{}; !seen[n]; {
		seen[n] = true
		f, i, ok := gr.opOf(n)
		if !ok || f.d == nil {
			return false, false
		}
		if isReceiverOp(f, i) {
			return true, true
		}
		c := i
		if f.b.Ops.Kind[i] == model.OpUse {
			def, ok := exactDef(f.d, i)
			if !ok {
				return false, true
			}
			c = def
		}
		if c >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[c] != model.OpCaptureIn {
			return false, true
		}
		var defs []uint32
		gr.Rev.Edges(f.value(c), FamCapture, func(k uint32) { defs = append(defs, gr.Rev.To[k]) })
		if len(defs) != 1 {
			return false, true
		}
		n = defs[0]
	}
	return false, true
}

// exactDef is the one reaching definition of use op u, when it has exactly one and it is exact. The rows are in use
// order (derive's sortedUses): u's are one run, found by search.
func exactDef(d *model.Derived, u uint32) (uint32, bool) {
	to := d.DefUse.To
	k := sort.Search(len(to), func(j int) bool { return uint32(to[j]) >= u })
	if k >= len(to) || uint32(to[k]) != u || k+1 < len(to) && uint32(to[k+1]) == u || d.DefUse.Reason[k] != model.DefUseExact {
		return 0, false
	}
	return d.DefUse.From[k], true
}
