package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// lowLevel are the members of an address that call it (Solidity documentation, "Members of Addresses").
var lowLevel = map[string]bool{"call": true, "delegatecall": true, "staticcall": true, "callcode": true}

// arg is one argument of a call: its expression and its name (f({a: x}): "a").
type arg struct {
	n    treesitter.Node
	name string
}

// callArgs are a call's arguments, positional or named.
func (x *bx) callArgs(n treesitter.Node) []arg {
	var out []arg
	for _, c := range x.named(n) {
		if x.w.kind(c) != "call_argument" {
			continue
		}
		if sa := x.named(c); len(sa) > 0 && x.w.kind(sa[0]) == "call_struct_argument" {
			for _, a := range sa {
				nm, _ := a.Field(x.fl.name)
				v, _ := a.Field(x.fl.value)
				out = append(out, arg{n: v, name: x.w.text(nm)})
			}
			continue
		}
		out = append(out, arg{n: c})
	}
	return out
}

// argValues evaluates one call argument (positional, or the values of a named list in written order); a type
// written as an argument (abi.decode's) is no value: it is pending with its call.
func (x *bx) argValues(c treesitter.Node) []model.ValIx {
	var out []model.ValIx
	if sa := x.named(c); len(sa) > 0 && x.w.kind(sa[0]) == "call_struct_argument" {
		for _, a := range sa {
			v, _ := a.Field(x.fl.value)
			out = append(out, x.expr(v))
		}
		return out
	}
	if x.isTypeExpr(c) {
		x.pendingRow(c, rAbi)
		return nil
	}
	return []model.ValIx{x.expr(c)}
}

// isTypeExpr reports an argument that is a type: an elementary type, an array type, a tuple of types.
func (x *bx) isTypeExpr(n treesitter.Node) bool {
	n = x.unwrap(n)
	switch x.w.kind(n) {
	case "primitive_type", "user_defined_type", "type_name":
		return true
	case "tuple_expression":
		for _, c := range x.named(n) {
			if !x.isTypeExpr(c) {
				return false
			}
		}
		return len(x.named(n)) > 0
	case "array_access":
		_, hasIdx := n.Field(x.fl.index)
		base, _ := n.Field(x.fl.base)
		return !hasIdx || x.isTypeExpr(base)
	}
	return false
}

// pendingCall is a call a later order translates (or whose callee does not resolve): its receiver (when its callee
// is a member of a value), its arguments and the call options written on it are evaluated, the call is opaque on
// row, its callee pending, each option bound by its form.
func (x *bx) pendingCall(n, callee treesitter.Node, row uint16, t *st, recv model.ValIx) model.ValIx {
	opts := x.takeOptions()
	var args []model.ValIx
	for _, c := range x.named(n) {
		if x.w.kind(c) == "call_argument" {
			args = append(args, x.argValues(c)...)
		}
	}
	x.pendingNode(n, row)
	if recv == model.NoOp {
		x.pendingRow(callee, row)
	} else {
		x.pendingNode(callee, row)
	}
	nargs := len(args)
	v := x.opaqueCall(n, row, t, recv, append(args, optValues(opts)...)...)
	x.withOptions(v, nargs, opts)
	return v
}

// call translates a call by its callee: a function by name (internal: resolved Exact when one function of the
// name exists and it is not virtual), a struct's constructor, a conversion to a contract, enum or user-defined
// value type, push and pop of a storage array, new T[](n); the language's functions, external, low-level,
// library and creation calls are of later orders.
func (x *bx) call(n treesitter.Node) model.ValIx {
	fn, _ := n.Field(x.fl.function)
	// the options being translated are another call's (a call in its receiver, f().g{value: v}(), or in an
	// option's value, {value: fees.quote()}): this call has only those written on it (optionsCall)
	saved := x.opts
	x.opts = nil
	v := x.callOf(n, x.unwrap(fn))
	x.opts = saved
	return v
}

// callOf translates call n of callee (the call's function, or what call options are written on).
func (x *bx) callOf(n, callee treesitter.Node) model.ValIx {
	switch x.w.kind(callee) {
	case "identifier":
		name := x.w.text(callee)
		r := x.lookup(name)
		switch r.kind {
		case refBuiltin:
			switch name {
			case "require", "assert":
				return x.check(n, name == "assert")
			case "revert":
				x.ctxRow(n, rRevertCall)
				x.raise(n, x.revertValue(n, nil, x.callArgs(n)))
				x.b.Ensure() // what follows in the expression is unreachable
				return model.NoOp
			case "selfdestruct", "suicide":
				return x.selfdestruct(n, callee)
			}
			if t, ok := builtinFuncs[name]; ok {
				return x.builtinCall(n, callee, "", name, t, x.callArgs(n))
			}
			if name == "gasleft" {
				v := x.builtinCall(n, callee, "", name, tUint256, x.callArgs(n))
				x.ctxRow(n, rGasleft)
				return v
			}
		case refFuncs:
			return x.internalCall(n, callee, r)
		case refType:
			return x.typeCall(n, r.ty)
		case refLocal, refState:
			return x.valueCall(n, callee)
		case refUnknown: // a name nothing known declares (a missing import or base): the call names it, Open for why
			if args := x.callArgs(n); len(args) == 1 && x.w.namesType(name) {
				// the file writes the name as a type (a variable's, a parameter's, a using-for directive's): one name
				// is one declaration, so T(v) converts v to that type, whose declaration is missing: no call
				t := x.p.stText(name, x.f, x.tk.contract, "")
				x.noteUnresolved(t, callee)
				return x.convert(n, args[0].n, t)
			}
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: r.pkg, Name: name})
			x.b.Unresolved(model.UnresolvedCallee, name, r.why, x.site(callee), sym, model.NoOp)
			opts := x.takeOptions()
			var vals []model.ValIx
			for _, c := range x.named(n) {
				if x.w.kind(c) == "call_argument" {
					vals = append(vals, x.argValues(c)...)
				}
			}
			return x.openCall(n, rDispatchedCall, sym, r.why, model.NoOp, vals, opts)
		case refConst, refUnit:
		}
	case "member_expression":
		return x.memberCall(n, callee)
	case "new_expression":
		return x.newCall(n, callee)
	case "struct_expression":
		return x.optionsCall(n, callee)
	case "call_expression", "array_access", "parenthesized_expression", "ternary_expression":
		if text, ok := x.misparsedNew(callee); ok { // new A.B[](n)
			t := x.p.stText(text, x.f, x.tk.contract, "memory")
			x.noteUnresolved(t, callee)
			return x.newOf(n, callee, t)
		}
		return x.valueCall(n, callee)
	}
	x.fail("line %d: a call of a %s", x.w.line(n.Start()), x.w.kind(callee))
	return model.NoOp
}

// memberTypeOf is a member type of a contract or library type (L.S).
func (x *bx) memberTypeOf(ty typeRef, name string) (typeRef, bool) {
	switch ty.kind {
	case declContract, declAbstract, declInterface, declLibrary:
		t, ok, _ := x.p.memberType(ckey{ty.file, ty.name}, name)
		return t, ok
	case declStruct, declEnum, declValueType, declError, declEvent, declFunction, declConstant:
	}
	return typeRef{}, false
}

// pushPop is a.push(v), a.push() and a.pop() on a storage dynamic array or bytes (Solidity documentation, "Array
// Members"): push(v) writes v to the element at the old length (the array grows by it); push() writes a zero
// element there and yields it (a reference to it); pop() writes the zero value to the last element (it is deleted
// typeCall is T(…) for a type T: a struct's constructor (positional or named arguments), a conversion to a
// structNew is S(a, b) or S({x: a, y: b}) (Solidity documentation, "Structs"): a fresh memory struct whose members
// newCall is new T[](n), new bytes(n), new string(n) (a fresh memory array of n zero elements); new C(…) creates a
// valueCall calls a function value (a variable of function type, a call's result): the callee is the value.
func (x *bx) valueCall(n, callee treesitter.Node) model.ValIx {
	fv := x.expr(callee)
	ft := x.typeOf(fv)
	var params []*st
	res := tVoid
	if ft != nil && ft.k == kFunc {
		params = ft.mems[:len(ft.mems)-ft.nres]
		res = resultType(ft.mems[len(ft.mems)-ft.nres:])
	}
	var vals []model.ValIx
	for i, a := range x.callArgs(n) {
		var w *st
		if i < len(params) {
			w = params[i]
		}
		vals = append(vals, x.exprWant(a.n, w))
	}
	h := x.head(n, res)
	h.Panics = model.PanicNilDeref // a zero-initialised function variable (Panic 0x51)
	if ft == nil || ft.k != kFunc {
		h.Prov = open(model.ReasonMissingType)
	}
	x.enterCall(n) // try fn(…): a value of an external function type is called externally, so the try protects it
	return x.typedV(x.b.Ops().Call(h, model.CallPlain, fv, model.NoOp, vals...), res)
}

// resultType is the type of a call with these results: none, the one, or a tuple of them.
func resultType(rs []*st) *st {
	switch len(rs) {
	case 0:
		return tVoid
	case 1:
		return rs[0]
	}
	return &st{k: kTuple, mems: rs}
}

// internalCall is f(…) of a function by name (Solidity documentation, "Internal Function Calls", "Function
// Overriding", "Function Overloading"): the function resolveArgs selects, the most derived of its slot in the
// contract's linearisation, Resolved, on this; when it is virtual a contract deriving from this one may override it,
// and link dispatches the call over the instances' linearisations (a nominal contract's node). An overloaded name is
// selected by the arguments' types and named with its ordinal and SymOverload: link resolves that one, Exact.
func (x *bx) internalCall(n, callee treesitter.Node, r nameRef) model.ValIx {
	ch := x.resolveArgs(n, r.fns, x.callArgs(n), nil)
	if !ch.ok {
		return x.unselected(n, callee, ch.vals)
	}
	c := ch.c
	prov := resolved
	if r.why != model.ReasonInvalid {
		prov = open(r.why)
		x.pendingNode(n, rDispatchedCall)
	}
	sym := translate.SymSpec{Kind: model.SymFunction, Pkg: x.p.pkg(c.owner.file), Recv: c.owner.name, Name: c.f.Name, Ord: x.p.funcOrd(c)}
	x.overloadSym(&sym, c)
	recv, form := model.NoOp, model.FuncRefFunction
	if c.kind == declContract || c.kind == declAbstract {
		this, ok := x.thisLocal()
		if !ok {
			x.fail("line %d: a contract's function %s called outside its members", x.w.line(n.Start()), c.f.Name)
			return model.NoOp
		}
		sym.Kind, form = model.SymMethod, model.FuncRefMethod
		recv = x.typedV(x.b.Ops().Use(x.head(callee, this.t), this.ix), this.t)
	}
	return x.callTo(n, callee, ch, sym, form, recv, prov, 0)
}

// overloadSym states the overload key of the declaration c a symbol names (model.Syms.Overload: overloadKey, what a
// catalogue rule of it is keyed by), and marks a symbol that names one overload of its name (its ordinal;
// model.SymOverload): link resolves that declaration alone, so a call the arguments' types select is Exact.
func (x *bx) overloadSym(sym *translate.SymSpec, c fnRef) {
	sym.Overload = overloadKey(c.f)
	if x.overloaded(c) {
		sym.Flags |= model.SymOverload
	}
}

// overloaded reports a function whose owner declares others of its name.
func (x *bx) overloaded(c fnRef) bool {
	k := 0
	for _, f := range x.p.funcsOf(c.owner.file, c.owner.name, c.f.Name) {
		if f.Kind == fnFunction {
			k++
		}
	}
	return k > 1
}

// unselected is a call no single function takes (overloads ambiguous by type, or none of the count): its arguments,
// evaluated, are the inputs of an opaque call (solc refuses the call when resolution fails).
func (x *bx) unselected(n, callee treesitter.Node, vals []model.ValIx) model.ValIx {
	x.pendingNode(n, rDispatchedCall)
	x.pendingRow(callee, rDispatchedCall)
	return x.opaqueCall(n, rDispatchedCall, nil, model.NoOp, vals...)
}

// callTo emits a resolved call: the callee's reference (form, bound to bound) typed by its signature, and the call
// with its receiver and the chosen arguments, its result the function's results.
func (x *bx) callTo(n, callee treesitter.Node, ch chosen, sym translate.SymSpec, form model.FuncRefForm, recv model.ValIx,
	prov model.Provenance, flags model.OpFlags) model.ValIx {
	ft := &st{k: kFunc, mems: append(append([]*st{}, ch.ps...), ch.rs...), nres: len(ch.rs)}
	fr := x.b.Ops().FuncRef(model.OpHead{Site: x.site(callee), Prov: prov, Type: x.p.intern(ft, x.b)}, form, x.b.Sym(sym), model.NoOp)
	res := resultType(ch.rs)
	h := x.head(n, res)
	h.Prov, h.Flags = prov, flags
	x.enterCall(n)
	return x.typedV(x.b.Ops().Call(h, model.CallPlain, fr, recv, ch.vals...), res)
}

// sameParams reports functions whose parameters are written alike (a function and its overrides).
func sameParams(fs []fnRef) bool {
	for _, f := range fs[1:] {
		for i, p := range f.f.Params {
			if p.Type != fs[0].f.Params[i].Type {
				return false
			}
		}
	}
	return true
}

// funcOrd is a function's ordinal among the callables of its name its owner declares (its declaration's key
// ordinal: an overload after the first).
func (p *plan) funcOrd(c fnRef) uint32 {
	for i, f := range p.funcsOf(c.owner.file, c.owner.name, c.f.Name) {
		if f == c.f {
			return uint32(i)
		}
	}
	return 0
}
