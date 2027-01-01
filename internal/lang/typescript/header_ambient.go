package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// ambient is a declaration visible without an import: a member of declare global (Module "", Recv "global"), of
// an ambient module declare module 'x' (Module "x"), a UMD global (export as namespace), or a top-level declaration
// of the file, which is global when the file is a script (Module "\x00top"; resolution decides). An ambient
// module's exports and imports are recorded too: a re-export (Kind "reexport": export { Import as Name } from
// 'From', export * as Name from 'From' with Import "*", export * from 'From' with Name "*"), an export of a local
// name (Kind "export": export { Import as Name }, export default Import, export default class Import), and a
// name an import of its body binds (Kind "import": Name, from module From, member Import). Of an interface an ambient
// module declares, each member is recorded (Kind "field" or "method": Name, of interface Import): what it adds to the
// interface of the module (merge.go).
type ambient struct {
	Module, Name, Kind string
	From, Import       string
}

// The Kinds of an ambient module's exports and imports.
const (
	ambientReexport = "reexport"
	ambientExport   = "export"
	ambientImport   = "import"
	ambientField    = "field"
	ambientMethod   = "method"
)

// topLevelModule marks a top-level declaration that is global only if its file is a script.
const topLevelModule = "\x00top"

// ambientKinds are the declaration kinds an ambient table records.
var ambientKinds = map[string]string{"function_declaration": "function", "generator_function_declaration": "function",
	"function_signature": "function", "class_declaration": "class", "abstract_class_declaration": "class",
	"interface_declaration": "type", "type_alias_declaration": "type", "enum_declaration": "enum",
	"internal_module": "namespace", "lexical_declaration": "variable", "variable_declaration": "variable"}

// ambients records the file's ambient declarations and whether its top level uses CommonJS (module.exports,
// exports.x, require), which makes a file without ES module syntax a module rather than a script.
func (w *walker) ambients() {
	root := w.t.Root()
	for _, n := range w.named(root) {
		if n.HasError() {
			continue
		}
		switch w.kind(n) {
		case "ambient_declaration":
			for _, c := range w.named(n) {
				switch w.kind(c) {
				case "statement_block":
					w.ambientBody(c, "")
				case "module":
					if nm, ok := c.Field(w.f.name); ok && w.kind(nm) == "string" {
						if spec, ok := w.str(nm); ok {
							if body, ok := c.Field(w.f.body); ok {
								w.ambientBody(body, spec)
							}
						}
					}
				default:
					w.ambientDecl(c, topLevelModule)
				}
			}
		case "export_statement":
			if w.hasToken(n, "namespace") && w.hasToken(n, "as") {
				for _, c := range w.named(n) {
					if w.kind(c) == "identifier" {
						w.h.Ambients = append(w.h.Ambients, ambient{Module: "", Name: w.text(c), Kind: "umd"})
					}
				}
			}
		case "expression_statement":
			if w.commonJSStatement(n) {
				w.h.CJS = true
			}
			for _, c := range w.named(n) {
				if w.kind(c) == "internal_module" {
					w.ambientDecl(c, topLevelModule)
				}
			}
		default:
			w.ambientDecl(n, topLevelModule)
		}
	}
	for _, f := range w.h.Facts {
		if f.Form == formRequire {
			w.h.CJS = true
		}
	}
}

// ambientBody records the declarations of a declare global block or ambient module body, and an ambient module's
// re-exports and default export.
func (w *walker) ambientBody(b treesitter.Node, module string) {
	for _, c := range w.named(b) {
		if w.kind(c) == "export_statement" {
			if src, ok := c.Field(w.f.source); ok {
				if module != "" && !c.HasError() {
					w.ambientReexports(c, src, module)
				}
				continue
			}
			if d, ok := c.Field(w.f.declaration); ok {
				if module != "" && w.hasToken(c, "default") {
					w.ambientDefault(d, module)
				}
				c = d
			} else if module != "" && !c.HasError() {
				w.ambientLocalExports(c, module)
				continue
			}
		}
		ds := []treesitter.Node{c}
		if w.kind(c) == "ambient_declaration" {
			ds = w.named(c)
		}
		for _, d := range ds {
			w.ambientDecl(d, module)
			if module == "" {
				w.globalTypeUse(d)
			}
		}
	}
}

// ambientReexports records the re-exports of export statement n with source src in ambient module module. A
// specifier that is not a string literal names no module: nothing is recorded.
func (w *walker) ambientReexports(n, src treesitter.Node, module string) {
	from, dynamic := w.specifier(src)
	if dynamic {
		return
	}
	bs := w.reexports(n)
	if len(bs) == 0 && w.hasToken(n, "*") {
		w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: "*", Kind: ambientReexport, From: from})
		return
	}
	for _, bd := range bs {
		w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: bd.Local, Kind: ambientReexport, From: from, Import: bd.Imported})
	}
}

// ambientDefault records declaration d of an export default statement in ambient module module: the module's
// default export is the local name d declares.
func (w *walker) ambientDefault(d treesitter.Node, module string) {
	if _, ok := ambientKinds[w.kind(d)]; !ok {
		return
	}
	if nm, ok := d.Field(w.f.name); ok && (w.kind(nm) == "identifier" || w.kind(nm) == "type_identifier") {
		w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: "default", Kind: ambientExport, Import: w.text(nm)})
	}
}

// ambientLocalExports records an ambient module's export statement n without a source or declaration: export
// default <name>; and export { local as name }. Each exports a local name of the module (a declaration of its body,
// or a name one of its imports binds). export {} exports nothing; export = and other forms are not recorded.
func (w *walker) ambientLocalExports(n treesitter.Node, module string) {
	if v, ok := n.Field(w.f.value); ok {
		if w.hasToken(n, "default") && w.kind(v) == "identifier" {
			w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: "default", Kind: ambientExport, Import: w.text(v)})
		}
		return
	}
	for _, c := range w.named(n) {
		if w.kind(c) != "export_clause" {
			continue
		}
		for _, s := range w.named(c) {
			if w.kind(s) == "export_specifier" {
				b := w.specifierBinding(s, rExportSpecifier, rExportSpecType)
				w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: b.Local, Kind: ambientExport, Import: b.Imported})
			}
		}
	}
}

// ambientImportNames records the names import fact fc of ambient module module binds in the module's body: local
// name, the module it imports from and the member it takes ("*" or "module": the module's namespace).
func (w *walker) ambientImportNames(module string, fc *fact) {
	for _, bd := range fc.Bindings {
		if bd.Local == "" {
			continue
		}
		w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: bd.Local, Kind: ambientImport, From: fc.Spec, Import: bd.Imported})
	}
}

// ambientDecl records the names one declaration declares.
func (w *walker) ambientDecl(n treesitter.Node, module string) {
	kind, ok := ambientKinds[w.kind(n)]
	if !ok {
		return
	}
	if kind == "variable" {
		for _, dc := range w.named(n) {
			if w.kind(dc) != "variable_declarator" {
				continue
			}
			if nm, ok := dc.Field(w.f.name); ok && w.kind(nm) == "identifier" {
				w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: w.text(nm), Kind: kind})
			}
		}
		return
	}
	if nm, ok := n.Field(w.f.name); ok && (w.kind(nm) == "identifier" || w.kind(nm) == "type_identifier") {
		w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: w.text(nm), Kind: kind})
		if module != "" && module != topLevelModule && w.kind(n) == "interface_declaration" {
			w.ambientMembers(n, module, w.text(nm))
		}
	}
}

// ambientMembers records the properties and methods that interface declaration n of ambient module module states, of
// interface owner. A computed name is none.
func (w *walker) ambientMembers(n treesitter.Node, module, owner string) {
	body, ok := n.Field(w.f.body)
	if !ok {
		return
	}
	for _, m := range w.named(body) {
		kind := map[string]string{"property_signature": ambientField, "method_signature": ambientMethod}[w.kind(m)]
		nm, ok := m.Field(w.f.name)
		if kind == "" || !ok || w.kind(nm) != "property_identifier" && w.kind(nm) != "string" {
			continue
		}
		w.h.Ambients = append(w.h.Ambients, ambient{Module: module, Name: w.name(nm), Kind: kind, Import: owner})
	}
}

// commonJSStatement reports module.exports = …, exports.x = … or module.exports.x = … as a statement.
func (w *walker) commonJSStatement(n treesitter.Node) bool {
	ch := w.named(n)
	if len(ch) != 1 || w.kind(ch[0]) != "assignment_expression" {
		return false
	}
	left, ok := ch[0].Field(w.f.left)
	if !ok {
		return false
	}
	for w.kind(left) == "member_expression" || w.kind(left) == "subscript_expression" {
		obj, ok := left.Field(w.f.object)
		if !ok {
			return false
		}
		if w.kind(obj) == "identifier" && (w.text(obj) == "exports" || w.text(obj) == "module") {
			return true
		}
		left = obj
	}
	return false
}
