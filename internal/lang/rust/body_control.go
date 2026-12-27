package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// join collects the values control brings to the end of a branching expression (if, match, a block or loop
// broken out of with a value): its block is reserved on first use.
type joinPt struct {
	block model.BlockIx
	vals  []model.Incoming
	typ   *rt
	unit  bool // an incoming edge carries no value
}

func newJoin(want *rt) *joinPt { return &joinPt{block: model.NoBlock, typ: want} }

// arrive jumps to the join from the live block with v.
func (x *bx) arrive(j *joinPt, at treesitter.Node, v model.ValIx) {
	if !x.b.Live() {
		return
	}
	if v == model.NoOp && x.endsNowhere(at, j.typ) {
		x.b.Ops().NoReturn(x.site(at), syn)
		return
	}
	if j.block == model.NoBlock {
		j.block = x.b.Block()
	}
	if v == model.NoOp {
		j.unit = true
	} else {
		j.vals = append(j.vals, model.Incoming{From: x.b.Current(), Value: v})
		if j.typ == nil {
			j.typ = x.typeOf(v)
		}
	}
	x.b.Ops().Jump(x.site(at), syn, model.EdgeCNext, j.block)
}

// endsNowhere reports that control does not come to the end of n, an arm of a branching expression of type want: a
// block with no last expression is of type () or does not end (Reference "Block expressions"), so beside a value of
// a type that is not () it does not, whatever the macro or the call in it is.
func (x *bx) endsNowhere(n treesitter.Node, want *rt) bool {
	return x.w.kind(n) == "block" && x.lastExpr(n, false) < 0 && x.notUnit(want)
}

// notUnit reports that t is known to be another type than (). A type parameter or an associated type may stand for (),
// and so may a name whose declaration is not held (an alias of it).
func (x *bx) notUnit(t *rt) bool {
	if t = x.expand(t); t == nil {
		return false
	}
	switch t.kind {
	case model.TypeBasic:
		return t.basic != model.BasicNever && t.basic != model.BasicInvalid
	case model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeFunc:
		return true
	case model.TypeTuple:
		return len(t.mems) > 0
	case model.TypeNamed, model.TypeInstance:
		if t.sym == nil {
			return false
		}
		e := x.envOf(t.sym.Pkg)
		if e == nil {
			return false
		}
		_, declared := e.generics[t.sym.Name] // a struct or an enum
		return declared || len(e.fields[t.sym.Name]) > 0 || len(e.variants[t.sym.Name]) > 0
	case model.TypeInvalid, model.TypeParam, model.TypeMemberType, model.TypeUnresolved, model.TypeInterface:
		// a parameter, an associated type (T::Out, impl Trait) or a type not established
	case model.TypeMap, model.TypeChan, model.TypeStruct, model.TypeUnion, model.TypeIntersection, model.TypeLiteral,
		model.TypeMeta, model.TypeVariant: // not Rust's
	}
	return false
}

// land starts the join (when control reaches it) and yields the merged value: the one value when one edge
// carries it, a Merge of all when every edge carries one, none otherwise.
func (x *bx) land(j *joinPt, at treesitter.Node) model.ValIx {
	if j.block == model.NoBlock {
		return model.NoOp
	}
	x.start(j.block)
	switch {
	case j.unit || len(j.vals) == 0:
		return model.NoOp
	case len(j.vals) == 1:
		return j.vals[0].Value
	}
	return x.typedV(x.b.Ops().Merge(x.head(at, j.typ), model.MergeShortCircuit, j.vals...), j.typ)
}

// start opens a reserved block and records the finaliser region open when its code begins (the innermost: the
// latest opened whose scope has not closed; -1 for none). A block is protected by that region, not by the regions
// its number falls in: a loop's or labelled block's exit and a branch's join are reserved by the first break or
// arm that reaches them, possibly inside a droppable local's scope, but their code runs after that scope closed.
func (x *bx) start(b model.BlockIx) {
	x.b.Start(b)
	x.started(b)
}

// started records the region open for a block a helper started (ShortCircuit's).
func (x *bx) started(b model.BlockIx) {
	open := -1
	for i := len(x.tries) - 1; i >= 0; i-- {
		if x.tries[i].end == model.NoBlock {
			open = i
			break
		}
	}
	if x.startTry == nil {
		x.startTry = map[model.BlockIx]int{}
	}
	x.startTry[b] = open
}

// ensure opens a fresh block when none is open: statements after an exit are unreachable but still translated.
func (x *bx) ensure() {
	if !x.b.Live() {
		x.start(x.b.Block())
	}
}

// labelOf is the label a node carries ('a), "" for none.
func (x *bx) labelOf(n treesitter.Node) string {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && x.w.kind(c) == "label" {
			return x.w.text(c)
		}
	}
	return ""
}

func (x *bx) labelStr(l string) model.StrIx {
	if l == "" {
		return model.NoStr
	}
	return x.b.String(l)
}

// blockValue translates a block (an unsafe or const block's inner block) in a scope of its own: its statements,
// then its tail expression's value. A labelled block can be broken out of with a value.
func (x *bx) blockValue(n treesitter.Node, want *rt) model.ValIx {
	if k := x.w.kind(n); k == "unsafe_block" || k == "const_block" || k == "async_block" {
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok && x.w.kind(c) == "block" {
				return x.blockValue(c, want)
			}
		}
		return model.NoOp
	}
	label := x.labelOf(n)
	var brk *breakable
	head := model.NoBlock
	if label != "" {
		x.ensure()
		head = x.b.Current() // the block that enters the labelled block
		brk = &breakable{label: label, typ: want, depth: len(x.dscopes)}
		x.brks = append(x.brks, brk)
		x.b.PushLoop(label, false, model.NoBlock, model.NoBlock)
	}
	x.openScope(n)
	tail := x.stmts(n, want)
	x.closeScope()
	if brk == nil {
		return tail
	}
	x.brks = x.brks[:len(x.brks)-1]
	target := x.b.PopLoop()
	j := &joinPt{block: target, vals: brk.vals, typ: brk.typ, unit: brk.unit}
	if x.b.Live() {
		if j.block == model.NoBlock {
			j.block = x.b.Block()
		}
		x.arrive(j, n, tail)
	}
	v := x.land(j, n)
	x.b.Ops().AddRegion(model.RegionLabeled, head, j.block, x.labelStr(label), 0, x.site(n))
	return v
}

// stmts translates a block's statements in the current scope and returns its tail value (none without one). A
// statement-position macro whose expansion is read splices the expansion's statements here (R14): a `let` it binds
// with a name the caller wrote stays visible after it; it is the tail when it ends the block without `;`.
func (x *bx) stmts(n treesitter.Node, want *rt) model.ValIx {
	defer x.closeBlock(x.openBlock(n))
	tail := model.NoOp
	count := n.NamedChildCount()
	semi := x.exprTail == span{n.Start(), n.End()}
	last := x.lastExpr(n, semi)
	for i := range count {
		c, ok := n.NamedChild(i)
		if !ok {
			continue
		}
		if c.IsError() || c.IsMissing() {
			x.ensure()
			x.syntaxGaps(c)
			continue
		}
		x.ensure()
		x.syntaxGaps(c)
		if m, ok := x.spliced(c); ok {
			if i == last {
				if semi {
					x.exprTail = span{m.Start(), m.End()} // the value is this inner expansion's
				}
				tail = x.stmts(m, want)
			} else {
				x.stmts(m, nil)
			}
			continue
		}
		switch k := x.w.kind(c); {
		case k == "let_declaration":
			x.let(c)
		case k == "expression_statement":
			if e, ok := c.NamedChild(0); ok {
				if i == last {
					tail = x.exprWant(e, want) // a block-like expression ending the block without `;` is its value
				} else {
					x.stmtExpr(e)
				}
			}
		case k == "label" || k == "line_comment" || k == "block_comment" || k == "empty_statement" || k == "attribute_item" ||
			k == "inner_attribute_item" || itemKindsInBody[k] || k == "use_declaration" || k == "type_item" ||
			k == "extern_crate_declaration" || k == "macro_definition":
			// items declared in a body are not translated in this stage (counted pending on their rows)
		default:
			if i == last {
				tail = x.exprWant(c, want)
			} else {
				x.stmtExpr(c)
			}
		}
	}
	return tail
}

// spliced is the expansion block of a statement-position invocation (`m!(…);`, or one ending the block).
func (x *bx) spliced(c treesitter.Node) (treesitter.Node, bool) {
	m := c
	if x.w.kind(c) == "expression_statement" {
		if e, ok := c.NamedChild(0); ok {
			m = e
		}
	}
	if x.w.kind(m) != "macro_invocation" {
		return treesitter.Node{}, false
	}
	b, ok := x.fc.blocks[span{m.Start(), m.End()}]
	return b, ok
}

// lastExpr is the index of a block's tail expression (its last named child when it is an expression); -1 for none.
// semi: the block is an expression-position expansion, whose last expression statement is its value though it
// ends in `;`.
func (x *bx) lastExpr(n treesitter.Node, semi bool) int {
	for i := n.NamedChildCount() - 1; i >= 0; i-- {
		c, ok := n.NamedChild(i)
		if !ok {
			continue
		}
		switch k := x.w.kind(c); {
		case k == "line_comment" || k == "block_comment":
			continue
		case k == "expression_statement" && (semi || !x.hasToken(c, ";")):
			return i // the grammar wraps a tail if/match/loop/block in a statement without `;`
		case k == "let_declaration" || k == "expression_statement" || k == "empty_statement" || k == "label" || itemKindsInBody[k] ||
			k == "use_declaration" || k == "attribute_item" || k == "macro_definition":
			return -1
		}
		return i
	}
	return -1
}

// stmtExpr translates an expression for its effect (a macro invocation statement is an opaque statement).
func (x *bx) stmtExpr(n treesitter.Node) {
	x.expr(n)
}

// let is `let pat [: T] [= e] [else { … }];`: the value bound by the pattern (a refutable one with let-else
// branches to the else block, which diverges); without a value, the names are declared unset.
func (x *bx) let(n treesitter.Node) {
	pat := x.must(n, "pattern")
	t := x.fieldType(n, "type", x.tc)
	id, single := x.bindingIdent(pat)
	if single {
		if h := x.hint(id); h != nil {
			t = h // solved by an earlier translation of the body (R16): as if annotated
		}
	}
	val, hasVal := x.child(n, "value")
	if !hasVal {
		x.declareOnly(pat, t)
		return
	}
	wild := x.w.kind(pat) == "_"
	if wild && x.isPlaceExpr(val) {
		x.noMove++ // `let _ = place;` binds nothing and moves nothing
	}
	x.expectAt(val, t)
	v := x.exprWant(val, t)
	if wild && x.isPlaceExpr(val) {
		x.noMove--
	} else if wild {
		x.dropTemp(pat, v) // `let _ = value;`: the temporary is dropped at once
	}
	if t == nil {
		t = x.typeOf(v)
	} else {
		x.typedV(v, t)
	}
	alt, hasElse := x.child(n, "alternative")
	if !hasElse {
		x.irrefutable(pat, v)
		if single {
			x.track(n, id, val, t)
		}
		return
	}
	fail, next := x.b.Block(), x.b.Block()
	hold := x.holdDrops() // the else block runs where the pattern did not match: nothing is bound there
	x.matchPat(pat, v, t, fail)
	bound := hold()
	matched := x.b.Live()
	if matched {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, next) // past the else block, at the statement
	}
	x.start(fail)
	x.blockValue(alt, nil)
	if x.b.Live() {
		x.b.Ops().NoReturn(x.site(alt), syn) // let-else's block diverges (rustc refuses it otherwise)
	}
	if matched {
		x.start(next)
	}
	bound()
}

// heldDrop is a local a refutable pattern bound, to be registered when the pattern has matched.
type heldDrop struct {
	l    local
	at   treesitter.Node
	role model.LocalRole
}

// holdDrops holds back the registration of the locals a pattern binds while it is matched; the returned matched
// ends the holding and gives the registration, to call where the whole pattern has matched (after a let-else's
// else block, at the join of an or-pattern's alternatives). A binding owns its value only once its pattern
// matched: the blocks of the paths where it did not (the else block, the next alternative) are outside its
// finaliser region and drop nothing of it. A pattern inside a held pattern is registered with it.
func (x *bx) holdDrops() (matched func() (register func())) {
	if x.held != nil {
		return func() func() { return func() {} }
	}
	var held []heldDrop
	x.held = &held
	return func() func() {
		x.held = nil
		return func() {
			for _, h := range held {
				x.bindDrop(h.l, h.at, h.role)
			}
		}
	}
}

// declareOnly declares the names of a pattern without a value (let x;).
func (x *bx) declareOnly(pat treesitter.Node, t *rt) {
	if x.w.kind(pat) == "identifier" {
		x.bind(x.w.text(pat), t, model.LocalVar, pat)
		return
	}
	for i := range pat.NamedChildCount() {
		if c, ok := pat.NamedChild(i); ok {
			x.declareOnly(c, nil)
		}
	}
}

// ifExpr is if c { … } else { … }, if let p = e { … }, and let chains: each condition branches to the else side;
// the value is the merge of the branches' values.
func (x *bx) ifExpr(n treesitter.Node, want *rt) model.ValIx {
	cond := x.must(n, "condition")
	cons := x.must(n, "consequence")
	elseB := x.b.Block()
	x.enterCond()
	x.openScope(n)
	x.condition(cond, elseB)
	j := newJoin(want)
	cv := x.blockValue(cons, want)
	x.closeScope()
	x.arrive(j, cons, cv)
	x.leaveCond()
	x.start(elseB)
	x.enterCond()
	defer x.leaveCond()
	if alt, ok := x.child(n, "alternative"); ok {
		ev := model.NoOp
		for i := range alt.NamedChildCount() {
			if c, ok := alt.NamedChild(i); ok && (x.w.kind(c) == "block" || x.w.kind(c) == "if_expression") {
				ev = x.exprWant(c, j.typ)
			}
		}
		x.arrive(j, alt, ev)
	} else {
		x.arrive(j, n, model.NoOp)
	}
	return x.land(j, n)
}

// condition translates an if or while condition: an expression branching to its true side (the block left
// open) or to fail; a let condition's pattern test; a let chain's parts in order.
func (x *bx) condition(c treesitter.Node, fail model.BlockIx) {
	switch x.w.kind(c) {
	case "let_condition":
		pat := x.must(c, "pattern")
		val := x.must(c, "value")
		x.noMove++ // the pattern reads the value in place
		v := x.expr(val)
		x.noMove--
		x.matchPat(pat, v, x.typeOf(v), fail)
	case "let_chain":
		for i := range c.NamedChildCount() {
			if p, ok := c.NamedChild(i); ok {
				x.condition(p, fail)
			}
		}
	default:
		bt := basicT(model.BasicBool, 0)
		v := x.exprWant(c, bt)
		if x.diverged() {
			return // the condition never yields: neither side is reached from here
		}
		if v == model.NoOp { // an expression that yields no value where a bool is needed: the branch is open
			v = x.opaqueOf(c, model.ReasonNotBuilt, x.rowOfNode(c), bt)
		}
		ok := x.b.Block()
		x.b.Ops().Branch(x.site(c), syn, v, ok, fail)
		x.start(ok)
	}
}
