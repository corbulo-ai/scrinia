package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// uses is what the value of e is made of.
func (b *body) uses(e ast.Expr, seen map[string]bool) usage {
	u := newUsage()
	contentsOf := func(x ast.Expr, at token.Pos) {
		for k := range b.aliasOf(x, map[string]bool{}) {
			addPos(u.contents, k, at)
		}
	}
	switch e := e.(type) {
	case nil:
	case *ast.Ident:
		if seen[e.Name] {
			return u
		}
		seen[e.Name] = true
		if _, ok := b.inputs[e.Name]; ok {
			addPos(u.plain, e.Name, e.Pos())
		}
		for _, v := range b.defs[e.Name] {
			u.merge(b.uses(v, seen))
		}
	case *ast.ParenExpr:
		return b.uses(e.X, seen)
	case *ast.IndexExpr:
		contentsOf(e.X, e.Pos())
		u.merge(b.uses(e.X, seen))
		u.merge(b.uses(e.Index, seen))
	case *ast.SliceExpr:
		contentsOf(e.X, e.Pos())
		u.merge(b.uses(e.X, seen))
		for _, x := range []ast.Expr{e.Low, e.High, e.Max} {
			u.merge(b.uses(x, seen))
		}
	case *ast.StarExpr:
		contentsOf(e.X, e.Pos())
		u.merge(b.uses(e.X, seen))
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && b.isPackage(id.Name) {
			return u
		}
		if b.isPointerValue(e.X) {
			contentsOf(e.X, e.Pos())
		}
		u.merge(b.uses(e.X, seen))
	case *ast.UnaryExpr:
		u.merge(b.uses(e.X, seen))
	case *ast.BinaryExpr:
		u.merge(b.uses(e.X, seen))
		u.merge(b.uses(e.Y, seen))
	case *ast.TypeAssertExpr:
		u.merge(b.uses(e.X, seen))
	case *ast.CompositeLit:
		for _, el := range e.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			u.merge(b.uses(el, seen))
		}
	case *ast.KeyValueExpr:
		u.merge(b.uses(e.Value, seen))
	case *ast.FuncLit:
		ast.Inspect(e.Body, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if _, isIn := b.inputs[id.Name]; isIn {
					addPos(u.plain, id.Name, id.Pos())
				}
			}
			return true
		})
	case *ast.CallExpr:
		b.callUses(e, u, seen)
	}
	return u
}

// callUses is what a call's value is made of: a builtin's or a conversion's own reading, else every argument (and the
// receiver of a method call), with what they point at handed to code this check does not read.
func (b *body) callUses(e *ast.CallExpr, u usage, seen map[string]bool) {
	contentsOf := func(x ast.Expr) {
		for k := range b.aliasOf(x, map[string]bool{}) {
			addPos(u.contents, k, e.Pos())
		}
	}
	unread := func(x ast.Expr) {
		for k := range b.aliasOf(x, map[string]bool{}) {
			addPos(u.unread, k, e.Pos())
		}
	}
	for _, a := range e.Args {
		u.merge(b.uses(a, seen))
	}
	switch {
	case isBuiltin(e.Fun, "len"), isBuiltin(e.Fun, "cap"), isBuiltin(e.Fun, "make"), isBuiltin(e.Fun, "new"):
		return
	case isBuiltin(e.Fun, "append"):
		if len(e.Args) > 0 {
			contentsOf(e.Args[0])
		}
		if e.Ellipsis.IsValid() && len(e.Args) > 1 {
			contentsOf(e.Args[len(e.Args)-1])
		}
		return
	case isBuiltin(e.Fun, "copy"):
		return
	case isConversion(e.Fun):
		if len(e.Args) == 1 {
			contentsOf(e.Args[0])
		}
		return
	}
	if cu, ok := b.calleeUses(e, seen); ok {
		u.merge(cu)
		return
	}
	for _, a := range e.Args {
		unread(a)
	}
	if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
		if id, isID := sel.X.(*ast.Ident); !isID || !b.isPackage(id.Name) {
			u.merge(b.uses(sel.X, seen))
			unread(sel.X)
		}
	} else {
		u.merge(b.uses(e.Fun, seen))
	}
}

// calleeUses is what a call's value is made of when this package declares the callee and it can be read: a function
// of the package called by its name, or a method the package declares on the pointer type of the input it is called
// on (the pointer is the callee's receiver). What the callee's returned values are made of is mapped from its inputs
// back to the call's operands: what it uses of an input, the operand's use; what it reads below an input, what the
// operand points at; what it hands to code it does not read, the same of the operand. A callee already being read
// (recursion), a variadic or spread call, and anything else are not read (ok false).
func (b *body) calleeUses(e *ast.CallExpr, seen map[string]bool) (usage, bool) {
	var key string
	var recv ast.Expr
	switch f := e.Fun.(type) {
	case *ast.Ident:
		if _, local := b.inputs[f.Name]; local {
			return usage{}, false
		}
		if _, local := b.defs[f.Name]; local {
			return usage{}, false
		}
		key = "." + f.Name
	case *ast.SelectorExpr:
		id, ok := f.X.(*ast.Ident)
		if !ok {
			return usage{}, false
		}
		in, isIn := b.inputs[id.Name]
		if _, reassigned := b.defs[id.Name]; !isIn || reassigned || in.kind != kindPointer || in.typ.p != b.d.pkg {
			return usage{}, false
		}
		tn, ok := in.typ.e.(*ast.Ident)
		if !ok {
			return usage{}, false
		}
		key, recv = tn.Name+"."+f.Sel.Name, f.X
	default:
		return usage{}, false
	}
	fd, ok := b.d.pkg.funcs[key]
	if !ok || fd.d.Body == nil || e.Ellipsis.IsValid() || b.reading[key] {
		return usage{}, false
	}
	d := &declared{ft: fd.d.Type, pkg: b.d.pkg, file: fd.file, fn: fd.d}
	operands := map[string]ast.Expr{}
	if recv != nil {
		rl := fd.d.Recv.List
		if len(rl) != 1 || len(rl[0].Names) != 1 {
			return usage{}, false
		}
		if _, ptr := rl[0].Type.(*ast.StarExpr); !ptr {
			return usage{}, false
		}
		d.method, d.recvType = true, rl[0].Type
		operands[rl[0].Names[0].Name] = recv
	}
	i := 0
	for _, f := range fd.d.Type.Params.List {
		if _, variadic := f.Type.(*ast.Ellipsis); variadic {
			return usage{}, false
		}
		for j := range max(len(f.Names), 1) {
			if i >= len(e.Args) {
				return usage{}, false
			}
			if len(f.Names) > 0 {
				operands[f.Names[j].Name] = e.Args[i]
			}
			i++
		}
	}
	if i != len(e.Args) {
		return usage{}, false
	}
	reading := map[string]bool{key: true}
	for k := range b.reading {
		reading[k] = true
	}
	cb := newBodyReading(d, b.fset, reading)
	if cb == nil {
		return usage{}, false
	}
	inner := newUsage()
	for _, exprs := range cb.results {
		for _, x := range exprs {
			inner.merge(cb.uses(x, map[string]bool{}))
		}
	}
	u := newUsage()
	alias := func(m map[string]token.Pos, x ast.Expr) {
		for k := range b.aliasOf(x, map[string]bool{}) {
			addPos(m, k, e.Pos())
		}
	}
	for n := range inner.plain {
		if x, ok := operands[n]; ok {
			u.merge(b.uses(x, seen))
		}
	}
	for n := range inner.contents {
		if x, ok := operands[n]; ok {
			alias(u.contents, x)
			u.merge(b.uses(x, seen))
		}
	}
	for n := range inner.unread {
		if x, ok := operands[n]; ok {
			alias(u.unread, x)
		}
	}
	return u, true
}

// isPackage reports whether a name is an imported package of the declaration's file and nothing local shadows it.
func (b *body) isPackage(name string) bool {
	if _, ok := b.inputs[name]; ok {
		return false
	}
	if _, ok := b.defs[name]; ok {
		return false
	}
	if b.d.file == nil {
		return false
	}
	for _, im := range b.d.file.imports {
		if im.name == name || im.name == "" && lastElem(im.path) == name {
			return true
		}
	}
	return false
}

func lastElem(path string) string {
	_, last, _ := cutLast(path, "/")
	if last == "" {
		return path
	}
	return last
}

// isPointerValue reports whether x is an input or an asserted local of pointer type (a field read through it reads
// the memory below it).
func (b *body) isPointerValue(x ast.Expr) bool {
	id, ok := x.(*ast.Ident)
	if !ok {
		return false
	}
	if in, ok := b.inputs[id.Name]; ok {
		return in.kind == kindPointer
	}
	_, ok = b.asserts[id.Name]
	return ok
}

func isBuiltin(f ast.Expr, name string) bool {
	id, ok := f.(*ast.Ident)
	return ok && id.Name == name
}

// isConversion reports a call that converts its operand: to a slice, string or array type spelled in place.
func isConversion(f ast.Expr) bool {
	switch f := f.(type) {
	case *ast.ArrayType:
		return true
	case *ast.ParenExpr:
		return isConversion(f.X)
	case *ast.Ident:
		return f.Name == "string"
	}
	return false
}

func (b *body) at(p token.Pos) string {
	pos := b.fset.Position(p)
	return fmt.Sprintf("%s:%d", filepath.Base(pos.Filename), pos.Line)
}

func (b *body) name(n string) string {
	in := b.inputs[n]
	if in.ep.Kind == "recv" {
		return "the receiver " + n
	}
	return fmt.Sprintf("argument %d (%s)", in.ep.Index, n)
}

// hasFlow reports a stated flow from the input to the endpoint; below asks for one from the memory below it (below or
// a field path).
func hasFlow(r record.Record, from, to record.Endpoint, below bool) bool {
	for _, f := range r.Summary.Flows {
		if f.From.Kind != from.Kind || f.From.Index != from.Index || f.To.Kind != to.Kind || f.To.Index != to.Index {
			continue
		}
		if !below || f.From.Below || f.From.Field != "" {
			return true
		}
	}
	return false
}

func isComplete(r record.Record) bool { return r.Summary != nil && r.Summary.Complete }
