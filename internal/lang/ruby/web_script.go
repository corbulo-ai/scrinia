package ruby

// script reads the body of a class whose calls a library's language gives a meaning: in order, with the locals it sets,
// the modules' included blocks, the loops over lists the program writes and the class methods of the program's own, which
// call that language in turn. Its state is the caller's.
type script struct {
	u *unit
	// call is told each call without a receiver, with the call in the class body that led to it; false: it is none of
	// the language, and is followed if it is a method of the program
	call func(n, from *Node, at grapeAt) bool
	// below reports a call of the language in a method's body, for which that is worth reading
	below func(n *Node) bool
	// rule, where the language has it, is told a call on what `rule { … }` gives
	rule    func(n, rule *Node, at grapeAt)
	running map[*Node]bool
	// mixed, where it is set, is told each module that a class body mixes in by its name
	mixed func(m *ns)
}

// class reads the bodies of class c.
func (r *script) class(c *ns) {
	for _, b := range c.bodies {
		r.body(b.n.N("body"), nil, grapeAt{c: c, f: b.f, s: scope{lex: b.lex, on: c}})
	}
	for _, x := range c.mixins {
		for _, b := range r.u.mixinBodies(x) {
			r.body(b.n, nil, grapeAt{c: c, f: b.f, s: scope{lex: b.lex, on: c}})
		}
	}
}

func (r *script) body(n, from *Node, at grapeAt) {
	for _, s := range statements(n) {
		if s.T == "LocalVariableWriteNode" {
			at.s = at.s.with(s.Str("name"), r.u.eval(s.N("value"), at.s))
			continue
		}
		r.statement(s, from, at)
	}
}

func (r *script) statement(n, from *Node, at grapeAt) {
	switch n.T {
	case "IfNode", "UnlessNode", "ElseNode", "StatementsNode", "BeginNode", "ParenthesesNode": // decided as the program starts
		for _, c := range children(n) {
			r.statement(c, from, at)
		}
	case "CallNode":
		if from == nil {
			from = n
		}
		r.at(n, from, at)
	}
}

func (r *script) at(n, from *Node, at grapeAt) {
	recv, b := n.N("receiver"), blockOf(n)
	if r.rule != nil && recv != nil && recv.T == "CallNode" && recv.N("receiver") == nil && recv.Str("name") == "rule" && blockOf(recv) != nil {
		r.rule(n, recv, at)
		return
	}
	if recv != nil && recv.T != "SelfNode" {
		if b != nil {
			for _, s := range r.u.rounds(n, b, at.s) {
				at.s = s
				r.body(b.N("body"), from, at)
			}
		}
		return
	}
	if r.call(n, from, at) {
		return
	}
	switch name := n.Str("name"); name {
	case "include", "extend", "prepend":
		for _, a := range callArgs(n) {
			if a.T != "ConstantReadNode" && a.T != "ConstantPathNode" {
				continue
			}
			if m := r.u.resolve(at.s.lex, a).ns; m != nil && m.module {
				if r.mixed != nil {
					r.mixed(m)
				}
				bodies := r.u.includedBodies(m)
				if name == "prepend" {
					bodies = r.u.prependedBodies(m)
				}
				for _, b := range bodies {
					r.body(b.n, nil, grapeAt{c: at.c, f: b.f, s: scope{lex: b.lex, on: at.c}})
				}
			}
		}
	case "with_options":
		if b != nil {
			at.s = r.u.optioned(n, at.s)
			r.body(b.N("body"), from, at)
		}
	default:
		m := r.u.lookup(at.c.meta, name, 0, true).m
		if m == nil || m.kind != mDef || r.running[m.node] || !r.below(m.node) {
			return
		}
		r.running[m.node] = true // it may call itself
		r.body(m.node.N("body"), from, grapeAt{c: at.c, f: m.file, s: r.u.bound(m.node, n, m.lex, at.s)})
		delete(r.running, m.node)
	}
}

// callsBelow reports a call without a receiver of one of names below n.
func callsBelow(n *Node, names map[string]bool) bool {
	if n == nil {
		return false
	}
	if n.T == "CallNode" && names[n.Str("name")] {
		if r := n.N("receiver"); r == nil || r.T == "SelfNode" {
			return true
		}
	}
	for _, c := range children(n) {
		if callsBelow(c, names) {
			return true
		}
	}
	return false
}
