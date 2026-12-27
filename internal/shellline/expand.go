package shellline

import "strings"

// Expand is a word's text with the variables it names replaced: $NAME, ${NAME} and ${NAME:-default}. value is what a variable
// holds: set is false where nothing sets it, known where that, or its value, is not known. ok is false where one that is needed
// is not known or not set, and for a text that holds any other expansion, or a pattern.
func Expand(text string, value func(name string) (v string, set, known bool)) (out string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if strings.IndexByte("*?[{~`", text[i]) >= 0 {
			return "", false
		}
		if text[i] != '$' {
			b.WriteByte(text[i])
			continue
		}
		name, otherwise := text[i+1:], ""
		if strings.HasPrefix(name, "{") {
			end := strings.IndexByte(name, '}')
			if end < 0 {
				return "", false
			}
			i += end + 1
			name, otherwise, _ = strings.Cut(name[1:end], ":-")
		} else {
			n := 0
			for n < len(name) && IsName(name[:n+1]) {
				n++
			}
			name = name[:n]
			i += n
		}
		if !IsName(name) {
			return "", false
		}
		v, set, known := value(name)
		if !known || !set && otherwise == "" {
			return "", false
		}
		if v == "" {
			v = otherwise
		}
		if Varies(v) {
			return "", false
		}
		b.WriteString(v)
	}
	return b.String(), true
}
