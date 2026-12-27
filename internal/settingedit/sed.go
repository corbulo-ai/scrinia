package settingedit

import (
	"strings"
)

// Sed reads a script of sed for a file of form f, extended saying that its patterns are extended ones (-E). ok is false where a command of
// it is not read: what the script changes is then not known.
func Sed(script string, extended bool, f Form) (edits []Edit, ok bool) {
	for script = strings.TrimLeft(script, " \t\n;"); script != ""; script = strings.TrimLeft(script, " \t\n;") {
		if len(script) < 2 || script[0] != 's' || script[1] == '\\' || script[1] == '\n' {
			return nil, false
		}
		sign := script[1]
		pattern, rest, closed := part(script[2:], sign)
		if !closed {
			return nil, false
		}
		text, rest, closed := part(rest, sign)
		if !closed {
			return nil, false
		}
		flags, after := rest, ""
		if i := strings.IndexAny(rest, ";\n"); i >= 0 {
			flags, after = rest[:i], rest[i:]
		}
		if strings.Trim(flags, "g \t") != "" { // with p the file has the line twice
			return nil, false
		}
		e, is := substitution(pattern, text, extended, f)
		if !is {
			return nil, false
		}
		edits, script = append(edits, e), after
	}
	return edits, len(edits) > 0
}

// moreSigns are the signs an extended expression reads as its own, and a plain one as text.
const moreSigns = "+?(){}|"

// plainSigns are those a backslash makes text in either kind of expression.
const plainSigns = `.[]*^$/"'\-:&`

// part is s up to the next sign, which a backslash before it makes a character of the text.
func part(s string, sign byte) (text, rest string, closed bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == sign:
			return b.String(), s[i+1:], true
		case s[i] == '\\' && i+1 < len(s):
			i++
			if s[i] != sign {
				b.WriteByte('\\')
			}
		}
		b.WriteByte(s[i])
	}
	return "", "", false
}

// substitution is s/pattern/text/ as the change of one key, where both are a line that gives the same one.
func substitution(pattern, text string, extended bool, f Form) (Edit, bool) {
	was, start, ends, ok := matched(pattern, extended)
	if !ok {
		return Edit{}, false
	}
	to, ok := replacement(text)
	if !ok {
		return Edit{}, false
	}
	key, old, ok := line(was, f, ends)
	if !ok || strings.Contains(key, Any) {
		return Edit{}, false
	}
	given, value, ok := line(to, f, true)
	if !ok || given != key {
		return Edit{}, false
	}
	e := Edit{Key: key, Part: End, Value: value}
	switch {
	case start && f == FormFlat:
		e.Part = Whole
	case start || f == FormQuoted:
		e.Part = Name
	}
	if old != Any {
		e.Asks, e.Was = true, old
	}
	return e, true
}

// line reads text as key and value; ends says that nothing stands after it on its line.
func line(text string, f Form, ends bool) (key, value string, ok bool) {
	text = strings.TrimSpace(text)
	sign := "="
	if f == FormIndented || f == FormQuoted {
		sign = ":"
	}
	if f == FormQuoted {
		name, is := strings.CutPrefix(text, `"`)
		if key, text, ok = strings.Cut(name, `"`); !is || !ok {
			return "", "", false
		}
		if text, ok = strings.CutPrefix(strings.TrimSpace(text), sign); !ok {
			return "", "", false
		}
	} else if key, text, ok = strings.Cut(text, sign); !ok {
		return "", "", false
	}
	key, value = strings.TrimSpace(key), strings.TrimSpace(text)
	if f == FormQuoted {
		value = strings.TrimSuffix(value, ",")
	}
	if key == "" || strings.ContainsAny(key, " \t\"'#[]{}") || value == "" && (!ends || f != FormFlat) {
		return "", "", false // a key alone: the text is put before the value there is
	}
	for _, q := range []string{`"`, `'`} {
		inner, opened := strings.CutPrefix(value, q)
		if !opened {
			continue
		}
		inner, closed := strings.CutSuffix(inner, q)
		if !closed || strings.Contains(inner, q) {
			return "", "", false
		}
		return key, inner, true
	}
	return key, value, !strings.ContainsAny(value, "\"#")
}

// blanks and texts are what a repeated bracket of a pattern stands for: blanks, or a text of the line.
var blanks = map[string]bool{"[[:space:]]": true, "[[:blank:]]": true, "[ \t]": true, "[ ]": true, `[ \t]`: true, `\s`: true, " ": true}

var texts = map[string]bool{".": true, `[^"]`: true, `[^,]`: true, `[^']`: true, `\S`: true, "[^ ]": true, "[0-9]": true, "[a-z]": true, "[^[:space:]]": true}

// matched is a line that pattern matches: a run of blanks one, and Any for a text it leaves open. start and end say that it holds the line's
// start and its end.
func matched(pattern string, extended bool) (text string, start, end, ok bool) {
	pattern, start = strings.CutPrefix(pattern, "^")
	if before, is := strings.CutSuffix(pattern, "$"); is && !strings.HasSuffix(before, `\`) {
		pattern, end = before, true
	}
	var b strings.Builder
	for pattern != "" {
		one, rest := atom(pattern)
		if one == "" {
			return "", false, false, false
		}
		repeated, after := repeats(rest, extended)
		switch {
		case repeated && blanks[one]:
			b.WriteByte(' ')
		case repeated && texts[one]:
			b.WriteString(Any)
		case repeated || extended && strings.Contains(moreSigns, one):
			return "", false, false, false
		case len(one) == 1 && one != "*", one == ".":
			b.WriteString(one)
		case one[0] == '\\' && strings.Contains(plainSigns, one[1:]), extended && one[0] == '\\' && strings.Contains(moreSigns, one[1:]):
			b.WriteString(one[1:])
		default:
			return "", false, false, false
		}
		pattern = after
	}
	return b.String(), start, end, true
}

// atom is the first character of a pattern, with its backslash, or its bracket.
func atom(p string) (one, rest string) {
	switch {
	case p[0] == '\\' && len(p) > 1:
		return p[:2], p[2:]
	case p[0] == '\\':
		return "", ""
	case p[0] != '[':
		return p[:1], p[1:]
	}
	for i := 1; i < len(p); i++ {
		if p[i] == '[' && i+1 < len(p) && p[i+1] == ':' {
			j := strings.Index(p[i:], ":]")
			if j < 0 {
				return "", ""
			}
			i += j + 1
		} else if p[i] == ']' && i > 1 && p[1:i] != "^" {
			return p[:i+1], p[i+1:]
		}
	}
	return "", ""
}

// repeats reports a sign of repetition before rest.
func repeats(p string, extended bool) (repeated bool, rest string) {
	signs := []string{"*", `\+`}
	if extended {
		signs[1] = "+"
	}
	for _, s := range signs {
		if after, is := strings.CutPrefix(p, s); is {
			return true, after
		}
	}
	return false, p
}

// replacement is the text a substitution puts in place; ok is false where a part of it is what the pattern matched, or a line's end.
func replacement(text string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '&', '\n':
			return "", false
		case '\\':
			i++
			if i == len(text) || strings.ContainsRune("0123456789nrtLUEul\n", rune(text[i])) {
				return "", false
			}
		}
		b.WriteByte(text[i])
	}
	return b.String(), true
}
