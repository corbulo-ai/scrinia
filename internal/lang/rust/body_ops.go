package rust

import (
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// ownerOfType is the field owner of a value's type: a struct of the crate (through aliases and references), a
// variant (after a case bind), std Option and Result variants.
func (x *bx) ownerOfType(t *rt) (owner, bool) {
	t = x.expand(t.deref()).deref()
	switch {
	case t == nil || t.sym == nil:
		return owner{}, false
	case t.kind == model.TypeVariant:
		return owner{key: t.sym.Recv + "." + t.sym.Name, crate: t.sym.Pkg, t: t, prov: typed}, true
	case t.kind == model.TypeNamed || t.kind == model.TypeInstance:
		return owner{key: t.sym.Name, crate: t.sym.Pkg, t: t, prov: typed}, true
	}
	return owner{}, false
}

// fieldRead is base.f (a named or positional field; through references) or tuple.0 (an element of a tuple).
func (x *bx) fieldRead(n treesitter.Node) model.ValIx {
	base := x.must(n, "value")
	f := x.must(n, "field")
	x.noMove++ // a field read reads through its base
	bv := x.expr(base)
	x.noMove--
	bt := x.typeOf(bv)
	name := x.w.text(f)
	if d := bt.deref(); d != nil && d.kind == model.TypeTuple {
		i, err := strconv.Atoi(name)
		if err != nil { // a named field of a tuple: rustc refuses it (E0609); the read is of a field no type declares
			return x.b.Ops().FieldRead(x.headP(n, nil, open(model.ReasonTypeCheckError)), bv, x.b.Sym(fieldSym(x.unitID, "", name)))
		}
		var t *rt
		if i < len(d.mems) {
			t = d.mems[i].t
		}
		return x.typedV(x.b.Ops().ElemRead(x.head(n, t), model.ElemIndex, bv, x.indexLit(f, i)), t)
	}
	if o, ok := x.ownerOfType(bt); ok {
		t := x.fieldTypeOf(o, name, bt)
		h := x.head(n, t)
		if t == nil {
			h.Prov = open(model.ReasonMissingType)
		}
		return x.typedV(x.b.Ops().FieldRead(h, bv, x.b.Sym(fieldSym(o.crate, o.key, name))), t)
	}
	return x.b.Ops().FieldRead(x.headP(n, nil, open(model.ReasonMissingType)), bv, x.b.Sym(fieldSym(x.unitID, "", name)))
}

// elemType is the element type of an indexed or iterated value: an array's or slice's (through references),
// std Vec's; nil when unknown.
func (x *bx) elemType(t *rt) *rt {
	d := t.deref()
	switch {
	case d == nil:
		return nil
	case d.kind == model.TypeArray || d.kind == model.TypeSlice:
		return d.elem
	case x.isItem(d.sym, "vec::Vec") && len(d.args()) == 1:
		return d.args()[0]
	}
	return nil
}

// indexRead is a[i]: an element read of an array, slice or Vec; of an unknown type Open MissingType (its Index
// impl may run).
func (x *bx) indexRead(n treesitter.Node) model.ValIx {
	a := x.nth(n, 0)
	i := x.nth(n, 1)
	if x.isRange(i) {
		return x.sliceOf(n, false)
	}
	x.noMove++
	av := x.expr(a)
	x.noMove--
	iv := x.exprWant(i, basicT(model.BasicUint, 0))
	if x.diverged() {
		return model.NoOp
	}
	t := x.elemType(x.typeOf(av))
	h := x.head(n, t)
	if t == nil {
		h.Prov = open(model.ReasonMissingType) // an Index impl of an unknown or another crate's type
	}
	h.Panics = x.indexPanics(x.typeOf(av), i)
	return x.typedV(x.b.Ops().ElemRead(h, model.ElemIndex, av, iv), t)
}

// token is a node's first anonymous child token.
func (x *bx) token(n treesitter.Node) string {
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok && !c.IsNamed() {
			return x.w.text(c)
		}
	}
	return ""
}

// primitive reports a primitive number, bool or char type: its operators are built in.
func primitive(t *rt) bool {
	return t != nil && t.kind == model.TypeBasic && t.basic != model.BasicString
}

// opHead is a built-in operator's head; when the operand's type is unknown (Open MissingType) or its operators are not
// all the language's own (builtinOperators), the operator may be a trait impl's: Open OpenDispatch.
func (x *bx) opHead(n treesitter.Node, operand, result *rt) model.OpHead {
	h := x.head(n, result)
	switch {
	case operand == nil:
		h.Prov = open(model.ReasonMissingType)
	case !x.builtinOperators(operand):
		h.Prov = open(model.ReasonOpenDispatch)
	}
	return h
}

// binaryHead is opHead of an operator with two operands. The right one's type may be what implements it
// (`impl Mul<Vec3> for f32`: 2.0 * v): Open OpenDispatch too. A right operand whose type is not known does not open it.
func (x *bx) binaryHead(n treesitter.Node, left, right, result *rt) model.OpHead {
	h := x.opHead(n, left, result)
	if left != nil && x.builtinOperators(left) && x.mayImplement(right) {
		h.Prov = open(model.ReasonOpenDispatch)
	}
	return h
}

// mayImplement reports a right operand's known type whose operators are not all the language's own.
func (x *bx) mayImplement(right *rt) bool {
	d := x.expand(right).deref()
	return d != nil && d.kind != model.TypeUnresolved && !x.builtinOperators(right)
}

// builtinOperators reports whether every operator on a value of type t runs the language's or the standard library's
// code only, whatever crate it is in: a primitive, a str, a raw pointer or a function pointer (compared by address), and
// a reference, an array, a slice or a tuple of such (std's impls ask the parts'), and a type of the standard library
// whose type arguments, all stated, are such (Range<u64>, SocketAddr: an impl of an operator for it alone is the
// library's).
func (x *bx) builtinOperators(t *rt) bool {
	t = x.expand(t)
	switch {
	case t == nil:
		return false
	case t.kind == model.TypeBasic || t.kind == model.TypeFunc || t.kind == model.TypePointer && t.raw:
		return true
	case t.kind == model.TypePointer || t.kind == model.TypeArray || t.kind == model.TypeSlice:
		return x.builtinOperators(t.elem)
	case t.kind == model.TypeTuple:
		for _, m := range t.mems {
			if !x.builtinOperators(m.t) {
				return false
			}
		}
		return true
	case (t.kind == model.TypeNamed || t.kind == model.TypeInstance) && t.sym != nil && slices.Contains(stdCrates, t.sym.Pkg):
		env := x.envOf(t.sym.Pkg)
		args := t.args()
		// arguments left out, but not all of them, are the ones the library's declaration gives (Vec's allocator)
		return env != nil && (len(args) > 0 || len(env.generics[t.sym.Name]) == 0) &&
			!slices.ContainsFunc(args, func(a *rt) bool { return !x.builtinOperators(a) })
	}
	return false
}

// unary is -a, !a or *a (a load through a reference or raw pointer — an unsafe access — or Deref of a smart pointer).
func (x *bx) unary(n treesitter.Node, want *rt) model.ValIx {
	c := x.nth(n, 0)
	switch x.token(n) {
	case "*":
		x.noMove++ // *a reads through a (a place): a guard dereferenced is still owned and dropped at its scope's end
		v := x.expr(c)
		x.noMove--
		if x.diverged() {
			return model.NoOp
		}
		return x.load(n, v)
	case "-":
		v := x.exprWant(c, want)
		if x.diverged() {
			return model.NoOp
		}
		t := x.typeOf(v)
		if owner, ok := x.nominal(t); ok {
			return x.traitCall(n, owner, "ops::Neg", "neg", v, nil)
		}
		return x.typedV(x.b.Ops().Operator(x.negHead(n, t), model.OperatorNeg, v, model.NoOp), t)
	}
	v := x.exprWant(c, want)
	if x.diverged() {
		return model.NoOp
	}
	t := x.typeOf(v)
	if owner, ok := x.nominal(t); ok {
		return x.traitCall(n, owner, "ops::Not", "not", v, nil)
	}
	k := model.OperatorNot
	if t != nil && t.kind == model.TypeBasic && t.basic != model.BasicBool {
		k = model.OperatorBitNot
	}
	return x.typedV(x.b.Ops().Operator(x.opHead(n, t, t), k, v, model.NoOp), t)
}

// load reads through the pointer v: a reference (Exact), a raw pointer (Open UnsafeAccess), Box (built in), another
// smart pointer of std or another crate (Open MissingDependency), the crate's own type (its Deref impl's deref
// called, then the reference loaded), an unknown type (Open MissingType).
func (x *bx) load(n treesitter.Node, v model.ValIx) model.ValIx {
	t := x.typeOf(v)
	var elem *rt
	h := x.head(n, nil)
	switch {
	case t != nil && t.kind == model.TypePointer:
		elem = t.elem
		h = x.head(n, elem)
		if t.raw {
			h.Prov, h.Panics = open(model.ReasonUnsafeAccess), model.PanicNilDeref // a raw pointer may be null
		}
	case t != nil && x.boxArg(t) != nil:
		elem = x.boxArg(t)
		h = x.head(n, elem)
	case t != nil && (t.kind == model.TypeNamed || t.kind == model.TypeInstance) && t.sym != nil && x.envOf(t.sym.Pkg) != nil:
		if st, ok := x.derefStep(t); ok && st.kind == stepDeref { // the type's Deref impl yields the reference read
			ref := x.applyStep(recvCur{v: v, at: n}, st)
			return x.read(ref.pl)
		}
		h.Prov = open(model.ReasonTypeCheckError) // a type without a Deref impl: rustc refuses the deref
	case t != nil && t.sym != nil:
		h.Prov = open(model.ReasonMissingDependency) // Deref of a std or another crate's type (Rc, Arc, String, …)
	default:
		h.Prov = open(model.ReasonMissingType)
	}
	return x.typedV(x.b.Ops().Load(h, v), elem)
}

// binOps are the binary operators.
var binOps = map[string]model.OperatorKind{"+": model.OperatorAdd, "-": model.OperatorSub, "*": model.OperatorMul,
	"/": model.OperatorQuo, "%": model.OperatorRem, "&": model.OperatorAnd, "|": model.OperatorOr, "^": model.OperatorXor,
	"<<": model.OperatorShl, ">>": model.OperatorShr, "==": model.OperatorEq, "!=": model.OperatorNe, "<": model.OperatorLt,
	"<=": model.OperatorLe, ">": model.OperatorGt, ">=": model.OperatorGe}

// binary is a op b: && and || as control (the right operand runs only when the left does not decide), any other
// an Operator; the right operand takes the left's type (shifts excepted).
func (x *bx) binary(n treesitter.Node, want *rt) model.ValIx {
	l := x.must(n, "left")
	r := x.must(n, "right")
	opn := x.must(n, "operator")
	op := x.w.text(opn)
	if x.w.kind(l) == "range_expression" && (op == "*" || op == "-" || op == "&") {
		if _, _, _, hasE, _ := x.rangeParts(l); !hasE {
			return x.misparsedRange(n, l, op, opn, r, want)
		}
	}
	if op == "&&" || op == "||" {
		bt := basicT(model.BasicBool, 0)
		v := x.b.ShortCircuit(op == "&&", x.head(n, bt), func() model.ValIx { return x.exprWant(l, bt) },
			func() model.ValIx {
				x.started(x.b.Current()) // the right operand's block, which ShortCircuit started
				x.enterCond()
				defer x.leaveCond()
				return x.exprWant(r, bt)
			})
		if x.diverged() {
			return model.NoOp // the left operand diverged
		}
		x.started(x.b.Current()) // the join
		return x.typedV(v, bt)
	}
	k := binOps[op]
	if comparison(k) {
		return x.compare(n, k, l, r)
	}
	lv := x.unitOperand(l, x.exprWant(l, want))
	lt := x.typeOf(lv)
	rw := lt
	if k == model.OperatorShl || k == model.OperatorShr {
		rw = nil
	}
	rv := x.unitOperand(r, x.exprWant(r, rw))
	if x.diverged() {
		return model.NoOp
	}
	rt0 := x.typeOf(rv)
	if k != model.OperatorShl && k != model.OperatorShr {
		x.meet(l, r, rt0, false)
	}
	res := lt
	if res == nil {
		res = rt0
	}
	if !primitive(lt) || x.mayImplement(rt0) {
		res = nil // an operator trait's Output: its impl decides
	}
	operand := lt
	if operand == nil {
		operand = rt0
	}
	if owner, ok := x.nominal(lt); ok {
		tr := opTraits[k]
		return x.traitCall(n, owner, tr[0], tr[1], lv, nil, rv) // Add::add(a, b): operands by value
	}
	h := x.binaryHead(n, lt, rt0, res) // an unknown left operand's type may have an operator trait impl: Open
	h.Panics = x.divPanics(k, operand, r) | x.overflowPanics(k, operand)
	return x.typedV(x.b.Ops().Operator(h, k, lv, rv), res)
}

// args are a call's argument expressions.
func (x *bx) args(n treesitter.Node) []treesitter.Node {
	a, ok := x.child(n, "arguments")
	if !ok {
		return nil
	}
	var out []treesitter.Node
	for i := range a.NamedChildCount() {
		if c, ok := a.NamedChild(i); ok && x.w.kind(c) != "attribute_item" && !c.IsExtra() {
			out = append(out, c)
		}
	}
	return out
}

// call is f(args): a constructor (a tuple struct's or variant's), a call of a function or associated function by
// path (Exact for the crate's), of a function value, or a method call (its callee resolved in 3b: Open NotBuilt).
func (x *bx) call(n treesitter.Node, want *rt) model.ValIx {
	f := x.must(n, "function")
	as := x.args(n)
	if x.w.kind(f) == "field_expression" {
		return x.methodCall(n, f, as)
	}
	if x.w.kind(f) == "generic_function" { // recv.m::<T>(…): a method call with explicit type arguments
		if m, ok := x.child(f, "function"); ok && x.w.kind(m) == "field_expression" {
			return x.methodCall(n, m, as)
		}
	}
	if k := x.w.kind(f); k == "identifier" || k == "scoped_identifier" || k == "generic_function" {
		p := f
		if k == "generic_function" {
			p, _ = x.child(f, "function")
		}
		if _, local := x.lookupLocal(x.hyg(x.w.text(p), p)); !local || x.w.kind(p) != "identifier" {
			if o, ok := x.selfConstructor(p); ok {
				return x.constructOf(n, o, as)
			}
			r, ok := x.valuePath(p)
			if e, picked := pick(r.entries); ok && picked && len(r.assoc) == 0 && (e.kind == eStruct || e.kind == eVariant) {
				return x.construct(n, e, as, want)
			}
		}
	}
	var pre []model.ValIx
	if x.multiImpl(f) || x.traitPath(f) || x.primitiveCallee(f) { // Type::f with several impls, Trait::f: the arguments' types choose; they run first
		pre = x.argVals(as, nil)
		x.argTypes = []*rt{}
		for _, v := range pre {
			x.argTypes = append(x.argTypes, x.typeOf(v))
		}
	}
	if x.diverged() {
		return model.NoOp
	}
	x.resWant = x.exactExpect(n)
	callee := x.expr(f)
	x.argTypes, x.resWant = nil, nil
	ct := x.typeOf(callee)
	params, res := funcParts(ct)
	g := x.newCallGen(params, res, nil) // a callee's own parameters: bound by this call's arguments (R16, R17)
	vals := pre
	if pre == nil {
		vals = x.argValsGen(as, params, g)
	} else {
		for i, v := range pre {
			if i < len(params) {
				x.bindArg(g, params[i], x.typeOf(v))
			}
		}
	}
	if w := x.exactExpect(n); w != nil {
		x.bindArg(g, res, w) // the expected result binds what only the result names (`let s: String = x.into()`)
	}
	if x.diverged() {
		return model.NoOp
	}
	res = x.callResult(g, res)
	h := x.head(n, res)
	if pr := x.provOf(callee); pr.Compl == model.CompletenessOpen {
		h.Prov = pr
	}
	if sym, ok := x.members[callee]; ok && len(vals) > 0 {
		x.libraryOverflow(&h, sym, x.typeOf(vals[0]), res)
	}
	v := x.typedV(x.b.Ops().Call(h, model.CallPlain, callee, model.NoOp, vals...), res)
	if len(vals) == 1 && x.memDrop(f) {
		// mem::drop(x) takes x by value and drops it where its body ends (core mem/mod.rs: `pub fn drop<T>(_x: T) {}`):
		// the value's drop glue runs at the call, as for a temporary (a guard's drop gives its lock back here)
		x.dropTemp(n, vals[0])
	}
	return x.neverReturns(n, h, v)
}

// memDrop reports whether callee path f names core::mem::drop (std::mem::drop re-exports it).
func (x *bx) memDrop(f treesitter.Node) bool {
	if k := x.w.kind(f); k != "identifier" && k != "scoped_identifier" {
		return false
	}
	if _, local := x.lookupLocal(x.hyg(x.w.text(f), f)); local && x.w.kind(f) == "identifier" {
		return false
	}
	r, ok := x.valuePath(f)
	e, picked := pick(r.entries)
	return ok && picked && len(r.assoc) == 0 && e.crate == "core" && e.path == "mem::drop"
}

// neverReturns ends the block after a call whose callee is declared to return ! (a function of the crate, resolved
// Exact): control does not come back (C18). Another crate's never-returning callees (std::process::exit) come
// with their signatures (R12).
func (x *bx) neverReturns(n treesitter.Node, h model.OpHead, v model.ValIx) model.ValIx {
	if t := x.typeOf(v); t.isBasic(model.BasicNever) && h.Prov.Compl == model.CompletenessExact && x.b.Live() {
		x.b.Ops().NoReturn(x.site(n), typed)
		return model.NoOp
	}
	return v
}

// provOf is the provenance a callee op was stored with (Open callees make their calls Open).
func (x *bx) provOf(v model.ValIx) model.Provenance {
	if v == model.NoOp {
		return syn
	}
	k, _ := x.b.Ops().KindOf(v)
	if k == model.OpFuncRef || k == model.OpOpaqueValue {
		return x.provs[v]
	}
	return syn
}

// expand is t with the crate's type aliases replaced by what they name (their parameters substituted from t's
// type arguments), repeatedly.
func (x *bx) expand(t *rt) *rt {
	seen := map[[2]string]bool{}
	for t != nil && (t.kind == model.TypeNamed || t.kind == model.TypeInstance) && t.sym != nil {
		e := x.envOf(t.sym.Pkg)
		k := [2]string{t.sym.Pkg, t.sym.Name}
		if e == nil || e.aliases[t.sym.Name] == nil || seen[k] {
			break
		}
		seen[k] = true
		t = x.subst(t.sym.Pkg, e.aliases[t.sym.Name], t.sym.Name, t)
	}
	return t
}

// multiImpl reports a path Type::name naming a member several trait impls of the type give (String::from).
func (x *bx) multiImpl(f treesitter.Node) bool {
	if k := x.w.kind(f); k != "scoped_identifier" {
		return false
	}
	r, ok := x.valuePath(f)
	e, picked := pick(r.entries)
	if !ok || !picked || len(r.assoc) != 1 || e.kind == eTrait {
		return false
	}
	if ce := x.envOf(e.crate); ce == nil {
		return false
	} else if _, inherent := ce.fns[methodKey(e.path, r.assoc[0])]; inherent {
		return false
	}
	return len(x.traitMember(e, r.assoc[0])) > 1
}
