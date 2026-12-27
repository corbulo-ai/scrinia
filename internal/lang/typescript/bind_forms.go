package typescript

// forHead declares a for statement's head in its scope h: let and const there are bound afresh per iteration,
// var goes to the function; the body is a block of its own.
func (bd *binder) forHead(n nid, h, fn int) {
	s := bd.s
	if s.k(n) == "for_in_statement" {
		kind := s.child(n, "kind")
		if left := s.child(n, "left"); left != noNode && kind != noNode {
			k := map[string]bindKind{"var": bVar, "let": bLet, "const": bConst}[s.text(kind)]
			target := h
			if k == bVar {
				target = fn
			}
			for _, id := range bd.patternNames(left) {
				bd.bind(id, k, target, s.start[n])
				if k != bVar {
					bd.b.binds[len(bd.b.binds)-1].perIteration = true
				}
			}
		}
	}
	for _, c := range s.children(n) {
		if s.fieldName(c) == "initializer" && s.k(c) == "lexical_declaration" {
			before := len(bd.b.binds)
			bd.variables(c, h, fn)
			for i := before; i < len(bd.b.binds); i++ {
				bd.b.binds[i].perIteration = true
			}
			continue
		}
		bd.declare(c, h, fn)
	}
}

// variables declares a var, let, const or using declaration's names (var in the function scope) and walks its
// initialisers.
func (bd *binder) variables(n nid, sc, fn int) {
	s := bd.s
	k, target := bVar, fn
	switch s.k(n) {
	case "lexical_declaration":
		k, target = bLet, sc
		if kind := s.child(n, "kind"); kind != noNode && s.text(kind) == "const" {
			k = bConst
		}
	case "using_declaration":
		k, target = bUsing, sc
	}
	for _, d := range s.children(n) {
		if s.k(d) != "variable_declarator" {
			bd.declare(d, sc, fn)
			continue
		}
		for _, id := range bd.patternNames(s.child(d, "name")) {
			bd.bind(id, k, target, s.end[d])
		}
		bd.declare(d, sc, fn)
	}
}

// imports binds an import statement's or import alias's local names at module scope.
func (bd *binder) imports(n nid, sc int) {
	s := bd.s
	if s.k(n) == "import_alias" {
		if ch := s.children(n); len(ch) > 0 && s.k(ch[0]) == "identifier" {
			bd.bind(ch[0], bImport, sc, s.start[n])
		}
		return
	}
	for _, c := range s.children(n) {
		switch s.k(c) {
		case "import_clause":
			for _, x := range s.children(c) {
				switch s.k(x) {
				case "identifier":
					bd.bind(x, bImport, sc, s.start[n])
				case "namespace_import":
					for _, id := range s.children(x) {
						bd.bind(id, bImport, sc, s.start[n])
					}
				case "named_imports":
					for _, sp := range s.children(x) {
						if s.k(sp) != "import_specifier" {
							continue
						}
						local := s.child(sp, "alias")
						if local == noNode {
							local = s.child(sp, "name")
						}
						bd.bind(local, bImport, sc, s.start[n])
					}
				}
			}
		case "import_require_clause":
			if ch := s.children(c); len(ch) > 0 && s.k(ch[0]) == "identifier" {
				bd.bind(ch[0], bImport, sc, s.start[n])
			}
		}
	}
}

// namespace declares a namespace (namespace A.B binds A here and B inside A) or an ambient module, and its body in
// a namespace scope.
func (bd *binder) namespace(n nid, sc int) {
	s := bd.s
	name := s.child(n, "name")
	inner := sc
	switch s.k(name) {
	case "identifier":
		bd.bind(name, bNamespace, sc, s.start[n])
		inner = bd.newScope(scNamespace, n, sc, s.text(name))
	case "nested_identifier":
		parts := bd.nestedParts(name)
		for i, p := range parts {
			bd.bind(p, bNamespace, inner, s.start[n])
			at := n
			if i < len(parts)-1 {
				at = p
			}
			inner = bd.newScope(scNamespace, at, inner, s.text(p))
		}
	default:
		inner = bd.newScope(scNamespace, n, sc, s.text(name))
	}
	if body := s.child(n, "body"); body != noNode {
		bd.rest(body, inner, inner)
	}
}

// nestedParts are the identifiers of a dotted name A.B.C in order.
func (bd *binder) nestedParts(n nid) []nid {
	s := bd.s
	switch s.k(n) {
	case "identifier", "property_identifier":
		return []nid{n}
	case "nested_identifier", "member_expression":
		var out []nid
		for _, c := range s.children(n) {
			out = append(out, bd.nestedParts(c)...)
		}
		return out
	}
	return nil
}

// patternNames are the identifiers a binding pattern binds, in source order.
func (bd *binder) patternNames(n nid) []nid {
	s := bd.s
	if n == noNode {
		return nil
	}
	switch s.k(n) {
	case "identifier", "shorthand_property_identifier_pattern", "undefined":
		return []nid{n}
	case "pair_pattern":
		return bd.patternNames(s.child(n, "value"))
	case "assignment_pattern", "object_assignment_pattern":
		return bd.patternNames(s.child(n, "left"))
	case "object_pattern", "array_pattern", "rest_pattern":
		var out []nid
		for _, c := range s.children(n) {
			out = append(out, bd.patternNames(c)...)
		}
		return out
	}
	return nil
}
