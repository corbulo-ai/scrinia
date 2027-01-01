package typescript

import "strings"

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
	at         nid // where an import is exported again (export { f }, export default f); 0 for any other
}

// nsExport is one name an export clause in a namespace exports (declare namespace fastify { export type { FastifyInstance } }): a
// declaration in scope there, or what the module imports.
type nsExport struct {
	ns string // the namespace's declaration path
	e  esEntry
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
	if m.library && !esm && m.h.Dialect == DialectDeclaration {
		m.packageModule()
	}
	m.prototypes()
	if m.cjs {
		m.commonJS()
	}
	m.esAt = make(map[string]int, len(m.es))
	for i, e := range m.es {
		if _, ok := m.esAt[e.name]; !ok {
			m.esAt[e.name] = i
		}
	}
	m.script = !esm && len(m.cjsOut) == 0 && !m.cjsOpen && len(m.require) == 0 && m.format == formatNone
}

// packageModule reads the export = of the ambient module that a library's declaration file without module syntax declares
// under its own package's name: declare namespace Handlebars {…} declare module "handlebars" { export = Handlebars }. An
// import of the package reaches this file, and gets what that module exports.
func (m *mod) packageModule() {
	s := m.s
	for _, st := range s.children(s.root()) {
		if s.k(st) != "ambient_declaration" {
			continue
		}
		for _, d := range s.children(st) {
			name := s.child(d, "name")
			if s.k(d) != "module" || s.k(name) != "string" || !inPackage(m.path, strings.Trim(s.text(name), "\"'`")) {
				continue
			}
			for _, c := range s.children(s.child(d, "body")) {
				if s.k(c) == "export_statement" && s.token(c, "=") {
					m.exportStatement(c)
				}
			}
		}
	}
}

// inPackage reports whether library file path is one of npm package name's, or of the package that states its types.
func inPackage(path, name string) bool {
	types := "@types/" + strings.Replace(strings.TrimPrefix(name, "@"), "/", "__", 1)
	for _, n := range []string{name, types} {
		if strings.Contains(path, "/"+n+"@") || strings.Contains(path, "node_modules/"+n+"/") {
			return true
		}
	}
	return false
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
				m.es[len(m.es)-1].at = sp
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

// namespaceExport adds the names of export clause c of namespace ns.
func (m *mod) namespaceExport(ns string, c nid) {
	s := m.s
	for _, sp := range s.children(c) {
		if s.k(sp) != "export_specifier" {
			continue
		}
		local := s.child(sp, "name")
		name := s.text(local)
		if al := s.child(sp, "alias"); al != noNode {
			name = s.text(al)
		}
		e := esEntry{name: name, local: -1, declNode: noNode, fact: -1}
		if i, ok := m.b.refAt[local]; ok && m.b.refs[i].kind == refBinding {
			b := m.b.refs[i].binding
			e.local = b
			if fb, ok := m.importFact(b); ok && m.b.binds[b].kind == bImport {
				bd := m.h.Facts[fb[0]].Bindings[fb[1]]
				e.fact, e.importName, e.typeOnly = fb[0], bd.Imported, bd.TypeOnly || m.h.Facts[fb[0]].Form.typeOnly()
			}
		}
		m.nsExports = append(m.nsExports, nsExport{ns: ns, e: e})
	}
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
				m.es[len(m.es)-1].at = st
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
