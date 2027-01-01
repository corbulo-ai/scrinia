package smt

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	"github.com/corbulo-ai/scrinia/verification/function"
)

// computed is the value of an operation on args, printed under its name.
func (p *printer) computed(at int, v function.Value, t term, args []term) (term, error) {
	wants := 2
	switch v.Does {
	case function.Choice:
		wants = 3
	case function.Neither, function.Neg, function.Not, function.Resize, function.IsNothing, function.Exceeds:
		wants = 1
	}
	if len(args) != wants {
		return t, fmt.Errorf("%d operands, not %d", len(args), wants)
	}
	a, b := args[0], args[len(args)-1]
	switch v.Does {
	case function.Choice:
		if a.kind != function.Truth {
			return t, fmt.Errorf("chosen by a %s", a.kind)
		}
		one, err := p.in(args[1], t)
		if err != nil {
			return t, err
		}
		other, err := p.in(b, t)
		return p.define(at, chosen(a.is, one, other)), err
	case function.Exceeds:
		if t.is = falseOr(a.over); t.is != "false" && p.Of.Values[v.Args[0]].Overflow == function.WrapsStops {
			t.is = p.stopping(v.Args[0], a)
		}
		return p.define(at, t), nil
	case function.IsNothing:
		t.is = falseOr(a.empty)
		return p.define(at, t), nil
	case function.Neither, function.Both, function.Either:
		if a.kind != function.Truth || b.kind != function.Truth {
			return t, fmt.Errorf("of a %s and a %s", a.kind, b.kind)
		}
		t.is = map[function.Operation]string{function.Neither: "(not " + a.is + ")", function.Both: and(a.is, b.is), function.Either: or(a.is, b.is)}[v.Does]
		return p.define(at, t), nil
	case function.Eq, function.Ne, function.Lt, function.Le, function.Gt, function.Ge:
		t.is = p.compare(v.Does, p.narrow(at, 0, a), p.narrow(at, 1, b))
		// What is no number compares in a way nobody knows, and so does a whole number that a floating one cannot hold.
		if both := and(orTrue(a), orTrue(b), exact(a, b), exact(b, a)); both != "true" {
			p.leavesOpen(at)
			p.line("(declare-const %s.other Bool)", name(at))
			other := name(at) + ".other"
			if one := or(and(falseOr(a.empty), orTrue(b)), and(falseOr(b.empty), orTrue(a))); (v.Does == function.Eq || v.Does == function.Ne) && one != "false" { // no number is nothing
				other = fmt.Sprintf("(ite %s %t %s)", one, v.Does == function.Ne, other)
			}
			t.is = "(ite " + both + " " + t.is + " " + other + ")"
		}
		return p.define(at, t), nil
	}
	if t.kind != function.Whole || a.kind != function.Whole || b.kind != function.Whole {
		return t, fmt.Errorf("a %s of a %s and a %s", t.kind, a.kind, b.kind)
	}
	if v.Does == function.Resize {
		return p.resized(at, v, t, a)
	}
	if a.bits != t.bits || a.signed != t.signed || (b.bits != t.bits && v.Does != function.Shl && v.Does != function.Shr && v.Does != function.UShr) {
		return t, fmt.Errorf("of %d bits of %d and %d", t.bits, a.bits, b.bits)
	}
	if t.bits == 0 {
		return p.integer(at, v, t, a, b)
	}
	var err error
	if t.is, t.over, err = p.vector(at, v.Does, t, a, b); err != nil {
		return t, err
	}
	return p.overflowing(at, v.Overflow, t)
}

// orTrue is that the value is a number.
func orTrue(t term) string {
	if t.kind == function.Other {
		return t.number
	}
	return "true"
}

// precise is the whole number up to which a floating number of the narrowest common kind holds every one: one step
// after 1 is its inverse.
var precise = new(big.Int).SetInt64(int64(1 / (math.Nextafter32(1, 1+1) - 1)))

// exact is that the whole number a is the same as a floating number, where it is compared with one: b is none that is whole.
func exact(a, b term) string {
	switch {
	case a.kind != function.Whole || b.kind == function.Whole:
		return "true"
	case a.whole != nil:
		return strconv.FormatBool(a.whole.CmpAbs(precise) <= 0)
	}
	return "(<= (abs " + integer(a) + ") " + precise.String() + ")"
}

// narrow is the operand i of a comparison. The model does not say how wide a floating constant is, so one that a narrow
// number does not hold is any between the narrow ones beside it, and another in each comparison.
func (p *printer) narrow(at, i int, t term) term {
	if t.near == 0 {
		return t
	}
	p.leavesOpen(at)
	t.is = p.about(fmt.Sprintf("%s.near%d", name(at), i), t.near)
	return t
}

// about declares a number that is any between the narrow ones beside near.
func (p *printer) about(name string, near float64) string {
	p.line("(declare-const %s Real)", name)
	below, above := float32(near), float32(near)
	if float64(below) > near {
		below = math.Nextafter32(below, float32(math.Inf(-1)))
	} else {
		above = math.Nextafter32(above, float32(math.Inf(1)))
	}
	if n := new(big.Rat).SetFloat64(float64(below)); n != nil {
		p.line("(assert (<= %s %s))", decimal(n), name)
	}
	if n := new(big.Rat).SetFloat64(float64(above)); n != nil {
		p.line("(assert (<= %s %s))", name, decimal(n))
	}
	return name
}

// overflowing is the value t.is, computed modulo its width, with what an overflow makes of it. Of one that stops control
// nothing is known where control does not come past it, and that it does is for the block to say.
func (p *printer) overflowing(at int, overflow function.Overflow, t term) (term, error) {
	switch overflow {
	case function.Never:
		if t.over != "" && t.over != "false" {
			return t, fmt.Errorf("it may overflow, and the model does not say what then")
		}
	case function.Wraps, function.WrapsStops:
	case function.AnyValue, function.Stops:
		if t.over != "" && t.over != "false" {
			p.leavesOpen(at)
			p.line("(declare-const %s.any %s)", name(at), t.sort())
			t.is = "(ite " + t.over + " " + name(at) + ".any " + t.is + ")"
		}
	default:
		return t, fmt.Errorf("the overflow %q is not known", overflow)
	}
	if t.over == "" {
		t.over = "false"
	}
	return p.define(at, t), nil
}

// vector is an operation on whole numbers with one width, and that its result has no place in it.
func (p *printer) vector(at int, does function.Operation, t, a, b term) (is, over string, err error) {
	apply := func(op string) string { return "(" + op + " " + a.is + " " + b.is + ")" }
	sign := t.either("s", "u")
	switch does {
	case function.Add, function.Sub, function.Mul:
		op := map[function.Operation]string{function.Add: "add", function.Sub: "sub", function.Mul: "mul"}[does]
		return apply("bv" + op), apply("bv" + sign + op + "o"), nil
	case function.Neg:
		if !t.signed {
			return "(bvneg " + a.is + ")", "(not (= " + a.is + " " + p.number(a, 0).is + "))", nil
		}
		return "(bvneg " + a.is + ")", "(bvnego " + a.is + ")", nil
	case function.Quo:
		if !t.signed {
			return p.unlessZero(at, t, b, apply("bvudiv")), "false", nil
		}
		// Rounded toward 0, or down: one less where the signs differ and something is left over.
		toZero, left := apply("bvsdiv"), apply("bvsrem")
		down := "(ite (and (not (= " + left + " " + p.number(t, 0).is + ")) (bvslt (bvxor " + a.is + " " + b.is + ") " + p.number(t, 0).is + ")) (bvsub " + toZero + " " + p.number(t, 1).is + ") " + toZero + ")"
		return p.unlessZero(at, t, b, p.rounded(at, toZero, down)), apply("bvsdivo"), nil
	case function.Rem:
		if !t.signed {
			return p.unlessZero(at, t, b, apply("bvurem")), "false", nil
		}
		return p.unlessZero(at, t, b, p.rounded(at, apply("bvsrem"), apply("bvsmod"))), "false", nil
	case function.Min, function.Max:
		op := map[function.Operation]string{function.Min: "le", function.Max: "ge"}[does]
		return "(ite " + apply("bv"+sign+op) + " " + a.is + " " + b.is + ")", "false", nil
	case function.And:
		return apply("bvand"), "false", nil
	case function.Or:
		return apply("bvor"), "false", nil
	case function.Xor:
		return apply("bvxor"), "false", nil
	case function.AndNot:
		return "(bvand " + a.is + " (bvnot " + b.is + "))", "false", nil
	case function.Not:
		return "(bvnot " + a.is + ")", "false", nil
	}
	if b.whole == nil || b.whole.Sign() < 0 || b.whole.Cmp(big.NewInt(int64(t.bits))) >= 0 {
		return "", "", fmt.Errorf("the count of a shift is no constant below the width")
	}
	count := whole(t, b.whole)
	switch does {
	case function.Shl:
		back := t.either("bvashr", "bvlshr")
		is = "(bvshl " + a.is + " " + count + ")"
		return is, "(not (= (" + back + " " + is + " " + count + ") " + a.is + "))", nil
	case function.Shr:
		return "(" + t.either("bvashr", "bvlshr") + " " + a.is + " " + count + ")", "false", nil
	case function.UShr:
		return "(bvlshr " + a.is + " " + count + ")", "false", nil
	}
	return "", "", fmt.Errorf("the operation is not known")
}

// unlessZero is the result of a division, and any value where it is by 0.
func (p *printer) unlessZero(at int, t, by term, is string) string {
	if by.whole != nil && by.whole.Sign() != 0 {
		return is
	}
	p.leavesOpen(at)
	p.line("(declare-const %s.byZero %s)", name(at), t.sort())
	return "(ite (= " + by.is + " " + p.number(by, 0).is + ") " + name(at) + ".byZero " + is + ")"
}

// rounded is a result that languages round in two ways, of which the graph does not say which: one of the two.
func (p *printer) rounded(at int, toZero, down string) string {
	p.leavesOpen(at)
	p.line("(declare-const %s.down Bool)", name(at))
	return "(ite " + name(at) + ".down " + down + " " + toZero + ")"
}

// integer is an operation on whole numbers without a bound.
func (p *printer) integer(at int, v function.Value, t, a, b term) (term, error) {
	apply := func(op string) string { return "(" + op + " " + a.is + " " + b.is + ")" }
	switch v.Does {
	case function.Add:
		t.is = apply("+")
	case function.Sub:
		t.is = apply("-")
	case function.Mul:
		t.is = apply("*")
	case function.Neg:
		t.is = "(- " + a.is + ")"
	case function.Min:
		t.is = "(ite " + apply("<=") + " " + a.is + " " + b.is + ")"
	case function.Max:
		t.is = "(ite " + apply(">=") + " " + a.is + " " + b.is + ")"
	case function.Rem:
		// (mod a b) is never below 0: rounded down the rest has the sign of b, rounded toward 0 that of a.
		left := apply("mod")
		rest := func(negative, less string) string {
			return "(ite (and (< " + negative + " 0) (not (= " + left + " 0))) " + less + " " + left + ")"
		}
		t.is = p.unlessZero(at, t, b, p.rounded(at, rest(a.is, "(- "+left+" (abs "+b.is+"))"), rest(b.is, "(+ "+left+" "+b.is+")")))
	default:
		return t, fmt.Errorf("it needs a width")
	}
	return p.define(at, t), nil
}

// resized is the whole number a in the width of t.
func (p *printer) resized(at int, v function.Value, t, a term) (term, error) {
	if t.bits == 0 || a.bits == 0 {
		return t, fmt.Errorf("from %d to %d bits", a.bits, t.bits)
	}
	// Both are compared as signed numbers one bit wider than the wider of them, where each has its value.
	wide := max(t.bits, a.bits) + 1
	extend := func(x term, to int) string {
		if x.bits == to {
			return x.is
		}
		return "((_ " + x.either("sign_extend", "zero_extend") + " " + strconv.Itoa(to-x.bits) + ") " + x.is + ")"
	}
	switch {
	case t.bits < a.bits:
		t.is = "((_ extract " + strconv.Itoa(t.bits-1) + " 0) " + a.is + ")"
	default:
		t.is = extend(a, t.bits)
	}
	t.over = "(not (= " + extend(t, wide) + " " + extend(a, wide) + "))"
	return p.overflowing(at, v.Overflow, t)
}

// compare is the comparison of two numbers. What is none (NaN) differs from every number and itself, and is neither
// below nor above any.
func (p *printer) compare(does function.Operation, a, b term) string {
	x, y := asReal(a), asReal(b)
	words := map[function.Operation]string{function.Eq: "=", function.Ne: "=", function.Lt: "<", function.Le: "<=", function.Gt: ">", function.Ge: ">="}
	if a.kind == function.Whole && b.kind == function.Whole {
		a, b = beside(a, b), beside(b, a)
		x, y = a.is, b.is
		if a.bits != b.bits || a.signed != b.signed {
			x, y = integer(a), integer(b)
		} else if a.bits > 0 {
			of := "bv" + a.either("s", "u")
			words = map[function.Operation]string{function.Eq: "=", function.Ne: "=", function.Lt: of + "lt", function.Le: of + "le", function.Gt: of + "gt", function.Ge: of + "ge"}
		}
	}
	is := "(" + words[does] + " " + x + " " + y + ")"
	none := or(falseOr(a.none), falseOr(b.none))
	if does == function.Ne {
		return or(none, "(not "+is+")")
	}
	if none == "false" {
		return is
	}
	return and("(not "+none+")", is)
}

// beside is the whole number a as it is compared with b: a constant in the width of b, where it has a place there.
func beside(a, b term) term {
	if a.whole == nil || b.bits == 0 {
		return a
	}
	low, high := new(big.Int), new(big.Int).Lsh(big.NewInt(1), uint(b.bits))
	if b.signed {
		high.Rsh(high, 1)
		low.Neg(high)
	}
	if a.whole.Cmp(low) < 0 || a.whole.Cmp(high) >= 0 {
		return a
	}
	b.whole, b.is = a.whole, whole(b, a.whole)
	return b
}

func falseOr(t string) string {
	if t == "" {
		return "false"
	}
	return t
}
