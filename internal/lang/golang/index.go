package golang

import (
	"go/ast"
	"go/constant"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// nameIdent is the identifier a function reference spells (f, pkg.F).
func nameIdent(e ast.Expr) *ast.Ident {
	switch x := unparen(e).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	}
	return nil
}

// index translates x[i] (an element read) or f[T] (an instantiation).
func (f *fn) index(e ast.Expr, indices []ast.Expr) model.ValIx {
	var x ast.Expr
	switch ix := e.(type) {
	case *ast.IndexExpr:
		x = ix.X
	case *ast.IndexListExpr:
		x = ix.X
	}
	if id := nameIdent(x); id != nil {
		if fn, ok := f.t.info.Uses[id].(*types.Func); ok && fn.Signature().TypeParams().Len() > 0 {
			f.row(rE14)
			return f.funcRef(id, fn)
		}
	}
	if f.instantiation(indices) {
		// an instantiation of a function the type checker does not know (its package is a missing dependency):
		// its value is the function x names, with type arguments; x's own translation says why it is unknown
		f.row(rE14)
		return f.expr(x)
	}
	if len(indices) != 1 {
		f.fail("index list on a value")
		return model.NoOp
	}
	f.row(rE13)
	bt := f.t.info.TypeOf(x)
	if unknown(bt) {
		base := f.expr(x)
		i := f.expr(indices[0])
		h := f.head(e, nil)
		h.Prov, h.Panics = untypedProv, untypedIndexPanics
		return f.b.Ops().ElemRead(h, model.ElemIndex, base, i)
	}
	base := f.expr(x)
	el, _ := deref(bt)
	t := f.t.info.TypeOf(e)
	switch u := under(el).(type) {
	case *types.Map:
		k := f.exprTo(indices[0], u.Key())
		return f.b.Ops().ElemRead(f.head(e, t), model.ElemMapIndex, base, k)
	case *types.Basic:
		i := f.exprTo(indices[0], types.Typ[types.Int])
		h := f.head(e, t)
		h.Panics = model.PanicIndexRange
		return f.b.Ops().ElemRead(h, model.ElemStringIndex, base, i)
	}
	i := f.exprTo(indices[0], types.Typ[types.Int])
	h := f.head(e, t)
	h.Panics = f.indexPanics(base, bt, indices[0])
	return f.b.Ops().ElemRead(h, model.ElemIndex, base, i)
}

// slice translates x[lo:hi] and x[lo:hi:max]; slicing an array value slices the array variable in place.
func (f *fn) slice(e *ast.SliceExpr) model.ValIx {
	f.row(rE15)
	bt := f.t.info.TypeOf(e.X)
	var base model.ValIx
	if _, ok := under(bt).(*types.Array); ok {
		base, bt = f.addr(e.X, true), types.NewPointer(bt)
	} else {
		base = f.expr(e.X)
	}
	opt := func(x ast.Expr) model.ValIx {
		if x == nil {
			return model.NoOp
		}
		return f.exprTo(x, types.Typ[types.Int])
	}
	lo, hi := opt(e.Low), opt(e.High)
	h := f.head(e, f.t.info.TypeOf(e))
	h.Panics = f.nilDeref(base, bt)
	allConst := (e.Low == nil || isConst(f.t.info, e.Low)) && (e.High == nil || isConst(f.t.info, e.High)) &&
		(e.Max == nil || isConst(f.t.info, e.Max))
	if el, ptr := deref(bt); !ptr || !allConst || !isArray(el) {
		h.Panics |= model.PanicSliceRange
	}
	if e.Slice3 {
		return f.b.Ops().Slice(h, model.SliceFull, base, lo, hi, opt(e.Max))
	}
	return f.b.Ops().Slice(h, model.SliceSimple, base, lo, hi)
}

func isArray(t types.Type) bool {
	_, ok := under(t).(*types.Array)
	return ok
}

// intLit is a constant int index (composite literal positions).
func (f *fn) intLit(n ast.Node, i int64) model.ValIx {
	return f.b.Ops().Literal(f.head(n, types.Typ[types.Int]), f.b.Lit(model.LitInt, uint64(i), constant.MakeInt64(i).ExactString()), model.NoSym)
}

// composite translates a composite literal: a fresh object or collection, then a write per element in source
// order. ptr is &T{...} (or an elided element of pointer type).
func (f *fn) composite(e *ast.CompositeLit, ptr bool) model.ValIx {
	t := f.t.info.TypeOf(e)
	if el, ok := deref(t); ok && !isInvalid(el) {
		t, ptr = el, true
	}
	ht := t
	if ptr {
		ht = types.NewPointer(t)
	}
	if isInvalid(t) {
		return f.unresolvedComposite(e, ptr)
	}
	form := model.ObjectValue
	if ptr {
		form = model.ObjectPointer
	}
	switch u := under(t).(type) {
	case *types.Struct:
		f.row(rE07)
		head := f.head(e, ht)
		fields := make([]int, len(e.Elts)) // the field each element sets; -1 for a key naming no field (a type error)
		set := map[int]bool{}
		for i, el := range e.Elts {
			fields[i] = i
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				fields[i] = fieldIndex(u, kv.Key)
			}
			if fields[i] >= 0 && fields[i] < u.NumFields() {
				set[fields[i]] = true
			}
		}
		if len(set) == u.NumFields() && u.NumFields() > 0 {
			head.Flags |= model.OpAllSet // every field has its element
		}
		obj := f.b.Ops().ConstructObject(head, form)
		for i, el := range e.Elts {
			if f.overBudget(el) {
				break
			}
			fi, val := fields[i], el
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				val = kv.Value
			}
			if fi < 0 || fi >= u.NumFields() {
				f.unknownField(el, obj, f.expr(val))
				continue
			}
			fld := u.Field(fi)
			v := f.exprTo(val, fld.Type())
			sem, p := f.semantics(fld.Type())
			f.b.Ops().FieldWrite(model.OpHead{Site: f.site(el), Prov: p, Type: model.NoType}, sem, obj, f.b.Sym(f.t.fieldSym(fld, t)), v)
		}
		return obj
	case *types.Slice, *types.Array:
		f.row(rE08)
		var elem types.Type
		form := model.CollectionSliceLiteral
		if a, ok := u.(*types.Array); ok {
			elem, form = a.Elem(), model.CollectionArrayLiteral
		} else {
			elem = u.(*types.Slice).Elem()
		}
		coll := f.b.Ops().ConstructCollection(f.head(e, t), form, model.NoOp, model.NoOp)
		next := int64(0)
		for _, el := range e.Elts {
			if f.overBudget(el) {
				break
			}
			val := el
			var idx model.ValIx
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				val = kv.Value
				if c := f.t.info.Types[kv.Key].Value; c != nil {
					next, _ = constant.Int64Val(constant.ToInt(c))
				}
				idx = f.exprTo(kv.Key, types.Typ[types.Int])
			} else {
				idx = f.intLit(el, next)
			}
			next++
			v := f.exprTo(val, elem)
			f.b.Ops().ElemWrite(f.stmtHead(el), model.StoreIndex, coll, idx, v)
		}
		return f.box(e, coll, ptr, ht)
	case *types.Map:
		f.row(rE08)
		coll := f.b.Ops().ConstructCollection(f.head(e, t), model.CollectionMapLiteral, model.NoOp, model.NoOp)
		for _, el := range e.Elts {
			if f.overBudget(el) {
				break
			}
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok { // map[K]V{x}: an element with no key, which only the type checker rejects
				f.b.OpaqueStmt(translate.OpaqueSpec{Row: rowByNo(rE08), Kind: model.OpaqueValue, Reason: model.ReasonTypeCheckError,
					Open: model.LayerValue, Site: f.site(el), Sym: model.NoSym}, syntaxOpen, coll, f.expr(el))
				continue
			}
			k := f.exprTo(kv.Key, u.Key())
			v := f.exprTo(kv.Value, u.Elem())
			f.b.Ops().ElemWrite(f.stmtHead(el), model.StoreMap, coll, k, v)
		}
		return f.box(e, coll, ptr, ht)
	}
	return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rE07), Kind: model.OpaqueValue, Reason: model.ReasonUnsupportedConstruct,
		Open: model.LayerValue, Site: f.site(e), Sym: model.NoSym, Type: f.typ(ht)}, syntaxOpen, f.elems(e)...)
}

// box is &[]T{...}: a fresh pointer to the collection.
func (f *fn) box(e ast.Node, coll model.ValIx, ptr bool, pt types.Type) model.ValIx {
	if !ptr {
		return coll
	}
	p := f.b.Ops().ConstructObject(f.head(e, pt), model.ObjectNew)
	f.b.Ops().Store(f.stmtHead(e), model.AssignReference, p, coll)
	return p
}

func (f *fn) elems(e *ast.CompositeLit) []model.ValIx {
	var out []model.ValIx
	for _, el := range e.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			el = kv.Value
		}
		out = append(out, f.expr(el))
	}
	return out
}

// fieldIndex is the index of the field of st a composite literal key names; -1 when it names none (a type error).
func fieldIndex(st *types.Struct, key ast.Expr) int {
	id, ok := key.(*ast.Ident)
	if !ok {
		return -1
	}
	for i := 0; i < st.NumFields(); i++ {
		if st.Field(i).Name() == id.Name {
			return i
		}
	}
	return -1
}

// unknownField records an element of a struct literal that sets no field of the struct (a key naming none, or an
// element past the last field: a type error the unit records): the element's value v and the object are the
// inputs of an opaque write, with an unresolved record naming the key.
func (f *fn) unknownField(el ast.Expr, obj, v model.ValIx) {
	name := ""
	if kv, ok := el.(*ast.KeyValueExpr); ok {
		if id, ok := kv.Key.(*ast.Ident); ok {
			name = id.Name
		}
	}
	sym := f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: name})
	op := f.b.OpaqueStmt(translate.OpaqueSpec{Row: rowByNo(rE07), Kind: model.OpaqueValue, Reason: model.ReasonTypeCheckError,
		Open: model.LayerValue, Site: f.site(el), Sym: sym}, syntaxOpen, obj, v)
	f.b.Unresolved(model.UnresolvedMember, "."+name, model.ReasonTypeCheckError, f.site(el), sym, op)
}

// unresolvedComposite is a literal of a type nothing resolves: a fresh object of that type named from the
// syntax, with a write per field the literal spells (Open); positional elements are inputs of an opaque record.
func (f *fn) unresolvedComposite(e *ast.CompositeLit, ptr bool) model.ValIx {
	f.row(rE07)
	pkg, name := f.typeName(e.Type)
	t := unresolvedType(f.b, pkg, name)
	form := model.ObjectValue
	if ptr {
		form = model.ObjectPointer
	}
	ht := t
	if ptr {
		ht = f.b.Type(model.TypeSpec{Kind: model.TypePointer, Elem: t, Key: model.NoType, Sym: model.NoSym, Len: -1})
	}
	obj := f.b.Ops().ConstructObject(f.headT(e, ht, typedOpen), form)
	if m := f.typeModule(e.Type); m != "" {
		f.vtags[obj] = m
	}
	var positional []model.ValIx
	for _, el := range e.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		key, isID := ast.Expr(nil), false
		if ok {
			_, isID = kv.Key.(*ast.Ident)
			key = kv.Key
		}
		if ok && !isID {
			// a key that is not a field name (a map or slice literal of an unknown type): key and value are inputs
			positional = append(positional, f.expr(kv.Key), f.expr(kv.Value))
			continue
		}
		if !isID {
			positional = append(positional, f.expr(el))
			continue
		}
		v := f.expr(kv.Value)
		field := f.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: pkg, Name: key.(*ast.Ident).Name, Recv: name})
		f.b.Ops().FieldWrite(model.OpHead{Site: f.site(el), Prov: syntaxOpen, Type: model.NoType}, model.AssignCopy, obj, field, v)
	}
	if len(positional) > 0 {
		f.b.OpaqueStmt(translate.OpaqueSpec{Row: rowByNo(rE07), Kind: model.OpaqueValue, Reason: model.ReasonMissingType,
			Open: model.LayerValue, Site: f.site(e), Sym: model.NoSym}, syntaxOpen, append([]model.ValIx{obj}, positional...)...)
	}
	return obj
}

// typeName is the package identity and name a type expression spells (pkg.T, T, *pkg.T, pkg.T[A]).
func (f *fn) typeName(e ast.Expr) (pkg, name string) {
	switch x := unparen(e).(type) {
	case *ast.SelectorExpr:
		if path, ok := f.pkgOf(x.X); ok {
			return f.t.u.packageID(path), x.Sel.Name
		}
	case *ast.Ident:
		return f.t.u.pkgID, x.Name
	case *ast.StarExpr:
		return f.typeName(x.X)
	case *ast.IndexExpr:
		return f.typeName(x.X)
	case *ast.IndexListExpr:
		return f.typeName(x.X)
	}
	return "", ""
}

// typeModule is the unresolved module a type expression names, if any.
func (f *fn) typeModule(e ast.Expr) string {
	switch x := unparen(e).(type) {
	case *ast.SelectorExpr:
		if path, ok := f.pkgOf(x.X); ok && isInvalid(f.t.info.TypeOf(x)) {
			return f.module(path)
		}
	case *ast.StarExpr:
		return f.typeModule(x.X)
	case *ast.ArrayType:
		return f.typeModule(x.Elt)
	case *ast.MapType:
		return f.typeModule(x.Value)
	case *ast.IndexExpr:
		return f.typeModule(x.X)
	case *ast.IndexListExpr:
		return f.typeModule(x.X)
	case *ast.ChanType:
		return f.typeModule(x.Value)
	}
	return ""
}

// instantiation reports whether an index expression's indices are type arguments: an index list, or an index the
// type checker records as a type (x[T] instantiates x; it reads no element).
func (f *fn) instantiation(indices []ast.Expr) bool {
	if len(indices) > 1 {
		return true
	}
	tv, ok := f.t.info.Types[indices[0]]
	return ok && tv.IsType()
}
