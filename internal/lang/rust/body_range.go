package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// rangeExpr is a..b, a..=b, a.., ..b, ..: a std range object with its bounds written (std::ops::Range and kin).
func (x *bx) rangeExpr(n treesitter.Node, want *rt) model.ValIx {
	start, hasS, end, hasE, incl := x.rangeParts(n)
	endOf := func(w *rt) model.ValIx { return x.exprWant(end, w) }
	return x.rangeOf(n, start, hasS, end, hasE, incl, endOf, want)
}

// prefixInclusive reports `..=end` (std::ops::RangeToInclusive) and yields end. The grammar has no form for it: it
// reads the range `..` alone, then an assignment of end to it (`(..) = end`). Rust's lexer reads `..=` as one
// token, and a range is never a place, so a bare `..` written immediately before `=` is that range.
func (x *bx) prefixInclusive(n treesitter.Node) (treesitter.Node, bool) {
	if x.w.kind(n) != "assignment_expression" || !strings.HasPrefix(x.w.text(n), "..=") {
		return treesitter.Node{}, false
	}
	l, ok := x.child(n, "left")
	if !ok || x.w.kind(l) != "range_expression" || l.NamedChildCount() != 0 {
		return treesitter.Node{}, false
	}
	return x.child(n, "right")
}

// rangeParts is a range expression's start and end operands and whether it is inclusive.
func (x *bx) rangeParts(n treesitter.Node) (start treesitter.Node, hasS bool, end treesitter.Node, hasE, incl bool) {
	if e, ok := x.prefixInclusive(n); ok {
		return treesitter.Node{}, false, e, true, true
	}
	seenOp := false
	for i := range n.ChildCount() {
		c, ok := n.Child(i)
		if !ok {
			continue
		}
		if !c.IsNamed() {
			t := x.w.text(c)
			if t == ".." || t == "..=" || t == "..." {
				seenOp, incl = true, t != ".."
			}
			continue
		}
		if !seenOp {
			start, hasS = c, true
		} else {
			end, hasE = c, true
		}
	}
	return start, hasS, end, hasE, incl
}

// misparsedRange is `a..*b`, `a..-b` or `a..&b`, which the grammar reads as the binary `(a..) * b`: Rust's ranges
// bind loosest, so an open range is never an operand and the source is the range a..(op b). The prefix operator
// is translated over the right operand, anchored at the operator and operand together.
func (x *bx) misparsedRange(n, rng treesitter.Node, op string, opn, r treesitter.Node, want *rt) model.ValIx {
	start, hasS, _, _, incl := x.rangeParts(rng)
	if x.resite == nil {
		x.resite = map[[2]uint32]model.Site{}
	}
	x.resite[[2]uint32{r.Start(), r.End()}] = x.b.Site(int(opn.Start()), int(r.End()))
	endOf := func(w *rt) model.ValIx {
		switch op {
		case "*":
			return x.load(r, x.expr(r))
		case "-":
			v := x.exprWant(r, w)
			t := x.typeOf(v)
			if owner, ok := x.nominal(t); ok {
				return x.traitCall(r, owner, "ops::Neg", "neg", v, nil)
			}
			return x.typedV(x.b.Ops().Operator(x.opHead(r, t, t), model.OperatorNeg, v, model.NoOp), t)
		}
		return x.referenceTo(r, r, w)
	}
	v := x.rangeOf(n, start, hasS, r, true, incl, endOf, want)
	delete(x.resite, [2]uint32{r.Start(), r.End()})
	return v
}

// rangeOf builds a std::ops range value from its operands (endOf translates the end with the type it wants).
func (x *bx) rangeOf(n, start treesitter.Node, hasS bool, end treesitter.Node, hasE, incl bool, endOf func(*rt) model.ValIx, want *rt) model.ValIx {
	var elemWant *rt
	if a := want.args(); len(a) == 1 {
		elemWant = a[0]
	}
	sv, ev := model.NoOp, model.NoOp
	var et *rt
	if hasS {
		sv = x.exprWant(start, elemWant)
		et = x.typeOf(sv)
	}
	if hasE {
		w := et
		if w == nil {
			w = elemWant
		}
		ev = endOf(w)
		if et == nil {
			et = x.typeOf(ev)
		}
	}
	name := map[[3]bool]string{{true, true, false}: "Range", {true, true, true}: "RangeInclusive", {true, false, false}: "RangeFrom",
		{false, true, false}: "RangeTo", {false, true, true}: "RangeToInclusive", {false, false, false}: "RangeFull"}[[3]bool{hasS, hasE, incl}]
	re, known := x.item("ops::" + name)
	s := translate.SymSpec{Kind: model.SymType, Pkg: re.crate, Name: re.path}
	p := typed
	if !known {
		s, p = translate.SymSpec{Kind: model.SymType, Pkg: "core", Name: "ops::" + name}, open(model.ReasonMissingDependency)
	}
	t := namedT(s)
	if et != nil && name != "RangeFull" {
		t.kind, t.mems = model.TypeInstance, []rmem{{kind: model.MemberTypeArg, t: et}}
	}
	v := x.typedV(x.b.Ops().ConstructObject(x.headP(n, t, p), model.ObjectValue), t)
	for _, f := range []struct {
		name string
		v    model.ValIx
		at   treesitter.Node
		ok   bool
	}{{"start", sv, start, hasS}, {"end", ev, end, hasE}} {
		if f.ok && f.v != model.NoOp {
			x.b.Ops().FieldWrite(x.stmt(f.at, p), model.AssignCopy, v, x.b.Sym(fieldSym(s.Pkg, s.Name, f.name)), f.v)
		}
	}
	return v
}

// rangePat tests lo <= v and v <= hi (v < hi for an exclusive range), each bound when present.
func (x *bx) rangePat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	lv := x.derefFor(p, v, vt)
	bt := basicT(model.BasicBool, 0)
	if l, ok := x.child(p, "left"); ok {
		cmp := x.b.Ops().Operator(x.head(p, bt), model.OperatorGe, lv, x.patLiteral(l, x.typeOf(lv)))
		x.test(p, cmp, fail)
	}
	if r, ok := x.child(p, "right"); ok {
		k := model.OperatorLe
		if x.hasToken(p, "..") {
			k = model.OperatorLt
		}
		cmp := x.b.Ops().Operator(x.head(p, bt), k, lv, x.patLiteral(r, x.typeOf(lv)))
		x.test(p, cmp, fail)
	}
}
