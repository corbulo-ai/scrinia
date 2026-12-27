package main

import (
	"go/ast"
	"go/token"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// The body checks read the declaration's own body (never a callee's, except a method of the same type for the nil
// check) and judge three things a rule states about it:
//
//   - nil: a pointer the body dereferences with no nil comparison of it before → a complete rule states panics;
//   - contents: a result or a written input built from what an input points at → a flow from below that input;
//   - reslice: a result that is an input re-sliced or appended to → never "copy", and (complete rule) every input
//     used in the bounds or appended flows into it.
//
// Value flow inside the body is followed through local variables without regard to order (every value a name is
// ever given), so a name stands for all of them. A call the body makes to code it does not read may read what an
// argument points at: the contents check cannot decide it, and says so ("cannot confirm"); a rule that is not complete
// claims nothing there and passes. What these checks cannot see — a callee's own dereferences, a closure run later —
// is not judged here.

// inKind is what an input's type is, as far as the checks need it.
type inKind uint8

const (
	kindOther   inKind = iota
	kindPointer        // *T
	kindSlice          // []T
	kindMap            // map[K]V
	kindString         // string: a value, no memory below it
)

// bodyInput is a named input of the declaration.
type bodyInput struct {
	ep       record.Endpoint
	kind     inKind
	typ      tref // for a pointer: the type it points at
	variadic bool
}

// aliasing reports whether a value of the input refers to memory below it the callee can read (a slice's elements,
// a map's entries, what a pointer points at). A variadic parameter's elements are the arguments themselves.
func (in bodyInput) aliasing() bool {
	return !in.variadic && (in.kind == kindPointer || in.kind == kindSlice || in.kind == kindMap)
}

// body is one declaration's body as the checks read it.
type body struct {
	d       *declared
	fset    *token.FileSet
	inputs  map[string]bodyInput
	defs    map[string][]ast.Expr // every value a local, a named result or a reassigned input is given
	results [][]ast.Expr          // per result slot, every expression returned in it
	writes  []bodyWrite           // stores into memory below an input
	asserts map[string]tref       // locals given a pointer by a type assertion: the type pointed at
	reading map[string]bool       // the callees ("recv.name") being read for this body's caller chain (calleeUses)
}

// bodyWrite is a store into memory below an input: the input written and the value stored.
type bodyWrite struct {
	into  string
	value ast.Expr
	at    token.Pos
}

// usage is what an expression's value is made of: inputs whose value it uses, inputs whose memory below it reads,
// and inputs whose memory a call the body does not read is handed (it may read it).
type usage struct {
	plain, contents, unread map[string]token.Pos
}

func newUsage() usage {
	return usage{map[string]token.Pos{}, map[string]token.Pos{}, map[string]token.Pos{}}
}

func addPos(m map[string]token.Pos, k string, at token.Pos) {
	if _, ok := m[k]; !ok {
		m[k] = at
	}
}

func (u usage) merge(v usage) {
	for k, p := range v.plain {
		addPos(u.plain, k, p)
	}
	for k, p := range v.contents {
		addPos(u.contents, k, p)
	}
	for k, p := range v.unread {
		addPos(u.unread, k, p)
	}
}

// newBody reads the declaration's body; nil when it has none (an interface method) or names no input.
func newBody(d *declared, fset *token.FileSet) *body {
	key := ""
	if d != nil && d.fn != nil {
		recv := ""
		if d.fn.Recv != nil && len(d.fn.Recv.List) == 1 {
			recv = typeName(d.fn.Recv.List[0].Type)
		}
		key = recv + "." + d.fn.Name.Name
	}
	return newBodyReading(d, fset, map[string]bool{key: true})
}

// newBodyReading reads the declaration's body with the callees already being read above it (calleeUses).
func newBodyReading(d *declared, fset *token.FileSet, reading map[string]bool) *body {
	if d == nil || d.fn == nil || d.fn.Body == nil {
		return nil
	}
	b := &body{d: d, fset: fset, inputs: map[string]bodyInput{}, defs: map[string][]ast.Expr{}, asserts: map[string]tref{}, reading: reading}
	if d.fn.Recv != nil && len(d.fn.Recv.List) == 1 && len(d.fn.Recv.List[0].Names) == 1 {
		b.addInput(d.fn.Recv.List[0].Names[0].Name, record.Endpoint{Kind: "recv"}, d.fn.Recv.List[0].Type, false)
	}
	i := 0
	params := d.fn.Type.Params.List
	for k, f := range params {
		n := max(len(f.Names), 1)
		for j := range n {
			t, variadic := f.Type, false
			if el, ok := t.(*ast.Ellipsis); ok {
				t, variadic = el.Elt, true
			}
			if len(f.Names) > 0 {
				b.addInput(f.Names[j].Name, record.Endpoint{Kind: "arg", Index: i}, t, variadic && k == len(params)-1)
			}
			i++
		}
	}
	var named []string
	if d.fn.Type.Results != nil {
		for _, f := range d.fn.Type.Results.List {
			for range max(len(f.Names), 1) {
				named = append(named, "")
			}
			for j, n := range f.Names {
				named[len(named)-len(f.Names)+j] = n.Name
			}
		}
	}
	b.results = make([][]ast.Expr, len(named))
	b.collect(d.fn.Body, named, true)
	return b
}

func (b *body) addInput(name string, ep record.Endpoint, t ast.Expr, variadic bool) {
	if name == "_" {
		return
	}
	in := bodyInput{ep: ep, variadic: variadic}
	if variadic {
		in.kind = kindSlice
		b.inputs[name] = in
		return
	}
	u, ok := (tref{b.d.pkg, b.d.file, t}).underlying()
	if ok {
		switch e := u.e.(type) {
		case *ast.StarExpr:
			in.kind, in.typ = kindPointer, tref{u.p, u.file, e.X}
		case *ast.ArrayType:
			if e.Len == nil {
				in.kind = kindSlice
			}
		case *ast.MapType:
			in.kind = kindMap
		case *ast.Ident:
			if e.Name == "string" {
				in.kind = kindString
			}
		}
	}
	b.inputs[name] = in
}

// collect records the values every name is given, the stores below inputs and, outside function literals, the
// values returned per result slot.
func (b *body) collect(n ast.Node, named []string, top bool) {
	ast.Inspect(n, func(x ast.Node) bool {
		switch s := x.(type) {
		case *ast.FuncLit:
			b.collect(s.Body, nil, false)
			return false
		case *ast.AssignStmt:
			b.assign(s.Lhs, s.Rhs, s.Tok, s.Pos())
		case *ast.ValueSpec:
			for i, nm := range s.Names {
				if i < len(s.Values) {
					b.defs[nm.Name] = append(b.defs[nm.Name], s.Values[i])
				} else if len(s.Values) == 1 {
					b.defs[nm.Name] = append(b.defs[nm.Name], s.Values[0])
				}
			}
		case *ast.RangeStmt:
			// The value of each element is an element of X; the key of a slice is an index (decided by the length).
			if v, ok := s.Value.(*ast.Ident); ok {
				b.defs[v.Name] = append(b.defs[v.Name], &ast.IndexExpr{X: s.X, Lbrack: s.X.Pos(), Index: &ast.BasicLit{}})
			}
			if k, ok := s.Key.(*ast.Ident); ok {
				b.defs[k.Name] = append(b.defs[k.Name], &ast.CallExpr{Fun: ast.NewIdent("len"), Args: []ast.Expr{s.X}, Lparen: s.X.Pos()})
			}
		case *ast.ExprStmt:
			if c, ok := s.X.(*ast.CallExpr); ok && isBuiltin(c.Fun, "copy") && len(c.Args) == 2 {
				for _, into := range b.rootsBelow(c.Args[0]) {
					b.writes = append(b.writes, bodyWrite{into, &ast.SliceExpr{X: c.Args[1], Lbrack: c.Args[1].Pos()}, c.Pos()})
				}
			}
		case *ast.ReturnStmt:
			if !top {
				return true
			}
			switch {
			case len(s.Results) == len(b.results):
				for i, r := range s.Results {
					b.results[i] = append(b.results[i], r)
				}
			case len(s.Results) == 1:
				for i := range b.results {
					b.results[i] = append(b.results[i], s.Results[0])
				}
			case len(s.Results) == 0:
				for i, nm := range named {
					if nm != "" {
						b.results[i] = append(b.results[i], ast.NewIdent(nm))
					}
				}
			}
		}
		return true
	})
	if top {
		for i, nm := range named {
			if nm != "" && nm != "_" {
				b.results[i] = append(b.results[i], &ast.Ident{Name: nm, NamePos: b.d.fn.Pos()})
			}
		}
	}
}

func (b *body) assign(lhs, rhs []ast.Expr, tok token.Token, at token.Pos) {
	value := func(i int) ast.Expr {
		if len(rhs) == len(lhs) {
			return rhs[i]
		}
		return rhs[0]
	}
	for i, l := range lhs {
		v := value(i)
		if tok != token.ASSIGN && tok != token.DEFINE {
			v = &ast.BinaryExpr{X: l, Op: tok, Y: v, OpPos: at} // x op= y uses x and y
		}
		switch l := l.(type) {
		case *ast.Ident:
			if l.Name == "_" {
				continue
			}
			b.defs[l.Name] = append(b.defs[l.Name], v)
			if ta, ok := v.(*ast.TypeAssertExpr); ok {
				if st, ok := ta.Type.(*ast.StarExpr); ok {
					b.asserts[l.Name] = tref{b.d.pkg, b.d.file, st.X}
				}
			}
		default:
			for _, into := range b.rootsBelow(l) {
				b.writes = append(b.writes, bodyWrite{into, v, at})
			}
		}
	}
}

// rootsBelow are the inputs whose memory below a store target lies in (x[i] = v, x.f = v, *x = v).
func (b *body) rootsBelow(target ast.Expr) []string {
	var x ast.Expr
	switch t := target.(type) {
	case *ast.IndexExpr:
		x = t.X
	case *ast.SelectorExpr:
		x = t.X
	case *ast.StarExpr:
		x = t.X
	case *ast.SliceExpr:
		x = t.X
	default:
		return nil
	}
	set := b.aliasOf(x, map[string]bool{})
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// aliasOf are the inputs whose memory below them the value of e refers to.
func (b *body) aliasOf(e ast.Expr, seen map[string]bool) map[string]bool {
	out := map[string]bool{}
	switch e := e.(type) {
	case *ast.Ident:
		if seen[e.Name] {
			return out
		}
		seen[e.Name] = true
		if in, ok := b.inputs[e.Name]; ok && in.aliasing() {
			out[e.Name] = true
		}
		if _, ok := b.asserts[e.Name]; ok {
			for _, v := range b.defs[e.Name] {
				for k := range b.aliasOf(v, seen) {
					out[k] = true
				}
			}
		}
		for _, v := range b.defs[e.Name] {
			for k := range b.aliasOf(v, seen) {
				out[k] = true
			}
		}
	case *ast.ParenExpr:
		return b.aliasOf(e.X, seen)
	case *ast.SliceExpr:
		return b.aliasOf(e.X, seen)
	case *ast.IndexExpr:
		return b.aliasOf(e.X, seen)
	case *ast.SelectorExpr:
		return b.aliasOf(e.X, seen)
	case *ast.StarExpr:
		return b.aliasOf(e.X, seen)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return b.aliasOf(e.X, seen)
		}
	case *ast.TypeAssertExpr:
		return b.aliasOf(e.X, seen)
	case *ast.CompositeLit:
		for _, el := range e.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			for k := range b.aliasOf(el, seen) {
				out[k] = true
			}
		}
	case *ast.CallExpr:
		if isBuiltin(e.Fun, "append") && len(e.Args) > 0 {
			return b.aliasOf(e.Args[0], seen)
		}
		if isConversion(e.Fun) && len(e.Args) == 1 {
			return b.aliasOf(e.Args[0], seen)
		}
	}
	return out
}
