package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// checkContents: a complete rule states a flow from below every input whose memory below it a result or a store
// is built from; where a call the body does not read is handed that memory, the check cannot confirm it.
func checkContents(r record.Record, b *body) []string {
	if b == nil || !isComplete(r) {
		return nil
	}
	var bad []string
	judge := func(what string, to record.Endpoint, u usage) {
		for _, n := range sortedKeys(u.contents) {
			in := b.inputs[n]
			if hasFlow(r, in.ep, to, true) {
				continue
			}
			bad = append(bad, fmt.Sprintf("%s is built from what %s points at (%s): a flow from below it is required", what, b.name(n), b.at(u.contents[n])))
		}
		for _, n := range sortedKeys(u.unread) {
			in := b.inputs[n]
			if _, read := u.contents[n]; read || hasFlow(r, in.ep, to, true) {
				continue
			}
			bad = append(bad, fmt.Sprintf("cannot confirm whether %s reads what %s points at: a call this check does not read is handed it (%s); a complete rule needs it decided", what, b.name(n), b.at(u.unread[n])))
		}
	}
	for k, exprs := range b.results {
		if k >= r.Summary.Results {
			continue
		}
		u := newUsage()
		for _, e := range exprs {
			u.merge(b.uses(e, map[string]bool{}))
		}
		judge(fmt.Sprintf("result %d", k), record.Endpoint{Kind: "res", Index: k}, u)
	}
	byInto := map[string]usage{}
	for _, w := range b.writes {
		u, ok := byInto[w.into]
		if !ok {
			u = newUsage()
			byInto[w.into] = u
		}
		u.merge(b.uses(w.value, map[string]bool{}))
	}
	for _, into := range sortedKeys(byInto) {
		u := byInto[into]
		delete(u.contents, into) // moving an input's own memory within it is not a flow into it from elsewhere
		delete(u.unread, into)
		judge("the memory below "+b.name(into), b.inputs[into].ep, u)
	}
	return bad
}

// checkReslice: a result that is an input re-sliced or appended to is never a copy of it; a complete rule states a
// flow from every input the bounds or the appended values use.
func checkReslice(r record.Record, b *body) []string {
	if b == nil || r.Summary == nil {
		return nil
	}
	var bad []string
	for k, exprs := range b.results {
		if k >= r.Summary.Results {
			continue
		}
		to := record.Endpoint{Kind: "res", Index: k}
		resliced := map[string]token.Pos{}
		bounds := newUsage()
		seen := map[string]bool{}
		for _, e := range exprs {
			b.reslices(e, seen, resliced, bounds)
		}
		for _, n := range sortedKeys(resliced) {
			in := b.inputs[n]
			for _, f := range r.Summary.Flows {
				if f.How == "copy" && f.From.Kind == in.ep.Kind && f.From.Index == in.ep.Index && !f.From.Below && f.From.Field == "" &&
					f.To.Kind == "res" && f.To.Index == k && f.To.Field == "" && !f.To.Below {
					bad = append(bad, fmt.Sprintf("result %d is %s re-sliced or appended to (%s): the flow is derived, never copy", k, b.name(n), b.at(resliced[n])))
				}
			}
		}
		if len(resliced) == 0 || !isComplete(r) {
			continue
		}
		for _, n := range sortedKeys(bounds.plain) {
			if !hasFlow(r, b.inputs[n].ep, to, false) {
				bad = append(bad, fmt.Sprintf("result %d's bounds or appended values use %s (%s): a flow from it is required", k, b.name(n), b.at(bounds.plain[n])))
			}
		}
	}
	return bad
}

// reslices walks the values a result can take, through locals, and records the inputs it is a re-slice or an append
// of, with the inputs the bounds and the appended values use.
func (b *body) reslices(e ast.Expr, seen map[string]bool, resliced map[string]token.Pos, bounds usage) {
	switch e := e.(type) {
	case *ast.Ident:
		if seen[e.Name] {
			return
		}
		seen[e.Name] = true
		for _, v := range b.defs[e.Name] {
			b.reslices(v, seen, resliced, bounds)
		}
	case *ast.ParenExpr:
		b.reslices(e.X, seen, resliced, bounds)
	case *ast.SliceExpr:
		for _, n := range b.roots(e.X) {
			addPos(resliced, n, e.Pos())
		}
		for _, x := range []ast.Expr{e.Low, e.High, e.Max} {
			bounds.merge(b.uses(x, map[string]bool{}))
		}
		b.reslices(e.X, seen, resliced, bounds)
	case *ast.CallExpr:
		if isBuiltin(e.Fun, "append") && len(e.Args) > 0 {
			for _, n := range b.roots(e.Args[0]) {
				addPos(resliced, n, e.Pos())
			}
			for _, a := range e.Args[1:] {
				bounds.merge(b.uses(a, map[string]bool{}))
			}
			b.reslices(e.Args[0], seen, resliced, bounds)
		}
	}
}

// roots are the inputs a value is, through locals, re-slices and appends (of any kind: a string re-sliced too).
func (b *body) roots(e ast.Expr) []string {
	out := map[string]bool{}
	var walk func(ast.Expr, map[string]bool)
	walk = func(e ast.Expr, seen map[string]bool) {
		switch e := e.(type) {
		case *ast.Ident:
			if seen[e.Name] {
				return
			}
			seen[e.Name] = true
			if _, ok := b.inputs[e.Name]; ok {
				out[e.Name] = true
			}
			for _, v := range b.defs[e.Name] {
				walk(v, seen)
			}
		case *ast.ParenExpr:
			walk(e.X, seen)
		case *ast.SliceExpr:
			walk(e.X, seen)
		case *ast.CallExpr:
			if isBuiltin(e.Fun, "append") && len(e.Args) > 0 {
				walk(e.Args[0], seen)
			}
		}
	}
	walk(e, map[string]bool{})
	var list []string
	for k := range out {
		list = append(list, k)
	}
	sort.Strings(list)
	return list
}

// checkNil: a complete rule that states no panic has no pointer the body dereferences — the receiver, an argument, or
// a pointer a type assertion of an input gives — without a nil comparison of it before the dereference. A method of
// the pointer's type that this package declares on the pointer is read for its own dereference of the receiver; one
// it does not declare cannot be confirmed.
func checkNil(r record.Record, b *body) []string {
	if b == nil || !isComplete(r) || r.Summary.Panics {
		return nil
	}
	var bad []string
	ptrs := map[string]tref{}
	for n, in := range b.inputs {
		if in.kind == kindPointer {
			if _, reassigned := b.defs[n]; !reassigned {
				ptrs[n] = in.typ
			}
		}
	}
	for n, t := range b.asserts {
		ptrs[n] = t
	}
	for _, n := range sortedKeys(ptrs) {
		what := b.name(n)
		if _, isIn := b.inputs[n]; !isIn {
			what = "the pointer " + n + " a type assertion of an input gives"
		}
		switch at, verdict := derefUnguarded(b.d.fn.Body, n, ptrs[n], b.d.pkg, map[string]bool{}); verdict {
		case yes:
			bad = append(bad, fmt.Sprintf("dereferences %s with no nil comparison before it (%s): a complete rule states panics", what, b.at(at)))
		case unknown:
			bad = append(bad, fmt.Sprintf("cannot confirm whether %s is dereferenced with no nil guard: a method of it this check does not read is called (%s); a complete rule needs it decided", what, b.at(at)))
		}
	}
	return bad
}

// derefUnguarded finds, outside function literals, the first dereference of the pointer name in the body with no
// comparison of name with nil before it: a field read or write through it, *name, or a method call on it whose
// method takes a value receiver or (declared in this package on the pointer) dereferences its own receiver unguarded.
func derefUnguarded(blk *ast.BlockStmt, name string, t tref, p *pkgSource, visiting map[string]bool) (token.Pos, tri) {
	guard := token.NoPos
	ast.Inspect(blk, func(n ast.Node) bool {
		if be, ok := n.(*ast.BinaryExpr); ok && (be.Op == token.EQL || be.Op == token.NEQ) && (isNilCompare(be.X, be.Y, name) || isNilCompare(be.Y, be.X, name)) {
			if !guard.IsValid() || be.Pos() < guard {
				guard = be.Pos()
			}
		}
		return true
	})
	var found token.Pos
	verdict := no
	ast.Inspect(blk, func(n ast.Node) bool {
		if verdict != no {
			return false
		}
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.StarExpr:
			if isName(x.X, name) {
				found, verdict = x.Pos(), yes
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || !isName(sel.X, name) {
				return true
			}
			if _, isField := t.field(sel.Sel.Name); isField == yes {
				found, verdict = x.Pos(), yes // calling a func-typed field reads it through the pointer
				return false
			}
			switch v := methodDerefs(t, p, sel.Sel.Name, visiting); v {
			case yes, unknown:
				found, verdict = x.Pos(), v
			}
			return false
		case *ast.SelectorExpr:
			if !isName(x.X, name) {
				return true
			}
			if _, isField := t.field(x.Sel.Name); isField == yes {
				found, verdict = x.Pos(), yes
			}
		}
		return true
	})
	if verdict != no && guard.IsValid() && guard < found {
		return found, no
	}
	return found, verdict
}

// methodDerefs reports whether calling method m on a pointer to t dereferences it: a value receiver does; a method
// on the pointer this package declares does when its body dereferences its receiver unguarded; anything else is
// unknown.
func methodDerefs(t tref, p *pkgSource, m string, visiting map[string]bool) tri {
	id, ok := t.e.(*ast.Ident)
	if !ok || t.p == nil {
		return unknown
	}
	fd, ok := t.p.funcs[id.Name+"."+m]
	if !ok || fd.d.Body == nil || fd.d.Recv == nil || len(fd.d.Recv.List) != 1 {
		return unknown
	}
	if _, isPtr := fd.d.Recv.List[0].Type.(*ast.StarExpr); !isPtr {
		return yes
	}
	if len(fd.d.Recv.List[0].Names) != 1 {
		return no
	}
	key := id.Name + "." + m
	if visiting[key] {
		return no
	}
	visiting[key] = true
	_, v := derefUnguarded(fd.d.Body, fd.d.Recv.List[0].Names[0].Name, t, p, visiting)
	return v
}

func isName(e ast.Expr, name string) bool {
	if pe, ok := e.(*ast.ParenExpr); ok {
		return isName(pe.X, name)
	}
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isNilCompare(a, b ast.Expr, name string) bool {
	return isName(a, name) && isName(b, "nil")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
