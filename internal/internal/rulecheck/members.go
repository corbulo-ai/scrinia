package main

import (
	"go/ast"
	"strings"
)

// hasMethod reports whether the type's method set (of the type or a pointer to it) has a method of the name: an
// interface's methods, a named type's declared methods, or a promoted method of an embedded field.
func (t tref) hasMethod(name string) tri { return t.hasMethodSeen(name, map[string]bool{}) }

func (t tref) hasMethodSeen(name string, seen map[string]bool) tri {
	for {
		if p, ok := t.e.(*ast.ParenExpr); ok {
			t.e = p.X
			continue
		}
		if s, ok := t.e.(*ast.StarExpr); ok {
			t.e = s.X
			continue
		}
		break
	}
	if n, key, ok := t.named(); ok {
		if seen[key] {
			return no
		}
		seen[key] = true
		if declaredIn(n.p, key, name) {
			return yes
		}
		t = n
	}
	u, ok := t.underlying()
	if !ok {
		return unknown
	}
	switch e := u.e.(type) {
	case *ast.InterfaceType, *ast.Ident:
		ft, _, known := interfaceMethod(u, name, map[string]bool{})
		switch {
		case ft != nil:
			return yes
		case !known:
			return unknown
		}
		return no
	case *ast.StructType:
		out := no
		for _, f := range e.Fields.List {
			if len(f.Names) != 0 {
				continue
			}
			switch (tref{u.p, u.file, f.Type}).hasMethodSeen(name, seen) {
			case yes:
				return yes
			case unknown:
				out = unknown
			}
		}
		return out
	}
	return no
}

// promotedFrom is the embedded type ("<package>.<Type>") whose method of the name the struct type's method set
// gets through embedding, searched breadth first as Go selects it; "" when none is found.
func (t tref) promotedFrom(name string) string {
	level := []tref{t}
	seen := map[string]bool{}
	for len(level) > 0 {
		var next []tref
		for _, x := range level {
			u, ok := x.underlying()
			if !ok {
				continue
			}
			st, ok := u.e.(*ast.StructType)
			if !ok {
				continue
			}
			for _, f := range st.Fields.List {
				if len(f.Names) != 0 {
					continue
				}
				emb := f.Type
				if s, ok := emb.(*ast.StarExpr); ok {
					emb = s.X
				}
				e := tref{u.p, u.file, emb}
				n, key, ok := e.named()
				if !ok || seen[key] {
					continue
				}
				seen[key] = true
				if declaredIn(n.p, key, name) {
					return key
				}
				if ft, _, _ := interfaceMethod(n, name, map[string]bool{}); ft != nil {
					return key
				}
				next = append(next, e)
			}
		}
		level = next
	}
	return ""
}

// declaredIn reports whether package p declares method name on the type the key ("<pkg>.<Type>") names.
func declaredIn(p *pkgSource, key, name string) bool {
	typ := key[strings.LastIndex(key, ".")+1:]
	_, ok := p.funcs[typ+"."+name]
	return ok
}

// fieldType is the type of the field path (dot-separated) below the type: through pointers, named types and
// embedded fields, the shallowest field of the name.
func (t tref) fieldType(path string) (tref, tri) {
	for _, name := range strings.Split(path, ".") {
		next, found := t.field(name)
		if found != yes {
			return tref{}, found
		}
		t = next
	}
	return t, yes
}

// field finds one field of a struct type (through pointers), searching embedded structs breadth first.
func (t tref) field(name string) (tref, tri) {
	level := []tref{t}
	seen := map[ast.Expr]bool{}
	for len(level) > 0 {
		var next []tref
		incomplete := false
		for _, x := range level {
			for {
				if s, ok := x.e.(*ast.StarExpr); ok {
					x.e = s.X
					continue
				}
				break
			}
			u, ok := x.underlying()
			if !ok {
				incomplete = true
				continue
			}
			st, ok := u.e.(*ast.StructType)
			if !ok || seen[st] {
				continue
			}
			seen[st] = true
			for _, f := range st.Fields.List {
				ft := tref{u.p, u.file, f.Type}
				if len(f.Names) == 0 {
					if typeName(f.Type) == name {
						return ft, yes
					}
					next = append(next, ft)
					continue
				}
				for _, n := range f.Names {
					if n.Name == name {
						return ft, yes
					}
				}
			}
		}
		if incomplete {
			return tref{}, unknown
		}
		level = next
	}
	return tref{}, no
}
