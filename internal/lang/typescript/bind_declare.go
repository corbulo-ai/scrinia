package typescript

import "sort"

// binder builds a file's bindings: pass A creates the scopes and declares every binding where the language puts
// it (var and functions hoisted, let/const/class in their block), pass B resolves every occurrence.
type binder struct {
	s *syntax
	b *bindings
}

// bindFile runs phase B over a file.
func bindFile(s *syntax) *bindings {
	bd := &binder{s: s, b: &bindings{scopeAt: map[nid]int{}, bindAt: map[nid]int{}, refAt: map[nid]int{}, byName: map[scopeName][]int{}}}
	m := bd.newScope(scModule, s.root(), -1, "")
	for _, c := range s.children(s.root()) {
		bd.declare(c, m, m)
	}
	bd.sortBindings()
	r := &resolver2{binder: bd}
	r.walk(s.root(), m)
	r.finish()
	return bd.b
}

func (bd *binder) newScope(k scopeKind, n nid, parent int, name string) int {
	bd.b.scopes = append(bd.b.scopes, scope{kind: k, node: n, parent: parent, name: name, dynamic: k == scWith})
	i := len(bd.b.scopes) - 1
	bd.b.scopeAt[n] = i
	return i
}

// bind declares the name node n in scope sc; a name already bound there in the same space is one binding (a
// var or function redeclared).
func (bd *binder) bind(n nid, k bindKind, sc int, initEnd uint32) {
	if n == noNode {
		return
	}
	name := bd.s.text(n)
	if j, ok := bd.b.in(sc, name, spacesOf(k)); ok && (k == bVar || k == bFunction) && !bd.b.binds[j].own {
		bd.b.bindAt[n] = j
		// an overloaded function's signatures come before its implementation and declare no value: the binding is
		// the implementation's, the function the scope's entry creates (hoist), whichever signature named it first
		if old := &bd.b.binds[j]; k == bFunction && old.kind == bFunction && bd.s.k(bd.s.parent[old.node]) == "function_signature" &&
			bd.s.k(bd.s.parent[n]) != "function_signature" {
			old.node = n
		}
		return
	}
	bd.b.binds = append(bd.b.binds, bound{name: name, kind: k, scope: sc, node: n, initEnd: initEnd})
	i := len(bd.b.binds) - 1
	bd.b.bindAt[n] = i
	key := scopeName{sc, name}
	bd.b.byName[key] = append(bd.b.byName[key], i)
}

// sortBindings renumbers the bindings in source order of their names.
func (bd *binder) sortBindings() {
	b := bd.b
	order := make([]int, len(b.binds))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return bd.s.start[b.binds[order[i]].node] < bd.s.start[b.binds[order[j]].node] })
	newIx := make([]int, len(order))
	binds := make([]bound, len(order))
	for to, from := range order {
		newIx[from], binds[to] = to, b.binds[from]
	}
	b.binds = binds
	for n, i := range b.bindAt {
		b.bindAt[n] = newIx[i]
	}
	for k, is := range b.byName {
		for j := range is {
			is[j] = newIx[is[j]]
		}
		b.byName[k] = is
	}
}

// functionLike are the kinds whose parameters and body form a function scope.
var functionLike = map[string]scopeKind{"function_declaration": scFunction, "generator_function_declaration": scFunction,
	"function_expression": scFunction, "generator_function": scFunction, "function_signature": scFunction,
	"method_definition": scFunction, "method_signature": scFunction, "abstract_method_signature": scFunction,
	"arrow_function": scArrow, "function_type": scType, "constructor_type": scType, "call_signature": scType,
	"construct_signature": scType}

// declare walks n in lexical scope sc and var scope fn.
func (bd *binder) declare(n nid, sc, fn int) {
	s := bd.s
	if s.flags[n]&(nError|nExtra) != 0 {
		return
	}
	k := s.k(n)
	if fk, ok := functionLike[k]; ok {
		name := s.child(n, "name")
		if k == "function_declaration" || k == "generator_function_declaration" || k == "function_signature" {
			bd.bind(name, bFunction, sc, s.start[n])
		}
		label := ""
		if name != noNode {
			label = s.text(name)
		}
		f := bd.newScope(fk, n, sc, label)
		if (k == "function_expression" || k == "generator_function") && name != noNode {
			bd.bind(name, bFunction, f, s.start[n])
			bd.b.binds[bd.b.bindAt[name]].own = true
		}
		bd.function(n, f)
		return
	}
	switch k {
	case "class_declaration", "abstract_class_declaration", "class":
		name := s.child(n, "name")
		label := ""
		if name != noNode {
			label = s.text(name)
		}
		if k != "class" {
			bd.bind(name, bClass, sc, s.end[n])
		}
		cs := bd.newScope(scClass, n, sc, label)
		if k == "class" {
			bd.bind(name, bClass, cs, s.start[n])
		}
		bd.typeParams(n, cs)
		bd.rest(n, cs, cs, "name", "type_parameters")
	case "class_static_block":
		bd.rest(n, bd.newScope(scFunction, n, sc, "static"), -1)
	case "statement_block":
		if s.k(s.parent[n]) == "ambient_declaration" {
			bd.rest(n, bd.newScope(scNamespace, n, sc, "global"), -1)
			return
		}
		b := bd.newScope(scBlock, n, sc, "")
		bd.rest(n, b, fn)
	case "switch_body":
		bd.rest(n, bd.newScope(scBlock, n, sc, ""), fn)
	case "for_statement", "for_in_statement":
		bd.forHead(n, bd.newScope(scFor, n, sc, ""), fn)
	case "catch_clause":
		c := bd.newScope(scCatch, n, sc, "")
		for _, id := range bd.patternNames(s.child(n, "parameter")) {
			bd.bind(id, bCatch, c, s.start[n])
		}
		for _, ch := range s.children(n) {
			if s.k(ch) == "statement_block" {
				bd.rest(ch, c, fn)
			} else {
				bd.declare(ch, c, fn)
			}
		}
	case "with_statement":
		for _, ch := range s.children(n) {
			if s.fieldName(ch) == "body" {
				bd.declare(ch, bd.newScope(scWith, ch, sc, ""), fn)
			} else {
				bd.declare(ch, sc, fn)
			}
		}
	case "variable_declaration", "lexical_declaration", "using_declaration":
		bd.variables(n, sc, fn)
	case "import_statement", "import_alias":
		bd.imports(n, sc)
	case "enum_declaration":
		bd.bind(s.child(n, "name"), bEnum, sc, s.start[n])
		es := bd.newScope(scEnum, n, sc, s.text(s.child(n, "name")))
		if body := s.child(n, "body"); body != noNode {
			for _, m := range s.children(body) {
				name := m
				if s.k(m) == "enum_assignment" {
					name = s.child(m, "name")
				}
				bd.bind(name, bMember, es, s.end[m])
				bd.declare(m, es, fn)
			}
		}
	case "internal_module", "module":
		bd.namespace(n, sc)
	case "interface_declaration", "type_alias_declaration":
		bd.bind(s.child(n, "name"), bType, sc, s.start[n])
		ts := bd.newScope(scType, n, sc, s.text(s.child(n, "name")))
		bd.typeParams(n, ts)
		bd.rest(n, ts, fn, "name", "type_parameters")
	case "index_signature":
		if mc := s.firstOfKind(n, "mapped_type_clause"); mc != noNode {
			ts := bd.newScope(scType, n, sc, "")
			bd.bind(s.child(mc, "name"), bTypeParam, ts, s.start[n])
			bd.rest(n, ts, fn)
			return
		}
		bd.rest(n, sc, fn)
	case "conditional_type":
		ts := bd.newScope(scType, n, sc, "")
		bd.inferNames(s.child(n, "right"), ts)
		bd.rest(n, ts, fn)
	default:
		bd.rest(n, sc, fn)
	}
}

// rest declares n's children except those in the skipped fields; a negative fn makes the scope its own var scope.
func (bd *binder) rest(n nid, sc, fn int, skip ...string) {
	if fn < 0 {
		fn = sc
	}
	for _, c := range bd.s.children(n) {
		if inList(skip, bd.s.fieldName(c)) {
			continue
		}
		bd.declare(c, sc, fn)
	}
}

func inList(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// function declares a function-like node's type parameters and parameters in its scope f, then its body (a
// function body block is the function's scope, not a block of its own).
func (bd *binder) function(n nid, f int) {
	s := bd.s
	bd.typeParams(n, f)
	if p := s.child(n, "parameter"); p != noNode {
		bd.bind(p, bParam, f, s.start[n])
	}
	for _, c := range s.children(n) {
		switch s.fieldName(c) {
		case "name", "type_parameters", "parameter":
		case "parameters":
			for _, p := range s.children(c) {
				bd.parameter(p, f)
			}
		case "body":
			if s.k(c) == "statement_block" {
				bd.rest(c, f, f)
			} else {
				bd.declare(c, f, f)
			}
		default:
			bd.declare(c, f, f)
		}
	}
}

// parameter binds a formal parameter's names (a this parameter binds none) and walks its default and type.
func (bd *binder) parameter(p nid, f int) {
	s := bd.s
	pat := s.child(p, "pattern")
	if pat == noNode && s.k(p) == "identifier" {
		pat = p // the javascript grammar's plain parameter
	}
	if pat == noNode && (s.k(p) == "object_pattern" || s.k(p) == "array_pattern" || s.k(p) == "assignment_pattern" || s.k(p) == "rest_pattern") {
		pat = p
	}
	if pat != noNode && s.k(pat) != "this" {
		dflt := s.child(p, "value")
		if s.k(p) == "assignment_pattern" {
			dflt = s.child(p, "right")
		}
		for _, id := range bd.patternNames(pat) {
			bd.bind(id, bParam, f, paramInitEnd(s, id))
			if i, ok := bd.b.bindAt[id]; ok && dflt != noNode {
				bd.b.binds[i].dflt = [2]uint32{s.start[dflt], s.end[dflt]}
			}
		}
	}
	bd.declare(p, f, f)
}

// paramInitEnd is where a parameter name is initialised: after its own element of the pattern, with that
// element's default (ECMA-262 IteratorBindingInitialization runs the parameters and their patterns left to
// right).
func paramInitEnd(s *syntax, id nid) uint32 {
	if p := s.parent[id]; s.child(p, "left") == id || s.child(p, "pattern") == id {
		return s.end[p]
	}
	return s.end[id]
}

// typeParams binds a declaration's type parameters in scope sc.
func (bd *binder) typeParams(n nid, sc int) {
	tp := bd.s.child(n, "type_parameters")
	if tp == noNode {
		return
	}
	for _, p := range bd.s.children(tp) {
		bd.bind(bd.s.child(p, "name"), bTypeParam, sc, bd.s.start[p])
		bd.declare(p, sc, sc)
	}
}

// inferNames binds the infer T names of a conditional type's extends clause.
func (bd *binder) inferNames(n nid, sc int) {
	if n == noNode {
		return
	}
	if bd.s.k(n) == "infer_type" {
		if ch := bd.s.children(n); len(ch) > 0 {
			bd.bind(ch[0], bTypeParam, sc, bd.s.start[n])
		}
	}
	for _, c := range bd.s.children(n) {
		bd.inferNames(c, sc)
	}
}
