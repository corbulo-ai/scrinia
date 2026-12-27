package solidity

import (
	"math/big"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// sig is a candidate function's parameter and result types, in its declaring scope.
func (x *bx) sigOf(c fnRef) (ps, rs []*st) {
	for _, p := range c.f.Params {
		ps = append(ps, x.p.stText(p.Type, c.owner.file, c.owner.name, p.Loc))
	}
	for _, p := range c.f.Results {
		rs = append(rs, x.p.stText(p.Type, c.owner.file, c.owner.name, p.Loc))
	}
	return ps, rs
}

// chosen is a call's resolved callee and its evaluated arguments (pre's values first: a using-for receiver).
type chosen struct {
	c      fnRef
	ps, rs []*st
	vals   []model.ValIx
	ok     bool // one function (with its overrides) takes the arguments
	byType bool // chosen among overloads by the arguments' types
}

// resolveArgs picks the function a call runs among cands (Solidity documentation, "Function Overloading":
// "Overloaded functions are selected by matching the function declarations in the current scope to the arguments
// supplied in the function call. Functions are selected as overload candidates if all arguments can be implicitly
// converted to the expected types. If there is not exactly one candidate, resolution fails."). Functions whose
// parameters are written alike are one function and its overrides (the first, most derived, is named). With one
// candidate of the argument count the arguments are evaluated with its parameters' types wanted; with overloads they
// are evaluated with none, the candidates filtered by implicit conversion, and the values converted to the chosen
// parameters'. pre are values already evaluated that bind the first parameters (a using-for receiver).
func (x *bx) resolveArgs(n treesitter.Node, cands []fnRef, args []arg, pre []model.ValIx) chosen {
	var byCount []fnRef
	for _, f := range cands {
		if len(f.f.Params) == len(args)+len(pre) {
			byCount = append(byCount, f)
		}
	}
	if len(byCount) == 0 {
		var vals []model.ValIx
		for _, a := range args {
			vals = append(vals, x.expr(a.n))
		}
		return chosen{vals: append(append([]model.ValIx{}, pre...), vals...)}
	}
	if sameParams(byCount) {
		c := byCount[0]
		ps, rs := x.sigOf(c)
		vals, ok := x.bindArgs(n, c, ps, args, pre, true)
		return chosen{c: c, ps: ps, rs: rs, vals: vals, ok: ok}
	}
	// overloads: evaluate without wanted types, then select by implicit conversion
	vals := append([]model.ValIx{}, pre...)
	var nodes []*treesitter.Node
	for range pre {
		nodes = append(nodes, nil)
	}
	for _, a := range args {
		if a.name != "" {
			vals = append(vals, x.expr(a.n)) // named arguments with overloads: solc refuses the call
			continue
		}
		vals = append(vals, x.expr(a.n))
		an := a.n
		nodes = append(nodes, &an)
	}
	// An unsigned value converts to a wider signed type for the compilers before 0.8.1 alone (changelog, 0.8.1), and they
	// refuse a call that fits one function with that conversion and another without it: one fitting without it is the
	// function of every compiler that takes the call.
	fit := x.fitting(byCount, vals, nodes, false)
	if len(fit) == 0 {
		fit = x.fitting(byCount, vals, nodes, true)
	}
	if len(fit) == 0 || !sameParams(fit) {
		return chosen{vals: vals}
	}
	c := fit[0]
	ps, rs := x.sigOf(c)
	for i := range vals {
		at := n
		if i < len(nodes) && nodes[i] != nil {
			at = *nodes[i]
		}
		vals[i] = x.coerce(at, vals[i], ps[i])
	}
	return chosen{c: c, ps: ps, rs: rs, vals: vals, ok: true, byType: true}
}

// fitting are the functions of cands whose parameters every value of vals converts to implicitly; nodes are the values'
// arguments as written, nil for one that has none. toSigned: an unsigned integer converts to a wider signed one.
func (x *bx) fitting(cands []fnRef, vals []model.ValIx, nodes []*treesitter.Node, toSigned bool) []fnRef {
	var fit []fnRef
	for _, c := range cands {
		ps, _ := x.sigOf(c)
		all := true
		for i, v := range vals {
			var at *treesitter.Node
			if i < len(nodes) {
				at = nodes[i]
			}
			if !x.convertible(v, at, ps[i], toSigned) {
				all = false
				break
			}
		}
		if all {
			fit = append(fit, c)
		}
	}
	return fit
}

// bindArgs evaluates arguments for one function: positional or named (by its parameters' names), each with its
// parameter's type wanted, in written order.
func (x *bx) bindArgs(n treesitter.Node, c fnRef, ps []*st, args []arg, pre []model.ValIx, want bool) ([]model.ValIx, bool) {
	vals := make([]model.ValIx, len(ps))
	copy(vals, pre)
	names := map[string]int{}
	for i, p := range c.f.Params {
		names[p.Name] = i
	}
	for k, a := range args {
		i := k + len(pre)
		if a.name != "" {
			j, ok := names[a.name]
			if !ok {
				x.fail("line %d: %s has no parameter %s", x.w.line(n.Start()), c.f.Name, a.name)
				return nil, false
			}
			i = j
		}
		var w *st
		if want {
			w = ps[i]
		}
		vals[i] = x.exprWant(a.n, w)
	}
	return vals, true
}

// convertible reports a value of v's type (a literal's value where at is one) implicitly convertible to p
// (Solidity documentation, "Implicit Conversions", "Conversions between Literals and Elementary Types", contract
// types to their bases). An unknown type converts to nothing: it never decides an overload.
func (x *bx) convertible(v model.ValIx, at *treesitter.Node, p *st, toSigned bool) bool {
	t := x.typeOf(v)
	if t == nil || p == nil || t.k == kUnres || p.k == kUnres {
		return false
	}
	if at != nil && x.isNumber(*at) {
		val, ok := x.literalInt(*at)
		if ok {
			if signed, isInt := p.isInt(); isInt {
				s, _ := elementaryBits(p.name)
				return fits(val, signed, s.bits)
			}
			if strings.HasPrefix(p.name, "bytes") && p.k == kElem && x.hexDigits(*at) > 0 {
				s, ok := elementaryBits(p.name)
				return ok && x.hexDigits(*at) == s.bits/4
			}
			return false
		}
	}
	if at != nil && x.w.kind(x.unwrap(*at)) == "string_literal" {
		return p.is("string") || p.is("bytes") || p.k == kElem && strings.HasPrefix(p.name, "bytes") && !p.is("bytes")
	}
	return implicitly(x.p, t, p, toSigned)
}

// implicitly reports the implicit conversion of a value of type t to type p, an unsigned integer to a wider signed one
// where toSigned (compilers before 0.8.1) (locations aside: a parameter's data
// location copies or refers, it never refuses).
func implicitly(pl *plan, t, p *st, toSigned bool) bool {
	if t.k != p.k {
		return false
	}
	switch t.k {
	case kElem:
		if t.name == p.name || t.is("address payable") && p.is("address") {
			return true
		}
		ts, ok1 := elementaryBits(t.name)
		ps, ok2 := elementaryBits(p.name)
		if !ok1 || !ok2 {
			return false
		}
		switch {
		case ts.family == ps.family && (ts.family == "uint" || ts.family == "int" || ts.family == "bytes"):
			return ps.bits >= ts.bits
		case ts.family == "uint" && ps.family == "int":
			return toSigned && ps.bits > ts.bits
		}
		return false
	case kUser:
		if t.ref.file == p.ref.file && t.ref.owner == p.ref.owner && t.ref.name == p.ref.name {
			return true
		}
		if t.ref.kind == declContract || t.ref.kind == declAbstract || t.ref.kind == declInterface {
			k := ckey{t.ref.file, t.ref.name}
			for _, c := range pl.linearize(k).declaring(k) { // a base it is known to have
				if c.file == p.ref.file && c.name == p.ref.name {
					return true
				}
			}
		}
		return false
	case kArray:
		return t.n == p.n && implicitly(pl, t.elem, p.elem, toSigned)
	case kMap:
		return implicitly(pl, t.key, p.key, toSigned) && implicitly(pl, t.elem, p.elem, toSigned)
	case kFunc, kTuple, kUnres:
	}
	return false
}

// literalInt is a number literal's integer value (its unit applied), and whether it is one.
func (x *bx) literalInt(n treesitter.Node) (*big.Int, bool) {
	n = x.unwrap(n)
	for x.w.kind(n) == "parenthesized_expression" {
		n = x.unwrap(x.named(n)[0])
	}
	text := strings.TrimSpace(x.w.text(n))
	unit := int64(1)
	for _, c := range x.named(n) {
		if x.w.kind(c) == "number_unit" {
			u := strings.TrimSpace(x.w.text(c))
			unit, text = units[u], strings.TrimSpace(strings.TrimSuffix(text, u))
		}
	}
	r, ok := new(big.Rat).SetString(strings.ReplaceAll(text, "_", ""))
	if !ok {
		return nil, false
	}
	r.Mul(r, new(big.Rat).SetInt64(unit))
	if !r.IsInt() {
		return nil, false
	}
	return r.Num(), true
}

// hexDigits is a hex number literal's digit count (0 for a decimal one).
func (x *bx) hexDigits(n treesitter.Node) int {
	t := strings.ReplaceAll(strings.TrimSpace(x.w.text(x.unwrap(n))), "_", "")
	if !strings.HasPrefix(strings.ToLower(t), "0x") {
		return 0
	}
	return len(t) - 2
}

// fits reports v representable in an integer type of the sign and width.
func fits(v *big.Int, signed bool, bits int) bool {
	if signed {
		lim := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		return v.Cmp(lim) < 0 && v.Cmp(new(big.Int).Neg(lim)) >= 0
	}
	return v.Sign() >= 0 && v.BitLen() <= bits
}
