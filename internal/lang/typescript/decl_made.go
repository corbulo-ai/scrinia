package typescript

// The type of a const that has no annotation, where its initialiser states it by itself (TypeScript's checker getTypeOfInitializer): new C(), x as T,
// a call of a function or a static method of the file whose result is stated, or that gives one of these itself, a choice between two of one type.
// Another module that imports the const reads it from here. An initialiser whose type needs more than the file's own text leaves the const untyped.

// madeDepth ends names that are defined by each other.
const madeDepth = 8

// madeType is how the type of expression n is built, and from which node: tyNode of a type, or tyNew of a new expression. tyNone: it is not stated.
func (w *declWalker) madeType(n nid, depth int) (typeHow, nid) {
	s := w.s
	if n == noNode || depth > madeDepth {
		return tyNone, noNode
	}
	n = s.unwrapParens(n)
	switch s.k(n) {
	case "as_expression":
		ch := s.children(n)
		if len(ch) < 2 {
			return tyNone, noNode // as const
		}
		return tyNode, ch[1]
	case "satisfies_expression", "non_null_expression":
		return w.madeType(s.children(n)[0], depth+1)
	case "new_expression":
		if c := s.unwrapParens(s.child(n, "constructor")); s.k(c) == "identifier" && s.child(n, "type_arguments") == noNode {
			return tyNew, n
		}
	case "ternary_expression":
		return w.oneType(s.child(n, "consequence"), s.child(n, "alternative"), depth)
	case "binary_expression":
		switch l := s.child(n, "left"); s.text(s.child(n, "operator")) {
		case "??", "||":
			if onGlobal(s, l) { // globalThis.db ?? new Client(): what was put there by an earlier load of the file
				return w.madeType(s.child(n, "right"), depth+1)
			}
			return w.oneType(l, s.child(n, "right"), depth)
		}
	case "identifier":
		if d := w.fileNames()[s.text(n)]; s.k(d) == "variable_declarator" {
			return w.declaredType(d, depth)
		}
	case "call_expression":
		switch fn := s.unwrapParens(s.child(n, "function")); s.k(fn) {
		case "identifier":
			return w.resultType(w.fileNames()[s.text(fn)], depth)
		case "member_expression":
			obj, name := s.unwrapParens(s.child(fn, "object")), propName(s, fn)
			if name == extendsClient {
				return w.madeType(obj, depth+1)
			}
			if c := w.fileNames()[s.text(obj)]; s.k(obj) == "identifier" && s.k(c) == "class_declaration" {
				for _, m := range s.children(s.child(c, "body")) {
					if s.k(m) == "method_definition" && s.text(s.child(m, "name")) == name && s.tokenBefore(m, "static", "name") {
						return w.resultType(m, depth)
					}
				}
			}
		}
	}
	return tyNone, noNode
}

// extendsClient is the method of a database's generated client that gives the client with something added to what its calls do (generated_client.go).
const extendsClient = "$extends"

// declaredType is the type of a variable that declarator d declares: its annotation, or, of a const, what its initialiser states.
func (w *declWalker) declaredType(d nid, depth int) (typeHow, nid) {
	if how, t := annotated(w.s, d); how != tyNone {
		return how, t
	}
	if w.s.text(w.s.child(w.s.parent[d], "kind")) != "const" {
		return tyNone, noNode
	}
	return w.madeType(w.s.child(d, "value"), depth+1)
}

// resultType is the type that function node fn states for its result, or that the one value it returns states. d may be the declarator of a const
// that holds a function.
func (w *declWalker) resultType(fn nid, depth int) (typeHow, nid) {
	s := w.s
	if s.k(fn) == "variable_declarator" {
		if how, _ := annotated(s, fn); how != tyNone {
			return tyNone, noNode
		}
		fn = s.unwrapParens(s.child(fn, "value"))
	}
	switch s.k(fn) {
	case "function_declaration", "function_expression", "arrow_function", "method_definition":
	default:
		return tyNone, noNode
	}
	if s.tokenBefore(fn, "async", "body") || s.child(fn, "type_parameters") != noNode {
		return tyNone, noNode
	}
	if r := s.child(fn, "return_type"); r != noNode {
		if s.k(r) != "type_annotation" {
			return tyNone, noNode // a guard, an assertion
		}
		return tyNode, lastChild(s, r)
	}
	body := s.child(fn, "body")
	if s.k(body) != "statement_block" {
		return w.madeType(body, depth+1)
	}
	var value nid = noNode
	for _, st := range s.children(body) {
		switch s.k(st) {
		case "return_statement":
			value = lastChild(s, st)
		case "if_statement", "switch_statement", "try_statement", "for_statement", "for_in_statement", "while_statement", "do_statement", "labeled_statement":
			if w.returns(st) {
				return tyNone, noNode // more than one
			}
		}
	}
	if v := s.unwrapParens(value); value != noNode && s.k(v) == "identifier" { // const client = new C(); …; return client
		for _, st := range s.children(body) {
			if s.k(st) != "lexical_declaration" {
				continue
			}
			for _, d := range s.children(st) {
				if s.k(d) == "variable_declarator" && s.text(s.child(d, "name")) == s.text(v) {
					return w.declaredType(d, depth)
				}
			}
		}
	}
	return w.madeType(value, depth+1)
}

// returns reports whether statement n returns from the function that it stands in.
func (w *declWalker) returns(n nid) bool {
	s := w.s
	switch s.k(n) {
	case "return_statement":
		return true
	case "function_declaration", "function_expression", "arrow_function", "method_definition", "class_declaration", "class":
		return false
	}
	for _, c := range s.children(n) {
		if w.returns(c) {
			return true
		}
	}
	return false
}

// oneType is the type of a choice between expressions a and b: theirs, where both state the same.
func (w *declWalker) oneType(a, b nid, depth int) (typeHow, nid) {
	s := w.s
	ha, na := w.madeType(a, depth+1)
	hb, nb := w.madeType(b, depth+1)
	name := func(h typeHow, n nid) string {
		if h == tyNew {
			return s.text(s.child(n, "constructor"))
		}
		return s.text(n)
	}
	if ha == tyNone || hb == tyNone || name(ha, na) != name(hb, nb) {
		return tyNone, noNode
	}
	return ha, na
}

// onGlobal reports a member of the global object, or of one that is said to have it: (globalThis as { db?: Client }).db.
func onGlobal(s *syntax, n nid) bool {
	n = s.unwrapParens(n)
	if s.k(n) != "member_expression" {
		return false
	}
	o := s.unwrapParens(s.child(n, "object"))
	for s.k(o) == "as_expression" {
		o = s.unwrapParens(s.children(o)[0])
	}
	if s.k(o) == "identifier" {
		name := s.text(o)
		return name == "globalThis" || name == "global"
	}
	return false
}

// fileNames are the functions, classes and variables that the file declares at its top, by name.
func (w *declWalker) fileNames() map[string]nid {
	if w.topNames != nil {
		return w.topNames
	}
	s := w.s
	w.topNames = map[string]nid{}
	for _, st := range s.children(s.root()) {
		if s.k(st) == "export_statement" {
			if d := s.child(st, "declaration"); d != noNode {
				st = d
			}
		}
		switch s.k(st) {
		case "function_declaration", "class_declaration":
			w.topNames[s.text(s.child(st, "name"))] = st
		case "lexical_declaration", "variable_declaration":
			for _, d := range s.children(st) {
				if s.k(d) == "variable_declarator" && s.k(s.child(d, "name")) == "identifier" {
					w.topNames[s.text(s.child(d, "name"))] = d
				}
			}
		}
	}
	return w.topNames
}
