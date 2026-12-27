package rust

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The readings of a literal token's text (Reference, "Tokens": numeric, character, byte, string, byte string and
// raw string literals). One reading serves a body's literal op, a const item's declared value, an array length and
// an enum discriminant.

// intSuffixes are the integer literal suffixes, longest first.
var intSuffixes = []string{"i128", "u128", "isize", "usize", "i64", "u64", "i32", "u32", "i16", "u16", "i8", "u8"}

// floatSuffixes are the float literal suffixes.
var floatSuffixes = []string{"f32", "f64"}

// number is a numeric literal's text split into its digits (no separators), base and suffix ("" for none).
type number struct {
	digits string
	base   int
	suffix string
}

// numberOf splits a numeric literal's text. A hexadecimal literal takes only an integer suffix (e and f are
// digits there: 0x1f32 is 7986); a decimal one also a float suffix (4f64 is the float 4).
func numberOf(text string) number {
	s := strings.ReplaceAll(text, "_", "")
	n := number{base: 10}
	switch {
	case strings.HasPrefix(s, "0x"):
		n.base, s = 16, s[2:]
	case strings.HasPrefix(s, "0o"):
		n.base, s = 8, s[2:]
	case strings.HasPrefix(s, "0b"):
		n.base, s = 2, s[2:]
	}
	suffixes := intSuffixes
	if n.base == 10 {
		suffixes = append(append([]string(nil), intSuffixes...), floatSuffixes...)
	}
	for _, suf := range suffixes {
		if t, ok := strings.CutSuffix(s, suf); ok { // no hex digit is i or u: a suffix is never part of the number
			s, n.suffix = t, suf
			break
		}
	}
	n.digits = s
	return n
}

// isFloat reports a float suffix.
func (n number) isFloat() bool { return n.suffix == "f32" || n.suffix == "f64" }

// suffixType is the primitive type a numeric literal's suffix names, nil for none.
func suffixType(text string) *rt {
	n := numberOf(text)
	if n.suffix == "" {
		return nil
	}
	b := basics[n.suffix]
	return basicT(b.k, b.b)
}

// intLiteral reads an integer literal (decimal, 0x, 0o, 0b, with _ separators and an integer suffix) that fits 64
// signed bits; a float-suffixed one is not an integer.
func intLiteral(s string) (int64, bool) {
	n := numberOf(s)
	if n.isFloat() {
		return 0, false
	}
	v, err := strconv.ParseInt(n.digits, n.base, 64)
	return v, err == nil
}

// litValue is a literal's value as a literal row states it.
type litValue struct {
	kind model.LitKind
	bits uint64
	text string
}

// literalValue is the value of a literal of tree-sitter kind kind written text. An integer's text is its exact
// decimal value and its bits its two's-complement value when it fits 64 bits (an unsigned one up to 2^64-1 too),
// else 0 (model.LitInt).
func literalValue(kind, text string) (litValue, error) {
	switch kind {
	case "integer_literal":
		n := numberOf(text)
		if n.isFloat() {
			return floatValue(n.digits, text)
		}
		v, ok := new(big.Int).SetString(n.digits, n.base)
		if !ok {
			return litValue{}, fmt.Errorf("integer literal %q", text)
		}
		return intValue(v), nil
	case "float_literal":
		return floatValue(numberOf(text).digits, text)
	case "boolean_literal":
		return litValue{model.LitBool, map[bool]uint64{true: 1}[text == "true"], ""}, nil
	case "char_literal":
		v, isByte, err := charLiteral(text)
		if err != nil {
			return litValue{}, err
		}
		if isByte {
			return intValue(big.NewInt(int64(v))), nil // b'x' is a u8
		}
		return litValue{model.LitRune, uint64(v), ""}, nil
	}
	v, err := stringLiteral(text)
	if err != nil {
		return litValue{}, err
	}
	return litValue{model.LitString, 0, v}, nil
}

func intValue(v *big.Int) litValue {
	var bits uint64
	switch {
	case v.IsInt64():
		bits = uint64(v.Int64())
	case v.IsUint64():
		bits = v.Uint64()
	}
	return litValue{model.LitInt, bits, v.String()}
}

func floatValue(digits, text string) (litValue, error) {
	f, err := strconv.ParseFloat(digits, 64)
	if err != nil {
		return litValue{}, fmt.Errorf("float literal %q: %w", text, err)
	}
	return litValue{model.LitFloat, math.Float64bits(f), digits}, nil
}

// charLiteral is a character literal's code point ('x') or a byte literal's byte (b'x').
func charLiteral(text string) (v rune, isByte bool, err error) {
	isByte = strings.HasPrefix(text, "b")
	inner := strings.TrimPrefix(text, "b")
	if len(inner) < 2 || inner[0] != '\'' || inner[len(inner)-1] != '\'' {
		return 0, false, fmt.Errorf("character literal %q", text)
	}
	s, err := rustUnescape(inner[1:len(inner)-1], isByte)
	if err != nil {
		return 0, false, fmt.Errorf("character literal %q: %w", text, err)
	}
	if isByte {
		if len(s) != 1 {
			return 0, false, fmt.Errorf("byte literal %q is not one byte", text)
		}
		return rune(s[0]), true, nil
	}
	v, size := utf8.DecodeRuneInString(s)
	if size == 0 || size != len(s) {
		return 0, false, fmt.Errorf("character literal %q is not one character", text)
	}
	return v, false, nil
}

// stringLiteral is the decoded value of a string, byte string, C string or raw string literal (prefixes b, c, r,
// br, cr; a raw string's hashes).
func stringLiteral(text string) (string, error) {
	prefix := text[:len(text)-len(strings.TrimLeft(text, "bcr"))]
	body := text[len(prefix):]
	if strings.Contains(prefix, "r") {
		h := len(body) - len(strings.TrimLeft(body, "#"))
		hashes := body[:h]
		quoted := body[h:]
		if len(quoted) < 2+len(hashes) || quoted[0] != '"' || !strings.HasSuffix(quoted, `"`+hashes) {
			return "", fmt.Errorf("raw string literal %q", text)
		}
		return quoted[1 : len(quoted)-1-len(hashes)], nil
	}
	if len(body) < 2 || body[0] != '"' || body[len(body)-1] != '"' {
		return "", fmt.Errorf("string literal %q", text)
	}
	v, err := rustUnescape(body[1:len(body)-1], strings.Contains(prefix, "b"))
	if err != nil {
		return "", fmt.Errorf("string literal %q: %w", text, err)
	}
	return v, nil
}

// unquoteRust decodes a Rust string literal (quotes included).
func unquoteRust(q string) (string, error) {
	if len(q) < 2 || q[0] != '"' || q[len(q)-1] != '"' {
		return "", fmt.Errorf("not a quoted string: %q", q)
	}
	return rustUnescape(q[1:len(q)-1], false)
}

// maxASCII is the largest value a \x escape writes outside a byte literal (the ASCII range).
const maxASCII = 0x7f

// rustUnescape decodes the escapes of a literal's contents (Reference, "Character and string literals"): the
// quote escapes \' and \", the ASCII escapes \n \r \t \\ \0 and \xHH (up to 7F, any byte in a byte literal), the
// unicode escape \u{…} (not in a byte literal), and a backslash before a line end, which skips the line end and the
// next line's leading whitespace.
func rustUnescape(s string, bytes bool) (string, error) {
	if !strings.Contains(s, `\`) {
		return s, nil
	}
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			out.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			return "", fmt.Errorf("a trailing backslash")
		}
		c := s[i+1]
		i += 2
		switch c {
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case '\\', '\'', '"':
			out.WriteByte(c)
		case '0':
			out.WriteByte(0)
		case 'x':
			if i+2 > len(s) {
				return "", fmt.Errorf("a short \\x escape")
			}
			v, err := strconv.ParseUint(s[i:i+2], 16, 8)
			if err != nil || !bytes && v > maxASCII {
				return "", fmt.Errorf("the \\x escape %q", s[i:i+2])
			}
			out.WriteByte(byte(v))
			i += 2
		case 'u':
			end := strings.IndexByte(s[i:], '}')
			if bytes || end < 0 || !strings.HasPrefix(s[i:], "{") {
				return "", fmt.Errorf("a \\u escape")
			}
			v, err := strconv.ParseUint(strings.ReplaceAll(s[i+1:i+end], "_", ""), 16, 32)
			if err != nil || !utf8.ValidRune(rune(v)) {
				return "", fmt.Errorf("the \\u escape %q", s[i:i+end+1])
			}
			out.WriteRune(rune(v))
			i += end + 1
		case '\n', '\r':
			if c == '\r' && (i >= len(s) || s[i] != '\n') {
				return "", fmt.Errorf("a bare carriage return after a backslash")
			}
			for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
				i++
			}
		default:
			return "", fmt.Errorf("the unknown escape \\%c", c)
		}
	}
	return out.String(), nil
}
