package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Std macros (R10). The grammar leaves a macro's token tree unparsed; its arguments are parsed again with the same
// grammar from a buffer in which they stand at their own offsets, with a function stub and a wrapper (`g(`…`);}` for
// call-like arguments, `[`…`];}` for vec!, `let `…`;}` for a pattern) written just before and after them. Only these
// bytes are read, so the invocations of a file cost their own lengths, never each the file's. The nodes of that tree carry the file's
// offsets: the arguments anchor where they are written and translate like any expression.

// stdMacroRows are the std macros the language models and their rows.
var stdMacroRows = map[string]uint16{"vec": 370, "format": 371, "format_args": 371, "print": 372, "println": 372,
	"eprint": 372, "eprintln": 372, "write": 373, "writeln": 373, "panic": 374, "unreachable": 374, "todo": 374,
	"unimplemented": 374, "assert": 375, "assert_eq": 375, "assert_ne": 375, "debug_assert": 376,
	"debug_assert_eq": 376, "debug_assert_ne": 376, "matches": 377, "env": 378, "option_env": 378,
	"include_str": 378, "include_bytes": 378, "concat": 378, "stringify": 378, "line": 378, "file": 378,
	"column": 378, "module_path": 378, "cfg": 378, "dbg": 379, "thread_local": 381, "addr_of": 382, "addr_of_mut": 382}

// stdMacro is the std macro a macro path names: a bare name or std::/core::/alloc:: (and std::ptr:: for
// addr_of!); "" for any other.
func stdMacro(path string) string {
	segs := strings.Split(strings.ReplaceAll(path, " ", ""), "::")
	name := segs[len(segs)-1]
	if _, ok := stdMacroRows[name]; !ok {
		return ""
	}
	switch {
	case len(segs) == 1:
		return name
	case segs[0] == "std" || segs[0] == "core" || segs[0] == "alloc":
		return name
	}
	return ""
}

// loggerCrates are the crates whose macros take format arguments evaluated only when their level is enabled.
var loggerCrates = map[string]bool{"log": true, "tracing": true}

// callMacros are other crates' macros whose arguments are expressions evaluated at the invocation, as a function
// call's are, from the argument they name on (those before it are types): an invocation is a call of the macro's own
// symbol (the crate, the macro's name with its "!"), Open UnexpandedMacro, whose result is not typed. A catalogue rule
// on that symbol states what the call does. sqlx 0.7 src/macros/mod.rs: query!(sql, args…), query_as!(Type, sql,
// args…), query_scalar!(sql, args…) and their _unchecked forms check sql against the database at build time and
// bind args to its parameters in order.
var callMacros = map[string]map[string]int{
	"sqlx": {"query": 0, "query_unchecked": 0, "query_scalar": 0, "query_scalar_unchecked": 0, "query_as": 1,
		"query_as_unchecked": 1},
}

// panicMessages are the messages of the panic family invoked without arguments (rustc's own).
var panicMessages = map[string]string{"panic": "explicit panic", "unreachable": "internal error: entered unreachable code",
	"todo": "not yet implemented", "unimplemented": "not implemented"}

// macro translates a macro invocation: a std macro by its meaning, a logger macro of another crate as an opaque
// call whose arguments may run, any other as an opaque value (UnexpandedMacro).
func (x *bx) macro(n treesitter.Node, want *rt) model.ValIx {
	if path, ok := n.Field(x.fld["macro"]); ok {
		// a call macro, expanded or not: its expansion reaches a procedural macro the index does not run (sqlx's
		// query! is a macro_rules calling expand_query!), so the call of its symbol is what is known
		if crate, name, from, ok := x.callMacro(path); ok {
			if tt, ok := x.tokenTree(n); ok {
				return x.macroCall(n, int(tt.Start())+1, int(tt.End())-1, crate, name, from)
			}
		}
	}
	if b, ok := x.fc.blocks[span{n.Start(), n.End()}]; ok {
		x.exprTail = span{b.Start(), b.End()}
		return x.blockValue(b, want) // expanded (R14): its statements in a block of their own
	}
	path := x.must(n, "macro")
	tt, ok := x.tokenTree(n)
	if !ok {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	s, e := int(tt.Start())+1, int(tt.End())-1
	name := stdMacro(x.w.text(path))
	if name == "" {
		name = x.reexportedStdMacro(path)
	}
	switch name {
	case "":
		if crate, name, ok := x.logger(path); ok {
			return x.loggerCall(n, s, e, crate, name)
		}
		return x.unexpandedMacro(n, tt)
	case "vec":
		return x.vecMacro(n, s, e, want)
	case "matches":
		return x.matchesMacro(n, s, e)
	case "cfg":
		// cfg!(predicate): the bool the build's configuration gives the predicate (Reference, "Conditional
		// compilation"); its arguments are a predicate, never evaluated. The index keeps every configuration, so the
		// value is open.
		return x.opaqueOf(n, model.ReasonBuildModeDependent, rMacroCall, basicT(model.BasicBool, 0))
	}
	args, ok := x.macroArgs(s, e)
	if !ok {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	switch name {
	case "format":
		return x.fmtCall(n, args, "fmt::format", x.stringT())
	case "format_args":
		return x.formatArgs(n, args)
	case "print", "println":
		return x.fmtCall(n, args, "io::_print", tupleT())
	case "eprint", "eprintln":
		return x.fmtCall(n, args, "io::_eprint", tupleT())
	case "write", "writeln":
		return x.writeMacro(n, args)
	case "panic", "unreachable", "todo", "unimplemented":
		x.panicWith(n, name, args)
		return model.NoOp
	case "assert", "assert_eq", "assert_ne":
		x.assertMacro(n, name, args)
		return model.NoOp
	case "debug_assert", "debug_assert_eq", "debug_assert_ne":
		x.mayRun(n, model.ReasonBuildModeDependent, func() { x.assertMacro(n, strings.TrimPrefix(name, "debug_"), args) })
		return model.NoOp
	case "dbg":
		return x.dbgMacro(n, args)
	case "addr_of", "addr_of_mut":
		return x.addrOfMacro(n, name, args)
	}
	return x.constMacro(n, name, args)
}

// tokenTree is a macro invocation's token tree.
func (x *bx) tokenTree(n treesitter.Node) (treesitter.Node, bool) {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && x.w.kind(c) == "token_tree" {
			return c, true
		}
	}
	return treesitter.Node{}, false
}

// unexpandedMacro is a macro invocation the index does not expand (another crate's macro, a proc macro: maud's
// html!), an opaque value. The functions of this crate its tokens call by name — `name(…)` or `path::name(…)`
// (maud's `(arrow_up())` splice) — may be called by its expansion: each is a function value passed to an opaque call
// at the invocation (Open UnexpandedMacro), so their caller sets are open there, never closed with the call left out.
func (x *bx) unexpandedMacro(n, tt treesitter.Node) model.ValIx {
	var refs []model.ValIx
	x.namedCalls(tt, func(at treesitter.Node, segs []string) {
		r := x.resolvePath(x.tc, segs, nsValue)
		if e, ok := pick(r.entries); ok && e.kind == eFn && !e.external && e.crate == x.unitID {
			refs = append(refs, x.funcRef(at, e))
		}
	})
	if len(refs) > 0 {
		rw, _ := rowByNo(rMacroCall)
		x.b.OpaqueCall(translate.OpaqueSpec{Row: rw.Row, Kind: model.OpaqueCall, Reason: model.ReasonUnexpandedMacro,
			Open: model.LayerControl | model.LayerValue | model.LayerCall, Site: x.site(n), Type: x.tyOf(nil), Sym: model.NoSym},
			open(model.ReasonUnexpandedMacro), model.CallPlain, model.NoOp, refs...)
	}
	return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
}

// namedCalls visits each call by name in token tree tt, at any depth: an identifier, with the `ident ::` segments
// before it, followed by a parenthesised token tree (the path's segments; the identifier's node).
func (x *bx) namedCalls(tt treesitter.Node, visit func(at treesitter.Node, segs []string)) {
	n := tt.ChildCount()
	for i := range n {
		c, ok := tt.Child(i)
		if !ok {
			continue
		}
		if x.w.kind(c) == "token_tree" {
			x.namedCalls(c, visit)
			continue
		}
		if x.w.kind(c) != "identifier" || i+1 >= n {
			continue
		}
		next, ok := tt.Child(i + 1)
		if !ok || x.w.kind(next) != "token_tree" || !strings.HasPrefix(x.w.text(next), "(") {
			continue
		}
		segs := []string{x.w.text(c)}
		first := i
		for j := i - 2; j >= 0; j -= 2 {
			sep, okS := tt.Child(j + 1)
			prev, okP := tt.Child(j)
			if !okS || !okP || x.w.text(sep) != "::" || x.w.kind(prev) != "identifier" {
				break
			}
			segs = append([]string{x.w.text(prev)}, segs...)
			first = j
		}
		if first > 0 {
			if p, ok := tt.Child(first - 1); ok && (x.w.text(p) == "." || x.w.text(p) == "::") {
				continue // a method call (x.name(…)) or a path this walk did not read whole
			}
		}
		visit(c, segs)
	}
}

// logger reports a macro of a logger crate: log::info!, or info! imported from log.
func (x *bx) logger(path treesitter.Node) (crate, name string, ok bool) {
	segs := strings.Split(strings.ReplaceAll(x.w.text(path), " ", ""), "::")
	if len(segs) > 1 {
		return segs[0], strings.Join(segs[1:], "::"), loggerCrates[segs[0]]
	}
	for _, e := range x.t.lookup(x.tc.mod, segs[0], nsAll) {
		if loggerCrates[e.crate] {
			return e.crate, e.path, true
		}
	}
	return "", "", false
}

// callMacro is the crate, name and first expression argument of a callMacros macro path names: crate::name, or a
// name the module imports from such a crate.
func (x *bx) callMacro(path treesitter.Node) (crate, name string, from int, ok bool) {
	segs := strings.Split(strings.ReplaceAll(x.w.text(path), " ", ""), "::")
	if len(segs) == 2 {
		from, ok = callMacros[segs[0]][segs[1]]
		return segs[0], segs[1], from, ok
	}
	if len(segs) != 1 {
		return "", "", 0, false
	}
	for _, e := range x.t.lookup(x.tc.mod, segs[0], nsAll) {
		if f, found := callMacros[e.crate][e.path]; found {
			return e.crate, e.path, f, true
		}
	}
	return "", "", 0, false
}

// macroCall is a callMacros invocation: a call of the macro's symbol on its expression arguments.
func (x *bx) macroCall(n treesitter.Node, s, e int, crate, name string, from int) model.ValIx {
	args, ok := x.macroArgs(s, e)
	if !ok || len(args) < from {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	vals := make([]model.ValIx, 0, len(args)-from)
	for _, a := range args[from:] {
		vals = append(vals, x.expr(a))
	}
	if x.diverged() {
		return model.NoOp
	}
	p := open(model.ReasonUnexpandedMacro)
	f := x.b.Ops().FuncRef(x.headP(n, nil, p), model.FuncRefFunction,
		x.b.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: crate, Name: name + "!"}), model.NoOp)
	return x.b.Ops().Call(x.headP(n, nil, p), model.CallPlain, f, model.NoOp, vals...)
}

// reparse parses src[s:e] again as the grammar reads it between prefix and suffix inside a function body, and
// yields that body's first statement; false when the text does not parse cleanly (or the wrapper does not fit).
func (x *bx) reparse(s, e int, prefix, suffix string) (treesitter.Node, bool) {
	const stub = "fn f(){"
	at := s - len(prefix) - len(stub)
	if at < 0 {
		x.fail("macro arguments at %d: no room for the reparse wrapper", s)
		return treesitter.Node{}, false
	}
	tr, err := x.fc.fe.scratch().parse(x.fc.ctx, x.fc.grammar, x.fc.src, e+len(suffix),
		piece{at: at, text: []byte(stub)}, piece{at: s - len(prefix), text: []byte(prefix)},
		piece{at: s, text: x.fc.src[s:e]}, piece{at: e, text: []byte(suffix)})
	if err != nil {
		// %w: a parse cancelled at shutdown keeps context.Canceled in its chain, so the unit is classed transient
		// (run.classify), not an internal failure
		x.fail("reparsing macro arguments at %d: %w", s, err)
		return treesitter.Node{}, false
	}
	x.fc.trees = append(x.fc.trees, tr)
	fn, ok := tr.Root().NamedChild(0)
	if !ok || tr.Root().HasError() {
		return treesitter.Node{}, false
	}
	body, ok := fn.Field(x.fld["body"])
	if !ok {
		return treesitter.Node{}, false
	}
	return body.NamedChild(0)
}

// macroArgs are the comma-separated expressions of src[s:e] (none when empty).
func (x *bx) macroArgs(s, e int) ([]treesitter.Node, bool) {
	if strings.TrimSpace(string(x.fc.src[s:e])) == "" {
		return nil, true
	}
	st, ok := x.reparse(s, e, "g(", ");}")
	if !ok {
		return nil, false
	}
	call, ok := st.NamedChild(0)
	if !ok || x.w.kind(call) != "call_expression" {
		return nil, false
	}
	as, ok := x.child(call, "arguments")
	if !ok {
		return nil, false
	}
	var out []treesitter.Node
	for i := range as.NamedChildCount() {
		if c, ok := as.NamedChild(i); ok && x.w.kind(c) != "line_comment" && x.w.kind(c) != "block_comment" {
			out = append(out, c)
		}
	}
	return out, true
}

// stdFn is a std function's symbol.
func stdFn(name string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymFunction, Pkg: "std", Name: name}
}

// stdCallee is the std function a macro calls (std path p, resolved to its declaration; a name the shapes do not
// hold, such as format_args — a compiler builtin, no function — stays std's name) and the provenance of the call:
// Exact when the shapes declare it, else Open MissingDependency.
func (x *bx) stdCallee(p string) (translate.SymSpec, model.Provenance) {
	if x.us != nil {
		if e, ok := x.us.set.stdPath("std", strings.Split(p, "::")); ok && e.kind == eFn {
			return translate.SymSpec{Kind: model.SymFunction, Pkg: e.crate, Name: e.path}, typed
		}
	}
	return stdFn(p), open(model.ReasonMissingDependency)
}

// stringT is std's String.
func (x *bx) stringT() *rt { return x.itemType("string::String") }

// reexportedStdMacro is the std macro a path names through a re-export (log's $crate::__private_api::format_args
// is core's format_args, re-exported): the macro namespace's binding when it is core's, alloc's or std's own form;
// "" otherwise.
func (x *bx) reexportedStdMacro(path treesitter.Node) string {
	segs, ok := x.typeSegments(path)
	if !ok || len(segs) < 2 {
		return ""
	}
	r := x.resolvePath(x.tc, segs, nsMacro)
	for _, e := range r.entries {
		if e.kind == eMacro && (e.crate == "core" || e.crate == "alloc" || e.crate == "std") {
			return stdMacro(e.crate + "::" + e.path)
		}
	}
	return ""
}
