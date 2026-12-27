package typescript

import "strconv"

// simpleEscapes are the single-character escapes of a JavaScript string.
var simpleEscapes = map[byte]rune{'n': '\n', 't': '\t', 'r': '\r', 'b': '\b', 'f': '\f', 'v': '\v', '0': 0}

// escapeAt decodes the escape whose character after the backslash is at s[i]: the rune and how many bytes of s
// it spans from i. ok is false for a character that stands for itself.
func escapeAt(s string, i int) (r rune, n int, ok bool) {
	if r, ok := simpleEscapes[s[i]]; ok {
		return r, 1, true
	}
	switch s[i] {
	case 'x':
		if v, ok := hexRune(s, i+1, i+3); ok {
			return v, 3, true
		}
	case 'u':
		if i+1 < len(s) && s[i+1] == '{' {
			for j := i + 2; j < len(s); j++ {
				if s[j] == '}' {
					if v, ok := hexRune(s, i+2, j); ok {
						return v, j - i + 1, true
					}
					break
				}
			}
			return 0, 0, false
		}
		if v, ok := hexRune(s, i+1, i+5); ok {
			return v, 5, true
		}
	}
	return 0, 0, false
}

// hexRune parses s[from:to] as a hexadecimal code point.
func hexRune(s string, from, to int) (rune, bool) {
	if from >= to || to > len(s) {
		return 0, false
	}
	v, err := strconv.ParseUint(s[from:to], 16, 32)
	if err != nil {
		return 0, false
	}
	return rune(v), true
}
