package ruby

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// value is node n's value as an expression.
func (x *fn) value(n *Node) *ctree.Expr {
	if n == nil {
		return nilLit(ctree.Site{})
	}
	if use := x.kept[n]; use != nil {
		return use()
	}
	at := site(n)
	switch n.T {
	case "IntegerNode", "StringNode", "SymbolNode", "NilNode", "TrueNode", "FalseNode", "FloatNode":
		if e := literal(n); e != nil {
			return e
		}
		return x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
	case "InterpolatedStringNode", "InterpolatedSymbolNode":
		return x.interpolated(n)
	case "XStringNode", "InterpolatedXStringNode": // `cmd`: Kernel#` runs the command in a shell
		var cmd *ctree.Expr
		switch {
		case n.T != "XStringNode":
			cmd = x.interpolated(n)
		case n.Lossy:
			cmd = x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
		default:
			cmd = &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("String"), Lit: model.LitString, Text: n.Str("unescaped")}
		}
		return x.libCall(at, x.selfExpr(at), "Kernel", "`", []*ctree.Expr{nilLit(at), cmd}, nil, libType("String"))
	case "RegularExpressionNode":
		if n.Lossy {
			return x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
		}
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Regexp"), Lit: model.LitRegex, Text: "/" + n.Str("unescaped") + "/" + patternFlags(n)}
	case "InterpolatedRegularExpressionNode":
		args := []*ctree.Expr{x.interpolated(n)}
		if o := patternOptions(n); o != 0 { // Regexp.new(text, options) makes the same pattern
			args = append(args, &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Integer"), Lit: model.LitInt, Text: strconv.Itoa(o), Bits: uint64(o)})
		}
		return x.libNew(at, "Regexp", args)
	case "ArrayNode":
		return x.array(at, n.L("elements"))
	case "HashNode", "KeywordHashNode":
		return x.hash(at, n.L("elements"))
	case "RangeNode":
		return x.libNew(at, "Range", []*ctree.Expr{x.value(n.N("left")), x.value(n.N("right"))})
	case "SelfNode":
		return x.selfExpr(at)
	case "ParenthesesNode":
		if b := n.N("body"); b == nil {
			return nilLit(at)
		} else if b.T == "StatementsNode" && len(b.L("body")) == 1 {
			return x.value(b.L("body")[0])
		}
		return x.viaTemp(n)
	case "StatementsNode":
		if body := n.L("body"); len(body) == 1 {
			return x.value(body[0])
		}
		return x.viaTemp(n)
	case "EmbeddedStatementsNode":
		return x.value(n.N("statements"))
	case "EmbeddedVariableNode":
		return x.value(n.N("variable"))
	case "ImplicitNode":
		return x.value(n.N("value"))
	case "ShareableConstantNode":
		return x.value(n.N("write"))
	case "IfNode", "UnlessNode":
		return x.condValue(n)
	case "BeginNode", "CaseNode", "CaseMatchNode", "WhileNode", "UntilNode", "ForNode", "ReturnNode", "BreakNode", "NextNode",
		"RetryNode", "RedoNode", "RescueModifierNode", "ElseNode", "PreExecutionNode", "PostExecutionNode", "UndefNode",
		"AliasGlobalVariableNode":
		return x.viaTemp(n)
	case "AndNode", "OrNode":
		if control(n.N("right")) {
			return x.viaTemp(n)
		}
		return &ctree.Expr{Kind: ctree.ExprLogical, Site: at, Type: unknown(), And: n.T == "AndNode", X: x.value(n.N("left")), Y: x.value(n.N("right"))}
	case "CallNode":
		if x.isRaise(n) || x.isKernelLoop(n) {
			return x.viaTemp(n)
		}
		return x.call(n)
	case "YieldNode":
		return x.yield(n)
	case "SuperNode", "ForwardingSuperNode":
		return x.super(n)
	case "LambdaNode":
		e, _ := x.closureOf(n, true)
		return e
	case "DefNode", "AliasMethodNode": // declared (decls.go); the expression's value is the method's name
		name := ""
		if n.T == "DefNode" {
			name = n.Str("name")
		}
		if name == "" {
			return nilLit(at)
		}
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Symbol"), Lit: model.LitString, Text: name}
	case "ClassNode", "ModuleNode":
		return x.classBody(n)
	case "SingletonClassNode":
		return x.singletonBody(n)
	case "MultiWriteNode":
		return x.multiWrite(n)
	case "SplatNode": // a = *b: an array of b's elements
		return x.array(at, []*Node{n})
	case "DefinedNode", "SourceFileNode", "SourceLineNode", "SourceEncodingNode", "BackReferenceReadNode",
		"NumberedReferenceReadNode", "RationalNode", "ImaginaryNode", "MatchLastLineNode", "InterpolatedMatchLastLineNode":
		return x.opaqueValue(at, x.row(n), x.u.l.t.reason(x.row(n))) // defined?'s operand is not evaluated
	case "FlipFlopNode":
		return x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct, x.value(n.N("left")), x.value(n.N("right")))
	case "MatchWriteNode": // /(?<a>.)/ =~ s: the match, then the named groups' locals, open
		call := x.value(n.N("call"))
		t, tv := x.temp(at, call)
		s := block(at, t)
		for _, tg := range n.L("targets") {
			s.List = append(s.List, x.assignTarget(tg, x.opaqueValue(site(tg), x.row(n), model.ReasonEmbeddedLanguage))...)
		}
		return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: tv()}
	case "MatchPredicateNode", "MatchRequiredNode": // v in pattern, v => pattern
		t, subj := x.temp(at, x.value(n.N("value")))
		s := block(at, t)
		v := x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct, subj()) // the test runs code on the value (caseMatch)
		if n.T == "MatchRequiredNode" {
			s.List = append(s.List, exprStmt(v))
			v = nilLit(at)
		}
		s.List = append(s.List, x.patternBinds(n.N("pattern"))...)
		return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: v}
	case "ItLocalVariableReadNode":
		return x.itLocal(n)
	case "ConstantReadNode", "ConstantPathNode":
		return x.constValue(n)
	case "CallOperatorWriteNode", "CallOrWriteNode", "CallAndWriteNode", "IndexOperatorWriteNode", "IndexOrWriteNode", "IndexAndWriteNode":
		return x.callWrite(n)
	}
	if strings.HasSuffix(n.T, "Node") && x.isVariable(n) {
		return x.variable(n)
	}
	n.doc.fail("%s at %d: no translation of its value", n.T, n.S)
	return x.opaqueValue(at, x.row(n), model.ReasonInternalFailure)
}

func (x *fn) exprs(ns []*Node) []*ctree.Expr {
	out := make([]*ctree.Expr, 0, len(ns))
	for _, n := range ns {
		out = append(out, x.value(n))
	}
	return out
}

// condValue is if/unless and the ternary as a value: a conditional expression when both arms are one expression
// with no statement, else the statement's value through a temporary.
func (x *fn) condValue(n *Node) *ctree.Expr {
	simple := func(s *Node) (*Node, bool) {
		switch {
		case s == nil:
			return nil, true
		case s.T == "StatementsNode" && len(s.L("body")) == 1:
			b := s.L("body")[0]
			return b, !holdsStatements(b)
		case s.T == "ElseNode":
			st := s.N("statements")
			if st == nil {
				return nil, true
			}
			if len(st.L("body")) == 1 {
				b := st.L("body")[0]
				return b, !holdsStatements(b)
			}
		}
		return nil, false
	}
	var other *Node
	if n.T == "IfNode" {
		other = n.N("subsequent")
	} else {
		other = n.N("else_clause")
	}
	a, okA := simple(n.N("statements"))
	b, okB := simple(other)
	if !okA || !okB {
		return x.viaTemp(n)
	}
	at := site(n)
	then, els := x.value(a), x.value(b)
	if a == nil {
		then = nilLit(at)
	}
	if b == nil {
		els = nilLit(at)
	}
	if n.T == "UnlessNode" {
		then, els = els, then
	}
	return &ctree.Expr{Kind: ctree.ExprCond, Site: at, Row: x.row(n), Type: unknown(), X: x.value(n.N("predicate")), Then: then, Else: els}
}

// holdsStatements reports a node whose value holds statements (control, or a raise).
func holdsStatements(n *Node) bool {
	switch n.T {
	case "IfNode", "UnlessNode", "BeginNode", "CaseNode", "CaseMatchNode", "WhileNode", "UntilNode", "ForNode", "ReturnNode",
		"BreakNode", "NextNode", "RetryNode", "RedoNode", "RescueModifierNode", "StatementsNode", "ParenthesesNode":
		return true
	}
	return control(n)
}

// interpolated is a string with interpolations: its parts joined, each interpolated value by its to_s.
func (x *fn) interpolated(n *Node) *ctree.Expr {
	at := site(n)
	var out *ctree.Expr
	for _, p := range n.L("parts") {
		var v *ctree.Expr
		switch p.T {
		case "StringNode":
			if v = literal(p); v == nil {
				v = x.opaqueValue(site(p), x.row(p), model.ReasonUnsupportedConstruct)
			}
		default:
			e := x.value(p)
			if lib, name := classOf(e.Type); lib && name == "String" {
				v = e
			} else if name == "" { // of no class the source fixes: its to_s, which makes a text of it
				v = &ctree.Expr{Kind: ctree.ExprConvert, Site: site(p), Type: libType("String"), Convert: model.ConvertCoerce, X: e,
					Overloadable: x.u.opDefined["to_s"]}
			} else {
				v = x.callOn(site(p), x.recvExpr(e), false, "to_s", []*ctree.Expr{nilLit(site(p))}, nil)
			}
		}
		if out == nil {
			out = v
			continue
		}
		out = &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: libType("String"), Op: model.OperatorAdd, X: out, Y: v}
	}
	if out == nil {
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("String"), Lit: model.LitString}
	}
	return out
}

// array is an array literal of elements (a splat's elements spread into it).
func (x *fn) array(at ctree.Site, elems []*Node) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: libType("Array")}
	for _, el := range elems {
		if el.T == "SplatNode" {
			v := x.value(el.N("expression"))
			v.Spread = true
			e.Args = append(e.Args, v)
			continue
		}
		e.Args = append(e.Args, x.value(el))
	}
	return e
}

// hash is a hash literal: each key's value stored under it in order, a **h's entries copied.
func (x *fn) hash(at ctree.Site, elems []*Node) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: libType("Hash"), Keys: []*ctree.Expr{}}
	for _, el := range elems {
		switch el.T {
		case "AssocNode":
			e.Keys = append(e.Keys, x.value(el.N("key")))
			e.Args = append(e.Args, x.value(el.N("value")))
		case "AssocSplatNode":
			e.Keys = append(e.Keys, nil)
			e.Args = append(e.Args, x.value(el.N("value")))
		default:
			el.doc.fail("%s at %d in a hash", el.T, el.S)
		}
	}
	return e
}

// isVariable reports a read, write or target of a local, instance, class or global variable or a constant.
func (x *fn) isVariable(n *Node) bool {
	for _, p := range []string{"LocalVariable", "InstanceVariable", "ClassVariable", "GlobalVariable", "Constant", "ConstantPath"} {
		if strings.HasPrefix(n.T, p) {
			return true
		}
	}
	return false
}

// place is where variable node n reads or writes: a fresh expression for each use (nil: no place the source fixes,
// whose reads are open and whose writes only evaluate the value).
func (x *fn) place(n *Node, write bool) *ctree.Expr {
	at := site(n)
	switch {
	case strings.HasPrefix(n.T, "LocalVariable"):
		d, _ := n.Int("depth")
		return x.local(n, n.Str("name"), int(d), write)
	case strings.HasPrefix(n.T, "InstanceVariable"):
		return x.field(at, n.Str("name"))
	case strings.HasPrefix(n.T, "ClassVariable"):
		if x.lex == nil {
			return nil
		}
		owner := x.u.varOwner(x.lex.ns, n.Str("name"))
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknown(), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: owner.qn + "::" + n.Str("name")}}
	case strings.HasPrefix(n.T, "GlobalVariable"):
		name := n.Str("name")
		if builtinGlobal(name) {
			return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Row: rowLibraryGlobal, Type: globalType(name),
				Sym: ctree.Sym{Kind: ctree.SymGlobal, Pkg: Lib, Name: name}}
		}
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknown(), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: name}}
	case strings.HasPrefix(n.T, "ConstantPath"):
		qn := x.u.qualifyDef(x.lex, n.N("target"))
		if n.T == "ConstantPathTargetNode" {
			qn = x.u.qualifyDef(x.lex, n)
		}
		if qn == "" {
			return nil
		}
		return x.constPlace(at, qn)
	case strings.HasPrefix(n.T, "Constant"):
		return x.constPlace(at, lexName(x.lex, n.Str("name")))
	}
	return nil
}

// constPlace is constant qn of the program as a place.
func (x *fn) constPlace(at ctree.Site, qn string) *ctree.Expr {
	t := unknown()
	if c := x.u.consts[qn]; c != nil && c.typ != nil {
		t = c.typ
	} else if k := x.u.nss[qn]; k != nil {
		t = classType(k)
	}
	return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: t, Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: constGlobal(qn)}}
}

// globalType is the class of an interpreter global's value (unknown where it varies).
func globalType(name string) *ctree.TypeRef {
	switch name {
	case "$stdout", "$stderr", "$stdin", "$>":
		return libType("IO")
	case "$0", "$PROGRAM_NAME":
		return libType("String")
	}
	return unknown()
}

// variable is a variable node's value: a read, or an assignment (plain, with an operator, ||=, &&=).
func (x *fn) variable(n *Node) *ctree.Expr {
	at := site(n)
	write := !strings.HasSuffix(n.T, "ReadNode")
	t := x.place(n, write)
	var val *ctree.Expr
	if v := n.N0("value"); v != nil {
		val = x.value(v)
	}
	switch {
	case strings.HasSuffix(n.T, "ReadNode"):
		if t == nil {
			return x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
		}
		return t
	case t == nil:
		if val == nil {
			return x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
		}
		return x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct, val)
	case strings.HasSuffix(n.T, "OperatorWriteNode"):
		rd := x.place(n, false)
		return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown(), Target: t,
			Y: x.binary(at, recv{e: rd, nonNil: true}, n.Str("binary_operator"), val)}
	case strings.HasSuffix(n.T, "OrWriteNode"), strings.HasSuffix(n.T, "AndWriteNode"):
		rd := x.place(n, false)
		return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown(), Target: t,
			Y: &ctree.Expr{Kind: ctree.ExprLogical, Site: at, Type: unknown(), And: strings.HasSuffix(n.T, "AndWriteNode"), X: rd, Y: val}}
	case strings.HasSuffix(n.T, "WriteNode"):
		return x.assign(n, t, val)
	}
	n.doc.fail("%s at %d: a variable form with no translation", n.T, n.S)
	return x.opaqueValue(at, x.row(n), model.ReasonInternalFailure)
}

// assign is t = v (t nil: v evaluated, stored nowhere the source fixes).
func (x *fn) assign(n *Node, t, v *ctree.Expr) *ctree.Expr {
	delete(x.assigned, holder(n)) // another record from here on
	if t == nil {
		return x.opaqueValue(site(n), x.row(n), model.ReasonUnsupportedConstruct, v)
	}
	return &ctree.Expr{Kind: ctree.ExprAssign, Site: site(n), Type: v.Type, Target: t, Y: v}
}

// assignTarget is the statements storing v into target node t (a multiple assignment's, a for's, a rescue's =>, a
// block's destructured parameter).
func (x *fn) assignTarget(t *Node, v *ctree.Expr) []*ctree.Stmt {
	at := site(t)
	switch t.T {
	case "RequiredParameterNode":
		return []*ctree.Stmt{exprStmt(x.assign(t, x.local(t, t.Str("name"), 0, true), v))}
	case "LocalVariableTargetNode", "InstanceVariableTargetNode", "ClassVariableTargetNode", "GlobalVariableTargetNode",
		"ConstantTargetNode", "ConstantPathTargetNode":
		return []*ctree.Stmt{exprStmt(x.assign(t, x.place(t, true), v))}
	case "CallTargetNode": // a.b, = v: a.b=(v)
		rv := x.recvOf(t.N("receiver"))
		return []*ctree.Stmt{exprStmt(x.callOn(at, rv, false, t.Str("name"), []*ctree.Expr{nilLit(at), v}, nil))}
	case "IndexTargetNode": // a[i], = v
		rv := x.recvOf(t.N("receiver"))
		idx := x.exprs(callArgs(t))
		return []*ctree.Stmt{exprStmt(x.indexWrite(at, x.row(t), rv, idx, v))}
	case "SplatNode":
		if e := t.N("expression"); e != nil {
			return x.assignTarget(e, x.opaqueValue(at, x.row(t), model.ReasonUnsupportedConstruct, v))
		}
		return []*ctree.Stmt{exprStmt(v)}
	case "ImplicitRestNode":
		return []*ctree.Stmt{exprStmt(v)}
	case "MultiTargetNode":
		return x.destructure(at, t, v)
	}
	t.doc.fail("%s at %d is no assignment target", t.T, t.S)
	return nil
}

// destructure stores the elements of v into the targets of a multiple assignment or a parenthesised target n: each
// left target its element by position, the rest and the targets after it values the index does not fix.
func (x *fn) destructure(at ctree.Site, n *Node, v *ctree.Expr) []*ctree.Stmt {
	t, tv := x.temp(at, v)
	out := []*ctree.Stmt{t}
	for i, l := range n.L("lefts") {
		el := &ctree.Expr{Kind: ctree.ExprIndex, Site: site(l), Row: x.row(n), Type: unknown(), X: tv(),
			Y: &ctree.Expr{Kind: ctree.ExprLit, Site: site(l), Type: libType("Integer"), Lit: model.LitInt, Text: strconv.Itoa(i), Bits: uint64(i)}}
		if !isArray(v) {
			el.Dunder = "[]"
		}
		out = append(out, x.assignTarget(l, el)...)
	}
	for _, r := range append([]*Node{n.N("rest")}, n.L("rights")...) {
		if r != nil {
			out = append(out, x.assignTarget(r, x.opaqueValue(site(r), x.row(n), model.ReasonUnsupportedConstruct, tv()))...)
		}
	}
	return out
}

func isArray(e *ctree.Expr) bool {
	t := e.Type
	return t != nil && t.Kind == ctree.TypeSlice
}

// multiWrite is a, b = v: with a literal list of as many values and no splat, each value stored in its target in
// order (a, b = b, a swaps); otherwise v's elements by position. Its value is the right side.
func (x *fn) multiWrite(n *Node) *ctree.Expr {
	at := site(n)
	val := n.N("value")
	lefts := n.L("lefts")
	if val.T == "ArrayNode" && n.N("rest") == nil && len(n.L("rights")) == 0 && len(val.L("elements")) == len(lefts) && !hasSplat(val.L("elements")) {
		s := block(at)
		var temps []func() *ctree.Expr
		for _, e := range val.L("elements") {
			t, tv := x.temp(site(e), x.value(e))
			s.List = append(s.List, t)
			temps = append(temps, tv)
		}
		coll := &ctree.Expr{Kind: ctree.ExprCollection, Site: site(val), Type: libType("Array")}
		for i, l := range lefts {
			s.List = append(s.List, x.assignTarget(l, temps[i]())...)
			coll.Args = append(coll.Args, temps[i]())
		}
		return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: coll.Type, Stmt: s, X: coll}
	}
	v := x.value(val)
	t, tv := x.temp(at, v)
	s := block(at, t)
	s.List = append(s.List, x.destructure(at, n, tv())...)
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: tv()}
}

func hasSplat(ns []*Node) bool {
	for _, n := range ns {
		if n.T == "SplatNode" {
			return true
		}
	}
	return false
}

// constValue is a constant's value: a class or module object of the program, a constant of it, a library constant,
// or open (a constant below a namespace of the program that no file defines, of a computed value).
func (x *fn) constValue(n *Node) *ctree.Expr {
	at := site(n)
	t := x.u.resolve(x.lex, n)
	switch {
	case t.ns != nil:
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: classType(t.ns), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: constGlobal(t.ns.qn)}}
	case t.c != nil:
		return x.constPlace(at, t.c.qn)
	case t.lib != "":
		if cls, ok := x.u.l.core.values[t.lib]; ok {
			return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: libType(cls), Sym: ctree.Sym{Kind: ctree.SymGlobal, Pkg: Lib, Name: constGlobal(t.lib)}}
		}
		return x.libConst(at, t.lib)
	}
	var args []*ctree.Expr
	if n.T == "ConstantPathNode" {
		if p := n.N("parent"); p != nil && p.T != "ConstantReadNode" && p.T != "ConstantPathNode" {
			args = append(args, x.value(p))
		}
	}
	return x.opaqueValue(at, rowUnresolvedConst, model.ReasonDynamicCode, args...)
}

// qualifyDef is the name a definition at path (a constant path written as a target) gives in lexical scope lex.
func (u *unit) qualifyDef(lex *lexScope, path *Node) string {
	return (&decls{u: u, known: u.lists().spaces}).qualify(lex, path)
}

// classBody is a class or module definition run where it stands: the superclass expression, then the body, with self
// the class object and the class the innermost lexical scope; its value is the body's.
func (x *fn) classBody(n *Node) *ctree.Expr {
	at := site(n)
	qn := x.u.qualifyDef(x.lex, n.N("constant_path"))
	c := x.u.nss[qn]
	s := block(at)
	if sup := n.N0("superclass"); sup != nil {
		s.List = append(s.List, exprStmt(x.value(sup)))
	}
	if c == nil { // a class of a computed path: its body's definee is not fixed
		s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonDynamicCode})
		return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: nilLit(at)}
	}
	lex, self, cls, loops, retry, redo := x.lex, x.self, x.cls, x.loops, x.retry, x.redo
	x.lex, x.self, x.cls, x.loops, x.retry, x.redo = &lexScope{ns: c, up: x.lex}, selfClass, c, nil, "", ""
	s.List = append(s.List, x.openScope(n, nil, false)...)
	if e := x.webCallAt(n); e != nil { // what a library does with the class
		s.List = append(s.List, exprStmt(e))
	}
	t, tv := x.temp(at, nilLit(at))
	t.Local.Type = unknown()
	s.List = append(s.List, t, x.into(n.N("body"), func(v *ctree.Expr) *ctree.Stmt {
		return exprStmt(&ctree.Expr{Kind: ctree.ExprAssign, Site: v.Site, Type: unknown(), Target: tv(), Y: v})
	}))
	x.closeScope()
	x.lex, x.self, x.cls, x.loops, x.retry, x.redo = lex, self, cls, loops, retry, redo
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Row: rowClassBody, Type: unknown(), Stmt: s, X: tv()}
}

// singletonBody is class << obj run where it stands: its self is a singleton class, which no value the index reads
// is.
func (x *fn) singletonBody(n *Node) *ctree.Expr {
	at := site(n)
	s := block(at, exprStmt(x.value(n.N("expression"))))
	self, cls, sc, loops, retry, redo := x.self, x.cls, x.sclass, x.loops, x.retry, x.redo
	x.self, x.sclass, x.loops, x.retry, x.redo = selfNone, true, nil, "", ""
	s.List = append(s.List, x.openScope(n, nil, false)...)
	s.List = append(s.List, x.stmt(n.N("body")))
	x.closeScope()
	x.self, x.cls, x.sclass, x.loops, x.retry, x.redo = self, cls, sc, loops, retry, redo
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: nilLit(at)}
}

// closure is a block or lambda as a value: a callable of its own capturing the enclosing scopes' locals it names
// by reference (Prism's depth), with self the enclosing callable's.
func (x *fn) closureOf(b *Node, lambda bool) (*ctree.Expr, *fn) {
	if m := x.u.given[b]; m != nil {
		return methodRef(site(b), m), nil
	}
	at, yields := site(b), x.yields
	x.yields = nil
	fc := &ctree.Func{Kind: model.CallableClosure, Site: at, Result: unknown()}
	c := &fn{u: x.u, f: x.f, fnc: fc, parent: x, lex: x.lex, self: x.self, cls: x.cls, method: x.method, blockScope: x.blockScope,
		closure: true, lambda: lambda, lambdaBody: lambda, caps: map[capKey]int{}, sent: map[*Node]bool{}, kept: map[*Node]func() *ctree.Expr{}, labels: x.labels, destructured: map[*Node]ctree.LocalID{},
		sigParams: map[*Node]*ctree.Param{}, scope: x.scope, sclass: x.sclass, condition: x.condition || x.u.records.conditions[b]}
	var p *Node
	var numbered int64
	it := false
	if bp := b.N("parameters"); bp != nil {
		switch bp.T {
		case "BlockParametersNode":
			p = bp.N("parameters")
		case "NumberedParametersNode":
			numbered, _ = bp.Int("maximum")
		case "ItParametersNode":
			it = true
		}
	}
	ids, late := c.params(p, at)
	for i := int64(1); i <= numbered; i++ {
		name := "_" + strconv.FormatInt(i, 10)
		cp := &ctree.Param{Name: name, Local: c.id(), Type: unknown(), Site: at}
		fc.Params = append(fc.Params, cp)
		ids[name] = cp.Local
	}
	var itID ctree.LocalID
	if it {
		cp := &ctree.Param{Name: "it", Local: c.id(), Type: unknown(), Site: at}
		fc.Params = append(fc.Params, cp)
		itID = cp.Local
	}
	decl := c.openScope(b, ids, false)
	c.scope.it = itID
	if first := firstParam(p); yields != nil && first != "" && !assigns(b.N("body"), first) {
		c.scope.types[first] = yields
	}
	body := block(at, decl...)
	body.List = append(body.List, c.bind(late)...)
	body.List = append(body.List, c.redoable(b.N("body"), func() *ctree.Stmt { return c.into(b.N("body"), c.returns(at)) }))
	c.closeScope()
	fc.Body = body
	return &ctree.Expr{Kind: ctree.ExprClosure, Site: at, Type: libType("Proc"), Func: fc}, c
}

// firstParam is the name of a block's first parameter, where it is a plain one ("": none).
func firstParam(p *Node) string {
	if p == nil {
		return ""
	}
	if ps := p.L("requireds"); len(ps) > 0 && ps[0].T == "RequiredParameterNode" {
		return ps[0].Str("name")
	}
	return ""
}

// assigns reports whether n assigns a local of this name.
func assigns(n *Node, name string) bool {
	if n == nil {
		return false
	}
	if strings.HasPrefix(n.T, "LocalVariable") && n.T != "LocalVariableReadNode" && n.Str("name") == name {
		return true
	}
	return slices.ContainsFunc(children(n), func(c *Node) bool { return assigns(c, name) })
}

// itLocal is it, the parameter of the innermost block written with it.
func (x *fn) itLocal(n *Node) *ctree.Expr {
	for s := x.scope; s != nil; s = s.up {
		if s.it != 0 {
			id := s.it
			if s.fn != x {
				s.ids["\x00it"] = id
				id = x.capture(s, "\x00it", false)
			}
			return &ctree.Expr{Kind: ctree.ExprLocal, Site: site(n), Type: unknown(), Local: id}
		}
	}
	return x.opaqueValue(site(n), x.row(n), model.ReasonUnsupportedConstruct)
}

// blockValue is the block the method was called with (nil: none fixed: the top level, a class body, a
// define_method's body).
func (x *fn) blockValue(at ctree.Site) *ctree.Expr {
	s := x.blockScope
	if s == nil {
		return nil
	}
	id := s.ids[blockName]
	if s.fn != x {
		id = x.capture(s, blockName, false)
	}
	return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: id}
}

// blockName is the name the method's block parameter is known by in its scope: no Ruby local can be named so.
const blockName = "&"

// yield is the call of the method's block with the arguments, passing no block.
func (x *fn) yield(n *Node) *ctree.Expr {
	at := site(n)
	args := []*ctree.Expr{nilLit(at)}
	var kws []*ctree.Expr
	if a := n.N("arguments"); a != nil {
		pos, kw := x.arguments(a.L("arguments"))
		args, kws = append(args, pos...), kw
	}
	blk := x.blockValue(at)
	if blk == nil {
		return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Type: unknown(), Call: true,
			Args: args, Keywords: kws}
	}
	return &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Row: x.row(n), Type: unknown(), X: blk, Args: args, Keywords: kws, Panics: model.PanicNilDeref}
}

// super is the call of the method's name from the ancestor after the method's owner: with its arguments (and the
// method's block when it passes none), or (zsuper) with the method's own parameters.
func (x *fn) super(n *Node) *ctree.Expr {
	at := site(n)
	m := x.method
	var args, kws []*ctree.Expr
	var bfn *fn
	blk := x.blockValue(at)
	if b := n.N("block"); b != nil {
		blk, bfn = x.blockArg(b)
	}
	if blk == nil {
		blk = nilLit(at)
	}
	switch {
	case n.T == "SuperNode":
		if a := n.N("arguments"); a != nil {
			args, kws = x.arguments(a.L("arguments"))
		}
	case m != nil && m.fn != nil && x.fnc == m.fn:
		for _, p := range m.fn.Params[1:] {
			args = append(args, &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: p.Local})
		}
		for _, p := range m.fn.SignatureParams {
			v := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: p.Local}
			switch p.Kind {
			case model.ParamKeywordOnly:
				v.Keyword = p.Name
				kws = append(kws, v)
			case model.ParamPositional, model.ParamOptional:
				args = append(args, v)
			case model.ParamRest, model.ParamVariadic, model.ParamKeywordRest: // *args, **opts: spread on
				v.Spread = true
				args = append(args, v)
			case model.ParamInvalid, model.ParamReceiver: // no Ruby signature has one
				args = append(args, x.opaqueValue(at, x.row(n), model.ReasonInternalFailure))
			}
		}
	default:
		args = []*ctree.Expr{x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)}
		args[0].Spread = true
	}
	args = append([]*ctree.Expr{blk}, args...)
	self := x.selfExpr(at)
	var e *ctree.Expr
	above := found{}
	if m != nil && m.owner != nil && m.owner.module && x.self == selfInstance {
		above = x.u.aboveModule(m)
	}
	switch {
	case above != found{}:
		if e = x.dispatch(at, recv{e: self, self: true, nonNil: true}, above, m.name, args, kws); e.Kind == ctree.ExprCall {
			e.Static = true
		}
	case m == nil || m.owner == nil || m.owner.module || x.self != selfInstance:
		e = &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowOpenCall, Reason: model.ReasonOutsideCode, Type: unknown(), Call: true, Recv: self,
			Sym: ctree.Sym{Kind: ctree.SymMethod, Name: superName(m)}, Args: args, Keywords: kws}
	default:
		ancs := x.u.ancestors(m.owner)
		from := len(ancs)
		for i, a := range ancs {
			if a.ns == m.owner {
				from = i + 1
				break
			}
		}
		e = x.dispatch(at, recv{e: self, c: m.owner, self: true, nonNil: true}, x.u.lookup(m.owner, m.name, from, false), m.name, args, kws)
		if e.Kind == ctree.ExprCall {
			e.Static = true
			if e.Sym.Pkg == Lib && e.Sym.Owner == recordBase && x.u.isModel(m.owner) { // def save = super
				x.ran(e, m.owner, m.name, n, false)
			}
		}
	}
	return x.nonLocal(at, e, bfn)
}

func superName(m *method) string {
	if m == nil {
		return "super"
	}
	return m.name
}

// callWrite is a.b op= v, a.b ||= v, a[i] op= v and kin: the receiver (and index) evaluated once, the reader
// called, then the writer with the new value; ||= and &&= write only when the read value says so. Its value is the
// new value.
func (x *fn) callWrite(n *Node) *ctree.Expr {
	at := site(n)
	s := block(at)
	r, rv := n.N("receiver"), recv{}
	if r != nil {
		rv = x.recvOf(r)
		t, tv := x.temp(at, rv.e)
		s.List = append(s.List, t)
		rv.e = tv()
	} else {
		rv = x.recvOf(nil)
	}
	fresh := func() recv { c := rv; c.e = cloneLocal(rv.e); return c }
	isIndex := strings.HasPrefix(n.T, "Index")
	var idx []func() *ctree.Expr
	if isIndex {
		for _, a := range callArgs(n) {
			t, tv := x.temp(site(a), x.value(a))
			s.List = append(s.List, t)
			idx = append(idx, tv)
		}
	}
	read := func() *ctree.Expr {
		if isIndex {
			var args []*ctree.Expr
			for _, i := range idx {
				args = append(args, i())
			}
			if len(args) == 1 {
				if e := x.index(at, x.row(n), fresh(), args[0]); e != nil {
					return e
				}
			}
			return x.callOn(at, fresh(), false, "[]", append([]*ctree.Expr{nilLit(at)}, args...), nil)
		}
		return x.callOn(at, fresh(), r == nil, n.Str("read_name"), []*ctree.Expr{nilLit(at)}, nil)
	}
	write := func(v *ctree.Expr) *ctree.Expr {
		if isIndex {
			var args []*ctree.Expr
			for _, i := range idx {
				args = append(args, i())
			}
			return x.indexWrite(at, x.row(n), fresh(), args, v)
		}
		return x.callOn(at, fresh(), r == nil, n.Str("write_name"), []*ctree.Expr{nilLit(at), v}, nil)
	}
	val := x.value(n.N("value"))
	var nv *ctree.Expr
	switch {
	case strings.HasSuffix(n.T, "OperatorWriteNode"):
		old := x.recvExpr(read())
		nv = x.binary(at, old, n.Str("binary_operator"), val)
	default:
		nv = &ctree.Expr{Kind: ctree.ExprLogical, Site: at, Type: unknown(), And: strings.HasSuffix(n.T, "AndWriteNode"), X: read(), Y: val}
	}
	t, tv := x.temp(at, nv)
	s.List = append(s.List, t, exprStmt(write(tv())))
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: tv()}
}

// cloneLocal is a fresh read of e when it reads a variable (each use of a place is its own node), else e.
func cloneLocal(e *ctree.Expr) *ctree.Expr {
	if e == nil || e.Kind != ctree.ExprLocal {
		return e
	}
	c := *e
	return &c
}

// patternFlags are the flags of a pattern literal as they are written behind it, in one order.
func patternFlags(n *Node) string {
	var out []byte
	for _, f := range []struct {
		name   string
		letter byte
	}{{"ignore_case", 'i'}, {"multi_line", 'm'}, {"extended", 'x'}, {"once", 'o'}, {"ascii_8bit", 'n'}, {"euc_jp", 'e'}, {"windows_31j", 's'}, {"utf_8", 'u'}} {
		if n.Has(f.name) {
			out = append(out, f.letter)
		}
	}
	return string(out)
}

// patternOptions are the same flags as Regexp.new takes them: Regexp::IGNORECASE, EXTENDED and MULTILINE, added up.
func patternOptions(n *Node) int {
	o := 0
	for i, name := range []string{"ignore_case", "extended", "multi_line"} {
		if n.Has(name) {
			o |= 1 << i
		}
	}
	return o
}
