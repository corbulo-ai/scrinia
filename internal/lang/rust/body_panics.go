package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// overflowPanics are the overflow panics of integer operator k on operand type t (Reference, "Arithmetic and Logical
// Binary Operators", "Overflow"): + - * and unary - (signed), and a shift by the type's width or more, panic only
// in builds with overflow checks (they wrap otherwise): PanicOverflowChecked; a signed / or % overflows
// (MIN / -1) in every build: PanicOverflow. None in a constant: the compiler refuses the program there, whatever
// the build. A const fn's body is no constant: called from one, it wraps where its package's build does not check.
func (x *bx) overflowPanics(k model.OperatorKind, t *rt) model.MayPanic {
	t = x.expand(x.expand(t).deref()) // &a + &b: core's operators on references are the integers' own
	if x.constant > 0 || !integer(t) {
		return 0
	}
	signed := t.basic == model.BasicInt
	switch {
	case checkedOverflow[k], k == model.OperatorNeg && signed:
		return model.PanicOverflowChecked
	case (k == model.OperatorQuo || k == model.OperatorRem) && signed:
		return model.PanicOverflow
	}
	return 0
}

func integer(t *rt) bool {
	return t != nil && t.kind == model.TypeBasic && (t.basic == model.BasicInt || t.basic == model.BasicUint)
}

// inheritedOverflow are the methods of the integer types whose overflow the caller's build decides, as an operator's:
// core marks them rustc_inherit_overflow_checks (num/int_macros.rs, num/uint_macros.rs). The other methods overflow
// alike in every build (strict_add panics, wrapping_add wraps).
var inheritedOverflow = map[string]bool{"abs": true, "pow": true, "next_power_of_two": true, "next_multiple_of": true}

// summing are the methods of an iterator that add or multiply its items, by the same rule (iter/traits/accum.rs).
var summing = map[string]bool{"sum": true, "product": true}

// operatorMethods are the methods of the operator traits, whose impls for the integers are the operators (ops/arith.rs,
// ops/bit.rs).
var operatorMethods = map[string]bool{"add": true, "sub": true, "mul": true, "neg": true, "shl": true, "shr": true,
	"add_assign": true, "sub_assign": true, "mul_assign": true, "shl_assign": true, "shr_assign": true}

// libraryOverflow marks h, the head of a call of the standard library's method sym on operand with result res, with its
// overflow panic. Where the type that decides it is not known (or is a parameter) the call says so: Open MissingType.
func (x *bx) libraryOverflow(h *model.OpHead, sym translate.SymSpec, operand, res *rt) {
	if x.constant > 0 || sym.Pkg != "core" {
		return
	}
	decides, signed := res, false
	switch {
	case inheritedOverflow[sym.Name] || summing[sym.Name]:
	case operatorMethods[sym.Name]:
		decides, signed = operand, sym.Name == "neg"
	default:
		return
	}
	switch t := x.expand(x.expand(decides).deref()); {
	case t == nil || t.kind == model.TypeUnresolved || t.kind == model.TypeParam:
		h.Prov = open(model.ReasonMissingType) // before why its callee is open, which the callee's own value states
	case integer(t) && (!signed || t.basic == model.BasicInt):
		h.Panics |= model.PanicOverflowChecked
	}
}

// checkedOverflow are the integer operators whose overflow only an overflow-checking build reports.
var checkedOverflow = map[model.OperatorKind]bool{model.OperatorAdd: true, model.OperatorSub: true,
	model.OperatorMul: true, model.OperatorShl: true, model.OperatorShr: true}

// negHead is -x's op head: an operator on t, with its overflow panic.
func (x *bx) negHead(n treesitter.Node, t *rt) model.OpHead {
	h := x.opHead(n, t, t)
	h.Panics = x.overflowPanics(model.OperatorNeg, t)
	return h
}

// divPanics is the panic of an integer division or remainder: by zero, unless the divisor is a non-zero integer
// literal.
func (x *bx) divPanics(k model.OperatorKind, operand *rt, divisor treesitter.Node) model.MayPanic {
	if k != model.OperatorQuo && k != model.OperatorRem {
		return 0
	}
	if operand != nil && (operand.kind != model.TypeBasic || operand.basic != model.BasicInt && operand.basic != model.BasicUint) {
		return 0
	}
	if v, ok := intLiteral(x.w.text(divisor)); ok && x.w.kind(divisor) == "integer_literal" && v != 0 {
		return 0
	}
	return model.PanicDivideByZero
}

// indexPanics is the panic of indexing a value of type t at i: out of range, unless t is an array and i an integer
// literal below its length (rustc refuses a constant index past it).
func (x *bx) indexPanics(t *rt, i treesitter.Node) model.MayPanic {
	if d := t.deref(); d != nil && d.kind == model.TypeArray && x.w.kind(i) == "integer_literal" {
		if v, ok := intLiteral(x.w.text(i)); ok && v >= 0 && v < d.n {
			return 0
		}
	}
	return model.PanicIndexRange
}

// isRange reports a range expression (a slicing index).
func (x *bx) isRange(n treesitter.Node) bool {
	_, prefix := x.prefixInclusive(n)
	return x.w.kind(n) == "range_expression" || prefix
}

// sliceOf is base[range]: a Slice of the base's elements (a slice, *[]T when borrowed); a bound past the length or
// a low bound past the high one panics (all but `..`); an inclusive end is end + 1.
func (x *bx) sliceOf(n treesitter.Node, borrowed bool) model.ValIx {
	a := x.nth(n, 0)
	i := x.nth(n, 1)
	x.noMove++
	av := x.expr(a)
	x.noMove--
	start, hasS, end, hasE, incl := x.rangeParts(i)
	ut := basicT(model.BasicUint, 0)
	lo, hi := model.NoOp, model.NoOp
	if hasS {
		lo = x.exprWant(start, ut)
	}
	if hasE {
		hi = x.exprWant(end, ut)
	}
	if x.diverged() {
		return model.NoOp
	}
	if hasE {
		if incl {
			// end + 1, anchored at the end: the literal is the language's (implicit); the model allows no Implicit
			// flag on an Operator (opschema), so the addition carries none.
			lh := x.head(end, ut)
			lh.Flags = model.OpImplicit
			one := x.typedV(x.b.Ops().Literal(lh, x.b.Lit(model.LitInt, 1, "1"), model.NoSym), ut)
			hi = x.typedV(x.b.Ops().Operator(x.head(end, ut), model.OperatorAdd, hi, one), ut)
		}
	}
	var t *rt
	if et := x.elemType(x.typeOf(av)); et != nil {
		t = &rt{kind: model.TypeSlice, elem: et}
		if borrowed {
			t = ptrT(t)
		}
	}
	h := x.head(n, t)
	if t == nil {
		h.Prov = open(model.ReasonMissingType)
	}
	if hasS || hasE {
		h.Panics = model.PanicSliceRange
	}
	return x.typedV(x.b.Ops().Slice(h, model.SliceSimple, av, lo, hi), t)
}
