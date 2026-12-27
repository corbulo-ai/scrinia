package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Rows the body translation counts on, or leaves pending on (table.go).
const (
	rStorageRef     uint16 = 332
	rShortCircuit   uint16 = 320
	rDelete         uint16 = 321
	rConversion     uint16 = 328
	rCallOptions    uint16 = 322
	rLowLevel       uint16 = 323
	rRequire        uint16 = 324
	rRevertCall     uint16 = 325
	rSelfdestruct   uint16 = 326
	rAbi            uint16 = 327
	rEnvironment    uint16 = 329
	rSuper          uint16 = 330
	rCreate         uint16 = 331
	rMemberCall     uint16 = 337
	rBuiltinCall    uint16 = 338
	rGasleft        uint16 = 339
	rAddressMember  uint16 = 340
	rPlaceholder    uint16 = 341
	rTypeMember     uint16 = 342
	rDispatchedCall uint16 = 343
	rEmit           uint16 = 98
	rRevert         uint16 = 94
	rTry            uint16 = 96
	rAssembly       uint16 = 99
	rMetaType       uint16 = 141
)

// block translates a function body or a block: its statements in a scope of their own; an unchecked block's
// arithmetic is recorded (unchecked).
func (x *bx) block(n treesitter.Node) {
	x.push()
	unchecked := false
	for _, c := range x.named(n) {
		if x.w.kind(c) == "unchecked" {
			unchecked = true
			x.uncheck++
			continue
		}
		x.statement(c)
	}
	if unchecked {
		x.uncheck--
	}
	x.pop()
}

// statement translates one statement; statements after a jump are unreachable but still translated.
func (x *bx) statement(n treesitter.Node) {
	n = x.unwrap(n)
	x.b.Ensure()
	if n.IsError() || n.IsMissing() || x.gapIn(n) {
		x.gap(n)
		return
	}
	switch x.w.kind(n) {
	case "block_statement":
		x.block(n)
	case "expression_statement":
		for _, c := range x.named(n) {
			x.expr(c)
		}
	case "variable_declaration_statement":
		x.varDecl(n)
	case "if_statement":
		x.ifStmt(n)
	case "while_statement":
		x.whileStmt(n)
	case "do_while_statement":
		x.doStmt(n)
	case "for_statement":
		x.forStmt(n)
	case "break_statement", "continue_statement":
		x.jumpStmt(n)
	case "return_statement":
		x.returnStmt(n)
	case "emit_statement":
		x.emit(n)
	case "revert_statement":
		x.revertStmt(n)
	case "try_statement":
		x.tryStmt(n)
	case "assembly_statement":
		x.assembly(n)
	default:
		x.fail("line %d: a %s statement", x.w.line(n.Start()), x.w.kind(n))
	}
}

// gapIn reports a statement holding a syntax gap outside the statements nested in it (a block, or the body of an
// if or a loop, is translated statement by statement: the gap stays in the innermost statement holding it).
func (x *bx) gapIn(n treesitter.Node) bool {
	if !n.HasError() {
		return false
	}
	switch x.w.kind(n) {
	case "block_statement":
		return false
	case "if_statement", "while_statement", "do_while_statement", "for_statement":
		for i := range n.ChildCount() {
			c, _ := n.Child(i)
			if c.HasError() && x.w.kind(c) != "statement" && x.w.kind(c) != "block_statement" {
				return true
			}
		}
		return false
	}
	return true
}

// varDecl is `T x = e;`, `T x;` (zero), `(T a, , U b) = e;` and the pre-0.5 `var (a, b) = e;`: the value is
// evaluated before the variables come into scope; a storage variable refers to the state cell its value is
// (AssignReference), a memory variable from storage gets a copy (semantics).
func (x *bx) varDecl(n treesitter.Node) {
	val, hasVal := n.Field(x.fl.value)
	for _, c := range x.named(n) {
		switch x.w.kind(c) {
		case "variable_declaration":
			t := x.declType(c)
			if t.loc == "storage" {
				x.ctxRow(c, rStorageRef)
			}
			var v model.ValIx
			if hasVal {
				v = x.exprWant(val, t)
			} else {
				v = x.fresh(c, t)
			}
			name := x.nameIn(c)
			l := x.bind(name, t, model.LocalVar, c)
			if hasVal && x.madeLocal(name, t, val) {
				l.made = true
				x.scopes[len(x.scopes)-1][name] = l
			}
			x.b.Ops().Define(x.stmt(c, syn), semantics(t, x.typeOf(v), true), l.ix, v)
		case "variable_declaration_tuple":
			slots := x.slots(c)
			var wants []*st
			for _, s := range slots {
				if s != nil && x.w.kind(*s) == "variable_declaration" {
					wants = append(wants, x.declType(*s))
				} else {
					wants = append(wants, nil)
				}
			}
			vals := x.tupleValues(val, len(slots), wants, func(i int) bool { return slots[i] == nil })
			for i, s := range slots {
				if s == nil || vals[i] == model.NoOp {
					continue
				}
				t := wants[i]
				if x.w.kind(*s) == "identifier" { // var (a, b): the type of the value
					t = x.typeOf(vals[i])
				} else if t.loc == "storage" {
					x.ctxRow(*s, rStorageRef)
				}
				name := x.w.text(*s)
				if x.w.kind(*s) == "variable_declaration" {
					name = x.nameIn(*s)
				}
				l := x.bind(name, t, model.LocalVar, *s)
				x.b.Ops().Define(x.stmt(*s, syn), semantics(t, x.typeOf(vals[i]), true), l.ix, vals[i])
			}
		}
	}
}

// nameIn is a declaration's name ("" when a gap stands in its place).
func (x *bx) nameIn(n treesitter.Node) string {
	if nm, ok := n.Field(x.fl.name); ok {
		return x.w.text(nm)
	}
	return ""
}

// slots are the components of a parenthesised list, by position: (a, , b) has three, the second omitted (nil).
func (x *bx) slots(n treesitter.Node) []*treesitter.Node {
	out := []*treesitter.Node{nil}
	for i := range n.ChildCount() {
		c, _ := n.Child(i)
		switch {
		case !c.IsNamed() && x.w.kind(c) == ",":
			out = append(out, nil)
		case c.IsNamed() && x.w.kind(c) != "comment":
			cc := c
			out[len(out)-1] = &cc
		}
	}
	if len(out) == 1 && out[0] == nil {
		return nil // ()
	}
	return out
}

// tupleValues evaluates a value assigned to k components: a tuple expression's components one by one (each with its
// wanted type), any other value once, the components extracted that a place takes (skip: an omitted one).
func (x *bx) tupleValues(n treesitter.Node, k int, wants []*st, skip func(i int) bool) []model.ValIx {
	out := make([]model.ValIx, k)
	for i := range out {
		out[i] = model.NoOp
	}
	inner := x.unwrap(n)
	if x.w.kind(inner) == "tuple_expression" {
		slots := x.slots(inner)
		if len(slots) == k {
			for i, s := range slots {
				if s != nil {
					out[i] = x.exprWant(*s, wants[i])
				}
			}
			return out
		}
	}
	v := x.expr(n)
	t := x.typeOf(v)
	for i := range out {
		if skip != nil && skip(i) {
			continue
		}
		var ct *st
		if t != nil && t.k == kTuple && i < len(t.mems) {
			ct = t.mems[i]
		}
		if ct == nil && wants[i] != nil {
			ct = wants[i]
		}
		out[i] = x.typedV(x.b.Ops().Extract(x.head(n, ct), v, uint32(i)), ct)
	}
	return out
}

// ifStmt branches on its condition to its body and its else body.
func (x *bx) ifStmt(n treesitter.Node) {
	cond, _ := n.Field(x.fl.condition)
	bodies := x.fieldAll(n, x.fl.body)
	c := x.exprWant(cond, tBool)
	then, after := x.b.Block(), x.b.Block()
	els := after
	if len(bodies) > 1 {
		els = x.b.Block()
	}
	x.b.Ops().Branch(x.site(cond), syn, c, then, els)
	x.b.Start(then)
	x.scoped(bodies[0])
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, after)
	}
	if len(bodies) > 1 {
		x.b.Start(els)
		x.scoped(bodies[1])
		if x.b.Live() {
			x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, after)
		}
	}
	x.b.Start(after)
}

// scoped is a statement in a scope of its own (the body of an if or a loop).
func (x *bx) scoped(n treesitter.Node) {
	x.push()
	x.statement(n)
	x.pop()
}

// forStmt is for (init; cond; update) body: init in the loop's scope, the test before every iteration (none: an
// returnStmt is `return;` (the named results' values) or `return e;`: one value per result, a tuple expression's
// components or a call's results.
func (x *bx) returnStmt(n treesitter.Node) {
	es := x.named(n)
	if x.chainBody && len(es) == 0 {
		x.b.Ops().Return(x.site(n), syn) // the result cells hold what the callable returns
		return
	}
	if len(es) == 0 {
		x.returnResults(n)
		return
	}
	var vals []model.ValIx
	switch len(x.result) {
	case 0:
		x.expr(es[0])
	case 1:
		vals = []model.ValIx{x.exprWant(es[0], x.result[0])}
	default:
		vals = x.tupleValues(es[0], len(x.result), x.result, nil)
	}
	if x.chainBody {
		x.chainReturn(n, vals)
		return
	}
	x.b.Ops().Return(x.site(n), syn, vals...)
}
