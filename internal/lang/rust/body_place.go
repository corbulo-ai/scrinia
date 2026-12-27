package rust

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// place is an assignable location: a local, a field or tuple slot of a value, an element, or a pointee.
type place struct {
	kind   string // local, field, elem, slot, deref, none
	l      local
	base   model.ValIx
	index  model.ValIx
	sym    translate.SymSpec
	t      *rt
	at     treesitter.Node
	prov   model.Provenance
	flags  model.OpFlags
	shared bool           // borrowed & (never written through the address taken)
	panics model.MayPanic // reaching the place may panic (an index out of range, a null raw pointer)
}

// placeOf evaluates the parts of a place expression (its base and index), not the place's value, for a mutable use
// (written, or borrowed &mut): a dereference of a type with a DerefMut impl calls its deref_mut.
func (x *bx) placeOf(n treesitter.Node) place { return x.placeAt(n, true) }

// placeAt is placeOf for a use that is mutable or shared (borrowed &: a dereference calls Deref::deref).
func (x *bx) placeAt(n treesitter.Node, mut bool) place {
	switch x.w.kind(n) {
	case "parenthesized_expression":
		c := x.nth(n, 0)
		return x.placeAt(c, mut)
	case "identifier", "self", "scoped_identifier":
		if l, ok := x.lookupLocal(x.hyg(x.w.text(n), n)); ok && x.w.kind(n) != "scoped_identifier" {
			x.used(l, n, nil)
			return place{kind: "local", l: l, t: l.t, at: n, prov: syn}
		}
		if pl, ok := x.staticPlace(n); ok {
			return pl
		}
	case "field_expression":
		base := x.must(n, "value")
		f := x.must(n, "field")
		bv := x.placeBase(base)
		bt := x.typeOf(bv)
		name := x.w.text(f)
		if d := bt.deref(); d != nil && d.kind == model.TypeTuple {
			i, err := strconv.Atoi(name)
			if err != nil { // a named field of a tuple: rustc refuses it (E0609); the place is a field no type declares
				return place{kind: "field", base: bv, sym: fieldSym(x.unitID, "", name), at: n, prov: open(model.ReasonTypeCheckError)}
			}
			var t *rt
			if i < len(d.mems) {
				t = d.mems[i].t
			}
			return place{kind: "slot", base: bv, index: x.indexLit(f, i), t: t, at: n, prov: typed}
		}
		if o, ok := x.ownerOfType(bt); ok {
			t := x.fieldTypeOf(o, name, bt)
			p := typed
			if t == nil {
				p = open(model.ReasonMissingType)
			}
			return place{kind: "field", base: bv, sym: fieldSym(o.crate, o.key, name), t: t, at: n, prov: p}
		}
		return place{kind: "field", base: bv, sym: fieldSym(x.unitID, "", name), at: n, prov: open(model.ReasonMissingType)}
	case "index_expression":
		a := x.nth(n, 0)
		i := x.nth(n, 1)
		if x.isRange(i) {
			v := x.sliceOf(n, false)
			return place{kind: "none", base: v, t: x.typeOf(v), at: n}
		}
		av := x.placeBase(a)
		iv := x.exprWant(i, basicT(model.BasicUint, 0))
		t := x.elemType(x.typeOf(av))
		pl := place{kind: "elem", base: av, index: iv, t: t, at: n, prov: typed, panics: x.indexPanics(x.typeOf(av), i)}
		if t == nil {
			pl.prov = open(model.ReasonMissingType) // an IndexMut impl of an unknown or another crate's type
		}
		return pl
	case "unary_expression":
		if x.token(n) == "*" {
			c := x.nth(n, 0)
			if lt, ok := x.localType(c); ok {
				if st, ok := x.derefStep(lt); ok && st.kind == stepDeref {
					cur := recvCur{at: n}
					cur.pl, _ = x.operandPlace(c)
					cur.isPlace = true
					return x.overloadedDeref(n, cur, lt, st, mut)
				}
			}
			x.noMove++ // the place *a is reached through a: a is not moved
			pv := x.expr(c)
			x.noMove--
			pt := x.typeOf(pv)
			pl := place{kind: "deref", base: pv, at: n, prov: typed}
			switch {
			case pt != nil && pt.kind == model.TypePointer:
				pl.t = pt.elem
				if pt.raw {
					pl.prov, pl.panics = open(model.ReasonUnsafeAccess), model.PanicNilDeref
				}
			case pt != nil && x.boxArg(pt) != nil:
				pl.t = x.boxArg(pt) // Box is the language's own pointer
			case pt != nil && pt.sym != nil:
				if st, ok := x.derefStep(pt); ok && st.kind == stepDeref {
					return x.overloadedDeref(n, recvCur{v: pv, at: n}, pt, st, mut)
				}
				pl.prov = open(model.ReasonMissingDependency) // a smart pointer of a crate whose Deref impl is not known
			default:
				pl.prov = open(model.ReasonMissingType)
			}
			return pl
		}
	case "_":
		return place{kind: "none", at: n}
	}
	return place{kind: "none", at: n, base: x.expr(n)}
}

// read is a place's current value.
func (x *bx) read(pl place) model.ValIx {
	h := x.headP(pl.at, pl.t, pl.prov)
	if pl.t != nil && pl.prov.Compl == model.CompletenessExact {
		h = x.head(pl.at, pl.t)
	}
	h.Flags = pl.flags
	if pl.kind == "elem" || pl.kind == "deref" {
		h.Panics = pl.panics
	}
	switch pl.kind {
	case "local":
		return x.typedV(x.b.Ops().Use(x.headP(pl.at, pl.t, syn), pl.l.ix), pl.t)
	case "field":
		return x.typedV(x.b.Ops().FieldRead(h, pl.base, x.b.Sym(pl.sym)), pl.t)
	case "slot", "elem":
		return x.typedV(x.b.Ops().ElemRead(h, model.ElemIndex, pl.base, pl.index), pl.t)
	case "deref":
		return x.typedV(x.b.Ops().Load(h, pl.base), pl.t)
	case "global":
		return x.typedV(x.b.Ops().GlobalRead(h, x.b.Sym(pl.sym)), pl.t)
	}
	return pl.base
}

// write stores v in a place.
func (x *bx) write(pl place, v model.ValIx) {
	if v == model.NoOp {
		return
	}
	sem := x.semantics(x.typeOf(v))
	h := x.stmt(pl.at, pl.prov)
	if pl.prov.Compl == model.CompletenessExact {
		h.Prov = syn
	}
	h.Flags = pl.flags
	if pl.kind == "elem" || pl.kind == "deref" {
		h.Panics = pl.panics
	}
	switch pl.kind {
	case "local":
		if d, ok := x.droppable[pl.l.ix]; ok { // the value assigned over is dropped first, then the local owns the new one
			switch d.state {
			case owned:
				x.dropCall(pl.at, d, typed)
			case maybeMoved:
				x.dropCall(pl.at, d, open(model.ReasonNotBuilt))
			case movedOut:
			}
			d.state = owned
		}
		x.b.Ops().Assign(h, sem, pl.l.ix, v)
		x.markWritten(pl.l)
	case "field":
		x.b.Ops().FieldWrite(h, sem, pl.base, x.b.Sym(pl.sym), v)
	case "slot", "elem":
		x.b.Ops().ElemWrite(h, model.StoreIndex, pl.base, pl.index, v)
	case "deref":
		x.b.Ops().Store(h, sem, pl.base, v)
	case "global":
		x.b.Ops().GlobalWrite(h, sem, x.b.Sym(pl.sym), v)
	}
}

// assign is p = e (a tuple on the left destructures the value; _ discards it).
func (x *bx) assign(n treesitter.Node) {
	l := x.must(n, "left")
	r := x.must(n, "right")
	if x.w.kind(l) == "tuple_expression" {
		v := x.expr(r)
		x.destructure(l, v)
		return
	}
	pl := x.placeOf(l)
	x.expectAt(r, pl.t)
	v := x.exprWant(r, pl.t)
	if x.w.kind(l) == "index_expression" {
		x.meetElem(x.nth(l, 0), x.typeOf(v))
	}
	x.write(pl, v)
}

// destructure assigns a tuple value's slots to the places of a tuple expression.
func (x *bx) destructure(l treesitter.Node, v model.ValIx) {
	d := x.typeOf(v).deref()
	i := 0
	for k := range l.NamedChildCount() {
		c, ok := l.NamedChild(k)
		if !ok {
			continue
		}
		var t *rt
		if d != nil && d.kind == model.TypeTuple && i < len(d.mems) {
			t = d.mems[i].t
		}
		ev := x.typedV(x.b.Ops().ElemRead(x.head(c, t), model.ElemIndex, v, x.indexLit(c, i)), t)
		if x.w.kind(c) == "tuple_expression" {
			x.destructure(c, ev)
		} else {
			x.write(x.placeOf(c), ev)
		}
		i++
	}
}

// compound is p op= e: the place's value and e combined by the operator, written back. On primitive operands the
// right operand is evaluated first (Reference, "Compound assignment expressions"); on any other type the
// operator is a call of its XxxAssign trait's method with the place's address (after the place is evaluated).
func (x *bx) compound(n treesitter.Node) {
	l := x.must(n, "left")
	r := x.must(n, "right")
	opn := x.must(n, "operator")
	k := binOps[strings.TrimSuffix(x.w.text(opn), "=")]
	var pl place
	var rv model.ValIx
	if lt, ok := x.localType(l); ok && primitive(lt) {
		rv = x.exprWant(r, lt)
		pl = x.placeOf(l)
	} else {
		pl = x.placeOf(l)
		rv = x.exprWant(r, pl.t)
	}
	if x.diverged() {
		return
	}
	if k != model.OperatorShl && k != model.OperatorShr {
		x.meet(l, r, x.typeOf(rv), true)
	}
	if owner, ok := x.nominal(pl.t); ok {
		tr := opTraits[k]
		x.traitCall(n, owner, tr[0]+"Assign", tr[1]+"_assign", x.addrOf(pl), nil, rv) // XxxAssign::xxx_assign(&mut place, rhs)
		return
	}
	cur := x.read(pl)
	h := x.binaryHead(n, pl.t, x.typeOf(rv), pl.t)
	h.Panics = x.divPanics(k, pl.t, r) | x.overflowPanics(k, pl.t)
	v := x.typedV(x.b.Ops().Operator(h, k, cur, rv), pl.t)
	x.write(pl, v)
}

// localType is the type of a local the expression names.
func (x *bx) localType(n treesitter.Node) (*rt, bool) {
	if k := x.w.kind(n); k != "identifier" && k != "self" {
		return nil, false
	}
	l, ok := x.lookupLocal(x.hyg(x.w.text(n), n))
	return l.t, ok
}

// staticPlace is the place of the static that path n names; false for a path that names no static.
func (x *bx) staticPlace(n treesitter.Node) (place, bool) {
	r, ok := x.valuePath(n)
	if !ok {
		return place{}, false
	}
	e, picked := pick(r.entries)
	if !picked || e.kind != eStatic || len(r.assoc) != 0 {
		return place{}, false
	}
	p := typed
	if e.external {
		p = open(model.ReasonMissingDependency)
	}
	return place{kind: "global", sym: translate.SymSpec{Kind: model.SymGlobal, Pkg: e.crate, Name: e.path},
		t: x.e.vars[e.path].t, at: n, prov: p}, true
}

// reference is &e or &mut e: the address of a place (a local's, a field's, an element's), or of a temporary
// holding a value that is no place.
func (x *bx) reference(n treesitter.Node, want *rt) model.ValIx {
	return x.referenceTo(n, x.must(n, "value"), want)
}

// referenceTo is the borrow at n of the operand val.
func (x *bx) referenceTo(n, val treesitter.Node, want *rt) model.ValIx {
	var ew *rt
	if want != nil && want.kind == model.TypePointer {
		ew = want.elem
	}
	if ew != nil && (ew.kind == model.TypeSlice || ew.kind == model.TypeArray) {
		of := val
		if x.w.kind(val) == "index_expression" && x.isRange(x.nth(val, 1)) {
			of = x.nth(val, 0)
		}
		x.meetElem(of, ew.elem)
	}
	ref := func(t *rt) *rt { return x.refOf(t, !x.mutBorrow(n)) }
	switch k := x.w.kind(val); k {
	case "identifier", "self", "scoped_identifier":
		if l, ok := x.lookupLocal(x.hyg(x.w.text(val), val)); ok && k != "scoped_identifier" {
			x.b.Mark(l.ix, model.LocalAddressTaken)
			t := ref(l.t)
			return x.typedV(x.b.Ops().AddrLocal(x.head(n, t), l.ix), t)
		}
		if !x.mutBorrow(n) {
			break // the address of a copy of what the static or constant holds, never the static's own: a write through it
			// (an atomic's store, a Mutex's guard: interior mutability) is not seen by a later read of the static
		}
		if pl, ok := x.staticPlace(val); ok { // &mut S of a static mut: its own address, never a copy's
			t := ref(pl.t)
			return x.typedV(x.b.Ops().AddrGlobal(x.headP(n, t, pl.prov), x.b.Sym(pl.sym)), t)
		}
	case "field_expression":
		pl := x.placeOf(val)
		if pl.kind == "field" {
			t := ref(pl.t)
			return x.typedV(x.b.Ops().AddrField(x.headP(n, t, pl.prov), pl.base, x.b.Sym(pl.sym)), t)
		}
		if pl.kind == "slot" {
			t := ref(pl.t)
			return x.typedV(x.b.Ops().AddrElem(x.head(n, t), pl.base, pl.index), t)
		}
	case "unary_expression":
		if x.token(val) == "*" { // &*p: a reborrow, the address the deref place is reached through
			pl := x.placeAt(val, x.mutBorrow(n))
			t := ref(pl.t)
			return x.typedV(pl.base, t)
		}
	case "index_expression":
		if x.isRange(x.nth(val, 1)) {
			return x.sliceOf(val, true)
		}
		pl := x.placeOf(val)
		t := ref(pl.t)
		h := x.headP(n, t, pl.prov)
		h.Flags, h.Panics = pl.flags, pl.panics
		return x.typedV(x.b.Ops().AddrElem(h, pl.base, pl.index), t)
	}
	v := x.exprWant(val, ew)
	if v == model.NoOp {
		return model.NoOp
	}
	tmp := x.temp(x.typeOf(v), val)
	x.b.Ops().Define(x.stmt(val, syn), x.semantics(x.typeOf(v)), tmp.ix, v)
	x.b.Mark(tmp.ix, model.LocalAddressTaken)
	t := ref(x.typeOf(v))
	return x.typedV(x.b.Ops().AddrLocal(x.head(n, t), tmp.ix), t)
}

// overloadedDeref is the place *c of a value c whose type t has a Deref impl (step st): the place its deref (a shared
// use) or its deref_mut (a mutable use, from t's DerefMut impl) points to, the call anchored at the place n. A mutable use of a type with no DerefMut
// impl is one rustc refuses: an Open place (TypeCheckError).
func (x *bx) overloadedDeref(n treesitter.Node, c recvCur, t *rt, st step, mut bool) place {
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: st.pkg, Recv: st.recv, Name: "deref"}
	if mut {
		r, _, ok := x.implFor("ops::DerefMut", t)
		if !ok {
			return place{kind: "deref", base: x.value(c), t: st.to, at: n, prov: open(model.ReasonTypeCheckError)}
		}
		sym = translate.SymSpec{Kind: model.SymMethod, Pkg: r.crate, Recv: r.recv(), Name: "deref_mut"}
	}
	return x.derefCall(c, sym, st.to, typed).pl
}

// refOf is a reference to a t; shared: one written &, through which nothing is written.
func (x *bx) refOf(t *rt, shared bool) *rt {
	p := ptrOf(t)
	if p != nil {
		p.shared = shared
	}
	return p
}

// mutBorrow reports whether the reference expression n is &mut.
func (x *bx) mutBorrow(n treesitter.Node) bool {
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok && x.w.kind(c) == "mutable_specifier" {
			return true
		}
	}
	return false
}

// placeBase is the base a field or element place is reached through: a place holding a value aggregate (a struct,
// enum, array or tuple held by value) by its address, so a write lands in it and not in a copy (as Go's front end
// addresses an array or struct it writes into); a reference, a heap owner (Vec, Box, …) or an unknown type by its
// value; any other expression by its value.
func (x *bx) placeBase(n treesitter.Node) model.ValIx {
	pl, ok := x.operandPlace(n)
	if !ok {
		return x.expr(n)
	}
	if x.semantics(pl.t) == model.AssignReference {
		return x.read(pl)
	}
	return x.addrOf(pl)
}

// addrOf is a place's address (&mut place): a local's, a field's or slot's, an element's, or the pointer a deref
// place goes through.
func (x *bx) addrOf(pl place) model.ValIx {
	t := x.refOf(pl.t, pl.shared)
	switch pl.kind {
	case "local":
		x.b.Mark(pl.l.ix, model.LocalAddressTaken)
		return x.typedV(x.b.Ops().AddrLocal(x.head(pl.at, t), pl.l.ix), t)
	case "field":
		return x.typedV(x.b.Ops().AddrField(x.headP(pl.at, t, pl.prov), pl.base, x.b.Sym(pl.sym)), t)
	case "slot", "elem":
		h := x.headP(pl.at, t, pl.prov)
		h.Panics = pl.panics
		return x.typedV(x.b.Ops().AddrElem(h, pl.base, pl.index), t)
	case "global":
		return x.typedV(x.b.Ops().AddrGlobal(x.headP(pl.at, t, pl.prov), x.b.Sym(pl.sym)), t)
	}
	return pl.base
}
