package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

func deref(t types.Type) (types.Type, bool) {
	if p, ok := under(t).(*types.Pointer); ok {
		return p.Elem(), true
	}
	return t, false
}

func isPointer(t types.Type) bool {
	_, ok := deref(t)
	return ok
}

// fieldOf is field i of the struct t (through a pointer).
func fieldOf(t types.Type, i int) (*types.Var, types.Type) {
	base, _ := deref(t)
	st, ok := under(base).(*types.Struct)
	if !ok || i >= st.NumFields() {
		return nil, base
	}
	return st.Field(i), base
}

// fieldRead reads field i of v (of type t), through a pointer when t is one.
func (f *fn) fieldRead(n ast.Node, v model.ValIx, t types.Type, i int, implicit bool) (model.ValIx, types.Type) {
	fld, owner := fieldOf(t, i)
	if fld == nil {
		f.fail("%s: field %d of %v", f.t.fset.Position(n.Pos()), i, t)
		return model.NoOp, nil
	}
	h := f.head(n, fld.Type())
	h.Panics = f.nilDeref(v, t)
	if implicit {
		h.Flags |= model.OpImplicit
	}
	return f.b.Ops().FieldRead(h, v, f.b.Sym(f.t.fieldSym(fld, owner))), fld.Type()
}

// addrField takes the address of field i of the struct p points to.
func (f *fn) addrField(n ast.Node, p model.ValIx, t types.Type, i int, implicit bool) (model.ValIx, types.Type) {
	fld, owner := fieldOf(t, i)
	if fld == nil {
		f.fail("%s: field %d of %v", f.t.fset.Position(n.Pos()), i, t)
		return model.NoOp, nil
	}
	pt := types.NewPointer(fld.Type())
	h := f.head(n, pt)
	h.Panics = f.nilDeref(p, t)
	if implicit {
		h.Flags |= model.OpImplicit
	}
	return f.b.Ops().AddrField(h, p, f.b.Sym(f.t.fieldSym(fld, owner))), pt
}

// walk follows the embedded fields steps of a selection from x: reads, or (addr) addresses after the last pointer
// on the way, so the result can be written or have its address taken. It returns the value and its type.
func (f *fn) walk(n ast.Node, x ast.Expr, steps []int, addr bool) (model.ValIx, types.Type) {
	t := f.t.info.TypeOf(x)
	if !addr {
		v := f.expr(x)
		for _, i := range steps {
			v, t = f.fieldRead(n, v, t, i, true)
		}
		return v, t
	}
	// the last pointer on the path: everything after it is reached by address
	path := []types.Type{t}
	cur := t
	for _, i := range steps {
		fld, _ := fieldOf(cur, i)
		if fld == nil {
			f.fail("%s: embedded step %d of %v", f.t.fset.Position(n.Pos()), i, cur)
			return model.NoOp, nil
		}
		cur = fld.Type()
		path = append(path, cur)
	}
	last := -1
	for k, tt := range path {
		if isPointer(tt) {
			last = k
		}
	}
	var v model.ValIx
	if last < 0 {
		v, t = f.addr(x, true), types.NewPointer(t)
	} else {
		v = f.expr(x)
		for k := 0; k < last; k++ {
			v, t = f.fieldRead(n, v, t, steps[k], true)
		}
	}
	start := last
	if start < 0 {
		start = 0
	}
	for k := start; k < len(steps); k++ {
		v, t = f.addrField(n, v, t, steps[k], true)
	}
	return v, t
}

// typeAfter is the type reached from x through the embedded-field steps.
func (f *fn) typeAfter(x ast.Expr, steps []int) types.Type {
	t := f.t.info.TypeOf(x)
	for _, i := range steps {
		fld, _ := fieldOf(t, i)
		if fld == nil {
			return t
		}
		t = fld.Type()
	}
	return t
}

// selector translates x.Sel in a value context.
func (f *fn) selector(e *ast.SelectorExpr) model.ValIx {
	if sel, ok := f.t.info.Selections[e]; ok {
		switch sel.Kind() {
		case types.FieldVal:
			f.row(rE10)
			idx := sel.Index()
			v, t := f.walk(e, e.X, idx[:len(idx)-1], false)
			v, _ = f.fieldRead(e, v, t, idx[len(idx)-1], false)
			return v
		case types.MethodVal:
			f.row(rE12)
			m := sel.Obj().(*types.Func)
			recv := f.receiver(e, sel)
			h := f.refHead(e, sel.Type())
			if types.IsInterface(sel.Recv()) {
				h.Panics = model.PanicNilDeref
			}
			return f.b.Ops().FuncRef(h, model.FuncRefMethodValue, f.b.Sym(f.t.objSym(m.Origin())), recv)
		case types.MethodExpr:
			f.row(rE12)
			m := sel.Obj().(*types.Func)
			return f.b.Ops().FuncRef(f.refHead(e, sel.Type()), model.FuncRefMethodExpr, f.b.Sym(f.t.objSym(m.Origin())), model.NoOp)
		}
	}
	if path, ok := f.pkgOf(e.X); ok {
		obj := f.t.info.Uses[e.Sel]
		switch o := obj.(type) {
		case *types.Var:
			f.row(rE11)
			return f.b.Ops().GlobalRead(f.head(e, o.Type()), f.b.Sym(f.t.objSym(o)))
		case *types.Func:
			f.row(rE11)
			return f.funcRef(e.Sel, o)
		}
		v := f.missing(e, e.Sel.Name, path, f.missingReason(path), rE11)
		f.vtags[v] = f.module(path)
		return v
	}
	// a member of a value whose type is unknown
	base := f.expr(e.X)
	sym := f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: e.Sel.Name})
	v := f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rE10), Kind: model.OpaqueValue, Reason: f.memberReason(e.X),
		Open: model.LayerValue, Site: f.site(e), Sym: sym, Type: f.typ(nil)}, syntaxOpen, base)
	f.b.Unresolved(model.UnresolvedMember, "."+e.Sel.Name, f.memberReason(e.X), f.site(e), sym, v)
	f.row(rE10)
	if m, ok := f.vtags[base]; ok {
		f.vtags[v] = m
	}
	return v
}

// missingReason is why a name of the package at path is missing: cgo code (C), the build mode (the package's cgo
// files are excluded under this configuration), or a missing dependency.
func (f *fn) missingReason(path string) model.Reason {
	if path == "C" {
		return model.ReasonForeignCode
	}
	for _, r := range f.t.u.imports {
		if r.Path == path && r.Reason == model.ReasonBuildModeDependent {
			return model.ReasonBuildModeDependent
		}
	}
	if f.t.generates {
		// a file of the package has a generate directive: the missing package may be what the generator produces
		return model.ReasonGeneratedCodeAbsent
	}
	return model.ReasonMissingDependency
}

// memberReason is why a member of x is unknown: its type is missing, or the program does not type-check there.
func (f *fn) memberReason(x ast.Expr) model.Reason {
	if unknown(f.t.info.TypeOf(x)) {
		return model.ReasonMissingType
	}
	return model.ReasonTypeCheckError
}

// pkgOf reports whether x names an imported package, with its path.
func (f *fn) pkgOf(x ast.Expr) (path string, ok bool) { return f.t.pkgIn(f.file, x) }

// pkgIn is pkgOf for an expression of file.
func (t *unitTrans) pkgIn(file *ast.File, x ast.Expr) (path string, ok bool) {
	id, ok := unparen(x).(*ast.Ident)
	if !ok {
		return "", false
	}
	if pn, ok := t.info.Uses[id].(*types.PkgName); ok {
		return pn.Imported().Path(), true
	}
	if t.info.Uses[id] != nil || t.info.Defs[id] != nil {
		return "", false
	}
	return t.unresolvedImport(file, id.Name)
}

// module is the module an unresolved import path belongs to (report attribution).
func (f *fn) module(path string) string {
	if path == "C" {
		return "C"
	}
	return f.t.modules(path)
}

// receiver evaluates the receiver of a method selection, with the implicit steps the language takes: embedded
// fields, the address of an addressable value for a pointer method, a dereference for a value method through a
// pointer.
func (f *fn) receiver(e *ast.SelectorExpr, sel *types.Selection) model.ValIx {
	m := sel.Obj().(*types.Func)
	idx := sel.Index()
	steps := idx[:len(idx)-1]
	wantPtr := false
	if r := m.Signature().Recv(); r != nil && !types.IsInterface(r.Type()) {
		wantPtr = isPointer(r.Type())
	}
	if wantPtr {
		v, _ := f.walk(e, e.X, steps, !isPointer(f.typeAfter(e.X, steps)))
		return v
	}
	v, t := f.walk(e, e.X, steps, false)
	if r := m.Signature().Recv(); r != nil && !types.IsInterface(r.Type()) && isPointer(t) {
		el, _ := deref(t)
		h := f.head(e.X, el)
		h.Flags |= model.OpImplicit
		h.Panics = f.nilDeref(v, t)
		v = f.b.Ops().Load(h, v)
	}
	return v
}

// addr takes the address of an addressable expression; implicit marks an address the language takes (a pointer
// method on a value, a store into a struct or array variable) rather than an & in the source. Inner steps of a
// written & are implicit.
func (f *fn) addr(e ast.Expr, implicit bool) model.ValIx {
	e = unparen(e)
	flag := func(h model.OpHead) model.OpHead {
		if implicit {
			h.Flags |= model.OpImplicit
		}
		return h
	}
	pt := types.NewPointer(f.t.info.TypeOf(e))
	switch x := e.(type) {
	case *ast.Ident:
		obj := f.t.info.Uses[x]
		if obj == nil {
			obj = f.t.info.Defs[x]
		}
		if v, ok := obj.(*types.Var); ok {
			if f.isLocalVar(v) {
				l, ok := f.local(v)
				if !ok {
					f.fail("local %s has no slot", v.Name())
					return model.NoOp
				}
				f.b.Mark(l, model.LocalAddressTaken)
				return f.b.Ops().AddrLocal(flag(f.head(x, pt)), l)
			}
			return f.b.Ops().AddrGlobal(flag(f.head(x, pt)), f.b.Sym(f.t.objSym(v)))
		}
	case *ast.SelectorExpr:
		if sel, ok := f.t.info.Selections[x]; ok && sel.Kind() == types.FieldVal {
			idx := sel.Index()
			steps := idx[:len(idx)-1]
			base, bt := f.walk(x, x.X, steps, !isPointer(f.typeAfter(x.X, steps)))
			v, _ := f.addrField(x, base, bt, idx[len(idx)-1], implicit)
			return v
		}
		if obj, ok := f.t.info.Uses[x.Sel].(*types.Var); ok {
			return f.b.Ops().AddrGlobal(flag(f.head(x, pt)), f.b.Sym(f.t.objSym(obj)))
		}
	case *ast.IndexExpr:
		bt := f.t.info.TypeOf(x.X)
		var base model.ValIx
		if _, ok := under(bt).(*types.Array); ok {
			base = f.addr(x.X, true)
			bt = types.NewPointer(bt)
		} else {
			base = f.expr(x.X)
		}
		i := f.exprTo(x.Index, types.Typ[types.Int])
		h := flag(f.head(x, pt))
		h.Panics = f.indexPanics(base, bt, x.Index)
		return f.b.Ops().AddrElem(h, base, i)
	case *ast.StarExpr:
		return f.expr(x.X)
	case *ast.CompositeLit:
		return f.composite(x, true)
	}
	return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rE24), Kind: model.OpaqueValue, Reason: model.ReasonTypeCheckError,
		Open: model.LayerValue, Site: f.site(e), Sym: model.NoSym, Type: f.typ(pt)}, syntaxOpen, f.expr(e))
}

// An index of a value whose type is not known (its package is a missing dependency) may be of a slice, an array, a
// string, a pointer to an array or a map: it may raise what any of them raises, and its provenance says the type
// is missing, so a population of index panics includes it as resting on an unknown type (never leaves it out).
var (
	untypedIndexPanics = model.PanicNilDeref | model.PanicIndexRange
	untypedProv        = model.ProvOpen(model.BasisTyped, model.ReasonMissingType)
)

// indexPanics are the implicit panics of indexing a value of type t: out of range unless an array with a constant
// index, through a pointer to an array a nil dereference, a map never.
func (f *fn) indexPanics(base model.ValIx, t types.Type, index ast.Expr) model.MayPanic {
	var p model.MayPanic
	el, ptr := deref(t)
	if ptr {
		p |= f.nilDeref(base, t)
	}
	switch under(el).(type) {
	case *types.Map:
		return p
	case *types.Array:
		if isConst(f.t.info, index) {
			return p
		}
	}
	return p | model.PanicIndexRange
}
