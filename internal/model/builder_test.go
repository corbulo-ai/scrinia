package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

var syntaxExact = Prov(BasisSyntax, CompletenessExact)

// shortCircuitBody builds, by hand, the body of
//
//	func f(a, b bool) bool { return a && b }
//
// The right operand is evaluated only in block 1, which the branch on a reaches; the value of the expression is
// the Merge in block 2 of "a (false)" from block 0 and "b" from block 1.
func shortCircuitBody(t *testing.T) *Body {
	t.Helper()
	b := NewBodyBuilder()
	boolT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicBool, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	la := b.AddLocal(b.String("a"), boolT, LocalParam, 0, Site{Start: 7, End: 8})
	lb := b.AddLocal(b.String("b"), boolT, LocalParam, 0, Site{Start: 10, End: 11})
	entry, right, join := b.NewBlock(), b.NewBlock(), b.NewBlock()
	h := func(start, end uint32) OpHead {
		return OpHead{Site: Site{Start: start, End: end}, Prov: syntaxExact, Type: boolT}
	}

	b.StartBlock(entry)
	b.Param(h(7, 8), ParamPositional, la, 0)
	b.Param(h(10, 11), ParamPositional, lb, 1)
	ua := b.Use(h(32, 33), la)
	b.Branch(Site{Start: 32, End: 38}, syntaxExact, ua, right, join)

	b.StartBlock(right)
	ub := b.Use(h(37, 38), lb)
	b.Jump(Site{Start: 37, End: 38}, syntaxExact, EdgeCNext, join)

	b.StartBlock(join)
	m := b.Merge(h(32, 38), MergeShortCircuit, Incoming{From: entry, Value: ua}, Incoming{From: right, Value: ub})
	b.Return(Site{Start: 25, End: 38}, syntaxExact, m)

	body, err := b.Finish()
	require.NoError(t, err)
	return body
}

func TestBuilder_shortCircuit(t *testing.T) {
	body := shortCircuitBody(t)

	require.Equal(t, []OpKind{OpParam, OpParam, OpUse, OpUse, OpMerge}, body.Ops.Kind)
	require.Equal(t, []Span{{Off: 0, N: 3}, {Off: 3, N: 1}, {Off: 4, N: 1}}, body.Blocks.Ops)
	require.Equal(t, []ExitKind{ExitBranch, ExitJump, ExitReturn}, body.Blocks.Exit)

	// Block 0 branches: true to the right operand, false straight to the join.
	sp := body.Blocks.Succs[0]
	require.Equal(t, []BlockIx{1, 2}, body.Succs.To[sp.Off:sp.Off+sp.N])
	require.Equal(t, []EdgeKind{EdgeCTrue, EdgeCFalse}, body.Succs.Kind[sp.Off:sp.Off+sp.N])

	// The use of b (op 3) sits in block 1, which only the true edge reaches.
	use, ok := body.AsUse(3)
	require.True(t, ok)
	require.Equal(t, LocalIx(1), use.Local())

	m, ok := body.AsMerge(4)
	require.True(t, ok)
	require.Equal(t, MergeShortCircuit, m.Sub())
	require.Equal(t, []Incoming{{From: 0, Value: 2}, {From: 1, Value: 3}}, m.Incoming())

	p, ok := body.AsParam(1)
	require.True(t, ok)
	require.Equal(t, ParamPositional, p.Sub())
	require.Equal(t, uint32(1), p.Position())

	_, ok = body.AsCall(4)
	require.False(t, ok)
	require.Equal(t, "b", body.Strings.At(body.Locals.Name[1]))
}

// panicMarksBody builds the body of
//
//	func g(p *T, i int) int { return p.xs[i] / i }
//
// where T is a struct with field xs []int. The field read can dereference nil, the index can be out of range and
// the division can divide by zero; each op carries exactly that mark and no control edge.
func TestBuilder_panicMarks(t *testing.T) {
	b := NewBodyBuilder()
	intT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicInt, Bits: 0, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	tSym := b.AddSym(SymType, b.String("example.com/p"), b.String("T"), NoStr, 0, NoStr, NoStr, NoStr, 0)
	named := b.AddType(TypeSpec{Kind: TypeNamed, Elem: NoType, Key: NoType, Sym: tSym, Len: -1})
	ptrT := b.AddType(TypeSpec{Kind: TypePointer, Elem: named, Key: NoType, Sym: NoSym, Len: -1})
	sliceT := b.AddType(TypeSpec{Kind: TypeSlice, Elem: intT, Key: NoType, Sym: NoSym, Len: -1})
	xs := b.AddSym(SymField, b.String("example.com/p"), b.String("xs"), b.String("T"), 0, NoStr, NoStr, NoStr, 0)
	lp := b.AddLocal(b.String("p"), ptrT, LocalParam, 0, Site{})
	li := b.AddLocal(b.String("i"), intT, LocalParam, 0, Site{})
	entry := b.NewBlock()
	b.StartBlock(entry)
	head := func(typ TypeIx, panics MayPanic) OpHead {
		return OpHead{Prov: Prov(BasisTyped, CompletenessExact), Type: typ, Panics: panics}
	}
	b.Param(head(ptrT, 0), ParamPositional, lp, 0)
	b.Param(head(intT, 0), ParamPositional, li, 1)
	up := b.Use(head(ptrT, 0), lp)
	field := b.FieldRead(head(sliceT, PanicNilDeref), up, xs)
	ui := b.Use(head(intT, 0), li)
	elem := b.ElemRead(head(intT, PanicIndexRange), ElemIndex, field, ui)
	ui2 := b.Use(head(intT, 0), li)
	quo := b.Operator(head(intT, PanicDivideByZero), OperatorQuo, elem, ui2)
	b.Return(Site{}, Prov(BasisSyntax, CompletenessExact), quo)
	body, err := b.Finish()
	require.NoError(t, err)

	require.Equal(t, []MayPanic{0, 0, 0, PanicNilDeref, 0, PanicIndexRange, 0, PanicDivideByZero}, body.Ops.Panics)
	require.Empty(t, body.Succs.To, "implicit panics add no control edges")
	op, ok := body.AsOperator(quo)
	require.True(t, ok)
	require.Equal(t, OperatorQuo, op.Sub())
	require.Equal(t, elem, op.X())
	require.Equal(t, ui2, op.Y())
	require.Empty(t, op.Rest())
}

func TestBuilder_misuse(t *testing.T) {
	tests := []struct {
		name  string
		build func(b *BodyBuilder)
		want  string
	}{
		{"op outside a block", func(b *BodyBuilder) {
			b.NewBlock()
			b.Recover(OpHead{Prov: syntaxExact, Type: NoType})
		}, "no open block"},
		{"block never started", func(b *BodyBuilder) {
			b.NewBlock()
		}, "never started"},
		{"block left open", func(b *BodyBuilder) {
			b.StartBlock(b.NewBlock())
		}, "still open"},
		{"block started twice", func(b *BodyBuilder) {
			x := b.NewBlock()
			b.StartBlock(x)
			b.NoReturn(Site{}, syntaxExact)
			b.StartBlock(x)
		}, "started twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewBodyBuilder()
			tt.build(b)
			_, err := b.Finish()
			require.ErrorContains(t, err, tt.want)
		})
	}
}
