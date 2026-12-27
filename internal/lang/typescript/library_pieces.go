package typescript

import "strings"

// A library file is declared only as far as the repository's code needs it (library_needs.go). Its syntax is cut
// into pieces: each statement of the file, each statement of a namespace or ambient module body, and each specifier
// of an import or export clause. A piece states the names it declares (it is kept when one is needed) and the
// identifiers it holds (what is needed once it is kept); a piece that declares no name a consumer could select — an
// export assignment, an expression statement, a global augmentation — is always kept.

// span is a byte range of a file.
type span struct{ start, end uint32 }

// libPiece is one piece of a library file.
type libPiece struct {
	at     span
	always bool     // kept whatever is needed
	names  []string // the names it declares: kept when one is needed
	idents []string // the identifiers it holds outside function bodies: needed once it is kept
	// parts are the pieces inside it. Of a namespace or ambient module body (clause false) they are narrowed when the
	// piece is kept; of an import or export clause (clause true) they are its specifiers, and the piece is kept
	// exactly when one of them is.
	parts  []*libPiece
	clause bool
	// members are a class's or an interface's members: kept with it when the repository may select them
	// (libNeeds.selected), else overwritten with their separator. selectable marks a namespace, whose statements are
	// kept with it the same way (as well as by name).
	members    []*libPiece
	member     bool
	selectable bool
	// star is the specifier of an export * from statement: kept once the module it names provides a needed name
	star string
	// reexport marks an always-kept re-export (in an ambient module): its file provides what the named module does
	reexport bool
	// bodies are the function bodies inside the piece: a kept piece's bodies are blanked (no library body is read
	// when the file is declared).
	bodies []span
	kept   bool
	file   int // the plan's file
	// global: it declares in the global scope (a statement of a declaration file without imports or exports, of a
	// declare global block or of an ambient module's body), not in its file's module scope.
	global bool
	// remote: its identifiers name another module's exports (an import specifier, the specifier of an export … from):
	// the narrowed file's import carries the need there.
	remote bool
}

// pieceWalker cuts one file's syntax into pieces.
type pieceWalker struct {
	s      *syntax
	file   int
	decl   bool // a declaration file: a side-effect import may declare (a global augmentation), so it is kept
	global bool // the pieces being cut declare in the global scope
}

// functionKinds are the nodes whose statement block is a function body.
var functionKinds = map[string]bool{"function_declaration": true, "generator_function_declaration": true, "function_expression": true,
	"generator_function": true, "arrow_function": true, "method_definition": true}

// libraryPieces are the pieces of a library file's top-level statements.
func libraryPieces(s *syntax, file int) []*libPiece {
	w := &pieceWalker{s: s, file: file, decl: s.dialect == DialectDeclaration}
	// A declaration file without imports or exports is a script: its declarations are global. Any other file is a
	// module (an ES module, or a CommonJS one whose code its wrapper function scopes).
	w.global = w.decl
	for _, st := range s.children(s.root()) {
		if k := s.k(st); k == "import_statement" || k == "export_statement" || k == "import_alias" {
			w.global = false
			break
		}
	}
	return w.statements(s.root())
}

// globalStatements are the pieces of the statements directly in block, declaring in the global scope (a declare
// global block, an ambient module's body).
func (w *pieceWalker) globalStatements(block nid) []*libPiece {
	was := w.global
	w.global = true
	defer func() { w.global = was }()
	return w.statements(block)
}

// statements are the pieces of the statements directly in block.
func (w *pieceWalker) statements(block nid) []*libPiece {
	var out []*libPiece
	for _, st := range w.s.children(block) {
		out = append(out, w.statement(st))
	}
	return out
}

// piece starts the piece of node n.
func (w *pieceWalker) piece(n nid) *libPiece {
	return &libPiece{at: span{w.s.start[n], w.s.end[n]}, file: w.file, global: w.global}
}

// named is the piece of statement st declaring names, holding the identifiers under from.
func (w *pieceWalker) named(st, from nid, names ...string) *libPiece {
	p := w.piece(st)
	p.names = names
	w.collect(from, p)
	return p
}

// kept is the always-kept piece of statement st.
func (w *pieceWalker) kept(st nid) *libPiece {
	p := w.piece(st)
	p.always = true
	w.collect(st, p)
	return p
}

// statement is the piece of one statement.
func (w *pieceWalker) statement(st nid) *libPiece {
	s := w.s
	switch s.k(st) {
	case "import_statement":
		return w.importPiece(st)
	case "import_alias":
		if ch := s.children(st); len(ch) > 0 && s.k(ch[0]) == "identifier" {
			return w.named(st, st, s.text(ch[0]))
		}
	case "export_statement":
		return w.exportPiece(st)
	case "ambient_declaration":
		ch := s.children(st)
		if len(ch) != 1 {
			return w.kept(st)
		}
		if s.k(ch[0]) == "statement_block" { // declare global { … }
			p := w.piece(st)
			p.always, p.parts = true, w.globalStatements(ch[0])
			return p
		}
		p := w.declaration(ch[0])
		p.at = span{s.start[st], s.end[st]}
		return p
	}
	return w.declaration(st)
}

// declaration is the piece of a declaration node: a function, class, interface, type alias, enum, namespace or
// variable declaration is named; any other statement is always kept.
func (w *pieceWalker) declaration(n nid) *libPiece {
	s := w.s
	switch s.k(n) {
	case "class_declaration", "abstract_class_declaration", "interface_declaration", "class":
		if name := s.child(n, "name"); name != noNode {
			return w.withMembers(n, s.text(name))
		}
	case "function_declaration", "generator_function_declaration", "function_signature", "type_alias_declaration", "enum_declaration":
		if name := s.child(n, "name"); name != noNode {
			return w.named(n, n, s.text(name))
		}
	case "internal_module", "module":
		return w.namespace(n)
	case "lexical_declaration", "variable_declaration":
		var names []string
		for _, d := range s.children(n) {
			if s.k(d) != "variable_declarator" {
				continue
			}
			name := s.child(d, "name")
			if name == noNode || s.k(name) != "identifier" {
				return w.kept(n) // a destructuring declaration: which names it binds is its pattern's
			}
			names = append(names, s.text(name))
		}
		if len(names) > 0 {
			return w.named(n, n, names...)
		}
	case "expression_statement":
		if name, ok := w.cjsMember(n); ok {
			return w.named(n, n, name)
		}
		if ch := s.children(n); len(ch) == 1 && s.k(ch[0]) == "internal_module" { // the grammar's namespace X { … } statement
			p := w.namespace(ch[0])
			p.at = span{s.start[n], s.end[n]}
			return p
		}
	}
	return w.kept(n)
}

// memberKinds are the class and interface body members narrowing keeps or drops by name; any other member (a
// static block, a decorator) stays with its class.
var memberKinds = map[string]bool{"method_definition": true, "method_signature": true, "abstract_method_signature": true,
	"public_field_definition": true, "field_definition": true, "property_signature": true, "call_signature": true,
	"construct_signature": true, "index_signature": true}

// withMembers is the piece of class or interface declaration n named name: its identifiers outside its body, and a
// member piece per member of its body. A member named by an identifier or a string is named by it; a constructor, a
// call, construct or index signature and a member of a computed name are always kept with the declaration.
func (w *pieceWalker) withMembers(n nid, name string) *libPiece {
	s := w.s
	body := s.child(n, "body")
	if body == noNode || (s.k(body) != "class_body" && s.k(body) != "interface_body") {
		return w.named(n, n, name)
	}
	p := w.piece(n)
	p.names = []string{name}
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if c != body {
			w.collect(c, p)
		}
	}
	for _, m := range s.children(body) {
		if !memberKinds[s.k(m)] {
			if s.flags[m]&nNamed != 0 {
				w.collect(m, p) // a static block, a decorator: kept with the declaration
			}
			continue
		}
		mp := w.piece(m)
		mp.member = true
		switch nm := s.child(m, "name"); {
		case nm == noNode || s.k(nm) == "computed_property_name":
			mp.always = true
		case s.k(nm) == "string":
			mp.names = []string{strings.Trim(s.text(nm), `"'`)}
		default:
			mp.names = []string{s.text(nm)}
		}
		if len(mp.names) == 1 && mp.names[0] == "constructor" {
			mp.always = true
		}
		w.collect(m, mp)
		p.members = append(p.members, mp)
	}
	return p
}

// namespace is the piece of a namespace or ambient module declaration: named by the first segment of its name (an
// ambient module, named by a string, is always kept), its body's statements its parts.
func (w *pieceWalker) namespace(n nid) *libPiece {
	s := w.s
	p := w.piece(n)
	name, body := s.child(n, "name"), s.child(n, "body")
	switch s.k(name) {
	case "identifier":
		p.names = []string{s.text(name)}
	case "nested_identifier":
		first, _, _ := strings.Cut(s.text(name), ".")
		p.names = []string{strings.TrimSpace(first)}
	default:
		p.always = true
	}
	if body == noNode {
		p.always, p.names = true, nil
		w.collect(n, p)
		return p
	}
	if p.always { // an ambient module (declare module 'x'): its body declares what importers of 'x' see, read globally
		p.parts = w.globalStatements(body)
		return p
	}
	p.parts, p.selectable = w.statements(body), true
	return p
}

// cjsMember is the member a CommonJS export statement assigns: exports.name = … or module.exports.name = ….
func (w *pieceWalker) cjsMember(st nid) (string, bool) {
	s := w.s
	ch := s.children(st)
	if len(ch) != 1 || s.k(ch[0]) != "assignment_expression" {
		return "", false
	}
	left := s.child(ch[0], "left")
	if s.k(left) != "member_expression" {
		return "", false
	}
	obj, prop := s.child(left, "object"), s.child(left, "property")
	if s.k(prop) != "property_identifier" {
		return "", false
	}
	if t := s.text(obj); t == "exports" || t == "module.exports" {
		return s.text(prop), true
	}
	return "", false
}

// importPiece is the piece of an import statement: its bindings are its parts (kept when the binding is needed); a
// side-effect import binds nothing — kept in a declaration file, where it may bring a global augmentation, dropped
// elsewhere (a library's initialisation is never read).
func (w *pieceWalker) importPiece(st nid) *libPiece {
	s := w.s
	p := w.piece(st)
	p.clause = true
	add := func(n nid, local string, needs ...string) {
		part := w.piece(n)
		part.names, part.idents, part.remote = []string{local}, needs, true
		p.parts = append(p.parts, part)
	}
	for _, c := range s.children(st) {
		switch s.k(c) {
		case "import_require_clause":
			if ch := s.children(c); len(ch) > 0 {
				add(c, s.text(ch[0]), "default")
			}
		case "import_clause":
			for _, b := range s.children(c) {
				switch s.k(b) {
				case "identifier":
					add(b, s.text(b), "default")
				case "namespace_import":
					if ch := s.children(b); len(ch) > 0 {
						add(b, s.text(ch[0]), "default")
					}
				case "named_imports":
					for _, sp := range s.children(b) {
						if s.k(sp) != "import_specifier" {
							continue
						}
						name, alias := s.child(sp, "name"), s.child(sp, "alias")
						local := name
						if alias != noNode {
							local = alias
						}
						add(sp, s.text(local), s.text(name))
					}
				}
			}
		}
	}
	if len(p.parts) == 0 {
		p.clause, p.always = false, w.decl
		if !w.decl {
			p.names = nil
		}
	}
	return p
}

// exportPiece is the piece of an export statement: an exported declaration is its declaration's piece (a default
// export also declares "default"); an export clause's specifiers are its parts, each kept when its exported name is
// needed; export * as ns is named ns; export *, export = and export as namespace are always kept.
func (w *pieceWalker) exportPiece(st nid) *libPiece {
	s := w.s
	if d := s.child(st, "declaration"); d != noNode {
		var p *libPiece
		if s.k(d) == "ambient_declaration" {
			p = w.statement(d)
		} else {
			p = w.declaration(d)
		}
		p.at = span{s.start[st], s.end[st]}
		if s.token(st, "default") && !p.always {
			p.names = append(p.names, "default")
		}
		return p
	}
	if v := s.child(st, "value"); v != noNode {
		return w.named(st, st, "default")
	}
	for _, c := range s.children(st) {
		switch s.k(c) {
		case "export_clause":
			p := w.piece(st)
			p.clause = true
			from := s.child(st, "source") != noNode // export { a } from 'm': a names m's export
			for _, sp := range s.children(c) {
				if s.k(sp) != "export_specifier" {
					continue
				}
				name, alias := s.child(sp, "name"), s.child(sp, "alias")
				exported := name
				if alias != noNode {
					exported = alias
				}
				part := w.piece(sp)
				part.names, part.idents, part.remote = []string{s.text(exported)}, []string{s.text(name)}, from
				p.parts = append(p.parts, part)
			}
			if len(p.parts) > 0 {
				return p
			}
		case "namespace_export":
			if ch := s.children(c); len(ch) > 0 {
				p := w.piece(st)
				p.names, p.idents, p.remote = []string{s.text(ch[0])}, []string{"default"}, true
				return p
			}
		}
	}
	if src := s.child(st, "source"); src != noNode && s.token(st, "*") && !w.global {
		// export * from 'm': kept once m provides a name needed of this file (libNeeds.provide); until then its
		// specifier is resolved apart from the narrowed file (plan.probeStars)
		p := w.piece(st)
		p.star = strings.Trim(s.text(src), "\"'`")
		return p
	}
	p := w.kept(st)
	// an ambient module's export * from (always kept: the module it names is resolved by name, not as a file)
	// provides for its file what the named module does: assume it does
	p.reexport = fromModule(s, st)
	return p
}

// fromModule reports whether export statement st re-exports from a module (export … from 'm').
func fromModule(s *syntax, st nid) bool { return s.child(st, "source") != noNode }

// collect adds to p the identifiers under n outside function bodies, and those bodies.
func (w *pieceWalker) collect(n nid, p *libPiece) {
	s := w.s
	seen := map[string]bool{}
	for _, id := range p.idents {
		seen[id] = true
	}
	var visit func(n nid)
	visit = func(n nid) {
		if s.flags[n]&nExtra != 0 {
			return
		}
		k := s.k(n)
		if k == "statement_block" && functionKinds[s.k(s.parent[n])] {
			// the body ends at its closing brace: the grammar extends the block over a comment after it on the same
			// line (`} // eslint-disable-next-line`), and blanking up to the block's end took the brace with it, so
			// the declarations after the function were read as inside it (@popperjs/core 2.11.8's popper.js)
			end := s.end[n]
			for c := s.first[n]; c != noNode; c = s.next[c] {
				if s.flags[c]&nExtra == 0 {
					end = s.end[c]
				}
			}
			p.bodies = append(p.bodies, span{s.start[n], end})
			return
		}
		if s.first[n] == noNode && s.flags[n]&nNamed != 0 && (strings.HasSuffix(k, "identifier") || strings.HasSuffix(k, "identifier_pattern")) {
			if t := s.text(n); !seen[t] {
				seen[t] = true
				p.idents = append(p.idents, t)
			}
			return
		}
		for c := s.first[n]; c != noNode; c = s.next[c] {
			visit(c)
		}
	}
	visit(n)
}

// wipeSpans are the byte ranges of content narrowing overwrites: every dropped piece, and every function body of a
// kept piece but its braces (the function keeps a body, an empty one). A dropped specifier of a clause takes one
// separating comma with it.
func wipeSpans(content []byte, pieces []*libPiece) []span {
	var out []span
	var walk func(ps []*libPiece, clause bool)
	walk = func(ps []*libPiece, clause bool) {
		for _, p := range ps {
			if !p.kept {
				out = append(out, p.at)
				if clause {
					if at, ok := separatingComma(content, p.at); ok {
						out = append(out, span{at, at + 1})
					}
				}
				continue
			}
			for _, b := range p.bodies {
				if b.end > b.start+1 {
					out = append(out, span{b.start + 1, b.end - 1})
				}
			}
			walk(p.parts, p.clause)
			for _, m := range p.members {
				if !m.kept {
					out = append(out, m.at)
					if at, ok := followingSeparator(content, m.at); ok {
						out = append(out, span{at, at + 1})
					}
					continue
				}
				for _, b := range m.bodies {
					if b.end > b.start+1 {
						out = append(out, span{b.start + 1, b.end - 1})
					}
				}
			}
		}
	}
	walk(pieces, false)
	return out
}

// wipe returns content with the spans overwritten by spaces; line breaks stay, so every kept declaration keeps its
// offset and its line.
func wipe(content []byte, spans []span) []byte {
	out := append([]byte(nil), content...)
	for _, sp := range spans {
		for i := sp.start; i < sp.end && int(i) < len(out); i++ {
			if out[i] != '\n' && out[i] != '\r' {
				out[i] = ' '
			}
		}
	}
	return out
}

// followingSeparator is the member separator (";" or ",") right after a member, when its node does not hold it.
func followingSeparator(content []byte, at span) (uint32, bool) {
	i := int(at.end)
	for i < len(content) && (content[i] == ' ' || content[i] == '\t' || content[i] == '\n' || content[i] == '\r') {
		i++
	}
	if i < len(content) && (content[i] == ';' || content[i] == ',') {
		return uint32(i), true
	}
	return 0, false
}

// separatingComma is the comma separating a clause specifier from its neighbours: the one after it, or (the last
// specifier) the one before it.
func separatingComma(content []byte, at span) (uint32, bool) {
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	i := int(at.end)
	for i < len(content) && space(content[i]) {
		i++
	}
	if i < len(content) && content[i] == ',' {
		return uint32(i), true
	}
	i = int(at.start) - 1
	for i >= 0 && space(content[i]) {
		i--
	}
	if i >= 0 && content[i] == ',' {
		return uint32(i), true
	}
	return 0, false
}
