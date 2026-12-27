package typescript

// esEntry is one ES export entry of a module (ECMA-262 ExportEntry): a local binding, a declaration with no
// binding of its own (an anonymous default, a default or export = of an expression), or an indirect entry (a
// member of another module, "*" for its namespace).
type esEntry struct {
	name       string
	local      int // module binding (-1)
	declNode   nid // the declaration's node when it has no binding (none)
	fact       int // indirect: the header fact naming the module (-1)
	importName string
	typeOnly   bool
}

// hasModuleSyntax reports ES module syntax in the header (TypeScript's import x = require counts).
func (m *mod) hasModuleSyntax() bool {
	if len(m.h.Exports) > 0 {
		return true
	}
	for _, fc := range m.h.Facts {
		switch fc.Form {
		case formImport, formImportType, formImportRequire, formExport, formExportType:
			return true
		}
	}
	return false
}

// exportEntries reads the module's ES export entries and, in a module without ES module syntax that is not
// forced to be an ES module, its CommonJS exports.
func (m *mod) exportEntries() {
	s := m.s
	esm := m.hasModuleSyntax()
	m.cjs = !esm && m.h.Dialect != DialectDeclaration && m.format != formatESM
	for k, fc := range m.h.Facts {
		if fc.Form != formExport && fc.Form != formExportType {
			continue
		}
		for _, bd := range fc.Bindings {
			to := fc.Form == formExportType || bd.TypeOnly
			switch {
			case bd.Imported == "*" && bd.Local == "":
				m.stars = append(m.stars, k)
			default:
				m.es = append(m.es, esEntry{name: bd.Local, local: -1, declNode: noNode, fact: k, importName: bd.Imported, typeOnly: to})
			}
		}
	}
	for _, st := range s.children(s.root()) {
		if s.k(st) == "export_statement" {
			m.exportStatement(st) // a syntax gap inside its value leaves the names it declares exported
		}
	}
	m.prototypes()
	if m.cjs {
		m.commonJS()
	}
	m.script = !esm && len(m.cjsOut) == 0 && !m.cjsOpen && len(m.require) == 0 && m.format == formatNone
}

// exportStatement reads one export statement without a source.
func (m *mod) exportStatement(st nid) {
	s := m.s
	if s.child(st, "source") != noNode {
		return
	}
	typeOnly := s.token(st, "type") || m.h.Dialect == DialectDeclaration
	dflt := s.token(st, "default")
	if d := s.child(st, "declaration"); d != noNode {
		m.declared(d, dflt, typeOnly)
		return
	}
	if v := s.child(st, "value"); v != noNode && dflt {
		m.valueExport(st, v, "default")
		return
	}
	for _, c := range s.children(st) {
		if s.flags[c]&nError != 0 {
			continue
		}
		switch s.k(c) {
		case "export_clause":
			for _, sp := range s.children(c) {
				if s.k(sp) != "export_specifier" {
					continue
				}
				local := s.text(s.child(sp, "name"))
				name := local
				if al := s.child(sp, "alias"); al != noNode {
					name = s.text(al)
				}
				m.localExport(name, local, typeOnly || s.token(sp, "type"))
			}
			return
		case "identifier", "member_expression", "call_expression", "object", "arrow_function", "function_expression",
			"class", "parenthesized_expression", "as_expression":
			if s.token(st, "=") {
				m.valueExport(st, c, "export=")
				return
			}
		}
	}
}

// declared adds the entries of an exported declaration (export default <declaration> exports default).
func (m *mod) declared(d nid, dflt, typeOnly bool) {
	s := m.s
	switch s.k(d) {
	case "ambient_declaration":
		for _, c := range s.children(d) {
			m.declared(c, dflt, true)
		}
		return
	case "lexical_declaration", "variable_declaration":
		for _, dc := range s.children(d) {
			if s.k(dc) == "variable_declarator" {
				for _, id := range (&binder{s: s}).patternNames(s.child(dc, "name")) {
					m.addLocal(s.text(id), m.bindOf(id), typeOnly)
				}
			}
		}
		return
	case "interface_declaration", "type_alias_declaration":
		typeOnly = true
	case "internal_module":
		if nm := s.child(d, "name"); s.k(nm) == "nested_identifier" {
			parts := (&binder{s: s}).nestedParts(nm)
			m.addLocal(s.text(parts[0]), m.bindOf(parts[0]), typeOnly)
			return
		}
	}
	name := s.child(d, "name")
	switch {
	case dflt && name == noNode:
		m.es = append(m.es, esEntry{name: "default", local: -1, declNode: d, fact: -1, typeOnly: typeOnly})
	case dflt:
		m.addLocal("default", m.bindOf(name), typeOnly)
	case name != noNode:
		m.addLocal(s.text(name), m.bindOf(name), typeOnly)
	}
}

func (m *mod) bindOf(n nid) int {
	if i, ok := m.b.bindAt[n]; ok {
		return i
	}
	return -1
}

// addLocal adds a local entry for binding b exported as name.
func (m *mod) addLocal(name string, b int, typeOnly bool) {
	m.es = append(m.es, esEntry{name: name, local: b, declNode: noNode, fact: -1, typeOnly: typeOnly})
}

// localExport adds export { local as name }: an import binding re-exported is an indirect entry.
func (m *mod) localExport(name, local string, typeOnly bool) {
	b, ok := m.b.moduleBinding(local, spValue|spType)
	if !ok {
		m.es = append(m.es, esEntry{name: name, local: -1, declNode: noNode, fact: -1, typeOnly: typeOnly})
		return
	}
	if fb, imp := m.imports[local]; imp && m.b.binds[b].kind == bImport {
		bd := m.h.Facts[fb[0]].Bindings[fb[1]]
		m.es = append(m.es, esEntry{name: name, local: b, declNode: noNode, fact: fb[0], importName: bd.Imported,
			typeOnly: typeOnly || bd.TypeOnly || m.h.Facts[fb[0]].Form.typeOnly()})
		return
	}
	m.addLocal(name, b, typeOnly)
}

// valueExport adds export default <expression> or export = <expression>: a function or class expression is the
// declaration exported; an identifier whose binding nothing writes after its declaration is that binding; any
// other value is a new binding (named default or export=) holding the value.
func (m *mod) valueExport(st, v nid, name string) {
	s := m.s
	u := s.unwrap(v)
	switch s.k(u) {
	case "identifier":
		if i, ok := m.b.refAt[u]; ok {
			if rf := m.b.refs[i]; rf.kind == refBinding && !m.b.binds[rf.binding].written {
				m.addLocal(name, rf.binding, false)
				return
			}
		}
	case "function_expression", "generator_function", "class":
		if u == v {
			m.es = append(m.es, esEntry{name: name, local: -1, declNode: u, fact: -1})
			return
		}
	}
	m.es = append(m.es, esEntry{name: name, local: -1, declNode: st, fact: -1})
}
