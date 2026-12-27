package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// reexports reads the bindings of export { a as b } from and export * as ns from.
func (w *walker) reexports(n treesitter.Node) []binding {
	var out []binding
	for _, c := range w.named(n) {
		switch w.kind(c) {
		case "export_clause":
			w.h.Rows[rExportClause]++
			for _, s := range w.named(c) {
				if w.kind(s) == "export_specifier" {
					out = append(out, w.specifierBinding(s, rExportSpecifier, rExportSpecType))
				}
			}
			if out == nil {
				out = []binding{} // export {} from 'm': a dependency that binds nothing
			}
		case "namespace_export":
			w.h.Rows[rNamespaceExport]++
			for _, id := range w.named(c) {
				out = append(out, binding{Imported: "*", Local: w.name(id)})
			}
		}
	}
	return out
}

// declKinds are the exported name kinds of the declarations an export statement holds.
var declKinds = map[string]string{"function_declaration": "function", "generator_function_declaration": "function",
	"function_signature": "function", "class_declaration": "class", "abstract_class_declaration": "class",
	"lexical_declaration": "variable", "variable_declaration": "variable", "interface_declaration": "interface",
	"type_alias_declaration": "type", "enum_declaration": "enum", "internal_module": "namespace", "module": "namespace",
	"import_alias": "alias"}

// declared records the names an exported declaration declares (export default <declaration> exports default).
func (w *walker) declared(d treesitter.Node, dflt, typeOnly bool) {
	k := w.kind(d)
	if k == "ambient_declaration" {
		for _, c := range w.named(d) {
			w.declared(c, dflt, true)
		}
		return
	}
	kind, ok := declKinds[k]
	if !ok {
		kind = k // a declaration form the table has no export kind for is named by its grammar kind
	}
	typeOnly = typeOnly || kind == "interface" || kind == "type"
	if dflt {
		w.export(d, "default", kind, typeOnly, rExportDefault)
		return
	}
	switch kind {
	case "variable":
		for _, dc := range w.named(d) {
			if w.kind(dc) != "variable_declarator" {
				continue
			}
			if nm, ok := dc.Field(w.f.name); ok {
				for _, id := range w.patternNames(nm) {
					w.export(id, w.text(id), kind, typeOnly, rExportDeclared)
				}
			}
		}
	default:
		if nm, ok := d.Field(w.f.name); ok {
			w.export(d, w.name(nm), kind, typeOnly, rExportDeclared)
		}
	}
}

// patternNames returns the identifiers a binding pattern binds, in source order.
func (w *walker) patternNames(n treesitter.Node) []treesitter.Node {
	switch w.kind(n) {
	case "identifier", "shorthand_property_identifier_pattern":
		return []treesitter.Node{n}
	case "pair_pattern":
		if v, ok := n.Field(w.f.value); ok {
			return w.patternNames(v)
		}
		return nil
	case "assignment_pattern", "object_assignment_pattern":
		if l, ok := n.Field(w.f.left); ok {
			return w.patternNames(l)
		}
		return nil
	}
	var out []treesitter.Node
	for _, c := range w.named(n) {
		out = append(out, w.patternNames(c)...)
	}
	return out
}

func (w *walker) export(n treesitter.Node, name, kind string, typeOnly bool, row uint16) {
	w.h.Exports = append(w.h.Exports, export{Name: name, Kind: kind, TypeOnly: typeOnly, Start: n.Start(), End: n.End(),
		Line: w.line(n.Start()), Row: row})
	w.h.Rows[row]++
}

// requireBindings records the module-level require bindings of a declaration: const x = require('m'),
// const { a, b: c } = require('m'), const y = require('m').p.
func (w *walker) requireBindings(n treesitter.Node) {
	for _, dc := range w.named(n) {
		if w.kind(dc) != "variable_declarator" {
			continue
		}
		nm, okN := dc.Field(w.f.name)
		v, okV := dc.Field(w.f.value)
		if !okN || !okV {
			continue
		}
		member := ""
		if w.kind(v) == "member_expression" {
			obj, okO := v.Field(w.f.object)
			prop, okP := v.Field(w.f.property)
			if !okO || !okP || w.kind(prop) != "property_identifier" {
				continue
			}
			v, member = obj, w.text(prop)
		}
		if member == "" && w.kind(nm) == "identifier" && w.ownRequireMaker(v) {
			if w.makers == nil {
				w.makers = map[string]bool{}
			}
			w.makers[w.text(nm)] = true // its calls below are the module's require calls
			continue
		}
		arg, created, maker, ok := w.requireArg(v)
		if !ok {
			continue
		}
		f := fact{Form: formRequire, Start: v.Start(), End: v.End(), Row: rRequireBinding, Created: created, Maker: maker}
		f.Spec, f.Dynamic = w.specifier(arg)
		switch {
		case member != "" && w.kind(nm) == "identifier":
			f.Bindings = []binding{{Imported: member, Local: w.text(nm)}}
		case w.kind(nm) == "identifier":
			f.Bindings = []binding{{Imported: "module", Local: w.text(nm)}}
		case w.kind(nm) == "object_pattern" && member == "":
			f.Bindings = w.objectBindings(nm)
		}
		w.consumed[v.Start()] = true
		if f.Dynamic {
			w.h.Rows[rRequireDynamic]++
		} else {
			w.h.Rows[rRequireLiteral]++
		}
		w.fact(f)
	}
}

// objectBindings reads { a, b: c, d = 1, ...rest } as member bindings.
func (w *walker) objectBindings(p treesitter.Node) []binding {
	var out []binding
	for _, e := range w.named(p) {
		switch w.kind(e) {
		case "shorthand_property_identifier_pattern":
			out = append(out, binding{Imported: w.text(e), Local: w.text(e)})
		case "object_assignment_pattern":
			if l, ok := e.Field(w.f.left); ok {
				out = append(out, binding{Imported: w.text(l), Local: w.text(l)})
			}
		case "pair_pattern":
			k, okK := e.Field(w.f.key)
			v, okV := e.Field(w.f.value)
			if okK && okV && w.kind(k) != "computed_property_name" {
				if ids := w.patternNames(v); len(ids) == 1 {
					out = append(out, binding{Imported: w.name(k), Local: w.text(ids[0])})
				}
			}
		case "rest_pattern":
			if ids := w.patternNames(e); len(ids) == 1 {
				out = append(out, binding{Imported: "...", Local: w.text(ids[0])})
			}
		}
	}
	return out
}

// requireArg returns the argument of require(arg) with exactly one argument, whether the require function is
// called where it is made (createRequire(import.meta.url)(arg)), and the module-level const holding a made require
// function it calls instead (req(arg), makers) — whether createRequire is node:module's and the name that const is
// stage 2.
func (w *walker) requireArg(call treesitter.Node) (arg treesitter.Node, created bool, maker string, ok bool) {
	if w.kind(call) != "call_expression" {
		return treesitter.Node{}, false, "", false
	}
	fn, okF := call.Field(w.f.function)
	args, okA := call.Field(w.f.arguments)
	if !okF || !okA {
		return treesitter.Node{}, false, "", false
	}
	created, maker = w.ownRequireMaker(fn), ""
	if w.kind(fn) == "identifier" && w.makers[w.text(fn)] {
		maker = w.text(fn)
	}
	if !created && maker == "" && (w.kind(fn) != "identifier" || w.text(fn) != "require") {
		return treesitter.Node{}, false, "", false
	}
	a := w.named(args)
	if len(a) != 1 {
		return treesitter.Node{}, false, "", false
	}
	return a[0], created, maker, true
}

// ownRequireMaker reports createRequire(import.meta.url) or createRequire(__filename): the call that makes the
// require function of the module it is written in (Node's module.createRequire, given the module's own URL or path).
func (w *walker) ownRequireMaker(n treesitter.Node) bool {
	if w.kind(n) != "call_expression" {
		return false
	}
	fn, okF := n.Field(w.f.function)
	args, okA := n.Field(w.f.arguments)
	if !okF || !okA || w.kind(fn) != "identifier" || w.text(fn) != "createRequire" {
		return false
	}
	a := w.named(args)
	return len(a) == 1 && ownLocation(w.kind(a[0]), w.text(a[0]))
}

// ownLocation reports an expression naming the module's own location: import.meta.url, or CommonJS's __filename.
func ownLocation(kind, text string) bool {
	return kind == "member_expression" && text == "import.meta.url" || kind == "identifier" && text == "__filename"
}

// call records a dynamic import or a require call met anywhere (one a module-level binding recorded is skipped).
func (w *walker) call(n treesitter.Node) {
	if w.consumed[n.Start()] {
		return
	}
	if fn, ok := n.Field(w.f.function); ok && w.kind(fn) == "import" {
		args, okA := n.Field(w.f.arguments)
		if !okA {
			return
		}
		a := w.named(args)
		if len(a) == 0 {
			return
		}
		f := fact{Form: formDynamicImport, Start: n.Start(), End: n.End(), Row: rImportLiteral}
		if f.Spec, f.Dynamic = w.specifier(a[0]); f.Dynamic {
			f.Row = rImportDynamic
		}
		w.fact(f)
		return
	}
	if arg, created, maker, ok := w.requireArg(n); ok {
		f := fact{Form: formRequire, Start: n.Start(), End: n.End(), Row: rRequireLiteral, Created: created, Maker: maker}
		if f.Spec, f.Dynamic = w.specifier(arg); f.Dynamic {
			f.Row = rRequireDynamic
		}
		w.fact(f)
		return
	}
	if arg, ok := w.requireResolveArg(n); ok {
		// a module path named by a literal: resolved as a require of it would be (whether require is the global is
		// stage 2's, as for require); a path named at run time is the library call it is
		if spec, dynamic := w.specifier(arg); !dynamic {
			w.fact(fact{Form: formRequireResolve, Start: n.Start(), End: n.End(), Row: rRequireResolve, Spec: spec})
		}
	}
}

// requireResolveArg is the argument of require.resolve(arg), Node's resolution of a module specifier to the path of
// the module it names (options, a second argument, change where it is looked up: not read, so not recorded).
func (w *walker) requireResolveArg(call treesitter.Node) (treesitter.Node, bool) {
	fn, okF := call.Field(w.f.function)
	args, okA := call.Field(w.f.arguments)
	if !okF || !okA || w.kind(fn) != "member_expression" {
		return treesitter.Node{}, false
	}
	obj, okO := fn.Field(w.f.object)
	prop, okP := fn.Field(w.f.property)
	if !okO || !okP || w.kind(obj) != "identifier" || w.text(obj) != "require" || w.text(prop) != "resolve" {
		return treesitter.Node{}, false
	}
	a := w.named(args)
	if len(a) != 1 {
		return treesitter.Node{}, false
	}
	return a[0], true
}

// specifier is a module specifier's value: a string, or a template literal without substitutions; anything else
// is dynamic.
func (w *walker) specifier(n treesitter.Node) (string, bool) {
	if s, ok := w.str(n); ok {
		return s, false
	}
	return "", true
}

// str is the value of a string or substitution-free template literal, with escapes decoded.
func (w *walker) str(n treesitter.Node) (string, bool) {
	switch w.kind(n) {
	case "string", "template_string":
	default:
		return "", false
	}
	for _, c := range w.named(n) {
		if w.kind(c) == "template_substitution" {
			return "", false
		}
	}
	t := w.text(n)
	if len(t) < 2 {
		return "", false
	}
	return unescape(t[1 : len(t)-1]), true
}

// unescape decodes the escape sequences of a JavaScript string body (a character without a defined escape
// stands for itself, as the language defines).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		if r, n, ok := escapeAt(s, i); ok {
			b.WriteRune(r)
			i += n - 1
			continue
		}
		if s[i] != '\n' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
