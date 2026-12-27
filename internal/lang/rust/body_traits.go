package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// opTraits are the std traits whose method an operator on a non-primitive type calls, and the method.
var opTraits = map[model.OperatorKind][2]string{model.OperatorAdd: {"ops::Add", "add"}, model.OperatorSub: {"ops::Sub", "sub"},
	model.OperatorMul: {"ops::Mul", "mul"}, model.OperatorQuo: {"ops::Div", "div"}, model.OperatorRem: {"ops::Rem", "rem"},
	model.OperatorAnd: {"ops::BitAnd", "bitand"}, model.OperatorOr: {"ops::BitOr", "bitor"}, model.OperatorXor: {"ops::BitXor", "bitxor"},
	model.OperatorShl: {"ops::Shl", "shl"}, model.OperatorShr: {"ops::Shr", "shr"}, model.OperatorEq: {"cmp::PartialEq", "eq"},
	model.OperatorNe: {"cmp::PartialEq", "ne"}, model.OperatorLt: {"cmp::PartialOrd", "lt"}, model.OperatorLe: {"cmp::PartialOrd", "le"},
	model.OperatorGt: {"cmp::PartialOrd", "gt"}, model.OperatorGe: {"cmp::PartialOrd", "ge"}, model.OperatorNeg: {"ops::Neg", "neg"},
	model.OperatorNot: {"ops::Not", "not"}}

// nomOwner is a nominal type as the owner of its impls: its crate, path and the type itself.
type nomOwner struct {
	pkg, name string
	t         *rt
}

// nominal is the owner of a nominal type's impls; false for any other type.
func (x *bx) nominal(t *rt) (nomOwner, bool) {
	t = x.expand(t)
	if t == nil || t.sym == nil || t.kind != model.TypeNamed && t.kind != model.TypeInstance {
		return nomOwner{}, false
	}
	return nomOwner{t.sym.Pkg, t.sym.Name, t}, true
}

// traitCall is an operator on a value of a non-primitive nominal type: a call of the method of the std operator
// trait (std path trait, resolved to its declaration) that the type's impl of it declares or inherits, with recv as
// the receiver — the impl found among those the unit reads (its own, std's, a stub's) for the type and, for a
// trait with an argument (Add<Rhs>, PartialEq<Rhs>), the right operand's type: Exact (Open StubVersion through a
// stub of an assumed version). No impl found: on a type whose crate's signatures the unit reads, a derived impl
// (R15) — Open NotBuilt, named <Type as Trait>; on another crate's type, Open MissingDependency. Several impls
// fitting the operands: the trait's method, Open OpenDispatch (link states its implementations as the candidates).
func (x *bx) traitCall(n treesitter.Node, owner nomOwner, trait, method string, recv model.ValIx, result *rt, args ...model.ValIx) model.ValIx {
	tid := x.langTrait(trait)
	display := tid.key()
	if tid == (traitID{}) {
		display = "core::" + trait
	}
	var rhs *rt
	if len(args) == 1 {
		rhs = x.typeOf(args[0])
		if strings.HasPrefix(trait, "cmp::") {
			rhs = rhs.deref() // PartialEq::eq(&a, &b): the trait's argument is b's type
		}
	}
	type cand struct {
		sig  *fnSig
		bind *binding
		r    *implRec
	}
	var found []cand
	for _, r := range x.implsOf(tid) {
		b := newBinding(r.vars)
		if !b.unify(r.pat, owner.t) {
			continue
		}
		if rhs != nil && len(r.targs) == 1 && !b.unify(r.targs[0], rhs) {
			continue
		}
		if met, known := x.blanketMet(r, b); !met || !known {
			continue // a blanket impl whose bounds are not known to hold is not the callee
		}
		sig, ok := r.methods[method]
		if !ok {
			if te := x.envOf(tid.crate); te != nil {
				sig, ok = te.fns[methodKey(tid.path, method)] // the trait's default (PartialEq::ne)
				ok = ok && sig.body
			}
		}
		if ok {
			found = append(found, cand{sig, b, r})
		}
	}
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: owner.pkg, Recv: "<" + owner.name + " as " + display + ">", Name: method}
	p := open(model.ReasonNotBuilt)
	if x.envOf(owner.pkg) == nil {
		p = open(model.ReasonMissingDependency)
	}
	switch len(found) {
	case 0:
	case 1:
		c := found[0]
		sym, p = c.sig.sym, x.stubProv(c.r.crate, typed)
		if result == nil {
			result = x.visibleParams(c.bind.subst(c.sig.result))
		}
	default:
		// several impls the unit reads fit the operands (an unsuffixed literal fits Add<i32> and Add<i64>; rustc
		// settles it by inference the translation does not model): no one impl is the callee. The call is the
		// trait's method, whose implementations link states as the call's candidate set, Open: which runs is not
		// decided here
		p = open(model.ReasonOpenDispatch)
		if te := x.envOf(tid.crate); te != nil {
			if s, ok := te.fns[methodKey(tid.path, method)]; ok {
				sym = s.sym
			}
		}
	}
	callee := x.b.Ops().FuncRef(x.headP(n, nil, p), model.FuncRefMethod, x.b.Sym(sym), recv)
	h := x.headP(n, result, p)
	if p.Compl == model.CompletenessExact && result != nil {
		h = x.head(n, result)
	}
	return x.typedV(x.b.Ops().Call(h, model.CallPlain, callee, recv, args...), result)
}

// compare is a == b, a < b, …: a built-in comparison of primitives; on a nominal type a call of PartialEq::eq or
// PartialOrd::lt (…) with both operands borrowed (`a == b` is `PartialEq::eq(&a, &b)`): a place operand by its
// address, any other value through a temporary. The right operand takes the left's type.
func (x *bx) compare(n treesitter.Node, k model.OperatorKind, l, r treesitter.Node) model.ValIx {
	bt := basicT(model.BasicBool, 0)
	lpl, lIsPlace := x.operandPlace(l)
	var lt *rt
	if lIsPlace {
		lt = lpl.t
	}
	owner, nominal := x.nominal(lt)
	var lv model.ValIx
	switch {
	case lIsPlace && nominal:
		lpl.shared = true
		lv = x.addrOf(lpl)
	case lIsPlace:
		lv = x.read(lpl)
	default:
		lv = x.unitOperand(l, x.expr(l))
		lt = x.typeOf(lv)
		owner, nominal = x.nominal(lt)
		if nominal {
			lv = x.borrow(l, lv, true)
		}
	}
	if x.diverged() {
		return model.NoOp
	}
	if !nominal {
		rv := x.unitOperand(r, x.exprWant(r, lt))
		if x.diverged() {
			return model.NoOp
		}
		x.meet(l, r, x.typeOf(rv), true)
		if lt == nil {
			x.meet(r, l, nil, true)
		}
		operand := lt
		if operand == nil {
			operand = x.typeOf(rv)
		}
		return x.typedV(x.b.Ops().Operator(x.binaryHead(n, operand, x.typeOf(rv), bt), k, lv, rv), bt)
	}
	var rv model.ValIx
	if rpl, ok := x.operandPlace(r); ok {
		rpl.shared = true
		rv = x.addrOf(rpl)
	} else {
		rv = x.borrow(r, x.exprWant(r, lt), true)
	}
	if x.diverged() {
		return model.NoOp
	}
	tr := opTraits[k]
	return x.traitCall(n, owner, tr[0], tr[1], lv, bt, rv)
}

// operandPlace is the place a local, field or element operand names (false for any other expression).
func (x *bx) operandPlace(n treesitter.Node) (place, bool) {
	switch x.w.kind(n) {
	case "identifier", "self", "scoped_identifier":
		if l, ok := x.lookupLocal(x.hyg(x.w.text(n), n)); ok && x.w.kind(n) != "scoped_identifier" {
			x.used(l, n, nil)
			return place{kind: "local", l: l, t: l.t, at: n, prov: syn}, true
		}
		if r, ok := x.valuePath(n); ok {
			if e, picked := pick(r.entries); picked && e.kind == eStatic && len(r.assoc) == 0 {
				return x.placeOf(n), true // a static: read or addressed in place
			}
		}
	case "field_expression", "index_expression":
		return x.placeOf(n), true
	}
	return place{}, false
}

// borrow is &v (shared) or &mut v of a value that is no place: v held in a temporary whose address is taken.
func (x *bx) borrow(at treesitter.Node, v model.ValIx, shared bool) model.ValIx {
	if x.diverged() {
		return model.NoOp
	}
	vt := x.typeOf(v)
	tmp := x.temp(vt, at)
	x.b.Ops().Define(x.stmt(at, syn), x.semantics(vt), tmp.ix, v)
	x.b.Mark(tmp.ix, model.LocalAddressTaken)
	t := x.refOf(vt, shared)
	return x.typedV(x.b.Ops().AddrLocal(x.head(at, t), tmp.ix), t)
}

// comparison reports an operator yielding bool.
func comparison(k model.OperatorKind) bool {
	return k == model.OperatorEq || k == model.OperatorNe || k == model.OperatorLt || k == model.OperatorLe ||
		k == model.OperatorGt || k == model.OperatorGe
}
