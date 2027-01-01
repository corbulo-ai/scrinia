package java

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A library that is not there leaves javac without the declaration, but not the source without its name: a single import names the class
// in full, and a name that no class around the call can have inherited is the imported one (JLS 6.4.1, 7.5.1, 7.5.3). Such a call is of
// that class's method; which of its overloads is not known, so the method is named without parameter types.

// importedAs is the library class or member that the file's single imports name simple name n by, with its package; static asks for a
// member of a class. An import that javac resolved is none: what is missing then is something else.
func (d *doc) importedAs(n string, static bool) (string, bool) {
	for _, im := range d.File.Imports {
		if im.Static == static && im.Ref == 0 && strings.HasSuffix(im.Name, "."+n) {
			return im.Name, true
		}
	}
	return "", false
}

// classSym splits the full name of a class into its package and its name below it (Map$Entry): the first part that begins with a capital
// letter is the outermost class, as every library names them. false where none does.
func classSym(q string) (pkg, owner string, ok bool) {
	parts := strings.Split(q, ".")
	i := slices.IndexFunc(parts, func(p string) bool { return p != "" && p[0] >= 'A' && p[0] <= 'Z' })
	if i <= 0 {
		return "", "", false
	}
	return strings.Join(parts[:i], "."), strings.Join(parts[i:], "$"), true
}

// mayInherit reports whether a class around the code has a supertype that is not there, from which it may have a member of any name.
func (fn *fnTr) mayInherit() bool {
	for c := fn.owner; c != ""; {
		for s, seen := c, map[string]bool{}; s != "" && !seen[s]; {
			seen[s] = true
			info := fn.ft.u.classes[s]
			if info == nil {
				return true
			}
			if info.superMissing {
				return true
			}
			s = info.super
		}
		info := fn.ft.u.classes[c]
		if info == nil {
			return true
		}
		c = info.outer
	}
	return false
}

// unsubclassed are library interfaces that programs call and do not implement: a call through one runs no code of the program. A unit
// with a class that names one among its supertypes is the exception (unit.implements).
var unsubclassed = map[string]bool{"org.slf4j.Logger": true}

// importedMethod is the method that call n, which javac could not resolve, is of by the file's imports: a static member imported by its name, one
// named by its class (Preconditions.checkState), or one of a value whose class is one of unsubclassed. value is its receiver, if it has one.
func (fn *fnTr) importedMethod(n *Node) (s ctree.Sym, value *Node, ok bool) {
	of := func(class, name string) (ctree.Sym, bool) {
		pkg, owner, ok := classSym(class)
		return ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg(pkg), Owner: owner, Name: name}, ok
	}
	switch {
	case n.K != "METHOD_INVOCATION" || n.Name == "this" || n.Name == "super" || fn.generatedIn(n.Recv):
		return s, nil, false
	case n.Recv == nil:
		q, found := fn.ft.d.importedAs(n.Name, true)
		if !found || fn.mayInherit() {
			return s, nil, false
		}
		s, ok = of(strings.TrimSuffix(q, "."+n.Name), n.Name)
		return s, nil, ok
	}
	t := fn.ft.d.typ(n.Recv.T)
	if t == nil || t.Err == "" {
		return s, nil, false
	}
	q, found := fn.ft.d.importedAs(t.Err, false)
	if !found {
		return s, nil, false
	}
	if n.Recv.K == "IDENTIFIER" && n.Recv.Name == t.Err { // the class itself, not a value of it
		s, ok = of(q, n.Name)
		return s, nil, ok
	}
	if unsubclassed[q] && !fn.ft.u.implements[q] {
		s, ok = of(q, n.Name)
		return s, n.Recv, ok
	}
	return s, nil, false
}

// importedCall is call n by its import (importedMethod), its result of no known type; nil where the imports do not name it.
func (fn *fnTr) importedCall(n *Node) *ctree.Expr {
	s, value, ok := fn.importedMethod(n)
	if !ok {
		return nil
	}
	e := &ctree.Expr{Kind: ctree.ExprCall, Site: nodeSite(n), Row: tableRow(n.K), Type: fn.ft.typeRef(n.T), Sym: s, Static: value == nil}
	if value != nil {
		e.Recv, e.Panics = fn.expr(value), deref(value)
	}
	for _, a := range n.Args {
		e.Args = append(e.Args, fn.expr(a))
	}
	return e
}

// check is a library method that returns only where its first argument holds: it is true, or, null set, it is not null. Otherwise it throws.
type check struct {
	null   bool
	throws string // of java.lang
}

const guava = libraryPrefix + "com.google.common.base.Preconditions."

// checks are they, by their full names without parameter types.
var checks = map[string]check{
	guava + "checkArgument": {throws: "IllegalArgumentException"}, guava + "checkState": {throws: "IllegalStateException"},
	guava + "checkNotNull": {null: true, throws: "NullPointerException"}, libraryPrefix + "java.util.Objects.requireNonNull": {null: true, throws: "NullPointerException"},
}

// checked is the statement that is call x, of node n, alone, where x is of a check: what comes after it runs only where its first argument
// holds, as after `if (!holds) throw`. nil for any other call. The argument is evaluated once, first, as Java does.
func (fn *fnTr) checked(n *Node, x *ctree.Expr) *ctree.Stmt {
	if x == nil || x.Kind != ctree.ExprCall || len(x.Args) == 0 || len(n.Args) == 0 {
		return nil
	}
	name, _, _ := strings.Cut(x.Sym.Name, "(")
	c, ok := checks[x.Sym.Pkg+"."+x.Sym.Owner+"."+name]
	if !ok {
		return nil
	}
	site, t := x.Site, n.Args[0].T
	held, id := fn.temp(t, x.Args[0], site)
	x.Args[0] = fn.use(id, t, site)
	fails := &ctree.Expr{Kind: ctree.ExprOperator, Site: site, Type: boolType(), Op: model.OperatorNot, X: fn.use(id, t, site)}
	if c.null {
		fails = &ctree.Expr{Kind: ctree.ExprOperator, Site: site, Type: boolType(), Op: model.OperatorEq, X: fn.use(id, t, site),
			Y: &ctree.Expr{Kind: ctree.ExprLit, Site: site, Type: fn.ft.typeRef(t), Lit: model.LitNil}}
	}
	thrown := &ctree.Expr{Kind: ctree.ExprConstruct, Site: site, Row: rowCheck, Heap: true,
		Type: ctree.PointerTo(ctree.LibraryNamed(libPkg("java.lang"), c.throws)),
		Sym:  ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg("java.lang"), Owner: c.throws, Name: "<init>()"}}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: rowCheck, Group: true, List: []*ctree.Stmt{held,
		{Kind: ctree.StmtExpr, Site: site, Row: tableRow("EXPRESSION_STATEMENT"), X: x},
		{Kind: ctree.StmtIf, Site: site, Row: rowCheck, X: fails, Then: &ctree.Stmt{Kind: ctree.StmtThrow, Site: site, Row: rowCheck, X: thrown}}}}
}
