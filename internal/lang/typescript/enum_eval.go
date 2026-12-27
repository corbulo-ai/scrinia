package typescript

import (
	"math"
	"strconv"
)

// enumEval evaluates an enum's member values as TypeScript's constant enum expressions do: number and string
// literals, unary + - ~, the arithmetic, shift and bitwise operators, + on strings, parentheses, and earlier
// members by name or as E.member. A member that is no constant expression is computed at run time (no value), and
// so is an uninitialised member after it or after a string member.
type enumEval struct {
	s      *syntax
	enum   string
	values map[string]constant
	prev   *constant
}

// member is the value of the member name with initialiser value (none when it has none).
func (e *enumEval) member(name string, value nid) *constant {
	var v *constant
	switch {
	case value != noNode:
		if c, ok := e.eval(value); ok {
			v = &c
		}
	case e.prev == nil && len(e.values) == 0:
		v = &constant{isNum: true}
	case e.prev != nil && e.prev.isNum:
		v = &constant{isNum: true, num: e.prev.num + 1}
	}
	e.prev = v
	if v != nil {
		e.values[name] = *v
	} else {
		e.values[name] = constant{} // known member, no constant value
	}
	return v
}

func (e *enumEval) eval(n nid) (constant, bool) {
	s := e.s
	switch s.k(n) {
	case "number":
		f, ok := parseNumber(s.text(n))
		return constant{isNum: true, num: f}, ok
	case "string", "template_string":
		v, ok := s.str(n)
		return constant{str: true, text: v}, ok
	case "parenthesized_expression":
		if ch := s.children(n); len(ch) == 1 {
			return e.eval(ch[0])
		}
	case "identifier":
		c, ok := e.values[s.text(n)]
		return c, ok && (c.isNum || c.str)
	case "member_expression":
		obj, prop := s.child(n, "object"), s.child(n, "property")
		if s.k(obj) == "identifier" && s.text(obj) == e.enum {
			c, ok := e.values[s.text(prop)]
			return c, ok && (c.isNum || c.str)
		}
	case "unary_expression":
		a, ok := e.eval(s.child(n, "argument"))
		if !ok || !a.isNum {
			return constant{}, false
		}
		switch s.text(s.child(n, "operator")) {
		case "+":
			return a, true
		case "-":
			return constant{isNum: true, num: -a.num}, true
		case "~":
			return constant{isNum: true, num: float64(^toInt32(a.num))}, true
		}
	case "binary_expression":
		return e.binary(n)
	}
	return constant{}, false
}

func (e *enumEval) binary(n nid) (constant, bool) {
	s := e.s
	l, okL := e.eval(s.child(n, "left"))
	r, okR := e.eval(s.child(n, "right"))
	if !okL || !okR {
		return constant{}, false
	}
	op := s.text(s.child(n, "operator"))
	if op == "+" && (l.str || r.str) {
		return constant{str: true, text: l.textOf() + r.textOf()}, true
	}
	if !l.isNum || !r.isNum {
		return constant{}, false
	}
	a, b := l.num, r.num
	num := func(f float64) (constant, bool) { return constant{isNum: true, num: f}, true }
	switch op {
	case "+":
		return num(a + b)
	case "-":
		return num(a - b)
	case "*":
		return num(a * b)
	case "/":
		return num(a / b)
	case "%":
		return num(math.Mod(a, b))
	case "**":
		return num(math.Pow(a, b))
	case "<<":
		return num(float64(toInt32(a) << (toUint32(b) & 31)))
	case ">>":
		return num(float64(toInt32(a) >> (toUint32(b) & 31)))
	case ">>>":
		return num(float64(toUint32(a) >> (toUint32(b) & 31)))
	case "&":
		return num(float64(toInt32(a) & toInt32(b)))
	case "|":
		return num(float64(toInt32(a) | toInt32(b)))
	case "^":
		return num(float64(toInt32(a) ^ toInt32(b)))
	}
	return constant{}, false
}

// textOf is a constant as + concatenates it (a number as JavaScript prints it).
func (c constant) textOf() string {
	if c.str {
		return c.text
	}
	return strconv.FormatFloat(c.num, 'g', -1, 64)
}

// toUint32 and toInt32 are ECMAScript's ToUint32 and ToInt32.
func toUint32(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Trunc(math.Mod(f, 1<<32))))
}

func toInt32(f float64) int32 { return int32(toUint32(f)) }
