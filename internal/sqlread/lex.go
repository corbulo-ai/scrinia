// Package sqlread reads SQL text into the persisted-data facts it states: the collections (tables, views)
// and fields (columns) a statement reads, inserts, updates or deletes, the keys it selects rows by, the values it
// writes, the rows it locks; and the schema a definition statement creates, alters or drops. It is the one SQL
// reader of the index, for every language: a migration file's statements and a statement written in code are read
// by it alike. It names no database: what it reads is the common syntax (PostgreSQL, MySQL, SQLite), and a
// statement it cannot read is a Gap with why — never a statement that touches nothing.
package sqlread

import (
	"strings"
	"unicode/utf8"
)

// tokKind is a token's kind.
type tokKind uint8

const (
	tokEOF    tokKind = iota
	tokWord           // an unquoted name or keyword (Upper holds it upper-cased)
	tokIdent          // a quoted identifier ("x", `x`, [x]): a name, never a keyword
	tokString         // a string constant ('x', E'x', $tag$x$tag$): Text holds it decoded
	tokNumber         // a numeric constant
	tokParam          // a placeholder: $1, ?, ?1, :name, @name, %s, %(name)s
	tokPunct          // an operator or punctuation (Text holds it: "(", "::", "<>", …)
	tokBad            // text the lexer cannot read (an unterminated string or comment)
)

// token is one token of a statement, with its byte span in the text.
type token struct {
	kind       tokKind
	text       string // the name as written (unquoted for an identifier), a string's decoded text, a parameter's spelling, a punctuation
	upper      string // tokWord: the word upper-cased
	start, end int
}

func (t token) is(word string) bool { return t.kind == tokWord && t.upper == word }

func (t token) punct(p string) bool { return t.kind == tokPunct && t.text == p }

// multiPunct are the punctuations of more than one byte, longest first.
var multiPunct = []string{"->>", "::", ":=", "<=", ">=", "<>", "!=", "||", "->", "#>>", "#>", "@>", "<@", "?|", "?&", "=>"}

// lex splits text into tokens, skipping whitespace and comments. An unterminated string, identifier or comment ends
// the tokens with a tokBad: what follows is not known.
func lex(s string) []token {
	var out []token
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-', c == '#' && (i+1 >= len(s) || s[i+1] != '>' && s[i+1] != '{'):
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			depth, j := 1, i+2
			for j < len(s) && depth > 0 {
				switch {
				case strings.HasPrefix(s[j:], "*/"):
					depth--
					j += 2
				case strings.HasPrefix(s[j:], "/*"):
					depth++
					j += 2
				default:
					j++
				}
			}
			if depth > 0 {
				return append(out, token{kind: tokBad, text: "unterminated comment", start: i, end: len(s)})
			}
			i = j
		case c == '\'' || (c == 'E' || c == 'e' || c == 'N' || c == 'n' || c == 'B' || c == 'b' || c == 'X' || c == 'x') && i+1 < len(s) && s[i+1] == '\'':
			start := i
			escapes := c == 'E' || c == 'e'
			if c != '\'' {
				i++
			}
			text, j, ok := quoted(s, i, '\'', escapes)
			if !ok {
				return append(out, token{kind: tokBad, text: "unterminated string", start: start, end: len(s)})
			}
			out = append(out, token{kind: tokString, text: text, start: start, end: j})
			i = j
		case c == '"' || c == '`':
			text, j, ok := quoted(s, i, c, false)
			if !ok {
				return append(out, token{kind: tokBad, text: "unterminated identifier", start: i, end: len(s)})
			}
			out = append(out, token{kind: tokIdent, text: text, start: i, end: j})
			i = j
		case c == '$' && i+1 < len(s) && isDigit(s[i+1]):
			j := i + 1
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			out = append(out, token{kind: tokParam, text: s[i:j], start: i, end: j})
			i = j
		case c == '$':
			// a dollar-quoted string: $$…$$ or $tag$…$tag$
			j := i + 1
			for j < len(s) && isWordByte(s[j]) && !isDigit(s[i+1]) {
				j++
			}
			if j >= len(s) || s[j] != '$' {
				out = append(out, token{kind: tokPunct, text: "$", start: i, end: i + 1})
				i++
				continue
			}
			tag := s[i : j+1]
			end := strings.Index(s[j+1:], tag)
			if end < 0 {
				return append(out, token{kind: tokBad, text: "unterminated dollar-quoted string", start: i, end: len(s)})
			}
			out = append(out, token{kind: tokString, text: s[j+1 : j+1+end], start: i, end: j + 1 + end + len(tag)})
			i = j + 1 + end + len(tag)
		case c == '%' && i+1 < len(s) && s[i+1] == 's':
			// a pyformat placeholder: %s
			out = append(out, token{kind: tokParam, text: "%s", start: i, end: i + 2})
			i += 2
		case c == '%' && i+1 < len(s) && s[i+1] == '(':
			// a named pyformat placeholder: %(name)s
			end := strings.Index(s[i:], ")s")
			if end < 0 {
				out = append(out, token{kind: tokPunct, text: "%", start: i, end: i + 1})
				i++
				continue
			}
			out = append(out, token{kind: tokParam, text: s[i : i+end+2], start: i, end: i + end + 2})
			i += end + 2
		case c == '%' && i+1 < len(s) && s[i+1] == '%':
			out = append(out, token{kind: tokPunct, text: "%", start: i, end: i + 2}) // a % escaped in a pyformat text
			i += 2
		case c == '?':
			j := i + 1
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			if j == i+1 && j < len(s) && (s[j] == '|' || s[j] == '&') {
				out = append(out, token{kind: tokPunct, text: s[i : j+1], start: i, end: j + 1})
				i = j + 1
				continue
			}
			out = append(out, token{kind: tokParam, text: s[i:j], start: i, end: j})
			i = j
		case (c == ':' || c == '@') && i+1 < len(s) && isWordStart(s[i+1]) && (c != ':' || i == 0 || s[i-1] != ':'):
			j := i + 1
			for j < len(s) && isWordByte(s[j]) {
				j++
			}
			out = append(out, token{kind: tokParam, text: s[i:j], start: i, end: j})
			i = j
		case isWordStart(c):
			j := i
			for j < len(s) && (isWordByte(s[j]) || s[j] == '$') {
				j++
			}
			out = append(out, token{kind: tokWord, text: s[i:j], upper: strings.ToUpper(s[i:j]), start: i, end: j})
			i = j
		case isDigit(c) || c == '.' && i+1 < len(s) && isDigit(s[i+1]):
			j := i
			for j < len(s) && (isDigit(s[j]) || s[j] == '.' || s[j] == 'e' || s[j] == 'E' ||
				(s[j] == '+' || s[j] == '-') && j > i && (s[j-1] == 'e' || s[j-1] == 'E')) {
				j++
			}
			out = append(out, token{kind: tokNumber, text: s[i:j], start: i, end: j})
			i = j
		default:
			p := string(c)
			for _, m := range multiPunct {
				if strings.HasPrefix(s[i:], m) {
					p = m
					break
				}
			}
			out = append(out, token{kind: tokPunct, text: p, start: i, end: i + len(p)})
			i += len(p)
		}
	}
	return out
}

// quoted reads a quoted text starting at s[i] == q, a doubled quote standing for one (and, with escapes, a
// backslash escaping the next byte); it returns the decoded text and the offset after the closing quote.
func quoted(s string, i int, q byte, escapes bool) (text string, end int, ok bool) {
	var b strings.Builder
	j := i + 1
	for j < len(s) {
		c := s[j]
		switch {
		case escapes && c == '\\' && j+1 < len(s):
			b.WriteByte(s[j+1])
			j += 2
		case c == q && j+1 < len(s) && s[j+1] == q:
			b.WriteByte(q)
			j += 2
		case c == q:
			return b.String(), j + 1, true
		default:
			b.WriteByte(c)
			j++
		}
	}
	return "", len(s), false
}

// digitBytes, wordStartBytes: the bytes a number, and a name or keyword, start with (any byte of a multi-byte UTF-8
// character also continues a name: utf8.RuneSelf and above).
const (
	digitBytes     = "0123456789"
	wordStartBytes = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

func isDigit(c byte) bool     { return strings.IndexByte(digitBytes, c) >= 0 }
func isWordStart(c byte) bool { return strings.IndexByte(wordStartBytes, c) >= 0 || c >= utf8.RuneSelf }
func isWordByte(c byte) bool  { return isWordStart(c) || isDigit(c) }

// split splits the tokens of a text into statements at each ";" outside parentheses, dropping empty ones.
func split(toks []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range toks {
		switch {
		case t.punct("("):
			depth++
		case t.punct(")"):
			if depth > 0 {
				depth--
			}
		case t.punct(";") && depth == 0:
			if i > start {
				out = append(out, toks[start:i])
			}
			start = i + 1
		}
	}
	if start < len(toks) {
		out = append(out, toks[start:])
	}
	return out
}
