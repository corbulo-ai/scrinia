package ruby

import (
	"math"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// selfKind is what self is in a body: an instance of a class (cls; for a singleton class, the class object), the
// class object of a class body run where the file is loaded (cls), or nothing the source fixes (the top level's main
// object, a block a DSL runs).
type selfKind uint8

const (
	selfNone selfKind = iota
	selfInstance
	selfClass
)

// pscope is one of Prism's local scopes (a program, a class body, a def, a block or lambda) as translated: the
// callable holding its locals and their ids there, and the enclosing scope a block sees.
type pscope struct {
	fn    *fn
	ids   map[string]ctree.LocalID
	types map[string]*ctree.TypeRef
	up    *pscope
	root  *Node
	// writes are its locals' assignments, made when one is first asked for the query it holds
	writes map[string][]write
	// records are the models whose records its locals hold, by name, as far as they were asked for (nil: not known)
	records map[string]*ns
	// barrier: the enclosing scopes are not closed over (define_method's block is a method body: what it reads of
	// the class body's locals is not modelled)
	barrier bool
	it      ctree.LocalID // the block's it parameter (0: none)
}

type capKey struct {
	s    *pscope
	name string
}

// fn is the translation of one callable.
type fn struct {
	yields *ctree.TypeRef // the class of what the call being translated gives its block (opens); nil: not known
	u      *unit
	f      *pfile
	fnc    *ctree.Func
	parent *fn // a closure's enclosing callable
	next   ctree.LocalID
	scope  *pscope
	self   selfKind
	cls    *ns
	lex    *lexScope
	method *method // the method whose body this is, or which a closure is written in (nil: none)
	// blockScope is the scope of the method whose block yield calls (its parameter 0, named blockName there); nil:
	// none (the top level, a class body, define_method's body)
	blockScope *pscope
	sclass     bool // in a class << obj body, where attr_reader and kin declare
	closure    bool
	lambda     bool
	this       bool // a closure capturing the receiver
	caps       map[capKey]int
	// handlers is the depth of rescue clauses translated (a bare raise in one raises again)
	handlers int
	loops    []string // the labels of the enclosing loops, innermost last
	redo     string   // the label a redo here starts again: the innermost loop's or block's body ("": it has no redo)
	retry    string   // the label of the enclosing begin whose rescue clause a retry here runs again ("": none)
	// lambdaBody: a lambda's block or define_method's, which a break leaves as a next does, with its value
	lambdaBody bool
	condition  bool // it is the condition of an association, or stands in one: a query there is that of whoever asks for the association
	labels     *int
	// nonLocal: a return (or break) in this block ends the method it is written in (or the call it is passed to)
	nonLocalReturn, nonLocalBreak bool
	destructured                  map[*Node]ctree.LocalID // a parenthesised parameter's own local
	sigParams                     map[*Node]*ctree.Param
	// sent are the calls whose statement was written (records.go); kept, what was evaluated for it already
	sent map[*Node]bool
	kept map[*Node]func() *ctree.Expr
	// assigned are the attributes set so far, by the variable that holds the record (assigns in record_columns.go)
	assigned map[string][]string
}

// translate is a file's checked tree: the classes, modules and singleton classes first defined in it, the methods it
// defines, its constants and the program's variables first named in it, and its top level as the file's initialiser.
func (u *unit) translate(f *pfile) *ctree.File {
	out := &ctree.File{Path: f.path, SignaturesStated: true}
	types := map[*ns]*ctree.Type{}
	for _, c := range f.types {
		for _, k := range []*ns{c, c.meta} {
			t := u.typeDecl(k)
			types[k] = t
			out.Types = append(out.Types, t)
		}
		out.Globals = append(out.Globals, &ctree.Global{Name: constGlobal(c.qn), Type: classType(c), Exported: true, Outside: true,
			Visibility: model.VisibilityPublic, ReadOnly: true, Site: c.site})
	}
	for _, m := range f.methods {
		fc := u.methodFunc(m)
		if t := types[m.owner]; t != nil {
			t.Methods = append(t.Methods, fc)
			continue
		}
		out.Funcs = append(out.Funcs, fc)
	}
	for _, qn := range u.lists().consts[f.path] {
		c := u.consts[qn]
		g := &ctree.Global{Name: constGlobal(qn), Type: unknown(), Exported: true, Outside: true, Visibility: model.VisibilityPublic, Site: c.site}
		if c.typ != nil {
			g.Type = c.typ
		}
		if !c.many && c.val != nil {
			g.Value = literal(c.val)
		}
		out.Globals = append(out.Globals, g)
	}
	for _, name := range u.lists().globals[f.path] {
		out.Globals = append(out.Globals, &ctree.Global{Name: name, Type: unknown(), Exported: true, Outside: true,
			Visibility: model.VisibilityPublic})
	}
	for _, c := range f.types {
		for _, name := range sortedNames(c.cvars) {
			if r := u.ivarRep[ivarKey{c, name}]; r.ns == c {
				out.Globals = append(out.Globals, &ctree.Global{Name: c.qn + "::" + name, Type: unknown(), Exported: true,
					Visibility: model.VisibilityPrivate, Site: c.site})
			}
		}
	}
	out.Imports, out.ImportsStated = u.imports(f)
	out.ReferenceObjects = true
	init, mains := u.initFunc(f)
	out.Funcs = append(out.Funcs, init)
	out.Funcs = append(out.Funcs, mains...)
	return out
}

// constGlobal is the global holding constant qn: Ruby's absolute path of it (::A::B), which no type or method of the
// program is named.
func constGlobal(qn string) string { return "::" + qn }

func unknown() *ctree.TypeRef { return ctree.Unknown(model.ReasonMissingType) }

// literal is the ExprLit of literal node n (nil: n is no literal, or a string of bytes no UTF-8 text holds).
func literal(n *Node) *ctree.Expr {
	at := site(n)
	switch n.T {
	case "IntegerNode":
		s, _ := n.Num("value")
		e := &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Integer"), Lit: model.LitInt, Text: s}
		if v, ok := n.Int("value"); ok {
			e.Bits = uint64(v)
		}
		return e
	case "FloatNode":
		s, _ := n.Num("value")
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil // Infinity, NaN: written as a name
		}
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Float"), Lit: model.LitFloat, Text: s, Bits: math.Float64bits(f)}
	case "StringNode", "SymbolNode":
		if n.Lossy { // bytes no UTF-8 text holds: the value is not the replaced reading the emitter wrote
			return nil
		}
	}
	switch n.T {
	case "StringNode":
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("String"), Lit: model.LitString, Text: n.Str("unescaped")}
	case "SymbolNode":
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Symbol"), Lit: model.LitString, Text: n.Str("unescaped")}
	case "NilNode":
		return nilLit(at)
	case "TrueNode", "FalseNode":
		e := &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("TrueClass"), Lit: model.LitBool, Text: "true", Bits: 1}
		if n.T == "FalseNode" {
			e.Type, e.Text, e.Bits = libType("FalseClass"), "false", 0
		}
		return e
	}
	return nil
}

func nilLit(at ctree.Site) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("NilClass"), Lit: model.LitNil, Text: "nil"}
}

// typeDecl is class, module or singleton class c: its bases as written (prepends, includes, superclass), its
// instance variables, and its method set.
func (u *unit) typeDecl(c *ns) *ctree.Type {
	t := &ctree.Type{Name: c.qn, Site: c.site, Nominal: true, Outside: u.derivable(c), NominalMembers: true, MixesIn: true, Visibility: model.VisibilityPublic,
		Abstract: c.module, MethodSetOpen: true}
	// a module the superclass's ancestors have is not included again (Ruby's include skips it: ancestors)
	above := map[*ns]bool{}
	host := c
	if c.of != nil {
		host = c.of
	}
	if s, ok := u.superOf(host); ok && s.ns != nil {
		sup := s.ns
		if c.of != nil {
			sup = s.ns.meta
		}
		for _, a := range u.ancestors(sup) {
			if a.ns != nil {
				above[a.ns] = true
			}
		}
	}
	front := true // a module is prepended whatever the superclass has
	base := func(r *cref) {
		if r.n == nil {
			return
		}
		switch tg := u.resolve(r.lex, r.n); {
		case tg.ns != nil && above[tg.ns] && !front:
		case tg.ns != nil:
			t.Bases = append(t.Bases, ctree.Base{Name: tg.ns.qn, Site: site(r.n)})
		case tg.lib != "":
			t.Bases = append(t.Bases, ctree.Base{Name: tg.lib, Pkg: Lib, Site: site(r.n)})
		}
	}
	for i := len(c.prepends) - 1; i >= 0; i-- {
		base(c.prepends[i])
	}
	for _, s := range u.concernSides(c, true) {
		if !above[s] {
			t.Bases = append(t.Bases, ctree.Base{Name: s.qn, Site: c.site})
		}
	}
	for i := range t.Bases {
		t.Bases[i].Before = true
	}
	front = false
	for _, s := range u.concernSides(c, false) {
		if !above[s] {
			t.Bases = append(t.Bases, ctree.Base{Name: s.qn, Site: c.site})
		}
	}
	for i := len(c.includes) - 1; i >= 0; i-- {
		base(c.includes[i])
	}
	if s, ok := u.superOf(host); ok {
		switch {
		case s.ns != nil && c.of != nil:
			t.Bases = append(t.Bases, ctree.Base{Name: s.ns.meta.qn, Site: c.site})
		case s.ns != nil:
			t.Bases = append(t.Bases, ctree.Base{Name: s.ns.qn, Site: c.site})
		case s.lib != "" && c.of != nil:
			t.Bases = append(t.Bases, ctree.Base{Name: metaName(s.lib), Pkg: Lib, Site: c.site})
		case s.lib != "":
			t.Bases = append(t.Bases, ctree.Base{Name: s.lib, Pkg: Lib, Site: c.site})
		}
		if p := u.libParent(s.lib); p != nil { // the program's class above the library's
			if c.of != nil {
				p = p.meta
			}
			t.Bases = append(t.Bases, ctree.Base{Name: p.qn, Site: c.site})
		}
	} else if c.of != nil {
		t.Bases = append(t.Bases, ctree.Base{Name: "Module", Pkg: Lib, Site: c.site})
	}
	for _, name := range sortedNames(c.ivars) {
		if r := u.ivarRep[ivarKey{c, name}]; r.ns == c {
			ty := u.ivarTypes[r]
			if ty == nil {
				ty = unknown()
			}
			t.Fields = append(t.Fields, &ctree.Field{Name: name, Type: ty, Site: c.site, Visibility: model.VisibilityPrivate})
		}
	}
	names := map[string]bool{}
	for _, a := range u.ancestors(c) {
		if a.ns != nil {
			for name := range a.ns.methods {
				names[name] = true
			}
		}
	}
	for _, name := range sortedNames(names) {
		if fd := u.lookup(c, name, 0, false); fd.m != nil && fd.m.owner != nil {
			t.MethodSet = append(t.MethodSet, ctree.MethodRef{Name: name, Owner: fd.m.owner.qn, Ord: fd.m.ord})
		}
	}
	return t
}

// newFn is a translation of callable fc in file f.
func (u *unit) newFn(f *pfile, fc *ctree.Func, lex *lexScope) *fn {
	return &fn{u: u, f: f, fnc: fc, lex: lex, caps: map[capKey]int{}, sent: map[*Node]bool{}, kept: map[*Node]func() *ctree.Expr{}, labels: new(int), destructured: map[*Node]ctree.LocalID{},
		sigParams: map[*Node]*ctree.Param{}}
}

// id is a fresh local of x.
func (x *fn) id() ctree.LocalID {
	x.next++
	return x.next
}

// label is a fresh label of the callable.
func (x *fn) label(kind string) string {
	*x.labels++
	return kind + strconv.Itoa(*x.labels)
}

// openScope opens Prism scope root (its locals list) in x: each local gets an id; the ones no parameter binds are
// declared, holding nil (a local read before its assignment is nil), by the statements returned.
func (x *fn) openScope(root *Node, params map[string]ctree.LocalID, barrier bool) []*ctree.Stmt {
	s := &pscope{fn: x, ids: map[string]ctree.LocalID{}, up: x.scope, barrier: barrier, types: x.u.scopeTypes(x.lex, root), root: root}
	x.scope = s
	for k, v := range params {
		s.ids[k] = v
	}
	var decl []*ctree.Stmt
	for _, name := range root.Strs("locals") {
		if _, ok := s.ids[name]; ok {
			continue
		}
		id := x.id()
		s.ids[name] = id
		ty := s.types[name]
		if ty == nil {
			ty = unknown()
		}
		at := site(root)
		decl = append(decl, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: name, ID: id, Type: ty, Init: nilLit(at), Site: at}})
	}
	return decl
}

func (x *fn) closeScope() { x.scope = x.scope.up }

// local is the variable name at Prism depth depth (0: this scope): a local of x, one of an enclosing callable's
// captured by reference (write: the closure writes it), or nil when a barrier hides it.
func (x *fn) local(at *Node, name string, depth int, write bool) *ctree.Expr {
	s := x.scope
	for i := 0; i < depth; i++ {
		if s == nil || s.barrier {
			return nil
		}
		s = s.up
	}
	if s == nil {
		at.doc.fail("%s at %d: local %s at depth %d is in no scope", at.T, at.S, name, depth)
		return nil
	}
	id, ok := s.ids[name]
	if !ok {
		id = s.fn.id()
		s.ids[name] = id
	}
	if s.fn != x {
		id = x.capture(s, name, write)
	}
	t := s.types[name]
	if t == nil {
		t = unknown()
	}
	return &ctree.Expr{Kind: ctree.ExprLocal, Site: site(at), Type: t, Local: id}
}

// capture is x's id of local name of scope s, an enclosing callable's: captured by reference through every closure
// between them.
func (x *fn) capture(s *pscope, name string, write bool) ctree.LocalID {
	k := capKey{s, name}
	if i, ok := x.caps[k]; ok {
		if write && !x.fnc.Captures[i].Written {
			x.fnc.Captures[i].Written = true
			if s.fn != x.parent {
				x.parent.capture(s, name, true)
			}
		}
		return x.fnc.Captures[i].Inner
	}
	outer := s.ids[name]
	if s.fn != x.parent {
		outer = x.parent.capture(s, name, write)
	}
	inner := x.id()
	t := s.types[name]
	if t == nil {
		t = unknown()
	}
	x.caps[k] = len(x.fnc.Captures)
	x.fnc.Captures = append(x.fnc.Captures, ctree.Capture{Outer: outer, Inner: inner, Name: name, Type: t, ByRef: true, Written: write,
		Site: x.fnc.Site})
	return inner
}

// selfExpr is self at at: the receiver, the class object a class body runs with, or an opaque value.
func (x *fn) selfExpr(at ctree.Site) *ctree.Expr {
	switch x.self {
	case selfInstance:
		x.needThis()
		return &ctree.Expr{Kind: ctree.ExprThis, Site: at, Type: ctree.PointerTo(ctree.Named(x.cls.qn))}
	case selfClass:
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: classType(x.cls), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: constGlobal(x.cls.qn)}}
	}
	return x.opaqueValue(at, rowSelfObject, model.ReasonMissingType)
}

// needThis makes a closure capture the receiver of the method it is written in.
func (x *fn) needThis() {
	if !x.closure || x.this {
		return
	}
	x.this = true
	x.parent.needThis()
	x.fnc.Captures = append(x.fnc.Captures, ctree.Capture{This: true, Name: "self", ByRef: true, Type: ctree.PointerTo(ctree.Named(x.cls.qn)),
		Site: x.fnc.Site})
}

// selfType is the class whose instance self is (nil: none fixed).
func (x *fn) selfType() *ns {
	switch x.self {
	case selfInstance:
		return x.cls
	case selfClass:
		return x.cls.meta
	}
	return nil
}

func (x *fn) opaqueValue(at ctree.Site, row uint16, why model.Reason, args ...*ctree.Expr) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: row, Reason: why, Type: unknown(), Args: args}
}

// scopeTypes types the locals of Prism scope root assigned only values of one class (staticType), every assignment
// in it and in its blocks counted; a parameter or any other assignment form leaves a local untyped.
func (u *unit) scopeTypes(lex *lexScope, root *Node) map[string]*ctree.TypeRef {
	out := map[string]*ctree.TypeRef{}
	none := map[string]bool{}
	var walk func(n *Node, depth int64)
	walk = func(n *Node, depth int64) {
		if n == nil {
			return
		}
		switch n.T {
		case "DefNode", "ClassNode", "ModuleNode", "SingletonClassNode":
			if n != root {
				return
			}
		case "BlockNode", "LambdaNode":
			if n != root {
				for _, c := range children(n) {
					walk(c, depth+1)
				}
				return
			}
		case "LocalVariableWriteNode", "LocalVariableOperatorWriteNode", "LocalVariableOrWriteNode", "LocalVariableAndWriteNode",
			"LocalVariableTargetNode":
			if d, _ := n.Int("depth"); d == depth {
				name := n.Str("name")
				var t *ctree.TypeRef
				if n.T == "LocalVariableWriteNode" {
					t = u.staticType(lex, n.N("value"))
				}
				if prev, ok := out[name]; t == nil || ok && !sameType(prev, t) {
					none[name] = true
				} else {
					out[name] = t
				}
			}
		case "RequiredParameterNode", "OptionalParameterNode", "RestParameterNode", "KeywordRestParameterNode",
			"RequiredKeywordParameterNode", "OptionalKeywordParameterNode", "BlockParameterNode", "BlockLocalVariableNode":
			if depth == 0 {
				none[n.Str("name")] = true
			}
		}
		for _, c := range children(n) {
			walk(c, depth)
		}
	}
	walk(root, 0)
	for name := range none {
		delete(out, name)
	}
	return out
}
