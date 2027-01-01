package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// declWalker finds one file's declarations (phase D) in source order: the module init first, the imports of the
// header, then every declaration, member, parameter and callable, nested ones after their parent.
type declWalker struct {
	m     *mod
	s     *syntax
	decls []declIR
	ords  map[[2]string]uint32
	init  int         // the module init (-1 in a declaration file)
	of    map[int]int // binding → the declaration that declares its value (or its type)
	decor []decorator
	// topNames are the functions, classes and variables of the file's top, by name (fileNames)
	topNames map[string]nid
}

// decorator is one decorator of a declaration: its expression, evaluated by a call in the module init; the
// attribute row is written with the module init's body, which holds that call (stage 3).
type decorator struct {
	target int // the decorated declaration
	expr   nid // the decorator's expression (after @)
}

// ctx is where a declaration sits.
type ctx struct {
	owner    string // key path of the owner ("" at module level)
	recv     string // printed owner ("" at module level)
	parent   int    // the enclosing declaration (-1 at module level)
	callable int    // the callable whose code evaluates expressions here
	exported bool   // an export modifier applies
	ambient  bool   // a declare context or a declaration file: no code
	member   bool   // members of a namespace or ambient module: Exported needs an export (or an ambient context)
}

func (w *declWalker) prov() model.Provenance {
	return model.Prov(model.BasisSyntax, model.CompletenessExact)
}

// add appends a declaration under c, numbering its ordinal among the file's declarations of one owner and name.
func (w *declWalker) add(d declIR) int {
	key := [2]string{d.owner, d.name}
	d.ord = w.ords[key]
	w.ords[key]++
	if d.prov == (model.Provenance{}) {
		d.prov = w.prov()
	}
	w.decls = append(w.decls, d)
	i := len(w.decls) - 1
	if d.binding < 0 {
		return i
	}
	prev, ok := w.of[d.binding]
	switch {
	case !ok, d.kind == model.DeclCallable && d.body != noNode && w.decls[prev].kind == model.DeclCallable && w.decls[prev].body == noNode:
		w.of[d.binding] = i // an overloaded function's identity is its implementation
	case d.kind == model.DeclVariable && w.decls[prev].kind == model.DeclImport:
		w.of[d.binding] = i // a require binding's storage is its variable (variables), not the import
	}
	return i
}

// decl starts a declaration of kind/sub named name under c.
func (c ctx) decl(kind model.DeclKind, sub uint8, name string, n nid) declIR {
	return declIR{kind: kind, sub: sub, name: name, owner: c.owner, recv: c.recv, parent: c.parent, node: n, body: noNode,
		typeNode: noNode, extends: noNode, binding: -1, owner2: -1, target: importTarget{fact: -1, binding: -1, alias: noNode}}
}

// bindingOf is the binding a declaration name node declares (-1 when phase B bound none there).
func (w *declWalker) bindingOf(n nid) int {
	if i, ok := w.m.b.bindAt[n]; ok {
		return i
	}
	return -1
}

// walkFile walks the module.
func (w *declWalker) walkFile() {
	s := w.s
	w.init = -1
	ambient := s.dialect == DialectDeclaration
	if !ambient {
		d := ctx{parent: -1}.decl(model.DeclCallable, uint8(model.CallablePackageInit), "", s.root())
		d.owner, d.flags, d.body = "<init>", model.DeclHasBody, s.root()
		w.init = w.add(d)
	}
	w.imports()
	c := ctx{parent: -1, callable: w.init, ambient: ambient}
	for _, n := range s.children(s.root()) {
		w.statement(n, c)
	}
}

// statement declares what one statement declares under c, and the callables its expressions hold.
func (w *declWalker) statement(n nid, c ctx) {
	s := w.s
	if s.flags[n]&(nError|nExtra) != 0 {
		return
	}
	switch k := s.k(n); k {
	case "export_statement":
		w.exportStatement(n, c)
	case "function_declaration", "generator_function_declaration", "function_signature":
		w.function(n, c, "")
	case "class_declaration", "abstract_class_declaration":
		w.class(n, c, s.text(s.child(n, "name")), w.bindingOf(s.child(n, "name")), nil)
	case "lexical_declaration", "variable_declaration":
		w.variables(n, c)
	case "interface_declaration":
		w.iface(n, c)
	case "type_alias_declaration":
		w.alias(n, c)
	case "enum_declaration":
		w.enum(n, c)
	case "internal_module", "module":
		w.namespace(n, c)
	case "ambient_declaration":
		c.ambient = true
		for _, ch := range s.children(n) {
			if s.k(ch) == "statement_block" {
				w.global(ch, c)
				continue
			}
			w.statement(ch, c)
		}
	case "import_alias":
		w.importAlias(n, c)
	case "expression_statement":
		if ch := s.children(n); len(ch) == 1 && s.k(ch[0]) == "internal_module" {
			w.namespace(ch[0], c)
			return
		}
		w.expr(n, c, "")
	case "import_statement":
	case "statement_block":
		if c.ambient && c.member && s.globalBlock(n) {
			w.global(n, c) // global { … } inside a declare module augments the global scope
			return
		}
		w.expr(n, c, "")
	default:
		w.expr(n, c, "")
	}
}

// expr finds the callables, classes and named object members inside an expression or statement evaluated by
// c.callable; name names a function or class value this node is (its binding, key or export).
func (w *declWalker) expr(n nid, c ctx, name string) {
	s := w.s
	if n == noNode || s.flags[n]&(nError|nExtra) != 0 {
		return
	}
	if e, ok := w.m.cjsFactory[n]; ok {
		// what a UMD factory returns, module.exports in the wrapper: declared once, here, as the export
		w.cjsExportValue(e, c)
		return
	}
	w.exprNode(n, c, name)
}

// exprNode declares what expression n defines (expr, past the export a UMD factory returns).
func (w *declWalker) exprNode(n nid, c ctx, name string) {
	s := w.s
	switch k := s.k(n); k {
	case "arrow_function", "function_expression", "generator_function":
		w.closure(n, c, name)
		return
	case "class":
		w.class(n, c, name, -1, nil)
		return
	case "object":
		w.object(n, c, name)
		return
	case "function_declaration", "generator_function_declaration", "class_declaration", "abstract_class_declaration",
		"lexical_declaration", "variable_declaration", "enum_declaration", "internal_module", "interface_declaration",
		"type_alias_declaration":
		if c.parent >= 0 && w.decls[c.parent].kind == model.DeclCallable {
			w.local(n, c)
			return
		}
		if (k == "function_declaration" || k == "generator_function_declaration") && c.parent < 0 && c.callable >= 0 {
			// a function declared in a block of the module's own code: the block's binding, a closure of the module
			// initialiser created at the block's entry (hoist)
			w.local(n, c)
			return
		}
		if (k == "class_declaration" || k == "abstract_class_declaration") && c.parent < 0 && c.callable >= 0 {
			// a class declared in a block of the module's own code: the block's binding, declared with its members
			// as a class declared in a function is, a child of the module initialiser, which evaluates it
			c.parent = c.callable
			w.local(n, c)
			return
		}
		if k == "enum_declaration" && c.parent < 0 && c.callable >= 0 {
			// an enum declared in a block of the module's own code: the block's binding, declared with its members
			// as an enum declared in a function is, a child of the module initialiser, which builds its object
			c.parent = c.callable
			w.local(n, c)
			return
		}
	case "assignment_expression":
		if e, ok := w.m.cjsAt[n]; ok {
			w.cjsDecl(n, e, c)
			return
		}
	case "variable_declarator":
		if v := s.child(n, "value"); v != noNode && s.k(s.child(n, "name")) == "identifier" {
			w.expr(v, c, s.text(s.child(n, "name")))
			return
		}
	case "pair":
		w.expr(s.child(n, "value"), c, propertyName(s, s.child(n, "key")))
		return
	case "decorator":
		return // evaluated with its declaration
	case "ambient_declaration":
		c.ambient = true // declare inside a callable or a block (TS1184): what it declares has no run-time value here
	}
	if s.k(n) == "parenthesized_expression" || s.k(n) == "as_expression" || s.k(n) == "satisfies_expression" ||
		s.k(n) == "non_null_expression" {
		for _, ch := range s.children(n) {
			w.expr(ch, c, name)
		}
		return
	}
	for _, ch := range s.children(n) {
		w.expr(ch, c, "")
	}
}

// local declares what a statement inside a callable's body declares: functions are closures of the callable,
// classes and enums are its local types (an enum with its members); variables are locals (no declaration), their
// initialisers may hold callables.
func (w *declWalker) local(n nid, c ctx) {
	s := w.s
	switch s.k(n) {
	case "function_declaration", "generator_function_declaration":
		w.closure(n, c, s.text(s.child(n, "name")))
	case "class_declaration", "abstract_class_declaration":
		w.class(n, c, s.text(s.child(n, "name")), -1, nil)
	case "enum_declaration":
		w.enum(n, c)
	case "lexical_declaration", "variable_declaration":
		for _, d := range s.children(n) {
			w.expr(d, c, "")
		}
	default:
		for _, ch := range s.children(n) {
			w.expr(ch, c, "")
		}
	}
}

// propertyName is a member key as the callable naming rules spell it: an identifier or a string's value, a
// number as written, a computed key as spelled.
func propertyName(s *syntax, k nid) string {
	if k == noNode {
		return ""
	}
	if v, ok := s.str(k); ok {
		return v
	}
	return s.text(k)
}
