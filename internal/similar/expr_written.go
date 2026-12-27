package similar

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// writtenOf appends to out the written expressions op a stands for, in written order: a itself when the language did
// not insert it; through an implicit conversion or load, the value it converts or loads (Go's boxing of an argument
// or result into an interface, a receiver's dereference; TypeScript's coercion of a tested value); each element of an
// implicit variadic pack; none for the nil an empty pack is (nothing is written there). An implicit call is the
// written construct the language lowers to it (a JSX element), itself. Any other implicit op stands for no
// established written expression: it is appended with why set, an unknown member, never dropped.
func (s *shaper) writtenOf(a model.Operand, out []written) []written {
	o := &s.b.Ops
	if int(a) >= len(o.Kind) || o.Flags[a]&model.OpImplicit == 0 {
		return append(out, written{op: uint32(a)})
	}
	k := o.Kind[a]
	switch {
	case k == model.OpConvert || k == model.OpLoad:
		return s.writtenOf(o.A[a], out)
	case k == model.OpConstructCollection && model.CollectionForm(o.Sub[a]) == model.CollectionVariadic:
		sp := o.Extra[a]
		for _, e := range s.b.Operands[sp.Off : sp.Off+sp.N] {
			out = s.writtenOf(e, out)
		}
		return out
	case k == model.OpLiteral && int(o.A[a]) < len(s.b.Lits.Kind) && s.b.Lits.Kind[o.A[a]] == model.LitNil:
		return out
	case k == model.OpCall:
		return append(out, written{op: uint32(a)})
	}
	return append(out, written{op: uint32(a), why: model.ReasonUnsupportedConstruct})
}

// switchSubject is the value a switch region's head compares: the left operand of its head block's equality, or the
// value its type test tests; ok false when the head decides on any other condition (a switch with no subject).
func switchSubject(b *model.Body, head model.BlockIx) (uint32, bool) {
	bl, o := &b.Blocks, &b.Ops
	if int(head) >= len(bl.Exit) || bl.Exit[head] != model.ExitBranch || bl.Args[head].N == 0 {
		return 0, false
	}
	c := b.Operands[bl.Args[head].Off]
	if int(c) >= len(o.Kind) {
		return 0, false
	}
	switch {
	case o.Kind[c] == model.OpOperator && model.OperatorKind(o.Sub[c]) == model.OperatorEq,
		o.Kind[c] == model.OpTypeAssert:
		if a := o.A[c]; int(a) < len(o.Kind) {
			return uint32(a), true
		}
	}
	return 0, false
}

// implicitOps are the ops of the handler and cleanup blocks of the protected regions the language adds
// (RegionImplicit); the blocks those continue into are not marked.
func implicitOps(b *model.Body) map[uint32]bool {
	out := map[uint32]bool{}
	rg, bl := &b.Regions, &b.Blocks
	for r, k := range rg.Kind {
		if k != model.RegionTry || rg.Flags[r]&model.RegionImplicit == 0 {
			continue
		}
		for _, blk := range []model.BlockIx{rg.Handler[r], rg.Finally[r]} {
			if blk == model.NoBlock || int(blk) >= len(bl.Ops) {
				continue
			}
			for i := bl.Ops[blk].Off; i < bl.Ops[blk].Off+bl.Ops[blk].N; i++ {
				out[i] = true
			}
		}
	}
	return out
}
