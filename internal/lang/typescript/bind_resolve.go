package typescript

import "unicode"

// resolver2 is pass B: it walks the file again in the scopes pass A made and resolves every occurrence.
type resolver2 struct {
	*binder
	labels []struct {
		name string
		node nid
	}
}

// patternKinds are the nodes of a destructuring pattern between an identifier and the pattern's root.
var patternKinds = map[string]bool{"object_pattern": true, "array_pattern": true, "pair_pattern": true,
	"assignment_pattern": true, "object_assignment_pattern": true, "rest_pattern": true}

// declNames are the (parent kind, field) pairs where an identifier or type name declares rather than refers.
var declNames = map[[2]string]bool{
	{"function_declaration", "name"}: true, {"generator_function_declaration", "name"}: true,
	{"function_expression", "name"}: true, {"generator_function", "name"}: true, {"function_signature", "name"}: true,
	{"class_declaration", "name"}: true, {"abstract_class_declaration", "name"}: true, {"class", "name"}: true,
	{"interface_declaration", "name"}: true, {"type_alias_declaration", "name"}: true, {"type_parameter", "name"}: true,
	{"mapped_type_clause", "name"}: true, {"enum_declaration", "name"}: true, {"internal_module", "name"}: true,
	{"module", "name"}: true, {"arrow_function", "parameter"}: true, {"import_specifier", "name"}: true,
	{"import_specifier", "alias"}: true, {"export_specifier", "alias"}: true, {"nested_type_identifier", "name"}: true,
	{"enum_assignment", "name"}: true, {"index_signature", "name"}: true, {"required_parameter", "name"}: true,
	{"optional_parameter", "name"}: true, {"labeled_statement", "label"}: true,
}

// walk resolves the occurrences under n in scope sc.
func (r *resolver2) walk(n nid, sc int) {
	s := r.s
	if s.flags[n]&(nError|nExtra) != 0 {
		return
	}
	if i, ok := r.b.scopeAt[n]; ok && n != s.root() {
		sc = i
	}
	switch k := s.k(n); k {
	case "identifier", "shorthand_property_identifier", "shorthand_property_identifier_pattern", "undefined", "type_identifier":
		r.occurrence(n, sc)
		return
	case "this":
		r.this(n, sc)
		return
	case "property_identifier", "private_property_identifier", "meta_property", "statement_identifier", "jsx_closing_element":
		return
	case "export_statement":
		if s.child(n, "source") != noNode {
			return // export … from names the other module's members
		}
	case "import_statement", "import_alias":
		if k == "import_alias" {
			ch := s.children(n)
			if len(ch) == 2 {
				r.walk(ch[1], sc)
			}
		}
		return
	case "labeled_statement":
		r.labels = append(r.labels, struct {
			name string
			node nid
		}{s.text(s.child(n, "label")), n})
		for _, c := range s.children(n) {
			r.walk(c, sc)
		}
		r.labels = r.labels[:len(r.labels)-1]
		return
	case "break_statement", "continue_statement":
		if l := s.firstOfKind(n, "statement_identifier"); l != noNode {
			for i := len(r.labels) - 1; i >= 0; i-- {
				if r.labels[i].name == s.text(l) {
					r.b.labels = append(r.b.labels, label{use: l, target: r.labels[i].node})
					break
				}
			}
		}
		return
	case "nested_identifier":
		if s.k(s.parent[n]) == "internal_module" || s.k(s.parent[n]) == "module" {
			return
		}
		if parts := r.nestedParts(n); len(parts) > 0 {
			r.occurrence(parts[0], sc)
		}
		return
	case "member_expression":
		if p := s.k(s.parent[n]); p == "jsx_opening_element" || p == "jsx_self_closing_element" || p == "nested_identifier" {
			if parts := r.nestedParts(n); len(parts) > 0 {
				r.occurrence(parts[0], sc)
			}
			return
		}
	}
	for _, c := range s.children(n) {
		r.walk(c, sc)
	}
}

// occurrence resolves one identifier occurrence, unless it declares a name or is no reference at all.
func (r *resolver2) occurrence(n nid, sc int) {
	s := r.s
	p := s.parent[n]
	pk, f := s.k(p), s.fieldName(n)
	if declNames[[2]string{pk, f}] {
		return
	}
	if (pk == "jsx_opening_element" || pk == "jsx_self_closing_element") && f == "name" {
		if t := s.text(n); t == "" || !unicode.IsUpper(rune(t[0])) {
			return // an intrinsic element is a string tag
		}
	}
	if pk == "export_specifier" && f == "name" {
		r.add(n, sc, spValue|spType, false)
		return
	}
	if pk == "import_require_clause" || pk == "namespace_import" || pk == "import_clause" {
		return
	}
	write, inPattern, declared := r.position(n)
	if inPattern && declared {
		return
	}
	if _, ok := r.b.bindAt[n]; ok {
		return // a binding's own name (a parameter, a catch parameter, an enum member)
	}
	space := spValue
	if s.k(n) == "type_identifier" {
		space = spType
	}
	r.add(n, sc, space, write)
}

// position reports whether an identifier is assigned, and whether it sits in a destructuring pattern that
// declares (a declarator, a parameter, a catch parameter, a for head with a kind) rather than assigns.
func (r *resolver2) position(n nid) (write, inPattern, declared bool) {
	s := r.s
	c, p := n, s.parent[n]
	for p != noNode && patternKinds[s.k(p)] {
		if (s.k(p) == "assignment_pattern" || s.k(p) == "object_assignment_pattern") && s.fieldName(c) == "right" {
			return false, false, false // a default value is read
		}
		if s.k(p) == "pair_pattern" && s.fieldName(c) == "key" {
			return false, false, false
		}
		inPattern = true
		c, p = p, s.parent[p]
	}
	switch pk, f := s.k(p), s.fieldName(c); {
	case pk == "assignment_expression" && f == "left" && s.token(p, "using"):
		return false, true, true
	case (pk == "assignment_expression" || pk == "augmented_assignment_expression") && f == "left":
		return true, inPattern, false
	case pk == "update_expression":
		return true, inPattern, false
	case pk == "for_in_statement" && f == "left":
		if s.child(p, "kind") != noNode {
			return false, true, true
		}
		return true, inPattern, false
	case pk == "variable_declarator" && f == "name", pk == "catch_clause" && f == "parameter",
		(pk == "required_parameter" || pk == "optional_parameter") && f == "pattern":
		return false, true, true
	}
	return false, inPattern, false
}

// add records a reference of name n in the given space from scope sc.
func (r *resolver2) add(n nid, sc int, space uint8, write bool) {
	s := r.s
	name := s.text(n)
	rf := ref{node: n, name: name, scope: sc, write: write, typ: space == spType}
	if i, ok := r.b.lookup(sc, name, space); ok {
		rf.kind, rf.binding = refBinding, i
		bd := &r.b.binds[i]
		if write {
			bd.written = true
		}
		if !rf.typ && bd.kind.tdzKind() {
			switch {
			case r.b.functionContext(sc) == r.b.functionContext(bd.scope) &&
				(s.start[n] < bd.initEnd || s.start[n] >= bd.dflt[0] && s.start[n] < bd.dflt[1]):
				rf.tdz = true
			case s.start[n] < s.start[bd.node]:
				rf.tdzOpen = true
			}
		}
	} else if name == "arguments" && !rf.typ {
		rf.kind, rf.scope = refArguments, r.argumentsScope(sc)
		if rf.scope < 0 {
			rf.kind, rf.scope = refGlobal, sc
		}
	} else {
		rf.kind = refGlobal
	}
	r.b.refAt[n] = len(r.b.refs)
	r.b.refs = append(r.b.refs, rf)
}

// this resolves a this to the scope that provides it: the nearest function, class body (field initialisers and
// static blocks), namespace or the module; arrows have none of their own.
func (r *resolver2) this(n nid, sc int) {
	if r.s.k(r.s.parent[n]) == "required_parameter" {
		return // a this parameter declares the receiver's type
	}
	for p := sc; p >= 0; p = r.b.scopes[p].parent {
		switch r.b.scopes[p].kind {
		case scFunction, scClass, scNamespace, scModule:
			r.b.refAt[n] = len(r.b.refs)
			r.b.refs = append(r.b.refs, ref{node: n, name: "this", kind: refThis, scope: p})
			return
		}
	}
}

// argumentsScope is the function whose implicit arguments object an unbound arguments names (-1 at module level).
func (r *resolver2) argumentsScope(sc int) int {
	for p := sc; p >= 0; p = r.b.scopes[p].parent {
		switch r.b.scopes[p].kind {
		case scFunction:
			return p
		case scClass, scModule:
			return -1
		}
	}
	return -1
}

// finish marks run-time name lookup: a direct eval (a call of the unbound eval) makes its var scope dynamic, a
// with body is; every reference made inside a dynamic scope, and every binding such a scope can see, is open.
func (r *resolver2) finish() {
	s, b := r.s, r.b
	for i := range b.refs {
		rf := &b.refs[i]
		if rf.kind != refGlobal || rf.name != "eval" {
			continue
		}
		p := s.parent[rf.node]
		if s.k(p) != "call_expression" || s.child(p, "function") != rf.node {
			continue
		}
		for sc := rf.scope; sc >= 0; sc = b.scopes[sc].parent {
			if k := b.scopes[sc].kind; k == scFunction || k == scArrow || k == scModule || k == scNamespace {
				b.scopes[sc].dynamic = true
				break
			}
		}
	}
	dyn := make([]bool, len(b.scopes)) // a dynamic scope at or above
	for i := range b.scopes {
		dyn[i] = b.scopes[i].dynamic || (b.scopes[i].parent >= 0 && dyn[b.scopes[i].parent])
	}
	for i := range b.refs {
		if rf := &b.refs[i]; rf.kind != refThis && dyn[rf.scope] {
			rf.dynamic = true
		}
	}
	visible := make([]bool, len(b.scopes)) // a scope some dynamic scope can see
	for i := range b.scopes {
		if b.scopes[i].dynamic {
			for p := i; p >= 0; p = b.scopes[p].parent {
				visible[p] = true
			}
		}
	}
	for i := range b.binds {
		if visible[b.binds[i].scope] {
			b.binds[i].dynamic = true
		}
	}
}
