package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The builder refuses the no-value sentinel where a slot reads a value, when the op is written, naming the op and
// the slot: an operator's operand, a call's argument, a Merge's incoming value, a branch's condition. A slot
// that takes none (a call's receiver, OperandOptVal) still takes NoOp. The body is never returned.
func TestBodyBuilder_RefusesAnUnsetValueNamed(t *testing.T) {
	type build func(b *BodyBuilder, h OpHead, v ValIx, entry, other BlockIx)
	for _, tt := range []struct {
		name  string
		build build
		want  string
	}{
		{"an operator's first operand", func(b *BodyBuilder, h OpHead, _ ValIx, _, _ BlockIx) {
			b.Operator(h, OperatorNeg, NoOp, NoOp)
		}, "op 1 (Operator) A (X): "},
		{"a binary operator's second operand", func(b *BodyBuilder, h OpHead, v ValIx, _, _ BlockIx) {
			b.Operator(h, OperatorAdd, v, NoOp)
		}, "op 1 (Operator Add) B (Y): "},
		{"a call's argument", func(b *BodyBuilder, h OpHead, v ValIx, _, _ BlockIx) {
			b.Call(h, CallPlain, v, NoOp, v, NoOp)
		}, "op 1 (Call) extra 1 (Args): "},
		{"an extract's operand", func(b *BodyBuilder, h OpHead, _ ValIx, _, _ BlockIx) {
			b.Extract(h, NoOp, 0)
		}, "op 1 (Extract) A (Tuple): "},
		{"a merge's incoming value", func(b *BodyBuilder, h OpHead, v ValIx, entry, other BlockIx) {
			b.Merge(h, MergeShortCircuit, Incoming{From: entry, Value: v}, Incoming{From: other, Value: NoOp})
		}, "op 1 (Merge) incoming 1 (from block 1): "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := NewBodyBuilder()
			intT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicInt, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
			h := OpHead{Site: Site{Start: 1, End: 2}, Prov: syntaxExact, Type: intT}
			entry, other := b.NewBlock(), b.NewBlock()
			b.StartBlock(entry)
			v := b.Zero(h)
			tt.build(b, h, v, entry, other)
			b.Return(Site{Start: 1, End: 2}, syntaxExact)
			b.StartBlock(other)
			b.Return(Site{Start: 1, End: 2}, syntaxExact)
			body, err := b.Finish()
			require.Nil(t, body)
			require.ErrorIs(t, err, ErrUnsetValue)
			require.ErrorContains(t, err, tt.want)
		})
	}
	t.Run("a branch's condition", func(t *testing.T) {
		b := NewBodyBuilder()
		a, c := b.NewBlock(), b.NewBlock()
		b.StartBlock(a)
		b.Branch(Site{Start: 1, End: 2}, syntaxExact, NoOp, c, c)
		b.StartBlock(c)
		b.Return(Site{Start: 1, End: 2}, syntaxExact)
		_, err := b.Finish()
		require.ErrorIs(t, err, ErrUnsetValue)
		require.ErrorContains(t, err, "block 0 (Branch) arg 0: ")
	})
}
