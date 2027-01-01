package typescript

import "slices"

// The export forms compilers emit for a CommonJS module, read as what they state (each is one exact syntactic form;
// anything else keeps the reading of exports_cjs.go, where an export that is not stated is open):
//
//   - exports.a = exports.b = void 0 (TypeScript's emit): no export, the names are assigned their values below.
//   - a chain a = b = v: every target of the chain is assigned v.
//   - Object.defineProperty(exports, "name", { get: function () { return v; } }) (or { value: v }): the export
//     name is v. The "__esModule" marker is no export.
//   - a value that is a require call, a member of one, or a binding holding one for good (require('./m'),
//     require('./m').f, m_1.f): the export is that module, or its member f. module.exports = require('./m') makes
//     the module every name of m.
//   - __exportStar(require('./m'), exports) (TypeScript's export *): every name of m but default.
//   - a module wrapped in a function invoked once where it stands ((function () { … }).call(this), CoffeeScript's
//     output; (function (root, factory) { … })(this, function () { … }), a UMD wrapper): a statement of the wrapper's
//     body runs once when the module loads, as a module-level statement does; module.exports = factory() under the
//     wrapper's environment tests is the value the factory function returns.

// wrapper is the function expression invoked once where it stands, as a module-level statement of its own, whose
// body holds node n directly (noNode when n is in no such body): (function () { … })(…), (function () { … }.call(this, …))
// or (function () { … }).call(this, …). call is its invocation.
func (m *mod) wrapper(block nid) (fn, call nid) {
	s := m.s
	if s.k(block) != "statement_block" {
		return noNode, noNode
	}
	fn = s.parent[block]
	if k := s.k(fn); (k != "function_expression" && k != "arrow_function") || s.child(fn, "body") != block {
		return noNode, noNode
	}
	callee := fn
	for s.k(s.parent[callee]) == "parenthesized_expression" {
		callee = s.parent[callee]
	}
	if p := s.parent[callee]; s.k(p) == "member_expression" && s.child(p, "object") == callee && s.text(s.child(p, "property")) == "call" {
		callee = p // (function () { … }).call(this)
		for s.k(s.parent[callee]) == "parenthesized_expression" {
			callee = s.parent[callee]
		}
	}
	call = s.parent[callee]
	if s.k(call) != "call_expression" || s.child(call, "function") != callee {
		return noNode, noNode
	}
	st := call
	for s.k(s.parent[st]) == "parenthesized_expression" {
		st = s.parent[st]
	}
	if st = s.parent[st]; s.k(st) != "expression_statement" || s.parent[st] != s.root() {
		return noNode, noNode
	}
	return fn, call
}

// runsOnce reports whether the statement holding expression n (through the right sides of an assignment chain) is a
// statement that runs exactly once when the module loads: a module-level statement, or a statement directly in the
// body of a wrapper.
func (m *mod) runsOnce(n nid) bool {
	s := m.s
	for p := s.parent[n]; s.k(p) == "assignment_expression" && s.child(p, "right") == n; p = s.parent[n] {
		n = p
	}
	st := s.parent[n]
	if s.k(st) != "expression_statement" {
		return false
	}
	if s.parent[st] == s.root() {
		return true
	}
	fn, _ := m.wrapper(s.parent[st])
	return fn != noNode
}

// chainValue is the value an assignment chain assigns: the right side of its innermost assignment.
func (s *syntax) chainValue(assign nid) nid {
	v := s.child(assign, "right")
	for s.k(s.unwrap(v)) == "assignment_expression" {
		v = s.child(s.unwrap(v), "right")
	}
	return v
}

// isVoid reports the expression void <literal>: the undefined a compiler initialises an export with.
func (s *syntax) isVoid(v nid) bool {
	v = s.unwrap(v)
	return s.k(v) == "unary_expression" && s.text(s.child(v, "operator")) == "void"
}

// isRequireCall reports a call of the module wrapper's require (unbound in the file) with one argument.
func (m *mod) isRequireCall(v nid) bool {
	s := m.s
	if s.k(v) != "call_expression" {
		return false
	}
	fn := s.child(v, "function")
	if s.k(fn) != "identifier" || s.text(fn) != "require" {
		return false
	}
	i, ok := m.b.refAt[fn]
	return ok && m.b.refs[i].kind == refGlobal
}

// requireFact is the header fact of the require call at node v (-1 when the header recorded none).
func (m *mod) requireFact(v nid) int {
	if m.reqFacts == nil {
		m.reqFacts = map[uint32]int{}
		for k, fc := range m.h.Facts {
			if fc.Form == formRequire && !fc.Dynamic {
				m.reqFacts[fc.Start] = k
			}
		}
	}
	// the call's own range: createRequire(import.meta.url) starts where the require call made of it does
	if k, ok := m.reqFacts[m.s.start[v]]; ok && m.h.Facts[k].End == m.s.end[v] {
		return k
	}
	return -1
}

// requireOf reads a value that is what another module exports: a require call (member ""), a member of one, or a
// binding that holds one for good — declared with it and never written, or declared bare and assigned it once
// (CoffeeScript declares its variables first), through as many such bindings as the code chains. fact is the
// require's header fact.
func (m *mod) requireOf(v nid) (fact int, member string, ok bool) {
	return m.requireThrough(v, nil)
}

// requireThrough is requireOf with held, the bindings whose values are being read: a binding met again holds its own
// value (a = b; b = a), no require.
func (m *mod) requireThrough(v nid, held []int) (fact int, member string, ok bool) {
	s := m.s
	v = s.unwrap(v)
	switch s.k(v) {
	case "call_expression":
		if m.isRequireCall(v) {
			if k := m.requireFact(v); k >= 0 {
				return k, "", true
			}
		}
	case "member_expression":
		prop := s.child(v, "property")
		if s.k(prop) != "property_identifier" {
			return -1, "", false
		}
		if k, mem, ok := m.requireThrough(s.child(v, "object"), held); ok && mem == "" {
			return k, s.text(prop), true
		}
	case "identifier", "shorthand_property_identifier":
		i, bound := m.b.refAt[v]
		if !bound || m.b.refs[i].kind != refBinding {
			return -1, "", false
		}
		b := m.b.refs[i].binding
		bd := &m.b.binds[b]
		if fb, imported := m.imports[bd.name]; imported && m.b.scopes[bd.scope].kind == scModule && m.requireBinding(b, fb[0]) {
			if name := m.h.Facts[fb[0]].Bindings[fb[1]].Imported; name == "module" {
				return fb[0], "", true
			} else if name != "..." && name != "*" {
				return fb[0], name, true
			}
			return -1, "", false
		}
		if value, single := m.heldValue(b); single && !slices.Contains(held, b) {
			return m.requireThrough(value, append(slices.Clip(held), b))
		}
	}
	return -1, "", false
}

// heldValue is the one value binding b ever holds: its declarator's initialiser when nothing writes it afterwards,
// or — declared without one — the right side of the single plain assignment that writes it.
func (m *mod) heldValue(b int) (nid, bool) {
	s := m.s
	bd := &m.b.binds[b]
	if d := s.parent[bd.node]; s.k(d) == "variable_declarator" && s.child(d, "name") == bd.node {
		if v := s.child(d, "value"); v != noNode {
			return v, !bd.written
		}
	} else {
		return noNode, false // a parameter, a pattern's binding, a function: no single stated value
	}
	if m.writesAt == nil {
		m.writesAt = map[int][]nid{}
		for i := range m.b.refs {
			if rf := &m.b.refs[i]; rf.kind == refBinding && rf.write {
				m.writesAt[rf.binding] = append(m.writesAt[rf.binding], rf.node)
			}
		}
	}
	value, writes := noNode, m.writesAt[b]
	for _, n := range writes {
		if a := s.parent[n]; s.k(a) == "assignment_expression" && s.child(a, "left") == n && s.token(a, "=") {
			value = s.child(a, "right")
		}
	}
	return value, len(writes) == 1 && value != noNode
}

// definedProperty reads Object.defineProperty(obj, "name", { get: function () { return v; } }) (or { value: v })
// where obj is the first argument: the property's name, its value v and the call. ok is false for any other use.
func (m *mod) definedProperty(obj nid) (name string, value, call nid, ok bool) {
	s := m.s
	args := s.parent[obj]
	call = s.parent[args]
	if s.k(args) != "arguments" || s.k(call) != "call_expression" || s.text(s.child(call, "function")) != "Object.defineProperty" {
		return "", noNode, noNode, false
	}
	as := s.children(args)
	if len(as) != 3 || as[0] != obj || s.k(as[2]) != "object" {
		return "", noNode, noNode, false
	}
	name, isStr := s.str(as[1])
	if !isStr {
		return "", noNode, noNode, false
	}
	for _, p := range s.children(as[2]) {
		if s.k(p) != "pair" {
			continue
		}
		v := s.child(p, "value")
		switch propertyName(s, s.child(p, "key")) {
		case "value":
			return name, v, call, true
		case "get":
			if r := m.returned(v); r != noNode {
				return name, r, call, true
			}
			return "", noNode, noNode, false
		}
	}
	return "", noNode, noNode, false
}

// returned is the expression function fn returns when its body is that one return (or an arrow's expression);
// noNode otherwise.
func (m *mod) returned(fn nid) nid {
	s := m.s
	fn = s.unwrap(fn)
	if k := s.k(fn); k != "function_expression" && k != "arrow_function" {
		return noNode
	}
	body := s.child(fn, "body")
	if s.k(body) != "statement_block" {
		return body
	}
	st := s.children(body)
	if len(st) != 1 || s.k(st[0]) != "return_statement" {
		return noNode
	}
	if ch := s.children(st[0]); len(ch) == 1 {
		return ch[0]
	}
	return noNode
}

// exportStar reads __exportStar(require('./m'), obj) where obj is the second argument (TypeScript's helper, called
// by name or as a member of its helper library): the require's header fact, -1 for any other use.
func (m *mod) exportStar(obj nid) int {
	s := m.s
	args := s.parent[obj]
	call := s.parent[args]
	if s.k(args) != "arguments" || s.k(call) != "call_expression" || !m.runsOnce(call) {
		return -1
	}
	fn := s.child(call, "function")
	if s.k(fn) == "member_expression" {
		fn = s.child(fn, "property")
	}
	as := s.children(args)
	if s.text(fn) != "__exportStar" || len(as) != 2 || as[1] != obj || !m.isRequireCall(as[0]) {
		return -1
	}
	return m.requireFact(as[0])
}

// factoryValue reads module.exports = factory(…) inside a UMD wrapper: assign is in the wrapper's body under its
// environment tests (if statements only), factory is a parameter of the wrapper, and the argument the wrapper is
// invoked with at that position is a function. The value is what that function returns: the expression of the one
// return statement directly in its body. noNode for anything else.
func (m *mod) factoryValue(assign nid) nid {
	s := m.s
	v := s.unwrap(s.child(assign, "right"))
	if s.k(v) != "call_expression" || s.k(s.child(v, "function")) != "identifier" {
		return noNode
	}
	st := s.parent[assign]
	if s.k(st) != "expression_statement" {
		return noNode
	}
	block := s.parent[st]
	for {
		switch s.k(block) {
		case "if_statement", "else_clause":
			block = s.parent[block]
			continue
		case "statement_block":
			if k := s.k(s.parent[block]); k == "if_statement" || k == "else_clause" {
				block = s.parent[block]
				continue
			}
		}
		break
	}
	fn, call := m.wrapper(block)
	if fn == noNode {
		return noNode
	}
	i, ok := m.b.refAt[s.child(v, "function")]
	if !ok || m.b.refs[i].kind != refBinding {
		return noNode
	}
	param := m.b.binds[m.b.refs[i].binding].node
	pos := -1
	for k, p := range s.children(s.child(fn, "parameters")) {
		if p == param || s.child(p, "pattern") == param {
			pos = k
		}
	}
	args := s.children(s.child(call, "arguments"))
	if s.text(s.child(s.child(call, "function"), "property")) == "call" && len(args) > 0 {
		args = args[1:] // .call(this, …): the first argument is the receiver
	}
	if pos < 0 || pos >= len(args) {
		return noNode
	}
	factory := s.unwrap(args[pos])
	if s.k(factory) != "function_expression" || s.k(s.child(factory, "body")) != "statement_block" {
		return noNode
	}
	value := noNode
	for _, c := range s.children(s.child(factory, "body")) {
		if s.k(c) != "return_statement" {
			continue
		}
		ch := s.children(c)
		if value != noNode || len(ch) != 1 {
			return noNode // two returns, or one returning nothing: the module value is not one stated expression
		}
		value = ch[0]
	}
	return value
}
