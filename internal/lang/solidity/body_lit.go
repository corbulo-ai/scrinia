package solidity

import (
	"encoding/hex"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// units are the values of Solidity's number units in wei and seconds (Solidity documentation, "Units and Globally
// Available Variables": 1 wei == 1, 1 gwei == 1e9, 1 ether == 1e18; 1 == 1 seconds, 1 minutes == 60 seconds, 1 hours
// == 60 minutes, 1 days == 24 hours, 1 weeks == 7 days; szabo (1e12), finney (1e15) and years (365 days) before
// their removal in 0.7 and 0.5).
var units = map[string]int64{"wei": 1, "gwei": 1_000_000_000, "szabo": 1_000_000_000_000, "finney": 1_000_000_000_000_000,
	"ether": 1_000_000_000_000_000_000, "seconds": 1, "minutes": 60, "hours": 3600, "days": 86400, "weeks": 604800,
	"years": 31536000}

// literal translates a number, boolean, string, hex string or unicode string literal into one Literal op of the
// wanted type when one fits it (an integer, address, string or bytes type) (a literal has no type of its own until it is used: Solidity documentation,
// "Rational and Integer Literals"), else of its own (a number's smallest unsigned integer type holding it, an
// address for a 40-digit hex number, string memory for a string, bytes memory for a hex string).
func (x *bx) literal(n treesitter.Node, want *st) model.ValIx {
	switch x.w.kind(n) {
	case "boolean_literal":
		v := uint64(0)
		if strings.TrimSpace(x.w.text(n)) == "true" {
			v = 1
		}
		return x.typedV(x.b.Ops().Literal(x.head(n, tBool), x.b.Lit(model.LitBool, v, strconv.FormatBool(v == 1)), model.NoSym), tBool)
	case "number_literal":
		return x.number(n, n, want, false)
	case "hex_string_literal":
		var out []byte
		for _, part := range hexParts(x.w.text(n)) {
			b, err := hex.DecodeString(strings.ReplaceAll(part[1:len(part)-1], "_", ""))
			if err != nil {
				x.fail("line %d: hex literal %s: %v", x.w.line(n.Start()), part, err)
				return model.NoOp
			}
			out = append(out, b...)
		}
		return x.stringLit(n, string(out), want, elemT("bytes"))
	}
	var b strings.Builder
	for _, c := range x.named(n) {
		if x.w.kind(c) == "string" {
			b.WriteString(decodeString(x.w.text(c)))
		}
	}
	if x.w.kind(n) == "unicode_string_literal" {
		for _, part := range quotedParts(strings.TrimSpace(x.w.text(n)), "unicode") {
			b.WriteString(decodeString(part))
		}
	}
	return x.stringLit(n, b.String(), want, tString)
}

// stringLit is a string-like literal: of the wanted type when it is string or bytes, else its own (a bytesN wanted of
// it is an implicit conversion of it: coerce).
func (x *bx) stringLit(n treesitter.Node, s string, want, own *st) model.ValIx {
	t := own.withLoc("memory")
	if want.is("string") || want.is("bytes") {
		t = want.withLoc("memory") // a literal is a value in memory; stored elsewhere, it is copied there
	}
	return x.typedV(x.b.Ops().Literal(x.head(n, t), x.b.Lit(model.LitString, 0, s), model.NoSym), t)
}

// number is a number literal's value (n the literal, at its anchor; neg when a unary minus is folded into it): the
// literal with its unit applied, as one integer constant (a fraction the unit does not make whole stays a
// rational).
func (x *bx) number(at, n treesitter.Node, want *st, neg bool) model.ValIx {
	text := strings.TrimSpace(x.w.text(n))
	unit := int64(1)
	for _, c := range x.named(n) {
		if x.w.kind(c) == "number_unit" {
			u := strings.TrimSpace(x.w.text(c))
			unit = units[u]
			text = strings.TrimSpace(strings.TrimSuffix(text, u))
		}
	}
	digits := strings.ReplaceAll(text, "_", "")
	r, ok := new(big.Rat).SetString(digits)
	if !ok {
		x.fail("line %d: number %s", x.w.line(n.Start()), text)
		return model.NoOp
	}
	r.Mul(r, new(big.Rat).SetInt64(unit))
	if neg {
		r.Neg(r)
	}
	isAddr := !neg && unit == 1 && len(digits) == 42 && strings.HasPrefix(strings.ToLower(digits), "0x")
	if !r.IsInt() {
		t := want
		if t == nil {
			t = &st{k: kUnres, name: "rational", why: model.ReasonNotBuilt} // a fixed-point literal: no fixed type is implemented by solc
		}
		return x.typedV(x.b.Ops().Literal(x.head(at, t), x.b.Lit(model.LitFloat, 0, r.RatString()), model.NoSym), t)
	}
	v := r.Num()
	t := want
	if _, isInt := t.isInt(); !isInt && !t.isAddress() {
		t = nil // a fixed-size bytes type is wanted of it by an implicit conversion (coerce): bytesN is an aggregate
	}
	if t == nil {
		t = mobileType(v, isAddr)
	}
	var bits uint64
	switch {
	case v.IsUint64():
		bits = v.Uint64()
	case v.IsInt64():
		bits = uint64(v.Int64())
	}
	return x.typedV(x.b.Ops().Literal(x.head(at, t), x.b.Lit(model.LitInt, bits, v.String()), model.NoSym), t)
}

// negLiteral is -<number>: one constant (a rational literal's negation is a literal: Solidity documentation,
// "Rational and Integer Literals").
func (x *bx) negLiteral(n, arg treesitter.Node, want *st) model.ValIx {
	lit := x.unwrap(arg)
	for x.w.kind(lit) == "parenthesized_expression" {
		lit = x.unwrap(x.named(lit)[0])
	}
	return x.number(n, lit, want, true)
}

// mobileType is the type of an integer constant used with no type wanted (solc's mobile type): the smallest
// unsigned integer holding it, or the smallest signed one for a negative value; an address for a 40-digit hex
// number.
func mobileType(v *big.Int, addr bool) *st {
	if addr {
		return tAddress
	}
	family, bits := "uint", v.BitLen()
	if v.Sign() < 0 {
		family = "int"
		bits = new(big.Int).Sub(new(big.Int).Neg(v), big.NewInt(1)).BitLen() + 1
	}
	w := max((bits+minIntBits-1)/minIntBits*minIntBits, minIntBits)
	if w > wordBits {
		return &st{k: kUnres, name: v.String(), why: model.ReasonTypeCheckError} // no integer type holds it: solc refuses it
	}
	return elemT(family + strconv.Itoa(w))
}

// intLit is the integer constant i of type t, inserted by the translation.
func (x *bx) intLit(n treesitter.Node, t *st, i int64) model.ValIx {
	return x.typedV(x.b.Ops().Literal(x.implicit(n, t), x.b.Lit(model.LitInt, uint64(i), strconv.FormatInt(i, 10)), model.NoSym), t)
}

// hexParts are the digits of a hex string literal's parts (hex"…" hex'…').
func hexParts(text string) []string { return quotedParts(strings.TrimSpace(text), "hex") }

// quotedParts are the contents of the quoted parts of a literal whose parts start with prefix.
func quotedParts(text, prefix string) []string {
	var out []string
	for {
		text = strings.TrimSpace(text)
		rest, ok := strings.CutPrefix(text, prefix)
		if !ok || rest == "" {
			return out
		}
		q := rest[0]
		end := 1
		for end < len(rest) && rest[end] != q {
			if rest[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(rest) {
			return out
		}
		out = append(out, rest[:end+1])
		text = rest[end+1:]
	}
}

// decodeString is a quoted string's value with its escapes decoded (Solidity documentation, "String Literals and
// Types": \<newline>, \\, \', \", \n, \r, \t, \xNN, \uNNNN). Its argument may be a hex part's quotes: the quotes
// are stripped.
func decodeString(q string) string {
	if len(q) >= 2 && (q[0] == '"' || q[0] == '\'') {
		q = q[1 : len(q)-1]
	}
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		if c != '\\' || i+1 >= len(q) {
			b.WriteByte(c)
			continue
		}
		i++
		switch q[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '\n':
		case 'x':
			if i+3 <= len(q) {
				if v, err := strconv.ParseUint(q[i+1:i+3], 16, 8); err == nil {
					b.WriteByte(byte(v))
					i += 2
					continue
				}
			}
			b.WriteByte('x')
		case 'u':
			if i+5 <= len(q) {
				if v, err := strconv.ParseUint(q[i+1:i+5], 16, 32); err == nil {
					var buf [utf8.UTFMax]byte
					k := utf8.EncodeRune(buf[:], rune(v))
					b.Write(buf[:k])
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		default:
			b.WriteByte(q[i])
		}
	}
	return b.String()
}
