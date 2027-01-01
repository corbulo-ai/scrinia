// Package comments finds the comments of a source text by the lexical rules of its language, without parsing it: where a comment begins
// and ends depends on the strings around it, and on nothing else the language has.
package comments

import (
	"bytes"
	"sort"
)

// Spans are the comments of a text, in order; each is [from, to) in bytes.
type Spans [][2]int

// Holds reports whether byte at is in a comment.
func (s Spans) Holds(at int) bool {
	i := sort.Search(len(s), func(i int) bool { return s[i][1] > at })
	return i < len(s) && s[i][0] <= at
}

// rules are how a language writes comments and the texts that may hold a comment's signs.
type rules struct {
	line    []string    // a comment from here to the line's end
	blocks  [][2]string // a comment from one to the other
	nests   bool        // a block may hold blocks
	quotes  []quote     // longer openings first
	regex   bool        // "/" begins a pattern where no value stands before it (JavaScript)
	hashes  bool        // r#"…"# (Rust)
	heredoc bool        // <<~NAME, =begin and %(…) (Ruby)
	raw     bool        // R"x(…)x" (C++)
}

// quote is a text from open to close. raw: a backslash is a character. many: it may go over lines. holes: ${…} in it is code.
type quote struct {
	open, close      string
	raw, many, holes bool
}

var (
	double, single = quote{open: `"`, close: `"`}, quote{open: `'`, close: `'`}
	slashes        = rules{line: []string{"//"}, blocks: [][2]string{{"/*", "*/"}}}
)

func with(r rules, change func(*rules)) rules {
	change(&r)
	return r
}

// byLanguage are the rules by the name the graph has for a language.
var byLanguage = map[string]rules{
	"Go":       with(slashes, func(r *rules) { r.quotes = []quote{double, single, {open: "`", close: "`", raw: true, many: true}} }),
	"Java":     with(slashes, func(r *rules) { r.quotes = []quote{{open: `"""`, close: `"""`, many: true}, double, single} }),
	"Solidity": with(slashes, func(r *rules) { r.quotes = []quote{double, single} }),
	"C/C++":    with(slashes, func(r *rules) { r.quotes, r.raw = []quote{double, single}, true }),
	"Rust": with(slashes, func(r *rules) {
		r.nests, r.hashes, r.quotes = true, true, []quote{{open: `"`, close: `"`, many: true}}
	}),
	"TypeScript/JavaScript": with(slashes, func(r *rules) {
		r.regex, r.quotes = true, []quote{double, single, {open: "`", close: "`", many: true, holes: true}}
	}),
	"Python": {line: []string{"#"}, quotes: []quote{{open: `"""`, close: `"""`, many: true}, {open: `'''`, close: `'''`, many: true}, double, single}},
	"Ruby":   {line: []string{"#"}, heredoc: true, quotes: []quote{{open: `"`, close: `"`, many: true}, {open: `'`, close: `'`, many: true}, {open: "`", close: "`", many: true}}},
}

// Of are the comments of src, a text of language. ok is false where its rules are not known here. A Python docstring is a text, no comment.
func Of(language string, src []byte) (out Spans, ok bool) {
	r, ok := byLanguage[language]
	if !ok {
		return nil, false
	}
	s := &scanner{rules: r, src: src}
	s.code(0, false)
	return s.out, true
}

type scanner struct {
	rules
	src []byte
	out Spans
}

func (s *scanner) at(i int, text string) bool { return bytes.HasPrefix(s.src[i:], []byte(text)) }

// past is the place after the next text from i on, or the end.
func (s *scanner) past(i int, text string) int {
	if n := bytes.Index(s.src[min(i, len(s.src)):], []byte(text)); n >= 0 {
		return i + n + len(text)
	}
	return len(s.src)
}

func (s *scanner) lineEnd(i int) int {
	if n := bytes.IndexByte(s.src[i:], '\n'); n >= 0 {
		return i + n
	}
	return len(s.src)
}

// code reads from i to the end, or with hole to the "}" that ends the code in a text, and returns the place after it.
func (s *scanner) code(i int, hole bool) int {
	depth, value := 0, false // value: what stands before is a value, so that "/" divides it
	var docs []string        // the here-documents that begin after this line
	for i < len(s.src) {
		c := s.src[i]
		if c == '\n' {
			i++
			for _, name := range docs {
				i = s.heredocEnd(i, name)
			}
			docs = nil
			if s.heredoc && s.at(i, "=begin") {
				end := s.past(i, "\n=end")
				end = s.lineEnd(end)
				s.out = append(s.out, [2]int{i, end})
				i = end
			}
			continue
		}
		if hole && c == '{' {
			depth++
		}
		if hole && c == '}' {
			if depth == 0 {
				return i + 1
			}
			depth--
		}
		if to, is := s.comment(i); is {
			s.out, i = append(s.out, [2]int{i, to}), to
			continue
		}
		if to, name := s.text(i, value); to > i {
			if name != "" {
				docs = append(docs, name)
			}
			i, value = to, true
			continue
		}
		if c != ' ' && c != '\t' && c != '\r' {
			value = s.endsValue(i)
		}
		i++
	}
	return i
}

// comment is the end of the comment that begins at i.
func (s *scanner) comment(i int) (to int, is bool) {
	for _, l := range s.line {
		if s.at(i, l) {
			return s.lineEnd(i), true
		}
	}
	for _, b := range s.blocks {
		if !s.at(i, b[0]) {
			continue
		}
		depth := 1
		for j := i + len(b[0]); j < len(s.src); {
			switch {
			case s.at(j, b[1]):
				j += len(b[1])
				if depth--; depth == 0 {
					return j, true
				}
			case s.nests && s.at(j, b[0]):
				j, depth = j+len(b[0]), depth+1
			default:
				j++
			}
		}
		return len(s.src), true
	}
	return 0, false
}

// text is the end of the text that begins at i, or i; name is that of a here-document whose text begins on the next line.
func (s *scanner) text(i int, value bool) (to int, name string) {
	switch {
	case s.hashes && s.at(i, `'"'`): // a character; any other ' may begin a lifetime
		return i + 3, ""
	case s.hashes && s.at(i, `'\"'`):
		return i + 4, ""
	case s.hashes && s.src[i] == 'r' && (i == 0 || !word(s.src[i-1]) || s.src[i-1] == 'b'):
		n := i + 1
		for n < len(s.src) && s.src[n] == '#' {
			n++
		}
		if n < len(s.src) && s.src[n] == '"' {
			return s.past(n+1, `"`+string(s.src[i+1:n])), ""
		}
	case s.raw && s.at(i, `R"`):
		if n := bytes.IndexByte(s.src[i:], '('); n > 0 && n <= 18 {
			return s.past(i+n, ")"+string(s.src[i+2:i+n])+`"`), ""
		}
	case s.regex && s.src[i] == '/' && !value:
		return s.pattern(i), ""
	case s.heredoc:
		if to, name = s.ruby(i, value); to > i {
			return to, name
		}
	}
	for _, q := range s.quotes {
		if s.at(i, q.open) {
			return s.quoted(i+len(q.open), q), ""
		}
	}
	return i, ""
}

func (s *scanner) quoted(i int, q quote) int {
	for i < len(s.src) {
		switch {
		case s.src[i] == '\\' && !q.raw:
			i += 2
		case s.at(i, q.close):
			return i + len(q.close)
		case s.src[i] == '\n' && !q.many: // it is not closed, or was none
			return i
		case q.holes && s.at(i, "${"):
			i = s.code(i+2, true)
		default:
			i++
		}
	}
	return len(s.src)
}

// pattern is the end of the regular expression at i; i where the line ends first.
func (s *scanner) pattern(i int) int {
	class := false
	for j := i + 1; j < len(s.src) && s.src[j] != '\n'; j++ {
		switch c := s.src[j]; {
		case c == '\\':
			j++
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			return j + 1
		}
	}
	return i
}

// ruby is text for what only Ruby has: a here-document's head, %w[…] and its like, a pattern, a character (?#).
func (s *scanner) ruby(i int, value bool) (to int, name string) {
	rest := s.src[i:]
	switch {
	case s.at(i, "<<~"), s.at(i, "<<-"), s.at(i, "<<") && !value:
		j := 2
		if j < len(rest) && (rest[j] == '~' || rest[j] == '-') {
			j++
		}
		quoted := j < len(rest) && (rest[j] == '"' || rest[j] == '\'' || rest[j] == '`')
		if quoted {
			j++
		}
		k := j
		for k < len(rest) && word(rest[k]) {
			k++
		}
		if k == j || rest[j] < 'A' || rest[j] > 'Z' && rest[j] != '_' && !quoted {
			return i, ""
		}
		name = string(rest[j:k])
		if quoted && k < len(rest) {
			k++
		}
		return i + k, name
	case rest[0] == '?' && !value && len(rest) > 2 && !word(rest[2]):
		return i + 2, ""
	case rest[0] == '/' && !value:
		return s.pattern(i), ""
	case rest[0] == '%' && !value && len(rest) > 2:
		j := 1
		if bytes.IndexByte([]byte("wWiIqQrxs"), rest[1]) >= 0 {
			j = 2
		}
		ends := map[byte]byte{'(': ')', '[': ']', '{': '}', '<': '>', '|': '|', '!': '!'}
		end, ok := ends[rest[j]]
		if !ok {
			return i, ""
		}
		depth := 0
		for k := j; k < len(rest); k++ {
			switch {
			case rest[k] == '\\':
				k++
			case rest[k] == end && (depth == 1 || end == rest[j] && k > j):
				return i + k + 1, ""
			case rest[k] == end:
				depth--
			case rest[k] == rest[j]:
				depth++
			}
		}
	}
	return i, ""
}

// heredocEnd is the place after the line that ends here-document name, whose text begins at i.
func (s *scanner) heredocEnd(i int, name string) int {
	for i < len(s.src) {
		end := s.lineEnd(i)
		if string(bytes.TrimSpace(s.src[i:end])) == name {
			return end
		}
		i = end + 1
	}
	return len(s.src)
}

// before are the words after which a value begins, though they end as a name does.
var before = map[string]bool{"return": true, "typeof": true, "case": true, "in": true, "of": true, "delete": true, "void": true, "throw": true, "new": true,
	"else": true, "do": true, "if": true, "elsif": true, "unless": true, "when": true, "while": true, "until": true, "and": true, "or": true, "not": true,
	"then": true, "puts": true, "yield": true, "await": true, "instanceof": true}

// endsValue reports whether a value ends with byte i: a name, a number or a closing bracket.
func (s *scanner) endsValue(i int) bool {
	c := s.src[i]
	if c == ')' || c == ']' || c == '}' {
		return true
	}
	if !word(c) {
		return false
	}
	j := i
	for j > 0 && word(s.src[j-1]) {
		j--
	}
	return !before[string(s.src[j:i+1])]
}

func word(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
