package python

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Parameter defaults. Python evaluates a def's defaults once, where the def statement runs (reference, "Function
// definitions": "default parameter values are evaluated from left to right when the function definition is
// executed"), and a call that passes no argument for the parameter binds it to that one object. A declared module
// function's or method's defaults are stored so: the def statement writes each default into a variable of the module
// that holds it (<function>.__defaults__.<parameter>, after the function's own attribute), and the function's body
// begins by binding each parameter with a default to either the argument a call passes or that variable's value
// (which the call decides: a branch on a value no translation fixes). A read of the parameter then has both the
// callers' arguments and the default's one value among its origins. A def that is a closure (nested in a function,
// a lambda) stays not modelled: a variable of the module would merge the defaults of every closure the def makes.

// paramDefault is one parameter of a declared def with its default.
type paramDefault struct {
	param *Node // the parameter (an ast.arg)
	value *Node // its default
}

// paramDefaults are declared def n's parameters with defaults in the order Python evaluates the defaults: the
// positional ones, then the keyword-only ones.
func paramDefaults(n *Node) []paramDefault {
	var out []paramDefault
	pd := positionalDefaults(n)
	for _, p := range positional(n) {
		if d, ok := pd[p]; ok {
			out = append(out, paramDefault{param: p, value: d})
		}
	}
	args := n.Node("args")
	kd := args.List("kw_defaults")
	for i, p := range args.List("kwonlyargs") {
		if i < len(kd) && kd[i] != nil { // a keyword-only parameter without a default has a null in kw_defaults
			out = append(out, paramDefault{param: p, value: kd[i]})
		}
	}
	return out
}

// defaultsHeld reports a def whose defaults are stored as module variables: a declared module function or method.
func (u *unit) defaultsHeld(n *Node) bool {
	return u.declaredDefs[n] && n.C != "Lambda"
}

// defaultGlobal is the qualified name of the module variable holding declared def n's default of parameter param.
func (u *unit) defaultGlobal(m *module, n *Node, param string) string {
	base := m.name + "." + n.Str("name")
	if c := u.ownerOf(n); c != nil {
		base = c.qn + "." + n.Str("name")
	}
	if ord := u.defOrd[n]; ord > 0 { // a second def of the name in its scope: its own defaults
		base += "#" + strconv.Itoa(int(ord))
	}
	return base + ".__defaults__." + param
}

// defaultGlobals are the module variables module m's declared defs hold their defaults in, in source order.
func (u *unit) defaultGlobals(m *module) []*ctree.Global {
	var out []*ctree.Global
	walk(m.doc.Module, func(n *Node) {
		if (n.C != "FunctionDef" && n.C != "AsyncFunctionDef") || !u.defaultsHeld(n) {
			return
		}
		for _, pd := range paramDefaults(n) {
			out = append(out, &ctree.Global{Name: u.defaultGlobal(m, n, pd.param.Str("arg")), Type: unknownType(),
				Visibility: model.VisibilityPrivate, Site: site(pd.value)})
		}
	})
	return out
}

// defaultWrites are def statement n's default evaluations where it runs, in order: each stored into its module
// variable when the def's defaults are held, else evaluated for its effects only.
func (x *fn) defaultWrites(n *Node) []*ctree.Stmt {
	out := x.annotationReads(n)
	if !x.u.defaultsHeld(n) {
		args := n.Node("args")
		for _, d := range append(append([]*Node(nil), args.List("defaults")...), args.List("kw_defaults")...) {
			if d != nil { // a keyword-only parameter without a default has a null in kw_defaults
				out = append(out, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(d), X: x.expr(d)})
			}
		}
		return out
	}
	for _, pd := range paramDefaults(n) {
		at := site(pd.value)
		g := &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Sym: ctree.Sym{Kind: ctree.SymGlobal,
			Name: x.u.defaultGlobal(x.m, n, pd.param.Str("arg"))}}
		out = append(out, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Target: g, Y: x.expr(pd.value)}})
	}
	return out
}

// annotationReads are the parts of def statement n's parameter annotations that a library reads at run time: the calls written in
// them (Annotated[User, Depends(current_user)]) and the module variables they name (CurrentUser = Annotated[…]), evaluated where
// the def statement runs, as Python does unless the module defers its annotations. A class named there is the parameter's type
// (annot) and no value read.
func (x *fn) annotationReads(n *Node) []*ctree.Stmt {
	args := n.Node("args")
	if args == nil {
		return nil
	}
	var out []*ctree.Stmt
	read := func(e *Node) {
		out = append(out, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(e), X: x.expr(e)})
	}
	var visit func(a *Node)
	visit = func(a *Node) {
		if a == nil {
			return
		}
		switch a.C {
		case "Call":
			read(a)
		case "Name", "Attribute":
			if a.C == "Name" && x.isLocal(a.Str("id")) {
				return
			}
			b := x.u.dotted(x.m, x.local, a)
			if a.C == "Attribute" && b.kind != kGlobal {
				if v := x.u.dotted(x.m, x.local, a.Node("value")); v.kind == kModule {
					b = x.u.member(v.qn, a.Str("attr"))
				}
			}
			if b.kind == kGlobal {
				read(a)
			}
		case "Subscript":
			visit(a.Node("value"))
			visit(a.Node("slice"))
		case "Tuple", "List":
			for _, e := range a.List("elts") {
				visit(e)
			}
		case "BinOp":
			visit(a.Node("left"))
			visit(a.Node("right"))
		}
	}
	for _, list := range []string{"posonlyargs", "args", "kwonlyargs"} {
		for _, p := range args.List(list) {
			visit(p.Node("annotation"))
		}
	}
	return out
}

// defaultBindings are the statements a def's body begins with for its parameters with defaults: each parameter holds
// the argument the call passes, or, where the call passes none, its default's value (a branch the call decides, on a
// value no translation fixes). A declared def's defaults are held (the module variable each is stored in); a
// closure's (a nested def, a lambda) are not: where the call passes none the parameter holds a value the
// index does not state (opaque), so its origins are never its callers' arguments alone.
func (x *fn) defaultBindings(n *Node, held bool) []*ctree.Stmt {
	var out []*ctree.Stmt
	for _, pd := range paramDefaults(n) {
		at, name := site(pd.param), pd.param.Str("arg")
		if name == x.self || name == x.rebound {
			// a method's receiver with a default (def m(self=None)): a call through an instance always binds it
			continue
		}
		t := x.typeOfLocal(name)
		passed := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: x.u.l.byName[n.C], Reason: model.ReasonOutsideCode,
			Type: ctree.Basic(model.BasicBool, 0)}
		dflt := &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(pd.value), Row: x.u.l.byName[n.C],
			Reason: model.ReasonUnsupportedConstruct, Type: unknownType()}
		if held {
			dflt = &ctree.Expr{Kind: ctree.ExprGlobal, Site: site(pd.value), Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymGlobal,
				Name: x.u.defaultGlobal(x.m, n, name)}}
		}
		v := &ctree.Expr{Kind: ctree.ExprCond, Site: at, Type: t, X: passed,
			Then: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: t}, Else: dflt}
		out = append(out, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at,
			Target: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: t}, Y: v}})
	}
	return out
}

// containerDefault is the type of parameter default d when it is a builtin container's display, comprehension or
// constructor call (a list, dict, set or tuple): what a parameter with no annotation holds when the call passes no
// argument, which is the type a checker infers for the parameter from its default (pyright: "the inferred type of
// an unannotated parameter is the type of its default value"); nil for any other default.
func (x *fn) containerDefault(d *Node) *ctree.TypeRef {
	if t := builtinTypeOf(d); t != nil && d.C != "Constant" && d.C != "JoinedStr" {
		return t
	}
	if d.C == "Call" {
		t := x.resultType(d)
		if pkg, cls := libraryClassOf(t); pkg == builtinsPkg && (cls == "list" || cls == "dict" || cls == "set" || cls == "tuple") {
			return t
		}
	}
	return nil
}
