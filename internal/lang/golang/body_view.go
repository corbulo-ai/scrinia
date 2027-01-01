package golang

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"sort"
	"strings"
)

// A function body's translate key is its own source plus its view (design note: TypeScript's bodyKeys): what its
// translation reads from outside its source, never the whole package. Editing another body leaves it unchanged; a
// changed declaration it reads, or a type it reaches, changes it. The view of function fd is the deep digest of each
// object its source reaches from outside itself: each object it names (a use, a selection), and each named type the
// types of its expressions, its selections' receivers, its instances and its own signature name.
//
// An object's own lines (ownView) are what it is (objectLine: its type, a constant's value, a type's underlying type
// and methods), for a package-level object or a method its symbol (objSym: package identity, receiver spelling,
// local owner and ordinal, an interface literal's alias), and for one this unit declares the source text of its
// declaration (a function's signature without its body; a type's spec; a variable's or constant's group), whose syntax
// translation reads (a declared type expression), the file declaring it with that file's build facts, and a
// function's unit name and ordinal. Its successors are the objects its type reaches: named types (stopping there),
// an unnamed interface's methods, and a named type's underlying type's, type arguments' and methods' objects. Its
// deep digest covers the own lines of every object it reaches: per strongly connected component of that graph (types
// refer to each other), the members' own lines and the deep digests of the components it reaches, computed once per
// unit and shared by every body (a per-body walk of the reachable types cost 24 s per unit on a large Go project's
// internal/analysis).
//
// The function's own name and ordinal are its key's too (a declaration of the same name elsewhere renumbers it).

// unitDecl is one package-level declaration or method of the unit: the node whose source a view holds, the file
// declaring it and, for a function, its declaration.
type unitDecl struct {
	node ast.Node
	file int // the unit's file (p.files index)
	fd   *ast.FuncDecl
}

// declsByObject is the unit's declarations by the object each declares, built on first use.
func (t *unitTrans) declsByObject() map[types.Object]unitDecl {
	if t.objDecls != nil {
		return t.objDecls
	}
	t.objDecls = map[types.Object]unitDecl{}
	for _, fi := range t.u.files {
		f := t.syntax[t.p.files[fi].Path]
		if f == nil {
			continue
		}
		for _, d := range f.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				if o := t.info.Defs[x.Name]; o != nil {
					t.objDecls[o] = unitDecl{node: x, file: fi, fd: x}
				}
			case *ast.GenDecl:
				for _, sp := range x.Specs {
					switch s := sp.(type) {
					case *ast.TypeSpec:
						if o := t.info.Defs[s.Name]; o != nil {
							t.objDecls[o] = unitDecl{node: s, file: fi}
						}
					case *ast.ValueSpec:
						// a constant's value can come from its group (iota, an omitted expression): the group is its spec
						for _, id := range s.Names {
							if o := t.info.Defs[id]; o != nil {
								t.objDecls[o] = unitDecl{node: x, file: fi}
							}
						}
					}
				}
			}
		}
	}
	return t.objDecls
}

// objectLine is object obj as a declaration (declHash's line): its object string, a constant's value, a type name's
// underlying type and methods.
func objectLine(obj types.Object) string {
	q := func(p *types.Package) string { return p.Path() }
	var line strings.Builder // a type may have thousands of methods
	line.WriteString(types.ObjectString(obj, q))
	if c, ok := obj.(*types.Const); ok {
		line.WriteString(" = " + c.Val().ExactString())
	}
	if tn, ok := obj.(*types.TypeName); ok {
		line.WriteString(" :: " + types.TypeString(tn.Type().Underlying(), q))
		if n, ok := tn.Type().(*types.Named); ok {
			for i := 0; i < n.NumMethods(); i++ {
				line.WriteString(" | " + types.ObjectString(n.Method(i), q))
			}
		}
	}
	return line.String()
}

// bodyView is function fd's view, as hashed lines in a stable order (each line's hash, sorted), and its shape (the
// same walk finds both).
func (t *unitTrans) bodyView(fd *ast.FuncDecl) ([][]byte, *bodyShape) {
	lines := map[string]bool{fmt.Sprintf("self %s %d", t.names[fd], t.ords[fd]): true}
	seen := map[types.Object]bool{}
	root := func(o types.Object) {
		if !seen[o] {
			seen[o] = true
			d := t.deep(o)
			lines[string(d[:])] = true
		}
	}
	inside := func(o types.Object) bool { return o.Pos() >= fd.Pos() && o.Pos() < t.end(fd) && o.Pkg() == t.pkg }
	reached := map[types.Type]bool{}
	typ := func(x types.Type) { reachObjects(x, reached, root) }
	shape := t.shapeOf(fd, func(n ast.Node) {
		switch x := n.(type) {
		case *ast.Ident:
			if o := t.info.Uses[x]; o != nil && !inside(o) {
				root(o)
			}
			if in, ok := t.info.Instances[x]; ok {
				typ(in.Type)
				for i := 0; i < in.TypeArgs.Len(); i++ {
					typ(in.TypeArgs.At(i))
				}
			}
		case *ast.SelectorExpr:
			if s := t.info.Selections[x]; s != nil {
				root(s.Obj())
				typ(s.Recv())
				typ(s.Type())
			}
		}
		if e, ok := n.(ast.Expr); ok {
			if tv, ok := t.info.Types[e]; ok && tv.Type != nil {
				typ(tv.Type)
			}
		}
	}, fd)
	if o := t.info.Defs[fd.Name]; o != nil {
		typ(o.Type()) // the receiver's and parameters' types: a method's receiver type's methods
	}
	keys := make([]string, 0, len(lines))
	for l := range lines {
		keys = append(keys, l)
	}
	sort.Strings(keys)
	out := make([][]byte, len(keys))
	for i, k := range keys {
		h := sha256.Sum256([]byte(k))
		out[i] = h[:]
	}
	return out, shape
}

// bodyShape is what a top-level callable's declarations and translation read of its body's structure: its closures'
// ordinals (closureOrdinals) and the nesting depth (nesting) of the callable and of each function literal in it. A
// function's view walk finds it (bodyView), so neither walks the body again for it.
type bodyShape struct {
	ords  map[ast.Node]uint32
	depth map[ast.Node]uint32 // by the callable's *ast.FuncDecl and by each *ast.FuncLit
}

// shapeWalk is one walk of a top-level callable's nodes for its shape; visit, when set, is called with every node.
type shapeWalk struct {
	t     *unitTrans
	shape *bodyShape
	stmts []ast.Node // the go and defer statements whose builtin the compiler wraps in a closure, in source order
	visit func(ast.Node)
}

// shapeVisitor is the walk at one node: owner is the callable whose nesting the node is in (nil outside any: a
// package variable's initialiser).
type shapeVisitor struct {
	w     *shapeWalk
	owner ast.Node
	nest  nesting
}

func (v shapeVisitor) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		return nil
	}
	probeVisit(n)
	if v.w.visit != nil {
		v.w.visit(n)
	}
	switch x := n.(type) {
	case *ast.FuncLit:
		v.w.shape.ords[x] = uint32(len(v.w.shape.ords) + 1)
		v.w.shape.depth[x] = 0
		return shapeVisitor{w: v.w, owner: x}
	case *ast.GoStmt, *ast.DeferStmt:
		if _, name := v.w.t.synthesizedBuiltin(x.(ast.Stmt)); name != "" {
			v.w.stmts = append(v.w.stmts, x)
		}
	}
	next, level := v.nest.enter(n)
	if level && v.owner != nil {
		v.w.shape.depth[v.owner] = max(v.w.shape.depth[v.owner], next.depth)
	}
	return shapeVisitor{w: v.w, owner: v.owner, nest: next}
}

// shapeOf walks the nodes of top-level callable owner (nil for a file's init scope) once and returns their shape.
func (t *unitTrans) shapeOf(owner ast.Node, visit func(ast.Node), nodes ...ast.Node) *bodyShape {
	w := &shapeWalk{t: t, shape: &bodyShape{ords: map[ast.Node]uint32{}, depth: map[ast.Node]uint32{}}, visit: visit}
	if owner != nil {
		w.shape.depth[owner] = 0
	}
	for _, n := range nodes {
		ast.Walk(shapeVisitor{w: w, owner: owner}, n)
	}
	for _, s := range w.stmts {
		w.shape.ords[s] = uint32(len(w.shape.ords) + 1)
	}
	return w.shape
}

// reachObjects calls add with each object type typ names directly: its named types and aliases (not what they stand
// for: those are the objects' own successors) and an unnamed interface's methods; seen are the types visited.
func reachObjects(typ types.Type, seen map[types.Type]bool, add func(types.Object)) {
	if typ == nil || seen[typ] {
		return
	}
	seen[typ] = true
	args := func(ta *types.TypeList) {
		for i := 0; ta != nil && i < ta.Len(); i++ {
			reachObjects(ta.At(i), seen, add)
		}
	}
	switch x := typ.(type) {
	case *types.Alias:
		add(x.Obj())
		args(x.TypeArgs())
	case *types.Named:
		add(x.Obj())
		args(x.TypeArgs())
	case *types.Pointer:
		reachObjects(x.Elem(), seen, add)
	case *types.Slice:
		reachObjects(x.Elem(), seen, add)
	case *types.Array:
		reachObjects(x.Elem(), seen, add)
	case *types.Map:
		reachObjects(x.Key(), seen, add)
		reachObjects(x.Elem(), seen, add)
	case *types.Chan:
		reachObjects(x.Elem(), seen, add)
	case *types.Tuple:
		for i := 0; i < x.Len(); i++ {
			reachObjects(x.At(i).Type(), seen, add)
		}
	case *types.Signature:
		reachObjects(x.Params(), seen, add)
		reachObjects(x.Results(), seen, add)
		if r := x.Recv(); r != nil {
			reachObjects(r.Type(), seen, add)
		}
	case *types.Struct:
		for i := 0; i < x.NumFields(); i++ {
			reachObjects(x.Field(i).Type(), seen, add)
		}
	case *types.Interface:
		for i := 0; i < x.NumMethods(); i++ {
			add(x.Method(i))
		}
		for i := 0; i < x.NumEmbeddeds(); i++ {
			reachObjects(x.EmbeddedType(i), seen, add)
		}
	case *types.TypeParam:
		reachObjects(x.Constraint(), seen, add)
	case *types.Union:
		for i := 0; i < x.Len(); i++ {
			reachObjects(x.Term(i).Type(), seen, add)
		}
	case *types.Basic:
	}
}

// ownView is object o's own lines (sorted) and the objects its type reaches (its successors).
func (t *unitTrans) ownView(o types.Object) (lines []string, succ []types.Object) {
	set := map[string]bool{"obj " + objectLine(o): true}
	seen := map[types.Type]bool{}
	added := map[types.Object]bool{}
	add := func(s types.Object) {
		if s != o && !added[s] {
			added[s] = true
			succ = append(succ, s)
		}
	}
	if o.Pkg() != nil {
		f, isFunc := o.(*types.Func)
		if isFunc || o.Parent() == o.Pkg().Scope() {
			set[fmt.Sprintf("sym %s %+v", o.Name(), t.objSym(o))] = true
		}
		switch x := o.(type) {
		case *types.Func:
			reachObjects(f.Type(), seen, add)
		case *types.TypeName:
			switch tt := x.Type().(type) {
			case *types.Named:
				if tt.Origin() != tt {
					add(tt.Origin().Obj())
				}
				reachObjects(tt.Underlying(), seen, add)
				for i := 0; i < tt.NumMethods(); i++ {
					add(tt.Method(i))
				}
			case *types.Alias:
				reachObjects(types.Unalias(tt), seen, add)
			default:
				reachObjects(x.Type(), seen, add)
			}
		default:
			reachObjects(o.Type(), seen, add)
		}
		if d, ok := t.declsByObject()[o]; ok && o.Pkg() == t.pkg {
			path := t.p.files[d.file].Path
			node := d.node
			if d.fd != nil {
				node = d.fd.Type // the signature, not the body
				set[fmt.Sprintf("func %s %d", t.names[d.fd], t.ords[d.fd])] = true
				if d.fd.Recv != nil {
					set["recv "+string(t.content[path][t.offset(d.fd.Recv.Pos()):t.offset(t.end(d.fd.Recv))])] = true
				}
			}
			src := t.content[path][t.offset(node.Pos()):t.offset(t.end(node))]
			set[fmt.Sprintf("decl %s %+v %s", path, t.p.headers[d.file].Facts, src)] = true
		}
	}
	for l := range set {
		lines = append(lines, l)
	}
	sort.Strings(lines)
	return lines, succ
}

// deepState is the unit's deep digests and the walk computing them (Tarjan's components over the objects' successors).
type deepState struct {
	digest map[types.Object][32]byte
	index  map[types.Object]int
	low    map[types.Object]int
	stack  []types.Object
	on     map[types.Object]bool
	lines  map[types.Object][]string
	succ   map[types.Object][]types.Object
	next   int
}

// deep is object o's deep digest: its component's members' own lines and the deep digests of the components they
// reach, computed once per unit.
func (t *unitTrans) deep(o types.Object) [32]byte {
	if t.deeps == nil {
		t.deeps = &deepState{digest: map[types.Object][32]byte{}, index: map[types.Object]int{}, low: map[types.Object]int{},
			on: map[types.Object]bool{}, lines: map[types.Object][]string{}, succ: map[types.Object][]types.Object{}}
	}
	ds := t.deeps
	if d, ok := ds.digest[o]; ok {
		return d
	}
	t.strongConnect(o)
	return ds.digest[o]
}

func (t *unitTrans) strongConnect(v types.Object) {
	ds := t.deeps
	ds.index[v], ds.low[v] = ds.next, ds.next
	ds.next++
	ds.stack = append(ds.stack, v)
	ds.on[v] = true
	ds.lines[v], ds.succ[v] = t.ownView(v)
	for _, w := range ds.succ[v] {
		if _, done := ds.digest[w]; done {
			continue
		}
		if _, visited := ds.index[w]; !visited {
			t.strongConnect(w)
			if low, open := ds.low[w]; open { // none for a w whose component is complete: v is in no cycle with it
				ds.low[v] = min(ds.low[v], low)
			}
		} else if ds.on[w] {
			ds.low[v] = min(ds.low[v], ds.index[w])
		}
	}
	if ds.low[v] != ds.index[v] {
		return
	}
	var members []types.Object
	for {
		w := ds.stack[len(ds.stack)-1]
		ds.stack = ds.stack[:len(ds.stack)-1]
		ds.on[w] = false
		members = append(members, w)
		if w == v {
			break
		}
	}
	in := map[types.Object]bool{}
	for _, m := range members {
		in[m] = true
	}
	var own, outside []string
	for _, m := range members {
		own = append(own, strings.Join(ds.lines[m], "\n"))
		for _, w := range ds.succ[m] {
			if !in[w] {
				d := ds.digest[w]
				outside = append(outside, string(d[:]))
			}
		}
	}
	sort.Strings(own)
	sort.Strings(outside)
	outside = slices.Compact(outside)
	h := sha256.New()
	for _, s := range own {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	h.Write([]byte{1})
	for _, s := range outside {
		h.Write([]byte(s))
	}
	var d [32]byte
	copy(d[:], h.Sum(nil))
	for _, m := range members {
		ds.digest[m] = d
		delete(ds.index, m)
		delete(ds.low, m)
		delete(ds.lines, m)
		delete(ds.succ, m)
	}
}
