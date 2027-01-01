package golang

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

// isNil reports whether e is the predeclared nil.
func (f *fn) isNil(e ast.Expr) bool {
	tv, ok := f.t.info.Types[unparen(e)]
	return ok && tv.IsNil()
}

// constSym is the named constant an expression spells (Max, pkg.Max), or NoSym.
func (f *fn) constSym(e ast.Expr) model.SymIx {
	var id *ast.Ident
	switch x := e.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	default:
		return model.NoSym
	}
	c, ok := f.t.info.Uses[id].(*types.Const)
	if !ok || c.Pkg() == nil || c.Parent() != c.Pkg().Scope() {
		return model.NoSym
	}
	return f.b.Sym(f.t.objSym(c))
}

// literal emits a constant of type t (nil takes t; an untyped constant its default type).
func (f *fn) literal(e ast.Expr, tv types.TypeAndValue, t types.Type) model.ValIx {
	if t == nil {
		t = tv.Type
	}
	if tv.IsNil() {
		return f.b.Ops().Literal(f.head(e, t), f.b.Lit(model.LitNil, 0, ""), model.NoSym)
	}
	if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
		t = types.Default(t)
	}
	k, bits, text := litOf(tv.Value, t)
	return f.b.Ops().Literal(f.head(e, t), f.b.Lit(k, bits, text), f.constSym(unparen(e)))
}

// exprTo evaluates e where a value of type target is expected: nil takes the target type, and a concrete value
// where an interface is expected is converted to it implicitly.
func (f *fn) exprTo(e ast.Expr, target types.Type) model.ValIx {
	if target == nil || isInvalid(target) {
		return f.expr(e)
	}
	if tv, ok := f.t.info.Types[unparen(e)]; ok && tv.IsNil() {
		return f.literal(e, tv, target)
	}
	if tv, ok := f.t.info.Types[unparen(e)]; ok && tv.Value != nil && !boxes(tv.Type, target) {
		return f.literal(e, tv, nil)
	}
	return f.convertTo(e, f.expr(e), f.t.info.TypeOf(e), target)
}

// boxes reports whether a value of type src stored where target is expected is converted to an interface.
func boxes(src, target types.Type) bool {
	if src == nil || target == nil || isInvalid(src) {
		return false
	}
	if _, tp := types.Unalias(target).(*types.TypeParam); tp {
		return false
	}
	if _, tp := types.Unalias(src).(*types.TypeParam); tp {
		return types.IsInterface(target)
	}
	if b, ok := src.(*types.Basic); ok && b.Kind() == types.UntypedNil {
		return false
	}
	return types.IsInterface(target) && !types.IsInterface(src)
}

// convertTo applies the implicit interface conversion to a value already evaluated: a value boxed into an interface,
// or a library interface's value made a repository interface's (libraryToRepositoryInterface).
func (f *fn) convertTo(e ast.Expr, v model.ValIx, src, target types.Type) model.ValIx {
	if !boxes(src, target) && !f.t.libraryToRepositoryInterface(src, target) {
		f.interfaceTurn(src, target)
		return v
	}
	h := f.head(e, target)
	h.Flags |= model.OpImplicit
	return f.b.Ops().Convert(h, model.ConvertToInterface, v)
}

// expr translates an expression yielding one value.
func (f *fn) expr(e ast.Expr) model.ValIx {
	if _, ok := e.(*ast.ParenExpr); ok {
		f.row(rE27)
	}
	e = unparen(e)
	if tv, ok := f.t.info.Types[e]; ok && (tv.Value != nil || tv.IsNil()) {
		f.constRow(e)
		return f.literal(e, tv, nil)
	}
	switch x := e.(type) {
	case *ast.Ident:
		return f.ident(x)
	case *ast.FuncLit:
		f.row(rE06)
		return f.closure(x)
	case *ast.CompositeLit:
		return f.composite(x, false)
	case *ast.SelectorExpr:
		return f.selector(x)
	case *ast.IndexExpr:
		return f.index(x, []ast.Expr{x.Index})
	case *ast.IndexListExpr:
		return f.index(x, x.Indices)
	case *ast.SliceExpr:
		return f.slice(x)
	case *ast.TypeAssertExpr:
		f.row(rE16)
		v := f.expr(x.X)
		at := f.t.info.TypeOf(x.Type)
		h := f.head(x, at)
		h.Panics = model.PanicFailedAssertion
		return f.b.Ops().TypeAssert(h, model.AssertPanic, v, f.typ(at))
	case *ast.CallExpr:
		return f.call(x, model.CallPlain)
	case *ast.StarExpr:
		f.row(rE23)
		p := f.expr(x.X)
		h := f.head(x, f.t.info.TypeOf(x))
		h.Panics = f.nilDeref(p, f.t.info.TypeOf(x.X))
		return f.b.Ops().Load(h, p)
	case *ast.UnaryExpr:
		return f.unary(x)
	case *ast.BinaryExpr:
		return f.binary(x)
	case *ast.BadExpr:
		f.row(rD14)
		return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rD14), Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery,
			Open: model.LayerValue, Site: f.site(x), Sym: model.NoSym, Type: f.typ(nil)}, syntaxOpen)
	case *ast.BasicLit:
		// a literal the checker left untyped (inside a literal of an unknown type): its value is the literal's
		// own, typed by the literal's default type, from syntax
		if v := constant.MakeFromLiteral(x.Value, x.Kind, 0); v.Kind() != constant.Unknown {
			f.row(rE05)
			t := types.Default(map[constant.Kind]types.Type{constant.Int: types.Typ[types.UntypedInt],
				constant.Float: types.Typ[types.UntypedFloat], constant.Complex: types.Typ[types.UntypedComplex],
				constant.String: types.Typ[types.UntypedString]}[v.Kind()])
			if x.Kind == token.CHAR {
				t = types.Universe.Lookup("rune").Type()
			}
			k, bits, text := litOf(v, t)
			return f.b.Ops().Literal(f.headT(x, f.typ(t), model.Prov(model.BasisSyntax, model.CompletenessExact)), f.b.Lit(k, bits, text), model.NoSym)
		}
		f.row(rE05)
		return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rE05), Kind: model.OpaqueValue, Reason: model.ReasonParseRecovery,
			Open: model.LayerValue, Site: f.site(x), Sym: model.NoSym, Type: f.typ(nil)}, syntaxOpen)
	case *ast.KeyValueExpr, *ast.Ellipsis, *ast.ArrayType, *ast.StructType, *ast.FuncType,
		*ast.InterfaceType, *ast.MapType, *ast.ChanType:
		// a type where a value belongs: only a program that does not type-check
		row := rE27
		f.row(row)
		return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(row), Kind: model.OpaqueValue, Reason: model.ReasonTypeCheckError,
			Open: model.LayerValue, Site: f.site(x), Sym: model.NoSym, Type: f.typ(nil)}, syntaxOpen)
	}
	f.fail("expression %T has no translation", e)
	return model.NoOp
}

func (f *fn) constRow(e ast.Expr) {
	switch e.(type) {
	case *ast.BasicLit:
		f.row(rE05)
	case *ast.SelectorExpr:
		f.row(rE11)
	default:
		f.row(rE03)
	}
}

// ident translates a name: a local, a package variable, a function.
func (f *fn) ident(id *ast.Ident) model.ValIx {
	obj := f.t.info.Uses[id]
	if obj == nil {
		obj = f.t.info.Defs[id]
	}
	switch o := obj.(type) {
	case *types.Var:
		if f.isLocalVar(o) {
			f.row(rE01)
			l, ok := f.local(o)
			if !ok {
				f.fail("%s: local %s has no slot", f.t.fset.Position(id.Pos()), o.Name())
				return model.NoOp
			}
			v := f.b.Ops().Use(f.useHead(id, l, o.Type()), l)
			if m, ok := f.tags[l]; ok {
				f.vtags[v] = m
			}
			return v
		}
		f.row(rE02)
		return f.b.Ops().GlobalRead(f.head(id, o.Type()), f.b.Sym(f.t.objSym(o)))
	case *types.Func:
		f.row(rE04)
		return f.funcRef(id, o)
	}
	return f.missing(id, id.Name, "", f.t.unresolvedReason(), rE01)
}

// funcRef is a reference to a declared function, instantiated when the reference instantiates it.
func (f *fn) funcRef(id *ast.Ident, o *types.Func) model.ValIx {
	sym := f.b.Sym(f.t.objSym(o.Origin()))
	if inst, ok := f.t.info.Instances[id]; ok {
		return f.b.Ops().FuncRef(f.headT(id, f.instanceType(sym, inst), typedExact), model.FuncRefFunction, sym, model.NoOp)
	}
	return f.b.Ops().FuncRef(f.refHead(id, o.Type()), model.FuncRefFunction, sym, model.NoOp)
}

// instanceType is the type of an instantiated generic function: the function with its type arguments, whose
// element is the instantiated signature.
func (f *fn) instanceType(sym model.SymIx, inst types.Instance) model.TypeIx {
	spec := model.TypeSpec{Kind: model.TypeInstance, Sym: sym, Key: model.NoType, Len: -1, Elem: f.typ(inst.Type)}
	for i := 0; i < inst.TypeArgs.Len(); i++ {
		spec.Members = append(spec.Members, model.MemberSpec{Kind: model.MemberTypeArg, Name: model.NoStr,
			Type: f.typ(inst.TypeArgs.At(i)), Tag: model.NoStr})
	}
	return f.b.Type(spec)
}

// missing is a value whose name resolves to nothing: an opaque value naming it, with its unresolved record.
func (f *fn) missing(n ast.Node, name, pkg string, r model.Reason, row uint16) model.ValIx {
	sym := f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: f.t.u.packageID(pkg), Name: name})
	v := f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(row), Kind: model.OpaqueValue, Reason: r, Open: model.LayerValue,
		Site: f.site(n), Sym: sym, Type: f.typ(nil)}, f.assumedProv(pkg))
	full := name
	if pkg != "" {
		full = pkg + "." + name
	}
	f.b.Unresolved(model.UnresolvedPackage, full, r, f.site(n), sym, v)
	f.row(row)
	return v
}

// nilDeref is the NilDeref mark of an access through p of type t, unless p is known not to be nil.
func (f *fn) nilDeref(p model.ValIx, t types.Type) model.MayPanic {
	if t == nil {
		return 0
	}
	if _, ok := under(t).(*types.Pointer); !ok {
		return 0
	}
	if f.nonNil(p) {
		return 0
	}
	return model.PanicNilDeref
}

// nonNil reports whether a value is an address or a fresh object (never nil).
func (f *fn) nonNil(v model.ValIx) bool {
	if v == model.NoOp {
		return false
	}
	k, sub := f.b.Ops().KindOf(v)
	if k == model.OpAddrLocal || k == model.OpAddrGlobal || k == model.OpAddrField || k == model.OpAddrElem {
		return true
	}
	s := model.ObjectForm(sub)
	return k == model.OpConstructObject && (s == model.ObjectPointer || s == model.ObjectNew)
}

func (f *fn) unary(x *ast.UnaryExpr) model.ValIx {
	f.row(rE24)
	t := f.t.info.TypeOf(x)
	switch x.Op {
	case token.AND:
		if cl, ok := unparen(x.X).(*ast.CompositeLit); ok {
			return f.composite(cl, true)
		}
		return f.addr(x.X, false)
	case token.ARROW:
		ch := f.expr(x.X)
		return f.b.Ops().ChanRecv(f.head(x, t), model.RecvPlain, ch)
	}
	v := f.expr(x.X)
	k := map[token.Token]model.OperatorKind{token.SUB: model.OperatorNeg, token.NOT: model.OperatorNot,
		token.XOR: model.OperatorBitNot, token.ADD: model.OperatorPlus}[x.Op]
	if k == model.OperatorInvalid {
		f.fail("unary operator %v has no translation", x.Op)
		return model.NoOp
	}
	return f.b.Ops().Operator(f.head(x, t), k, v, model.NoOp)
}

var binaryOps = map[token.Token]model.OperatorKind{token.ADD: model.OperatorAdd, token.SUB: model.OperatorSub,
	token.MUL: model.OperatorMul, token.QUO: model.OperatorQuo, token.REM: model.OperatorRem, token.AND: model.OperatorAnd,
	token.OR: model.OperatorOr, token.XOR: model.OperatorXor, token.SHL: model.OperatorShl, token.SHR: model.OperatorShr,
	token.AND_NOT: model.OperatorAndNot, token.EQL: model.OperatorEq, token.NEQ: model.OperatorNe, token.LSS: model.OperatorLt,
	token.LEQ: model.OperatorLe, token.GTR: model.OperatorGt, token.GEQ: model.OperatorGe}

func isConst(info *types.Info, e ast.Expr) bool {
	tv, ok := info.Types[unparen(e)]
	return ok && tv.Value != nil
}

func basicInfo(t types.Type) types.BasicInfo {
	if t == nil {
		return 0
	}
	if b, ok := under(t).(*types.Basic); ok {
		return b.Info()
	}
	return 0
}

func (f *fn) binary(x *ast.BinaryExpr) model.ValIx {
	t := f.t.info.TypeOf(x)
	if x.Op == token.LAND || x.Op == token.LOR {
		f.row(rE26)
		return f.b.ShortCircuit(x.Op == token.LAND, f.head(x, t), func() model.ValIx { return f.expr(x.X) },
			func() model.ValIx { return f.expr(x.Y) })
	}
	f.row(rE25)
	k := binaryOps[x.Op]
	tx, ty := f.t.info.TypeOf(x.X), f.t.info.TypeOf(x.Y)
	var a, b model.ValIx
	if x.Op == token.EQL || x.Op == token.NEQ {
		switch {
		case f.isNil(x.X):
			a, b = f.exprTo(x.X, ty), f.expr(x.Y)
		case f.isNil(x.Y):
			a = f.expr(x.X)
			b = f.exprTo(x.Y, tx)
		default:
			a = f.expr(x.X)
			if boxes(ty, tx) {
				b = f.exprTo(x.Y, tx)
			} else {
				b = f.expr(x.Y)
				if boxes(tx, ty) {
					a = f.convertTo(x.X, a, tx, ty)
				}
			}
		}
	} else {
		a, b = f.expr(x.X), f.expr(x.Y)
	}
	h := f.head(x, t)
	h.Panics = f.operatorPanics(k, t, ty, x.Y)
	return f.b.Ops().Operator(h, k, a, b)
}

// operatorPanics are the implicit panics of a binary operator: integer division by a non-constant divisor, a
// shift by a signed non-constant count (A13).
func (f *fn) operatorPanics(k model.OperatorKind, t, ty types.Type, y ast.Expr) model.MayPanic {
	if (k == model.OperatorQuo || k == model.OperatorRem) && basicInfo(t)&types.IsInteger != 0 && !isConst(f.t.info, y) {
		return model.PanicDivideByZero
	}
	if bi := basicInfo(ty); (k == model.OperatorShl || k == model.OperatorShr) && bi&types.IsInteger != 0 &&
		bi&types.IsUnsigned == 0 && !isConst(f.t.info, y) {
		return model.PanicNegativeShift
	}
	return 0
}
