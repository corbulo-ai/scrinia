package typescript

// cjsExport is one CommonJS export: a member of module.exports (or the whole value, export=). The value is what is
// exported (old case 12): a binding of the module, a callable or class the assignment defines, or storage named by
// the export.
type cjsExport struct {
	name   string
	first  nid // its first assignment (the declaration's place)
	value  nid
	count  int
	open   bool // assigned more than once, conditionally or by a function: Open DynamicCode
	local  int  // the value is this binding (-1)
	member bool // a member of a reassigned module.exports (owned by export=)
	object bool // export= of an object literal: its members are exports
	dead   bool // written to the abandoned exports object after module.exports was reassigned
	// fact and from: the value is what another module exports (exports_cjs_forms.go requireOf) — the module of
	// header fact fact, or its member from; fact is -1 for any other value.
	fact int
	from string
	// defined: stated by Object.defineProperty, not by an assignment
	defined bool
	// factory: the value is what a UMD wrapper's factory returns (factoryValue), stated in the factory's body, not at
	// the assignment: the walk of that body declares it (declWalker.expr), as the one declaration of its node
	factory bool
}

// exported reports an export the surface lists.
func (e *cjsExport) exported() bool { return !e.dead }

// cjsTarget is what an assignment's left side writes.
type cjsTarget uint8

const (
	cjsNone    cjsTarget = iota
	cjsModule            // module.exports = v
	cjsExports           // exports.name = v
	cjsMember            // module.exports.name = v
)

// commonJS reads the module's CommonJS exports: assignments to module.exports, exports.name and
// module.exports.name where module and exports are the module wrapper's (unbound in the file), and whether
// module.exports or exports escapes to code that may add members (a call argument).
func (m *mod) commonJS() {
	s, b := m.s, m.b
	reassigned := noNode
	var order []*cjsExport
	m.cjsAliases()
	for i := range b.refs {
		rf := &b.refs[i]
		alias := rf.kind == refBinding && m.cjsAlias[rf.binding] && !rf.write // the exports object under another name
		if !alias && (rf.kind != refGlobal || (rf.name != "module" && rf.name != "exports")) || m.cjsAliasAt[rf.node] {
			continue
		}
		obj := rf.node
		if !alias && rf.name == "module" {
			p := s.parent[obj]
			if s.k(p) != "member_expression" || s.child(p, "object") != obj || s.text(s.child(p, "property")) != "exports" {
				continue // module.id, module.hot …
			}
			obj = p
		}
		t, name, assign := m.cjsTargetOf(obj, !alias && rf.name == "module")
		if t == cjsNone {
			if k := m.exportStar(obj); k >= 0 {
				m.stars = append(m.stars, k) // every name of the module but default, as export * from
				continue
			}
			if name, value, call, ok := m.definedProperty(obj); ok {
				if name != "__esModule" {
					order = append(order, &cjsExport{name: name, first: call, value: value, local: -1, fact: -1, open: !m.runsOnce(call), defined: true})
				}
				continue
			}
			if m.cjsEscapes(obj) {
				m.cjsOpen = true
			}
			continue
		}
		e := &cjsExport{name: name, first: assign, value: s.chainValue(assign), local: -1, fact: -1, member: t == cjsMember}
		if s.isVoid(e.value) && t != cjsModule {
			continue // exports.a = void 0: the compiler's initialisation of a name assigned its value below
		}
		e.open = !m.runsOnce(assign)
		if t == cjsModule {
			e.name = "export="
			reassigned = assign
			if v := m.factoryValue(assign); v != noNode {
				e.value, e.open, e.factory = v, false, true
			}
		}
		order = append(order, e)
	}
	for _, e := range order {
		if reassigned != noNode && !e.member && e.name != "export=" {
			e.dead = true // exports still names the original object
		}
		if reassigned != noNode && e.member && s.start[e.first] < s.start[reassigned] {
			e.dead = true
		}
		if reassigned == noNode {
			e.member = false // module.exports.x is exports.x
		}
		if e.dead {
			continue
		}
		if prev, ok := m.cjsOut[e.name]; ok {
			prev.count++
			prev.open = true
			continue
		}
		e.count = 1
		m.cjsValue(e)
		if e.name == "export=" && e.fact >= 0 && e.from == "" && !e.open {
			m.cjsWhole = e.fact // module.exports = require('./m'): the module is m
			continue
		}
		if e.defined && e.local < 0 && e.fact < 0 {
			e.open = true // a defined property whose value is neither a binding nor another module's export
		}
		m.cjsOut[e.name], m.cjsAt[e.first] = e, e
		if e.factory {
			m.cjsFactory[e.value] = e
		}
	}
}

// cjsEscapes reports a use of the exports object obj that hands the object itself to other code, which may then add
// members: a call argument, an alias (const e = module.exports), a store (registry.mod = exports), a return, an
// element of a literal. A member access (exports.k, read or written), an assignment to obj itself, a typeof and a
// comparison do not hand the object on.
func (m *mod) cjsEscapes(obj nid) bool {
	s := m.s
	p := s.parent[obj]
	for s.k(p) == "parenthesized_expression" {
		obj, p = p, s.parent[p]
	}
	switch s.k(p) {
	case "member_expression", "subscript_expression":
		return s.child(p, "object") != obj
	case "assignment_expression":
		return s.child(p, "left") != obj
	case "expression_statement", "if_statement", "while_statement", "do_statement":
		return false
	case "unary_expression":
		return false // typeof exports, !exports, void exports: a primitive
	case "binary_expression":
		switch s.text(s.child(p, "operator")) {
		case "&&", "||", "??":
			return !m.tested(p) // the operand is the expression's value, unless the expression is only tested
		}
		return false // a comparison or arithmetic: a primitive
	}
	return true
}

// tested reports whether logical expression n is only tested for truth: through enclosing logical expressions and
// parentheses it is the condition of an if, a loop or a conditional expression (a UMD wrapper's environment test,
// typeof module === 'object' && module.exports). Its operands' values then go nowhere.
func (m *mod) tested(n nid) bool {
	s := m.s
	for {
		p := s.parent[n]
		switch s.k(p) {
		case "parenthesized_expression":
			n = p
			continue
		case "binary_expression":
			switch s.text(s.child(p, "operator")) {
			case "&&", "||":
				n = p
				continue
			}
			return false
		case "if_statement", "while_statement", "do_statement":
			return s.child(p, "condition") == n
		case "ternary_expression":
			return s.child(p, "condition") == n
		}
		return false
	}
}

// cjsTargetOf reads an assignment whose left side is (or selects a member of) the exports object obj.
func (m *mod) cjsTargetOf(obj nid, viaModule bool) (cjsTarget, string, nid) {
	s := m.s
	p := s.parent[obj]
	if (s.k(p) == "assignment_expression") && s.child(p, "left") == obj && viaModule {
		return cjsModule, "", p
	}
	name := ""
	switch s.k(p) {
	case "member_expression":
		if s.child(p, "object") != obj {
			return cjsNone, "", noNode
		}
		name = s.text(s.child(p, "property"))
	case "subscript_expression":
		if s.child(p, "object") != obj {
			return cjsNone, "", noNode
		}
		v, ok := s.str(s.child(p, "index"))
		if !ok {
			m.cjsOpen = true
			return cjsNone, "", noNode
		}
		name = v
	default:
		return cjsNone, "", noNode
	}
	a := s.parent[p]
	if s.k(a) != "assignment_expression" || s.child(a, "left") != p {
		return cjsNone, "", noNode
	}
	if viaModule {
		return cjsMember, name, a
	}
	return cjsExports, name, a
}

// cjsValue reads what an export's value is: a binding nothing writes later, an object literal (export=), or the
// value itself (a callable, a class, or storage).
func (m *mod) cjsValue(e *cjsExport) {
	s := m.s
	v := s.unwrap(e.value)
	if k, from, ok := m.requireOf(v); ok {
		e.fact, e.from = k, from
		return
	}
	if ctor, methods, ok := m.classWrapper(v); ok {
		m.classFunction(ctor, e.name)
		m.proto[ctor], m.cjsClass[e] = protoMember{name: e.name}, ctor
		for fn, name := range methods {
			m.proto[fn] = protoMember{class: e.name, name: name}
		}
		return
	}
	switch s.k(v) {
	case "identifier":
		if i, ok := m.b.refAt[v]; ok {
			if rf := m.b.refs[i]; rf.kind == refBinding && !m.b.binds[rf.binding].written {
				e.local = rf.binding
			}
		}
	case "object":
		if e.name != "export=" {
			return
		}
		e.object = true
		for _, p := range s.children(v) {
			me := &cjsExport{first: e.first, local: -1, fact: -1, member: true, count: 1, open: e.open}
			switch s.k(p) {
			case "shorthand_property_identifier":
				me.name, me.value = s.text(p), p
				if k, from, ok := m.requireOf(p); ok {
					me.fact, me.from = k, from // { f }: a require binding's member, re-exported
				} else if i, ok := m.b.refAt[p]; ok && m.b.refs[i].kind == refBinding && !m.b.binds[m.b.refs[i].binding].written {
					me.local = m.b.refs[i].binding
				}
			case "pair":
				me.name, me.value = propertyName(s, s.child(p, "key")), s.child(p, "value")
				m.cjsValue(me)
			case "method_definition":
				me.name, me.value = propertyName(s, s.child(p, "name")), p
			case "spread_element":
				m.cjsOpen = true
				continue
			default:
				continue
			}
			if _, dup := m.cjsOut[me.name]; !dup {
				m.cjsOut[me.name] = me
			}
		}
	}
}
