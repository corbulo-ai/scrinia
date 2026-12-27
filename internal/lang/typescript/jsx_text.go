package typescript

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// jsxText is the string a JSX text child is (TypeScript 5.9 fixupWhitespaceAndDecodeEntities): each line trimmed
// of its whitespace, except the first line's leading and the last line's trailing whitespace, lines holding only
// whitespace dropped, the rest joined by one space, then each line's character references decoded. ok is false
// for text that is only whitespace with a line break (no child).
func jsxText(raw string) (string, bool) {
	var acc strings.Builder
	seen := false
	add := func(line string) {
		if seen {
			acc.WriteByte(' ')
		}
		acc.WriteString(jsxDecode(line))
		seen = true
	}
	first, last := 0, -1
	for i, r := range raw {
		switch {
		case jsxLineBreak(r):
			if first != -1 && last != -1 {
				_, w := utf8.DecodeRuneInString(raw[last:])
				add(raw[first : last+w])
			}
			first = -1
		case !jsxSpace(r):
			last = i
			if first == -1 {
				first = i
			}
		}
	}
	if first != -1 {
		add(raw[first:])
	}
	return acc.String(), seen
}

// jsxLineBreak and jsxSpace are TypeScript's isLineBreak and isWhiteSpaceSingleLine.
func jsxLineBreak(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

func jsxSpace(r rune) bool {
	switch {
	case r == ' ', r == '\t', r == 0x0b, r == 0x0c, r == 0xa0, r == 0x85, r == 0x1680, r >= enQuad && r <= zeroWidthSpace,
		r == 0x202f, r == 0x205f, r == 0x3000, r == 0xfeff:
		return true
	}
	return false
}

// The range of Unicode spaces isWhiteSpaceSingleLine includes (U+2000 EN QUAD to U+200B ZERO WIDTH SPACE).
const (
	enQuad         = 0x2000
	zeroWidthSpace = 0x200b
)

// wordChars are the characters of a regular expression's \w: a named reference's name.
const wordChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"

// lowerASCII are the initials of an intrinsic JSX tag.
const lowerASCII = "abcdefghijklmnopqrstuvwxyz"

// jsxDecode decodes the character references of JSX text or of a JSX attribute string (TypeScript's
// decodeEntities: &#decimal;, &#xhex;, &name; of jsxEntities; anything else stays as written). A JSX string has
// no escape sequences: a backslash is itself.
func jsxDecode(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var out strings.Builder
	for {
		i := strings.IndexByte(s, '&')
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:i])
		s = s[i:]
		j := strings.IndexByte(s, ';')
		r, ok := rune(0), false
		if j > 1 {
			r, ok = jsxReference(s[1:j])
		}
		if !ok {
			out.WriteByte('&')
			s = s[1:]
			continue
		}
		out.WriteRune(r)
		s = s[j+1:]
	}
}

// jsxReference is the character a reference's body names (between & and ;).
func jsxReference(body string) (rune, bool) {
	if digits, ok := strings.CutPrefix(body, "#x"); ok && digits != "" && strings.Trim(digits, "0123456789abcdefABCDEF") == "" {
		v, err := strconv.ParseUint(digits, 16, 32)
		return rune(v), err == nil && v <= utf8.MaxRune
	}
	if digits, ok := strings.CutPrefix(body, "#"); ok && digits != "" && strings.Trim(digits, "0123456789") == "" {
		v, err := strconv.ParseUint(digits, 10, 32)
		return rune(v), err == nil && v <= utf8.MaxRune
	}
	for _, c := range body {
		if !strings.ContainsRune(wordChars, c) {
			return 0, false
		}
	}
	r, ok := jsxEntities[body]
	return r, ok
}
