package main

import (
	"fmt"
	"go/types"
	"sort"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// A library is a module's declarations as its language's own front end reads them: every
// declaration check reads a library through it, so one check serves every language. Go's are read from the
// module's source with go/parser (source.go; the Go front end reads the same source); Rust's through lang/rust's
// shapes walk (library_rust.go); Solidity's through lang/solidity's header walk (library_solidity.go).
type library interface {
	// declaration is the callable a rule's key names, after the identity and declaration checks (each finding added
	// to rep under the rule's name); nil when there is none.
	declaration(r record.Record, name string, rep *report) decl
	// find is the callable a callee names, with no finding; nil when there is none.
	find(callee c.Callee) decl
	// interfaceMethod reports whether pkg.recv is an interface (a trait) declaring method name, with the method's
	// parameter and result counts; known is false when the declarations do not decide it.
	interfaceMethod(pkg, recv, name string) (params, results int, is, known bool)
	// cite is the source root a citation's file is read under, or what is wrong with the module or version it
	// names.
	cite(cite citation, r record.Record) (root string, bad []string)
	// field reports whether the library declares field name of owner (a struct's path, an enum variant's
	// <Enum>.<Variant>) in package pkg: what a cell line naming a real field is checked against.
	field(pkg, owner, name string) tri
}

// decl is one callable a library declares.
type decl interface {
	paramCount() int
	isVariadic() bool
	resultCount() int
	hasReceiver() bool
	hasBody() bool // false: a declaration only (an interface or trait method), whose rule may hold for every implementation
	// slot is the declared type of an endpoint's position (of each argument from the variadic parameter's index, its
	// element type); ok is false outside the declaration.
	slot(e record.Endpoint) (slotType, bool)
}

// slotType is what a position's declared type decides. A fact the declaration does not decide is unknown, never
// assumed either way.
type slotType interface {
	pointerLike() tri // a value of it holds memory a callee can write through
	nilable() tri
	function() (params, results int, is tri) // a function type, with its counts (-1: not stated)
	invocable() tri                          // a function, or a value with a method to call
	hasMethod(name string) tri
	text() string
	errorOrBool() bool // an error or bool slot: any contract states it
}

// goLibrary is a Go module's source (source.go).
type goLibrary struct{ src *sources }

func (g goLibrary) declaration(r record.Record, name string, rep *report) decl {
	if d := declaration(g.src, r, name, rep); d != nil {
		return d
	}
	return nil
}

func (g goLibrary) find(callee c.Callee) decl {
	p, err := g.src.pkg(callee.Pkg)
	if err != nil {
		return nil
	}
	if d, ok := p.find(callee.Recv, callee.Name); ok {
		return d
	}
	return nil
}

// field is not decided from Go declarations here: a Go cell naming a real field is a hand catalogue's.
func (g goLibrary) field(string, string, string) tri { return unknown }

func (g goLibrary) interfaceMethod(pkg, recv, name string) (params, results int, is, known bool) {
	ft, known := declSignatures(g).interfaceMethodType(pkg, recv, name)
	if ft == nil {
		return 0, 0, false, known
	}
	return len(fieldTypes(ft.Params)), len(fieldTypes(ft.Results)), true, known
}

func (g goLibrary) cite(cite citation, r record.Record) (root string, bad []string) {
	src := g.src
	if dep := src.module != c.StandardModule && cite.of != src.module; dep && len(src.deps) > 0 {
		dir, what := src.dependency(cite.of, cite.version)
		if what != "" {
			return "", []string{what}
		}
		return dir, nil
	}
	if what := citedModule(cite, src.module); what != "" {
		bad = append(bad, what)
	}
	if v := r.Versions; v != nil && cite.version != v.Min {
		bad = append(bad, fmt.Sprintf("read at %s, but the rule's range starts at %s", cite.version, v.Min))
	}
	return src.root, bad
}

func (d *declared) paramCount() int  { return len(d.params()) }
func (d *declared) isVariadic() bool { return d.variadic() }
func (d *declared) resultCount() int { return len(d.results()) }
func (d *declared) hasReceiver() bool {
	return d.method
}
func (d *declared) hasBody() bool { return d.fn != nil }

func (d *declared) slot(e record.Endpoint) (slotType, bool) {
	t, ok := position(d, e)
	if !ok {
		return nil, false
	}
	return t, true
}

func (t tref) function() (params, results int, is tri) {
	ft, fn := t.isFunc()
	if fn != yes {
		return 0, 0, fn
	}
	return len(fieldTypes(ft.Params)), len(fieldTypes(ft.Results)), yes
}

func (t tref) invocable() tri {
	if _, fn := t.isFunc(); fn == yes || t.hasMethods() == yes {
		return yes
	}
	return unknown
}

func (t tref) text() string      { return types.ExprString(t.e) }
func (t tref) errorOrBool() bool { return errorOrBool(t.e) }

// libSignatures answers the catalogue's Signatures questions from a library's declarations: what the function a
// callback invokes takes and returns, and whether a method is an interface's.
type libSignatures struct{ lib library }

var _ c.Signatures = libSignatures{}

// Invoked is the parameter and result count of the function a callback invokes: the named interface method, or
// the function type declared at the callback's input.
func (s libSignatures) Invoked(callee c.Callee, cb c.Callback) (params, results int, ok bool) {
	if m := cb.Method; m != nil {
		p, r, is, known := s.lib.interfaceMethod(m.Pkg, m.Recv, m.Name)
		return p, r, is && known
	}
	d := s.lib.find(callee)
	if d == nil {
		return 0, 0, false
	}
	t, found := d.slot(endpointOf(cb.Function))
	if !found {
		return 0, 0, false
	}
	p, r, fn := t.function()
	return p, r, fn == yes && p >= 0 && r >= 0
}

// InterfaceMethod reports whether m is a method of an interface type.
func (s libSignatures) InterfaceMethod(m c.Callee) (is, known bool) {
	_, _, is, known = s.lib.interfaceMethod(m.Pkg, m.Recv, m.Name)
	return is, known
}

// sortedCallees are a map's callees in order (package, receiver, name).
func sortedCallees[V any](m map[c.Callee]V) []c.Callee {
	out := make([]c.Callee, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Pkg != b.Pkg {
			return a.Pkg < b.Pkg
		}
		if a.Recv != b.Recv {
			return a.Recv < b.Recv
		}
		return a.Name < b.Name
	})
	return out
}
