package typescript

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// A module loaded where it is needed: const { After } = await import("./after") in a function, (require("./after") as typeof
// import("./after")).After, import("./after").then((m) => m.After). The specifier is a literal, so what it gives is the
// module's namespace, and a name taken from it is the module's export of that name, as an import statement's is. A
// specifier computed at run time names no module, and a binding written again holds whatever was stored: neither is
// one.

// loaded is a value that is a module (member "") or one export of it: the header fact that loads it.
type loaded struct {
	fact   int
	member string
}

// loadFact is the header fact of node v when it is a call that loads a module named by a literal: import("m"), or
// require("m") of the module wrapper's require. promise: the call gives a promise of the module.
func (m *mod) loadFact(v nid) (k int, promise, ok bool) {
	s := m.s
	if s.k(v) != "call_expression" {
		return -1, false, false
	}
	if s.k(s.child(v, "function")) != "import" {
		if !m.isRequireCall(v) {
			return -1, false, false
		}
		k = m.requireFact(v)
		return k, false, k >= 0
	}
	k, ok = m.loadFacts[s.start[v]]
	return k, true, ok && m.h.Facts[k].End == s.end[v]
}

// loadedValue is the module, or the export of one, that expression v gives; of a promise of it when promise. seen
// are the bindings whose values are being read: one met again holds its own value (a = b; b = a), no module.
func (m *mod) loadedValue(v nid, promise bool, seen map[int]bool) (loaded, bool) {
	s := m.s
	v = s.unwrap(v)
	switch s.k(v) {
	case "await_expression":
		if promise {
			return loaded{}, false
		}
		if l, ok := m.loadedValue(lastChild(s, v), true, seen); ok {
			return l, true
		}
		return m.loadedValue(lastChild(s, v), false, seen) // await of what is no promise is the value
	case "call_expression":
		if k, p, ok := m.loadFact(v); ok {
			return loaded{fact: k}, p == promise
		}
		if fn := m.thenCallback(v); promise && fn != noNode {
			if r := m.returned(fn); r != noNode {
				return m.loadedValue(r, false, seen) // import("m").then((m) => m.f)
			}
		}
	case "member_expression":
		if promise || s.k(s.child(v, "property")) != "property_identifier" {
			return loaded{}, false
		}
		if l, ok := m.loadedValue(s.child(v, "object"), false, seen); ok && l.member == "" {
			return loaded{fact: l.fact, member: propName(s, v)}, true
		}
	case "identifier", "shorthand_property_identifier":
		i, bound := m.b.refAt[v]
		if !bound || m.b.refs[i].kind != refBinding || m.b.refs[i].dynamic {
			return loaded{}, false
		}
		return m.loadedIn(m.b.refs[i].binding, promise, seen)
	}
	return loaded{}, false
}

// thenCallback is the function handed to call v of a promise's then as what runs when it is fulfilled (noNode for
// any other call).
func (m *mod) thenCallback(v nid) nid {
	s := m.s
	fn := s.child(v, "function")
	if s.k(fn) != "member_expression" || propName(s, fn) != "then" {
		return noNode
	}
	as := s.children(s.child(v, "arguments"))
	if len(as) == 0 {
		return noNode
	}
	if k := s.k(as[0]); k != "arrow_function" && k != "function_expression" {
		return noNode
	}
	return as[0]
}

// loadedBindings finds the bindings that hold a module, or the export of one, for good. It is done once, before bodies are
// translated (they are concurrently), and for a module that loads none there is nothing to do.
func (m *mod) loadedBindings() {
	m.loadFacts, m.loadedAt = map[uint32]int{}, map[int]loaded{}
	loads := false
	for k, fc := range m.h.Facts {
		if fc.Dynamic {
			continue
		}
		loads = loads || fc.Form == formRequire
		if fc.Form == formDynamicImport {
			loads = true
			m.loadFacts[fc.Start] = k
		}
	}
	if !loads {
		return
	}
	m.requireFact(m.s.root()) // the require facts by their place, read from here on
	for b := range m.b.binds {
		if l, ok := m.loadedIn(b, false, map[int]bool{}); ok {
			m.loadedAt[b] = l
		}
	}
}

// loadedBinding is the module, or the export of one, that binding b holds for good.
func (m *mod) loadedBinding(b int) (loaded, bool) {
	l, ok := m.loadedAt[b]
	return l, ok
}

// loadedIn is loadedBinding, of a promise of it when promise.
func (m *mod) loadedIn(b int, promise bool, seen map[int]bool) (loaded, bool) {
	if seen[b] {
		return loaded{}, false
	}
	seen[b] = true
	defer delete(seen, b)
	bd := &m.b.binds[b]
	if bd.kind != bConst && bd.kind != bLet && bd.kind != bVar && bd.kind != bParam {
		return loaded{}, false
	}
	if v, single := m.heldValue(b); v != noNode {
		if !single {
			return loaded{}, false
		}
		return m.loadedValue(v, promise, seen)
	}
	if bd.written {
		return loaded{}, false
	}
	s := m.s
	at, member := bd.node, ""
	switch p := s.parent[at]; s.k(p) {
	case "object_pattern": // the shorthand { f }
		at, member = p, s.text(at)
	case "pair_pattern":
		if s.child(p, "value") != at || s.k(s.child(p, "key")) == "computed_property_name" {
			return loaded{}, false
		}
		member = propertyName(s, s.child(p, "key"))
		at = s.parent[p]
	}
	l, ok := m.loadedPattern(at, promise, seen)
	if !ok || member == "" {
		return l, ok
	}
	return loaded{fact: l.fact, member: member}, l.member == ""
}

// loadedPattern is what the whole of pattern (or name) at is given: by its declaration, as an element of Promise.all's
// result, or as the parameter of the function that runs when the module's promise is fulfilled.
func (m *mod) loadedPattern(at nid, promise bool, seen map[int]bool) (loaded, bool) {
	s := m.s
	p := s.parent[at]
	switch s.k(p) {
	case "variable_declarator":
		if s.child(p, "name") == at && s.child(p, "value") != noNode {
			return m.loadedValue(s.child(p, "value"), promise, seen)
		}
	case "array_pattern":
		if v, ok := m.allElement(p, at); ok && !promise {
			if l, ok := m.loadedValue(v, true, seen); ok {
				return l, true
			}
			return m.loadedValue(v, false, seen)
		}
	case "required_parameter", "arrow_function":
		fn := p
		if s.k(p) == "required_parameter" {
			if s.child(p, "pattern") != at || s.child(p, "value") != noNode || len(s.children(s.parent[p])) == 0 || s.children(s.parent[p])[0] != p {
				return loaded{}, false
			}
			fn = s.parent[s.parent[p]]
		} else if s.child(p, "parameter") != at {
			return loaded{}, false
		}
		return m.fulfilledWith(fn, promise, seen)
	case "formal_parameters":
		if ps := s.children(p); len(ps) > 0 && ps[0] == at {
			return m.fulfilledWith(s.parent[p], promise, seen)
		}
	}
	return loaded{}, false
}

// fulfilledWith is what function fn is given as its first argument where it is then's callback of a module's promise.
func (m *mod) fulfilledWith(fn nid, promise bool, seen map[int]bool) (loaded, bool) {
	s := m.s
	call := s.parent[s.parent[fn]]
	if promise || s.k(call) != "call_expression" || m.thenCallback(call) != fn {
		return loaded{}, false
	}
	return m.loadedValue(s.child(s.child(call, "function"), "object"), true, seen)
}

// allElement is the expression whose value element at of array pattern p gets in const [a, b] = await Promise.all([x, y]).
func (m *mod) allElement(p, at nid) (nid, bool) {
	s := m.s
	dc := s.parent[p]
	if s.k(dc) != "variable_declarator" || s.child(dc, "name") != p {
		return noNode, false
	}
	aw := s.unwrap(s.child(dc, "value"))
	if s.k(aw) != "await_expression" {
		return noNode, false
	}
	call := s.unwrap(lastChild(s, aw))
	if s.k(call) != "call_expression" || s.text(s.child(call, "function")) != "Promise.all" {
		return noNode, false
	}
	as := s.children(s.child(call, "arguments"))
	if len(as) != 1 || s.k(as[0]) != "array" {
		return noNode, false
	}
	pos, ok := s.elementOf(p, at)
	if !ok {
		return noNode, false
	}
	return s.elementAt(as[0], pos)
}

// elementOf is the position of element at in array (pattern) list, holes counted; false past a spread.
func (s *syntax) elementOf(list, at nid) (int, bool) {
	pos := 0
	for _, c := range s.withTokens(list) {
		switch {
		case c == at:
			return pos, true
		case s.k(c) == ",":
			pos++
		case s.k(c) == "spread_element" || s.k(c) == "rest_pattern":
			return 0, false
		}
	}
	return 0, false
}

// withTokens are n's children but its comments.
func (s *syntax) withTokens(n nid) []nid {
	var out []nid
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.flags[c]&nExtra == 0 {
			out = append(out, c)
		}
	}
	return out
}

// elementAt is the element of array list at position at, holes counted; false past a spread.
func (s *syntax) elementAt(list nid, at int) (nid, bool) {
	for _, c := range s.children(list) {
		if s.k(c) == "spread_element" {
			return noNode, false
		}
		if pos, ok := s.elementOf(list, c); ok && pos == at {
			return c, true
		}
	}
	return noNode, false
}

// loadedName is what l takes from its module, as an import binds it.
func (m *mod) loadedName(l loaded) string {
	switch {
	case l.member != "":
		return l.member
	case m.h.Facts[l.fact].Form == formRequire:
		return "module"
	}
	return "*"
}

// loadedPlace is l as an import binding's place (globalPlace).
func (f *fn) loadedPlace(l loaded) place {
	name := f.m.loadedName(l)
	t := f.w.importNamed(l.fact, name)
	pl := place{kind: plImport, sym: t.sym, prov: t.prov(), decl: -1, held: t.held, module: name == "module"}
	if c, ok := f.w.importCodeNamed(l.fact, name, t); ok {
		pl.typed, pl.sym, pl.held = t.sym, c.sym, c.held
	}
	return pl
}

// readPlace is where a read of binding b finds its value: placeOf, or the module's export that b holds for good.
func (f *fn) readPlace(b int) place {
	pl := f.placeOf(b)
	if pl.kind == plImport || pl.kind == plClass {
		return pl
	}
	if l, ok := f.m.loadedBinding(b); ok {
		return f.loadedPlace(l)
	}
	return pl
}

// loadedMember is the declaring identity of member name of what obj gives, where obj is an expression (no name) that gives a
// module loaded in place: (await import("m")).f.
func (f *fn) loadedMember(obj nid, name string) (translate.SymSpec, model.Provenance, bool) {
	if f.s.k(obj) == "identifier" {
		return translate.SymSpec{}, model.Provenance{}, false
	}
	l, ok := f.m.loadedValue(obj, false, map[int]bool{})
	if !ok || l.member != "" {
		return translate.SymSpec{}, model.Provenance{}, false
	}
	return f.requireMember(f.loadedPlace(l), l.fact, name)
}

// loadLine describes load fact k to a callable that holds it: the module and the surface it exports.
func (m *mod) loadLine(k int, w *fragWriter) string {
	path := w.sc.factModule(m, k)
	line := "load " + strconv.Quote(m.h.Facts[k].Spec) + " -> " + path
	if sf := w.sc.of(path); sf != nil {
		line += fmt.Sprintf(" %x", sf.hash)
	}
	return line
}
