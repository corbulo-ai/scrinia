package typescript

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// nid is a node of a file's syntax: an index into its columns.
type nid int32

// none is no node.
const noNode nid = -1

// Node flags of a syntax.
const (
	nNamed   uint8 = 1 << iota // a named node (not an anonymous token)
	nExtra                     // a comment
	nError                     // an ERROR node
	nMissing                   // a MISSING node
	nHasErr                    // the node is or holds an ERROR or MISSING node
)

// syntax is one file's tree copied out of the parser's C memory into columns (the tree is freed as soon as it is
// copied): every node with its kind, field, byte range, flags and links. Bindings, export entries, declarations
// and (stage 3) bodies all read it, so a file is parsed once per resolve unit run.
type syntax struct {
	g          *treesitter.Grammar
	src        []byte
	lines      []uint32
	dialect    model.DialectID
	kind       []treesitter.Kind
	field      []treesitter.Field
	start, end []uint32
	flags      []uint8
	parent     []nid
	first      []nid // first child (named or not)
	next       []nid // next sibling
}

// parseSyntax parses content with the dialect's grammar and copies its tree.
func (l *Language) parseSyntax(ctx context.Context, d model.DialectID, content []byte) (s *syntax, err error) {
	g := l.grammars.of(d)
	tr, err := treesitter.Parse(ctx, g, content)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	s = &syntax{g: g, src: tr.Source(), lines: lang.LineStarts(content), dialect: d}
	c := tr.Walk(tr.Root())
	defer c.Close()
	var stack []nid // the open ancestors
	var last []nid  // per node: its last child so far
	for {
		n := c.Node()
		id := nid(len(s.kind))
		par := noNode
		if len(stack) > 0 {
			par = stack[len(stack)-1]
		}
		var fl uint8
		for _, b := range []struct {
			on bool
			f  uint8
		}{{n.IsNamed(), nNamed}, {n.IsExtra(), nExtra}, {n.IsError(), nError}, {n.IsMissing(), nMissing}, {n.HasError(), nHasErr}} {
			if b.on {
				fl |= b.f
			}
		}
		s.kind, s.field, s.start, s.end = append(s.kind, n.Kind()), append(s.field, c.Field()), append(s.start, n.Start()), append(s.end, n.End())
		s.flags, s.parent, s.first, s.next = append(s.flags, fl), append(s.parent, par), append(s.first, noNode), append(s.next, noNode)
		last = append(last, noNode)
		if par != noNode {
			if prev := last[par]; prev != noNode {
				s.next[prev] = id
			} else {
				s.first[par] = id
			}
			last[par] = id
		}
		if c.FirstChild() {
			stack = append(stack, id)
			continue
		}
		for !c.NextSibling() {
			if !c.Parent() {
				return s, nil
			}
			stack = stack[:len(stack)-1]
		}
	}
}

// root is the program node.
func (s *syntax) root() nid { return 0 }

// k is a node's kind name ("ERROR" for an error node, the token's text for an anonymous token).
func (s *syntax) k(n nid) string {
	if n == noNode {
		return ""
	}
	return s.g.KindName(s.kind[n])
}

// text is a node's source ("" for none).
func (s *syntax) text(n nid) string {
	if n == noNode {
		return ""
	}
	return string(s.src[s.start[n]:s.end[n]])
}

// children are n's children that are neither anonymous tokens nor comments.
func (s *syntax) children(n nid) []nid {
	if n == noNode {
		return nil
	}
	var out []nid
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.flags[c]&(nNamed|nExtra) == nNamed {
			out = append(out, c)
		}
	}
	return out
}

// fieldName is a node's field in its parent ("" for none).
func (s *syntax) fieldName(n nid) string {
	if s.field[n] == 0 {
		return ""
	}
	return s.g.FieldName(s.field[n])
}

// child is n's first child in field name.
func (s *syntax) child(n nid, name string) nid {
	if n == noNode {
		return noNode
	}
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.field[c] != 0 && s.g.FieldName(s.field[c]) == name {
			return c
		}
	}
	return noNode
}

// all is every child of n in field name, in order.
func (s *syntax) all(n nid, name string) []nid {
	var out []nid
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.field[c] != 0 && s.g.FieldName(s.field[c]) == name {
			out = append(out, c)
		}
	}
	return out
}

// token reports an anonymous child token of n with the given text.
func (s *syntax) token(n nid, text string) bool {
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.flags[c]&nNamed == 0 && s.text(c) == text {
			return true
		}
	}
	return false
}

// globalBlock reports a block that is global { … } inside a declare module body. The vendored typescript grammar
// reads that form as the lone identifier global (an ERROR, or an expression statement missing its semicolon), then
// the block (a grammar defect on the lead's list): exactly that pair is recognised, the
// recovered statement stays a recorded syntax gap.
func (s *syntax) globalBlock(n nid) bool {
	p := s.parent[n]
	if p == noNode {
		return false
	}
	prev := noNode
	for c := s.first[p]; c != noNode && c != n; c = s.next[c] {
		prev = c
	}
	return prev != noNode && (s.k(prev) == "ERROR" || s.k(prev) == "expression_statement") && s.text(prev) == "global"
}

// tokenBefore reports an anonymous token text among n's children before its first child in field name: a
// modifier of a member ("static", "async", "get", "*").
func (s *syntax) tokenBefore(n nid, text, name string) bool {
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.field[c] != 0 && s.g.FieldName(s.field[c]) == name {
			return false
		}
		if s.flags[c]&nNamed == 0 && s.text(c) == text {
			return true
		}
	}
	return false
}

// firstOfKind is n's first named child of kind k.
func (s *syntax) firstOfKind(n nid, k string) nid {
	for _, c := range s.children(n) {
		if s.k(c) == k {
			return c
		}
	}
	return noNode
}

// site is a node's file-relative anchor.
func (s *syntax) site(n nid) model.Site { return model.Site{Start: s.start[n], End: s.end[n]} }

// pos is the 1-based line and byte column of offset off.
func (s *syntax) pos(off uint32) (line, col uint32) {
	i := sort.Search(len(s.lines), func(i int) bool { return s.lines[i] > off })
	return uint32(i), off - s.lines[i-1] + 1
}

// at prints the line:column of a node.
func (s *syntax) at(n nid) string {
	l, c := s.pos(s.start[n])
	return fmt.Sprintf("%d:%d", l, c)
}

// str is the value of a string or substitution-free template literal node, with escapes decoded.
func (s *syntax) str(n nid) (string, bool) {
	switch s.k(n) {
	case "string", "template_string":
	default:
		return "", false
	}
	for _, c := range s.children(n) {
		if s.k(c) == "template_substitution" {
			return "", false
		}
	}
	t := s.text(n)
	if len(t) < 2 {
		return "", false
	}
	return unescape(t[1 : len(t)-1]), true
}

// unwrap skips parentheses and type-only wrappers around an expression (x as T, x!, <T>x, x satisfies T).
func (s *syntax) unwrap(n nid) nid {
	for n != noNode {
		switch s.k(n) {
		case "parenthesized_expression", "as_expression", "non_null_expression", "satisfies_expression", "type_assertion":
			ch := s.children(n)
			if len(ch) == 0 {
				return n
			}
			if s.k(n) == "type_assertion" {
				n = ch[len(ch)-1]
			} else {
				n = ch[0]
			}
		default:
			return n
		}
	}
	return n
}
