package golang

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

var builtinOps = map[string]model.OperatorKind{"len": model.OperatorLen, "cap": model.OperatorCap, "min": model.OperatorMin,
	"max": model.OperatorMax, "complex": model.OperatorComplex, "real": model.OperatorReal, "imag": model.OperatorImag}

// builtin translates a call of a predeclared function as the language operation it is.
func (f *fn) builtin(c *ast.CallExpr, name string) model.ValIx {
	t := f.t.info.TypeOf(c)
	arg := func(i int) model.ValIx { return f.expr(c.Args[i]) }
	h := f.head(c, t)
	if k, ok := builtinOps[name]; ok {
		var vals []model.ValIx
		for _, a := range c.Args {
			if name == "min" || name == "max" {
				vals = append(vals, f.exprTo(a, t))
			} else {
				vals = append(vals, f.expr(a))
			}
		}
		if len(vals) == 1 {
			vals = append(vals, model.NoOp)
		}
		return f.b.Ops().Operator(h, k, vals[0], vals[1], vals[2:]...)
	}
	switch name {
	case "append":
		s := arg(0)
		var elems []model.ValIx
		var elem types.Type
		if sl, ok := under(t).(*types.Slice); ok {
			elem = sl.Elem()
		}
		for _, a := range c.Args[1:] {
			if c.Ellipsis.IsValid() {
				elems = append(elems, f.expr(a))
			} else {
				elems = append(elems, f.exprTo(a, elem))
			}
		}
		if c.Ellipsis.IsValid() {
			h.Flags |= model.OpSpread
		}
		return f.b.Ops().Append(h, s, elems...)
	case "copy", "delete", "clear", "close", "panic":
		return f.builtinEffect(c, name, f.builtinOperands(c, name, f.t.builtinParams(c, name)))
	case "make":
		return f.make(c, t)
	case "new":
		p := f.b.Ops().ConstructObject(h, model.ObjectNew)
		if !f.t.info.Types[c.Args[0]].IsType() {
			// new(expr) (Go 1.26): the fresh variable's first content is the operand, a store through the pointer
			// (spec 1 row 4); the pointer itself is only the allocation.
			var elem types.Type
			if pt, ok := under(t).(*types.Pointer); ok {
				elem = pt.Elem()
			}
			sem, prov := f.semantics(elem)
			sh := f.stmtHead(c)
			sh.Prov = prov
			f.b.Ops().Store(sh, sem, p, f.exprTo(c.Args[0], elem))
		}
		return p
	case "recover":
		return f.b.Ops().Recover(h)
	}
	// unsafe.Add, unsafe.Slice, unsafe.String, unsafe.StringData, unsafe.SliceData
	var in []model.ValIx
	for _, a := range c.Args {
		in = append(in, f.expr(a))
	}
	f.st.NotModeled[rowByNo(rE18).Name+" ("+name+")"]++
	return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rE18), Kind: model.OpaqueValue, Reason: model.ReasonUnsupportedConstruct,
		Open: model.LayerValue, Site: f.site(c), Sym: model.NoSym, Type: f.typ(t)}, syntaxOpen, in...)
}

// notModeled records a statement present but not translated, with its inputs.
func (f *fn) notModeled(n ast.Node, row uint16, r model.Reason, in ...model.ValIx) {
	f.st.NotModeled[rowByNo(row).Name]++
	f.b.OpaqueStmt(translate.OpaqueSpec{Row: rowByNo(row), Kind: model.OpaqueRegion, Reason: r,
		Open: model.LayerValue | model.LayerCall, Site: f.site(n), Sym: model.NoSym}, syntaxOpen, in...)
}

// builtinPkg is the package of the predeclared functions translated as calls.
const builtinPkg = "builtin"

// printCall translates print and println as an ordinary call of the predeclared function, in the mode written (a
// deferred print is a deferred call): the callee is a function of package builtin, which the catalogue's rule
// describes (it writes its arguments to standard error and returns nothing).
func (f *fn) printCall(c *ast.CallExpr, id *ast.Ident, name string, mode model.CallMode) model.ValIx {
	callee := f.b.Ops().FuncRef(f.refHead(id, printSig), model.FuncRefFunction,
		f.b.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: builtinPkg, Name: name}), model.NoOp)
	args, _ := f.args(c, printSig)
	f.st.Calls["builtin function"]++
	return f.b.Ops().Call(f.head(c, printSig.Results()), mode, callee, model.NoOp, args...)
}

// printSig is the signature print and println are given: any number of arguments of any type, no result.
var printSig = types.NewSignatureType(nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "args",
	types.NewSlice(types.Universe.Lookup("any").Type()))), types.NewTuple(), true)

// deferredBuiltin is go or defer of a builtin the compiler does not wrap in a closure (synthesizedBuiltin): recover
// called by the statement itself stops no panic and yields a value nothing reads, so it has no op (Go spec,
// "Handling panics": recover returns nil when it was not called directly by a deferred function); any other is
// ill-typed (a builtin with a result is not a statement) and is recorded not modeled with its operands evaluated at
// the statement.
func (f *fn) deferredBuiltin(c *ast.CallExpr, name string) model.ValIx {
	if name == "recover" {
		return model.NoOp
	}
	var in []model.ValIx
	for _, a := range c.Args {
		if tv, ok := f.t.info.Types[a]; ok && tv.IsType() {
			continue
		}
		in = append(in, f.expr(a))
	}
	f.notModeled(c, rS11, model.ReasonUnsupportedConstruct, in...)
	return model.NoOp
}

// synthesizedBuiltin is the builtin call of a go or defer statement that the compiler wraps in a closure of its own
// (close, delete, clear, copy, panic: the builtins a statement may call whose work is an effect), with its name;
// "" for any other statement.
func (t *unitTrans) synthesizedBuiltin(s ast.Stmt) (call *ast.CallExpr, name string) {
	var c *ast.CallExpr
	switch x := s.(type) {
	case *ast.GoStmt:
		c = x.Call
	case *ast.DeferStmt:
		c = x.Call
	default:
		return nil, ""
	}
	id := nameIdent(unparen(c.Fun))
	if id == nil {
		return nil, ""
	}
	b, ok := t.info.Uses[id].(*types.Builtin)
	if !ok {
		return nil, ""
	}
	switch b.Name() {
	case "close", "delete", "clear", "copy", "panic":
		return c, b.Name()
	}
	return nil, ""
}

// builtinParams are the types a builtin's operands are evaluated to, the parameters of the closure a go or defer
// statement wraps it in: delete's key the map's key type, panic's operand any, any other operand its own type (an
// untyped constant its default type).
func (t *unitTrans) builtinParams(c *ast.CallExpr, name string) []types.Type {
	var out []types.Type
	for i, a := range c.Args {
		at := t.info.TypeOf(a)
		if at != nil {
			at = types.Default(at)
		}
		switch {
		case name == "panic":
			at = types.Universe.Lookup("any").Type()
		case name == "delete" && i == 1:
			if mt, ok := under(t.info.TypeOf(c.Args[0])).(*types.Map); ok {
				at = mt.Key()
			}
		}
		out = append(out, at)
	}
	return out
}

// synthesizedSig is the signature of the closure the compiler wraps a go or defer statement's builtin in: one
// unnamed parameter per operand (builtinParams), no result.
func (t *unitTrans) synthesizedSig(c *ast.CallExpr, name string) *types.Signature {
	var params []*types.Var
	for _, pt := range t.builtinParams(c, name) {
		params = append(params, types.NewParam(token.NoPos, t.pkg, "", pt))
	}
	return types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), types.NewTuple(), false)
}

// builtinOperands evaluates an effect builtin's operands in order: delete's key and panic's operand converted to
// their parameter type (builtinParams).
func (f *fn) builtinOperands(c *ast.CallExpr, name string, params []types.Type) []model.ValIx {
	var out []model.ValIx
	for i, a := range c.Args {
		if name == "panic" || name == "delete" && i == 1 {
			out = append(out, f.exprTo(a, params[i]))
			continue
		}
		out = append(out, f.expr(a))
	}
	return out
}

// builtinEffect is the op of an effect builtin (close, delete, clear, copy, panic) on its operand values: closing
// may close a nil or closed channel (A13); panic runs the deferred calls, then leaves by a panic exit.
func (f *fn) builtinEffect(c *ast.CallExpr, name string, vals []model.ValIx) model.ValIx {
	switch name {
	case "copy":
		return f.b.Ops().CopyElems(f.head(c, f.t.info.TypeOf(c)), vals[0], vals[1])
	case "delete":
		f.b.Ops().Invalidate(f.stmtHead(c), model.InvalidateMapDelete, vals[0], vals[1])
	case "clear":
		f.b.Ops().Invalidate(f.stmtHead(c), model.InvalidateClear, vals[0], model.NoOp)
	case "close":
		sh := f.stmtHead(c)
		sh.Panics = model.PanicCloseInvalid
		f.b.Ops().ChanClose(sh, vals[0])
	case "panic":
		f.cleanup(c)
		f.b.Ops().Panic(f.site(c), typedExact, vals[0])
	default:
		f.fail("%s: %s is not an effect builtin", f.t.fset.Position(c.Pos()), name)
	}
	return model.NoOp
}

// goDefer translates a go or defer statement: a call in mode, or the call of the closure the compiler wraps the
// statement's builtin in (synthesized).
func (f *fn) goDefer(s ast.Stmt, c *ast.CallExpr, mode model.CallMode) {
	if _, name := f.t.synthesizedBuiltin(s); name != "" {
		f.synthesized(s, c, name, mode)
		return
	}
	f.call(c, mode)
}

// synthesized translates a go or defer statement whose builtin the compiler wraps in a closure: the operands are
// evaluated at the statement and passed to the closure, which is called in the statement's mode (a deferred call
// runs at the exit, a spawned one in a new goroutine); the closure is a callable of its own (role Synthetic,
// translated after this body by synthesizedBody), with no captures.
func (f *fn) synthesized(s ast.Stmt, c *ast.CallExpr, name string, mode model.CallMode) {
	f.row(rE18)
	sig := f.t.synthesizedSig(c, name)
	params := make([]*types.Var, sig.Params().Len())
	ptypes := make([]types.Type, len(params))
	for i := range params {
		params[i] = sig.Params().At(i)
		ptypes[i] = params[i].Type()
	}
	ord := f.facts.ords[s]
	callee := f.b.Ops().Closure(f.refHead(s, sig), f.b.Sym(f.t.closureSym(f.top, ord)))
	args := f.builtinOperands(c, name, ptypes)
	f.jobs = append(f.jobs, closureJob{ord: ord, stmt: s, call: c, builtin: name, params: params})
	f.st.Calls["closure"]++
	f.b.Ops().Call(f.head(c, sig.Results()), mode, callee, model.NoOp, args...)
}

// synthesizedBody is the body of the closure a go or defer statement wraps its builtin in: its parameters, then the
// builtin's op on them. Its parameters are anchored at the statement, their reads and the op at the call.
func (f *fn) synthesizedBody(job closureJob) {
	locals := make([]model.LocalIx, len(job.params))
	for i, p := range job.params {
		locals[i] = f.declare(p, model.LocalParam, job.stmt)
		f.b.Ops().Param(f.useHead(job.stmt, locals[i], p.Type()), model.ParamPositional, locals[i], uint32(i))
	}
	vals := make([]model.ValIx, len(job.params))
	for i, p := range job.params {
		vals[i] = f.b.Ops().Use(f.useHead(job.call, locals[i], p.Type()), locals[i])
	}
	f.builtinEffect(job.call, job.builtin, vals)
}

// make translates make(T, args): a slice, map or channel, which may fail on a negative size that is not a
// constant (A13).
func (f *fn) make(c *ast.CallExpr, t types.Type) model.ValIx {
	h := f.head(c, t)
	var sizes []model.ValIx
	for _, a := range c.Args[1:] {
		sizes = append(sizes, f.exprTo(a, types.Typ[types.Int]))
		if !isConst(f.t.info, a) {
			h.Panics = model.PanicMakeSize
		}
	}
	opt := func(i int) model.ValIx {
		if i < len(sizes) {
			return sizes[i]
		}
		return model.NoOp
	}
	switch under(t).(type) {
	case *types.Slice:
		return f.b.Ops().ConstructCollection(h, model.CollectionMakeSlice, opt(0), opt(1))
	case *types.Map:
		return f.b.Ops().ConstructCollection(h, model.CollectionMakeMap, opt(0), model.NoOp)
	case *types.Chan:
		return f.b.Ops().ChanMake(h, opt(0))
	}
	return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rE18), Kind: model.OpaqueValue, Reason: model.ReasonUnsupportedConstruct,
		Open: model.LayerValue, Site: f.site(c), Sym: model.NoSym, Type: f.typ(t)}, syntaxOpen, sizes...)
}
