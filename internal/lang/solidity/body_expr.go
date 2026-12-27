package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// expr translates an expression with no type wanted of it.
func (x *bx) expr(n treesitter.Node) model.ValIx { return x.exprWant(n, nil) }

// exprWant translates an expression where a value of type want is expected (a literal takes it; any other value of
// another elementary type is converted implicitly, Solidity documentation "Implicit Conversions").
func (x *bx) exprWant(n treesitter.Node, want *st) model.ValIx {
	v := x.value(n, want)
	return x.coerce(n, v, want)
}

// coerce converts v implicitly to want when both are elementary and differ (a widening, address payable to
// address); a location or a literal's type is not a conversion.
func (x *bx) coerce(n treesitter.Node, v model.ValIx, want *st) model.ValIx {
	t := x.typeOf(v)
	if v == model.NoOp || want == nil || t == nil || want.k != kElem || t.k != kElem || t.name == want.name {
		return v
	}
	return x.typedV(x.b.Ops().Convert(x.implicit(n, want), model.ConvertValue, v), want)
}

// value dispatches on the expression's kind.
func (x *bx) value(n treesitter.Node, want *st) model.ValIx {
	n = x.unwrap(n)
	if n.IsError() || n.IsMissing() {
		return x.gapValue(n)
	}
	switch x.w.kind(n) {
	case "identifier":
		return x.ident(n)
	case "number_literal", "boolean_literal", "string_literal", "hex_string_literal", "unicode_string_literal":
		return x.literal(n, want)
	case "parenthesized_expression":
		return x.exprWant(x.named(n)[0], want)
	case "binary_expression":
		return x.binary(n, want)
	case "unary_expression":
		return x.unary(n, want)
	case "update_expression":
		return x.update(n)
	case "assignment_expression":
		return x.assign(n)
	case "augmented_assignment_expression":
		return x.compound(n)
	case "ternary_expression":
		return x.ternary(n, want)
	case "member_expression":
		return x.member(n)
	case "array_access":
		return x.read(x.place(n), n)
	case "slice_access":
		return x.slice(n)
	case "call_expression":
		return x.call(n)
	case "tuple_expression":
		return x.tuple(n, want)
	case "inline_array_expression":
		return x.inlineArray(n, want)
	case "type_cast_expression":
		return x.typeCast(n)
	case "payable_conversion_expression":
		return x.payable(n)
	case "meta_type_expression":
		return x.opaque(n, rMetaType, nil)
	case "struct_expression":
		return x.opaque(n, rCallOptions, nil) // f{value: v, gas: g} named without its call
	case "new_expression":
		return x.opaque(n, rCreate, nil)
	}
	x.fail("line %d: a %s expression", x.w.line(n.Start()), x.w.kind(n))
	return model.NoOp
}

// binaryOps are the model's operators of Solidity's binary operators (Solidity documentation, "Operators").
var binaryOps = map[string]model.OperatorKind{"+": model.OperatorAdd, "-": model.OperatorSub, "*": model.OperatorMul,
	"/": model.OperatorQuo, "%": model.OperatorRem, "**": model.OperatorExp, "&": model.OperatorAnd, "|": model.OperatorOr,
	"^": model.OperatorXor, "<<": model.OperatorShl, ">>": model.OperatorShr, "==": model.OperatorEq, "!=": model.OperatorNe,
	"<": model.OperatorLt, "<=": model.OperatorLe, ">": model.OperatorGt, ">=": model.OperatorGe}

// comparisons yield bool.
var comparisons = map[model.OperatorKind]bool{model.OperatorEq: true, model.OperatorNe: true, model.OperatorLt: true,
	model.OperatorLe: true, model.OperatorGt: true, model.OperatorGe: true}

// binary is a binary operator: && and || are control (the right operand runs only when the left does not decide); any other is an Operator on both operands, a literal operand taking the other's type (the right operand
// of a shift or ** keeps its own: its type does not join the left's).
func (x *bx) binary(n treesitter.Node, want *st) model.ValIx {
	l, _ := n.Field(x.fl.left)
	r, _ := n.Field(x.fl.right)
	opn, _ := n.Field(x.fl.operator)
	op := x.w.text(opn)
	if op == "&&" || op == "||" {
		x.ctxRow(n, rShortCircuit)
		return x.typedV(x.b.ShortCircuit(op == "&&", x.head(n, tBool), func() model.ValIx { return x.exprWant(l, tBool) },
			func() model.ValIx { return x.exprWant(r, tBool) }), tBool)
	}
	k := binaryOps[op]
	own := k == model.OperatorShl || k == model.OperatorShr || k == model.OperatorExp
	arithWant := want
	if comparisons[k] || (want != nil && want.k != kElem) {
		arithWant = nil
	}
	var lv, rv model.ValIx
	switch {
	case x.isNumber(l) && !x.isNumber(r) && !own:
		rv = x.exprWant(r, arithWant)
		lv = x.exprWant(l, x.typeOf(rv))
	case own || x.isNumber(r):
		lv = x.exprWant(l, arithWant)
		rw := x.typeOf(lv)
		if own {
			rw = nil
		}
		rv = x.exprWant(r, rw)
	default:
		// two operands of their own types: the operator's type is the one of the operand the other converts to
		// implicitly (Solidity documentation, "Operators"): int248 != int256 compares in int256, so the int248
		// operand is widened; the int256 one is never narrowed to int248. Neither converting (a program solc
		// refuses) converts nothing.
		lv = x.exprWant(l, arithWant)
		rv = x.exprWant(r, nil)
		switch lt, rt := x.typeOf(lv), x.typeOf(rv); {
		case lt == nil || rt == nil:
		case implicitly(x.p, rt, lt, true):
			rv = x.coerce(r, rv, lt)
		case implicitly(x.p, lt, rt, true):
			lv = x.coerce(l, lv, rt)
		}
	}
	t := x.typeOf(lv)
	if comparisons[k] {
		t = tBool
	}
	h := x.head(n, t)
	h.Panics = x.arithPanics(k, x.typeOf(lv))
	if lt := x.typeOf(lv); lt != nil && lt.k == kUser && lt.ref.kind == declValueType {
		// a user-defined value type's operator is the function a `using {f as op} for T global` binds (order 3d)
		h.Flags |= model.OpOverloadable
		h.Prov = open(model.ReasonNotBuilt)
		x.pendingNode(n, rDispatchedCall)
	}
	return x.typedV(x.b.Ops().Operator(h, k, lv, rv), t)
}

// isNumber reports a number literal (through parentheses).
func (x *bx) isNumber(n treesitter.Node) bool {
	n = x.unwrap(n)
	for x.w.kind(n) == "parenthesized_expression" {
		n = x.unwrap(x.named(n)[0])
	}
	return x.w.kind(n) == "number_literal"
}

// unary is -x, !x, ~x or delete x (a write of the zero value to the place x names).
func (x *bx) unary(n treesitter.Node, want *st) model.ValIx {
	opn, _ := n.Field(x.fl.operator)
	arg, _ := n.Field(x.fl.argument)
	switch x.w.text(opn) {
	case "delete":
		x.ctxRow(n, rDelete)
		pl := x.place(arg)
		z := x.typedV(x.b.Ops().Zero(x.head(n, pl.t)), pl.t)
		x.write(pl, z, arg, model.AssignCopy)
		return model.NoOp
	case "!":
		v := x.exprWant(arg, tBool)
		return x.typedV(x.b.Ops().Operator(x.head(n, tBool), model.OperatorNot, v, model.NoOp), tBool)
	case "~":
		v := x.exprWant(arg, want)
		return x.typedV(x.b.Ops().Operator(x.head(n, x.typeOf(v)), model.OperatorBitNot, v, model.NoOp), x.typeOf(v))
	}
	if x.isNumber(arg) {
		return x.negLiteral(n, arg, want)
	}
	v := x.exprWant(arg, want)
	h := x.head(n, x.typeOf(v))
	h.Panics = x.arithPanics(model.OperatorNeg, x.typeOf(v))
	return x.typedV(x.b.Ops().Operator(h, model.OperatorNeg, v, model.NoOp), x.typeOf(v))
}

// update is ++x, x++, --x, x--: the place is read, one added or subtracted, the result written back; the
// expression is the new value (prefix) or the old one (postfix).
func (x *bx) update(n treesitter.Node) model.ValIx {
	arg, _ := n.Field(x.fl.argument)
	opn, _ := n.Field(x.fl.operator)
	pl := x.place(arg)
	old := x.read(pl, arg)
	one := x.intLit(n, pl.t, 1)
	k := model.OperatorAdd
	if x.w.text(opn) == "--" {
		k = model.OperatorSub
	}
	h := x.head(n, pl.t)
	h.Panics = x.arithPanics(k, pl.t)
	nv := x.typedV(x.b.Ops().Operator(h, k, old, one), pl.t)
	x.write(pl, nv, arg, model.AssignCopy)
	if opn.Start() < arg.Start() {
		return nv
	}
	return old
}

// assign is lhs = rhs: the value first, then the place (a tuple of places takes a tuple's components); the
// expression is the value assigned.
func (x *bx) assign(n treesitter.Node) model.ValIx {
	l, _ := n.Field(x.fl.left)
	r, _ := n.Field(x.fl.right)
	if lt := x.unwrap(l); x.w.kind(lt) == "tuple_expression" {
		slots := x.slots(lt)
		wants := make([]*st, len(slots))
		vals := x.tupleValues(r, len(slots), wants, func(i int) bool { return slots[i] == nil })
		for i, s := range slots {
			if s == nil || vals[i] == model.NoOp {
				continue
			}
			pl := x.place(*s)
			x.write(pl, x.coerce(*s, vals[i], pl.t), *s, model.AssignInvalid)
		}
		return model.NoOp
	}
	// solc evaluates the value before the place; a value without effects is evaluated after it, typed by it (a
	// literal takes the place's type), which no effect can tell apart.
	if x.pure(r) {
		p := x.place(l)
		v := x.exprWant(r, p.t)
		x.write(p, v, l, model.AssignInvalid)
		return v
	}
	v := x.expr(r)
	p := x.place(l)
	v = x.coerce(r, v, p.t)
	x.write(p, v, l, model.AssignInvalid)
	return v
}

// pure reports an expression without effects: no call, assignment, update or delete in it.
func (x *bx) pure(n treesitter.Node) bool {
	switch x.w.kind(n) {
	case "call_expression", "assignment_expression", "augmented_assignment_expression", "update_expression":
		return false
	case "unary_expression":
		if op, ok := n.Field(x.fl.operator); ok && x.w.text(op) == "delete" {
			return false
		}
	}
	for _, c := range x.named(n) {
		if !x.pure(c) {
			return false
		}
	}
	return true
}

// compoundOps are the operators of the compound assignments.
var compoundOps = map[string]model.OperatorKind{"+=": model.OperatorAdd, "-=": model.OperatorSub, "*=": model.OperatorMul,
	"/=": model.OperatorQuo, "%=": model.OperatorRem, "^=": model.OperatorXor, "&=": model.OperatorAnd, "|=": model.OperatorOr,
	"<<=": model.OperatorShl, ">>=": model.OperatorShr}

// compound is lhs op= rhs: the place is read, combined with the value, and written back.
func (x *bx) compound(n treesitter.Node) model.ValIx {
	l, _ := n.Field(x.fl.left)
	r, _ := n.Field(x.fl.right)
	op := ""
	for i := range n.ChildCount() {
		if c, _ := n.Child(i); !c.IsNamed() {
			if _, ok := compoundOps[x.w.kind(c)]; ok {
				op = x.w.kind(c)
			}
		}
	}
	k := compoundOps[op]
	pl := x.place(l)
	old := x.read(pl, l)
	rw := pl.t
	if k == model.OperatorShl || k == model.OperatorShr {
		rw = nil
	}
	rv := x.exprWant(r, rw)
	h := x.head(n, pl.t)
	h.Panics = x.arithPanics(k, pl.t)
	nv := x.typedV(x.b.Ops().Operator(h, k, old, rv), pl.t)
	x.write(pl, nv, l, model.AssignCopy)
	return nv
}

// valueless reports a value of no value: none (a delete, a require), or a call's empty tuple (a function returning
// nothing).
func (x *bx) valueless(v model.ValIx) bool {
	t := x.typeOf(v)
	return v == model.NoOp || t != nil && t.k == kTuple && len(t.mems) == 0
}

// ternary branches on its condition; the value is the one that reaches the join.
func (x *bx) ternary(n treesitter.Node, want *st) model.ValIx {
	cs := x.named(n)
	cond := x.exprWant(cs[0], tBool)
	t, e, j := x.b.Block(), x.b.Block(), x.b.Block()
	x.b.Ops().Branch(x.site(cs[0]), syn, cond, t, e)
	x.b.Start(t)
	tv := x.exprWant(cs[1], want)
	tfrom := x.b.Current()
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, j)
	x.b.Start(e)
	ew := want
	if ew == nil {
		ew = x.typeOf(tv)
	}
	ev := x.exprWant(cs[2], ew)
	efrom := x.b.Current()
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, j)
	x.b.Start(j)
	if x.valueless(tv) && x.valueless(ev) {
		// a conditional of two branches of no value (c ? f() : require(…), Tare's Loans._requireBatchCaller; c ?
		// delete a : delete b, Arbitrum's SecurityCouncilManager.replaceCohort): run for their effects, it has no
		// value to merge
		return model.NoOp
	}
	rt := want
	if rt == nil {
		rt = x.typeOf(tv)
	}
	return x.typedV(x.b.Ops().Merge(x.head(n, rt), model.MergeShortCircuit, model.Incoming{From: tfrom, Value: tv},
		model.Incoming{From: efrom, Value: ev}), rt)
}

// tuple is a parenthesised list of values outside an assignment's or return's own handling: a fresh tuple whose
// inlineArray is [a, b, …]: a fresh memory array of their common type (the first element's, Solidity
// documentation "Array Literals"; the wanted array's element type when one is wanted) whose elements are written
// slice is x[a:b] of a calldata array (Solidity documentation, "Array Slices"): the elements from a to b, the
// convert is an explicit conversion of arg to type to (Solidity documentation, "Conversions between Elementary
// Types", "Conversions between Literals and Elementary Types"): a change of the value's representation (width,
// sign, byte order of the kinds), or of its type only (address and address payable, a contract and its address,
