package rust

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Token trees for macro_rules! expansion (the Reference, "Tokens" and "Macros By Example"): a lexer from source text
// to token trees, each token carrying the span of the text it came from (offsets in the text it was lexed from).

// tokKind is a token's lexical class.
type tokKind uint8

const (
	tkIdent    tokKind = iota + 1 // an identifier or keyword (raw: r#name), and `_`
	tkLifetime                    // 'a
	tkLiteral                     // a string, byte string, char, byte or number literal (with its suffix)
	tkPunct                       // a punctuation token (the longest the Reference lists)
	tkGroup                       // a delimited group: ( ), [ ], { }
)

// tt is one token tree: a token, or a group with its delimiter and contents.
type tt struct {
	kind       tokKind
	text       string // a token's text; a group's opening delimiter
	start, end uint32 // the span in the lexed text (a group: from its opening to its closing delimiter)
	kids       []tt   // a group's contents
	// ctx is the hygiene context of an identifier or literal (a format string captures names in its own context)
	// produced by a transcription from the macro's own tokens (0: the caller's or source); org is the span the token stands for in the file (the caller's text, or the invocation).
	ctx      uint32
	org      span
	expanded bool // the token is the macro's, not the caller's: its span is the invocation's
}

// span is a byte range of a file.
type span struct{ start, end uint32 }

// closer is a group delimiter's closing character.
func closer(open string) string {
	switch open {
	case "(":
		return ")"
	case "[":
		return "]"
	}
	return "}"
}

// puncts are the punctuation tokens, longest first (the Reference, "Punctuation").
var puncts = []string{"<<=", ">>=", "...", "..=", "::", "->", "=>", "==", "!=", "<=", ">=", "&&", "||", "+=", "-=", "*=",
	"/=", "%=", "^=", "&=", "|=", "<<", ">>", "..", "<-",
	"+", "-", "*", "/", "%", "^", "!", "&", "|", "=", "<", ">", "@", ".", ",", ";", ":", "#", "$", "?", "~"}

// lexTrees lexes text src[from:to] into token trees; offsets are src's. A doc comment becomes the attribute it
// stands for (`#[doc = "…"]`, inner `#![doc = "…"]`), as rustc's token trees carry it.
func lexTrees(src []byte, from, to uint32) ([]tt, error) {
	l := &lexer{src: src, i: from, end: to}
	out, err := l.trees("")
	if err != nil {
		return nil, err
	}
	return out, nil
}

type lexer struct {
	src    []byte
	i, end uint32
}

// trees reads token trees until the closing delimiter want ("" for the end of the text).
func (l *lexer) trees(want string) ([]tt, error) {
	var out []tt
	for {
		if err := l.skip(); err != nil {
			return nil, err
		}
		if l.i >= l.end {
			if want != "" {
				return nil, fmt.Errorf("unclosed %q group", want)
			}
			return out, nil
		}
		c := l.src[l.i]
		switch c {
		case ')', ']', '}':
			if string(c) != want {
				return nil, fmt.Errorf("unexpected %q at %d", c, l.i)
			}
			return out, nil
		case '(', '[', '{':
			start := l.i
			l.i++
			kids, err := l.trees(closer(string(c)))
			if err != nil {
				return nil, err
			}
			l.i++
			out = append(out, tt{kind: tkGroup, text: string(c), start: start, end: l.i, kids: kids})
			continue
		}
		if doc, inner, ok := l.docComment(); ok {
			out = append(out, doc...)
			_ = inner
			continue
		}
		t, err := l.token()
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
}

// skip passes whitespace and (non-doc) comments.
func (l *lexer) skip() error {
	for l.i < l.end {
		c := l.src[l.i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			l.i++
		case l.has("//") && !l.isDoc():
			for l.i < l.end && l.src[l.i] != '\n' {
				l.i++
			}
		case l.has("/*") && !l.isDoc():
			depth := 0
			for l.i < l.end {
				switch {
				case l.has("/*"):
					depth, l.i = depth+1, l.i+2
				case l.has("*/"):
					depth, l.i = depth-1, l.i+2
				default:
					l.i++
				}
				if depth == 0 {
					break
				}
			}
			if depth != 0 {
				return fmt.Errorf("unterminated block comment")
			}
		default:
			if r, n := utf8.DecodeRune(l.src[l.i:l.end]); unicode.IsSpace(r) {
				l.i += uint32(n)
				continue
			}
			return nil
		}
	}
	return nil
}

func (l *lexer) has(s string) bool {
	return l.i+uint32(len(s)) <= l.end && string(l.src[l.i:l.i+uint32(len(s))]) == s
}

// isDoc reports a doc comment at the cursor: `///` (not `////`), `//!`, `/**` (not `/***` or `/**/`), `/*!`.
func (l *lexer) isDoc() bool {
	switch {
	case l.has("////"):
		return false
	case l.has("///"), l.has("//!"):
		return true
	case l.has("/**/"), l.has("/***"):
		return false
	case l.has("/**"), l.has("/*!"):
		return true
	}
	return false
}

// docComment reads a doc comment as its attribute's tokens.
func (l *lexer) docComment() ([]tt, bool, bool) {
	if !l.isDoc() {
		return nil, false, false
	}
	start := l.i
	inner := l.src[l.i+2] == '!'
	var text string
	if l.src[l.i+1] == '/' {
		j := l.i
		for j < l.end && l.src[j] != '\n' {
			j++
		}
		text = string(l.src[l.i+3 : j])
		l.i = j
	} else {
		j := strings.Index(string(l.src[l.i+3:l.end]), "*/")
		if j < 0 {
			l.i = l.end
			text = string(l.src[start+3 : l.end])
		} else {
			text = string(l.src[l.i+3 : l.i+3+uint32(j)])
			l.i += 3 + uint32(j) + 2
		}
	}
	sp := func(k tokKind, s string) tt { return tt{kind: k, text: s, start: start, end: l.i} }
	out := []tt{sp(tkPunct, "#")}
	if inner {
		out = append(out, sp(tkPunct, "!"))
	}
	g := sp(tkGroup, "[")
	g.kids = []tt{sp(tkIdent, "doc"), sp(tkPunct, "="), sp(tkLiteral, strconv.Quote(text))}
	return append(out, g), inner, true
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentCont(r rune) bool  { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// token reads one non-group token.
func (l *lexer) token() (tt, error) {
	start := l.i
	tok := func(k tokKind) tt { return tt{kind: k, text: string(l.src[start:l.i]), start: start, end: l.i} }
	r, n := utf8.DecodeRune(l.src[l.i:l.end])
	switch {
	case (r == 'r' || r == 'b' || r == 'c') && l.rawOrPrefixed():
		return tok(tkLiteral), nil
	case r == 'r' && l.has("r#") && l.i+2 < l.end && isIdentStartByte(l.src[l.i+2]):
		l.i += 2
		l.ident()
		return tok(tkIdent), nil
	case isIdentStart(r):
		l.i += uint32(n)
		l.ident()
		return tok(tkIdent), nil
	case r < utf8.RuneSelf && isDigitByte(byte(r)):
		l.number()
		return tok(tkLiteral), nil
	case r == '"':
		if err := l.quoted('"'); err != nil {
			return tt{}, err
		}
		l.suffix()
		return tok(tkLiteral), nil
	case r == '\'':
		return l.quote()
	}
	for _, p := range puncts {
		if l.has(p) {
			l.i += uint32(len(p))
			return tok(tkPunct), nil
		}
	}
	return tt{}, fmt.Errorf("unexpected %q at %d", r, l.i)
}

func isIdentStartByte(c byte) bool {
	return c == '_' || c >= utf8.RuneSelf || unicode.IsLetter(rune(c))
}

// The ASCII digit classes of number literals (the Reference, "Integer literals").
const (
	decDigits = "0123456789"
	hexDigits = "0123456789abcdefABCDEF"
)

func isDigitByte(c byte) bool { return strings.IndexByte(decDigits, c) >= 0 }

func (l *lexer) ident() {
	for l.i < l.end {
		r, n := utf8.DecodeRune(l.src[l.i:l.end])
		if !isIdentCont(r) {
			return
		}
		l.i += uint32(n)
	}
}

// rawOrPrefixed reads a prefixed literal (b"…", b'…', br"…", r"…", r#"…"#, c"…", cr"…") when one starts here.
func (l *lexer) rawOrPrefixed() bool {
	j := l.i
	for _, p := range []string{"br", "cr", "b", "c", "r"} {
		if !l.has(p) {
			continue
		}
		k := j + uint32(len(p))
		raw := strings.HasSuffix(p, "r")
		if raw {
			h := k
			for h < l.end && l.src[h] == '#' {
				h++
			}
			if h >= l.end || l.src[h] != '"' {
				continue
			}
			hashes := h - k
			closeSeq := "\"" + strings.Repeat("#", int(hashes))
			idx := strings.Index(string(l.src[h+1:l.end]), closeSeq)
			if idx < 0 {
				continue
			}
			l.i = h + 1 + uint32(idx) + uint32(len(closeSeq))
			l.suffix()
			return true
		}
		if k < l.end && (l.src[k] == '"' || p == "b" && l.src[k] == '\'') {
			l.i = k
			if err := l.quoted(l.src[k]); err != nil {
				l.i = j
				return false
			}
			l.suffix()
			return true
		}
	}
	return false
}

// quoted reads a quoted literal body from its opening quote q.
func (l *lexer) quoted(q byte) error {
	l.i++
	for l.i < l.end {
		switch l.src[l.i] {
		case '\\':
			l.i += 2
			continue
		case q:
			l.i++
			return nil
		}
		l.i++
	}
	return fmt.Errorf("unterminated literal")
}

// quote reads a lifetime ('a) or a char literal ('a', '\n').
func (l *lexer) quote() (tt, error) {
	start := l.i
	if l.i+1 < l.end && l.src[l.i+1] != '\\' {
		r, n := utf8.DecodeRune(l.src[l.i+1 : l.end])
		after := l.i + 1 + uint32(n)
		if isIdentStart(r) && (after >= l.end || l.src[after] != '\'') {
			l.i++
			l.ident()
			return tt{kind: tkLifetime, text: string(l.src[start:l.i]), start: start, end: l.i}, nil
		}
	}
	if err := l.quoted('\''); err != nil {
		return tt{}, err
	}
	l.suffix()
	return tt{kind: tkLiteral, text: string(l.src[start:l.i]), start: start, end: l.i}, nil
}

// number reads an integer or float literal with its suffix.
func (l *lexer) number() {
	if l.has("0x") || l.has("0o") || l.has("0b") {
		l.i += 2
		for l.i < l.end && (isHexOrUnderscore(l.src[l.i])) {
			l.i++
		}
		l.suffix()
		return
	}
	digits := func() {
		for l.i < l.end && (isDigitByte(l.src[l.i]) || l.src[l.i] == '_') {
			l.i++
		}
	}
	digits()
	if l.i+1 < l.end && l.src[l.i] == '.' && l.src[l.i+1] != '.' && !isIdentStartByte(l.src[l.i+1]) {
		l.i++
		digits()
	} else if l.i+1 == l.end && l.src[l.i] == '.' {
		l.i++
	}
	if l.i < l.end && (l.src[l.i] == 'e' || l.src[l.i] == 'E') {
		j := l.i + 1
		if j < l.end && (l.src[j] == '+' || l.src[j] == '-') {
			j++
		}
		if j < l.end && isDigitByte(l.src[j]) {
			l.i = j
			digits()
		}
	}
	l.suffix()
}

func isHexOrUnderscore(c byte) bool {
	return c == '_' || strings.IndexByte(hexDigits, c) >= 0
}

// suffix reads a literal's suffix (an identifier directly after it).
func (l *lexer) suffix() {
	if l.i < l.end {
		if r, _ := utf8.DecodeRune(l.src[l.i:l.end]); isIdentStart(r) {
			l.ident()
		}
	}
}
