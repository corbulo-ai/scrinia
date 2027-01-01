package python

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Definitions as statements. A def or class statement runs where it stands: its decorator expressions are
// evaluated first, in source order, then (a def) its defaults or (a class) its bases and keyword values, then (a
// class) its body, as its own scope; then the decorators are applied, innermost first, and the name is bound. A
// module function, a method and a class of the module's scope are declarations (their name's binding is
// static); any other def is a closure value and any other class a value the index does not name, bound to the name.

// moduleClasses are the class statements of module m's scope: at its top level and in its if, try, with and loop
// blocks (never in a def or another class: those are scopes of their own), in source order.
func moduleClasses(m *module) []*Node {
	var out []*Node
	scopeWalk(m.doc.Module.List("body"), func(n *Node) {
		if n.C == "ClassDef" {
			out = append(out, n)
		}
	})
	return out
}

// typeDecl is the declaration of class c (statement s): its bases, its fields, its methods.
func (u *unit) typeDecl(m *module, c *class, s *Node) *ctree.Type {
	vis := m.visibility(nil, s.Str("name"))
	t := &ctree.Type{Name: c.qn, Site: site(s), Nominal: true, Outside: u.outside(m, vis), Visibility: vis}
	t.Bases = c.declaredBases(site(s))
	for _, name := range c.fields {
		if owner := u.fieldOwner(c.qn, name); owner != "" && owner != c.qn {
			continue // the attribute of a base, declared again: every read and write of it is of the base's
		}
		ft := c.fieldTypes[name]
		if ft == nil {
			ft = unknownType()
		}
		at := s // a field with no declaring node of its own (none: selfFields records one per field) is the class's
		if n := c.fieldSites[name]; n != nil {
			at = n
		}
		t.Fields = append(t.Fields, &ctree.Field{Name: name, Type: ft, Site: site(at), Visibility: m.visibility(c, name)})
	}
	for _, b := range s.List("body") {
		if b.C == "FunctionDef" || b.C == "AsyncFunctionDef" {
			t.Methods = append(t.Methods, u.function(m, c, b))
		}
	}
	if f := u.startMethod(m, c, s); f != nil {
		t.Methods = append(t.Methods, f)
	}
	t.MethodSet, t.MethodSetOpen = u.methodSet(c)
	u.typeOf[s] = t
	return t
}

// methodSet is class c's method set (ctree.Type.MethodSet): per name a class of its MRO's known part defines, in MRO
// order and each class's source order, the method a lookup on an instance reaches (unit.method, the one lookup the
// unit's calls are resolved by). Open when the MRO is not all known, or a name's lookup is not exact (several defs, a
// property) or reaches a library class's method (a library unit's declaration, which the set does not name).
func (u *unit) methodSet(c *class) ([]ctree.MethodRef, bool) {
	lin, known := u.mro(c.qn)
	open := !known
	var out []ctree.MethodRef
	seen := map[string]bool{}
	for _, k := range lin {
		for _, b := range k.node.List("body") {
			if b.C != "FunctionDef" && b.C != "AsyncFunctionDef" {
				continue // only a def's name is a string: a type statement's (3.12's type X = …) is its Name node
			}
			name := b.Str("name")
			if seen[name] {
				continue
			}
			seen[name] = true
			owner, exact := u.method(c.qn, name)
			oc := u.classes[owner]
			if !exact || oc == nil || oc.mod.lib != nil {
				open = true
				continue
			}
			out = append(out, ctree.MethodRef{Name: name, Owner: owner, Ord: u.defOrd[oc.methods[name]]})
		}
	}
	return out, open
}

// declaredBases are class c's bases as its declaration states them: a class of the unit by its qualified name, a
// library class (libBases) by its module's package and its name, as the library's type is named (libraryType), so
// the link resolves it to the library's declaration; a base the source does not fix by its node class.
func (c *class) declaredBases(at ctree.Site) []ctree.Base {
	var out []ctree.Base
	for _, b := range c.bases {
		if slices.Contains(c.libBases, b) {
			pkg, name := builtinsPkg, b
			if i := strings.LastIndex(b, "."); i >= 0 {
				pkg, name = pyPkg(b[:i]), b[i+1:]
			}
			out = append(out, ctree.Base{Name: name, Pkg: pkg, Site: at})
			continue
		}
		out = append(out, ctree.Base{Name: b, Site: at})
	}
	return out
}

// decorators evaluates node n's decorator expressions, in source order, and returns them with their records (key,
// site, scope, what each resolves to; the factory's own call for @f(args)). When something else is evaluated
// before they are applied (held), each is held in a local of out; otherwise each is applied where it is evaluated.
func (x *fn) decorators(n *Node, out *ctree.Stmt, held bool) ([]*ctree.Expr, []ctree.Decorator) {
	var vals []*ctree.Expr
	var recs []ctree.Decorator
	for _, d := range n.List("decorator_list") {
		e := x.expr(d)
		v := e
		if held {
			tmp := x.tempLocal("decorator", d, e)
			out.List = append(out.List, tmp)
			v = x.useTemp(tmp)
		}
		vals = append(vals, v)
		rec := ctree.Decorator{Key: d.Str("text"), Site: site(d), Scope: x.fnc}
		if e.Kind == ctree.ExprCall || e.Kind == ctree.ExprFuncRef {
			rec.Sym = e.Sym
		}
		if d.C == "Call" && (e.Kind == ctree.ExprCall || e.Kind == ctree.ExprCallValue) {
			rec.Apply = e
		}
		recs = append(recs, rec)
	}
	return vals, recs
}

// applyDecorators calls each decorator (vals, outermost first) on v, innermost first, and records them on decs. A
// decorator that is a method of a value whose class the source fixes (@app.task, its value not held) is applied as
// that method's call (app.task(f): Python calls the bound method), and one naming a library function as that
// function's call (@dramatiq.actor: actor(f)), so a rule keyed on the method or the function applies to it. What the
// name of a def outside a class body then holds is said by decorated (decorated.go); a method is looked up by its def.
func (x *fn) applyDecorators(n *Node, out *ctree.Stmt, vals []*ctree.Expr, recs []ctree.Decorator, v *ctree.Expr, decs *[]ctree.Decorator) *ctree.Expr {
	ds := n.List("decorator_list")
	held := n.C != "ClassDef" && !x.inClass
	for i := len(vals) - 1; i >= 0; i-- {
		if held && v.Kind != ctree.ExprFuncRef && x.resultOf(ds[i]) != resultFollowed { // used twice, made once
			tmp := x.tempLocal("undecorated", ds[i], v)
			out.List = append(out.List, tmp)
			v = x.useTemp(tmp)
		}
		f := v
		applied := &ctree.Expr{Kind: ctree.ExprCallValue, Site: recs[i].Site, Type: unknownType(), X: vals[i], Args: []*ctree.Expr{v}}
		if f := vals[i]; f.Kind == ctree.ExprGlobal && f.Sym.Kind == ctree.SymGlobal && strings.HasPrefix(f.Sym.Pkg, pyPkg("")) {
			// a library function named where the decorator stands (@dramatiq.actor, @activity.defn: the library's name,
			// as a library name not read is): Python calls it on the function, a call of that library function, as
			// libraryCall names one, so a rule keyed on it applies
			sym := f.Sym
			sym.Kind = ctree.SymFunction
			applied = &ctree.Expr{Kind: ctree.ExprCall, Site: recs[i].Site, Type: unknownType(), Sym: sym, Args: []*ctree.Expr{v}}
		} else if d := ds[i]; d.C == "Attribute" && vals[i].Kind != ctree.ExprLocal { // a held value is the local holding it
			if e, _ := x.methodCall(recs[i].Site, d.Node("value"), d.Str("attr"), unknownType(), []*ctree.Expr{v}, nil); e != nil {
				applied = e
			} else if untypedMember(vals[i]) {
				applied = memberCall(&ctree.Expr{Kind: ctree.ExprOpaque, Site: recs[i].Site, Row: rowDynamicCall, Reason: model.ReasonOutsideCode,
					Type: ctree.Unknown(model.ReasonMissingType), Call: true}, vals[i], []*ctree.Expr{v}, nil)
			}
		}
		v = applied
		if recs[i].Apply == nil {
			recs[i].Apply = v
		}
		if held {
			v = x.decorated(ds[i], out, applied, f)
		}
	}
	*decs = append(*decs, recs...)
	return v
}

// bind stores v in name where the statement stands: nothing for a module's declared name (its binding is static),
// else the variable (a local, a class body's name, a module variable: a decorated or rebound def's too, declare).
func (x *fn) bind(n *Node, out *ctree.Stmt, name string, v *ctree.Expr, declared bool) *ctree.Stmt {
	at := site(n)
	switch t := x.nameTarget(name, at); {
	case declared && !x.inClass && t == nil:
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: v})
	case t == nil:
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Exprs: []*ctree.Expr{v}})
	default:
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Target: t, Y: v}})
	}
	return out
}

// defStmt is a def statement: decorators, then defaults, evaluated where it stands; then the function value — a
// declared module function's or method's reference, else a closure — decorated and bound.
func (x *fn) defStmt(n *Node) *ctree.Stmt {
	out := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n), Row: x.row(n)}
	args := n.Node("args")
	defaults := append(append([]*Node(nil), args.List("defaults")...), args.List("kw_defaults")...)
	vals, recs := x.decorators(n, out, len(defaults) > 0)
	out.List = append(out.List, x.defaultWrites(n)...)
	declared := x.u.declaredDefs[n]
	var v *ctree.Expr
	var decs *[]ctree.Decorator
	if declared {
		sym := ctree.Sym{Kind: ctree.SymFunction, Name: x.m.name + "." + n.Str("name")}
		if c := x.u.ownerOf(n); c != nil {
			sym = ctree.Sym{Kind: ctree.SymMethod, Name: n.Str("name"), Owner: c.qn}
		}
		v = &ctree.Expr{Kind: ctree.ExprFuncRef, Site: site(n), Type: unknownType(), Sym: sym}
		decs = &x.u.funcOf[n].Decorators
	} else {
		v = x.closure(n)
		v.Func.Name = n.Str("name") // a def inside a function or a block: a closure named by its def
		decs = &v.Func.Decorators
	}
	return x.bind(n, out, n.Str("name"), x.applyDecorators(n, out, vals, recs, v, decs), declared)
}

// classStmt is a class statement: decorators, then bases and keyword values, evaluated where it stands; then its
// body, run as its own scope (a closure called in place: classBody); then the class object, which the index does
// not name, decorated and bound.
func (x *fn) classStmt(n *Node) *ctree.Stmt {
	out := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n), Row: x.row(n)}
	vals, recs := x.decorators(n, out, true) // the bases and the body run between
	for _, b := range n.List("bases") {
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(b), X: x.expr(b)})
	}
	for _, k := range n.List("keywords") {
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(k), X: x.expr(k.Node("value"))})
	}
	out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(n), X: x.classBody(n)})
	obj := &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(n), Row: rowValueRef, Reason: model.ReasonUnsupportedConstruct, Type: unknownType()}
	if c := x.u.classNode[n]; c != nil {
		obj.Class = c.qn
	}
	decs := &[]ctree.Decorator{} // a class the index does not declare: its decorators are recorded nowhere
	declared := false
	if t := x.u.typeOf[n]; t != nil {
		decs, declared = &t.Decorators, true
	}
	return x.bind(n, out, n.Str("name"), x.applyDecorators(n, out, vals, recs, obj, decs), declared)
}

// classBody is a class body run as Python runs it: a scope of its own (its names are its own; the functions in it
// do not see them), called once where the class statement stands. Its defs bind its names: a declared class's
// methods by reference, any other class's as closures.
func (x *fn) classBody(n *Node) *ctree.Expr {
	at := site(n)
	c, caps := x.child(n)
	c.inClass = true
	if k := x.u.classNode[n]; k != nil && !x.u.enumeration(k.qn) {
		c.valued = k
	}
	f := &ctree.Func{Kind: model.CallableClosure, Site: at, Captures: caps, Result: unknownType()}
	c.fnc = f
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at}
	for _, name := range sortedLocals(n.Scope) {
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: name, ID: c.id(name), Type: unknownType(), Site: at}})
	}
	for _, s := range n.List("body") {
		body.List = append(body.List, c.stmt(s))
	}
	f.Body = body
	return &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Type: unknownType(), X: &ctree.Expr{Kind: ctree.ExprClosure, Site: at, Type: unknownType(), Func: f}}
}

// fieldOwner is the class of cls's MRO (unit.mro) that instance field attr is stored under. An object has one attribute of a
// name whichever classes declare it (a body annotates or assigns it, or a method assigns it on self), and a method of a base
// reads the one its subclass's method wrote: of a class and its bases, the last that declares it. Of two bases neither of
// which derives from the other the first: what each writes is stored under its own. "" when no class of the MRO's known
// part declares it: the part not known may.
func (u *unit) fieldOwner(cls, attr string) string {
	lin, _ := u.mro(cls)
	var owner *class
	for _, c := range lin {
		if !slices.Contains(c.fields, attr) {
			continue
		}
		if owner == nil || c.mod.lib == nil && owner.mod.lib != nil || (c.mod.lib == nil) == (owner.mod.lib == nil) && u.derives(owner, c) {
			owner = c
		}
	}
	if owner == nil {
		return ""
	}
	return owner.qn
}

// derives reports that class c has base among the classes of its MRO's known part.
func (u *unit) derives(c, base *class) bool {
	lin, _ := u.mro(c.qn)
	return slices.Contains(lin, base)
}

// sortedLocals are a scope's own variables (local, neither a parameter nor declared global), sorted.
func sortedLocals(scope map[string][]string) []string {
	var out []string
	for name, flags := range scope {
		if has(flags, "local") && !has(flags, "parameter") && !has(flags, "global") && !has(flags, "free") {
			out = append(out, name)
		}
	}
	sortStrings(out)
	return out
}
