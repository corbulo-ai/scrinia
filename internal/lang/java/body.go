package java

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// fnTr translates the body of one callable: a method or constructor, a class's static initialisation, or a closure
// (a lambda, a method reference) inside one of them.
type fnTr struct {
	ft     *fileTr
	owner  string      // the binary name of the class whose code this is
	f      *ctree.Func // nil: a class's static initialisation
	static bool        // no receiver
	parent *fnTr       // a closure's enclosing callable: the variables it names of it are its captures
	encl   *fnTr       // a local or anonymous class's member: the callable the class is declared in
	result int         // the type row a return converts to
	ids    map[int]ctree.LocalID
	next   ctree.LocalID
	thisOK bool // a closure: its receiver is captured
	yields []yieldTo
	labels int
}

// yieldTo is a switch expression being translated: a yield stores its value in the variable and leaves the label.
type yieldTo struct {
	label string
	id    ctree.LocalID
	t     int
	cases map[*Node]bool // its own cases: an expression rule of one is the value
}

func newFnTr(ft *fileTr, owner string, f *ctree.Func, encl *fnTr) *fnTr {
	fn := &fnTr{ft: ft, owner: owner, f: f, static: f == nil || !f.Instance, ids: map[int]ctree.LocalID{}}
	if info := ft.u.classes[owner]; info != nil && info.local {
		fn.encl = encl
	}
	return fn
}

// child is the translator of a closure inside fn.
func (fn *fnTr) child(f *ctree.Func, result int) *fnTr {
	return &fnTr{ft: fn.ft, owner: fn.owner, f: f, static: fn.static, parent: fn, result: result, ids: map[int]ctree.LocalID{}}
}

func (fn *fnTr) newID() ctree.LocalID {
	fn.next++
	return fn.next
}

// declare gives variable v an identity in the callable.
func (fn *fnTr) declare(v *Var) ctree.LocalID {
	id := fn.newID()
	fn.ids[v.L] = id
	fn.ft.vars[v.L] = v
	return id
}

// local is the declaration of variable v as a statement, its initialiser converted to its type.
func (fn *fnTr) local(v *Var) *ctree.Stmt {
	site := ctree.Site{Start: v.S, End: v.E}
	lc := &ctree.Local{Name: v.Name, ID: fn.declare(v), Type: fn.ft.typeRef(v.T), Site: site}
	if v.Init != nil {
		lc.Init = fn.coerce(fn.expr(v.Init), v.Init.T, v.T)
	}
	return &ctree.Stmt{Kind: ctree.StmtLocal, Site: site, Row: tableRow("VARIABLE"), Local: lc}
}

// temp is a variable no source names, of the type row t, holding init: its declaration and its identity.
func (fn *fnTr) temp(t int, init *ctree.Expr, site ctree.Site) (*ctree.Stmt, ctree.LocalID) {
	id := fn.newID()
	return &ctree.Stmt{Kind: ctree.StmtLocal, Site: site, Row: tableRow("VARIABLE"),
		Local: &ctree.Local{ID: id, Type: fn.ft.typeRef(t), Init: init, Site: site}}, id
}

func (fn *fnTr) use(id ctree.LocalID, t int, site ctree.Site) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprLocal, Site: site, Type: fn.ft.typeRef(t), Local: id}
}

// place is how fn reaches the variable numbered l: its own variable, a closure's capture of its enclosing
// callable's, or a local or anonymous class's copy of its enclosing callable's (the val$ field javac gives it). nil:
// fn cannot name it.
func (fn *fnTr) place(l int, at ctree.Site) *ctree.Expr {
	v := fn.ft.vars[l]
	if v == nil {
		return nil
	}
	t := fn.ft.typeRef(v.T)
	if id, ok := fn.ids[l]; ok {
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: t, Local: id}
	}
	switch {
	case fn.parent != nil:
		p := fn.parent.place(l, at)
		if p == nil {
			return nil
		}
		if p.Kind == ctree.ExprField {
			return &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: t, X: fn.this(at), Sym: p.Sym}
		}
		id := fn.newID()
		fn.ids[l] = id
		// Java captures a variable only when it is effectively final: the closure holds a copy
		fn.f.Captures = append(fn.f.Captures, ctree.Capture{Outer: p.Local, Inner: id, Name: v.Name, Type: t,
			Site: ctree.Site{Start: v.S, End: v.E}})
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: t, Local: id}
	case fn.encl != nil && fn.ft.captures(fn.owner, l):
		return &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: t, Row: rowLocalClassCapture, X: fn.this(at),
			Sym: ctree.Sym{Kind: ctree.SymField, Owner: fn.owner, Name: capturedField(v.Name)}}
	case fn.static:
		return nil
	}
	// a copy an enclosing class holds (a class declared in a local or anonymous class's body, or in a callable of
	// one): read through each inner class's enclosing instance, as javac reads it
	x := fn.this(at)
	for cur := fn.owner; ; {
		info := fn.ft.u.classes[cur]
		if info == nil || !info.inner || info.outer == "" {
			return nil
		}
		x = &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: ctree.PointerTo(ctree.Named(info.outer)), X: x,
			Sym: ctree.Sym{Kind: ctree.SymField, Owner: cur, Name: outerField}}
		cur = info.outer
		if fn.ft.captures(cur, l) {
			return &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: t, Row: rowLocalClassCapture, X: x,
				Sym: ctree.Sym{Kind: ctree.SymField, Owner: cur, Name: capturedField(v.Name)}}
		}
	}
}

// outerCopy reports whether a class enclosing the one info describes, reached through enclosing instances, holds a
// copy of variable l.
func (ft *fileTr) outerCopy(info *classInfo, l int) bool {
	for cur := info; cur != nil && cur.inner && cur.outer != ""; cur = ft.u.classes[cur.outer] {
		if ft.captures(cur.outer, l) {
			return true
		}
	}
	return false
}

func capturedField(name string) string { return "val$" + name }

// outerField is the field an inner class holds its enclosing instance in.
const outerField = "this$0"

// this is the receiver: a closure's captured one.
func (fn *fnTr) this(at ctree.Site) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprThis, Site: at, Type: ctree.PointerTo(ctree.Named(fn.owner))}
	if fn.static {
		fn.ft.fail("a receiver in a static context at %d", at.Start)
		return e
	}
	if fn.parent != nil && !fn.thisOK {
		fn.parent.this(at)
		fn.thisOK = true
		fn.f.Captures = append(fn.f.Captures, ctree.Capture{This: true, Name: "this", Type: e.Type, Site: at})
	}
	return e
}

// outerThis is the instance of class target (or of a class deriving from it) the code reaches as its receiver: its
// own, or an enclosing instance through each inner class's outer field. A library target is the receiver's own.
func (fn *fnTr) outerThis(target string, at ctree.Site) *ctree.Expr {
	x := fn.this(at)
	if fn.ft.u.classes[target] == nil {
		return x
	}
	for cur := fn.owner; !fn.ft.u.subclassOf(cur, target); {
		info := fn.ft.u.classes[cur]
		if info == nil || !info.inner || info.outer == "" {
			fn.ft.fail("no enclosing instance of %s from %s at %d", target, fn.owner, at.Start)
			return x
		}
		x = &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: ctree.PointerTo(ctree.Named(info.outer)), X: x,
			Sym: ctree.Sym{Kind: ctree.SymField, Owner: cur, Name: outerField}}
		cur = info.outer
	}
	return x
}

// coerce is e, a value of type row from, converted where Java converts it to type row to: between primitives, boxed
// into a primitive's class, unboxed from it (a null reference throws).
func (fn *fnTr) coerce(e *ctree.Expr, from, to int) *ctree.Expr {
	if e == nil || from == to || from == 0 || to == 0 {
		return e
	}
	d := fn.ft.d
	fp, tp := d.primitiveOf(from), d.primitiveOf(to)
	conv := func(p model.MayPanic) *ctree.Expr {
		return &ctree.Expr{Kind: ctree.ExprConvert, Site: e.Site, Type: fn.ft.typeRef(to), Convert: model.ConvertValue, X: e, Panics: p}
	}
	switch {
	case fp == "null" || tp == "void":
	case fp != "" && tp != "" && fp != tp:
		return conv(0)
	case fp != "" && tp == "":
		return conv(0) // boxed: a new (or cached) object of the primitive's class
	case fp == "" && tp != "" && d.typ(from).C != 0:
		return conv(model.PanicNilDeref)
	}
	return e
}

func (fn *fnTr) lit(k model.LitKind, text string, bits uint64, t *ctree.TypeRef, site ctree.Site) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprLit, Site: site, Type: t, Lit: k, Text: text, Bits: bits}
}

func boolType() *ctree.TypeRef { return ctree.Basic(model.BasicBool, 0) }
func intType() *ctree.TypeRef  { return ctree.Basic(model.BasicInt, 32) }

func (fn *fnTr) boolLit(b bool, site ctree.Site) *ctree.Expr {
	if b {
		return fn.lit(model.LitBool, "true", 1, boolType(), site)
	}
	return fn.lit(model.LitBool, "false", 0, boolType(), site)
}

func (fn *fnTr) intLit(i int, site ctree.Site) *ctree.Expr {
	return fn.lit(model.LitInt, fmt.Sprint(i), uint64(int64(i)), intType(), site)
}

func nodeSite(n *Node) ctree.Site { return ctree.Site{Start: n.S, End: n.E} }

// opaque is a not-modelled value (a call when call) of node n, its operands still evaluated.
func (fn *fnTr) opaque(n *Node, row uint16, why model.Reason, call bool, recv *ctree.Expr, args ...*ctree.Expr) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprOpaque, Site: nodeSite(n), Row: row, Reason: why, Call: call, Recv: recv, Args: args,
		Type: fn.ft.typeRef(n.T)}
	if call {
		e.Sym.Name = n.Name
	}
	return e
}

// ---- statements

func (fn *fnTr) blockInto(n *Node, out *[]*ctree.Stmt) { *out = append(*out, fn.stmt(n)) }

func (fn *fnTr) stmts(ns []*Node) []*ctree.Stmt {
	out := make([]*ctree.Stmt, 0, len(ns))
	for _, n := range ns {
		out = append(out, fn.stmt(n))
	}
	return out
}

func (fn *fnTr) stmt(n *Node) *ctree.Stmt {
	if n == nil {
		return nil
	}
	site, row := nodeSite(n), tableRow(n.K)
	s := &ctree.Stmt{Site: site, Row: row}
	switch n.K {
	case "BLOCK":
		s.Kind, s.List = ctree.StmtBlock, fn.stmts(n.Stmts)
	case "VARIABLE":
		return fn.local(n.Var)
	case "CLASS", "INTERFACE", "ENUM", "RECORD", "ANNOTATION_TYPE":
		fn.ft.class(n.Class, fn)
		s.Kind = ctree.StmtNull
	case "EXPRESSION_STATEMENT":
		s.Kind, s.X = ctree.StmtExpr, fn.expr(n.X)
		if c := fn.checked(n.X, s.X); c != nil {
			return c
		}
		if s.X == nil {
			s.Kind = ctree.StmtNull // a constructor call of a class whose constructor runs nothing (Object)
		}
	case "EMPTY_STATEMENT":
		s.Kind = ctree.StmtNull
	case "IF":
		s.Kind, s.X, s.Then, s.Else = ctree.StmtIf, fn.cond(n.Cond), fn.stmt(n.Then), fn.stmt(n.Else)
	case "WHILE_LOOP":
		s.Kind, s.X, s.Body = ctree.StmtWhile, fn.cond(n.Cond), fn.stmt(n.Body)
	case "DO_WHILE_LOOP":
		s.Kind, s.Body, s.X = ctree.StmtDoWhile, fn.stmt(n.Body), fn.cond(n.Cond)
	case "FOR_LOOP":
		s.Kind = ctree.StmtFor
		if len(n.Init) > 0 {
			s.Init = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row, Group: true, List: fn.stmts(n.Init)}
		}
		if n.Cond != nil {
			s.X = fn.cond(n.Cond)
		}
		for _, st := range n.Step {
			x := fn.expr(st.X)
			if s.Post == nil {
				s.Post = x
			} else {
				s.Post = &ctree.Expr{Kind: ctree.ExprSeq, Site: x.Site, Type: x.Type, X: s.Post, Y: x}
			}
		}
		s.Body = fn.stmt(n.Body)
	case "ENHANCED_FOR_LOOP":
		v := n.Var
		s.Kind, s.X = ctree.StmtForEach, fn.expr(n.X)
		s.Local = &ctree.Local{Name: v.Name, ID: fn.declare(v), Type: fn.ft.typeRef(v.T), Site: ctree.Site{Start: v.S, End: v.E}}
		s.Body = fn.stmt(n.Body)
	case "LABELED_STATEMENT":
		s.Kind, s.Name, s.Breakable, s.Body = ctree.StmtLabel, n.Label, true, fn.stmt(n.Body)
	case "SWITCH":
		return fn.switchStmt(n, n.Cases)
	case "SYNCHRONIZED":
		lock := fn.expr(n.Lock)
		decl, id := fn.temp(n.Lock.T, lock, nodeSite(n.Lock))
		return fn.monitor(site, decl, fn.use(id, n.Lock.T, nodeSite(n.Lock)), fn.stmt(n.Body))
	case "TRY":
		return fn.try(n)
	case "BREAK":
		s.Kind, s.Name = ctree.StmtBreak, n.Label
	case "CONTINUE":
		s.Kind, s.Name = ctree.StmtContinue, n.Label
	case "YIELD":
		if len(fn.yields) == 0 {
			fn.ft.fail("yield outside a switch expression at %d", n.S)
			return s
		}
		y := fn.yields[len(fn.yields)-1]
		s.Kind = ctree.StmtBlock
		s.List = []*ctree.Stmt{
			{Kind: ctree.StmtExpr, Site: site, Row: row, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Row: row,
				Type: fn.ft.typeRef(y.t), Target: fn.use(y.id, y.t, site), Y: fn.coerce(fn.expr(n.X), n.X.T, y.t)}},
			{Kind: ctree.StmtBreak, Site: site, Row: row, Name: y.label}}
	case "RETURN":
		s.Kind = ctree.StmtReturn
		if n.X != nil {
			s.X = fn.coerce(fn.expr(n.X), n.X.T, fn.result)
		}
	case "THROW":
		s.Kind, s.X = ctree.StmtThrow, fn.expr(n.X)
	case "ASSERT":
		// if (<assertions enabled>) if (!cond) throw new AssertionError(detail) (JLS 14.10): assertions run only when
		// the JVM enables them (-ea), a fact of how the program is run, so the code after it is not guarded by the
		// condition; the detail is evaluated only when the condition fails
		var args []*ctree.Expr
		sig := "()"
		if n.Detail != nil {
			args = append(args, fn.expr(n.Detail))
			sig = fn.assertionDetail(n.Detail.T)
		}
		failure := &ctree.Expr{Kind: ctree.ExprConstruct, Site: site, Row: rowAssertBuild, Heap: true, Args: args,
			Type: ctree.PointerTo(ctree.LibraryNamed(libPkg("java.lang"), "AssertionError")),
			Sym:  ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg("java.lang"), Owner: "AssertionError", Name: "<init>" + sig}}
		enabled := &ctree.Expr{Kind: ctree.ExprOpaque, Site: site, Row: rowAssertBuild, Reason: model.ReasonBuildModeDependent,
			Type: boolType()}
		s.Kind, s.Row, s.X = ctree.StmtIf, rowAssertBuild, enabled
		s.Then = &ctree.Stmt{Kind: ctree.StmtIf, Site: site, Row: rowAssertBuild,
			X:    &ctree.Expr{Kind: ctree.ExprOperator, Site: site, Type: boolType(), Op: model.OperatorNot, X: fn.cond(n.Cond)},
			Then: &ctree.Stmt{Kind: ctree.StmtThrow, Site: site, Row: rowAssertBuild, X: failure}}
	default:
		if why, ok := notModeled[n.K]; ok {
			s.Kind, s.Reason = ctree.StmtOpaque, why
			return s
		}
		if x := fn.expr(n); x != nil { // an expression in statement position (a lambda's body)
			s.Kind, s.X = ctree.StmtExpr, x
			return s
		}
		fn.ft.fail("statement of kind %s at %d", n.K, n.S)
	}
	return s
}

// cond is a condition: a boolean, unboxed from a Boolean.
func (fn *fnTr) cond(n *Node) *ctree.Expr {
	return fn.coerce(fn.expr(n), n.T, fn.ft.boolRow(n.T))
}

// boolRow is a boolean's type row when row t is Boolean's (unboxed where a condition reads it), else t.
func (ft *fileTr) boolRow(t int) int {
	if ft.d.unboxedOf(t) == "boolean" {
		for i, x := range ft.d.Types {
			if x.P == "boolean" {
				return i + 1
			}
		}
		ft.d.Types = append(ft.d.Types, &Type{P: "boolean"})
		return len(ft.d.Types)
	}
	return t
}

// monitor is body run holding the monitor of the object lock reads (decl declares the variable it reads, nil for
// none): entered before the body, exited on every way out of it (JLS 14.19). The monitor's operations are members
// of java.lang.Object no source declares, named as the JVM's instructions; a null lock throws on entry.
func (fn *fnTr) monitor(site ctree.Site, decl *ctree.Stmt, lock *ctree.Expr, body *ctree.Stmt) *ctree.Stmt {
	op := func(name string, x *ctree.Expr, p model.MayPanic) *ctree.Stmt {
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: rowMonitor, X: &ctree.Expr{Kind: ctree.ExprCall, Site: site,
			Row: rowMonitor, Type: ctree.Void(), Static: true, Recv: x, Panics: p,
			Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg("java.lang"), Owner: "Object", Name: name}}}
	}
	again := *lock
	list := []*ctree.Stmt{op("<monitorenter>", lock, model.PanicNilDeref),
		{Kind: ctree.StmtTry, Site: site, Row: rowMonitor, Body: body, Finally: op("<monitorexit>", &again, 0)}}
	if decl != nil {
		list = append([]*ctree.Stmt{decl}, list...)
	}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: rowMonitor, List: list}
}

// try is a try statement: its resources declared in order, each closed on every way out of the block in reverse
// order (before a catch or finally runs, JLS 14.20.3), then its handlers and finaliser.
func (fn *fnTr) try(n *Node) *ctree.Stmt {
	site, row := nodeSite(n), tableRow(n.K)
	var body *ctree.Stmt
	if len(n.Resources) == 0 {
		body = fn.stmt(n.Body)
	} else {
		// the resources are declared before the block that names them is read
		var list []*ctree.Stmt
		for _, r := range n.Resources {
			var decl *ctree.Stmt
			var t int
			if r.K == "VARIABLE" {
				decl, t = fn.local(r.Var), r.Var.T
			} else {
				decl, _ = fn.temp(r.T, fn.expr(r), nodeSite(r))
				t = r.T
			}
			lc := decl.Local
			decl.Local.Cleanup = fn.closeCall(fn.use(lc.ID, t, decl.Site), t, decl.Site)
			list = append(list, decl)
		}
		body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row, List: append(list, fn.stmt(n.Body))}
	}
	if len(n.Catches) == 0 && n.Finally == nil {
		return body
	}
	s := &ctree.Stmt{Kind: ctree.StmtTry, Site: site, Row: row, Body: body, Finally: fn.stmt(n.Finally)}
	for _, c := range n.Catches {
		v := c.Var
		cs := ctree.Site{Start: c.S, End: c.E}
		cc := &ctree.Catch{Site: cs, Local: &ctree.Local{Name: v.Name, ID: fn.declare(v), Type: fn.ft.typeRef(v.T),
			Site: ctree.Site{Start: v.S, End: v.E}}}
		for _, t := range c.Types {
			cc.Types = append(cc.Types, fn.ft.typeRef(t))
		}
		cc.Body = fn.stmt(c.Body)
		s.Catches = append(s.Catches, cc)
	}
	return s
}

// assertionDetail is the erased signature of the AssertionError constructor an assert statement's detail of type row
// t builds the error with (JLS 14.10: the constructor of one parameter its type selects): a primitive's own,
// byte and short widened to int, Object for a reference.
func (fn *fnTr) assertionDetail(t int) string {
	switch p := fn.ft.d.primitiveOf(t); p {
	case "boolean", "char", "int", "long", "float", "double":
		return "(" + p + ")"
	case "byte", "short":
		return "(int)"
	}
	return "(java.lang.Object)"
}

// closeCall is the call of close() on a resource of type row t: the unit's class's own or inherited close, or the
// library class's (AutoCloseable's when the class's hierarchy leaves the unit without one), which a subtype not
// closed by final may override: its slot is AutoCloseable's close().
func (fn *fnTr) closeCall(recv *ctree.Expr, t int, site ctree.Site) *ctree.Expr {
	sym := ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg("java.lang"), Owner: "AutoCloseable", Name: "close()", Match: "close()"}
	if r := fn.ft.d.classOf(t); r != nil {
		if r.Origin == "source" {
			if owner := fn.ft.u.declarer(r.Bin, "close", "()"); owner != "" {
				ov, ord := fn.ft.u.ordinal(owner, "close", "()")
				sym = ctree.Sym{Kind: ctree.SymMethod, Owner: owner, Name: "close", Overload: ov, Ord: ord}
			}
		} else {
			sym = ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg(r.Pkg), Owner: libOwner(r), Name: "close()"}
			if !r.Final {
				sym.Match = "close()"
			}
		}
	}
	return &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: tableRow("TRY"), Type: ctree.Void(), Recv: recv, Sym: sym}
}

// ---- switch

// switchStmt is a switch over selector n.X with cases: a switch over constants (an integer, a String, an enum) goes
// to the case whose constant equals the selector; a switch with patterns or guards tests its cases in order, the
// first that matches giving the index the kit's switch goes to (so a case still falls through as written).
func (fn *fnTr) switchStmt(n *Node, cases []*Node) *ctree.Stmt {
	site, row := nodeSite(n), tableRow(n.K)
	patterns := n.Patterns
	for _, c := range cases {
		if c.Guard != nil {
			patterns = true
		}
	}
	sw := &ctree.Stmt{Kind: ctree.StmtSwitch, Site: site, Row: row}
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row}
	if !patterns {
		if fn.ft.isString(n.X.T) {
			sw.Row = rowStringSwitch
		}
		sw.X = fn.coerce(fn.expr(n.X), n.X.T, fn.ft.primitiveRow(n.X.T)) // a switch over a null box throws unboxing it
		for _, c := range cases {
			for i, l := range c.Labels {
				cs := &ctree.Stmt{Kind: ctree.StmtCase, Site: nodeSite(l), Row: tableRow(l.K)}
				if l.K == "CONSTANT_CASE_LABEL" {
					cs.X = fn.expr(l.X)
				}
				if i == len(c.Labels)-1 {
					cs.Body = fn.caseBody(c)
				}
				body.List = append(body.List, cs)
			}
		}
		sw.Body = body
		return sw
	}
	decl, id := fn.temp(n.X.T, fn.expr(n.X), nodeSite(n.X))
	var decls []*ctree.Stmt
	sel := func() *ctree.Expr { return fn.use(id, n.X.T, nodeSite(n.X)) }
	// the index of the first case that matches, -1 for none
	var tests []*ctree.Expr
	for i, c := range cases {
		var m *ctree.Expr
		isDefault := false
		for _, l := range c.Labels {
			var t *ctree.Expr
			switch l.K {
			case "DEFAULT_CASE_LABEL":
				isDefault = true
				continue
			case "CONSTANT_CASE_LABEL":
				t = fn.equals(sel(), l.X)
			case "PATTERN_CASE_LABEL":
				t = fn.match(l.Pat, sel(), n.X.T, &decls, false)
			default:
				fn.ft.fail("case label of kind %s at %d", l.K, l.S)
				continue
			}
			if m == nil {
				m = t
			} else {
				m = &ctree.Expr{Kind: ctree.ExprLogical, Site: t.Site, Type: boolType(), X: m, Y: t}
			}
		}
		if m != nil && c.Guard != nil {
			m = &ctree.Expr{Kind: ctree.ExprLogical, Site: nodeSite(c.Guard), Type: boolType(), And: true, X: m, Y: fn.cond(c.Guard)}
		}
		cs := &ctree.Stmt{Kind: ctree.StmtCase, Site: nodeSite(c), Row: tableRow(c.K), Body: fn.caseBody(c)}
		if m != nil {
			tests = append(tests, &ctree.Expr{Kind: ctree.ExprCond, Site: m.Site, Type: intType(), X: m, Then: fn.intLit(i, m.Site)})
			cs.X = fn.intLit(i, nodeSite(c))
			if isDefault { // case null, default: a second label, the default
				body.List = append(body.List, cs)
				cs = &ctree.Stmt{Kind: ctree.StmtCase, Site: nodeSite(c), Row: tableRow(c.K), Body: &ctree.Stmt{Kind: ctree.StmtNull, Site: nodeSite(c)}}
				body.List[len(body.List)-1], cs = cs, body.List[len(body.List)-1]
			}
		}
		body.List = append(body.List, cs)
	}
	idx := fn.intLit(-1, site)
	for i := len(tests) - 1; i >= 0; i-- {
		tests[i].Else = idx
		idx = tests[i]
	}
	sw.X, sw.Body = idx, body
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row, List: append(append([]*ctree.Stmt{decl}, decls...), sw)}
}

// primitiveRow is the primitive's row a boxed type row t unboxes to (t for any other).
func (ft *fileTr) primitiveRow(t int) int {
	p := ft.d.unboxedOf(t)
	if p == "" {
		return t
	}
	for i, x := range ft.d.Types {
		if x.P == p {
			return i + 1
		}
	}
	ft.d.Types = append(ft.d.Types, &Type{P: p})
	return len(ft.d.Types)
}

// caseBody is a case's statements; a rule (case L ->) ends the switch when its body completes, and an expression
// rule of a switch expression yields its value.
func (fn *fnTr) caseBody(c *Node) *ctree.Stmt {
	site := nodeSite(c)
	s := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: tableRow(c.K)}
	if !c.Arrow {
		s.List = fn.stmts(c.Stmts)
		return s
	}
	r := c.Rule
	switch {
	case r.K == "BLOCK" || r.K == "THROW" || r.K == "EXPRESSION_STATEMENT":
		s.List = []*ctree.Stmt{fn.stmt(r)}
	case len(fn.yields) > 0 && fn.yieldsHere(c):
		s.List = []*ctree.Stmt{fn.stmt(&Node{K: "YIELD", S: r.S, E: r.E, X: r})}
		return s
	default:
		s.List = []*ctree.Stmt{{Kind: ctree.StmtExpr, Site: nodeSite(r), Row: tableRow(r.K), X: fn.expr(r)}}
	}
	if c.Completes || r.K != "BLOCK" && r.K != "THROW" {
		s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtBreak, Site: site, Row: tableRow(c.K)})
	}
	return s
}

// yieldsHere reports a case of the switch expression being translated: its expression rule is the value.
func (fn *fnTr) yieldsHere(c *Node) bool { return fn.yields[len(fn.yields)-1].cases[c] }

// switchExpr is a switch expression: the switch run, each yield storing the value in a variable and leaving it.
func (fn *fnTr) switchExpr(n *Node) *ctree.Expr {
	site := nodeSite(n)
	decl, id := fn.temp(n.T, nil, site)
	fn.labels++
	y := yieldTo{label: fmt.Sprintf("switch$%d", fn.labels), id: id, t: n.T, cases: map[*Node]bool{}}
	for _, c := range n.Cases {
		y.cases[c] = true
	}
	fn.yields = append(fn.yields, y)
	sw := fn.switchStmt(n, n.Cases)
	fn.yields = fn.yields[:len(fn.yields)-1]
	st := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: tableRow(n.K), List: []*ctree.Stmt{decl,
		{Kind: ctree.StmtLabel, Site: site, Row: tableRow(n.K), Name: y.label, Breakable: true, Body: sw}}}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: site, Row: tableRow(n.K), Type: fn.ft.typeRef(n.T), Stmt: st, X: fn.use(id, n.T, site)}
}

// equals is whether value v equals constant label x: a String's equals, an enum constant's or a primitive's ==.
func (fn *fnTr) equals(v *ctree.Expr, x *Node) *ctree.Expr {
	c := fn.expr(x)
	site := nodeSite(x)
	if r := fn.ft.d.classOf(x.T); r != nil && r.Bin == "java.lang.String" {
		return &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: rowStringSwitch, Type: boolType(), Recv: c, Args: []*ctree.Expr{v},
			Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg("java.lang"), Owner: "String", Name: "equals(java.lang.Object)"}}
	}
	return &ctree.Expr{Kind: ctree.ExprOperator, Site: site, Row: tableRow(x.K), Type: boolType(), Op: model.OperatorEq, X: v, Y: c}
}

// ---- patterns

// match is whether v, a variable's value of type row vt, matches pattern p, binding the pattern's variables (their
// declarations, and the variables holding the parts it reads, go to decls). A nested type pattern the component's
// type always satisfies matches every value, null too (JLS 14.30.3).
func (fn *fnTr) match(p *Node, v *ctree.Expr, vt int, decls *[]*ctree.Stmt, nested bool) *ctree.Expr {
	site := nodeSite(p)
	switch p.K {
	case "BINDING_PATTERN":
		b := p.Var
		*decls = append(*decls, &ctree.Stmt{Kind: ctree.StmtLocal, Site: site, Row: tableRow(p.K),
			Local: &ctree.Local{Name: b.Name, ID: fn.declare(b), Type: fn.ft.typeRef(b.T), Site: ctree.Site{Start: b.S, End: b.E}}})
		t := fn.ft.typeRef(b.T)
		target := &ctree.Expr{Kind: ctree.ExprLocal, Site: site, Type: t, Local: fn.ids[b.L]}
		if fn.ft.d.primitiveOf(b.T) != "" || nested && fn.ft.sameClass(b.T, vt) {
			bind := &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Row: tableRow(p.K), Type: t, Target: target, Y: fn.coerce(v, vt, b.T)}
			return &ctree.Expr{Kind: ctree.ExprSeq, Site: site, Type: boolType(), X: bind, Y: fn.boolLit(true, site)}
		}
		again := *v
		bind := &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Row: tableRow(p.K), Type: t, Target: target,
			Y: &ctree.Expr{Kind: ctree.ExprTypeAssert, Site: site, Row: tableRow(p.K), Type: t, Assert: model.AssertRefine, X: &again, Asserted: t}}
		return &ctree.Expr{Kind: ctree.ExprLogical, Site: site, Type: boolType(), And: true,
			X: &ctree.Expr{Kind: ctree.ExprTypeAssert, Site: site, Row: tableRow(p.K), Type: boolType(), Assert: model.AssertTest, X: v, Asserted: t},
			Y: &ctree.Expr{Kind: ctree.ExprSeq, Site: site, Type: boolType(), X: bind, Y: fn.boolLit(true, site)}}
	case "DECONSTRUCTION_PATTERN":
		rec := fn.ft.d.ref(p.Record)
		t := fn.ft.typeRef(p.T)
		decl, id := fn.temp(p.T, nil, site)
		*decls = append(*decls, decl)
		again := *v
		parts := []*ctree.Expr{
			{Kind: ctree.ExprTypeAssert, Site: site, Row: tableRow(p.K), Type: boolType(), Assert: model.AssertTest, X: v, Asserted: t},
			{Kind: ctree.ExprSeq, Site: site, Type: boolType(), Y: fn.boolLit(true, site),
				X: &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Type: t, Target: fn.use(id, p.T, site),
					Y: &ctree.Expr{Kind: ctree.ExprTypeAssert, Site: site, Row: tableRow(p.K), Type: t, Assert: model.AssertRefine, X: &again, Asserted: t}}}}
		var comps []string
		if rec != nil && rec.Origin == "source" {
			if info := fn.ft.u.classes[rec.Bin]; info != nil {
				comps = info.components
			}
		}
		for i, np := range p.Nested {
			ns := nodeSite(np)
			var get *ctree.Expr
			if i < len(comps) {
				ov, ord := fn.ft.u.ordinal(rec.Bin, comps[i], "()")
				get = &ctree.Expr{Kind: ctree.ExprCall, Site: ns, Row: tableRow(p.K), Type: fn.ft.typeRef(np.T), Recv: fn.use(id, p.T, site),
					Sym: ctree.Sym{Kind: ctree.SymMethod, Owner: rec.Bin, Name: comps[i], Overload: ov, Ord: ord}}
			} else {
				// a library record's components are not in its type's row: the accessor the pattern calls is not known
				get = &ctree.Expr{Kind: ctree.ExprOpaque, Site: ns, Row: rowLibraryRecord, Reason: model.ReasonUnsupportedConstruct,
					Call: true, Recv: fn.use(id, p.T, site), Type: fn.ft.typeRef(np.T)}
			}
			cd, cid := fn.temp(np.T, nil, ns)
			*decls = append(*decls, cd)
			parts = append(parts, &ctree.Expr{Kind: ctree.ExprSeq, Site: ns, Type: boolType(),
				X: &ctree.Expr{Kind: ctree.ExprAssign, Site: ns, Type: get.Type, Target: fn.use(cid, np.T, ns), Y: get},
				Y: fn.match(np, fn.use(cid, np.T, ns), np.T, decls, true)})
		}
		m := parts[0]
		for _, x := range parts[1:] {
			m = &ctree.Expr{Kind: ctree.ExprLogical, Site: site, Type: boolType(), And: true, X: m, Y: x}
		}
		return m
	case "ANY_PATTERN":
		return fn.boolLit(true, site)
	}
	fn.ft.fail("pattern of kind %s at %d", p.K, p.S)
	return fn.boolLit(false, site)
}

// sameClass reports type rows a and b naming one class (a pattern of the component's own type).
func (ft *fileTr) sameClass(a, b int) bool {
	if a == b {
		return true
	}
	ra, rb := ft.d.classOf(a), ft.d.classOf(b)
	return ra != nil && rb != nil && ra.Bin == rb.Bin
}

// ---- constructors

// constructorBody is a constructor's body: its explicit or implicit call of another constructor first, then (when
// that call is a superclass's) the instance field initialisers and instance initialisers in source order (JLS
// 12.5), then its own statements; a compact canonical constructor assigns the record's fields from its parameters
// last.
func (fn *fnTr) constructorBody(c *Class, m *Member) *ctree.Stmt {
	site := nodeSite(m.Body)
	s := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: tableRow("BLOCK")}
	rest := m.Body.Stmts
	this := false
	if len(rest) > 0 && ctorCall(rest[0]) != "" {
		this = ctorCall(rest[0]) == "this"
		s.List = append(s.List, fn.stmt(rest[0]))
		rest = rest[1:]
	} else if info := fn.ft.u.classes[c.Bin]; info != nil && info.super != "" && c.Kind == "CLASS" {
		// the implicit super(): the superclass's constructor of no parameters
		ov, ord := fn.ft.u.ordinal(info.super, "<init>", "()")
		s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: rowImplicitMember,
			X: &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: rowImplicitMember, Type: ctree.Void(), Static: true, Recv: fn.this(site),
				Sym: ctree.Sym{Kind: ctree.SymMethod, Owner: info.super, Name: "<init>", Overload: ov, Ord: ord}}})
	}
	if !this {
		for _, mm := range c.Members {
			switch {
			case mm.M == "field" && mm.Init != nil && !has(mm.Mods, "static"):
				ms := ctree.Site{Start: mm.S, End: mm.E}
				s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: ms, Row: rowFieldInit, X: &ctree.Expr{Kind: ctree.ExprAssign,
					Site: ms, Row: rowFieldInit, Type: fn.ft.typeRef(mm.T), Y: fn.coerce(fn.expr(mm.Init), mm.Init.T, mm.T),
					Target: &ctree.Expr{Kind: ctree.ExprField, Site: ms, Type: fn.ft.typeRef(mm.T), X: fn.this(ms),
						Sym: ctree.Sym{Kind: ctree.SymField, Owner: c.Bin, Name: mm.Name}}}})
			case mm.M == "init":
				s.List = append(s.List, fn.stmt(mm.Body))
			}
		}
	}
	s.List = append(s.List, fn.stmts(rest)...)
	if m.Compact {
		for _, p := range m.Params {
			ps := ctree.Site{Start: p.S, End: p.E}
			s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: ps, Row: rowImplicitMember, X: &ctree.Expr{Kind: ctree.ExprAssign,
				Site: ps, Row: rowImplicitMember, Type: fn.ft.typeRef(p.T), Y: fn.use(fn.ids[p.L], p.T, ps),
				Target: &ctree.Expr{Kind: ctree.ExprField, Site: ps, Type: fn.ft.typeRef(p.T), X: fn.this(ps),
					Sym: ctree.Sym{Kind: ctree.SymField, Owner: c.Bin, Name: p.Name}}}})
		}
	}
	return s
}

// ctorCall is "this" or "super" for a statement calling another constructor ("" for any other).
func ctorCall(n *Node) string {
	if n.K != "EXPRESSION_STATEMENT" || n.X == nil || n.X.K != "METHOD_INVOCATION" {
		return ""
	}
	if n.X.Name == "this" || n.X.Name == "super" {
		return n.X.Name
	}
	return ""
}

// noConstructorRun are the library classes whose constructor a subclass's constructor calls to no effect.
var noConstructorRun = map[string]bool{"java.lang.Object": true, "java.lang.Enum": true, "java.lang.Record": true}

// ---- the unit's classes, as the translation reads them

// declarer is the class of the unit declaring method name with erased signature sig that class bin inherits ("":
// none of the unit's classes in its hierarchy declares it).
func (u *unit) declarer(bin, name, sig string) string {
	seen := map[string]bool{}
	var find func(c string) string
	find = func(c string) string {
		info := u.classes[c]
		if info == nil || seen[c] {
			return ""
		}
		seen[c] = true
		sigs := info.overloads[name]
		if i := sort.SearchStrings(sigs, sig); i < len(sigs) && sigs[i] == sig {
			return c
		}
		if d := find(info.super); d != "" {
			return d
		}
		for _, i := range info.ifaces {
			if d := find(i); d != "" {
				return d
			}
		}
		return ""
	}
	return find(bin)
}

// captures reports a local variable numbered l that local or anonymous class bin holds a copy of.
func (ft *fileTr) captures(bin string, l int) bool {
	for _, x := range ft.copies[bin] {
		if x == l {
			return true
		}
	}
	return false
}

// localCopies are the variables of enclosing callables local or anonymous class c names: each one its bodies read
// that none of its own declarations declares, in file order (javac's val$ fields).
func localCopies(c *Class) []int {
	used, declared := map[int]bool{}, map[int]bool{}
	var vars func(v *Var)
	var node func(n *Node)
	var class func(c *Class)
	vars = func(v *Var) {
		if v != nil {
			declared[v.L] = true
		}
	}
	node = func(n *Node) {
		walkNodes(n, func(x *Node) {
			if x.L != 0 {
				used[x.L] = true
			}
			vars(x.Var)
			for _, p := range x.Params {
				vars(p)
			}
			for _, k := range x.Catches {
				vars(k.Var)
			}
			if x.Class != nil {
				class(x.Class)
			}
		})
	}
	class = func(c *Class) {
		for _, m := range c.Members {
			for _, p := range m.Params {
				vars(p)
			}
			for _, n := range []*Node{m.Body, m.Init, m.Default} {
				node(n)
			}
			if m.Class != nil {
				class(m.Class)
			}
		}
	}
	class(c)
	var out []int
	for l := range used {
		if !declared[l] {
			out = append(out, l)
		}
	}
	sort.Ints(out)
	return out
}

// varOf is the declaration of the variable numbered l when fn or a callable enclosing it declares it (nil: none).
func (fn *fnTr) varOf(l int) *Var {
	for x := fn; x != nil; {
		if _, ok := x.ids[l]; ok {
			return x.ft.vars[l]
		}
		switch {
		case x.parent != nil:
			x = x.parent
		default:
			x = x.encl
		}
	}
	return nil
}
