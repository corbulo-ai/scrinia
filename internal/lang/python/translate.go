package python

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// fn is the translation of one callable: its module, its class (a method), its scope's symbols, its receiver's
// name, and its locals.
type fn struct {
	u     *unit
	m     *module
	cls   *class
	scope map[string][]string
	self  string // the receiver's name, while it holds the receiver throughout
	// rebound is the receiver's name when the body assigns or deletes it: a variable of the function, declared
	// holding the receiver, which every read and write of the name goes through (self is then empty)
	rebound string
	ids     map[string]ctree.LocalID
	types   map[string]*ctree.TypeRef
	top     bool               // the module's top level: its assigned names are the module's variables
	local   map[string]binding // the names the function's own import statements bind
	// handlers is the depth of except handlers being translated (a bare raise in one raises the caught value);
	// caughtNames are the names handlers bind at module level, read as the caught value inside their handler
	handlers    int
	caughtNames map[string]int
	fnc         *ctree.Func     // the callable whose body this is (the scope a decorator's application runs in)
	plains      map[*Node]bool  // plain's answers
	inClass     bool            // a class body's scope (classBody): a def there binds the class's name
	classRecv   string          // a class method's receiver's name: the class it is called on
	valued      *class          // the declared class whose body's scope this is, whose values it writes (class_values.go)
	def         *Node           // the def whose body this is; nil at a module's top level
	objects     int             // the objects held in a local while they are made (madeLocal)
	classStores map[string]bool // storesOnClass's answers
}

func site(n *Node) ctree.Site { return ctree.Site{Start: n.S, End: n.E} }

// translate is a module's checked tree: its classes with their methods and fields, its functions, its variables,
// and its top level as the module's initialiser.
func (u *unit) translate(m *module) *ctree.File {
	f := &ctree.File{Path: m.path, Imports: u.fileImports(m), ImportsStated: true, SignaturesStated: true, ReferenceObjects: true}
	// the classes of the module's scope, also those in an if, a try or the main guard: declared first, so a class
	// statement translated below (the main guard's block among them) finds its methods' callables and its type
	for _, s := range moduleClasses(m) {
		f.Types = append(f.Types, u.typeDecl(m, u.classNode[s], s))
	}
	var top []*Node
	mains := uint32(0) // the main guards read so far
	for _, s := range m.doc.Module.List("body") {
		switch s.C {
		case "FunctionDef", "AsyncFunctionDef":
			f.Funcs = append(f.Funcs, u.function(m, nil, s))
			top = append(top, s) // its decorators and defaults run when the def runs (defStmt)
		case "ClassDef":
			top = append(top, s) // the class statement runs its body and binds the class (classStmt)
		case "If":
			if isMainGuard(s.Node("test")) {
				f.Funcs = append(f.Funcs, u.mainBlock(m, s, mains))
				mains++
				top = append(top, s.List("orelse")...) // what runs when the module is imported instead
				continue
			}
			top = append(top, s)
		default:
			top = append(top, s)
		}
	}
	names := make([]string, 0, len(m.names))
	for name := range m.names {
		names = append(names, name)
	}
	sort.Strings(names)
	decls := moduleAssignments(m)
	for _, name := range names {
		if b := m.names[name]; b.kind == kGlobal && m.defined[name] == b { // a variable it imports is another module's
			vis := m.visibility(nil, name)
			g := &ctree.Global{Name: b.qn, Type: ctree.Unknown(model.ReasonMissingType), Exported: true, Outside: u.outside(m, vis), Visibility: vis}
			if b.qn == heldBy(m, name) {
				// code outside is not taken to store another function in it, as it is not in the name of a def with no
				// decorator (kFunction): outside code calls the function, which is declared itself
				g.Site, g.Outside = m.heldSite(name), false
			} else if a, ok := decls[name]; ok {
				g.Site, g.Value, g.ReadOnly = a.site, a.value, a.final
			}
			f.Globals = append(f.Globals, g)
		}
	}
	end := uint32(0)
	if len(top) > 0 {
		end = top[len(top)-1].E
	}
	// the module's body is named init:<module>: a def x of package p and the sub-package or module p.x both have the
	// dotted name p.x, and a callable's name is its key
	init := &ctree.Func{Name: "init:" + m.name, Kind: model.CallablePackageInit, Role: model.RoleInit, Result: ctree.Basic(model.BasicVoid, 0),
		Site: ctree.Site{Start: 0, End: end}}
	x := &fn{u: u, m: m, scope: m.doc.Scope, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}, top: true,
		caughtNames: map[string]int{}, fnc: init}
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(m.doc.Module)}
	for _, s := range top {
		body.List = append(body.List, x.stmt(s))
	}
	init.Body = body
	f.Funcs = append(f.Funcs, init)
	f.Globals = append(f.Globals, u.defaultGlobals(m)...)
	f.Globals = append(f.Globals, u.valueGlobals(m)...)
	return f
}

// function is a module function or a method of c: its parameters (a method's first is its receiver), its locals
// declared up front (a Python local belongs to the whole function), and its body. A method is an instance method
// unless staticmethod or classmethod makes it otherwise.
func (u *unit) function(m *module, c *class, n *Node) *ctree.Func {
	vis := m.visibility(c, n.Str("name"))
	f := &ctree.Func{Name: m.name + "." + n.Str("name"), Kind: model.CallableFunction, Site: site(n), Exported: true, Outside: u.outside(m, vis),
		Visibility: vis, Role: u.testRole(m, c, n.Str("name"))}
	x, params := u.defScope(m, c, n)
	x.fnc = f
	u.funcOf[n] = f
	if c != nil {
		f.Name, f.Owner, f.Kind, f.Virtual = n.Str("name"), c.qn, model.CallableMethod, true
		if f.Name == "__init__" {
			f.Kind, f.Virtual = model.CallableConstructor, false
		}
		f.Instance = x.self != "" || x.rebound != ""
	}
	f.Ord = u.defOrd[n]
	x.fill(f, n, params)
	if u.isOverloadStub(m, n) {
		f.Body = nil // a type checker's signature: declared, never run
	}
	return f
}

// defScope is the scope of def n, a module function or a method of c, and the parameters a call's arguments bind: a
// method's without its receiver.
func (u *unit) defScope(m *module, c *class, n *Node) (x *fn, params []*Node) {
	x = &fn{u: u, m: m, cls: c, scope: n.Scope, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}, caughtNames: map[string]int{},
		def: n, local: map[string]binding{}}
	params = positional(n)
	if c != nil && len(params) > 0 && !u.decoratedBy(m, n, "staticmethod") { // a classmethod's receiver is its class (cls)
		if recv := params[0].Str("arg"); has(n.Scope[recv], "assigned") {
			x.rebound = recv
		} else {
			x.self = recv
		}
		if classReceivers[n.Str("name")] || u.decoratedBy(m, n, "classmethod") {
			x.classRecv = x.self
		}
		params = params[1:]
	}
	for name, ss := range u.importsOf(m, n.List("body")) {
		if has(n.Scope[name], "assigned") {
			continue // also assigned in the function: a variable the import statement writes (importAssign)
		}
		x.local[name] = u.bindingOf(&module{name: m.name, defined: map[string]binding{}}, name, ss)
	}
	return x, params
}

// classReceivers are the methods the language gives the class without a decorator (reference, "Customizing class
// creation", "Emulating generic types", object.__new__).
var classReceivers = map[string]bool{"__new__": true, "__init_subclass__": true, "__class_getitem__": true}

// decoratedBy reports a def decorated by the builtin named name (staticmethod, classmethod), which no name of the
// module shadows.
func (u *unit) decoratedBy(m *module, n *Node, name string) bool {
	for _, d := range n.List("decorator_list") {
		if d.C == "Name" && d.Str("id") == name && u.unbound(m, nil, name) {
			return true
		}
	}
	return false
}

// restParams are the parameters of n no positional argument binds by its place: *args, the keyword-only ones, **kwargs.
func restParams(n *Node) []*Node {
	args := n.Node("args")
	var out []*Node
	if v := args.Node("vararg"); v != nil {
		out = append(out, v)
	}
	out = append(out, args.List("kwonlyargs")...)
	if k := args.Node("kwarg"); k != nil {
		out = append(out, k)
	}
	return out
}

// paramTypes are the types of params, n's positional parameters, and of its others (restParams); x's names have them.
func (x *fn) paramTypes(n *Node, params []*Node) map[*Node]*ctree.TypeRef {
	args, out, defaults := n.Node("args"), map[*Node]*ctree.TypeRef{}, map[*Node]*Node{}
	for _, pd := range paramDefaults(n) {
		defaults[pd.param] = pd.value
	}
	for _, p := range append(slices.Clone(params), restParams(n)...) {
		t := x.u.annot(x.m, x.local, p.Node("annotation"))
		if p.Node("annotation") == nil && p.Str("arg") == "request" && x.m.readsRequests() {
			t = ctree.PointerTo(ctree.LibraryNamed(pyPkg("django.http"), "HttpRequest"))
		}
		if d := defaults[p]; d != nil && p.Node("annotation") == nil {
			if dt := x.containerDefault(d); dt != nil {
				t = dt
			}
		}
		switch p {
		case args.Node("vararg"): // the extra positional arguments, a tuple: a sequence of the values
			t = ctree.SliceOf(unknownType())
		case args.Node("kwarg"): // the extra keyword arguments, a dict from their names to the values
			t = ctree.MapOf(ctree.Basic(model.BasicString, 0), unknownType())
		}
		if t.Kind != ctree.TypeUnknown {
			x.types[p.Str("arg")] = t
		}
		out[p] = t
	}
	return out
}

// fill gives callable f (function, method or closure node n) its parameters, result, flags and body: the
// function's locals declared up front, then its statements. A signature's forms the index does not model
// (keyword-only and positional-only parameters, *args, **kwargs, a closure's defaults) are recorded open in the body;
// a declared def's parameters with defaults are bound to the argument or the default's one value (defaults.go).
func (x *fn) fill(f *ctree.Func, n *Node, params []*Node) {
	u, m := x.u, x.m
	defaults := positionalDefaults(n)
	types := x.paramTypes(n, params)
	for _, p := range params {
		t := types[p]
		cp := &ctree.Param{Name: p.Str("arg"), Local: x.id(p.Str("arg")), Type: t, Site: site(p)}
		if d, ok := defaults[p]; ok {
			cp.Kind, cp.Default, cp.DefaultValue = model.ParamOptional, true, literalValue(d)
		}
		f.Params = append(f.Params, cp)
	}
	f.SignatureParams = x.signatureParams(n)
	f.Doc = docstring(n)
	f.Result = u.annot(m, x.local, n.Node("returns"))
	f.Async = n.C == "AsyncFunctionDef"
	f.Generator = lazyCall(n)
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n)}
	held := u.defaultsHeld(n)
	// *args, keyword-only parameters and **kwargs are the function's variables, bound by a call's extra positional
	// arguments and its keyword arguments, which the index does not bind: each holds a value it does not fix
	for _, p := range restParams(n) {
		name, t := p.Str("arg"), types[p]
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: site(p), Local: &ctree.Local{Name: name, ID: x.id(name),
			Type: t, Site: site(p), Init: &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(p), Row: u.l.byName[n.C],
				Reason: model.ReasonUnsupportedConstruct, Type: t}}})
	}
	body.List = append(body.List, x.defaultBindings(n, held)...)
	x.inferLocals(n)
	if x.rebound != "" {
		at := site(positional(n)[0]) // the receiver parameter
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: x.rebound, ID: x.id(x.rebound),
			Type: unknownType(), Site: at, Init: &ctree.Expr{Kind: ctree.ExprThis, Site: at, Type: ctree.PointerTo(ctree.Named(x.cls.qn))}}})
	}
	locals := make([]string, 0, len(n.Scope))
	for name, flags := range n.Scope {
		if _, imported := x.local[name]; has(flags, "local") && !has(flags, "parameter") && !has(flags, "global") && !imported {
			locals = append(locals, name)
		}
	}
	sort.Strings(locals)
	for _, name := range locals {
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: site(n),
			Local: &ctree.Local{Name: name, ID: x.id(name), Type: x.typeOfLocal(name), Site: site(n)}})
	}
	if n.C == "Lambda" {
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtReturn, Site: site(n.Node("body")), X: x.expr(n.Node("body"))})
	} else {
		for _, s := range n.List("body") {
			body.List = append(body.List, x.stmt(s))
		}
	}
	f.Body = body
}

// yields reports a function whose own body (not a nested scope's) yields: calling it makes a generator.
// lazyCall reports whether a call of def n runs nothing of its body (model.LazyCall, set as DeclGenerator): a generator
// function's call returns a generator, a coroutine function's (async def, Language Reference 8.8.1) a coroutine;
// either runs the body as it is stepped or awaited.
func lazyCall(n *Node) bool { return n.C == "AsyncFunctionDef" || yields(n) }

func yields(n *Node) bool {
	found := false
	var visit func(c *Node)
	visit = func(c *Node) {
		switch c.C {
		case "Yield", "YieldFrom":
			found = true
		case "FunctionDef", "AsyncFunctionDef", "Lambda", "ClassDef", "ListComp", "SetComp", "DictComp", "GeneratorExp":
			return
		}
		for _, k := range c.Children() {
			visit(k)
		}
	}
	if n.C == "Lambda" {
		visit(n.Node("body"))
		return found
	}
	for _, s := range n.List("body") {
		visit(s)
	}
	return found
}

func (x *fn) id(name string) ctree.LocalID {
	if id, ok := x.ids[name]; ok {
		return id
	}
	id := ctree.LocalID(len(x.ids) + 1)
	x.ids[name] = id
	return id
}

func (x *fn) typeOfLocal(name string) *ctree.TypeRef {
	if t, ok := x.types[name]; ok {
		return t
	}
	return ctree.Unknown(model.ReasonMissingType)
}

// inferLocals types the function's locals: one bound exactly once — by any binding form (bindings.go), counting
// a nested function's nonlocal stores — and that by a plain assignment from a value whose type the source fixes (a
// constructor of the unit, a call with a declared result, a literal), or by a with statement's as from a manager
// whose __enter__ (__aenter__) declares its result (enterType), holds that wherever it is read; an annotated local
// holds what its annotation declares.
func (x *fn) inferLocals(n *Node) {
	if n.C == "Lambda" {
		return // a lambda binds no local but its parameters
	}
	count, _ := bindingCounts(n.List("body"))
	inPlace := inPlaceCounts(n.List("body"))
	walk(n, func(s *Node) { // a nested function's nonlocal store binds this function's variable too
		if s != n && (s.C == "FunctionDef" || s.C == "AsyncFunctionDef" || s.C == "Lambda") {
			for name, flags := range s.Scope {
				if has(flags, "nonlocal") && has(flags, "assigned") {
					count[name]++
				}
			}
		}
	})
	declared := map[string]*ctree.TypeRef{}
	holds := func(name string, t *ctree.TypeRef) { // at once: a later assignment may be of what this one holds (p = Path(d); q = p / name)
		if t.Kind != ctree.TypeUnknown && boundOnce(name, t, count, inPlace) {
			x.types[name] = t
		}
	}
	scopeWalk(n.List("body"), func(s *Node) {
		switch s.C {
		case "Assign":
			targets := s.List("targets")
			if len(targets) == 1 && targets[0].C == "Name" {
				if v := s.Node("value"); v != nil && v.C != "Name" {
					holds(targets[0].Str("id"), x.typeOf(v))
				}
			}
		case "AnnAssign":
			if t := s.Node("target"); t.C == "Name" {
				dt := x.u.annot(x.m, x.local, s.Node("annotation"))
				declared[t.Str("id")] = dt
				if v := s.Node("value"); v != nil && v.C != "Name" && dt.Kind == ctree.TypeUnknown {
					holds(t.Str("id"), x.typeOf(v)) // the annotation names no type (Final), or none that is read
				}
			}
		case "With", "AsyncWith": // with m as v: v is what the manager's __enter__ (__aenter__) gives
			for _, it := range s.List("items") {
				if v := it.Node("optional_vars"); v != nil && v.C == "Name" {
					holds(v.Str("id"), x.enterType(it.Node("context_expr"), s.C == "AsyncWith"))
				}
			}
		}
	})
	for name, t := range declared { // an annotation declares the local's type wherever it is assigned
		if t.Kind != ctree.TypeUnknown {
			x.types[name] = t
		}
	}
}

// global is what a name binds outside the function's own variables: the function's imports, then the module's
// names.
func (x *fn) global(name string) (binding, bool) {
	if b, ok := x.local[name]; ok {
		return b, true
	}
	b, ok := x.u.nameIn(x.m, name)
	if (!ok || b.kind == kNone) && x.m.starLib { // a library's star import may bind it, shadowing a builtin
		return binding{kind: kDynamic, qn: x.m.name + "." + name}, true
	}
	return b, ok && b.kind != kNone
}

func (x *fn) opaque(n *Node, row uint16, why model.Reason, ins []*Node) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(n), Row: row, Reason: why, Type: ctree.Unknown(model.ReasonMissingType), Args: x.exprs(ins),
		Call: row == rowDynamicCall}
}

// exprs translates the expression nodes among ns (statements and other nodes are left to their owners).
func (x *fn) exprs(ns []*Node) []*ctree.Expr {
	var out []*ctree.Expr
	for _, n := range ns {
		if n != nil && x.u.l.isExpr[n.C] {
			out = append(out, x.expr(n))
		}
	}
	return out
}

func (x *fn) block(ns []*Node, at ctree.Site) *ctree.Stmt {
	s := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at}
	for _, n := range ns {
		s.List = append(s.List, x.stmt(n))
	}
	return s
}

// positional are a def's or lambda's positional parameters in order: the positional-only ones, then the others.
func positional(n *Node) []*Node {
	args := n.Node("args")
	return append(append([]*Node(nil), args.List("posonlyargs")...), args.List("args")...)
}
