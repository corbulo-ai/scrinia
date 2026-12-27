package rust

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// cond is a presence condition (Reference, "Conditional compilation"): an option (`test`, `unix`) or a key-value
// option (`feature = "x"`) is an atom; all, any and not combine them. all() always holds; any() never does.
type cond struct {
	op   model.CondOp
	atom string  // for CondAtom: `name` or `name="value"`
	kids []*cond // for CondAnd, CondOr, CondNot
}

// never is any(): a predicate that never holds (not true).
func never() *cond { return &cond{op: model.CondNot, kids: []*cond{{op: model.CondTrue}}} }

// and conjoins conditions, dropping absent ones and flattening nested conjunctions; nil when none is left.
func and(cs ...*cond) *cond {
	var kids []*cond
	for _, c := range cs {
		switch {
		case c == nil:
		case c.op == model.CondAnd:
			kids = append(kids, c.kids...)
		default:
			kids = append(kids, c)
		}
	}
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return kids[0]
	}
	return &cond{op: model.CondAnd, kids: kids}
}

// String is the condition in Rust's cfg syntax (it parses back with parseCond).
func (c *cond) String() string {
	if c == nil {
		return ""
	}
	switch c.op {
	case model.CondAtom:
		return c.atom
	case model.CondTrue:
		return "all()"
	case model.CondNot:
		if c.kids[0].op == model.CondTrue {
			return "any()"
		}
		return "not(" + c.kids[0].String() + ")"
	case model.CondAnd, model.CondOr:
		parts := make([]string, len(c.kids))
		for i, k := range c.kids {
			parts[i] = k.String()
		}
		name := "all"
		if c.op == model.CondOr {
			name = "any"
		}
		return name + "(" + strings.Join(parts, ", ") + ")"
	case model.CondInvalid:
	}
	return ""
}

// requires reports whether the condition holds only when atom holds: it is the atom, or a conjunction with the atom
// among its terms.
func (c *cond) requires(atom string) bool {
	if c == nil {
		return false
	}
	switch c.op {
	case model.CondAtom:
		return c.atom == atom
	case model.CondAnd:
		for _, k := range c.kids {
			if k.requires(atom) {
				return true
			}
		}
	case model.CondInvalid, model.CondTrue, model.CondNot, model.CondOr:
	}
	return false
}

// unreadCond is a cfg attribute this stage cannot decompose, kept whole: the atom cfg_unread="<attribute text>"
// holds exactly when the attribute's predicate does (it parses back as one key-value atom).
func unreadCond(text string) *cond {
	return &cond{op: model.CondAtom, atom: "cfg_unread=" + strconv.Quote(text)}
}

// condText parses a stored condition ("" is none).
func condText(s string) (*cond, error) {
	if s == "" {
		return nil, nil
	}
	return parseCond(s)
}

// token is one token of an attribute's arguments.
type token struct {
	kind byte   // 'i' identifier or path, 's' string, or the punctuation character itself
	text string // the identifier or path, or the decoded string
}

// tokenize splits an attribute's argument text into identifiers (paths joined by ::), strings and punctuation.
// Text it cannot read (a raw string, a character literal) is an error: the caller keeps the text whole.
func tokenize(s string) ([]token, error) {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case strings.HasPrefix(s[i:], "//"): // a comment is whitespace (Reference "Comments")
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case strings.HasPrefix(s[i:], "/*"): // block comments nest
			depth := 0
			for i < len(s) {
				switch {
				case strings.HasPrefix(s[i:], "/*"):
					depth, i = depth+1, i+2
				case strings.HasPrefix(s[i:], "*/"):
					depth, i = depth-1, i+2
				default:
					i++
				}
				if depth == 0 {
					break
				}
			}
			if depth != 0 {
				return nil, fmt.Errorf("unterminated block comment in %q", s)
			}
		case c == '(' || c == ')' || c == ',' || c == '=' || c == '[' || c == ']':
			out = append(out, token{kind: c})
			i++
		case c == '"':
			j := i + 1
			for j < len(s) && s[j] != '"' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) {
				return nil, fmt.Errorf("unterminated string in %q", s)
			}
			v, err := unquoteRust(s[i : j+1])
			if err != nil {
				return nil, fmt.Errorf("string %s: %w", s[i:j+1], err)
			}
			out = append(out, token{kind: 's', text: v})
			i = j + 1
		case isIdentByte(c) || c == ':':
			j := i
			for j < len(s) && (isIdentByte(s[j]) || s[j] == ':') {
				j++
			}
			out = append(out, token{kind: 'i', text: s[i:j]})
			i = j
		default:
			return nil, fmt.Errorf("unexpected %q in %q", c, s)
		}
	}
	return out, nil
}

// isIdentByte reports a byte of an identifier: an ASCII letter, digit, _ or $ (a metavariable), or any byte of a
// multi-byte character (non-ASCII identifiers).
func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= utf8.RuneSelf || unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c))
}

// parseCond parses a cfg predicate's text (the text between a cfg attribute's parentheses, or a stored condition).
func parseCond(s string) (*cond, error) {
	toks, err := tokenize(s)
	if err != nil {
		return nil, err
	}
	p := &condParser{toks: toks}
	c, err := p.pred()
	if err != nil {
		return nil, err
	}
	if p.i != len(toks) {
		return nil, fmt.Errorf("trailing tokens after the predicate in %q", s)
	}
	return c, nil
}

// condParser parses cfg predicates over tokens.
type condParser struct {
	toks []token
	i    int
}

func (p *condParser) peek() (token, bool) {
	if p.i < len(p.toks) {
		return p.toks[p.i], true
	}
	return token{}, false
}

func (p *condParser) expect(kind byte) (token, error) {
	t, ok := p.peek()
	if !ok || t.kind != kind {
		return t, fmt.Errorf("expected %q at token %d", kind, p.i)
	}
	p.i++
	return t, nil
}

// pred reads one predicate: an option, a key-value option, or all/any/not of predicates.
func (p *condParser) pred() (*cond, error) {
	name, err := p.expect('i')
	if err != nil {
		return nil, err
	}
	t, ok := p.peek()
	switch {
	case ok && t.kind == '=':
		p.i++
		v, err := p.expect('s')
		if err != nil {
			return nil, err
		}
		return &cond{op: model.CondAtom, atom: name.text + "=" + strconv.Quote(v.text)}, nil
	case ok && t.kind == '(':
		p.i++
		kids, err := p.list()
		if err != nil {
			return nil, err
		}
		switch name.text {
		case "all":
			if len(kids) == 0 {
				return &cond{op: model.CondTrue}, nil
			}
			return and(kids...), nil
		case "any":
			if len(kids) == 0 {
				return never(), nil
			}
			if len(kids) == 1 {
				return kids[0], nil
			}
			return &cond{op: model.CondOr, kids: kids}, nil
		case "not":
			if len(kids) != 1 {
				return nil, fmt.Errorf("not() takes one predicate, has %d", len(kids))
			}
			return &cond{op: model.CondNot, kids: kids}, nil
		}
		return nil, fmt.Errorf("unknown cfg predicate %s(...)", name.text)
	}
	return &cond{op: model.CondAtom, atom: name.text}, nil
}

// list reads predicates separated by commas up to the closing parenthesis (a trailing comma allowed).
func (p *condParser) list() ([]*cond, error) {
	var out []*cond
	for {
		if t, ok := p.peek(); ok && t.kind == ')' {
			p.i++
			return out, nil
		}
		c, err := p.pred()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
		t, ok := p.peek()
		switch {
		case ok && t.kind == ',':
			p.i++
		case ok && t.kind == ')':
		default:
			return nil, fmt.Errorf("expected , or ) at token %d", p.i)
		}
	}
}

// cfgTarget is a compilation target whose presence conditions are evaluated (the shape generator's): the atoms that
// hold — options (unix) and key-value options (target_os="linux", feature="std"). A nil target holds every
// condition (indexing keeps every variant with its condition).
type cfgTarget struct {
	atoms map[string]bool
}

// holds evaluates c for the target: an atom holds when the target lists it; all, any and not combine.
func (tg *cfgTarget) holds(c *cond) bool {
	if tg == nil || c == nil {
		return true
	}
	switch c.op {
	case model.CondAtom:
		return tg.atoms[strings.ReplaceAll(c.atom, " ", "")]
	case model.CondTrue:
		return true
	case model.CondNot:
		return !tg.holds(c.kids[0])
	case model.CondAnd:
		for _, k := range c.kids {
			if !tg.holds(k) {
				return false
			}
		}
		return true
	case model.CondOr:
		for _, k := range c.kids {
			if tg.holds(k) {
				return true
			}
		}
		return false
	case model.CondInvalid:
	}
	return false
}
