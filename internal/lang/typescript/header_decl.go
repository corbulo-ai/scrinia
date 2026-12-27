package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// statement reads one top-level statement without syntax errors.
func (w *walker) statement(n treesitter.Node) {
	switch w.kind(n) {
	case "import_statement":
		w.importStatement(n)
	case "export_statement":
		w.exportStatement(n)
	case "lexical_declaration", "variable_declaration":
		w.requireBindings(n)
	case "ambient_declaration":
		w.ambientImports(n)
	}
}

// ambientImports reads the import statements of a declare module 'x' body (@types/node's modules import each
// other): facts marked Ambient, whose bindings are the module body's names, not the file's.
func (w *walker) ambientImports(n treesitter.Node) {
	for _, c := range w.named(n) {
		if w.kind(c) != "module" {
			continue
		}
		nm, ok := c.Field(w.f.name)
		if !ok || w.kind(nm) != "string" {
			continue
		}
		body, ok := c.Field(w.f.body)
		if !ok {
			continue
		}
		module, ok := w.str(nm)
		for _, st := range w.named(body) {
			if w.kind(st) == "import_statement" && !st.HasError() {
				w.importStatement(st)
				fc := &w.h.Facts[len(w.h.Facts)-1]
				fc.Ambient = true
				if ok && !fc.Dynamic {
					w.ambientImportNames(module, fc)
				}
			}
		}
	}
}

// importStatement reads import … from 'm', import 'm' and import x = require('m').
func (w *walker) importStatement(n treesitter.Node) {
	w.h.Rows[rImportStatement]++
	f := fact{Form: formImport, Start: n.Start(), End: n.End(), Row: rImportStatement}
	if w.hasToken(n, "type") {
		f.Form = formImportType
		w.h.Rows[rImportTypeOnly]++
	}
	for _, c := range w.named(n) {
		switch w.kind(c) {
		case "import_clause":
			w.h.Rows[rImportClause]++
			f.Bindings = w.importClause(c)
		case "import_require_clause":
			w.h.Rows[rImportRequireClause]++
			f.Form = formImportRequire
			for _, id := range w.named(c) {
				if w.kind(id) == "identifier" {
					f.Bindings = append(f.Bindings, binding{Imported: "module", Local: w.text(id)})
				}
			}
			if src, ok := c.Field(w.f.source); ok {
				f.Spec, f.Dynamic = w.specifier(src)
			}
		case "import_attribute":
			w.h.Rows[rImportAttribute]++
			f.Attrs = w.attributes(c)
		}
	}
	if src, ok := n.Field(w.f.source); ok {
		f.Spec, f.Dynamic = w.specifier(src)
	}
	w.h.Facts = append(w.h.Facts, f)
	w.h.Facts[len(w.h.Facts)-1].Line = w.line(f.Start)
}

// importClause reads the default, namespace and named bindings of an import clause.
func (w *walker) importClause(n treesitter.Node) []binding {
	var out []binding
	for _, c := range w.named(n) {
		switch w.kind(c) {
		case "identifier":
			out = append(out, binding{Imported: "default", Local: w.text(c)})
		case "namespace_import":
			w.h.Rows[rNamespaceImport]++
			for _, id := range w.named(c) {
				out = append(out, binding{Imported: "*", Local: w.text(id)})
			}
		case "named_imports":
			w.h.Rows[rNamedImports]++
			for _, s := range w.named(c) {
				if w.kind(s) == "import_specifier" {
					out = append(out, w.specifierBinding(s, rImportSpecifier, rImportSpecType))
				}
			}
		}
	}
	return out
}

// specifierBinding reads an import or export specifier: name, alias and its own type mark.
func (w *walker) specifierBinding(s treesitter.Node, row, typeRow uint16) binding {
	w.h.Rows[row]++
	b := binding{}
	if nm, ok := s.Field(w.f.name); ok {
		b.Imported = w.name(nm)
	}
	b.Local = b.Imported
	if al, ok := s.Field(w.f.alias); ok {
		b.Local = w.name(al)
	}
	if w.hasToken(s, "type") {
		b.TypeOnly = true
		w.h.Rows[typeRow]++
	}
	return b
}

// name is an identifier's text or a string name's value ({ "a-b" as c }).
func (w *walker) name(n treesitter.Node) string {
	if w.kind(n) == "string" {
		if s, ok := w.str(n); ok {
			return s
		}
	}
	return w.text(n)
}

// attributes reads with { key: 'value' }.
func (w *walker) attributes(n treesitter.Node) []attr {
	var out []attr
	for _, obj := range w.named(n) {
		for _, p := range w.named(obj) {
			if w.kind(p) != "pair" {
				continue
			}
			k, okK := p.Field(w.f.key)
			v, okV := p.Field(w.f.value)
			if !okK || !okV {
				continue
			}
			val, _ := w.str(v)
			out = append(out, attr{Key: w.name(k), Value: val})
		}
	}
	return out
}

// exportStatement reads re-exports (export … from), exported declarations, local exports, export default and
// export =.
func (w *walker) exportStatement(n treesitter.Node) {
	w.h.Rows[rExportStatement]++
	typeOnly := w.hasToken(n, "type")
	if src, ok := n.Field(w.f.source); ok {
		f := fact{Form: formExport, Start: n.Start(), End: n.End(), Row: rExportStatement}
		if typeOnly {
			f.Form = formExportType
			w.h.Rows[rExportTypeOnly]++
		}
		f.Spec, f.Dynamic = w.specifier(src)
		f.Bindings = w.reexports(n)
		if len(f.Bindings) == 0 && w.hasToken(n, "*") {
			f.Bindings = []binding{{Imported: "*"}}
			w.h.Rows[rExportAll]++
		}
		for _, c := range w.named(n) {
			if w.kind(c) == "import_attribute" {
				w.h.Rows[rImportAttribute]++
				f.Attrs = w.attributes(c)
			}
		}
		w.fact(f)
		return
	}
	dflt := w.hasToken(n, "default")
	if d, ok := n.Field(w.f.declaration); ok {
		w.declared(d, dflt, typeOnly || w.h.Dialect == DialectDeclaration)
		return
	}
	if _, ok := n.Field(w.f.value); ok && dflt {
		w.export(n, "default", "expression", false, rExportDefault)
		return
	}
	for _, c := range w.named(n) {
		switch k := w.kind(c); {
		case k == "export_clause":
			w.h.Rows[rExportClause]++
			for _, s := range w.named(c) {
				if w.kind(s) == "export_specifier" {
					b := w.specifierBinding(s, rExportSpecifier, rExportSpecType)
					w.export(s, b.Local, "local:"+b.Imported, typeOnly || b.TypeOnly, rExportLocal)
				}
			}
			return
		case w.hasToken(n, "=") && !w.hasToken(n, "as"):
			w.export(n, "export=", "assignment", false, rExportAssignment)
			return
		case k == "identifier" && w.hasToken(n, "namespace"):
			w.export(n, w.text(c), "global-namespace", true, 309)
			return
		}
	}
}
