package shellrun

import "strings"

// Pattern is a part of a pattern: a text as it is, or with Any one character of Set (all with no Set), with Many any number of any.
type Pattern struct {
	Text string
	Any  bool
	Many bool
	Set  string // of […], as written: ranges, and ! or ^ first for the contrary
}

// patternOf reads the characters of an unquoted text; ok is false for a form the shells do not read alike.
func patternOf(s string) (out []Pattern, ok bool) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '*':
			out = append(out, Pattern{Many: true})
		case '?':
			out = append(out, Pattern{Any: true})
		case '[':
			from := i + 1
			if from < len(s) && (s[from] == '!' || s[from] == '^') {
				from++
			}
			end := strings.IndexByte(s[min(from+1, len(s)):], ']')
			if end < 0 {
				return nil, false
			}
			set := s[i+1 : from+1+end]
			if strings.ContainsAny(set, "[\\") {
				return nil, false
			}
			out = append(out, Pattern{Any: true, Set: set})
			i = from + 1 + end
		case '\\':
			return nil, false
		default:
			out = append(out, Pattern{Text: s[i : i+1]})
		}
	}
	return out, true
}

// one reports that c is a character p stands for.
func (p Pattern) one(c byte) bool {
	set := p.Set
	if set == "" {
		return true
	}
	contrary := set[0] == '!' || set[0] == '^'
	if contrary {
		set = set[1:]
	}
	in := false
	for i := 0; i < len(set); i++ {
		if i+2 < len(set) && set[i+1] == '-' {
			in = in || set[i] <= c && c <= set[i+2]
			i += 2
			continue
		}
		in = in || set[i] == c
	}
	return in != contrary
}

// match reports that s is of pattern p. It goes back to the last * alone, so it takes at most len(s) times len(p).
func match(p []Pattern, s string) bool {
	i, j, star, from := 0, 0, -1, 0
	for j < len(s) {
		switch {
		case i < len(p) && p[i].Many:
			star, from = i, j
			i++
			continue
		case i < len(p) && p[i].Any && p[i].one(s[j]):
			i, j = i+1, j+1
			continue
		case i < len(p) && !p[i].Any && strings.HasPrefix(s[j:], p[i].Text):
			i, j = i+1, j+len(p[i].Text)
			continue
		case star < 0:
			return false
		}
		from++
		i, j = star+1, from
	}
	for i < len(p) && (p[i].Many || !p[i].Any && p[i].Text == "") {
		i++
	}
	return i == len(p)
}

// trim takes off s the start (#, ##) or the end (%, %%) that is of pattern p: the shortest, or with two the longest.
func trim(op string, p []Pattern, s string) string {
	for k := range len(s) + 1 {
		n := k
		if len(op) == 2 {
			n = len(s) - k
		}
		if op[0] == '#' && match(p, s[:n]) {
			return s[n:]
		}
		if op[0] == '%' && match(p, s[len(s)-n:]) {
			return s[:len(s)-n]
		}
	}
	return s
}
