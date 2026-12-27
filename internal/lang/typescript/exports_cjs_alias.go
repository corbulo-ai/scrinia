package typescript

// Other names of the module's exports object, and a class stated without class syntax (each one exact form):
//
//   - var x = (typeof exports === 'undefined') ? {} : exports (either order of the branches): outside a CommonJS
//     loader x is a fresh object, inside one it is the exports object. A module read as CommonJS reads x as its
//     exports object, when nothing writes x afterwards.
//   - (function (p) { … })(exports) or (…)(x): a wrapper invoked once where it stands, handed the exports object:
//     inside it parameter p is the exports object, when nothing writes p.
//   - exports.C = (function () { function C(…) { … }  C.prototype.m = function (…) { … };  return C; })(…)
//     (CoffeeScript's class): the export is the function C, called with new; each function assigned to a member of
//     C.prototype directly in the wrapper's body is the method of that name.

// protoMember names a function of a class stated without class syntax: the constructor function (class "", name
// the export's) or a method (class the export's name).
type protoMember struct{ class, name string }

// cjsAliases finds the bindings that are the module's exports object under another name (m.cjsAlias) and the
// references that only make one (m.cjsAliasAt: no use of the object).
func (m *mod) cjsAliases() {
	b := m.b
	byNode := map[nid]int{}
	for i := range b.binds {
		byNode[b.binds[i].node] = i
	}
	m.cjsAlias, m.cjsAliasAt = map[int]bool{}, map[nid]bool{}
	is := func(rf *ref) bool {
		return rf.kind == refGlobal && rf.name == "exports" || rf.kind == refBinding && m.cjsAlias[rf.binding] && !rf.write
	}
	for grew := true; grew; {
		grew = false
		for i := range b.refs {
			rf := &b.refs[i]
			if !is(rf) || m.cjsAliasAt[rf.node] {
				continue
			}
			name := m.aliasDeclared(rf.node)
			if name == noNode {
				name = m.aliasParam(rf.node)
			}
			if k, ok := byNode[name]; ok && name != noNode && !b.binds[k].written {
				m.cjsAlias[k], m.cjsAliasAt[rf.node], grew = true, true, true
			}
		}
	}
}

// aliasDeclared reads var x = (typeof exports === 'undefined') ? {} : exports at module level, where n is the
// branch that is the exports object: the node of x (noNode for any other use of n).
func (m *mod) aliasDeclared(n nid) nid {
	s := m.s
	t := s.parent[n]
	if s.k(t) != "ternary_expression" {
		return noNode
	}
	other := s.child(t, "consequence")
	if other == n {
		other = s.child(t, "alternative")
	} else if s.child(t, "alternative") != n {
		return noNode
	}
	if other = s.unwrap(other); s.k(other) != "object" || len(s.children(other)) != 0 {
		return noNode
	}
	cond := s.unwrap(s.child(t, "condition"))
	if s.k(cond) != "binary_expression" {
		return noNode
	}
	if l := s.unwrap(s.child(cond, "left")); s.k(l) != "unary_expression" || s.text(s.child(l, "operator")) != "typeof" ||
		s.text(s.child(l, "argument")) != "exports" {
		return noNode
	}
	if u, isStr := s.str(s.child(cond, "right")); !isStr || u != "undefined" {
		return noNode
	}
	v := t
	for s.k(s.parent[v]) == "parenthesized_expression" {
		v = s.parent[v]
	}
	d := s.parent[v]
	if s.k(d) != "variable_declarator" || s.child(d, "value") != v || s.k(s.child(d, "name")) != "identifier" || s.parent[s.parent[d]] != s.root() {
		return noNode
	}
	return s.child(d, "name")
}

// aliasParam reads (function (p) { … })(n): n is an argument of the invocation of a wrapper (exports_cjs_forms.go).
// The node of the parameter at n's position (noNode for any other use of n).
func (m *mod) aliasParam(n nid) nid {
	s := m.s
	args := s.parent[n]
	call := s.parent[args]
	if s.k(args) != "arguments" || s.k(call) != "call_expression" {
		return noNode
	}
	fn := s.unwrap(s.child(call, "function"))
	if s.k(fn) != "function_expression" {
		return noNode // (function () { … }).call(this, exports) hands it as an argument too; not a form read here
	}
	if w, c := m.wrapper(s.child(fn, "body")); w != fn || c != call {
		return noNode
	}
	params := s.children(s.child(fn, "parameters"))
	for k, a := range s.children(args) {
		if a != n || k >= len(params) {
			continue
		}
		p := params[k]
		if pat := s.child(p, "pattern"); pat != noNode {
			p = pat
		}
		if s.k(p) == "identifier" {
			return p
		}
	}
	return noNode
}

// classWrapper reads (function () { function C(…) { … }  C.prototype.m = function (…) { … };  return C; })(…): v is
// the invocation, the wrapper's last statement returns the function declared directly in its body. ctor is that
// function's node; methods are the functions assigned to members of its prototype directly in the body, by node.
func (m *mod) classWrapper(v nid) (ctor nid, methods map[nid]string, ok bool) {
	s := m.s
	if s.k(v) != "call_expression" {
		return noNode, nil, false
	}
	fn := s.unwrap(s.child(v, "function"))
	if s.k(fn) != "function_expression" || s.k(s.child(fn, "body")) != "statement_block" {
		return noNode, nil, false
	}
	sts := s.children(s.child(fn, "body"))
	if len(sts) == 0 {
		return noNode, nil, false
	}
	last := sts[len(sts)-1]
	if s.k(last) != "return_statement" || len(s.children(last)) != 1 || s.k(s.children(last)[0]) != "identifier" {
		return noNode, nil, false
	}
	class := s.text(s.children(last)[0])
	ctor, methods = noNode, map[nid]string{}
	for _, st := range sts[:len(sts)-1] {
		switch s.k(st) {
		case "return_statement":
			return noNode, nil, false // a second return: which value the wrapper gives is not one stated function
		case "function_declaration":
			if s.text(s.child(st, "name")) == class {
				if ctor != noNode {
					return noNode, nil, false
				}
				ctor = st
			}
		case "expression_statement":
			a := s.children(st)
			if len(a) != 1 || s.k(a[0]) != "assignment_expression" || !s.token(a[0], "=") {
				continue
			}
			left, right := s.child(a[0], "left"), s.unwrap(s.child(a[0], "right"))
			if s.k(left) != "member_expression" || s.k(right) != "function_expression" {
				continue
			}
			if proto := s.child(left, "object"); s.k(proto) == "member_expression" && s.text(s.child(proto, "object")) == class &&
				s.text(s.child(proto, "property")) == "prototype" && s.k(s.child(left, "property")) == "property_identifier" {
				methods[right] = s.text(s.child(left, "property"))
			}
		}
	}
	return ctor, methods, ctor != noNode
}

// exportsObject reports whether expression n is the module's exports object as the module's own code names it:
// exports or one of its other names while module.exports is never reassigned, or module.exports.
func (m *mod) exportsObject(n nid) bool {
	s := m.s
	n = s.unwrap(n)
	switch s.k(n) {
	case "identifier":
		i, ok := m.b.refAt[n]
		if !ok || m.cjsOut["export="] != nil || m.cjsWhole >= 0 {
			return false
		}
		rf := &m.b.refs[i]
		return rf.kind == refGlobal && rf.name == "exports" || rf.kind == refBinding && m.cjsAlias[rf.binding]
	case "member_expression":
		obj := s.child(n, "object")
		i, ok := m.b.refAt[obj]
		return ok && m.b.refs[i].kind == refGlobal && m.b.refs[i].name == "module" && s.text(s.child(n, "property")) == "exports"
	}
	return false
}
