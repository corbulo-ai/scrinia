package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// as the array shrinks). The length change itself is not a stored value.
func (x *bx) pushPop(n treesitter.Node, a model.ValIx, name string) model.ValIx {
	at := x.typeOf(a)
	et := at.elem
	if at.is("bytes") {
		et = elemT("bytes1")
	}
	if et != nil {
		et = et.withLoc(at.loc)
	}
	var enc model.MayPanic // a storage byte array's encoding is read by each of its accesses (Panic 0x22)
	if storageBytes(at) {
		enc = model.PanicCorruptEncoding
	}
	lh := x.head(n, tUint256)
	lh.Panics = enc
	ln := x.typedV(x.b.Ops().Operator(lh, model.OperatorLen, a, model.NoOp), tUint256)
	wh := x.stmt(n, syn)
	wh.Panics = enc
	args := x.callArgs(n)
	switch {
	case name == "pop":
		one := x.intLit(n, tUint256, 1)
		last := x.typedV(x.b.Ops().Operator(x.head(n, tUint256), model.OperatorSub, ln, one), tUint256)
		z := x.typedV(x.b.Ops().Zero(x.head(n, et)), et)
		wh.Panics |= model.PanicPopEmpty // pop of an empty array (Panic 0x31)
		x.b.Ops().ElemWrite(wh, model.StoreIndex, a, last, z)
		return model.NoOp
	case len(args) == 0:
		z := x.typedV(x.b.Ops().Zero(x.head(n, et)), et)
		x.b.Ops().ElemWrite(wh, model.StoreIndex, a, ln, z)
		rh := x.head(n, et)
		rh.Panics = enc
		return x.typedV(x.b.Ops().ElemRead(rh, model.ElemIndex, a, ln), et)
	}
	v := x.exprWant(args[0].n, et)
	x.b.Ops().ElemWrite(wh, model.StoreIndex, a, ln, v)
	return model.NoOp
}

// wrap is T.wrap(v) or T.unwrap(t) of a user-defined value type: the value as the other type, unchanged.
func (x *bx) wrap(n treesitter.Node, ty typeRef, in bool) model.ValIx {
	args := x.callArgs(n)
	if len(args) != 1 {
		x.fail("line %d: wrap or unwrap of %d arguments", x.w.line(n.Start()), len(args))
		return model.NoOp
	}
	ut := &st{k: kUser, ref: ty}
	under := x.p.stText(x.p.typeOfName(ty.file, ty.owner, ty.name).Under, ty.file, ty.owner, "")
	to, from := ut, under
	if !in {
		to, from = under, ut
	}
	v := x.exprWant(args[0].n, from)
	x.ctxRow(n, rConversion)
	return x.typedV(x.b.Ops().Convert(x.head(n, to), model.ConvertTypeOnly, v), to)
}

// contract or interface (its address as that type), to an enum (the member of that ordinal).
func (x *bx) typeCall(n treesitter.Node, ty typeRef) model.ValIx {
	x.ctxRow(n, rConversion)
	args := x.callArgs(n)
	switch ty.kind {
	case declStruct:
		return x.structNew(n, ty, args)
	case declContract, declAbstract, declInterface, declEnum, declValueType:
		if len(args) != 1 {
			x.fail("line %d: conversion of %d arguments", x.w.line(n.Start()), len(args))
			return model.NoOp
		}
		return x.convert(n, args[0].n, &st{k: kUser, ref: ty})
	case declError:
		return x.errorValue(n, ty, args)
	case declLibrary, declEvent, declFunction, declConstant:
		// a call solc refuses (an event invoked without emit: "Event invocations have to be prefixed by emit" since
		// 0.5; makerdao dss's tests against a ds-test whose declaration differs from the one they were written for):
		// its callee is the type checker's error, its arguments still evaluated
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: ty.name})
		x.b.Unresolved(model.UnresolvedCallee, ty.name, model.ReasonTypeCheckError, x.site(n), sym, model.NoOp)
		var vals []model.ValIx
		for _, a := range args {
			vals = append(vals, x.expr(a.n))
		}
		return x.openCall(n, rDispatchedCall, sym, model.ReasonTypeCheckError, model.NoOp, vals, x.takeOptions())
	}
	x.fail("line %d: a call of the %s %s", x.w.line(n.Start()), declKindNames[ty.kind], ty.name)
	return model.NoOp
}

// but mappings are set from the arguments, evaluated in written order, then written in declaration order.
func (x *bx) structNew(n treesitter.Node, ty typeRef, args []arg) model.ValIx {
	t := &st{k: kUser, ref: ty, loc: "memory"}
	names, types := x.p.fieldsOf(t)
	var idx []int
	for i := range names {
		if types[i].k != kMap {
			idx = append(idx, i)
		}
	}
	vals := map[int]model.ValIx{}
	for k, a := range args {
		i := -1
		switch {
		case a.name != "":
			for j, nm := range names {
				if nm == a.name {
					i = j
				}
			}
		case k < len(idx):
			i = idx[k]
		}
		if i < 0 {
			x.fail("line %d: struct %s has no member for argument %d", x.w.line(n.Start()), ty.name, k)
			return model.NoOp
		}
		vals[i] = x.exprWant(a.n, types[i])
	}
	h := x.head(n, t)
	if len(vals) == len(idx) {
		h.Flags |= model.OpAllSet
	}
	o := x.typedV(x.b.Ops().ConstructObject(h, model.ObjectValue), t)
	for _, i := range idx {
		v, ok := vals[i]
		if !ok {
			continue
		}
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(ty.file), Recv: recvOf(ty), Name: names[i]})
		x.b.Ops().FieldWrite(x.stmt(n, syn), semantics(types[i], x.typeOf(v), false), o, sym, v)
	}
	return o
}

// contract (order 3d).
func (x *bx) newCall(n, callee treesitter.Node) model.ValIx {
	tn, ok := callee.Field(x.fl.name)
	if !ok {
		x.fail("line %d: new without its type", x.w.line(n.Start()))
		return model.NoOp
	}
	return x.newOf(n, callee, x.typeNode(tn, "memory", callee))
}

// misparsedNew is the type text of `new A.B[](n)`, which the grammar parses as the call of (new A).B[] — an
// array_access without an index whose base reaches a new_expression through member and index accesses — with the
// leading `new` removed; ok false for any other callee.
func (x *bx) misparsedNew(callee treesitter.Node) (string, bool) {
	if x.w.kind(callee) != "array_access" {
		return "", false
	}
	if _, hasIdx := callee.Field(x.fl.index); hasIdx {
		return "", false
	}
	for c := callee; ; {
		var next treesitter.Node
		var ok bool
		switch x.w.kind(c) {
		case "array_access":
			next, ok = c.Field(x.fl.base)
		case "member_expression":
			next, ok = c.Field(x.fl.object)
		case "new_expression":
			text, cut := strings.CutPrefix(strings.TrimSpace(x.w.text(callee)), "new")
			if !cut {
				return "", false
			}
			return strings.Join(strings.Fields(text), ""), true
		}
		if !ok {
			return "", false
		}
		c = x.unwrap(next)
	}
}

// newOf is the creation new T(…) of type t: a contract's instance, a fresh memory array or bytes/string of n zero
// elements; another type's creation is pending.
func (x *bx) newOf(n, callee treesitter.Node, t *st) model.ValIx {
	if t.k == kUser && (t.ref.kind == declContract || t.ref.kind == declAbstract) {
		x.ctxRow(n, rCreate)
		return x.create(n, callee, t.withLoc(""))
	}
	if (t.k != kArray || t.n >= 0) && !t.is("bytes") && !t.is("string") {
		return x.pendingCall(n, callee, rCreate, t, model.NoOp)
	}
	args := x.callArgs(n)
	ln := model.NoOp
	if len(args) == 1 {
		ln = x.exprWant(args[0].n, tUint256)
	}
	h := x.head(n, t)
	h.Panics = model.PanicMakeSize // a length too large to allocate (Panic 0x41)
	return x.typedV(x.b.Ops().ConstructCollection(h, model.CollectionMakeSlice, ln, model.NoOp), t)
}

// maxFreshStructs bounds the struct objects written out for one variable declared without a value: a struct with two
// members of a struct type, nested d deep, is 2^d objects. It is a bound against that growth
// and a chosen number, not derived from a capacity or a measurement. A member past it is open.
const maxFreshStructs = 256

// freshStructs are the struct objects made for one variable: those entered above the member being made, and their count.
type freshStructs struct {
	in   map[typeRef]bool
	made int
}

// fresh is what a variable of type t declared without a value holds (Solidity documentation, "Scoping and
// Declarations": the type's default value). A memory struct's or fixed-size array's is a new object of its own, which
// the variable refers to: what a function it is handed to writes into it is written into it. So is that of each
// member that is a struct or such an array itself. Any other type's is its zero.
func (x *bx) fresh(n treesitter.Node, t *st) model.ValIx {
	return x.freshIn(n, t, &freshStructs{in: map[typeRef]bool{}})
}

// freshIn is fresh of a member of the structs in entered. A struct that contains itself by value (solc refuses it:
// "Recursive struct definition") and one past the bound are open.
func (x *bx) freshIn(n treesitter.Node, t *st, in *freshStructs) model.ValIx {
	switch {
	case t == nil || t.loc != "memory":
	case t.k == kUser && t.ref.kind == declStruct:
		switch {
		case in.in[t.ref]:
			return x.freshOpen(n, t, model.ReasonTypeCheckError)
		case in.made == maxFreshStructs:
			return x.freshOpen(n, t, model.ReasonBudget)
		}
		in.in[t.ref] = true
		defer delete(in.in, t.ref)
		in.made++
		o := x.typedV(x.b.Ops().ConstructObject(x.head(n, t), model.ObjectValue), t)
		names, types := x.p.fieldsOf(t)
		for i, ft := range types {
			if ft == nil || !ft.madeWhole() {
				continue // as created: its zero
			}
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(t.ref.file), Recv: recvOf(t.ref), Name: names[i]})
			x.b.Ops().FieldWrite(x.stmt(n, syn), semantics(ft, ft, false), o, sym, x.freshIn(n, ft, in))
		}
		return o
	case t.madeWhole():
		return x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, model.NoOp, model.NoOp), t)
	}
	return x.typedV(x.b.Ops().Zero(x.head(n, t)), t)
}

// freshOpen is a struct object of a variable declared without a value that is not written out: its value is open, and
// making it runs no code of the program.
func (x *bx) freshOpen(n treesitter.Node, t *st, why model.Reason) model.ValIx {
	return x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: x.w.rowOf[n.Kind()]}, Kind: model.OpaqueValue,
		Reason: why, Open: model.LayerValue, Site: x.site(n), Sym: model.NoSym, Type: x.p.intern(t, x.b)}, open(why)), t)
}

// madeWhole reports a type whose default value in memory is a new object: a struct or an array of a fixed size.
func (t *st) madeWhole() bool {
	return t.k == kUser && t.ref.kind == declStruct || t.k == kArray && t.n >= 0
}
