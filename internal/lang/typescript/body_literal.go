package typescript

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// literal is a literal's value: a number is a binary64 (ECMA-262 NumericLiteral, separators and every radix), a
// bigint keeps its digits, a string or substitution-free template its cooked text, a regular expression its text
// (a RegExp), null and undefined are distinct values.
func (f *fn) literal(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	if k := s.k(n); k == "string" || k == "regex" {
		for _, c := range s.children(n) {
			f.kindRow(c)
		}
	}
	switch s.k(n) {
	case "number":
		text := s.text(n)
		if digits, ok := strings.CutSuffix(strings.ReplaceAll(text, "_", ""), "n"); ok {
			return f.bigint(n, digits)
		}
		v, ok := parseNumber(text)
		if !ok {
			f.fail("%s: number %q", s.at(n), s.text(n))
		}
		t := f.number()
		return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitFloat, math.Float64bits(v), ""), model.NoSym), t)
	case "string":
		v, _ := s.str(n)
		return f.strLit(n, v)
	case "template_string":
		if v, ok := s.str(n); ok {
			return f.strLit(n, v)
		}
		return f.template(n)
	case "regex":
		t := f.named(regExpType)
		return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitRegex, 0, s.text(n)), model.NoSym), t)
	case "true", "false":
		bits := uint64(0)
		if s.k(n) == "true" {
			bits = 1
		}
		t := f.boolean()
		return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitBool, bits, ""), model.NoSym), t)
	case "null":
		return f.nullLit(n)
	}
	f.fail("%s: literal %s", s.at(n), s.k(n))
	return f.undefined(n)
}

// regExpType is the type of a regular expression literal.
var regExpType = translate.SymSpec{Kind: model.SymType, Pkg: "globalThis", Name: "RegExp"}

// parseNumber reads a JavaScript numeric literal (ECMA-262 NumericLiteral): decimal with fraction and exponent
// (out of range: ±Infinity), 0x/0o/0b radix integers of any length, legacy octal (a leading 0 followed by octal
// digits only) and numeric separators; a bigint literal is no number.
func parseNumber(t string) (float64, bool) {
	t = strings.ReplaceAll(t, "_", "")
	if strings.HasSuffix(t, "n") {
		return 0, false
	}
	lower := strings.ToLower(t)
	base := 0
	switch {
	case strings.HasPrefix(lower, "0x"):
		base = 16
	case strings.HasPrefix(lower, "0o"):
		base = 8
	case strings.HasPrefix(lower, "0b"):
		base = 2
	case len(t) > 1 && t[0] == '0' && strings.Trim(t[1:], "01234567") == "":
		base, lower = 8, "0o"+t[1:]
	}
	if base != 0 {
		v, ok := new(big.Int).SetString(lower[2:], base)
		if !ok {
			return 0, false
		}
		fv, _ := new(big.Float).SetInt(v).Float64()
		return fv, true
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) {
			return v, true
		}
		return 0, false
	}
	return v, true
}

// bigint is a bigint literal: its exact decimal digits (the two's-complement value in Bits when it fits).
func (f *fn) bigint(n nid, digits string) model.ValIx {
	v, ok := new(big.Int).SetString(digits, 0)
	if !ok {
		f.fail("%s: bigint %q", f.s.at(n), f.s.text(n))
		v = new(big.Int)
	}
	t := f.basic(model.BasicBigInt)
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitInt, uint64(v.Int64()), v.String()), model.NoSym), t)
}

// strLit is the string value v.
func (f *fn) strLit(n nid, v string) model.ValIx {
	t := f.str()
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitString, 0, v), model.NoSym), t)
}

// numLit is the number value v.
func (f *fn) numLit(n nid, v float64) model.ValIx {
	t := f.number()
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitFloat, math.Float64bits(v), ""), model.NoSym), t)
}

// templateParts are a template's cooked strings and its substitutions, in order: strings[i] precedes subs[i];
// there is one more string than substitutions.
func (f *fn) templateParts(n nid) (strs []string, subs []nid) {
	s := f.s
	var cur strings.Builder
	for _, c := range s.children(n) {
		f.kindRow(c)
		if s.k(c) == "template_substitution" {
			strs = append(strs, unescape(cur.String()))
			cur.Reset()
			subs = append(subs, lastChild(s, c))
			continue
		}
		cur.WriteString(s.text(c))
	}
	return append(strs, unescape(cur.String())), subs
}

// template is a template with substitutions: its parts joined left to right, each substitution converted to a
// string (ConvertCoerce, implicit; it may run the value's toString or [Symbol.toPrimitive] unless the code makes
// the value a primitive: Overloadable; a primitive only by its declared type rests on that type, Typed Open).
func (f *fn) template(n nid) model.ValIx {
	strs, subs := f.templateParts(n)
	t := f.str()
	acc := model.NoOp
	add := func(v model.ValIx) {
		if acc == model.NoOp {
			acc = v
			return
		}
		acc = f.typed(f.b.Ops().Operator(f.head(n, t, syntaxExact), model.OperatorAdd, acc, v), t)
	}
	for i, str := range strs {
		if str != "" {
			add(f.strLit(n, str))
		}
		if i < len(subs) {
			v := f.expr(subs[i])
			h := f.head(subs[i], t, syntaxExact)
			h.Flags = model.OpImplicit
			if !f.provenPrimitive(v) {
				h.Flags |= model.OpOverloadable
				if f.primitive(v) {
					h.Prov = typedOpen // only the declared type says no code runs
				}
			}
			add(f.typed(f.b.Ops().Convert(h, model.ConvertCoerce, v), t))
		}
	}
	if acc == model.NoOp {
		return f.strLit(n, "")
	}
	return acc
}
