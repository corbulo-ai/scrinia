package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// components are written at their positions.
func (x *bx) tuple(n treesitter.Node, want *st) model.ValIx {
	slots := x.slots(n)
	if len(slots) == 1 && slots[0] != nil {
		return x.exprWant(*slots[0], want)
	}
	t := &st{k: kTuple}
	vals := make([]model.ValIx, len(slots))
	for i, s := range slots {
		var w *st
		if want != nil && want.k == kTuple && i < len(want.mems) {
			w = want.mems[i]
		}
		vals[i] = model.NoOp
		if s != nil {
			vals[i] = x.exprWant(*s, w)
		}
		t.mems = append(t.mems, x.typeOf(vals[i]))
	}
	v := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, model.NoOp, model.NoOp), t)
	for i, s := range slots {
		if s != nil && vals[i] != model.NoOp {
			x.b.Ops().ElemWrite(x.stmt(*s, syn), model.StoreIndex, v, x.intLit(*s, tUint256, int64(i)), vals[i])
		}
	}
	return v
}

// at their indices.
func (x *bx) inlineArray(n treesitter.Node, want *st) model.ValIx {
	es := x.named(n)
	var et *st
	if want != nil && want.k == kArray {
		et = want.elem
	}
	vals := make([]model.ValIx, len(es))
	for i, e := range es {
		vals[i] = x.exprWant(e, et)
		if et == nil {
			et = x.typeOf(vals[i])
		}
	}
	t := &st{k: kArray, elem: et, n: int64(len(es)), loc: "memory"}
	v := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, model.NoOp, model.NoOp), t)
	for i, e := range es {
		x.b.Ops().ElemWrite(x.stmt(e, syn), model.StoreIndex, v, x.intLit(e, tUint256, int64(i)), vals[i])
	}
	return v
}

// same data.
func (x *bx) slice(n treesitter.Node) model.ValIx {
	base, _ := n.Field(x.fl.base)
	bv := x.expr(base)
	lo, hi := model.NoOp, model.NoOp
	if f, ok := n.Field(x.fl.from); ok {
		lo = x.exprWant(f, tUint256)
	}
	if t, ok := n.Field(x.fl.to); ok {
		hi = x.exprWant(t, tUint256)
	}
	t := x.typeOf(bv)
	return x.typedV(x.b.Ops().Slice(x.head(n, t), model.SliceSimple, bv, lo, hi), t)
}

// typeCast is an elementary conversion T(x) (address(x), uint8(x), bytes(s), …).
func (x *bx) typeCast(n treesitter.Node) model.ValIx {
	var tn treesitter.Node
	var arg treesitter.Node
	for _, c := range x.named(n) {
		switch x.w.kind(c) {
		case "primitive_type":
			tn = c
		case "call_argument":
			arg = c
		}
	}
	to := elemT(elementaryName(x.w.text(tn)))
	if to.isRef() {
		to = to.withLoc("memory")
	}
	return x.convert(n, arg, to)
}

// payable is payable(x): x as address payable.
func (x *bx) payable(n treesitter.Node) model.ValIx {
	for _, c := range x.named(n) {
		if x.w.kind(c) == "call_argument" {
			return x.convert(n, c, elemT("address payable"))
		}
	}
	x.fail("line %d: payable() without its argument", x.w.line(n.Start()))
	return model.NoOp
}

// a user-defined value type and its underlying type, bytes and string).
func (x *bx) convert(n, arg treesitter.Node, to *st) model.ValIx {
	v := x.expr(arg) // a literal keeps its own type: the conversion is of that constant
	from := x.typeOf(v)
	if from != nil && from.isRef() && to.isRef() && to.loc == "memory" && from.loc != "" {
		to = to.withLoc(from.loc) // bytes(s) keeps s's location: the same data
	}
	kind := model.ConvertValue
	if typeOnly(from, to) {
		kind = model.ConvertTypeOnly
	}
	h := x.head(n, to)
	if _, fromInt := from.isInt(); fromInt && to.k == kUser && to.ref.kind == declEnum {
		h.Panics = model.PanicEnumRange // an integer with no member of the enum (Panic 0x21)
	}
	return x.typedV(x.b.Ops().Convert(h, kind, v), to)
}

// typeOnly reports a conversion that changes nothing at run time.
func typeOnly(from, to *st) bool {
	if from == nil {
		return false
	}
	addrLike := func(t *st) bool {
		return t.isAddress() || (t.k == kUser && (t.ref.kind == declContract || t.ref.kind == declAbstract || t.ref.kind == declInterface))
	}
	switch {
	case addrLike(from) && addrLike(to):
		return true
	case (from.is("bytes") || from.is("string")) && (to.is("bytes") || to.is("string")):
		return true
	case from.k == kUser && from.ref.kind == declValueType, to.k == kUser && to.ref.kind == declValueType:
		return true
	}
	return false
}
