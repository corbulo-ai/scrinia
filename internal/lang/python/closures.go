package python

import (
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Closures. A def inside a function (or inside a block of module-level code), a lambda and a comprehension are
// closures: callables of their own scope that capture the enclosing function's variables by reference — Python's
// closures share cells, so a write by either side is seen by the other. symtable states each scope's free names:
// those are its captures. A captured self is the enclosing method's receiver.

// classCell is the implicit free variable of a method that uses super(): its class.
const classCell = "__class__"

// child is the translation of closure node n inside x, and its captures.
func (x *fn) child(n *Node) (*fn, []ctree.Capture) {
	c := &fn{u: x.u, m: x.m, cls: x.cls, scope: n.Scope, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{},
		caughtNames: map[string]int{}, local: map[string]binding{}, def: n, classRecv: classRecvIn(x, n)}
	for k, v := range x.local { // an import of the enclosing function is a variable of it: seen through the capture
		c.local[k] = v
	}
	var names []string
	for name, flags := range n.Scope {
		// __class__ is the implicit cell a method's zero-argument super() reads (symtable lists it free in every
		// function inside a method that names super): the class object, which no variable of ours holds
		if has(flags, "free") && name != classCell {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var caps []ctree.Capture
	for _, name := range names {
		if name == x.self && x.self != "" {
			c.self = name
			caps = append(caps, ctree.Capture{This: true, Name: "this", ByRef: true, Type: ctree.PointerTo(ctree.Named(x.cls.qn)), Site: site(n)})
			continue
		}
		if _, imported := x.local[name]; imported {
			continue // the enclosing function's import: a binding, resolved statically on both sides
		}
		t := x.typeOfLocal(name)
		if tt, ok := x.types[name]; ok {
			c.types[name] = tt
		}
		caps = append(caps, ctree.Capture{Outer: x.id(name), Inner: c.id(name), Name: name, Type: t, ByRef: true,
			Written: has(n.Scope[name], "assigned"), Site: site(n)})
	}
	return c, caps
}

// classRecvIn is the class method's receiver x's scope sees, as the scope of n inside it sees it.
func classRecvIn(x *fn, n *Node) string {
	if x.classRecv != "" && has(n.Scope[x.classRecv], "free") {
		return x.classRecv
	}
	return ""
}

// closure is the value of a def or lambda node n inside x.
func (x *fn) closure(n *Node) *ctree.Expr {
	c, caps := x.child(n)
	f := &ctree.Func{Kind: model.CallableClosure, Site: site(n), Captures: caps}
	c.fnc = f
	c.fill(f, n, positional(n))
	return &ctree.Expr{Kind: ctree.ExprClosure, Site: site(n), Type: unknownType(), Func: f}
}

// lambda is the value of lambda n inside x: its parameters' defaults, evaluated once where the lambda stands (the
// enclosing scope's code, in order, as a def statement's are: defStmt), then its closure.
func (x *fn) lambda(n *Node) *ctree.Expr {
	args := n.Node("args")
	var defaults []*ctree.Expr
	for _, d := range append(append([]*Node(nil), args.List("defaults")...), args.List("kw_defaults")...) {
		if d != nil { // a keyword-only parameter without a default has a null in kw_defaults
			defaults = append(defaults, x.expr(d))
		}
	}
	e := x.closure(n)
	for i := len(defaults) - 1; i >= 0; i-- {
		e = &ctree.Expr{Kind: ctree.ExprSeq, Site: e.Site, Type: e.Type, X: defaults[i], Y: e}
	}
	return e
}

// ownerOf is the class whose method def n is (nil: a module function). It is read from the classes' declaration
// (unit.declare), never by scanning every class body: a program of many classes asks it once per def statement.
func (u *unit) ownerOf(n *Node) *class {
	return u.methodOf[n]
}

// comprehension is a comprehension as Python runs it: a closure of its own scope called in place with its first
// iterable (evaluated outside, the closure's parameter .0). It is lowered as a closure rather than inlined as a
// loop because its variables are its own scope's (an inline loop would write the enclosing function's variables of
// the same names); the element flow is kept inside: each element the body computes is appended to (a dict
// comprehension: stored under its key in) the result the closure returns, and a generator expression yields it.
func (x *fn) comprehension(n *Node) *ctree.Expr {
	at := site(n)
	c, caps := x.child(n)
	f := &ctree.Func{Kind: model.CallableClosure, Site: at, Captures: caps, Result: unknownType(), Generator: n.C == "GeneratorExp"}
	gens := n.List("generators")
	if len(gens) == 0 {
		n.fail("a comprehension without generators")
		return x.opaque(n, x.row(n), model.ReasonInternalFailure, nil)
	}
	outer, runsSteps := x.iterated(gens[0].Node("iter"), gens[0].Int("is_async") != 0)
	first := outer.Type // what .0 holds: the first iterable, evaluated outside
	if first == nil || first.Kind == ctree.TypeUnknown {
		first = x.typeOf(gens[0].Node("iter"))
	}
	if outer.Kind == ctree.ExprCall && x.classOf(gens[0].Node("iter")) != "" && x.runs(gens[0].Node("iter"), iterMethods...).name == "__iter__" {
		first = unknownType() // what the class's __iter__ returns, not the object
	}
	c.types[".0"] = first
	f.Params = []*ctree.Param{{Name: ".0", Local: c.id(".0"), Type: first, Site: at}}
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at}
	for name, flags := range n.Scope {
		if has(flags, "local") && !has(flags, "parameter") {
			body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{Name: name, ID: c.id(name), Type: unknownType(), Site: at}})
		}
	}
	sort.Slice(body.List, func(i, j int) bool { return body.List[i].Local.Name < body.List[j].Local.Name })
	var result *ctree.Stmt
	switch n.C {
	case "ListComp", "SetComp":
		result = c.tempLocal("result", n, &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: ctree.SliceOf(unknownType())})
	case "DictComp":
		result = c.tempLocal("result", n, &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: ctree.MapOf(unknownType(), unknownType()), Keys: []*ctree.Expr{}})
	}
	if result != nil {
		body.List = append(body.List, result)
	}
	var inner *ctree.Stmt
	switch n.C {
	case "ListComp", "SetComp":
		inner = c.setTemp(result, &ctree.Expr{Kind: ctree.ExprExt, Site: site(n.Node("elt")), Type: result.Local.Type,
			X: c.useTemp(result), Y: c.expr(n.Node("elt")), Ext: appendOp{}})
	case "DictComp":
		inner = &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at,
			Target: &ctree.Expr{Kind: ctree.ExprIndex, Site: at, Type: unknownType(), X: c.useTemp(result), Y: c.expr(n.Node("key"))},
			Y:      c.expr(n.Node("value"))}}
	default:
		inner = &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprYield, Site: at, Type: unknownType(), X: c.expr(n.Node("elt"))}}
	}
	for i := len(gens) - 1; i >= 0; i-- {
		g := gens[i]
		for j := len(g.List("ifs")) - 1; j >= 0; j-- {
			cond := g.List("ifs")[j]
			inner = &ctree.Stmt{Kind: ctree.StmtIf, Site: site(cond), X: c.test(cond), Then: inner}
		}
		if i == 0 {
			inner = c.forEach(g, g.Node("target"), &ctree.Expr{Kind: ctree.ExprLocal, Site: site(g.Node("iter")), Type: first, Local: c.id(".0")},
				inner, g.Int("is_async") != 0, runsSteps)
			continue
		}
		iter, runs := c.iterated(g.Node("iter"), g.Int("is_async") != 0)
		inner = c.forEach(g, g.Node("target"), iter, inner, g.Int("is_async") != 0, runs)
	}
	body.List = append(body.List, inner)
	if result != nil {
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, X: c.useTemp(result)})
	}
	f.Body = body
	made := unknownType() // a generator expression's value: a generator
	if t := displayType(n); t != nil {
		made = t // a list, set or dict comprehension's: the collection it built
	}
	return &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Type: made,
		X: &ctree.Expr{Kind: ctree.ExprClosure, Site: at, Type: unknownType(), Func: f}, Args: []*ctree.Expr{outer}}
}

// forEach iterates iter binding target (a name, a tuple of targets, an attribute or element) and runs body; an
// async loop awaits each step the iterator hands (its __anext__) and binds the awaited value. runs: its steps may run
// code not established (iterated).
func (x *fn) forEach(at, target *Node, iter *ctree.Expr, body *ctree.Stmt, async, runs bool) *ctree.Stmt {
	if target.C == "Name" && !async && x.isLocal(target.Str("id")) {
		name := target.Str("id")
		return &ctree.Stmt{Kind: ctree.StmtForEach, Site: site(at), X: iter, Body: body, Overloadable: runs,
			Local: &ctree.Local{Name: name, ID: x.id(name), Type: x.typeOfLocal(name), Site: site(target)}}
	}
	step := &ctree.Local{Name: "step", ID: x.id("step@" + strconv.Itoa(int(target.S))), Type: unknownType(), Site: site(target)}
	v := &ctree.Expr{Kind: ctree.ExprLocal, Site: site(target), Type: unknownType(), Local: step.ID}
	if async {
		v = &ctree.Expr{Kind: ctree.ExprAwait, Site: site(target), Type: unknownType(), X: v}
	}
	bind := x.bindTarget(target, v)
	return &ctree.Stmt{Kind: ctree.StmtForEach, Site: site(at), X: iter, Local: step, Overloadable: runs,
		Body: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(at), List: append(bind, body)}}
}

// bindTarget stores v into an assignment target: a name, an attribute, an element, or each part of a tuple or list
// target from the element of v at its position (a starred part takes the rest: not modelled).
func (x *fn) bindTarget(t *Node, v *ctree.Expr) []*ctree.Stmt {
	at := site(t)
	if t.C == "Tuple" || t.C == "List" {
		tmp := x.tempLocal("unpack", t, v)
		out := []*ctree.Stmt{tmp}
		for i, e := range t.List("elts") {
			if e.C == "Starred" {
				out = append(out, &ctree.Stmt{Kind: ctree.StmtOpaque, Site: site(e), Row: x.row(e), Reason: model.ReasonUnsupportedConstruct,
					Exprs: []*ctree.Expr{x.useTemp(tmp)}})
				continue
			}
			idx := &ctree.Expr{Kind: ctree.ExprLit, Site: site(e), Type: ctree.Basic(model.BasicInt, 0), Lit: model.LitInt, Text: strconv.Itoa(i), Bits: uint64(i)}
			out = append(out, x.bindTarget(e, &ctree.Expr{Kind: ctree.ExprIndex, Site: site(e), Type: unknownType(), X: x.useTemp(tmp), Y: idx,
				Panics: model.PanicIndexRange})...)
		}
		return out
	}
	if tg := x.target(t); tg != nil {
		return []*ctree.Stmt{{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Target: tg, Y: v}}}
	}
	return []*ctree.Stmt{{Kind: ctree.StmtOpaque, Site: at, Row: x.row(t), Reason: model.ReasonUnsupportedConstruct, Exprs: []*ctree.Expr{v}}}
}

// literalUnpack is a, b = x, y: a target tuple or list unpacking a tuple or list display of as many elements, none
// starred (Python reference, "Assignment statements"). The display's elements are evaluated left to right, then
// each target is bound to its own element in order: the unpacking cannot fail, and no element of a sequence is
// read (paramiko util.py `u1, u2, u3 = 1, 0, m` was three reads of a fresh tuple that may raise IndexError).
func (x *fn) literalUnpack(at, t, v *Node) (*ctree.Stmt, bool) {
	if (t.C != "Tuple" && t.C != "List") || v == nil || (v.C != "Tuple" && v.C != "List") {
		return nil, false
	}
	ts, vs := t.List("elts"), v.List("elts")
	if len(ts) != len(vs) {
		return nil, false
	}
	for i := range ts {
		if ts[i].C == "Starred" || vs[i].C == "Starred" {
			return nil, false
		}
	}
	out := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(at), Row: x.row(at)}
	tmps := make([]*ctree.Stmt, len(vs))
	for i, e := range vs {
		tmps[i] = x.tempLocal("value", e, x.expr(e))
		out.List = append(out.List, tmps[i])
	}
	for i, e := range ts {
		out.List = append(out.List, x.bindTarget(e, x.useTemp(tmps[i]))...)
	}
	return out, true
}

// appendOp appends Y to the collection X: the collection with the element added (its elements include Y).
type appendOp struct{}

// Lower writes the append.
func (appendOp) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	coll, v := l.Expr(e.X), l.Expr(e.Y)
	return l.Ops().Append(l.Head(e), coll, v)
}

// captured reports a free name of the closure that is a captured variable: not the class cell, and not a name the
// enclosing function's import statements bind (that is a binding, resolved statically on both sides).
func (x *fn) captured(name string) bool {
	_, imported := x.local[name]
	return has(x.scope[name], "free") && name != classCell && !imported
}
