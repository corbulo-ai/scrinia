package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// binaryOps are the operator kinds of the binary operators that are plain operators (ECMA-262 §13.6-13.12):
// arithmetic, bitwise, shifts, the strict and loose equalities, the relations and in.
var binaryOps = map[string]model.OperatorKind{"+": model.OperatorAdd, "-": model.OperatorSub, "*": model.OperatorMul,
	"/": model.OperatorQuo, "%": model.OperatorRem, "**": model.OperatorExp, "&": model.OperatorAnd, "|": model.OperatorOr,
	"^": model.OperatorXor, "<<": model.OperatorShl, ">>": model.OperatorShr, ">>>": model.OperatorUShr,
	"===": model.OperatorEq, "!==": model.OperatorNe, "==": model.OperatorLooseEq, "!=": model.OperatorLooseNe,
	"<": model.OperatorLt, "<=": model.OperatorLe, ">": model.OperatorGt, ">=": model.OperatorGe, "in": model.OperatorIn}

// booleanOps are the operators whose result is a boolean.
var booleanOps = map[model.OperatorKind]bool{model.OperatorEq: true, model.OperatorNe: true, model.OperatorLooseEq: true,
	model.OperatorLooseNe: true, model.OperatorLt: true, model.OperatorLe: true, model.OperatorGt: true,
	model.OperatorGe: true, model.OperatorIn: true, model.OperatorNot: true}

// opText is a binary, unary or update expression's operator token.
func (f *fn) opText(n nid) string { return f.s.text(f.s.child(n, "operator")) }

// operator emits operator k on x and y (y NoOp for a unary one), typed by its kind.
func (f *fn) operator(n nid, k model.OperatorKind, x, y model.ValIx) model.ValIx {
	var t model.TypeIx
	switch {
	case booleanOps[k]:
		t = f.boolean()
	case k == model.OperatorTypeOf:
		t = f.str()
	case k == model.OperatorAdd:
		t = f.plus(x, y)
	default:
		t = f.arith(x, y)
	}
	h := f.head(n, t, syntaxExact)
	if f.converts(k, x, y) {
		h.Prov, h.Flags = typedOpen, model.OpOverloadable
	}
	return f.typed(f.b.Ops().Operator(h, k, x, y), t)
}

// noConversion are the operators that convert no operand.
var noConversion = map[model.OperatorKind]bool{model.OperatorEq: true, model.OperatorNe: true, model.OperatorTypeOf: true,
	model.OperatorNot: true}

// converts reports an operator that may run code of the program: one that converts its operands (ToPrimitive,
// ToNumeric, ToPropertyKey; in asks the right operand's [[HasProperty]]) unless the syntax proves every operand a
// primitive (a primitive literal, an operator's result, a coercion: provenPrimitive). A declared type does not: it
// is not checked at run time (a number-typed parameter may hold an object with a valueOf), as for a template's
// ${x}, await x and for…of. On an object such a conversion runs its [Symbol.toPrimitive], valueOf or toString (or a Proxy's
// trap): Overloadable, and the operator rests on the operands' types (Typed, Open, UncheckedType). ===, !==, typeof
// and ! convert nothing, nor do == and != with a null or undefined literal operand (ECMA-262 IsLooselyEqual: null
// and undefined equal only each other, no conversion).
func (f *fn) converts(k model.OperatorKind, x, y model.ValIx) bool {
	operands := []model.ValIx{x}
	if y != model.NoOp {
		operands = append(operands, y)
	}
	if noConversion[k] {
		return false
	}
	if k == model.OperatorLooseEq || k == model.OperatorLooseNe {
		for _, v := range operands {
			if b, ok := f.basicOf(v); ok && f.provenPrimitive(v) && (b == model.BasicUntypedNil || b == model.BasicUndefined) {
				return false
			}
		}
	}
	for _, v := range operands {
		if !f.provenPrimitive(v) {
			return true
		}
	}
	return false
}

// binary translates a binary expression: && || ?? short-circuit (the right operand runs only where the left
// operand decides it, A12; the value is the merge), instanceof tests the prototype chain, any other operator is
// an operator of its kind.
func (f *fn) binary(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	op := f.opText(n)
	left, right := s.child(n, "left"), s.child(n, "right")
	switch op {
	case "&&", "||":
		f.row(rLogical)
		return f.shortCircuit(n, op, func() model.ValIx { return f.expr(left) }, func() model.ValIx { return f.expr(right) })
	case "??":
		f.row(rNullish)
		return f.shortCircuit(n, op, func() model.ValIx { return f.expr(left) }, func() model.ValIx { return f.expr(right) })
	case "instanceof":
		f.row(rInstanceof)
		return f.instanceOf(n, f.expr(left), right)
	case "==", "!=":
		f.row(rLooseEq)
	case "in":
		f.row(rIn)
	}
	k, ok := binaryOps[op]
	if !ok {
		f.fail("%s: binary operator %q has no kind", s.at(n), op)
		return f.undefined(n)
	}
	var x model.ValIx
	if op == "in" && s.k(left) == "private_property_identifier" {
		// #x in o (ergonomic brand check): whether o has the private member #x, which the index names "#x"
		f.kindRow(left)
		x = f.strLit(left, s.text(left))
	} else {
		x = f.expr(left)
	}
	y := f.expr(right)
	return f.operator(n, k, x, y)
}

// shortCircuit evaluates left, then right only when left does not decide the value (&& when left is truthy, ||
// when it is falsy, ?? when it is null or undefined: left == null is exactly that test), and merges the values.
func (f *fn) shortCircuit(n nid, op string, left, right func() model.ValIx) model.ValIx {
	l := left()
	var cond model.ValIx
	if op == "??" {
		cond = f.nullish(n, l)
	} else {
		at := f.s.child(n, "left") // a lowered chain (a legacy decorator's d(r) || r) has no left node: its own
		if at == noNode {
			at = n
		}
		cond = f.truth(at, l)
	}
	from := f.b.Current()
	r, j := f.block(), f.block()
	if op == "||" {
		f.branch(n, cond, j, r)
	} else {
		f.branch(n, cond, r, j)
	}
	f.b.Start(r)
	rv := right()
	rfrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	t := f.logicalType(n, op, f.vt[l], f.vt[rv])
	return f.typed(f.b.Ops().Merge(f.head(n, t, syntaxExact), model.MergeShortCircuit, model.Incoming{From: from, Value: l},
		model.Incoming{From: rfrom, Value: rv}), t)
}

// truth is v as a branch or ! tests it (ECMA-262 ToBoolean): v itself when it is a boolean, otherwise the
// language's implicit coercion of v to a boolean, sited at the tested expression. ToBoolean runs no
// code of the program, so the coercion is never overloadable.
func (f *fn) truth(n nid, v model.ValIx) model.ValIx {
	if k, ok := f.basicOf(v); ok && k == model.BasicBool {
		return v
	}
	t := f.boolean()
	h := f.head(f.s.unwrapParens(n), t, syntaxExact)
	h.Flags = model.OpImplicit
	return f.typed(f.b.Ops().Convert(h, model.ConvertCoerce, v), t)
}

// nullish tests v == null (true for null and undefined only).
func (f *fn) nullish(n nid, v model.ValIx) model.ValIx {
	return f.operator(n, model.OperatorLooseEq, v, f.nullLit(n))
}

// instanceOf is x instanceof C: a run-time type test of C's prototype chain (Exact for the tested property). C a
// name of a class is the test's type; any other right operand is evaluated and its type is not established.
func (f *fn) instanceOf(n nid, x model.ValIx, right nid) model.ValIx {
	t, p := f.unknown(), syntaxOpen(model.ReasonMissingType) // the right operand is no class name: the tested type is not established
	if c, ok := f.classTarget(right); ok {
		t, p = f.named(c.sym), c.prov
	} else {
		f.expr(right)
	}
	return f.typed(f.b.Ops().TypeAssert(f.head(n, f.boolean(), p), model.AssertTest, x, t), f.boolean())
}

// unaryOps are the unary operators that are plain operators.
var unaryOps = map[string]model.OperatorKind{"!": model.OperatorNot, "-": model.OperatorNeg, "+": model.OperatorPlus,
	"~": model.OperatorBitNot, "typeof": model.OperatorTypeOf}

// unary translates a unary expression: void evaluates its operand and yields undefined; delete removes the member
// it names (its value true unless the member is not configurable: Open); any other is an operator.
func (f *fn) unary(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	op, arg := f.opText(n), s.child(n, "argument")
	switch op {
	case "void":
		f.row(rVoid)
		f.expr(arg)
		return f.undefined(n)
	case "delete":
		f.row(rDelete)
		f.deleteMember(n, arg)
		t := f.boolean() // Open: a member's configurability (property attributes) is not modeled
		return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxOpen(model.ReasonUnsupportedConstruct)), f.tb.Lit(model.LitBool, 1, ""), model.NoSym), t)
	case "typeof":
		f.row(rTypeof)
	}
	k, ok := unaryOps[op]
	if !ok {
		f.fail("%s: unary operator %q has no kind", s.at(n), op)
		return f.undefined(n)
	}
	x := f.expr(arg)
	if k == model.OperatorNot { // ! negates its operand's truth: a non-boolean operand is coerced first
		x = f.truth(arg, x)
	}
	return f.operator(n, k, x, model.NoOp)
}

// deleteMember removes the member arg names (InvalidateMember of the object and the key); deleting anything else
// evaluates it and removes nothing. A member of an optional chain (delete o?.[k]) is removed inside its chain: the
// chain opens at arg, an optional link tests its object, and on a nullish object nothing is removed.
func (f *fn) deleteMember(n, arg nid) {
	s := f.s
	arg = s.unwrapParens(arg)
	switch s.k(arg) {
	case "member_expression", "subscript_expression":
	default:
		f.expr(arg)
		return
	}
	remove := func() {
		f.kindRow(arg)
		obj := f.expr(s.child(arg, "object"))
		if s.optionalLink(arg) {
			f.skipIfNullish(arg, obj)
		}
		var key model.ValIx
		if s.k(arg) == "member_expression" {
			key = f.strLit(s.child(arg, "property"), propName(s, arg))
		} else {
			key = f.expr(s.child(arg, "index"))
		}
		f.b.Ops().Invalidate(f.stmtHead(n, syntaxExact), model.InvalidateMember, obj, key)
	}
	if f.chained(arg) {
		f.inChain(arg, func() model.ValIx { remove(); return f.undefined(arg) }) // the chain's value is unused
		return
	}
	remove()
}

// ternary branches on its test's truthiness and merges the two values.
func (f *fn) ternary(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	cond := f.truth(s.child(n, "condition"), f.expr(s.child(n, "condition")))
	t, e, j := f.block(), f.block(), f.block()
	f.branch(n, cond, t, e)
	f.b.Start(t)
	tv := f.expr(s.child(n, "consequence"))
	tfrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(e)
	ev := f.expr(s.child(n, "alternative"))
	efrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	typ := f.mergeType(tv, ev)
	return f.typed(f.b.Ops().Merge(f.head(n, typ, syntaxExact), model.MergeShortCircuit, model.Incoming{From: tfrom, Value: tv},
		model.Incoming{From: efrom, Value: ev}), typ)
}
