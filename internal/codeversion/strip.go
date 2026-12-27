package codeversion

import "strings"

// stripComments removes the // and /* */ comments of source text in the index's own language (outside string, raw
// string and rune literals) and collapses every run of white space into one space: a comment edit moves no code
// version.
func stripComments(src string) string {
	var b strings.Builder
	space := false
	emit := func(c byte) {
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			space = true
			return
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteByte(c)
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			space = true
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				i++
			}
			i++
			space = true
		case c == '"' || c == '\'' || c == '`':
			j := i + 1
			for j < len(src) && src[j] != c {
				if src[j] == '\\' && c != '`' {
					j++
				}
				j++
			}
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			end := min(j+1, len(src))
			b.WriteString(src[i:end])
			i = end - 1
		default:
			emit(c)
		}
	}
	return b.String()
}
