package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// call translates a call expression in mode (plain, go, defer): a conversion, a builtin, a call of a declared
// function or method, of a function value, or an opaque call when the callee resolves to nothing.
func (f *fn) call(c *ast.CallExpr, mode model.CallMode) model.ValIx {
	fun := unparen(c.Fun)
	if c.Ellipsis.IsValid() {
		f.row(rE27)
	}
	if tv, ok := f.t.info.Types[fun]; ok && tv.IsType() {
		f.row(rE19)
		f.row(rE27)
		return f.conversion(c, tv.Type)
	}
	if id := nameIdent(fun); id != nil {
		if b, ok := f.t.info.Uses[id].(*types.Builtin); ok {
			f.row(rE18)
			if n := b.Name(); n == "print" || n == "println" {
				return f.printCall(c, id, n, mode)
			}
			if _, typed := f.t.info.Types[c]; !typed { // go/types records no operand for a builtin call it rejects
				return f.illTypedCall(c, mode, b.Name())
			}
			if mode != model.CallPlain {
				return f.deferredBuiltin(c, b.Name())
			}
			return f.builtin(c, b.Name())
		}
	}
	if v, ok := f.unresolvedCall(c, fun, mode); ok {
		return v
	}
	sig := signatureOf(f.t.info.TypeOf(fun))
	if sig == nil {
		return f.opaqueCall(c, mode, model.ReasonTypeCheckError, translate.SymSpec{Kind: model.SymUnknown, Name: exprName(fun)},
			model.UnresolvedCallee, exprName(fun), f.opaqueCallee(fun), "", syntaxOpen)
	}
	if !f.arityFits(c, sig) { // code that does not compile: a call the signature does not take
		return f.opaqueCall(c, mode, model.ReasonTypeCheckError, translate.SymSpec{Kind: model.SymUnknown, Name: exprName(fun)},
			model.UnresolvedCallee, exprName(fun), f.opaqueCallee(fun), "", syntaxOpen)
	}
	recv, callee := model.NoOp, model.NoOp
	var panics model.MayPanic
	class := "function value"
	if se, ok := fun.(*ast.SelectorExpr); ok {
		if sel, ok := f.t.info.Selections[se]; ok && sel.Kind() == types.MethodVal {
			m := sel.Obj().(*types.Func)
			recv = f.receiver(se, sel)
			callee = f.b.Ops().FuncRef(f.refHead(se, sel.Type()), model.FuncRefMethod, f.b.Sym(f.t.objSym(m.Origin())), model.NoOp)
			class = "static method (" + f.t.origin(m.Pkg()) + ")"
			if types.IsInterface(sel.Recv()) {
				panics, class = model.PanicNilDeref, "interface method"
			}
			f.row(rE17)
		}
	}
	if callee == model.NoOp {
		callee = f.expr(fun)
		k, _ := f.b.Ops().KindOf(callee)
		known, ok := map[model.OpKind]string{model.OpFuncRef: "static function", model.OpClosure: "closure"}[k]
		if !ok {
			panics = model.PanicNilDeref
		} else {
			class = known
		}
		if k == model.OpFuncRef {
			if id := nameIdent(instantiated(fun)); id != nil && f.t.info.Uses[id] != nil {
				class += " (" + f.t.origin(f.t.info.Uses[id].Pkg()) + ")"
			}
			if f.isLibrary(fun) {
				f.row(rE22)
			}
		}
		f.row(rE17)
	}
	args, spread := f.args(c, sig)
	if sig.TypeParams().Len() > 0 || f.isInstance(fun) {
		f.row(rE21)
	}
	h := f.head(c, f.t.info.TypeOf(c))
	if t, ok := f.callType(sig); ok {
		h.Type = t
	}
	h.Panics = panics
	if spread {
		h.Flags |= model.OpSpread
		f.row(rE21)
	}
	f.st.Calls[class]++
	v := f.b.Ops().Call(h, mode, callee, recv, args...)
	f.printedCall(c, v)
	return v
}

func (f *fn) isInstance(fun ast.Expr) bool {
	id := nameIdent(fun)
	if id == nil {
		return false
	}
	_, ok := f.t.info.Instances[id]
	return ok
}

// isLibrary reports whether a function reference names another package's function.
func (f *fn) isLibrary(fun ast.Expr) bool {
	id := nameIdent(fun)
	if id == nil {
		return false
	}
	o := f.t.info.Uses[id]
	return o != nil && o.Pkg() != nil && o.Pkg() != f.t.pkg
}

func exprName(e ast.Expr) string {
	switch x := unparen(e).(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// args evaluates a call's arguments against its signature: converted to the parameter types (each variadic
// element to the element type), a single call filling several parameters extracted slot by slot. A call of a
// variadic callee passes exactly one value for the variadic parameter: a spread slice itself (spread true), or the
// implicit slice the remaining arguments are packed into (packed).
func (f *fn) args(c *ast.CallExpr, sig *types.Signature) ([]model.ValIx, bool) {
	params := sig.Params()
	n := params.Len()
	spread := c.Ellipsis.IsValid()
	ptype := func(i int) types.Type {
		if n == 0 {
			return nil
		}
		if sig.Variadic() && i >= n-1 {
			if spread {
				return params.At(n - 1).Type()
			}
			if s, ok := params.At(n - 1).Type().(*types.Slice); ok {
				return s.Elem()
			}
		}
		if i < n {
			return params.At(i).Type()
		}
		return nil
	}
	var out []model.ValIx
	if tup := f.tupleArg(c); tup != nil {
		for i, v := range f.tuple(c.Args[0], tup.Len()) {
			out = append(out, f.convertTo(c.Args[0], v, tup.At(i).Type(), ptype(i)))
		}
	} else {
		for i, a := range c.Args {
			out = append(out, f.exprTo(a, ptype(i)))
		}
	}
	if !sig.Variadic() || spread {
		return out, spread
	}
	if len(out) < n-1 {
		f.fail("call with %d arguments of a variadic callee of %d parameters", len(out), n)
		return out, false
	}
	return append(out[:n-1:n-1], f.packed(c, params.At(n-1).Type(), out[n-1:])), false
}

// arityFits reports whether call c passes as many arguments as sig takes: all of them, or at least the fixed ones
// of a variadic signature (f(g()) counts g's results; f(xs...) passes the variadic one itself).
func (f *fn) arityFits(c *ast.CallExpr, sig *types.Signature) bool {
	n, args := sig.Params().Len(), len(c.Args)
	if tup := f.tupleArg(c); tup != nil {
		args = tup.Len()
	}
	if sig.Variadic() && !c.Ellipsis.IsValid() {
		return args >= n-1
	}
	return args == n
}

// tupleArg is the type of a call's only argument when it is a call of several results (f(g())), which fill the
// parameters one by one; nil otherwise.
func (f *fn) tupleArg(c *ast.CallExpr) *types.Tuple {
	if len(c.Args) != 1 {
		return nil
	}
	if tup, ok := f.t.info.TypeOf(c.Args[0]).(*types.Tuple); ok && tup.Len() > 1 {
		return tup
	}
	return nil
}

// packed is the value a call passes for a variadic parameter of slice type t when it does not spread one (Go spec,
// "Passing arguments to ... parameters"): a fresh slice whose elements are vals in order (an implicit collection op
// whose element operands they are), or nil when no argument remains.
func (f *fn) packed(c *ast.CallExpr, t types.Type, vals []model.ValIx) model.ValIx {
	f.row(rE28)
	h := f.head(c, t)
	h.Flags |= model.OpImplicit
	if len(vals) == 0 {
		return f.b.Ops().Literal(h, f.b.Lit(model.LitNil, 0, ""), model.NoSym)
	}
	return f.b.Ops().ConstructCollection(h, model.CollectionVariadic, model.NoOp, model.NoOp, vals...)
}

// unresolvedCall translates a call whose callee resolves to nothing: pkg.F of a package nothing provides (or the
// cgo package), or a method of a value whose type is unknown. The opaque call keeps the receiver and every
// argument; its unresolved record names the callee and points at it.
func (f *fn) unresolvedCall(c *ast.CallExpr, fun ast.Expr, mode model.CallMode) (model.ValIx, bool) {
	se, ok := fun.(*ast.SelectorExpr)
	if !ok {
		if id, ok := fun.(*ast.Ident); ok && f.t.info.Uses[id] == nil && f.t.info.Defs[id] == nil {
			return f.opaqueCall(c, mode, f.t.unresolvedReason(), translate.SymSpec{Kind: model.SymUnknown, Name: id.Name},
				model.UnresolvedCallee, id.Name, model.NoOp, "", syntaxOpen), true
		}
		return model.NoOp, false
	}
	if _, ok := f.t.info.Selections[se]; ok {
		return model.NoOp, false
	}
	if path, ok := f.pkgOf(se.X); ok {
		if f.t.info.Uses[se.Sel] != nil {
			return model.NoOp, false
		}
		r := f.missingReason(path)
		return f.opaqueCall(c, mode, r, translate.SymSpec{Kind: model.SymUnknown, Pkg: f.t.u.packageID(path), Name: se.Sel.Name},
			model.UnresolvedCallee, path+"."+se.Sel.Name, model.NoOp, f.module(path), f.assumedProv(path)), true
	}
	recv := f.expr(se.X)
	r := f.memberReason(se.X)
	spec := translate.SymSpec{Kind: model.SymUnknown, Name: se.Sel.Name}
	prov := syntaxOpen
	if pkg, typ, ok := f.syntaxType(se.X); ok {
		// the receiver's type is unknown to the checker but its declaration names it (a parameter, field or
		// variable typed pkg.T, a composite literal of pkg.T): the member is (pkg, T, name)
		spec.Pkg, spec.Recv, prov = pkg, typ, f.assumedProv(pkg)
		f.st.Calls["opaque member calls with a receiver type from syntax"]++
	} else {
		f.st.Calls["opaque member calls with no receiver type: "+r.String()]++
	}
	return f.opaqueCall(c, mode, r, spec, model.UnresolvedMember, "."+se.Sel.Name, recv, f.vtags[recv], prov), true
}

// opaqueCallee is the value of an opaque call's callee expression when it is evaluated rather than named (a call,
// an index, a function literal: lnd's fn.FlatMapOption(func…)(auxLeaves) with fn/v2 not held): it runs before the
// call, and a function literal inside it is a closure created there, so its ordinal has its body. The value is the
// call's receiver operand, what the call is made on. The name of a
// function evaluates nothing: NoOp. That of a variable or a field does: a function that it holds is run there.
func (f *fn) opaqueCallee(fun ast.Expr) model.ValIx {
	switch x := unparen(fun).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if v, ok := f.t.info.Uses[nameIdent(x)].(*types.Var); !ok || v == nil {
			return model.NoOp // the name of a function, or of nothing that is known
		}
	}
	return f.expr(fun) // a variable or a field, whose type is not known: what it holds is called
}

// opaqueCall emits an opaque call (E20) and its unresolved record; module attributes it in the report.
func (f *fn) opaqueCall(c *ast.CallExpr, mode model.CallMode, r model.Reason, s translate.SymSpec, k model.UnresolvedKind, name string,
	recv model.ValIx, module string, prov model.Provenance) model.ValIx {
	f.row(rE20)
	var args []model.ValIx
	for _, a := range c.Args {
		args = append(args, f.expr(a))
	}
	sym := f.b.Sym(s)
	v := f.b.OpaqueCall(translate.OpaqueSpec{Row: rowByNo(rE20), Kind: model.OpaqueCall, Reason: r,
		Open: model.LayerValue | model.LayerCall, Site: f.site(c), Sym: sym, Type: f.typ(nil)}, prov, mode, recv, args...)
	f.b.Unresolved(k, name, r, f.site(c), sym, v)
	if module == "" {
		module = "(unattributed)"
	}
	f.st.Modules[module]++
	f.st.Calls["opaque "+r.String()]++
	f.vtags[v] = module
	return v
}

// illTypedCall is a builtin call or a conversion the type checker rejected (len(), min(), int(a, b)): translation
// runs on packages with type errors, so it is an opaque call with a type-check reason at its place, its value
// operands evaluated in order (a type operand evaluates nothing), never a unit failure.
func (f *fn) illTypedCall(c *ast.CallExpr, mode model.CallMode, name string) model.ValIx {
	f.row(rE20)
	var args []model.ValIx
	for _, a := range c.Args {
		if tv, ok := f.t.info.Types[a]; ok && tv.IsType() {
			continue
		}
		args = append(args, f.expr(a))
	}
	sym := f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: name})
	v := f.b.OpaqueCall(translate.OpaqueSpec{Row: rowByNo(rE20), Kind: model.OpaqueCall, Reason: model.ReasonTypeCheckError,
		Open: model.LayerValue | model.LayerCall, Site: f.site(c), Sym: sym, Type: f.typ(nil)}, syntaxOpen, mode, model.NoOp, args...)
	f.b.Unresolved(model.UnresolvedCallee, name, model.ReasonTypeCheckError, f.site(c), sym, v)
	f.st.Modules["(unattributed)"]++
	f.st.Calls["opaque "+model.ReasonTypeCheckError.String()]++
	f.vtags[v] = "(unattributed)"
	return v
}

// conversion translates T(x) by its operand and target types.
func (f *fn) conversion(c *ast.CallExpr, to types.Type) model.ValIx {
	if len(c.Args) != 1 {
		return f.illTypedCall(c, model.CallPlain, types.TypeString(to, nil))
	}
	from := f.t.info.TypeOf(c.Args[0])
	v := f.expr(c.Args[0])
	h := f.head(c, to)
	k := convertKind(from, to)
	f.interfaceTurn(from, to)
	if k == model.ConvertSliceToArray || k == model.ConvertSliceToArrayPointer {
		h.Panics = model.PanicSliceRange
	}
	return f.b.Ops().Convert(h, k, v)
}

func convertKind(from, to types.Type) model.ConvertKind {
	if from == nil || isInvalid(from) || isInvalid(to) {
		return model.ConvertValue
	}
	fu, tu := under(from), under(to)
	if types.IsInterface(to) && !types.IsInterface(from) {
		if _, tp := types.Unalias(to).(*types.TypeParam); !tp {
			return model.ConvertToInterface
		}
	}
	isUnsafe := func(t types.Type) bool { b, ok := t.(*types.Basic); return ok && b.Kind() == types.UnsafePointer }
	isUintptr := func(t types.Type) bool { b, ok := t.(*types.Basic); return ok && b.Kind() == types.Uintptr }
	_, fptr := fu.(*types.Pointer)
	_, tptr := tu.(*types.Pointer)
	if (isUnsafe(fu) && (tptr || isUintptr(tu))) || (isUnsafe(tu) && (fptr || isUintptr(fu))) {
		return model.ConvertReinterpret
	}
	elemKind := func(t types.Type) types.BasicKind {
		if s, ok := t.(*types.Slice); ok {
			if b, ok := under(s.Elem()).(*types.Basic); ok {
				return b.Kind()
			}
		}
		return types.Invalid
	}
	if tb, ok := tu.(*types.Basic); ok && tb.Info()&types.IsString != 0 {
		switch {
		case elemKind(fu) == types.Byte:
			return model.ConvertBytesToString
		case elemKind(fu) == types.Rune:
			return model.ConvertRunesToString
		case basicInfo(fu)&types.IsInteger != 0:
			return model.ConvertIntToString
		}
	}
	if basicInfo(fu)&types.IsString != 0 {
		switch elemKind(tu) {
		case types.Byte:
			return model.ConvertStringToBytes
		case types.Rune:
			return model.ConvertStringToRunes
		}
	}
	if _, ok := fu.(*types.Slice); ok {
		if _, ok := tu.(*types.Array); ok {
			return model.ConvertSliceToArray
		}
		if p, ok := tu.(*types.Pointer); ok && isArray(p.Elem()) {
			return model.ConvertSliceToArrayPointer
		}
	}
	return model.ConvertValue
}

// origin is where a callee's package comes from: this checkout, the standard library, or a vendor tree.
func (t *unitTrans) origin(pkg *types.Package) string {
	if pkg == nil || pkg == t.pkg {
		return "repo"
	}
	for _, r := range t.u.imports {
		if r.Path != pkg.Path() {
			continue
		}
		switch r.Kind {
		case importStd, importUnsafe:
			return "std"
		case importUnit:
			if fs := t.p.units[r.Unit].files; len(fs) > 0 && t.p.files[fs[0]].Class == model.CodeClassVendored {
				return "vendored"
			}
			return "repo"
		case importCgo, importUnresolved:
		}
	}
	return "std"
}

// instantiated is the function an explicit instantiation f[T] names.
func instantiated(e ast.Expr) ast.Expr {
	switch x := unparen(e).(type) {
	case *ast.IndexExpr:
		return x.X
	case *ast.IndexListExpr:
		return x.X
	}
	return e
}
