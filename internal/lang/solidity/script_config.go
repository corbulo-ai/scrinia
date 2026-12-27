package solidity

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The constant part of a configuration written as a JavaScript or TypeScript module (hardhat.config.*): the object it
// exports, as far as literals and top-level constants of the file state it. Nothing is run. A value of any other form
// (a call, an environment variable, a condition) is open, and so is an object or a list the file uses in any way but as a
// value of the configuration: that use could change it.

type litKind uint8

const (
	litOpen litKind = iota // not a constant of the file
	litText
	litBool
	litNumber
	litObject
	litList
)

// literal is a value of the configuration, with its line.
type literal struct {
	kind   litKind
	text   string
	yes    bool
	number int64
	fields map[string]literal
	list   []literal
	rest   bool // an object: keys it does not name may be stated by a part that is open
	line   uint32
}

// field is field key of object l; stated false: l is an object that states no such field. Of a value that is open, or no
// object, every field is open.
func (l literal) field(key string) (literal, bool) {
	if l.kind != litObject {
		return literal{line: l.line}, true
	}
	if v, ok := l.fields[key]; ok {
		return v, true
	}
	return literal{line: l.line}, l.rest
}

type scriptToken struct {
	kind byte // 'i' a word, 's' a text, 'n' a number, 'x' a text with parts computed, or the punctuation itself ('.' also for ...)
	text string
	line uint32
}

// scriptTokens are the tokens of a script; ok false: it holds something this reading does not split (a regular
// expression, a text without an end).
func scriptTokens(src string) (out []scriptToken, ok bool) {
	x := &scriptScan{src: src, line: 1}
	if strings.HasPrefix(src, "#!") {
		x.comment()
	}
	return x.out, x.code(false) && x.i == len(src)
}

type scriptScan struct {
	src  string
	i    int
	line uint32
	out  []scriptToken
}

func (x *scriptScan) add(kind byte, text string) {
	x.out = append(x.out, scriptToken{kind, text, x.line})
}

func (x *scriptScan) comment() {
	for x.i < len(x.src) && x.src[x.i] != '\n' {
		x.i++
	}
}

// code reads tokens up to the end; within a text (inText), up to the } that ends the part computed.
func (x *scriptScan) code(inText bool) bool {
	depth := 0
	for x.i < len(x.src) {
		c := x.src[x.i]
		r, size := utf8.DecodeRuneInString(x.src[x.i:])
		switch rest := x.src[x.i:]; {
		case c == '\n':
			x.line++
			x.i++
		case unicode.IsSpace(r):
			x.i += size
		case strings.HasPrefix(rest, "//"):
			x.comment()
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				return false
			}
			x.line += uint32(strings.Count(rest[:2+end], "\n"))
			x.i += end + 4
		case c == '"' || c == '\'' || c == '`':
			if !x.text(c) {
				return false
			}
		case unicode.IsDigit(r):
			n := strings.IndexFunc(rest, func(r rune) bool { return !isScriptWord(r) && r != '.' })
			if n < 0 {
				n = len(rest)
			}
			x.add('n', rest[:n])
			x.i += n
		case isScriptWord(r):
			n := strings.IndexFunc(rest, func(r rune) bool { return !isScriptWord(r) })
			if n < 0 {
				n = len(rest)
			}
			x.add('i', rest[:n])
			x.i += n
		case c == '/' && (len(x.out) == 0 || !strings.ContainsRune("isnx)]}", rune(x.out[len(x.out)-1].kind))):
			return false // a regular expression
		case strings.HasPrefix(rest, "..."):
			x.add('.', "...")
			x.i += 3
		case r >= utf8.RuneSelf:
			return false
		default:
			switch c {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth < 0 {
				return inText
			}
			x.add(c, string(c))
			x.i++
		}
	}
	return !inText
}

// text reads the text that starts with quote q. One with parts computed is the token x, followed by the tokens of
// each part in parentheses.
func (x *scriptScan) text(q byte) bool {
	at, first, plain := x.i+1, len(x.out), true
	x.add('s', "")
	for x.i++; x.i < len(x.src) && x.src[x.i] != q; x.i++ {
		switch c := x.src[x.i]; {
		case c == '\\':
			plain = false // what the escape stands for is not decoded
			x.i++
			if x.i < len(x.src) && x.src[x.i] == '\n' {
				x.line++
			}
		case c == '\n' && q != '`':
			return false
		case c == '\n':
			x.line++
		case q == '`' && strings.HasPrefix(x.src[x.i:], "${"):
			plain = false
			x.i += 2
			x.add('(', "(")
			if !x.code(true) {
				return false
			}
			x.add(')', ")")
		}
	}
	if x.i >= len(x.src) {
		return false
	}
	if plain {
		x.out[first].text = x.src[at:x.i]
	} else {
		x.out[first].kind = 'x'
	}
	x.i++
	return true
}

func isScriptWord(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// scriptConfig reads the object a configuration module exports.
type scriptConfig struct {
	toks   []scriptToken
	i      int
	consts map[string]int // a top-level constant → the token its value starts at; -1: declared twice
	uses   map[string]int // how often the constant's name stands in the file as neither a field's name nor its declaration
	read   map[string]map[int]bool
	busy   map[string]bool
	known  map[string]literal // the constants read: each is read once, however often it is named
}

// readScriptConfig is the object the module of text src exports (export default, module.exports), and the texts of the
// modules it imports. An open literal: the file does not state it as a constant.
func readScriptConfig(src string) (config literal, imports map[string]bool) {
	toks, ok := scriptTokens(src)
	if !ok {
		return literal{}, nil
	}
	s := &scriptConfig{toks: toks, consts: map[string]int{}, uses: map[string]int{}, read: map[string]map[int]bool{}, busy: map[string]bool{},
		known: map[string]literal{}}
	imports = map[string]bool{}
	depth, export, exports := 0, -1, 0
	for i, t := range toks {
		switch t.kind {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			depth--
		case 's':
			if i > 0 && (s.word(i-1, "import") || s.word(i-1, "from")) || i > 1 && s.is(i-1, '(') && s.word(i-2, "require") {
				imports[t.text] = true
			}
		case 'i':
			switch {
			case t.text == "default" && i > 0 && s.word(i-1, "export"):
				export, exports = i+1, exports+1
			case t.text == "exports":
				exports++
				if depth == 0 && i > 1 && s.is(i-1, '.') && s.word(i-2, "module") && s.is(i+1, '=') && !s.is(i+2, '=') {
					export = i + 2
				}
			case t.text == "const" && depth == 0 && i+1 < len(toks) && toks[i+1].kind == 'i':
				name := toks[i+1].text
				at := s.assigned(i + 2)
				if _, twice := s.consts[name]; twice {
					at = -1
				}
				s.consts[name] = at
			}
		}
	}
	if export < 0 || exports != 1 {
		return literal{}, imports
	}
	for i, t := range toks {
		if _, ok := s.consts[t.text]; !ok || t.kind != 'i' {
			continue
		}
		member := s.is(i-1, '.') && toks[i-1].text == "."
		key := s.is(i+1, ':') && (s.is(i-1, '{') || s.is(i-1, ','))
		if !member && !key && !s.word(i-1, "const") {
			s.uses[t.text]++
		}
	}
	s.i = export
	config = s.value()
	if s.i < len(s.toks) && !s.is(s.i, ';') && s.toks[s.i].line == s.toks[s.i-1].line {
		return literal{}, imports
	}
	for name, at := range s.read {
		if v := s.known[name]; len(at) != s.uses[name] && (v.kind == litObject || v.kind == litList) {
			return literal{}, imports // an object or a list the configuration is made of is used elsewhere: that may change it
		}
	}
	return config, imports
}

func (s *scriptConfig) is(i int, kind byte) bool {
	return i >= 0 && i < len(s.toks) && s.toks[i].kind == kind
}

func (s *scriptConfig) word(i int, text string) bool { return s.is(i, 'i') && s.toks[i].text == text }

// assigned is the token after the = of a declaration whose name ends before token i, past its type; -1 for none.
func (s *scriptConfig) assigned(i int) int {
	depth := 0
	for ; i < len(s.toks); i++ {
		switch s.toks[i].kind {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			depth--
		case ';':
			if depth == 0 {
				return -1
			}
		case '=':
			if depth == 0 {
				if s.is(i+1, '>') || s.is(i+1, '=') {
					return -1
				}
				return i + 1
			}
		}
	}
	return -1
}

// value reads the value at the current token, which ends before a separator or at a line's end. One that goes on in any
// other way (an operator, a call, a member) is open.
func (s *scriptConfig) value() literal {
	if s.i >= len(s.toks) {
		return literal{}
	}
	start, t := s.i, s.toks[s.i]
	v := literal{line: t.line}
	s.i++
	switch {
	case t.kind == 's':
		v.kind, v.text = litText, t.text
	case t.kind == 'n':
		if n, err := strconv.ParseInt(strings.ReplaceAll(t.text, "_", ""), 10, 64); err == nil && (t.text == "0" || t.text[0] != '0') {
			v.kind, v.number = litNumber, n
		}
	case t.kind == '{':
		v = s.object(t.line)
	case t.kind == '[':
		v = s.elements(t.line)
	case t.kind == 'i' && (t.text == "true" || t.text == "false"):
		v.kind, v.yes = litBool, t.text == "true"
	case t.kind == 'i':
		v = s.constant(start)
	}
	if s.word(s.i, "as") || s.word(s.i, "satisfies") { // a type: no part of the value
		s.skip()
		return v
	}
	if s.i < len(s.toks) && !s.is(s.i, ',') && !s.is(s.i, '}') && !s.is(s.i, ']') && !s.is(s.i, ')') && !s.is(s.i, ';') &&
		(s.toks[s.i].line == s.toks[s.i-1].line || s.toks[s.i].kind != 'i') {
		s.i = start
		s.skip()
		return literal{line: t.line}
	}
	return v
}

// skip moves to the separator that ends the value at the current token.
func (s *scriptConfig) skip() {
	for depth := 0; s.i < len(s.toks); s.i++ {
		switch s.toks[s.i].kind {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			if depth == 0 {
				return
			}
			depth--
		case ',', ';':
			if depth == 0 {
				return
			}
		}
	}
}

// constant is the value of the top-level constant token i names.
func (s *scriptConfig) constant(i int) literal {
	name := s.toks[i].text
	at, ok := s.consts[name]
	if !ok || at < 0 || s.busy[name] {
		return literal{line: s.toks[i].line}
	}
	if s.read[name] == nil {
		s.read[name] = map[int]bool{}
	}
	s.read[name][i] = true
	if v, ok := s.known[name]; ok {
		return v
	}
	back := s.i
	s.busy[name], s.i = true, at
	v := s.value()
	s.busy[name], s.i, s.known[name] = false, back, v
	return v
}

// object reads the object whose { was read.
func (s *scriptConfig) object(line uint32) literal {
	v := literal{kind: litObject, line: line, fields: map[string]literal{}}
	for s.i < len(s.toks) && !s.is(s.i, '}') {
		t := s.toks[s.i]
		switch {
		case t.kind == ',':
			s.i++
		case t.kind == '.' && t.text == "...":
			s.i++
			from := s.value()
			if from.kind != litObject || from.rest { // it may state any field, the ones before it too
				v.rest, v.fields = true, map[string]literal{}
			}
			for k, x := range from.fields {
				v.fields[k] = x
			}
		case (t.kind == 'i' || t.kind == 's' || t.kind == 'n') && s.is(s.i+1, ':'):
			s.i += 2
			x := s.value()
			x.line = t.line
			v.fields[t.text] = x
		case t.kind == 'i' && (s.is(s.i+1, ',') || s.is(s.i+1, '}')):
			s.i++
			x := s.constant(s.i - 1)
			x.line = t.line
			v.fields[t.text] = x
		case t.kind == 'i' && s.is(s.i+1, '('): // a method
			v.fields[t.text] = literal{line: t.line}
			s.skip()
		default: // a computed name: it may be any field's
			v.rest, v.fields = true, map[string]literal{}
			s.i++
			s.skip()
		}
	}
	s.i++
	return v
}

// elements reads the list whose [ was read; one with a spread part is open.
func (s *scriptConfig) elements(line uint32) literal {
	v := literal{kind: litList, line: line}
	for s.i < len(s.toks) && !s.is(s.i, ']') {
		switch {
		case s.is(s.i, ','):
			s.i++
		case s.is(s.i, '.'):
			v.kind = litOpen
			s.skip()
		default:
			before := s.i
			v.list = append(v.list, s.value())
			if s.i == before || s.is(s.i, ')') || s.is(s.i, '}') || s.is(s.i, ';') {
				v.kind = litOpen
				s.i++
			}
		}
	}
	s.i++
	return v
}
