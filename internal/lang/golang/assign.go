package golang

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// lvalKind is what an assignment target is.
type lvalKind uint8

const (
	lvBlank  lvalKind = iota + 1 // _
	lvLocal                      // a local variable (define or assign)
	lvGlobal                     // a package variable
	lvField                      // base.field
	lvIndex                      // base[index] of a slice or array
	lvMap                        // base[key] of a map
	lvDeref                      // *base
	lvOpaque                     // a package variable nothing resolves
)

// lval is an assignment target with its operands evaluated.
type lval struct {
	kind   lvalKind
	n      ast.Expr
	typ    types.Type
	local  model.LocalIx
	obj    types.Object // the variable a define declares
	define bool
	sym    model.SymIx // global or field
	base   model.ValIx
	index  model.ValIx
	panics model.MayPanic
	// untyped: lvIndex of a base whose type is not known (a missing dependency): its panics are those an index may
	// raise, and the write is Open for ReasonMissingType
	untyped bool
	reason  model.Reason // lvOpaque: why it is unresolved
	pkg     string       // lvOpaque: the package path
	member  string       // lvOpaque: the variable's name
}

// target evaluates the operands of an assignment target (Go spec: the operands of index expressions and pointer
// indirections on the left are evaluated first).
func (f *fn) target(e ast.Expr, define bool) lval {
	e = unparen(e)
	lv := lval{n: e, typ: f.t.info.TypeOf(e)}
	switch x := e.(type) {
	case *ast.Ident:
		if x.Name == "_" {
			lv.kind = lvBlank
			return lv
		}
		if obj := f.t.info.Defs[x]; obj != nil && define {
			lv.kind, lv.obj, lv.define, lv.typ = lvLocal, obj, true, obj.Type()
			return lv
		}
		obj := f.t.info.Uses[x]
		v, ok := obj.(*types.Var)
		if !ok {
			// a name the program does not declare as a variable (a type error): an opaque store naming it
			lv.kind, lv.typ, lv.reason, lv.member = lvOpaque, nil, model.ReasonTypeCheckError, x.Name
			lv.sym = f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: x.Name})
			return lv
		}
		lv.typ = v.Type()
		if !f.isLocalVar(v) {
			lv.kind, lv.sym = lvGlobal, f.b.Sym(f.t.objSym(v))
			return lv
		}
		l, ok := f.local(v)
		if !ok {
			f.fail("local %s has no slot", v.Name())
			return lv
		}
		lv.kind, lv.local = lvLocal, l
		return lv
	case *ast.SelectorExpr:
		sel, ok := f.t.info.Selections[x]
		if !ok || sel.Kind() != types.FieldVal {
			if obj, ok := f.t.info.Uses[x.Sel].(*types.Var); ok {
				lv.kind, lv.sym = lvGlobal, f.b.Sym(f.t.objSym(obj))
				return lv
			}
			if path, ok := f.pkgOf(x.X); ok {
				// a variable of a package nothing resolves (or the cgo package)
				r := model.ReasonMissingDependency
				if path == "C" {
					r = model.ReasonForeignCode
				}
				lv.kind, lv.typ, lv.reason = lvOpaque, nil, r
				lv.sym = f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: f.t.u.packageID(path), Name: x.Sel.Name})
				lv.pkg, lv.member = path, x.Sel.Name
				return lv
			}
			// a member of a value whose type is unknown (or that the program does not declare: a type error)
			lv.kind, lv.base, lv.typ = lvField, f.expr(x.X), nil
			lv.sym = f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: x.Sel.Name})
			lv.panics = f.nilDeref(lv.base, f.t.info.TypeOf(x.X))
			return lv
		}
		idx := sel.Index()
		steps := idx[:len(idx)-1]
		base, bt := f.walk(x, x.X, steps, !isPointer(f.typeAfter(x.X, steps)))
		fld, owner := fieldOf(bt, idx[len(idx)-1])
		lv.kind, lv.base, lv.typ = lvField, base, fld.Type()
		lv.sym = f.b.Sym(f.t.fieldSym(fld, owner))
		lv.panics = f.nilDeref(base, bt)
		return lv
	case *ast.IndexExpr:
		bt := f.t.info.TypeOf(x.X)
		el, _ := deref(bt)
		if m, ok := under(el).(*types.Map); ok {
			lv.kind, lv.base = lvMap, f.expr(x.X)
			lv.index = f.exprTo(x.Index, m.Key())
			lv.panics = model.PanicNilMapWrite
			return lv
		}
		if isArray(bt) {
			lv.base, bt = f.addr(x.X, true), types.NewPointer(bt)
		} else {
			lv.base = f.expr(x.X)
		}
		lv.kind = lvIndex
		lv.index = f.exprTo(x.Index, types.Typ[types.Int])
		if unknown(bt) {
			lv.untyped, lv.panics = true, untypedIndexPanics
			return lv
		}
		lv.panics = f.indexPanics(lv.base, bt, x.Index)
		return lv
	case *ast.StarExpr:
		lv.kind, lv.base = lvDeref, f.expr(x.X)
		lv.panics = f.nilDeref(lv.base, f.t.info.TypeOf(x.X))
		return lv
	}
	f.fail("assignment target %T has no translation", e)
	return lv
}

// read reads the current value of a target (compound assignment, ++).
func (f *fn) read(lv lval) model.ValIx {
	h := f.head(lv.n, lv.typ)
	switch lv.kind {
	case lvLocal:
		return f.b.Ops().Use(f.useHead(lv.n, lv.local, lv.typ), lv.local)
	case lvGlobal:
		return f.b.Ops().GlobalRead(h, lv.sym)
	case lvField:
		h.Panics = lv.panics
		return f.b.Ops().FieldRead(h, lv.base, lv.sym)
	case lvIndex:
		h.Panics = lv.panics
		return f.b.Ops().ElemRead(h, model.ElemIndex, lv.base, lv.index)
	case lvMap:
		return f.b.Ops().ElemRead(h, model.ElemMapIndex, lv.base, lv.index)
	case lvDeref:
		h.Panics = lv.panics
		return f.b.Ops().Load(h, lv.base)
	case lvOpaque:
		if lv.pkg == "" {
			return f.missing(lv.n, lv.member, "", lv.reason, rE01)
		}
		return f.missing(lv.n, lv.member, lv.pkg, lv.reason, rE11)
	case lvBlank:
	}
	f.fail("reading a blank target")
	return model.NoOp
}

// store writes v to a target. A store to the blank identifier writes nothing; its value is discarded by name (a
// Discards row: model.DeclaredDiscardsStated).
func (f *fn) store(lv lval, v model.ValIx) {
	if lv.kind == lvBlank {
		f.b.Ops().AddDiscard(v)
		return
	}
	sem, p := f.semantics(lv.typ)
	h := model.OpHead{Site: f.site(lv.n), Prov: p, Type: model.NoType, Panics: lv.panics}
	switch lv.kind {
	case lvBlank:
	case lvLocal:
		if lv.define {
			l := f.declare(lv.obj, model.LocalVar, lv.n)
			f.inheritTag(l, v)
			f.b.Ops().Define(h, sem, l, v)
			return
		}
		f.inheritTag(lv.local, v)
		f.b.Ops().Assign(h, sem, lv.local, v)
	case lvGlobal:
		f.b.Ops().GlobalWrite(h, sem, lv.sym, v)
	case lvField:
		if lv.typ == nil {
			h.Prov = syntaxOpen
		}
		f.b.Ops().FieldWrite(h, sem, lv.base, lv.sym, v)
	case lvIndex:
		if lv.untyped {
			h.Prov = untypedProv
		}
		f.b.Ops().ElemWrite(h, model.StoreIndex, lv.base, lv.index, v)
	case lvMap:
		f.b.Ops().ElemWrite(h, model.StoreMap, lv.base, lv.index, v)
	case lvDeref:
		f.b.Ops().Store(h, sem, lv.base, v)
	case lvOpaque:
		row := rE11
		if lv.pkg == "" {
			row = rE01
		}
		f.row(row)
		op := f.b.OpaqueStmt(translate.OpaqueSpec{Row: rowByNo(row), Kind: model.OpaqueValue, Reason: lv.reason,
			Open: model.LayerValue, Site: f.site(lv.n), Sym: lv.sym}, f.assumedProv(lv.pkg), v)
		name := lv.member
		if lv.pkg != "" {
			name = lv.pkg + "." + lv.member
		}
		f.b.Unresolved(model.UnresolvedPackage, name, lv.reason, f.site(lv.n), lv.sym, op)
	}
}

// inheritTag carries the unresolved module a value comes from to the local it is stored in (report attribution).
func (f *fn) inheritTag(l model.LocalIx, v model.ValIx) {
	if m, ok := f.vtags[v]; ok {
		f.tags[l] = m
	}
}

var compound = map[token.Token]token.Token{token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB,
	token.MUL_ASSIGN: token.MUL, token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM, token.AND_ASSIGN: token.AND,
	token.OR_ASSIGN: token.OR, token.XOR_ASSIGN: token.XOR, token.SHL_ASSIGN: token.SHL, token.SHR_ASSIGN: token.SHR,
	token.AND_NOT_ASSIGN: token.AND_NOT}

// assign translates =, := and op=: the targets' operands, then the right side, then the stores left to right.
func (f *fn) assign(a *ast.AssignStmt) {
	if op, ok := compound[a.Tok]; ok {
		f.row(rS09)
		lv := f.target(a.Lhs[0], false)
		cur := f.read(lv)
		rhs := f.expr(a.Rhs[0])
		k := binaryOps[op]
		h := f.head(a, lv.typ)
		h.Panics = f.operatorPanics(k, lv.typ, f.t.info.TypeOf(a.Rhs[0]), a.Rhs[0])
		f.store(lv, f.b.Ops().Operator(h, k, cur, rhs))
		return
	}
	define := a.Tok == token.DEFINE
	if define {
		f.row(rS07)
	} else {
		f.row(rS08)
	}
	lvs := make([]lval, len(a.Lhs))
	for i, l := range a.Lhs {
		lvs[i] = f.target(l, define)
	}
	var vals []model.ValIx
	if len(a.Rhs) == 1 && len(a.Lhs) > 1 {
		f.row(rS10)
		vals = f.tupleTo(a.Rhs[0], lvs)
	} else {
		if len(a.Lhs) > 1 {
			f.row(rS10)
		}
		for i, r := range a.Rhs {
			vals = append(vals, f.exprTo(r, targetType(lvs[i])))
		}
	}
	for i, lv := range lvs {
		f.store(lv, vals[i])
	}
}

func targetType(lv lval) types.Type {
	if lv.kind == lvBlank {
		return nil
	}
	return lv.typ
}

// tupleTo evaluates a multi-value right side and converts each slot to its target.
func (f *fn) tupleTo(e ast.Expr, lvs []lval) []model.ValIx {
	vals, ts := f.multi(e, len(lvs))
	for i := range vals {
		vals[i] = f.convertTo(e, vals[i], ts[i], targetType(lvs[i]))
	}
	return vals
}

// incDec translates x++ and x--: read, add or subtract one, write the same target once.
func (f *fn) incDec(s *ast.IncDecStmt) {
	f.row(rS06)
	lv := f.target(s.X, false)
	cur := f.read(lv)
	one := f.b.Ops().Literal(f.head(s, lv.typ), f.oneOf(lv.typ), model.NoSym)
	k := model.OperatorAdd
	if s.Tok == token.DEC {
		k = model.OperatorSub
	}
	f.store(lv, f.b.Ops().Operator(f.head(s, lv.typ), k, cur, one))
}

// oneOf is the constant 1 of type t.
func (f *fn) oneOf(t types.Type) model.LitIx {
	k, bits, text := litOf(constant.MakeInt64(1), t)
	return f.b.Lit(k, bits, text)
}

// multi evaluates an expression yielding n values: a call, or a comma-ok form (map index, type assertion,
// receive) yielding the value and whether it is present. It returns each slot and its type.
func (f *fn) multi(e ast.Expr, n int) ([]model.ValIx, []types.Type) {
	e = unparen(e)
	var v model.ValIx
	var slots []types.Type
	okTuple := func(t types.Type) types.Type {
		slots = []types.Type{t, types.Typ[types.Bool]}
		return okTupleType(t)
	}
	switch x := e.(type) {
	case *ast.IndexExpr:
		if m, ok := under(f.t.info.TypeOf(x.X)).(*types.Map); ok {
			f.row(rE13)
			base := f.expr(x.X)
			k := f.exprTo(x.Index, m.Key())
			v = f.b.Ops().ElemRead(f.head(x, okTuple(m.Elem())), model.ElemMapIndexOk, base, k)
		}
	case *ast.TypeAssertExpr:
		f.row(rE16)
		at := f.t.info.TypeOf(x.Type)
		base := f.expr(x.X)
		v = f.b.Ops().TypeAssert(f.head(x, okTuple(at)), model.AssertCommaOk, base, f.typ(at))
	case *ast.UnaryExpr:
		if x.Op == token.ARROW {
			f.row(rE24)
			ch := f.expr(x.X)
			v = f.b.Ops().ChanRecv(f.head(x, okTuple(chanElem(f.t.info.TypeOf(x.X)))), model.RecvCommaOk, ch)
		}
	}
	if slots == nil {
		v = f.expr(e)
		if tup, ok := f.t.info.TypeOf(e).(*types.Tuple); ok {
			for i := 0; i < tup.Len(); i++ {
				slots = append(slots, tup.At(i).Type())
			}
		}
	}
	out := make([]model.ValIx, n)
	ts := make([]types.Type, n)
	for i := 0; i < n; i++ {
		if i < len(slots) {
			ts[i] = slots[i]
		}
		out[i] = f.b.Ops().Extract(f.head(e, ts[i]), v, uint32(i))
	}
	return out, ts
}

// okTupleType is the (value, present) result of a comma-ok form.
func okTupleType(t types.Type) *types.Tuple {
	return types.NewTuple(types.NewVar(0, nil, "", t), types.NewVar(0, nil, "", types.Typ[types.Bool]))
}
