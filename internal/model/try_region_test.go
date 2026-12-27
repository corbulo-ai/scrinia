package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// tryBody builds, by hand, the body of
//
//	try { a() } catch (e) { b(e) } finally { c() }
//
// as two protected regions: r0 holds the cleanup (finaliser b4), r1 the handler (b2) and has r0 as its parent.
// The protected blocks b1 and b5 belong to r1; the handler b2 runs in r0's scope; the normal path runs the cleanup
// inline in b3; b4 is the cleanup an escaping exception runs before it is raised again. The region rows and the
// protection column are written by hand: their builder methods land with their first producer.
func tryBody(t *testing.T) *Body {
	t.Helper()
	b := NewBodyBuilder()
	anyT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicAny, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	fnT := b.AddType(TypeSpec{Kind: TypeFunc, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	sym := func(name string) SymIx {
		return b.AddSym(SymFunction, b.String("m"), b.String(name), NoStr, 0, NoStr, NoStr, NoStr, 0)
	}
	fa, fb, fc := sym("a"), sym("b"), sym("c")
	h := func(typ TypeIx) OpHead { return OpHead{Prov: syntaxExact, Type: typ} }
	call := func(f SymIx, args ...ValIx) ValIx {
		return b.Call(h(anyT), CallPlain, b.FuncRef(h(fnT), FuncRefFunction, f, NoOp), NoOp, args...)
	}
	entry, body, handler, after, cleanup, body2 := b.NewBlock(), b.NewBlock(), b.NewBlock(), b.NewBlock(), b.NewBlock(), b.NewBlock()
	r0 := b.appendRegion(RegionTry, body, after, NoStr, 0, Site{}, NoBlock, cleanup, NoRegion)
	r1 := b.appendRegion(RegionTry, body, after, NoStr, 0, Site{}, handler, NoBlock, r0)
	b.body.Blocks.Try[body], b.body.Blocks.Try[body2], b.body.Blocks.Try[handler] = r1, r1, r0

	b.StartBlock(entry)
	b.Jump(Site{}, syntaxExact, EdgeCNext, body)

	b.StartBlock(body)
	call(fa)
	b.Jump(Site{}, syntaxExact, EdgeCNext, body2)

	b.StartBlock(handler)
	e := b.Catch(h(anyT))
	call(fb, e)
	b.Jump(Site{}, syntaxExact, EdgeCNext, after)

	b.StartBlock(after)
	call(fc)
	b.Zero(h(anyT))
	b.Return(Site{}, syntaxExact)

	b.StartBlock(cleanup)
	x := b.Catch(h(anyT))
	call(fc)
	b.Panic(Site{}, syntaxExact, x)

	b.StartBlock(body2)
	b.Jump(Site{}, syntaxExact, EdgeCNext, after)

	out, err := b.Finish()
	require.NoError(t, err)
	return out
}

func TestTryRegion_valid(t *testing.T) {
	body := tryBody(t)
	require.Equal(t, []RegionKind{RegionTry, RegionTry}, body.Regions.Kind)
	require.Equal(t, []BlockIx{NoBlock, 2}, body.Regions.Handler)
	require.Equal(t, []BlockIx{4, NoBlock}, body.Regions.Finally)
	require.Equal(t, []RegionIx{NoRegion, 0}, body.Regions.Parent)
	require.Equal(t, []RegionIx{NoRegion, 1, 0, NoRegion, NoRegion, 1}, body.Blocks.Try)
	require.Equal(t, []RegionIx{1, 0}, chain(body, 1), "the body is in the handler's region, then the cleanup's")
	first := OpIx(body.Blocks.Ops[2].Off)
	c, ok := body.AsCatch(first)
	require.True(t, ok, "the handler starts with the caught value")
	require.Equal(t, first, c.Op())
}

// zeroOp is the Zero op of tryBody's block 3, which the cases turn into a Catch outside a handler.
func zeroOp(b *Body) OpIx { return OpIx(b.Blocks.Ops[3].Off + b.Blocks.Ops[3].N - 1) }

func TestTryRegion_rejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(b *Body)
		want   string
	}{
		{"handler and finaliser on one row", func(b *Body) { b.Regions.Finally[1] = 4 }, "exactly one of a handler and a finaliser"},
		{"neither handler nor finaliser", func(b *Body) { b.Regions.Handler[1] = NoBlock }, "exactly one of a handler and a finaliser"},
		{"handler protected by its own region", func(b *Body) { b.Blocks.Try[2] = 1 }, "not by the region's parent"},
		{"finaliser inside its region", func(b *Body) { b.Blocks.Try[4] = 0 }, "not by the region's parent"},
		{"handler without a catch", func(b *Body) { b.Ops.Kind[b.Blocks.Ops[2].Off] = OpZero }, "does not start with a Catch"},
		{"catch outside a handler", func(b *Body) { b.Ops.Kind[zeroOp(b)] = OpCatch }, "not the first op of a handler"},
		{"head outside its region", func(b *Body) { b.Regions.Head[1] = 3 }, "is not protected by it"},
		{"entry in the middle of a region", func(b *Body) { b.Succs.To[b.Blocks.Succs[0].Off] = 5 }, "enters region 1 at block 5"},
		{"parent chain is a cycle", func(b *Body) { b.Regions.Parent[0] = 1 }, "cycle"},
		{"parent is not a protected region", func(b *Body) { b.Regions.Parent[1] = 7 }, "is not a protected region"},
		{"block protected by a missing region", func(b *Body) { b.Blocks.Try[5] = 9 }, "is not a protected region"},
		{"handler block outside the body", func(b *Body) { b.Regions.Handler[1] = 40 }, "outside"},
		{"another kind with a handler", func(b *Body) { b.Regions.Kind[1] = RegionLabeled }, "only a protected region"},
		{"ragged protection column", func(b *Body) { b.Blocks.Try = b.Blocks.Try[:2] }, "column Try has 2 rows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tryBody(t)
			tt.mutate(body)
			require.ErrorContains(t, Validate(body), tt.want)
		})
	}
}
