package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// opsBody builds, by hand, one body that uses each newer op kind, op form and the call-argument table:
//
//	async function* g(o, xs) {
//	  const v = await f(o, ...xs, 1)       // a call with a spread that is not its last argument, awaited
//	  yield v; yield* xs                    // a value yield and a delegating yield
//	  const r = {...o}; const {k, ...s} = o // member copies: all, and all except k
//	  o[k]; `${o}`; xs.slice(..., 1)        // a member by key, an overloadable coercion, a clamped slice
//	}
//
// The CallArgs row is appended by hand: its builder lands with its first producer.
func opsBody(t *testing.T) *Body {
	t.Helper()
	b := NewBodyBuilder()
	anyT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicAny, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	str := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicString, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1})
	one := b.AddLit(LitInt, 1, b.String("1"))
	b.AddType(TypeSpec{Kind: TypeLiteral, Elem: str, Key: NoType, Sym: NoSym, Len: -1, Lit: one})
	fSym := b.AddSym(SymFunction, b.String("m"), b.String("f"), NoStr, 0, NoStr, NoStr, NoStr, 0)
	kSym := b.AddSym(SymField, b.String("m"), b.String("k"), b.String("O"), 0, NoStr, NoStr, NoStr, 0)
	lo := b.AddLocal(b.String("o"), anyT, LocalParam, 0, Site{})
	lxs := b.AddLocal(b.String("xs"), anyT, LocalParam, 0, Site{})
	lv := b.AddLocal(b.String("v"), anyT, LocalVar, 0, Site{})
	h := func(flags OpFlags) OpHead { return OpHead{Prov: syntaxExact, Type: anyT, Flags: flags} }
	st := OpHead{Prov: syntaxExact, Type: NoType}
	b.StartBlock(b.NewBlock())
	b.Param(h(0), ParamPositional, lo, 0)
	b.Param(h(0), ParamPositional, lxs, 1)
	o, xs := b.Use(h(0), lo), b.Use(h(0), lxs)
	k := b.Literal(h(0), one, NoSym)
	callee := b.FuncRef(h(0), FuncRefFunction, fSym, NoOp)
	call := b.Call(h(0), CallPlain, callee, NoOp, o, xs, k)
	b.body.CallArgs = CallArgs{Op: []OpIx{call}, Index: []uint32{1}, Form: []ArgForm{ArgSpread}}
	v := b.Await(h(OpOverloadable), call)
	b.Define(st, AssignCopy, lv, v)
	b.Yield(h(0), YieldValue, v)
	b.Yield(h(0), YieldDelegate, xs)
	r := b.ConstructObject(h(0), ObjectValue)
	b.CopyMembers(st, CopyAll, r, o)
	s := b.ConstructObject(h(0), ObjectValue)
	b.CopyMembers(st, CopyExcept, s, o, kSym)
	b.ElemRead(OpHead{Prov: syntaxExact, Type: anyT, Panics: PanicNilDeref}, ElemMember, o, k)
	b.Convert(OpHead{Prov: syntaxExact, Type: str, Flags: OpImplicit | OpOverloadable}, ConvertCoerce, o)
	b.Slice(h(0), SliceClampedStep, xs, NoOp, NoOp, k)
	b.Return(Site{}, syntaxExact)
	out, err := b.Finish()
	require.NoError(t, err)
	return out
}

// The op indices of opsBody named by the cases.
const (
	opsCall       = 6
	opsAwait      = 7
	opsDelegate   = 10
	opsCopyAll    = 12
	opsCopyExcept = 14
)

func TestAdditionsOps_valid(t *testing.T) {
	body := opsBody(t)
	aw, ok := body.AsAwait(opsAwait)
	require.True(t, ok)
	require.Equal(t, OpIx(opsCall), aw.Value(), "the await settles the call")
	y, ok := body.AsYield(opsDelegate)
	require.True(t, ok)
	require.Equal(t, YieldDelegate, y.Sub())
	cp, ok := body.AsCopyMembers(opsCopyExcept)
	require.True(t, ok)
	require.Equal(t, CopyExcept, cp.Sub())
	require.Equal(t, []SymIx{1}, cp.Except())
	require.Equal(t, []LitIx{NoLit, NoLit, 0}, body.Types.Lit, "only the literal type holds a value")
	require.Equal(t, []RegionIx{NoRegion}, body.Blocks.Try, "a block no region protects")
}

func TestAdditionsOps_rejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(b *Body)
		want   string
	}{
		{"delegating yield without an iterable", func(b *Body) { b.Ops.A[opsDelegate] = Operand(NoOp) }, "delegating yield needs"},
		{"copy of all with exclusions", func(b *Body) { b.Ops.Extra[opsCopyAll] = b.Ops.Extra[opsCopyExcept] }, "1 excluded members for form All"},
		{"copy except without exclusions", func(b *Body) { b.Ops.Extra[opsCopyExcept].N = 0 }, "0 excluded members for form Except"},
		{"argument outside the call", func(b *Body) { b.CallArgs.Index[0] = 3 }, "argument 3 outside the call's 3 arguments"},
		{"argument of an op that is not a call", func(b *Body) { b.CallArgs.Op[0] = 2 }, "op 2 is not a call"},
		{"argument rows out of order", func(b *Body) {
			b.CallArgs = CallArgs{Op: []OpIx{opsCall, opsCall}, Index: []uint32{2, 1}, Form: []ArgForm{ArgSpread, ArgSpread}}
		}, "not in call then argument order"},
		{"undefined argument form", func(b *Body) { b.CallArgs.Form[0] = 7 }, "is not a defined model.ArgForm"},
		{"argument table and spread flag", func(b *Body) { b.Ops.Flags[opsCall] = OpSpread }, "also carries the Spread flag"},
		{"overloadable on a kind that runs no code", func(b *Body) { b.Ops.Flags[2] = OpOverloadable }, "flags"},
		{"literal type without its value", func(b *Body) { b.Types.Lit[2] = 9 }, "literal type value 9 outside 1"},
		{"value on a type that is not a literal", func(b *Body) { b.Types.Lit[0] = 0 }, "a Basic type has a literal value"},
		{"literal type without its element", func(b *Body) { b.Types.Elem[2] = NoType }, "needs its element type"},
		{"variant type without its declaration", func(b *Body) { b.Types.Kind[2], b.Types.Lit[2] = TypeVariant, NoLit }, "a Variant type needs its declaration"},
		{"undefined member flag", func(b *Body) {
			b.Types.Members[0] = Span{Off: 0, N: 1}
			b.TypeMembers = TypeMembers{Kind: []MemberKind{MemberField}, Name: []StrIx{NoStr}, Type: []TypeIx{0}, Tag: []StrIx{NoStr}, Flags: []MemberFlags{1 << 6}}
		}, "is not a defined model.MemberFlags"},
		{"ragged argument table", func(b *Body) { b.CallArgs.Form = b.CallArgs.Form[:0] }, "column Form has 0 rows"},
		{"ragged protection column", func(b *Body) { b.Blocks.Try = nil }, "column Try has 0 rows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := opsBody(t)
			tt.mutate(body)
			require.ErrorContains(t, Validate(body), tt.want)
		})
	}
}

// A type surface's protocol rows (TypeScript accessors run by FieldRead/FieldWrite, a conversion's method) are kept
// in order; AddProtocol refuses an op kind that runs no code, a sub-kind outside its enum, rows outside the
// surface's tables, a conversion without its target or a target on another kind, and a member on a non-field op.
func TestSurfaceProtocols(t *testing.T) {
	b := NewSurfaceBuilder()
	typ := b.AddSym(SymType, b.String("m"), b.String("V"), NoStr, 0, NoStr, NoStr, NoStr, 0)
	get := b.AddSym(SymMethod, b.String("m"), b.String("g"), b.String("V"), 1, NoStr, NoStr, NoStr, 0)
	mem := b.AddSym(SymField, b.String("m"), b.String("g"), b.String("V"), 0, NoStr, NoStr, NoStr, 0)
	str := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicString, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1, Lit: NoLit})
	require.NoError(t, b.AddProtocol(ProtocolSpec{Type: typ, Op: OpFieldRead, Member: mem, To: NoType, Method: get, Overrides: NoSym, Hides: NoSym}))
	require.NoError(t, b.AddProtocol(ProtocolSpec{Type: typ, Op: OpFieldWrite, Sub: uint8(AssignReference), Member: mem, To: NoType, Method: get, Overrides: NoSym, Hides: NoSym}))
	require.NoError(t, b.AddProtocol(ProtocolSpec{Type: typ, Op: OpConvert, Sub: uint8(ConvertCoerce), Member: NoSym, To: str, Method: get, Overrides: NoSym, Hides: NoSym}))
	require.Equal(t, []OpKind{OpFieldRead, OpFieldWrite, OpConvert}, b.Finish().Protocols.Op)

	tests := []struct {
		name string
		p    ProtocolSpec
		want string
	}{
		{"kind that runs no code", ProtocolSpec{Type: typ, Op: OpUse, Member: NoSym, To: NoType, Method: get, Overrides: NoSym, Hides: NoSym}, "not overloadable"},
		{"sub-kind outside its enum", ProtocolSpec{Type: typ, Op: OpConvert, Sub: 200, Member: NoSym, To: str, Method: get, Overrides: NoSym, Hides: NoSym}, "sub-kind 200"},
		{"method outside the symbols", ProtocolSpec{Type: typ, Op: OpFieldRead, Member: NoSym, To: NoType, Method: 9, Overrides: NoSym, Hides: NoSym}, "outside 3 symbols"},
		{"member outside the symbols", ProtocolSpec{Type: typ, Op: OpFieldRead, Member: 9, To: NoType, Method: get, Overrides: NoSym, Hides: NoSym}, "member 9 outside"},
		{"conversion without its target", ProtocolSpec{Type: typ, Op: OpConvert, Sub: uint8(ConvertCoerce), Member: NoSym, To: NoType, Method: get, Overrides: NoSym, Hides: NoSym}, "target type"},
		{"target on a field read", ProtocolSpec{Type: typ, Op: OpFieldRead, Member: NoSym, To: str, Method: get, Overrides: NoSym, Hides: NoSym}, "target type"},
		{"member on a conversion", ProtocolSpec{Type: typ, Op: OpConvert, Sub: uint8(ConvertCoerce), Member: mem, To: str, Method: get, Overrides: NoSym, Hides: NoSym}, "a member applies only"},
		{"overrides on a row of no accessor", ProtocolSpec{Type: typ, Op: OpConvert, Sub: uint8(ConvertCoerce), Member: NoSym, To: str, Method: get, Overrides: get}, "an accessor's"},
		{"hides on a row of no accessor", ProtocolSpec{Type: typ, Op: OpConvert, Sub: uint8(ConvertCoerce), Member: NoSym, To: str, Method: get, Overrides: NoSym, Hides: get}, "hides"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorContains(t, b.AddProtocol(tt.p), tt.want)
		})
	}
}
