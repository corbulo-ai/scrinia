package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// match is `match v { p if g => e, … }`: each arm tests its pattern (a variant's AssertTest, a literal's
// comparison, …) and its guard, branching to the next arm on failure; the last arm without a guard is not tested
// (rustc proves the match exhaustive). Bindings are made in the arm; its value goes to the join.
func (x *bx) match(n treesitter.Node, want *rt) model.ValIx {
	val := x.must(n, "value")
	x.noMove++ // matching reads the scrutinee in place; a binding by value moves out of it (not tracked)
	v := x.expr(val)
	x.noMove--
	if x.diverged() {
		return model.NoOp
	}
	vt := x.typeOf(v)
	body := x.must(n, "body")
	var arms []treesitter.Node
	for i := range body.NamedChildCount() {
		if c, ok := body.NamedChild(i); ok && x.w.kind(c) == "match_arm" {
			arms = append(arms, c)
		}
	}
	j := newJoin(want)
	for k, arm := range arms {
		mp := x.must(arm, "pattern")
		guard, hasGuard := x.child(mp, "condition")
		pat := mp
		for _, c := range x.patChildren(mp) {
			if !hasGuard || c.Start() != guard.Start() {
				pat = c
				break
			}
		}
		fail := model.NoBlock
		if k < len(arms)-1 || hasGuard {
			fail = x.b.Block()
		}
		x.enterCond()
		x.openScope(arm)
		x.binds = nil
		x.matchPat(pat, v, vt, fail)
		if hasGuard {
			x.condition(guard, fail)
		}
		value := x.must(arm, "value")
		av := x.exprWant(value, j.typ)
		x.closeScope()
		x.arrive(j, value, av)
		x.leaveCond()
		if fail != model.NoBlock {
			x.start(fail)
			if k == len(arms)-1 {
				x.b.Ops().NoReturn(x.site(n), syn) // no arm matched: rustc proves the match exhaustive
			}
		}
	}
	return x.land(j, n)
}

// loop translates loop, while, while let and for: a header block, the body in a scope of its own, the back edge;
// break leaves to the exit (a loop's breaks carry its value), continue to the header.
func (x *bx) loop(n treesitter.Node, want *rt) model.ValIx {
	label := x.labelOf(n)
	// the value for iterates is evaluated and taken into its iterator once, before the first round, on every path: a
	// move of it is no conditional one (rustc: `for p in e` is `match IntoIterator::into_iter(e) { mut iter => loop … }`)
	var over iterated
	if x.w.kind(n) == "for_expression" {
		over = x.iterated(x.must(n, "value"))
		if x.diverged() {
			return model.NoOp // `for x in return`: no round begins
		}
	}
	head := x.b.Block()
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, head)
	x.start(head)
	exit := model.NoBlock
	kind := model.RegionInfiniteLoop
	depth := len(x.dscopes)
	x.openScope(n)
	switch x.w.kind(n) {
	case "while_expression":
		x.enterCond()
		kind, exit = model.RegionForLoop, x.b.Block()
		cond := x.must(n, "condition")
		x.condition(cond, exit)
	case "for_expression":
		kind, exit = model.RegionRangeLoop, x.b.Block()
		x.forHead(n, over, exit)
		x.enterCond()
	default:
		x.enterCond()
	}
	brk := &breakable{label: label, typ: want, loop: true, depth: depth}
	x.brks = append(x.brks, brk)
	x.b.PushLoop(label, true, exit, head)
	body := x.must(n, "body")
	x.blockValue(body, nil)
	x.closeScope() // the iteration's bindings end before the next round
	x.leaveCond()
	if x.b.Live() {
		x.b.Ops().Jump(x.site(body), syn, model.EdgeCBack, head)
	}
	x.brks = x.brks[:len(x.brks)-1]
	target := x.b.PopLoop()
	if exit != model.NoBlock {
		target = exit
	}
	x.b.Ops().AddRegion(kind, head, target, x.labelStr(label), 0, x.site(n))
	if target == model.NoBlock {
		return model.NoOp // a loop nothing breaks out of: control never leaves it
	}
	x.start(target)
	if kind != model.RegionInfiniteLoop || brk.unit || len(brk.vals) == 0 {
		return model.NoOp
	}
	if len(brk.vals) == 1 {
		return brk.vals[0].Value
	}
	return x.typedV(x.b.Ops().Merge(x.head(n, brk.typ), model.MergeShortCircuit, brk.vals...), brk.typ)
}

// iterated is what a for loop iterates: value v, by src (IterInteger and IterIntegerRange: the integers v bounds).
type iterated struct {
	at  treesitter.Node
	src model.IterSource
	v   model.ValIx
}

// iterated evaluates the value of a for loop. `0..n` is the integers from 0 below n, `1..n` and `0..=n` others that n
// bounds: the iteration of an integer, no range object between.
func (x *bx) iterated(val treesitter.Node) iterated {
	if start, end, src := x.countedRange(val); src != model.IterInvalid {
		return iterated{at: val, src: src, v: x.exprWant(end, suffixType(x.w.text(start)))}
	}
	return iterated{at: val, src: model.IterProtocol, v: x.expr(val)}
}

// forHead is one step of `for p in e` over e's value (iterated): e is iterated through its IntoIterator (IterProtocol),
// or counted; each step's element, or integer, is bound by the pattern. The element's type is known for an array, a
// slice, std Vec (through a reference: a reference to the element) and an integer range.
func (x *bx) forHead(n treesitter.Node, over iterated, exit model.BlockIx) {
	pat := x.must(n, "pattern")
	bt := basicT(model.BasicBool, 0)
	next := x.typedV(x.b.Ops().IterNext(x.head(over.at, bt), over.src, over.v), bt)
	body := x.b.Block()
	x.b.Ops().Branch(x.site(over.at), syn, next, body, exit)
	x.start(body)
	et := x.typeOf(over.v)
	if over.src == model.IterProtocol {
		et = x.iterElem(et)
	}
	h := x.head(pat, et)
	if et == nil {
		h.Prov = open(model.ReasonMissingType)
	}
	if over.src == model.IterProtocol {
		x.irrefutable(pat, x.typedV(x.b.Ops().IterElem(h, next, 0), et))
		return
	}
	x.irrefutable(pat, x.typedV(x.b.Ops().IterKey(h, next, uint32(model.NoOperand)), et))
}

// countedRange is the two ends of a range whose start is an integer literal and whose end is written, and what its
// iteration is: IterInteger for 0..end, IterIntegerRange for any other. IterInvalid for a range with another start,
// whose elements come from both ends.
func (x *bx) countedRange(n treesitter.Node) (start, end treesitter.Node, src model.IterSource) {
	if x.w.kind(n) != "range_expression" {
		return start, end, model.IterInvalid
	}
	start, hasS, end, hasE, incl := x.rangeParts(n)
	if !hasS || !hasE || x.w.kind(start) != "integer_literal" {
		return start, end, model.IterInvalid
	}
	t := x.w.text(start)
	if !incl && (t == "0" || strings.HasPrefix(t, "0i") || strings.HasPrefix(t, "0u")) {
		return start, end, model.IterInteger
	}
	return start, end, model.IterIntegerRange
}

// iterElem is the element type for iterates: an array's, slice's or Vec's element (by value), a reference to it
// (iterating a reference), an integer range's integer; nil otherwise.
func (x *bx) iterElem(t *rt) *rt {
	if t == nil {
		return nil
	}
	if t.kind == model.TypePointer {
		if e := x.elemType(t.elem); e != nil {
			return ptrT(e)
		}
		return nil
	}
	if e := x.elemType(t); e != nil {
		return e
	}
	if (x.isItem(t.sym, "ops::Range") || x.isItem(t.sym, "ops::RangeInclusive") || x.isItem(t.sym, "ops::RangeFrom")) &&
		len(t.args()) == 1 {
		return t.args()[0]
	}
	return nil
}

// breakExpr is break ['l] [v]: v goes to the loop's (or labelled block's) exit.
func (x *bx) breakExpr(n treesitter.Node) {
	label := x.labelOf(n)
	v := model.NoOp
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && x.w.kind(c) != "label" {
			var w *rt
			if b := x.breakableOf(label); b != nil {
				w = b.typ
			}
			v = x.exprWant(c, w)
		}
	}
	target, err := x.b.BreakTarget(label)
	if err != nil {
		x.fail("%v", err)
		return
	}
	if b := x.breakableOf(label); b != nil {
		x.dropsFrom(b.depth, n)
	}
	if b := x.breakableOf(label); b != nil && x.b.Live() {
		if v == model.NoOp {
			b.unit = true
		} else {
			b.vals = append(b.vals, model.Incoming{From: x.b.Current(), Value: v})
			if b.typ == nil {
				b.typ = x.typeOf(v)
			}
		}
	}
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCBreak, target)
	}
}

// breakableOf is the loop or labelled block a break names (the innermost loop without a label).
func (x *bx) breakableOf(label string) *breakable {
	for i := len(x.brks) - 1; i >= 0; i-- {
		b := x.brks[i]
		if label == "" && b.loop || label != "" && b.label == label {
			return b
		}
	}
	return nil
}

// continueExpr is continue ['l]: back to the loop's header.
func (x *bx) continueExpr(n treesitter.Node) {
	target, err := x.b.ContinueTarget(x.labelOf(n))
	if err != nil {
		x.fail("%v", err)
		return
	}
	if b := x.breakableOf(x.labelOf(n)); b != nil {
		x.dropsFrom(b.depth, n)
	}
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCContinue, target)
}

// returnExpr is return [v].
func (x *bx) returnExpr(n treesitter.Node) {
	v := model.NoOp
	if c, ok := n.NamedChild(0); ok {
		x.expectAt(c, x.result)
		v = x.exprWant(c, x.result)
	}
	if !x.b.Live() {
		return
	}
	x.dropsFrom(0, n)
	if v == model.NoOp {
		x.b.Ops().Return(x.site(n), syn)
		return
	}
	x.b.Ops().Return(x.site(n), syn, v)
}
