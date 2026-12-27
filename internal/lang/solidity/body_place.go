package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// plKind is what a place is.
type plKind uint8

const (
	plLocal  plKind = iota + 1 // a local variable
	plField                    // a field of an object: a state variable of the instance, a struct member
	plElem                     // an element of an array or a mapping
	plOpaque                   // a place a later order translates (its value is opaque, a write to it is not stored)
)

// place is a location a value is read from or written to, its base and index already evaluated.
type place struct {
	kind  plKind
	l     local
	base  model.ValIx
	sym   model.SymIx
	index model.ValIx
	isMap bool
	bt    *st // plElem: the indexed value's type
	t     *st // the place's type, with the location of what holds it
	val   model.ValIx
}

// statePlace is a state variable: a field of the instance this (Solidity documentation, "State Variables"), in
// storage (or transient storage).
func (x *bx) statePlace(n treesitter.Node, r nameRef) place {
	t := x.p.stText(r.v.Type, r.owner.file, r.owner.name, "storage")
	this, ok := x.thisLocal()
	if !ok {
		x.fail("line %d: state variable %s outside a contract's member", x.w.line(n.Start()), r.v.Name)
		return place{kind: plOpaque, t: t, val: model.NoOp}
	}
	tv := x.typedV(x.b.Ops().Use(x.head(n, this.t), this.ix), this.t)
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(r.owner.file), Recv: r.owner.name, Name: r.v.Name})
	return place{kind: plField, base: tv, sym: sym, t: t}
}

// place evaluates the place an expression names: a local, a state variable, a member of a struct value, an element
// of an array or a mapping value; a parenthesised place.
func (x *bx) place(n treesitter.Node) place {
	n = x.unwrap(n)
	switch x.w.kind(n) {
	case "parenthesized_expression":
		return x.place(x.named(n)[0])
	case "identifier":
		r := x.lookup(x.w.text(n))
		switch r.kind {
		case refLocal:
			return place{kind: plLocal, l: r.l, t: r.l.t}
		case refState:
			return x.statePlace(n, r)
		case refConst, refFuncs, refType, refUnit, refBuiltin, refUnknown:
		}
	case "member_expression":
		obj, _ := n.Field(x.fl.object)
		prop, _ := n.Field(x.fl.property)
		if !x.isValue(obj) {
			break
		}
		bv := x.expr(obj)
		bt := x.typeOf(bv)
		if bt != nil && bt.k == kUser && bt.ref.kind == declStruct {
			names, types := x.p.fieldsOf(bt)
			for i, nm := range names {
				if nm == x.w.text(prop) {
					sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(bt.ref.file), Recv: recvOf(bt.ref), Name: nm})
					return place{kind: plField, base: bv, sym: sym, t: types[i]}
				}
			}
			x.fail("line %d: struct %s has no member %s", x.w.line(n.Start()), bt.ref.name, x.w.text(prop))
		}
		v := x.memberOf(n, bv)
		return place{kind: plOpaque, t: x.typeOf(v), val: v}
	case "array_access":
		idx, hasIdx := n.Field(x.fl.index)
		if !hasIdx { // T[] as a type: no place and no value of its own (reading it again would not end)
			v := x.opaque(n, x.w.rowOf[n.Kind()], nil)
			return place{kind: plOpaque, t: x.typeOf(v), val: v}
		}
		base, _ := n.Field(x.fl.base)
		bv := x.expr(base)
		bt := x.typeOf(bv)
		var kw, et *st
		isMap := false
		switch {
		case bt == nil:
		case bt.k == kMap:
			kw, et, isMap = bt.key, bt.elem.withLoc(bt.loc), true
		case bt.k == kArray:
			kw, et = tUint256, bt.elem.withLoc(bt.loc)
		case bt.is("bytes"):
			kw, et = tUint256, elemT("bytes1")
		case bt.k == kElem && len(bt.name) > 5 && bt.name[:5] == "bytes":
			kw, et = tUint256, elemT("bytes1") // a byte of a fixed-size bytes value (read only)
		}
		iv := x.exprWant(idx, kw)
		return place{kind: plElem, base: bv, index: iv, isMap: isMap, bt: bt, t: et}
	}
	v := x.expr(n)
	return place{kind: plOpaque, t: x.typeOf(v), val: v}
}

// isValue reports an expression that denotes a value, not a type, unit or builtin namespace.
func (x *bx) isValue(n treesitter.Node) bool {
	n = x.unwrap(n)
	if x.w.kind(n) != "identifier" {
		return true
	}
	r := x.lookup(x.w.text(n))
	switch r.kind {
	case refLocal, refState, refConst:
		return true
	case refBuiltin:
		return x.w.text(n) == "this"
	case refFuncs, refType, refUnit, refUnknown:
	}
	return false
}

// read reads a place: a local's value, a field, an element (a mapping's absent key reads zero: ElemMapIndex).
func (x *bx) read(pl place, n treesitter.Node) model.ValIx {
	switch pl.kind {
	case plLocal:
		return x.typedV(x.b.Ops().Use(x.head(n, pl.t), pl.l.ix), pl.t)
	case plField:
		return x.typedV(x.b.Ops().FieldRead(x.head(n, pl.t), pl.base, pl.sym), pl.t)
	case plElem:
		sub := model.ElemIndex
		if pl.isMap {
			sub = model.ElemMapIndex
		}
		h := x.head(n, pl.t)
		h.Panics = indexPanics(pl.bt)
		return x.typedV(x.b.Ops().ElemRead(h, sub, pl.base, pl.index), pl.t)
	case plOpaque:
	}
	return pl.val
}

// write stores v in a place with the assignment semantics of its data locations (sem AssignInvalid: computed).
func (x *bx) write(pl place, v model.ValIx, n treesitter.Node, sem model.AssignSemantics) {
	if v == model.NoOp {
		return
	}
	if sem == model.AssignInvalid {
		sem = semantics(pl.t, x.typeOf(v), pl.kind == plLocal)
	}
	switch pl.kind {
	case plLocal:
		x.b.Ops().Assign(x.stmt(n, syn), sem, pl.l.ix, v)
		x.markWritten(pl.l)
	case plField:
		x.b.Ops().FieldWrite(x.stmt(n, syn), sem, pl.base, pl.sym, v)
	case plElem:
		sub := model.StoreIndex
		if pl.isMap {
			sub = model.StoreMap
		}
		h := x.stmt(n, syn)
		h.Panics = indexPanics(pl.bt)
		x.b.Ops().ElemWrite(h, sub, pl.base, pl.index, v)
	case plOpaque:
		x.opaqueStmt(n, x.w.rowOf[n.Kind()], v)
	}
}

// semantics is how a value of type src assigned to a place of type dst is stored (Solidity documentation, "Data
// location and assignment behaviour"): a value type is copied; a local storage variable takes a reference to the
// state cell; a memory place takes a reference to a memory value and a copy of a storage or calldata one; a
// calldata variable a reference; a storage place (a state variable, a member or element in storage) a copy.
func semantics(dst, src *st, local bool) model.AssignSemantics {
	if dst == nil || !dst.isRef() {
		return model.AssignCopy
	}
	switch dst.loc {
	case "storage":
		if local {
			return model.AssignReference
		}
		return model.AssignCopy
	case "memory":
		if src != nil && src.loc != "memory" && src.loc != "" {
			return model.AssignCopy
		}
		return model.AssignReference
	case "calldata":
		return model.AssignReference
	}
	return model.AssignReference // a pre-0.5 local without a location: a storage pointer
}
