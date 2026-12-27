package lower

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// switchStmt evaluates the tag once and tests the cases in source order with equality, the default skipped: no
// case matching goes to the default wherever it stands, else out. The body is laid out in source order: a case
// label starts its block, and the statement before it falls into it unless it left.
func (l *lowerer) switchStmt(s *ctree.Stmt) {
	head := l.b.Current()
	tag := l.Expr(s.X)
	var cases []*ctree.Stmt
	collectCases(s.Body, &cases)
	blocks := map[*ctree.Stmt]model.BlockIx{}
	for _, c := range cases {
		blocks[c] = l.block()
	}
	exit := l.block()
	var flags model.RegionFlags
	otherwise := exit
	for _, c := range cases {
		if c.X == nil {
			otherwise = blocks[c]
			flags |= model.RegionHasDefault
		}
	}
	bt := basic(l.b, model.BasicBool, 0)
	var tested []*ctree.Stmt
	for _, c := range cases {
		if c.X != nil {
			tested = append(tested, c)
		}
	}
	if len(tested) == 0 {
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, otherwise)
	}
	for k, c := range tested {
		done := l.enter(c.Written) // the case's comparison is written where its label is
		v := l.Expr(c.X)
		cond := l.b.Ops().Operator(model.OpHead{Site: l.site(c.X.Site), Prov: syn, Type: bt}, model.OperatorEq, tag, v)
		done()
		next := otherwise
		if k+1 < len(tested) {
			next = l.block()
		}
		l.b.Ops().Branch(l.site(c.X.Site), syn, cond, blocks[c], next)
		if k+1 < len(tested) {
			l.b.Start(next)
		}
	}
	l.push(frame{kind: frSwitch, brk: exit})
	l.caseBlocks = append(l.caseBlocks, blocks)
	if s.Body != nil && s.Body.Kind == ctree.StmtBlock {
		l.fired(s.Body.Row)
		l.blockList(s.Body.List) // the body opens no block of its own: its first case label starts one
	} else {
		l.stmt(s.Body)
	}
	if l.b.Live() {
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, exit)
	}
	l.caseBlocks = l.caseBlocks[:len(l.caseBlocks)-1]
	l.pop()
	for _, c := range cases {
		if l.fellInto[c] {
			flags |= model.RegionFallthrough
		}
	}
	l.region(model.RegionSwitch, head, exit, flags, s.Site)
	l.b.Start(exit)
}

// collectCases finds the case labels of a switch body, in source order, not those of a nested switch.
func collectCases(s *ctree.Stmt, out *[]*ctree.Stmt) {
	if s == nil || s.Kind == ctree.StmtSwitch {
		return
	}
	if s.Kind == ctree.StmtCase {
		*out = append(*out, s)
	}
	for _, c := range s.List {
		collectCases(c, out)
	}
	for _, c := range []*ctree.Stmt{s.Then, s.Else, s.Init, s.Body} {
		collectCases(c, out)
	}
}

// caseLabel starts a case's block: the statement before it falls into it.
func (l *lowerer) caseLabel(s *ctree.Stmt) {
	if len(l.caseBlocks) == 0 {
		l.fail("a case label outside a switch at %d", s.Site.Start)
		return
	}
	x, ok := l.caseBlocks[len(l.caseBlocks)-1][s]
	if !ok {
		l.fail("a case label its switch did not collect at %d", s.Site.Start)
		return
	}
	if l.b.Live() {
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCFallthrough, x)
		l.fellInto[s] = true
	}
	l.b.Start(x)
	l.stmt(s.Body)
}

// label starts the block a label names, in the region in force where it stands. A Breakable label's scope is its
// statement (Java: JLS 14.7), so two statements of one callable may carry one name: each starts a block of its own,
// which no goto names.
func (l *lowerer) label(s *ctree.Stmt) {
	var x model.BlockIx
	if s.Breakable {
		x = l.block()
	} else {
		x = l.b.LabelBlock(s.Name)
	}
	l.claim()
	l.protOf[x] = l.prot
	if l.b.Live() {
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, x)
	}
	l.b.Start(x)
	if !s.Breakable {
		l.stmt(s.Body)
		return
	}
	// a break naming the label leaves the statement: it goes to the block after it
	after := l.block()
	l.push(frame{kind: frLabel, label: s.Name, brk: after})
	if s.Body != nil && loopKinds[s.Body.Kind] {
		l.loopLabel = s.Name // the loop the label is on takes it, for a continue naming it
	}
	l.stmt(s.Body)
	l.loopLabel = ""
	l.pop()
	if l.b.Live() {
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, after)
	}
	l.b.Start(after)
}

// loopKinds are the statements a continue continues.
var loopKinds = map[ctree.StmtKind]bool{ctree.StmtWhile: true, ctree.StmtFor: true, ctree.StmtDoWhile: true, ctree.StmtForEach: true}

// takeLoopLabel is the Breakable label directly over the loop being entered ("": none), which only that loop takes.
func (l *lowerer) takeLoopLabel() string {
	s := l.loopLabel
	l.loopLabel = ""
	return s
}

// gotoStmt jumps to its label. Where a cleanup is in force, which of them the jump leaves is not known here (the
// label may be inside or outside them): the jump is recorded open, never guessed.
func (l *lowerer) gotoStmt(s *ctree.Stmt) {
	for _, f := range l.frames {
		if f.kind == frCleanup {
			l.b.OpaqueStmt(translate.OpaqueSpec{Row: l.opaqueRow(s.Row), Kind: model.OpaqueRegion, Reason: model.ReasonUnsupportedConstruct,
				Open: model.LayerControl | model.LayerCall, Site: l.site(s.Site), Sym: model.NoSym}, syn)
			break
		}
	}
	x := l.b.LabelBlock(s.Name)
	l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, x)
}
