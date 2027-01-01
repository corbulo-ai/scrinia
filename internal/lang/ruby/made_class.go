package ruby

import (
	"slices"
	"strings"
)

// A class that the program makes while it runs, Class.new(base), has the methods of its base but for those it defines itself: in its block, and
// by what is done with it where it is made. What becomes of it later, in the hands of other methods, isn't followed, as for a class that has a
// name.

// madeClass is such a class.
type madeClass struct {
	bases     map[*ns]bool         // what it may be made below (nil: a value)
	own, meta map[string][]*method // the methods of its objects and of itself that it has in place of its base's, by name: nil for one written for it, else a module's
	any       bool                 // it may have others
	named     *ns                  // the class of the program that it is (class A < value)
}

// keeps are the methods of a class that give the class itself.
var keeps = map[string]bool{"tap": true, "include": true, "extend": true, "prepend": true, "freeze": true, "itself": true}

// isClassNew reports Class.new(base).
func isClassNew(n *Node) bool {
	return n != nil && n.T == "CallNode" && n.Str("name") == "new" && isClassConstant(n.N("receiver")) && len(callArgs(n)) > 0
}

// chain reads call n where it is one on a class made there, or makes it, and gives the class if n's value is it (nil: it isn't).
func (r *derivableOf) chain(n *Node, lex *lexScope) *madeClass {
	var calls []*Node
	at := n
	for at != nil && at.T == "CallNode" && !isClassNew(at) {
		calls = append(calls, at)
		at = at.N("receiver")
		for at != nil && at.T == "ParenthesesNode" && len(statements(at.N("body"))) == 1 {
			at = statements(at.N("body"))[0]
		}
	}
	if !isClassNew(at) || r.read[at] {
		return nil
	}
	if r.constants[at] && isConstant(callArgs(at)[0]) { // a class of the program, by that name
		return nil
	}
	r.read[at] = true
	m := &madeClass{bases: r.basesOf(callArgs(at)[0], lex), own: map[string][]*method{}, meta: map[string][]*method{}}
	r.sites = append(r.sites, m)
	r.block(m, at, lex, false)
	is := true
	for i := len(calls) - 1; i >= 0 && is; i-- {
		if calls[i].Str("name") == "tap" {
			r.given(m, blockOf(calls[i]), lex)
			if calls[i].N("block") != nil && blockOf(calls[i]) == nil {
				m.any = true
			}
		} else {
			r.does(m, calls[i], lex, false)
		}
		is = keeps[calls[i].Str("name")]
	}
	if !is {
		return nil
	}
	return m
}

// basesOf are the classes that expression n, which a class is made below, may be (nil: it isn't told).
func (r *derivableOf) basesOf(n *Node, lex *lexScope) map[*ns]bool {
	out := map[*ns]bool{}
	switch {
	case isConstant(n):
		if c := r.u.resolve(lex, n).ns; c != nil {
			out[c] = true
		}
	case n.T == "SelfNode" && lex != nil && lex.ns != nil: // in a class method: the class, or one below; a module's are those of the classes that have it
		host := lex.ns
		if o := r.u.nss[strings.TrimSuffix(host.qn, concernSide)]; o != nil {
			host = o
		}
		for _, c := range r.u.order {
			if c == host || slices.ContainsFunc(append(slices.Clone(r.u.ancestors(c)), r.u.ancestors(c.meta)...), func(a anc) bool { return a.ns == host || a.ns == lex.ns }) {
				out[c] = true
			}
		}
	default:
		return nil
	}
	return out
}

// holds reads the assignment n of a class made there to a variable, and what is done with it by that name: in the method, or for an instance
// variable in the file.
func (r *derivableOf) holds(n *Node, lex *lexScope) {
	v := n.N("value")
	if v == nil || v.T != "CallNode" {
		return
	}
	m := r.chain(v, lex)
	if m == nil {
		return
	}
	reads, in := "LocalVariableReadNode", r.scope
	if strings.HasPrefix(n.T, "Instance") {
		reads = "InstanceVariableReadNode"
	}
	r.by(m, in, reads, n.Str("name"), lex)
}

// by reads what is done below n with the class that the variable name holds.
func (r *derivableOf) by(m *madeClass, n *Node, reads, name string, lex *lexScope) {
	if n == nil {
		return
	}
	is := func(x *Node) bool { return x != nil && x.T == reads && x.Str("name") == name }
	if n.T == "CallNode" {
		switch on := n.N("receiver"); {
		case is(on) && n.Str("name") == "tap":
			r.given(m, blockOf(n), lex)
		case is(on):
			r.does(m, n, lex, false)
		case on != nil && on.T == "CallNode" && on.Str("name") == "singleton_class" && is(on.N("receiver")):
			r.does(m, n, lex, true)
		}
	}
	if n.T == "SingletonClassNode" && is(n.N("expression")) { // class << klass
		r.defines(m, n.N("body"), lex, true)
	}
	if n.T == "DefNode" && is(n.N("receiver")) { // def klass.name
		m.meta[n.Str("name")] = append(m.meta[n.Str("name")], nil)
	}
	for _, c := range children(n) {
		r.by(m, c, reads, name, lex)
	}
}

// given reads block b, whose first parameter is the class.
func (r *derivableOf) given(m *madeClass, b *Node, lex *lexScope) {
	if b == nil {
		return
	}
	ps := b.N("parameters")
	if ps == nil || ps.T != "BlockParametersNode" || ps.N("parameters") == nil {
		return
	}
	if l := ps.N("parameters").L("requireds"); len(l) > 0 && l[0].T == "RequiredParameterNode" {
		r.by(m, b.N("body"), "LocalVariableReadNode", l[0].Str("name"), lex)
	}
}

// block reads the block of call n, which runs as the body of the class.
func (r *derivableOf) block(m *madeClass, n *Node, lex *lexScope, single bool) {
	switch b := n.N("block"); {
	case b == nil:
	case b.T == "BlockNode":
		r.defines(m, b.N("body"), lex, single)
		r.given(m, b, lex)
	default: // &block: it isn't written here
		m.any = true
	}
}

// defines reads n, in the body of the class (single: of its singleton class).
func (r *derivableOf) defines(m *madeClass, n *Node, lex *lexScope, single bool) {
	if n == nil {
		return
	}
	to := m.own
	if single {
		to = m.meta
	}
	switch n.T {
	case "DefNode":
		if n.N("receiver") != nil {
			to = m.meta
		}
		to[n.Str("name")] = append(to[n.Str("name")], nil)
		return
	case "AliasMethodNode":
		if name := literalName(n.N("new_name")); name != "" {
			to[name] = append(to[name], nil)
		} else {
			m.any = true
		}
		return
	case "SingletonClassNode":
		r.defines(m, n.N("body"), lex, true)
		return
	case "ClassNode", "ModuleNode", "LambdaNode":
		return
	case "CallNode":
		if on := n.N("receiver"); on == nil || on.T == "SelfNode" {
			r.does(m, n, lex, single)
			return
		}
	}
	for _, c := range children(n) {
		r.defines(m, c, lex, single)
	}
}

// does reads call n on the class itself (single: on its singleton class).
func (r *derivableOf) does(m *madeClass, n *Node, lex *lexScope, single bool) {
	name, args := n.Str("name"), callArgs(n)
	if (name == "send" || name == "public_send" || name == "__send__") && len(args) > 0 {
		if name = literalName(args[0]); name == "" {
			m.any = true
			return
		}
		args = args[1:]
	}
	to := m.own
	if single {
		to = m.meta
	}
	put := func(to map[string][]*method, suffix string, args ...*Node) {
		for _, a := range args {
			if a.T == "KeywordHashNode" {
				continue
			}
			if s := literalName(a); s != "" {
				to[s+suffix] = append(to[s+suffix], nil)
			} else {
				m.any = true
			}
		}
	}
	switch name {
	case "define_method", "alias_method":
		put(to, "", args[:min(1, len(args))]...)
	case "define_singleton_method", "scope":
		put(m.meta, "", args[:min(1, len(args))]...)
	case "attr_reader", "attr", "delegate", "cattr_reader", "class_attribute":
		put(to, "", args...)
		if name == "class_attribute" || name == "cattr_reader" {
			put(m.meta, "", args...)
		}
	case "attr_writer":
		put(to, "=", args...)
	case "attr_accessor", "mattr_accessor", "cattr_accessor":
		put(to, "", args...)
		put(to, "=", args...)
		if name != "attr_accessor" {
			put(m.meta, "", args...)
			put(m.meta, "=", args...)
		}
	case "include", "prepend", "extend":
		for _, a := range args {
			r.mixesIn(m, a, lex, single || name == "extend")
		}
	case "class_eval", "module_eval", "class_exec", "module_exec", "instance_eval", "instance_exec":
		if n.N("block") == nil {
			m.any = true
			return
		}
		r.block(m, n, lex, single || strings.HasPrefix(name, "instance"))
	default:
		if r.macros()[name] { // a method of the program that defines others
			m.any = true
		}
		for _, c := range children(n) { // private def x
			if c.T == "ArgumentsNode" {
				r.defines(m, c, lex, single)
			}
		}
	}
}

// mixesIn adds the methods of module a to the class.
func (r *derivableOf) mixesIn(m *madeClass, a *Node, lex *lexScope, single bool) {
	if !isConstant(a) {
		m.any = true
		return
	}
	c := r.u.resolve(lex, a).ns
	if c == nil {
		return // a library's: that it could have a method of the name is left out, as for a class with a name
	}
	add := func(to map[string][]*method, c *ns) {
		for _, x := range r.u.ancestors(c) {
			if x.ns == nil {
				continue
			}
			m.any = m.any || x.ns.computed
			for name, ms := range x.ns.methods {
				to[name] = append(to[name], ms...)
			}
		}
	}
	if single {
		add(m.meta, c)
		return
	}
	add(m.own, c)
	for _, x := range r.u.ancestors(c) {
		if x.ns != nil && x.ns.concern {
			if side := r.u.nss[x.ns.qn+concernSide]; side != nil {
				add(m.meta, side)
			}
		}
	}
}

// macros are the names of the program's methods that define methods, or mix in modules, where they are called.
func (r *derivableOf) macros() map[string]bool {
	if r.defining == nil {
		r.defining = map[string]bool{}
		for _, c := range r.u.order {
			for _, k := range []*ns{c, c.meta} {
				for name, ms := range k.methods {
					if slices.ContainsFunc(ms, func(x *method) bool { return x.kind == mDef && makesMethods(x.node.N("body")) }) {
						r.defining[name] = true
					}
				}
			}
		}
	}
	return r.defining
}

var makers = map[string]bool{"define_method": true, "define_singleton_method": true, "class_eval": true, "module_eval": true, "class_exec": true,
	"instance_eval": true, "instance_exec": true, "include": true, "extend": true, "prepend": true, "alias_method": true, "attr_accessor": true,
	"attr_reader": true, "attr_writer": true}

func makesMethods(n *Node) bool {
	if n == nil {
		return false
	}
	if n.T == "CallNode" && makers[n.Str("name")] && (n.N("receiver") == nil || n.N("receiver").T == "SelfNode") {
		return true
	}
	return slices.ContainsFunc(children(n), makesMethods)
}
