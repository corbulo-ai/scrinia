package ruby

import (
	"slices"
	"strings"
)

// GraphQL Ruby (graphql 2.x, lib/graphql/schema/member/has_fields.rb, field.rb, resolver.rb). In the body of a type, field
// names what a query may ask for: with mutation, resolver or subscription, an object of that class answers, whose ready?
// and authorized? are asked before resolve is called (Resolver#resolve_with_support); else the type's own method of the
// field's name does. A query comes from outside, so each of these is a way in.

const (
	graphqlRegister = "register_field" // the name given here to what field does with what answers
	graphqlMember   = "GraphQL::Schema::Member"
	graphqlArgument = "argument_given" // the value of an argument of a field, from the query
)

var graphqlTypes = []string{"GraphQL::Schema::Object", "GraphQL::Schema::Interface"}

// graphqlAnswers are the options of field that name the class answering it, with the method that does.
var graphqlAnswers = []struct{ option, method string }{{"mutation", "resolve"}, {"resolver", "resolve"}, {"subscription", "subscribe"}}

func (u *unit) readGraphQL() {
	u.inputs = map[*method]bool{}
	fields := map[*ns]map[string]*method{} // what answers a field of a class, once for each class and field
	below := func(n *Node) bool { return callsBelow(n, map[string]bool{"field": true}) }
	for _, c := range u.order {
		if len(c.bodies) == 0 || !u.isGraphQL(c) {
			continue
		}
		sc := &script{u: u, running: map[*Node]bool{}, below: below}
		sc.call = func(n, from *Node, at grapeAt) bool {
			if n.Str("name") != "field" {
				return false
			}
			u.field(c, n, from, at, fields)
			return true
		}
		sc.class(c)
	}
}

func (u *unit) isGraphQL(c *ns) bool {
	libs := u.libAncestors(c)
	return slices.ContainsFunc(graphqlTypes, func(t string) bool { return libs[t] })
}

// graphqlName is the name of class c in the schema: the one its graphql_name states, else its own without Type.
func (u *unit) graphqlName(c *ns) string {
	for _, b := range c.bodies {
		for _, s := range statements(b.n.N("body")) {
			if s.T == "CallNode" && s.N("receiver") == nil && s.Str("name") == "graphql_name" && len(callArgs(s)) == 1 {
				if t, ok := u.eval(callArgs(s)[0], scope{lex: b.lex, on: c}).str(); ok {
					return t
				}
			}
		}
	}
	name := c.qn[strings.LastIndex(c.qn, ":")+1:]
	if t := strings.TrimSuffix(name, "Type"); t != "" {
		return t
	}
	return name
}

// lowerCamel is a field's name in the schema (Schema::Member::BuildType.camelize).
func lowerCamel(s string) string {
	lead := s[:len(s)-len(strings.TrimLeft(s, "_"))]
	s = camelize(strings.TrimLeft(s, "_"))
	if s == "" {
		return lead
	}
	return lead + strings.ToLower(s[:1]) + s[1:]
}

// field reads call n of field in type c, made for the call from of its body.
func (u *unit) field(c *ns, n, from *Node, at grapeAt, fields map[*ns]map[string]*method) {
	opts, all := u.optionValues(n, at.s)
	name, known := u.first(written(n), at.s)
	path := u.graphqlName(c) + "."
	if known {
		if v, given := opts["camelize"]; given && v.truth && !v.is {
			path += name
		} else {
			path += lowerCamel(name)
		}
	}
	reg := func(m *method) {
		w := u.webAt(from)
		w.keep = true
		w.fields = append(w.fields, fieldRegistration{path: path, open: !known, m: m})
	}
	for _, a := range graphqlAnswers {
		v, given := opts[a.option]
		if !given {
			continue
		}
		if v.cls == nil {
			reg(nil) // the class is computed, or a library's
			return
		}
		m := u.runs(v.cls, a.method)
		if m == nil {
			reg(nil)
			return
		}
		u.inputs[m] = true
		reg(u.answering(v.cls, m, path, fields))
		return
	}
	if !known {
		if !all {
			return
		}
		reg(nil)
		return
	}
	call := name
	if v, given := opts["resolver_method"]; given {
		call, _ = v.str()
	} else if _, given := opts["method"]; given { // of the object the type shows
		return
	}
	if m := u.runs(c, call); m != nil {
		u.inputs[m] = true
		reg(m)
	}
}

// answering is the method by which an object of class c answers field path: it asks ready? and authorized?, where the
// program defines them, and calls resolve, m. It is the library's (Resolver#resolve_with_support).
func (u *unit) answering(c *ns, m *method, path string, fields map[*ns]map[string]*method) *method {
	if f := fields[c][path]; f != nil {
		return f
	}
	mk := maker{m.node}
	var stmts []*Node
	for _, ask := range []string{"ready?", "authorized?"} {
		if a := u.runs(c, ask); a != nil {
			u.inputs[a] = true
			stmts = append(stmts, mk.cond(mk.call(nil, ask), mk.ret(mk.truth(false)), true))
		}
	}
	stmts = append(stmts, mk.call(nil, m.name))
	f := u.blockMethod(c, "field "+path, mk.block(mk.body(stmts...)), m.lex, m.file)
	if fields[c] == nil {
		fields[c] = map[string]*method{}
	}
	fields[c][path] = f
	return f
}
