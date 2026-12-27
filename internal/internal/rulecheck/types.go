package main

import (
	"go/ast"
)

// tri is an answer the declarations may not decide: a type of another module, a type parameter, or an expression the
// checker does not resolve is unknown, never assumed either way.
type tri uint8

const (
	unknown tri = iota
	yes
	no
)

// tref is a type expression with the package and file it is written in.
type tref struct {
	p    *pkgSource
	file *fileInfo
	e    ast.Expr
}

// basic are the predeclared types that hold no pointer and cannot be nil.
var basic = map[string]bool{"bool": true, "string": true, "int": true, "int8": true, "int16": true, "int32": true,
	"int64": true, "uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"float32": true, "float64": true, "complex64": true, "complex128": true, "byte": true, "rune": true}

// predeclaredInterface are the predeclared interface types.
var predeclaredInterface = map[string]bool{"error": true, "any": true, "comparable": true}

// named resolves a type name, of this package or of an imported package of the module, to its declaration; ok is
// false when the name is not a declared type the source holds (a predeclared type, a type parameter, another module).
func (t tref) named() (tref, string, bool) {
	switch e := t.e.(type) {
	case *ast.Ident:
		td, ok := t.p.types[e.Name]
		if !ok || td.generic {
			return tref{}, "", false
		}
		return tref{t.p, td.file, td.expr}, t.p.path + "." + e.Name, true
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		if !ok {
			return tref{}, "", false
		}
		q := t.imported(x.Name)
		if q == nil {
			return tref{}, "", false
		}
		td, ok := q.types[e.Sel.Name]
		if !ok || td.generic {
			return tref{}, "", false
		}
		return tref{q, td.file, td.expr}, q.path + "." + e.Sel.Name, true
	}
	return tref{}, "", false
}

// imported is the package a file refers to by name, when it is a package of the module the source holds.
func (t tref) imported(name string) *pkgSource {
	if t.file == nil {
		return nil
	}
	for _, im := range t.file.imports {
		if im.name == "_" || im.name == "." || !t.p.src.readable(im.path) {
			continue
		}
		if im.name != "" && im.name != name {
			continue
		}
		q, err := t.p.src.pkg(im.path)
		if err != nil {
			continue // not loadable here: the name stays unresolved, an unknown
		}
		if im.name == name || q.name == name {
			return q
		}
	}
	return nil
}

// isUnsafePointer reports whether the expression is unsafe.Pointer.
func (t tref) isUnsafePointer() bool {
	s, ok := t.e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Pointer" {
		return false
	}
	x, ok := s.X.(*ast.Ident)
	if !ok || t.file == nil {
		return false
	}
	for _, im := range t.file.imports {
		if im.path == "unsafe" && (im.name == x.Name || im.name == "" && x.Name == "unsafe") {
			return true
		}
	}
	return false
}

// underlying follows named types to the type expression that defines them; ok is false when a name is unresolved.
func (t tref) underlying() (tref, bool) {
	seen := map[string]bool{}
	for {
		switch e := t.e.(type) {
		case *ast.ParenExpr:
			t.e = e.X
			continue
		case *ast.Ident:
			if basic[e.Name] || predeclaredInterface[e.Name] {
				return t, true
			}
		}
		if t.isUnsafePointer() {
			return t, true
		}
		n, key, ok := t.named()
		if !ok {
			switch t.e.(type) {
			case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
				return t, false
			}
			return t, true
		}
		if seen[key] {
			return t, false // a type defined as itself: not a type the compiler accepts
		}
		seen[key] = true
		t = n
	}
}

// pointerLike reports whether a value of the type holds memory a callee can write through: a pointer, slice, map,
// channel, function, interface, or an array or struct holding one.
func (t tref) pointerLike() tri { return t.pointerLikeSeen(map[*ast.StructType]bool{}) }

func (t tref) pointerLikeSeen(seen map[*ast.StructType]bool) tri {
	u, ok := t.underlying()
	if !ok {
		return unknown
	}
	switch e := u.e.(type) {
	case *ast.Ident:
		if basic[e.Name] {
			return no
		}
		return yes // a predeclared interface
	case *ast.StarExpr, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.InterfaceType, *ast.Ellipsis:
		return yes
	case *ast.SelectorExpr:
		return yes // unsafe.Pointer: underlying returns no other selector
	case *ast.ArrayType:
		if e.Len == nil {
			return yes
		}
		return tref{u.p, u.file, e.Elt}.pointerLikeSeen(seen)
	case *ast.StructType:
		if seen[e] {
			return no // a struct reached again through its own fields adds nothing new
		}
		seen[e] = true
		out := no
		for _, f := range e.Fields.List {
			switch (tref{u.p, u.file, f.Type}).pointerLikeSeen(seen) {
			case yes:
				return yes
			case unknown:
				out = unknown
			}
		}
		return out
	}
	return unknown
}

// nilable reports whether a value of the type can be nil.
func (t tref) nilable() tri {
	u, ok := t.underlying()
	if !ok {
		return unknown
	}
	switch e := u.e.(type) {
	case *ast.Ident:
		if basic[e.Name] {
			return no
		}
		return yes
	case *ast.StarExpr, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.InterfaceType, *ast.Ellipsis, *ast.SelectorExpr:
		return yes
	case *ast.ArrayType:
		if e.Len == nil {
			return yes
		}
		return no
	case *ast.StructType:
		return no
	}
	return unknown
}

// isFunc reports whether the type is a function type, with its declaration.
func (t tref) isFunc() (*ast.FuncType, tri) {
	u, ok := t.underlying()
	if !ok {
		return nil, unknown
	}
	if ft, ok := u.e.(*ast.FuncType); ok {
		return ft, yes
	}
	return nil, no
}

// isInterface reports whether the type is an interface type.
func (t tref) isInterface() tri {
	u, ok := t.underlying()
	if !ok {
		return unknown
	}
	switch e := u.e.(type) {
	case *ast.InterfaceType:
		return yes
	case *ast.Ident:
		if predeclaredInterface[e.Name] {
			return yes
		}
	}
	return no
}

// hasMethods reports whether the type is an interface type with at least one method (its own or embedded): an
// operand of it can be invoked through a method. The empty interface (any) has none.
func (t tref) hasMethods() tri {
	u, ok := t.underlying()
	if !ok {
		return unknown
	}
	switch e := u.e.(type) {
	case *ast.InterfaceType:
		if len(e.Methods.List) > 0 {
			return yes
		}
	case *ast.Ident:
		if e.Name == "error" {
			return yes
		}
	}
	return no
}

// interfaceMethod finds method name of an interface type, its own or an embedded interface's; known is false when an
// embedded interface it would have to look in is not resolved.
func interfaceMethod(t tref, name string, seen map[string]bool) (ft *ast.FuncType, file *fileInfo, known bool) {
	u, ok := t.underlying()
	if !ok {
		return nil, nil, false
	}
	it, ok := u.e.(*ast.InterfaceType)
	if !ok {
		if id, isIdent := u.e.(*ast.Ident); isIdent && id.Name == "error" {
			if name == "Error" {
				return &ast.FuncType{Params: &ast.FieldList{}, Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("string")}}}}, nil, true
			}
			return nil, nil, true
		}
		return nil, nil, true
	}
	known = true
	for _, m := range it.Methods.List {
		if len(m.Names) == 0 {
			emb := tref{u.p, u.file, m.Type}
			_, key, ok := emb.named()
			if seen[key] {
				continue
			}
			if ok {
				seen[key] = true
			}
			ft, f, k := interfaceMethod(emb, name, seen)
			if ft != nil {
				return ft, f, true
			}
			known = known && k
			continue
		}
		for _, n := range m.Names {
			if f, ok := m.Type.(*ast.FuncType); ok && n.Name == name {
				return f, u.file, true
			}
		}
	}
	return nil, nil, known
}
