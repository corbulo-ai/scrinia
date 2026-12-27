package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Each case breaks one invariant of a valid body and names the violation Validate must report.
func TestValidate_rejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(b *Body)
		want   string
	}{
		{"sub-kind outside its enum", func(b *Body) { b.Ops.Sub[4] = 9 }, "sub-kind 9"},
		{"sub-kind on a kind without one", func(b *Body) { b.Ops.Sub[2] = 1 }, "sub-kind 1"},
		{"panic mark the kind cannot raise", func(b *Body) { b.Ops.Panics[2] = PanicNilDeref }, "panic marks"},
		{"flag the kind cannot carry", func(b *Body) { b.Ops.Flags[2] = OpSpread }, "flags"},
		{"zero provenance", func(b *Body) { b.Ops.Prov[0] = Provenance{} }, "invalid provenance"},
		{"value op without a type", func(b *Body) { b.Ops.Type[2] = NoType }, "inconsistent with result"},
		{"operand outside the op table", func(b *Body) { b.Ops.A[2] = 99 }, "outside"},
		{"unused slot holds a value", func(b *Body) { b.Ops.C[2] = 0 }, "unused slot"},
		{"odd incoming list", func(b *Body) { b.Ops.Extra[4].N = 3 }, "odd incoming"},
		{"incoming from a missing block", func(b *Body) { b.Operands[b.Ops.Extra[4].Off] = 7 }, "incoming block 7"},
		{"block without exit", func(b *Body) { b.Blocks.Exit[1] = ExitInvalid }, "no exit"},
		{"branch with wrong successor kinds", func(b *Body) { b.Succs.Kind[0] = EdgeCNext }, "do not fit"},
		{"jump with a value", func(b *Body) { b.Blocks.Args[1] = Span{Off: 0, N: 1} }, "exit values"},
		{"successor outside the block table", func(b *Body) { b.Succs.To[0] = 40 }, "successor 40"},
		{"value-flow edge as a successor", func(b *Body) { b.Succs.Kind[2] = EdgeVDefUse }, "not a control kind"},
		{"ops not covered by blocks", func(b *Body) { b.Blocks.Ops[2].N = 0 }, "cover 4 of 5"},
		{"column length mismatch", func(b *Body) { b.Ops.Site = b.Ops.Site[:3] }, "column Site has 3 rows, want 5 (as Kind)"},
		{"undefined local role", func(b *Body) { b.Locals.Role[0] = LocalRole(40) }, "not a defined"},
		{"string span outside the bytes", func(b *Body) { b.Strings.Spans[0].N = 1000 }, "outside"},
		{"basic kind on a non-basic type", func(b *Body) { b.Types.Kind[0] = TypeNamed }, "does not match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := shortCircuitBody(t)
			require.NoError(t, Validate(body))
			tt.mutate(body)
			require.ErrorContains(t, Validate(body), tt.want)
		})
	}
}

func TestValidate_emptyBody(t *testing.T) {
	require.ErrorContains(t, Validate(&Body{}), "no entry block")
}

// selectBody is `select { case <-ch: }` with ch a parameter; before names what the arm block does before its
// receive: nothing, or another use of ch (the first op is then no communication op), or the arm has no op at all.
func selectBody(before string) (*Body, error) {
	b := NewBodyBuilder()
	boolT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicBool, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	chT := b.AddType(TypeSpec{Kind: TypeChan, Elem: boolT, Key: NoType, Sym: NoSym, Len: -1, Flags: TypeChanSend | TypeChanRecv})
	ch := b.AddLocal(b.String("ch"), chT, LocalParam, 0, Site{Start: 7, End: 9})
	h := func(ty TypeIx) OpHead { return OpHead{Site: Site{Start: 20, End: 24}, Prov: syntaxExact, Type: ty} }
	entry, arm := b.NewBlock(), b.NewBlock()
	b.StartBlock(entry)
	b.Param(h(chT), ParamPositional, ch, 0)
	u := b.Use(h(chT), ch)
	b.Select(Site{Start: 12, End: 30}, syntaxExact, []BlockIx{arm}, NoBlock)
	b.StartBlock(arm)
	switch before {
	case "use":
		b.Use(h(chT), ch)
		b.ChanRecv(h(boolT), RecvPlain, u)
	case "":
		b.ChanRecv(h(boolT), RecvPlain, u)
	}
	b.Return(Site{Start: 28, End: 30}, syntaxExact)
	return b.Finish() // Finish validates the body
}

// The first op of a select arm's block is the arm's communication op: which communication the arm waits on is
// stored, not a convention of the translator.
func TestValidate_selectArmStartsWithItsCommunication(t *testing.T) {
	body, err := selectBody("")
	require.NoError(t, err)
	require.NoError(t, Validate(body))
	_, err = selectBody("use")
	require.ErrorContains(t, err, "select arm 0 (block 1) starts with Use, not its communication op")
	_, err = selectBody("empty")
	require.ErrorContains(t, err, "select arm 0 (block 1) has no communication op")
}
