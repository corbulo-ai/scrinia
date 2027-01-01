package ruby

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Statements. Ruby is expression-oriented: into translates a node and hands its value to a continuation k in every
// arm that ends normally (a method's tail returns it, a statement drops it, a value context stores it in a
// temporary), so control constructs stay statements whatever position they are written in.

type cont func(*ctree.Expr) *ctree.Stmt

func (x *fn) stmt(n *Node) *ctree.Stmt {
	if n == nil {
		return &ctree.Stmt{Kind: ctree.StmtNull}
	}
	return x.into(n, exprStmt)
}

func block(at ctree.Site, list ...*ctree.Stmt) *ctree.Stmt {
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, List: list}
}

// row is node n's construct row.
func (x *fn) row(n *Node) uint16 { return x.u.l.t.row(n.T) }

func (x *fn) into(n *Node, k cont) *ctree.Stmt {
	if n == nil {
		return k(&ctree.Expr{Kind: ctree.ExprLit, Type: libType("NilClass"), Lit: model.LitNil, Text: "nil"})
	}
	at := site(n)
	switch n.T {
	case "StatementsNode":
		body := n.L("body")
		if len(body) == 0 {
			return k(nilLit(at))
		}
		out := block(at)
		for _, s := range body[:len(body)-1] {
			out.List = append(out.List, x.stmt(s))
		}
		out.List = append(out.List, x.into(body[len(body)-1], k))
		return out
	case "ParenthesesNode":
		return x.into(n.N("body"), k)
	case "BeginNode":
		return x.begin(n, k)
	case "ElseNode":
		return x.into(n.N("statements"), k)
	case "IfNode", "UnlessNode":
		return x.ifStmt(n, k)
	case "CaseNode":
		return x.caseStmt(n, k)
	case "CaseMatchNode":
		return x.caseMatch(n, k)
	case "WhileNode", "UntilNode":
		s, v := x.loop(n)
		return block(at, s, k(v))
	case "ForNode":
		return x.forStmt(n, k)
	case "ReturnNode":
		return x.ret(n)
	case "BreakNode":
		return x.brk(n)
	case "NextNode":
		return x.nextStmt(n, k)
	case "RetryNode":
		if x.retry != "" {
			return &ctree.Stmt{Kind: ctree.StmtContinue, Site: at, Row: x.row(n), Name: x.retry}
		}
		return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct}
	case "RedoNode":
		if x.redo != "" {
			return &ctree.Stmt{Kind: ctree.StmtContinue, Site: at, Row: x.row(n), Name: x.redo}
		}
		return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct}
	case "RescueModifierNode":
		return x.rescueModifier(n, k)
	case "AndNode", "OrNode":
		if r := n.N("right"); control(r) {
			t, tv := x.temp(at, x.value(n.N("left")))
			var then, els *ctree.Stmt
			if n.T == "AndNode" {
				then, els = x.into(r, k), k(tv())
			} else {
				then, els = k(tv()), x.into(r, k)
			}
			return block(at, t, &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: x.row(n), X: tv(), Then: then, Else: els})
		}
	case "CallNode":
		if x.isRaise(n) {
			return x.raise(n)
		}
		if x.isKernelLoop(n) {
			return x.kernelLoop(n, k)
		}
	case "PreExecutionNode", "PostExecutionNode", "UndefNode", "AliasGlobalVariableNode":
		return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: x.u.l.t.reason(x.row(n))}
	}
	return k(x.value(n))
}

// control reports a node that leaves its statement (return, break, next, retry, redo, raise).
func control(n *Node) bool {
	if n == nil {
		return false
	}
	switch n.T {
	case "ReturnNode", "BreakNode", "NextNode", "RetryNode", "RedoNode":
		return true
	case "CallNode":
		return n.N("receiver") == nil && (n.Str("name") == "raise" || n.Str("name") == "fail") && n.N("block") == nil
	case "ParenthesesNode":
		if b := n.N("body"); b != nil && b.T == "StatementsNode" {
			if body := b.L("body"); len(body) > 0 {
				return control(body[len(body)-1])
			}
		}
	}
	return false
}

// temp is a fresh variable holding v, declared by the statement returned, and a reader of it.
func (x *fn) temp(at ctree.Site, v *ctree.Expr) (decl *ctree.Stmt, use func() *ctree.Expr) {
	id := x.id()
	t := v.Type
	if t == nil {
		t = unknown()
	}
	s := &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: &ctree.Local{ID: id, Type: t, Init: v, Site: at}}
	return s, func() *ctree.Expr { return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: t, Local: id} }
}

// viaTemp is the value of node n holding statements: the statements run, storing the value in a temporary, which
// is the expression's value.
func (x *fn) viaTemp(n *Node) *ctree.Expr {
	at := site(n)
	t, tv := x.temp(at, nilLit(at))
	t.Local.Type = unknown()
	s := block(at, t, x.into(n, func(v *ctree.Expr) *ctree.Stmt {
		return exprStmt(&ctree.Expr{Kind: ctree.ExprAssign, Site: v.Site, Type: unknown(), Target: tv(), Y: v})
	}))
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: tv()}
}

func (x *fn) ifStmt(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	cond := x.value(n.N("predicate"))
	then := x.into(n.N("statements"), k)
	var other *Node
	if n.T == "IfNode" {
		other = n.N("subsequent")
	} else {
		other = n.N("else_clause")
	}
	els := x.into(other, k)
	if n.T == "UnlessNode" {
		then, els = els, then
	}
	return &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: x.row(n), X: cond, Then: then, Else: els}
}

// caseStmt is case/when: the subject evaluated once, then each when's values in order, each tested by its ===
// (a method of the value's class), until one holds; no arm falls through.
func (x *fn) caseStmt(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	out := block(at)
	var subj func() *ctree.Expr
	if p := n.N("predicate"); p != nil {
		t, tv := x.temp(at, x.value(p))
		out.List = append(out.List, t)
		subj = tv
	}
	tests := make([]*ctree.Expr, 0, len(n.L("conditions")))
	for _, w := range n.L("conditions") { // in source order: each when's values are evaluated when it is reached
		var test *ctree.Expr
		for _, c := range w.L("conditions") {
			var t *ctree.Expr
			switch {
			case c.T == "SplatNode":
				t = x.opaqueValue(site(c), rowCaseTest, model.ReasonOpenDispatch, x.value(c.N("expression")))
			case subj == nil:
				t = x.value(c)
			default:
				rv := x.recvOf(c)
				t = x.callOn(site(c), rv, false, "===", []*ctree.Expr{nilLit(site(c)), subj()}, nil)
			}
			if test == nil {
				test = t
			} else {
				test = &ctree.Expr{Kind: ctree.ExprLogical, Site: site(w), Type: unknown(), X: test, Y: t}
			}
		}
		tests = append(tests, test)
	}
	els := x.into(n.N("else_clause"), k)
	conds := n.L("conditions")
	for i := len(conds) - 1; i >= 0; i-- {
		els = &ctree.Stmt{Kind: ctree.StmtIf, Site: site(conds[i]), Row: x.row(conds[i]), X: tests[i], Then: x.into(conds[i].N("statements"), k), Else: els}
	}
	out.List = append(out.List, els)
	return out
}

// caseMatch is case/in: the subject evaluated once, then each pattern's test, open (the value's shape), on the subject:
// it runs === of what the pattern names with the subject, and the subject's deconstruct or deconstruct_keys. The arm is
// still reached; the locals a pattern binds hold values it does not fix.
func (x *fn) caseMatch(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	t, subj := x.temp(at, x.value(n.N("predicate")))
	out := block(at, t)
	var els *ctree.Stmt
	if e := n.N("else_clause"); e != nil {
		els = x.into(e, k)
	} else {
		els = &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, X: x.libNew(at, "NoMatchingPatternError", nil)}
	}
	arms := n.L("conditions")
	for i := len(arms) - 1; i >= 0; i-- {
		in := arms[i]
		then := block(site(in), x.patternBinds(in.N("pattern"))...)
		then.List = append(then.List, x.into(in.N("statements"), k))
		els = &ctree.Stmt{Kind: ctree.StmtIf, Site: site(in), Row: x.row(n), X: x.opaqueValue(site(in), x.row(n), model.ReasonUnsupportedConstruct, subj()),
			Then: then, Else: els}
	}
	out.List = append(out.List, els)
	return out
}

// patternBinds are the writes of the locals pattern p binds, each an open value, and the evaluation of the
// expressions it pins.
func (x *fn) patternBinds(p *Node) []*ctree.Stmt {
	var out []*ctree.Stmt
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		switch n.T {
		case "LocalVariableTargetNode":
			d, _ := n.Int("depth")
			if t := x.local(n, n.Str("name"), int(d), true); t != nil {
				out = append(out, exprStmt(&ctree.Expr{Kind: ctree.ExprAssign, Site: site(n), Type: unknown(), Target: t,
					Y: x.opaqueValue(site(n), x.row(n), model.ReasonUnsupportedConstruct)}))
			}
			return
		case "PinnedExpressionNode":
			out = append(out, exprStmt(x.value(n.N("expression"))))
			return
		case "PinnedVariableNode":
			out = append(out, exprStmt(x.value(n.N("variable"))))
			return
		case "ConstantReadNode", "ConstantPathNode":
			out = append(out, exprStmt(x.value(n)))
			return
		}
		for _, c := range children(n) {
			walk(c)
		}
	}
	walk(p)
	return out
}

// loop is while or until: its label, which break and next name, and its value (nil, or open when a break gives it
// one).
func (x *fn) loop(n *Node) (*ctree.Stmt, *ctree.Expr) {
	at := site(n)
	label := x.label("loop")
	cond := x.value(n.N("predicate"))
	if n.T == "UntilNode" {
		cond = &ctree.Expr{Kind: ctree.ExprOperator, Site: cond.Site, Type: libType("TrueClass"), Op: model.OperatorNot, X: cond}
	}
	x.loops = append(x.loops, label)
	body := x.round(n.N("statements"))
	x.loops = x.loops[:len(x.loops)-1]
	kind := ctree.StmtWhile
	if n.Has("begin_modifier") {
		kind = ctree.StmtDoWhile
	}
	s := &ctree.Stmt{Kind: ctree.StmtLabel, Site: at, Name: label, Breakable: true,
		Body: &ctree.Stmt{Kind: kind, Site: at, Row: x.row(n), X: cond, Body: body}}
	if breaksWithValue(n.N("statements")) {
		return s, x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
	}
	return s, nilLit(at)
}

// round is one round of a loop whose body is n.
func (x *fn) round(n *Node) *ctree.Stmt {
	return x.redoable(n, func() *ctree.Stmt { return x.stmt(n) })
}

// redoable is run of a loop's or a block's body n: where a redo of its own is in it, a loop that the redo starts
// again and the body's end leaves, so the loop's condition and next element, and the block's arguments, are not asked
// for again.
func (x *fn) redoable(n *Node, run func() *ctree.Stmt) *ctree.Stmt {
	saved := x.redo
	defer func() { x.redo = saved }()
	x.redo = ""
	if !ownNode(n, func(c *Node) bool { return c.T == "RedoNode" }) {
		return run()
	}
	at, label := site(n), x.label("redo")
	x.redo = label
	return &ctree.Stmt{Kind: ctree.StmtLabel, Site: at, Name: label, Breakable: true, Body: &ctree.Stmt{Kind: ctree.StmtFor, Site: at,
		Body: block(at, run(), &ctree.Stmt{Kind: ctree.StmtBreak, Site: at, Name: label})}}
}

// breaksWithValue reports a break with a value in a loop's body, outside its blocks and inner loops.
func breaksWithValue(n *Node) bool {
	return ownNode(n, func(c *Node) bool { return c.T == "BreakNode" && c.N("arguments") != nil })
}

// ownNode reports a node is holds for in a loop's or a block's body n, outside its blocks, inner loops and definitions.
func ownNode(n *Node, is func(*Node) bool) bool {
	if n == nil {
		return false
	}
	switch n.T {
	case "BlockNode", "LambdaNode", "WhileNode", "UntilNode", "ForNode", "DefNode", "ClassNode", "ModuleNode", "SingletonClassNode":
		return false
	}
	if is(n) {
		return true
	}
	for _, c := range children(n) {
		if ownNode(c, is) {
			return true
		}
	}
	return false
}

// forStmt is for x in coll: an iteration of the collection (its each), binding each element to the target; its value
// is the collection.
func (x *fn) forStmt(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	label := x.label("loop")
	t, tv := x.temp(at, x.value(n.N("collection")))
	elem := &ctree.Local{ID: x.id(), Type: unknown(), Site: site(n.N("index"))}
	x.loops = append(x.loops, label)
	body := block(at, x.assignTarget(n.N("index"), &ctree.Expr{Kind: ctree.ExprLocal, Site: elem.Site, Type: unknown(), Local: elem.ID})...)
	body.List = append(body.List, x.round(n.N("statements")))
	x.loops = x.loops[:len(x.loops)-1]
	loop := &ctree.Stmt{Kind: ctree.StmtLabel, Site: at, Name: label, Breakable: true,
		Body: &ctree.Stmt{Kind: ctree.StmtForEach, Site: at, Row: x.row(n), X: tv(), Local: elem, Body: body}}
	return block(at, t, loop, k(tv()))
}

// isKernelLoop reports loop do … end of Kernel with no arguments.
func (x *fn) isKernelLoop(n *Node) bool {
	if n.N("receiver") != nil || n.Str("name") != "loop" || n.N("arguments") != nil {
		return false
	}
	b := n.N("block")
	if b == nil || b.T != "BlockNode" || b.N("parameters") != nil {
		return false
	}
	return x.selfLookup("loop").lib == "Kernel"
}

// kernelLoop is Kernel#loop's block run in place until a break, or a StopIteration its body raises: its locals are
// fresh each time round. The label stands on the while itself, inside the rescue of StopIteration: next continues the
// loop the label is on.
func (x *fn) kernelLoop(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	b := n.N("block")
	label := x.label("loop")
	x.loops = append(x.loops, label)
	body := block(site(b), x.openScope(b, nil, false)...)
	body.List = append(body.List, x.round(b.N("body")))
	x.closeScope()
	x.loops = x.loops[:len(x.loops)-1]
	loop := &ctree.Stmt{Kind: ctree.StmtLabel, Site: at, Name: label, Breakable: true,
		Body: &ctree.Stmt{Kind: ctree.StmtFor, Site: at, Row: x.row(n), Body: body}}
	s := &ctree.Stmt{Kind: ctree.StmtTry, Site: at, Body: loop,
		Catches: []*ctree.Catch{{Types: []*ctree.TypeRef{libType("StopIteration")}, Body: block(at), Site: at}}}
	v := nilLit(at)
	if breaksWithValue(b.N("body")) {
		v = x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)
	}
	return block(at, s, k(v))
}

// args is a return's, break's or next's value: nil, its one argument, or an array of them.
func (x *fn) argsValue(n *Node) *ctree.Expr {
	at := site(n)
	a := n.N("arguments")
	if a == nil {
		return nilLit(at)
	}
	args := a.L("arguments")
	if len(args) == 1 && args[0].T != "SplatNode" {
		return x.value(args[0])
	}
	return x.array(at, args)
}

func (x *fn) ret(n *Node) *ctree.Stmt {
	at := site(n)
	v := x.argsValue(n)
	if x.closure && !x.lambda {
		// a return in a block ends the method it is written in: the block's exit is open, and so is the call it is
		// passed to (nonLocal)
		x.nonLocalReturn = true
		return block(at, exprStmt(v), &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: rowNonLocal,
			X: x.opaqueValue(at, rowNonLocal, model.ReasonUnsupportedConstruct)})
	}
	if x.fnc.Result.IsVoid() {
		return block(at, exprStmt(v), &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: x.row(n)})
	}
	return &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: x.row(n), X: v}
}

func (x *fn) brk(n *Node) *ctree.Stmt {
	at := site(n)
	v := x.argsValue(n)
	if len(x.loops) > 0 {
		return block(at, exprStmt(v), &ctree.Stmt{Kind: ctree.StmtBreak, Site: at, Row: x.row(n), Name: x.loops[len(x.loops)-1]})
	}
	if x.lambdaBody {
		return &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: x.row(n), X: v}
	}
	if x.closure {
		// a break in a block ends the call it is passed to, with this value: the block's exit and the call's value are
		// open (nonLocal)
		x.nonLocalBreak = true
		return block(at, exprStmt(v), &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: rowNonLocal,
			X: x.opaqueValue(at, rowNonLocal, model.ReasonUnsupportedConstruct)})
	}
	return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Exprs: []*ctree.Expr{v}}
}

func (x *fn) nextStmt(n *Node, _ cont) *ctree.Stmt {
	at := site(n)
	v := x.argsValue(n)
	if len(x.loops) > 0 {
		return block(at, exprStmt(v), &ctree.Stmt{Kind: ctree.StmtContinue, Site: at, Row: x.row(n), Name: x.loops[len(x.loops)-1]})
	}
	if x.closure || x.lambdaBody { // next v ends the block's run with v
		return &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: x.row(n), X: v}
	}
	return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Exprs: []*ctree.Expr{v}}
}

// begin is begin/rescue/else/ensure (a def's or block's body too): the body protected by the rescue clauses in
// order, the else part after a body that raised nothing, the ensure part on every way out. A rescue clause that
// retries runs the protected part again: it is a loop whose next round the retry starts.
func (x *fn) begin(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	resc, els, ens := n.N("rescue_clause"), n.N("else_clause"), n.N("ensure_clause")
	if resc == nil && ens == nil {
		if els == nil {
			return x.into(n.N("statements"), k)
		}
		return block(at, x.stmt(n.N("statements")), x.into(els, k))
	}
	var inner *ctree.Stmt
	switch {
	case resc != nil:
		inner = x.retrying(at, x.row(resc), x.retries(resc), func(handler func(func())) *ctree.Stmt {
			return x.protected(n, k, handler)
		})
	case els != nil:
		inner = block(at, x.stmt(n.N("statements")), x.into(els, k))
	default:
		inner = x.into(n.N("statements"), k)
	}
	if ens == nil {
		return inner
	}
	return &ctree.Stmt{Kind: ctree.StmtTry, Site: at, Row: x.row(ens), Body: inner, Finally: x.stmt(ens.N("statements"))}
}

// protected is begin node n's part under its rescue clauses, with its else part; handler translates what a retry is
// written in.
func (x *fn) protected(n *Node, k cont, handler func(func())) *ctree.Stmt {
	try := &ctree.Stmt{Kind: ctree.StmtTry, Site: site(n), Row: x.row(n)}
	if els := n.N("else_clause"); els != nil {
		try.Body, try.Else = x.stmt(n.N("statements")), x.into(els, k)
	} else {
		try.Body = x.into(n.N("statements"), k)
	}
	handler(func() {
		for r := n.N("rescue_clause"); r != nil; r = r.N("subsequent") {
			try.Catches = append(try.Catches, x.rescue(r, k))
		}
	})
	return try
}

// retrying is the protected statement try builds, whose handlers are translated in handler: where one of them retries,
// a loop whose next round the retry starts and the statement's end leaves.
func (x *fn) retrying(at ctree.Site, row uint16, retries bool, try func(handler func(func())) *ctree.Stmt) *ctree.Stmt {
	label := ""
	if retries {
		label = x.label("retry")
	}
	s := try(func(handlers func()) {
		saved := x.retry
		x.retry = label
		handlers()
		x.retry = saved
	})
	if !retries {
		return s
	}
	return &ctree.Stmt{Kind: ctree.StmtLabel, Site: at, Name: label, Breakable: true, Body: &ctree.Stmt{Kind: ctree.StmtFor, Site: at,
		Row: row, Body: block(at, s, &ctree.Stmt{Kind: ctree.StmtBreak, Site: at, Name: label})}}
}

// retries reports a retry in rescue clause r or the ones after it.
func (x *fn) retries(r *Node) bool {
	for ; r != nil; r = r.N("subsequent") {
		if x.ownRetry(r.N("statements")) {
			return true
		}
	}
	return false
}

// ownRetry reports a retry in n, part of a rescue clause, that runs the clause's begin again: outside n's definitions
// and blocks (loop's runs in place), and outside the rescue clauses of the begins in it, whose retries are their own.
func (x *fn) ownRetry(n *Node) bool {
	if n == nil {
		return false
	}
	parts := children(n)
	switch n.T {
	case "RetryNode":
		return true
	case "BlockNode", "LambdaNode", "DefNode", "ClassNode", "ModuleNode", "SingletonClassNode":
		return false
	case "BeginNode":
		parts = []*Node{n.N("statements"), n.N("else_clause"), n.N("ensure_clause")}
	case "RescueModifierNode":
		parts = []*Node{n.N("expression")}
	case "CallNode":
		if x.isKernelLoop(n) {
			parts = []*Node{n.N("block").N("body")}
		}
	}
	for _, c := range parts {
		if x.ownRetry(c) {
			return true
		}
	}
	return false
}

// rescue is one rescue clause: the classes it rescues (none written: StandardError), the target => binds the
// exception to, its body.
func (x *fn) rescue(r *Node, k cont) *ctree.Catch {
	at := site(r)
	c := &ctree.Catch{Site: at}
	for _, e := range r.L("exceptions") {
		c.Types = append(c.Types, x.exceptionType(e))
	}
	if len(c.Types) == 0 {
		c.Types = []*ctree.TypeRef{libType("StandardError")}
	}
	body := block(at)
	if ref := r.N("reference"); ref != nil {
		c.Local = &ctree.Local{ID: x.id(), Type: unknown(), Site: site(ref)}
		body.List = append(body.List, x.assignTarget(ref, &ctree.Expr{Kind: ctree.ExprLocal, Site: site(ref), Type: unknown(), Local: c.Local.ID})...)
	}
	x.handlers++
	body.List = append(body.List, x.into(r.N("statements"), k))
	x.handlers--
	c.Body = body
	return c
}

// exceptionType is the class a rescue clause's expression names (unknown for any other expression: a splat, a
// method's value).
func (x *fn) exceptionType(e *Node) *ctree.TypeRef {
	if e.T == "ConstantReadNode" || e.T == "ConstantPathNode" {
		switch t := x.u.resolve(x.lex, e); {
		case t.ns != nil:
			return ctree.PointerTo(ctree.Named(t.ns.qn))
		case t.lib != "":
			return libType(t.lib)
		}
	}
	return unknown()
}

func (x *fn) rescueModifier(n *Node, k cont) *ctree.Stmt {
	at := site(n)
	return x.retrying(at, x.row(n), x.ownRetry(n.N("rescue_expression")), func(handler func(func())) *ctree.Stmt {
		var h *ctree.Stmt
		handler(func() {
			x.handlers++
			h = x.into(n.N("rescue_expression"), k)
			x.handlers--
		})
		return &ctree.Stmt{Kind: ctree.StmtTry, Site: at, Row: x.row(n), Body: x.into(n.N("expression"), k),
			Catches: []*ctree.Catch{{Types: []*ctree.TypeRef{libType("StandardError")}, Body: h, Site: at}}}
	})
}

// isRaise reports Kernel's raise or fail called with no receiver and no block.
func (x *fn) isRaise(n *Node) bool {
	name := n.Str("name")
	if n.N("receiver") != nil || name != "raise" && name != "fail" || n.N("block") != nil {
		return false
	}
	return x.selfLookup(name).lib == "Kernel"
}

// raise is raise: no argument re-raises the exception being rescued (elsewhere $!, open); a class (and a message) an
// instance of it; a string a RuntimeError of it; any other value that value.
func (x *fn) raise(n *Node) *ctree.Stmt {
	at := site(n)
	args := callArgs(n)
	if len(args) == 0 {
		if x.handlers > 0 {
			return &ctree.Stmt{Kind: ctree.StmtThrow, Site: at}
		}
		return &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, X: x.opaqueValue(at, x.row(n), model.ReasonUnsupportedConstruct)}
	}
	var exc *ctree.Expr
	rest := x.exprs(args[1:])
	switch a := args[0]; a.T {
	case "ConstantReadNode", "ConstantPathNode":
		rv := x.recvOf(a)
		exc = x.callOn(site(a), rv, false, "new", append([]*ctree.Expr{nilLit(at)}, rest...), nil)
	case "StringNode", "InterpolatedStringNode":
		exc = x.libNew(at, "RuntimeError", append([]*ctree.Expr{x.value(a)}, rest...))
	default:
		exc = x.value(a)
		if len(rest) > 0 {
			exc = x.callOn(site(a), recv{e: exc}, false, "exception", append([]*ctree.Expr{nilLit(at)}, rest...), nil)
		}
	}
	return &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, X: exc}
}

// libNew is a new instance of library class cls with arguments args (after the block).
func (x *fn) libNew(at ctree.Site, cls string, args []*ctree.Expr) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: libType(cls), Recv: x.libConst(at, cls),
		Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: Lib, Owner: metaName(cls), Name: "new"}, Args: append([]*ctree.Expr{nilLit(at)}, args...)}
}

// libConst is library constant path as a value: its class or module object.
func (x *fn) libConst(at ctree.Site, path string) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: libType(metaName(path)), Sym: ctree.Sym{Kind: ctree.SymGlobal, Pkg: Lib, Name: constGlobal(path)}}
}
