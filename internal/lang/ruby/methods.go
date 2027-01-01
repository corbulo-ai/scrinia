package ruby

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// methodFunc is method m's callable: a method of its owner (a top-level def: the function Object#name of the
// program), taking its block as parameter 0, then its positional parameters. Every method
// may be called by code outside the repository (Outside), a private one too: private stops no subclass calling it
// with an implicit receiver, nor send, nor a reopening of its class, and any Ruby class can be subclassed or reopened
// by code the checkout does not hold.
func (u *unit) methodFunc(m *method) *ctree.Func {
	fc := &ctree.Func{Name: m.name, Kind: model.CallableMethod, Instance: true, Virtual: true, Exported: true, Visibility: m.vis,
		Site: m.site, Ord: m.ord, Result: unknown(), Outside: true}
	if m.owner == nil {
		fc.Name, fc.Kind, fc.Instance, fc.Virtual, fc.Outside = "Object#"+m.name, model.CallableFunction, false, false, true
	} else {
		fc.Owner = m.owner.qn
		if m.name == "initialize" && m.owner.of == nil {
			// private as Ruby makes every initialize, but run by Class#new, which any code may call on the class: code
			// outside the repository constructs its objects with arguments the index does not see
			fc.Kind, fc.Virtual, fc.Outside = model.CallableConstructor, false, true
		}
	}
	m.fn = fc
	x := u.newFn(m.file, fc, m.lex)
	x.method = m
	if m.owner != nil && !m.loose {
		x.self, x.cls = selfInstance, m.owner
	}
	fc.Role = u.testRole(m)
	t := m
	for t.kind == mAlias && t.at != nil {
		t = t.at
	}
	t.file.alone(fc, func() {
		switch t.kind {
		case mDef:
			x.def(t.node)
		case mReader, mWriter:
			x.accessor(t)
		case mDefine:
			x.defineMethod(t.node)
		case mStructInit:
			x.structInit(t)
		case mAlias: // of a method the class does not define itself: what the old name looks up from there
			x.forward(t)
		}
	})
	return fc
}

// testRole is a test runner's entry: a test_ method of a class deriving from a test case class.
func (u *unit) testRole(m *method) model.CallableRole {
	if m.owner == nil || m.owner.of != nil || !strings.HasPrefix(m.name, "test_") || m.vis != model.VisibilityPublic {
		return model.RoleNone
	}
	for lib := range u.libAncestors(m.owner) {
		if isTestBase(lib) {
			return model.RoleTestEntry
		}
	}
	return model.RoleNone
}

// blockParam is parameter 0, the block: named by an &blk parameter, else &.
func (x *fn) blockParam(p *Node, at ctree.Site) (param *ctree.Param, name string) {
	id := x.id()
	if p != nil {
		if b := p.N("block"); b != nil {
			name = b.Str("name")
			at = site(b)
		}
	}
	shown := name
	if shown == "" {
		shown = "&"
	}
	return &ctree.Param{Name: shown, Local: id, Type: unknown(), Site: at}, name
}

// params gives x's callable the parameters of ParametersNode p (nil: none) after the block parameter: the required,
// optional parameters by position; the rest, the required ones after it, the keywords and the keyword rest bound by
// no position (signature-only, each a variable holding a value the index does not fix). It returns the ids by name
// and the statements binding what the parameters' forms bind: a default when its argument is omitted, the
// destructuring of a parenthesised parameter.
func (x *fn) params(p *Node, at ctree.Site) (map[string]ctree.LocalID, []*Node) {
	fc := x.fnc
	ids := map[string]ctree.LocalID{}
	bp, bname := x.blockParam(p, at)
	fc.Params = append(fc.Params, bp)
	if bname != "" {
		ids[bname] = bp.Local
	}
	if !x.closure {
		ids[blockName] = bp.Local
	}
	if p == nil {
		return ids, nil
	}
	var late []*Node // nodes whose binding is statements of the body (bind)
	positional := func(n *Node, kind model.ParamKind) {
		cp := &ctree.Param{Local: x.id(), Type: unknown(), Site: site(n), Kind: kind}
		switch n.T {
		case "RequiredParameterNode", "OptionalParameterNode":
			cp.Name = n.Str("name")
			ids[cp.Name] = cp.Local
		case "MultiTargetNode":
			late = append(late, n)
			x.destructured[n] = cp.Local
		default:
			n.doc.fail("%s at %d is no positional parameter", n.T, n.S)
		}
		if kind == model.ParamOptional {
			cp.Default = true
			cp.DefaultValue = literal(n.N("value"))
			late = append(late, n)
		}
		fc.Params = append(fc.Params, cp)
	}
	for _, n := range p.L("requireds") {
		positional(n, model.ParamPositional)
	}
	for _, n := range p.L("optionals") {
		positional(n, model.ParamOptional)
	}
	sig := func(n *Node, name string, kind model.ParamKind, def bool) {
		cp := &ctree.Param{Name: name, Local: x.id(), Type: unknown(), Site: site(n), Kind: kind, Default: def}
		if name != "" {
			ids[name] = cp.Local
		}
		fc.SignatureParams = append(fc.SignatureParams, cp)
		late = append(late, n)
		x.sigParams[n] = cp
	}
	if r := p.N("rest"); r != nil && r.T == "RestParameterNode" {
		sig(r, r.Str("name"), model.ParamRest, false)
	}
	for _, n := range p.L("posts") {
		name := ""
		if n.T == "RequiredParameterNode" {
			name = n.Str("name")
		}
		sig(n, name, model.ParamPositional, false)
	}
	for _, n := range p.L("keywords") {
		sig(n, n.Str("name"), model.ParamKeywordOnly, n.T == "OptionalKeywordParameterNode")
	}
	if k := p.N("keyword_rest"); k != nil {
		switch k.T {
		case "KeywordRestParameterNode":
			sig(k, k.Str("name"), model.ParamKeywordRest, false)
		case "ForwardingParameterNode": // ...: every argument, forwarded
			sig(k, "...", model.ParamRest, false)
		}
	}
	return ids, late
}

// bind is the statements binding what params left to the body (late): a default evaluated when its argument is
// omitted, a destructured parameter's targets, a signature-only parameter's value (open).
func (x *fn) bind(late []*Node) []*ctree.Stmt {
	var out []*ctree.Stmt
	for _, n := range late {
		at := site(n)
		switch n.T {
		case "OptionalParameterNode":
			out = append(out, &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: x.row(n),
				X:    x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct),
				Then: exprStmt(x.assign(n, x.local(n, n.Str("name"), 0, true), x.value(n.N("value"))))})
		case "MultiTargetNode":
			out = append(out, x.assignTarget(n, &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: x.destructured[n]})...)
		default:
			cp := x.sigParams[n]
			v, t := x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct), unknown()
			if x.u.inputs[x.method] && !x.closure {
				v = x.queryArgument(at, n, v)
				if n.T == "KeywordRestParameterNode" {
					t = v.Type
					if x.scope.types == nil {
						x.scope.types = map[string]*ctree.TypeRef{}
					}
					x.scope.types[cp.Name] = t
				}
			}
			out = append(out, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: cp.Name, ID: cp.Local, Type: t,
				Site: at, Init: v}})
			if n.T == "OptionalKeywordParameterNode" {
				out = append(out, &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: x.row(n), X: x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct),
					Then: exprStmt(&ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown(),
						Target: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: cp.Local}, Y: x.value(n.N("value"))})})
			}
		}
	}
	return out
}

// def is a DefNode's parameters and body; the body's value is returned.
func (x *fn) def(n *Node) {
	ids, late := x.params(n.N("parameters"), site(n))
	decl := x.openScope(n, ids, false)
	x.blockScope = x.scope
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n), List: decl}
	body.List = append(body.List, x.bind(late)...)
	body.List = append(body.List, x.into(n.N("body"), x.returns(site(n))))
	x.closeScope()
	x.fnc.Body = body
}

// returns is the continuation returning a value from the callable.
func (x *fn) returns(at ctree.Site) func(*ctree.Expr) *ctree.Stmt {
	return func(v *ctree.Expr) *ctree.Stmt {
		return &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, X: v}
	}
}

// accessor is an attr_reader's or attr_writer's method: it reads or writes its instance variable.
func (x *fn) accessor(m *method) {
	at := m.site
	bp, _ := x.blockParam(nil, at)
	x.fnc.Params = []*ctree.Param{bp}
	field := x.field(at, m.ivar)
	if m.kind == mReader {
		x.fnc.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, List: []*ctree.Stmt{{Kind: ctree.StmtReturn, Site: at, X: field}}}
		return
	}
	v := &ctree.Param{Name: "value", Local: x.id(), Type: unknown(), Site: at}
	x.fnc.Params = append(x.fnc.Params, v)
	val := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: v.Local}
	x.fnc.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, List: []*ctree.Stmt{
		exprStmt(&ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown(), Target: field, Y: val}),
		{Kind: ctree.StmtReturn, Site: at, X: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: v.Local}}}}
}

// structInit is a Struct's or Data's initialize: each member's parameter stored in its instance variable.
func (x *fn) structInit(m *method) {
	at := m.site
	bp, _ := x.blockParam(nil, at)
	x.fnc.Params = []*ctree.Param{bp}
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at}
	for _, mem := range m.mems {
		p := &ctree.Param{Name: mem, Local: x.id(), Type: unknown(), Site: at, Kind: model.ParamOptional, Default: true,
			DefaultValue: nilLit(at)}
		if m.kw {
			p.Kind = model.ParamKeywordOnly
			x.fnc.SignatureParams = append(x.fnc.SignatureParams, p)
			body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: mem, ID: p.Local, Type: unknown(),
				Site: at, Init: x.opaqueValue(at, rowStructClass, model.ReasonUnsupportedConstruct)}})
		} else {
			x.fnc.Params = append(x.fnc.Params, p)
		}
		body.List = append(body.List, exprStmt(&ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown(), Target: x.field(at, "@"+mem),
			Y: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: p.Local}}))
	}
	x.fnc.Body = body
}

// defineMethod is define_method(:name) { |params| body }: the block's parameters and body are the method's; what
// it reads of the enclosing scope's locals is open (rowOuterLocal).
func (x *fn) defineMethod(call *Node) {
	b := call.N("block")
	var p *Node
	if bp := b.N("parameters"); bp != nil && bp.T == "BlockParametersNode" {
		p = bp.N("parameters")
	}
	ids, late := x.params(p, site(b))
	x.scope = &pscope{fn: x, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}} // the class body's, unread
	decl := x.openScope(b, ids, true)
	x.blockScope = x.scope
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(b), List: decl}
	body.List = append(body.List, x.bind(late)...)
	x.lambdaBody = true
	body.List = append(body.List, x.redoable(b.N("body"), func() *ctree.Stmt { return x.into(b.N("body"), x.returns(site(b))) }))
	x.fnc.Body = body
}

// forward is an alias of a method its class does not define itself: the call of the old name, with the alias's
// arguments, on self.
func (x *fn) forward(m *method) {
	at := m.site
	bp, _ := x.blockParam(nil, at)
	rest := &ctree.Param{Name: "args", Local: x.id(), Type: unknown(), Site: at, Kind: model.ParamRest}
	x.fnc.Params = []*ctree.Param{bp}
	x.fnc.SignatureParams = []*ctree.Param{rest}
	args := []*ctree.Expr{{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: bp.Local},
		{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: rest.Local, Spread: true}}
	call := x.callOn(at, x.recvOf(nil), true, m.of, args, nil)
	x.fnc.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, List: []*ctree.Stmt{
		{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: "args", ID: rest.Local, Type: unknown(), Site: at,
			Init: x.opaqueValue(at, rowAlias, model.ReasonUnsupportedConstruct)}},
		{Kind: ctree.StmtReturn, Site: at, X: call}}}
}

// field is instance variable name of self, at at: the field of the namespace owning it (unifyVariables), or an
// opaque value where self is no class the source fixes.
func (x *fn) field(at ctree.Site, name string) *ctree.Expr {
	c := x.selfType()
	if c == nil {
		return nil
	}
	owner := x.u.varOwner(c, name)
	t := x.u.ivarTypes[ivarKey{owner, name}]
	if t == nil {
		t = unknown()
	}
	return &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: t, X: x.selfExpr(at), Sym: ctree.Sym{Kind: ctree.SymField, Owner: owner.qn, Name: name}}
}

func exprStmt(e *ctree.Expr) *ctree.Stmt {
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: e.Site, X: e}
}

// initFunc is file f's top level, which runs when the file is loaded (its class bodies with it), and its main blocks
// (if __FILE__ == $0), each a callable of its own.
func (u *unit) initFunc(f *pfile) (init *ctree.Func, mains []*ctree.Func) {
	tree := f.d.tree
	init = &ctree.Func{Name: "init:" + f.path, Kind: model.CallablePackageInit, Role: model.RoleInit, Result: ctree.Void(), Site: site(tree)}
	f.alone(init, func() { mains = u.topLevel(f, u.newFn(f, init, nil)) })
	return init, mains
}

// topLevel translates file f's top level as x's body, but its main blocks, which it returns.
func (u *unit) topLevel(f *pfile, x *fn) (mains []*ctree.Func) {
	tree := f.d.tree
	decl := x.openScope(tree, nil, false)
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(tree), List: decl}
	var stmts []*Node
	if s := tree.N("statements"); s != nil {
		stmts = s.L("body")
	}
	for _, s := range stmts {
		if s.T == "IfNode" && isMainGuard(s.N("predicate")) {
			mains = append(mains, u.mainFunc(f, s, uint32(len(mains))))
			if e := s.N("subsequent"); e != nil {
				body.List = append(body.List, x.stmt(e))
			}
			continue
		}
		body.List = append(body.List, x.stmt(s))
	}
	x.closeScope()
	x.fnc.Body = body
	return mains
}

// isMainGuard reports `__FILE__ == $0` (or $PROGRAM_NAME, either way round).
func isMainGuard(n *Node) bool {
	if n == nil || n.T != "CallNode" || n.Str("name") != "==" {
		return false
	}
	args := callArgs(n)
	if len(args) != 1 {
		return false
	}
	l, r := n.N("receiver"), args[0]
	prog := func(x *Node) bool {
		return x != nil && x.T == "GlobalVariableReadNode" && (x.Str("name") == "$0" || x.Str("name") == "$PROGRAM_NAME")
	}
	file := func(x *Node) bool { return x != nil && x.T == "SourceFileNode" }
	return file(l) && prog(r) || prog(l) && file(r)
}

// mainFunc is a main block: it runs when the file is the program run, after the top level before it; the top level's
// locals it reads hold what that code left, which is open here.
func (u *unit) mainFunc(f *pfile, guard *Node, ord uint32) *ctree.Func {
	fc := &ctree.Func{Name: "main:" + f.path, Kind: model.CallableFunction, Role: model.RoleMain, Result: ctree.Void(), Site: site(guard), Ord: ord,
		Exported: true}
	x := u.newFn(f, fc, nil)
	f.alone(fc, func() { u.mainBody(f, x, guard) })
	return fc
}

func (u *unit) mainBody(f *pfile, x *fn, guard *Node) {
	s := &pscope{fn: x, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}}
	x.scope = s
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(guard)}
	for _, name := range f.d.tree.Strs("locals") {
		id := x.id()
		s.ids[name] = id
		at := site(guard)
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: name, ID: id, Type: unknown(), Site: at,
			Init: x.opaqueValue(at, rowOuterLocal, model.ReasonUnsupportedConstruct)}})
	}
	body.List = append(body.List, x.stmt(guard.N("statements")))
	x.fnc.Body = body
}

// imports are the file's require and require_relative calls outside its methods, classes and blocks, in source
// order: a file of the checkout by its path, any other a library's by its name. They are stated when each names a
// literal path.
func (u *unit) imports(f *pfile) ([]ctree.Import, bool) {
	var out []ctree.Import
	stated := true
	var stmts []*Node
	if s := f.d.tree.N("statements"); s != nil {
		stmts = s.L("body")
	}
	for _, s := range stmts {
		if s.T != "CallNode" || s.N("receiver") != nil {
			continue
		}
		name := s.Str("name")
		if name != "require" && name != "require_relative" && name != "load" {
			continue
		}
		args := callArgs(s)
		if len(args) != 1 || args[0].T != "StringNode" || args[0].Lossy {
			stated = false
			continue
		}
		p := args[0].Str("unescaped")
		imp := ctree.Import{Site: site(s), Kind: model.ImportBlank, Path: p}
		if name == "require_relative" || name == "load" && strings.HasPrefix(p, ".") {
			rel := joinPath(dirOf(f.path), p)
			if !strings.HasSuffix(rel, ".rb") {
				rel += ".rb"
			}
			imp.Path = rel
		} else if q := u.libFile(p); q != "" {
			imp.Path = q
		}
		out = append(out, imp)
	}
	return out, stated
}

// libFile is the checkout's file a require of name loads: name.rb at the root or below a lib/ directory ("": none).
func (u *unit) libFile(name string) string {
	if !strings.HasSuffix(name, ".rb") {
		name += ".rb"
	}
	if u.lists().paths[name] {
		return name
	}
	return u.lists().lib[name]
}

func dirOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// joinPath joins rel to directory dir, resolving . and .. ("" above the checkout's root stays as written).
func joinPath(dir, rel string) string {
	var parts []string
	if dir != "" {
		parts = strings.Split(dir, "/")
	}
	for _, s := range strings.Split(rel, "/") {
		switch s {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return rel
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "/")
}
