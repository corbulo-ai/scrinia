package lang

import "github.com/corbulo-ai/scrinia/internal/model"

// handsValuesOn are the op kinds that hand their value operands on: a call, a write, a yield.
var handsValuesOn = map[model.OpKind]bool{model.OpCall: true, model.OpOpaqueCall: true, model.OpFieldWrite: true, model.OpElemWrite: true,
	model.OpStore: true, model.OpCopyMembers: true, model.OpCopyElems: true, model.OpAppend: true, model.OpGlobalWrite: true,
	model.OpChanSend: true, model.OpYield: true}

// neededSummaryOps are the ops of b whose value is used by an exit, a write or a call, directly or through other ops and
// locals: a call among them produces something returned, written or handed on (the line of §2).
func neededSummaryOps(b *model.Body) []bool {
	n := len(b.Ops.Kind)
	needed := make([]bool, n)
	defs := map[model.Operand][]model.OpIx{} // local → the values defined or assigned to it
	var work []model.OpIx
	need := func(v model.OpIx) {
		if int(v) < n && !needed[v] {
			needed[v] = true
			work = append(work, v)
		}
	}
	captured := map[model.Operand]bool{}
	for i, k := range b.Ops.Kind {
		if k == model.OpDefine || k == model.OpAssign {
			defs[b.Ops.A[i]] = append(defs[b.Ops.A[i]], model.OpIx(b.Ops.B[i]))
		}
		if c, ok := b.AsClosure(model.OpIx(i)); ok {
			for _, l := range c.Captures() {
				captured[model.Operand(l)] = true
			}
		}
		if handsValuesOn[k] {
			model.ValueOperands(b, i, func(v model.OpIx, _ uint32) { need(v) })
		}
	}
	for l, vs := range defs {
		if captured[l] {
			for _, v := range vs {
				need(v)
			}
		}
	}
	for blk := range b.Blocks.Exit {
		sp := b.Blocks.Args[blk]
		for _, a := range b.Operands[sp.Off : sp.Off+sp.N] {
			need(model.OpIx(a))
		}
	}
	for len(work) > 0 {
		i := work[len(work)-1]
		work = work[:len(work)-1]
		model.ValueOperands(b, int(i), func(v model.OpIx, _ uint32) { need(v) })
		if b.Ops.Kind[i] == model.OpUse {
			for _, v := range defs[b.Ops.A[i]] {
				need(v)
			}
		}
	}
	return needed
}
