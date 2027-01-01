package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// stmts translates a statement list in order; a using declaration protects the rest of the list (usingRest).
func (f *fn) stmts(list []nid) {
	for i, st := range list {
		if f.overBudget(st) {
			return
		}
		if f.isUsing(st) {
			f.usingRest(st, list[i+1:])
			return
		}
		f.stmt(st, "")
	}
}

// stmt translates one statement; label is the label naming it (a labelled loop).
func (f *fn) stmt(n nid, label string) {
	s := f.s
	if s.flags[n]&(nExtra|nError) == nExtra {
		return
	}
	if s.flags[n]&(nError|nMissing) != 0 || (!compound[s.k(n)] && s.misread(n)) {
		f.gap(n)
		return
	}
	f.ensure()
	f.skippedIn(n)
	switch k := s.k(n); k {
	case "expression_statement":
		f.exprStmt(n)
	case "statement_block":
		f.blockStmt(n)
	case "empty_statement", "debugger_statement":
		f.kindRow(n)
	case "lexical_declaration", "variable_declaration":
		f.declaration(n)
	case "if_statement":
		f.ifStmt(n)
	case "while_statement", "do_statement", "for_statement", "for_in_statement":
		f.loop(n, label)
	case "switch_statement":
		f.switchStmt(n, label)
	case "labeled_statement":
		f.labeled(n)
	case "break_statement", "continue_statement":
		f.jumpStmt(n)
	case "return_statement":
		f.kindRow(n)
		v := model.NoOp
		if ch := s.children(n); len(ch) > 0 {
			v = f.expr(ch[0])
		}
		f.ret(n, v)
	case "throw_statement":
		f.kindRow(n)
		v := f.expr(s.children(n)[0])
		f.b.Ops().Panic(f.site(n), syntaxExact, v)
	case "try_statement":
		f.tryStmt(n)
	case "with_statement":
		f.kindRow(n)
		obj := f.expr(s.child(n, "object"))
		f.opaqueStmt(rWith, model.ReasonDynamicName, n, obj)
	case "hash_bang_line", "html_comment":
		f.kindRow(n) // trivia
	case "function_declaration", "generator_function_declaration", "function_signature", "interface_declaration",
		"type_alias_declaration", "import_statement", "import_alias", "ambient_declaration", "module":
		// declarations: a function is created at its scope's entry (hoist); the others have no run-time code
	case "class_declaration", "abstract_class_declaration":
		f.classDecl(n)
	case "export_statement":
		f.exportStmt(n)
	case "enum_declaration":
		f.enumDecl(n)
	case "internal_module":
		f.namespaceDecl(n)
	case "using_declaration":
		f.usingRest(n, nil)
	default:
		f.fail("%s: statement %s has no row", s.at(n), k)
	}
}

// statements are n's children as stmts takes them: its statements, and among them each text the parser skipped there that
// names something (a() b(): the second call), which stmt states as a gap.
func (s *syntax) statements(n nid) []nid {
	var out []nid
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.flags[c]&(nNamed|nExtra) == nNamed || s.flags[c]&nError != 0 && s.hidesCode(c) {
			out = append(out, c)
		}
	}
	return out
}

// skippedIn states, before compound statement n, the text the parser skipped in it outside its blocks and statements: in its
// condition, or between its parts.
func (f *fn) skippedIn(n nid) {
	s := f.s
	if s.flags[n]&nHasErr == 0 || s.k(n) == "statement_block" {
		return
	}
	for c := s.first[n]; c != noNode; c = s.next[c] {
		switch k := s.k(c); {
		case s.flags[c]&nHasErr == 0 || compound[k] && !partKinds[k] || strings.HasSuffix(k, "_statement") || strings.HasSuffix(k, "_declaration") ||
			k == "class_body" || functionKinds[s.k(n)]:
		case s.flags[c]&nError == 0:
			f.skippedIn(c)
		case s.hidesCode(c):
			f.gap(c)
		}
	}
}

// partKinds are the compound kinds that are parts of a statement, and no statement of their own.
var partKinds = map[string]bool{"else_clause": true, "catch_clause": true, "finally_clause": true, "switch_body": true, "switch_case": true,
	"switch_default": true}

// compound are the statements whose parts are translated one by one even when a part holds a syntax error.
var compound = map[string]bool{"statement_block": true, "if_statement": true, "else_clause": true, "while_statement": true,
	"do_statement": true, "for_statement": true, "for_in_statement": true, "try_statement": true, "catch_clause": true,
	"finally_clause": true, "labeled_statement": true, "switch_statement": true, "switch_body": true, "switch_case": true,
	"switch_default": true, "function_declaration": true, "generator_function_declaration": true,
	"class_declaration": true, "abstract_class_declaration": true, "export_statement": true}

// misread reports a syntax error within n that is of its own code: one in the code of a function made there (const run =
// async () => { … }) is a gap of that function's body, which states it, and leaves n read.
func (s *syntax) misread(n nid) bool {
	if s.flags[n]&nHasErr == 0 {
		return false
	}
	if s.flags[n]&(nError|nMissing) != 0 {
		return true
	}
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.k(c) == "statement_block" && functionKinds[s.k(n)] {
			continue
		}
		if s.misread(c) {
			return true
		}
	}
	return false
}

// gap is a statement holding a syntax error: not modeled, limited to the statement. It may
// read, write and call, but where hidesCode says it cannot. What it declares is known by name only: each has an unknown value,
// for what the rest of the body reads of it or a closure holds.
func (f *fn) gap(n nid) {
	f.ensure()
	o := f.opaque(rSyntaxGap, model.OpaqueSyntaxGap, model.ReasonParseRecovery, n)
	if !f.s.hidesCode(n) {
		o.Open = model.LayerControl
	}
	f.b.OpaqueStmt(o, syntaxOpen(model.ReasonParseRecovery))
	var v model.ValIx
	for i, name := range f.declaredIn(n, nil) {
		if i == 0 {
			v = f.unread(n)
		}
		f.writeBinding(f.m.b.bindAt[name], v, name, f.m.b.binds[f.m.b.bindAt[name]].kind != bVar)
	}
}

// declaredIn appends the names of the variables statement n declares in this function.
func (f *fn) declaredIn(n nid, names []nid) []nid {
	if b, ok := f.m.b.bindAt[n]; ok {
		switch f.m.b.binds[b].kind {
		case bVar, bLet, bConst, bUsing, bEnum:
			names = append(names, n)
		case bFunction, bClass, bParam, bCatch, bImport, bNamespace, bType, bTypeParam, bMember:
		}
	}
	for c := f.s.first[n]; c != noNode; c = f.s.next[c] {
		if !functionKinds[f.s.k(c)] {
			names = f.declaredIn(c, names)
		}
	}
	return names
}

// hidesCode reports whether statement n, which holds a syntax error, may read, write or call: skipped text without a
// name does nothing (a stray }), nor does the declaration of a type in which only such text is skipped (an escape in a
// template type). Of any other statement nothing is read.
func (s *syntax) hidesCode(n nid) bool {
	if s.flags[n]&nError != 0 {
		return namesAny(s.src[s.start[n]:s.end[n]])
	}
	if k := s.k(n); k != "type_alias_declaration" && k != "interface_declaration" {
		return true
	}
	return s.skipsNames(n)
}

// skipsNames reports whether the parser skipped text with a name in it within n.
func (s *syntax) skipsNames(n nid) bool {
	if s.flags[n]&nError != 0 {
		return namesAny(s.src[s.start[n]:s.end[n]])
	}
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.flags[c]&nHasErr != 0 && s.skipsNames(c) {
			return true
		}
	}
	return false
}

// exprStmt evaluates an expression for its effects. A directive prologue string ("use strict", "use client") is a
// declaration (an attribute of the file), no code.
func (f *fn) exprStmt(n nid) {
	s := f.s
	f.kindRow(n)
	ch := s.children(n)
	if len(ch) != 1 {
		f.fail("%s: expression statement of %d expressions", s.at(n), len(ch))
		return
	}
	if s.k(ch[0]) == "internal_module" {
		f.namespaceDecl(ch[0])
		return
	}
	if s.k(ch[0]) == "string" && f.inPrologue(n) {
		f.row(rPrologue)
		return
	}
	f.expr(ch[0])
}

// inPrologue reports a statement of the directive prologue: the leading string statements of a program or a
// function body.
func (f *fn) inPrologue(n nid) bool {
	s := f.s
	for _, st := range s.children(s.parent[n]) {
		if st == n {
			return true
		}
		if s.k(st) != "expression_statement" || len(s.children(st)) != 1 || s.k(s.children(st)[0]) != "string" {
			return false
		}
	}
	return false
}

// blockStmt runs a block: its function declarations are created at its entry.
func (f *fn) blockStmt(n nid) {
	f.kindRow(n)
	if sc, ok := f.m.b.scopeAt[n]; ok {
		f.hoist(sc, n)
	}
	f.stmts(f.s.statements(n))
}

// ret returns v (undefined when the statement has no value and the callable returns one) after the finalisers of
// every protected region it leaves.
func (f *fn) ret(n nid, v model.ValIx) {
	if v == model.NoOp && f.result {
		v = f.undefined(n)
	}
	if !f.leave(-1, n) {
		return
	}
	if f.result {
		f.b.Ops().Return(f.site(n), syntaxExact, f.retValue(n, v))
		return
	}
	f.b.Ops().Return(f.site(n), syntaxExact)
}

// ifStmt branches on its test's truthiness to the then block and to the else block or the join; a type guard's
// call in the test refines its argument where the guard holds.
func (f *fn) ifStmt(n nid) {
	s := f.s
	f.kindRow(n)
	cond, onTrue, onFalse := f.condition(s.child(n, "condition"))
	cond = f.truth(s.child(n, "condition"), cond)
	alt := s.child(n, "alternative")
	then, join, els := f.block(), model.NoBlock, model.NoBlock
	if alt != noNode {
		els = f.block()
		f.branch(n, cond, then, els)
	} else {
		join = f.block()
		f.branch(n, cond, then, join)
	}
	out := func(at nid) {
		if f.b.Live() {
			if join == model.NoBlock {
				join = f.block()
			}
			f.jump(at, model.EdgeCNext, join)
		}
	}
	cons := s.child(n, "consequence")
	f.b.Start(then)
	onTrue()
	f.stmt(cons, "")
	out(cons)
	if alt != noNode {
		f.b.Start(els)
		onFalse()
		f.kindRow(alt)
		for _, c := range s.children(alt) {
			f.stmt(c, "")
		}
		out(alt)
	}
	if join != model.NoBlock {
		f.b.Start(join)
		if alt == noNode {
			onFalse()
		}
	}
}

// exportStmt runs what an export statement holds: its declaration; export default of an anonymous function is a
// declaration of the module, of a class the class value written to its binding; of an identifier that is the
// binding itself (stage 2), of any other expression the expression written to the module's default binding.
func (f *fn) exportStmt(n nid) {
	s := f.s
	if d := s.child(n, "declaration"); d != noNode {
		f.stmt(d, "")
		return
	}
	v := s.child(n, "value")
	if v == noNode {
		return
	}
	x := f.m.index()
	switch s.k(v) {
	case "function_expression", "generator_function":
		if d, ok := x.declAt[v]; ok && f.m.decls[d].sub != uint8(model.CallableClosure) {
			return
		}
	case "class":
		f.classDecl(v)
		return
	}
	d := f.defaultDecl()
	if d < 0 {
		return
	}
	val := f.expr(v)
	f.b.Ops().GlobalWrite(f.stmtHead(n, syntaxExact), model.AssignReference, f.tb.Sym(symOf(f.m.path, &f.m.decls[d])), val)
}

// defaultDecl is the module's default binding stage 2 declared for export default of an expression (-1: none).
func (f *fn) defaultDecl() int {
	for i := range f.m.decls {
		d := &f.m.decls[i]
		if d.kind == model.DeclVariable && d.name == "default" && d.recv == "" && d.parent < 0 {
			return i
		}
	}
	return -1
}
