package ruby

import (
	"regexp"
	"slices"
	"strings"
)

// value is what an expression of a framework's language is where its parts are written in the program: a text (a string
// or a symbol), a list, or a hash (keys and vals by index). known is false for any other.
type value struct {
	known      bool
	text       string
	list       []value
	isList     bool
	keys, vals []value
	// n is the expression where the value isn't known: a lambda may be passed on
	n   *Node
	lex *lexScope
	cls *ns // the class or module it is
	// is is a truth value, where truth is set
	truth, is bool
}

func text(s string) value { return value{known: true, text: s} }

// str is v's text (false: it is no text the program writes).
func (v value) str() (string, bool) { return v.text, v.known && !v.isList && v.keys == nil }

// texts are the texts v is: of a list, its elements' (false: one is not known).
func (v value) texts() ([]string, bool) {
	if s, ok := v.str(); ok {
		return []string{s}, true
	}
	if !v.isList {
		return nil, false
	}
	var out []string
	for _, e := range v.list {
		s, ok := e.str()
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// scope is where an expression of a framework's language is read: its constants' scope and what its locals hold.
type scope struct {
	lex *lexScope
	env map[string]value
	on  *ns // the class whose body or class method it stands in (nil: none)
}

// with is s with local name holding v.
func (s scope) with(name string, v value) scope {
	env := map[string]value{name: v}
	for k, o := range s.env {
		if k != name {
			env[k] = o
		}
	}
	return scope{lex: s.lex, env: env, on: s.on}
}

// eval is what expression n is in s, by the methods that make a name of a name.
func (u *unit) eval(n *Node, s scope) value { return u.evalAt(n, s, 0) }

// evalDepth ends a constant defined by itself.
const evalDepth = 20

func (u *unit) evalAt(n *Node, s scope, depth int) value {
	if n == nil || depth > evalDepth || n.Lossy {
		return value{}
	}
	unknown := value{n: n, lex: s.lex}
	eval := func(m *Node) value { return u.evalAt(m, s, depth+1) }
	switch n.T {
	case "StringNode", "SymbolNode":
		return text(n.Str("unescaped"))
	case "InterpolatedStringNode", "InterpolatedSymbolNode":
		var b strings.Builder
		for _, p := range n.L("parts") {
			if p.T == "EmbeddedStatementsNode" {
				st := statements(p.N("statements"))
				if len(st) != 1 {
					return unknown
				}
				p = st[0]
			}
			t, ok := eval(p).str()
			if !ok {
				return unknown
			}
			b.WriteString(t)
		}
		return text(b.String())
	case "ParenthesesNode":
		if st := statements(n.N("body")); len(st) == 1 {
			return eval(st[0])
		}
	case "ArrayNode":
		v := value{known: true, isList: true}
		for _, e := range n.L("elements") {
			if e.T == "SplatNode" {
				in := eval(e.N("expression"))
				if !in.isList {
					return unknown
				}
				v.list = append(v.list, in.list...)
				continue
			}
			v.list = append(v.list, eval(e)) // an element not known is one all the same
		}
		return v
	case "HashNode":
		v := value{known: true, keys: []value{}}
		for _, e := range n.L("elements") {
			if e.T != "AssocNode" {
				return unknown
			}
			v.keys, v.vals = append(v.keys, eval(e.N("key"))), append(v.vals, eval(e.N("value")))
		}
		return v
	case "LocalVariableReadNode":
		if v, ok := s.env[n.Str("name")]; ok {
			return v
		}
	case "InstanceVariableReadNode":
		if u.mapper == nil {
			return unknown
		}
		v, ok := u.mapper[n.Str("name")]
		if !ok { // nil, until it is set
			return value{truth: true, n: n}
		}
		return v
	case "ConstantReadNode", "ConstantPathNode":
		t := u.resolve(s.lex, n)
		if t.ns != nil {
			return value{cls: t.ns}
		}
		if t.c != nil && !t.c.many {
			return u.evalAt(t.c.val, scope{lex: t.c.lex}, depth+1)
		}
	case "IfNode": // c ? a : b
		c := eval(n.N("predicate"))
		if !c.truth {
			return unknown
		}
		b := n.N("statements")
		if !c.is {
			if b = n.N("subsequent"); b != nil && b.T == "ElseNode" {
				b = b.N("statements")
			}
		}
		if st := statements(b); len(st) == 1 {
			return eval(st[0])
		}
	case "TrueNode", "FalseNode":
		return value{truth: true, is: n.T == "TrueNode", n: n}
	case "CallNode":
		r := n.N("receiver")
		args := callArgs(n)
		if r == nil && n.Str("name") == "Array" && len(args) == 1 {
			v := eval(args[0])
			if _, ok := v.str(); ok {
				return value{known: true, isList: true, list: []value{v}}
			} else if v.isList {
				return v
			}
			return unknown
		}
		if r == nil || r.T == "SelfNode" {
			if s.on != nil && len(args) == 0 {
				if n.Str("name") == "name" && s.on.meta.methods["name"] == nil {
					return text(s.on.qn)
				}
				return u.returned(s.on, n, depth, unknown)
			}
			return unknown
		}
		v := eval(r)
		if b := n.N("block"); n.Str("name") == "map" && v.isList && b != nil && b.T == "BlockArgumentNode" {
			if e := b.N("expression"); e != nil && (literalName(e) == "to_sym" || literalName(e) == "to_s") { // the same names
				return v
			}
			return unknown
		}
		if v.cls != nil && len(args) == 0 {
			if name := n.Str("name"); name == "to_s" || name == "name" {
				return text(v.cls.qn)
			} else if name == "graphql_name" {
				return text(u.graphqlName(v.cls))
			}
			return u.returned(v.cls, n, depth, unknown)
		}
		switch name := n.Str("name"); {
		case len(args) == 1 && v.keys != nil && (name == "[]" || name == "fetch"):
			k, ok := eval(args[0]).str()
			for i := len(v.keys) - 1; ok && i >= 0; i-- { // the last of two equal keys holds
				o, known := v.keys[i].str()
				if !known {
					break
				}
				if o == k {
					return v.vals[i]
				}
			}
		case len(args) == 1 && truths[name] != nil:
			a, ok := v.str()
			if b, ok2 := eval(args[0]).str(); ok && ok2 {
				return value{truth: true, is: truths[name](a, b)}
			}
		case name == "freeze" && len(args) == 0:
			return v
		case name == "keys" && len(args) == 0 && v.keys != nil:
			return value{known: true, isList: true, list: v.keys}
		case name == "values" && len(args) == 0 && v.keys != nil:
			return value{known: true, isList: true, list: v.vals}
		case name == "-" && len(args) == 1 && v.isList:
			out, ok := eval(args[0]).texts()
			if _, all := v.texts(); !ok || !all {
				return unknown
			}
			left := value{known: true, isList: true}
			for _, e := range v.list {
				if !slices.Contains(out, e.text) {
					left.list = append(left.list, e)
				}
			}
			return left
		case name == "+" && len(args) == 1:
			o := eval(args[0])
			if v.isList && o.isList {
				return value{known: true, isList: true, list: append(append([]value{}, v.list...), o.list...)}
			}
			a, ok := v.str()
			if b, ok2 := o.str(); ok && ok2 {
				return text(a + b)
			}
		case len(args) == 0:
			if t, ok := v.str(); ok {
				switch name {
				case "pluralize":
					return text(u.plural(t))
				case "singularize":
					return text(u.singular(t))
				case "camelize":
					return text(u.camelize(t))
				case "underscore":
					return text(u.underscore(t))
				}
				if f := naming[name]; f != nil {
					return text(f(t))
				}
			}
		}
	}
	return unknown
}

// returned is what class method n calls on class c gives, where its body is one expression of values the program writes.
func (u *unit) returned(c *ns, n *Node, depth int, unknown value) value {
	m := u.lookup(c.meta, n.Str("name"), 0, true).m
	if m == nil || m.kind != mDef || n.N("block") != nil {
		return unknown
	}
	b := statements(m.node.N("body"))
	if len(b) != 1 {
		return unknown
	}
	return u.evalAt(b[0], scope{lex: m.lex, on: c}, depth+1)
}

// underscore is the name of a file or a table that constant path s is (ActiveSupport::Inflector#underscore).
func underscore(s string) string {
	s = strings.ReplaceAll(s, "::", "/")
	s = wordEnd.ReplaceAllString(acronymEnd.ReplaceAllString(s, "${1}_${2}"), "${1}_${2}")
	return strings.ToLower(strings.ReplaceAll(s, "-", "_"))
}

var acronymEnd, wordEnd = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`), regexp.MustCompile(`([a-z\d])([A-Z])`)

// truths are the methods of a text that ask about another.
var truths = map[string]func(a, b string) bool{"==": func(a, b string) bool { return a == b }, "end_with?": strings.HasSuffix,
	"start_with?": strings.HasPrefix, "include?": strings.Contains}

// naming are the methods of a string or a symbol that make a name of a name, but those that ask the program's inflections.
var naming = map[string]func(string) string{
	"to_s": func(s string) string { return s }, "to_sym": func(s string) string { return s }, "to_str": func(s string) string { return s },
	"downcase": strings.ToLower, "upcase": strings.ToUpper,
	"demodulize": func(s string) string { return s[strings.LastIndex(s, ":")+1:] }, "capitalize": func(s string) string {
		if s == "" {
			return s
		}
		return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
	},
	"dasherize": func(s string) string { return strings.ReplaceAll(s, "_", "-") },
}
