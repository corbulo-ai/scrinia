package lower

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Control leaving a statement: the kit keeps its own stack of the statements a jump can leave (loops, switches) and
// of the cleanups a jump runs on its way out, innermost last. A cleanup is a protected region with a finaliser: on
// a raise it runs in the finaliser block and raises again; on every other way out it runs inline before the jump.

type frameKind uint8

const (
	frLoop    frameKind = iota + 1 // break and continue
	frSwitch                       // break only
	frCleanup                      // run on the way out
	frLabel                        // a Breakable label: a break naming it leaves the labelled statement
)

type frame struct {
	kind      frameKind
	brk, cont model.BlockIx
	cleanup   func() // frCleanup: lowers the cleanup at the current point
	prot      int    // frCleanup: the region outside the cleanup's own (the cleanup's code runs there)
	label     string // frLabel: its name; frLoop: the Breakable label directly over the loop ("": none)
}

// pendingTry is a protected region translated but not yet added: regions are added when the body finishes, outer
// ones first, so a region's parent has a smaller row.
type pendingTry struct {
	head, after, handler, finally model.BlockIx
	parent                        int // the enclosing pending region (-1: none)
	site                          model.Site
}

// claim gives every block reserved since the last claim the protected region in force now. Blocks are reserved in
// order, so each block gets the region in force when it was reserved, whoever reserved it.
func (l *lowerer) claim() {
	for n := l.b.Ops().NumBlocks(); len(l.protOf) < n; {
		l.protOf = append(l.protOf, l.prot)
	}
}

// setProt makes r the region in force for the blocks reserved from now on.
func (l *lowerer) setProt(r int) {
	l.claim()
	l.prot = r
}

// block reserves a block in the region in force.
func (l *lowerer) block() model.BlockIx {
	l.claim()
	x := l.b.Block()
	l.claim()
	return x
}

// blockIn reserves a block in region r.
func (l *lowerer) blockIn(r int) model.BlockIx {
	saved := l.prot
	l.setProt(r)
	x := l.b.Block()
	l.setProt(saved)
	return x
}

// region adds a structured region (a loop, a switch): its row is counted, so the pending protected regions are
// numbered after every structured one.
func (l *lowerer) region(kind model.RegionKind, head, after model.BlockIx, flags model.RegionFlags, at ctree.Site) {
	l.b.Ops().AddRegion(kind, head, after, model.NoStr, flags, l.site(at))
	l.nreg++
}

// newTry opens a pending region inside parent.
func (l *lowerer) newTry(parent int, at ctree.Site) int {
	l.tries = append(l.tries, pendingTry{head: model.NoBlock, after: model.NoBlock, handler: model.NoBlock,
		finally: model.NoBlock, parent: parent, site: l.site(at)})
	return len(l.tries) - 1
}

// addTries adds the pending regions after the structured ones and marks the blocks each protects.
func (l *lowerer) addTries() {
	l.claim()
	ops := l.b.Ops()
	for _, t := range l.tries {
		parent := model.NoRegion
		if t.parent >= 0 {
			parent = model.RegionIx(l.nreg + t.parent)
		}
		ops.AddTryRegion(model.TrySpec{Head: t.head, After: t.after, Handler: t.handler, Finally: t.finally, Parent: parent, Site: t.site})
	}
	for x, r := range l.protOf {
		if r >= 0 {
			ops.Protect(model.BlockIx(x), model.RegionIx(l.nreg+r))
		}
	}
}

func (l *lowerer) push(f frame) { l.frames = append(l.frames, f) }

func (l *lowerer) pop() { l.frames = l.frames[:len(l.frames)-1] }

// unwind runs, innermost first, the cleanups of the frames above frame depth (all of them: depth -1), each in the
// region outside its own, and leaves the stack and the region in force as they were.
func (l *lowerer) unwind(depth int) {
	saved, savedProt := l.frames, l.prot
	for i := len(saved) - 1; i > depth && l.b.Live(); i-- {
		f := saved[i]
		if f.kind != frCleanup {
			continue
		}
		// capped at i: a frame the cleanup pushes (a with or a finally of its own) is appended to a new array, never
		// written over saved[i], the frame of the cleanup itself, which a later way out runs again
		l.frames = saved[:i:i]
		// the cleanup runs outside its own region: a raise in it does not run it again
		nb := l.blockIn(f.prot)
		l.b.Ops().Jump(model.Site{}, syn, model.EdgeCNext, nb)
		l.setProt(f.prot)
		l.b.Start(nb)
		f.cleanup()
	}
	l.frames = saved
	l.setProt(savedProt)
}

// jumpOut leaves to the innermost frame that loop accepts (a loop for continue, a loop or a switch for break),
// running the cleanups on the way.
func (l *lowerer) jumpOut(s *ctree.Stmt, cont bool) {
	for i := len(l.frames) - 1; i >= 0; i-- {
		f := l.frames[i]
		target := f.kind == frLoop || (f.kind == frSwitch && !cont)
		if s.Name != "" { // a named break leaves its label's statement; a named continue continues its loop
			target = f.label == s.Name && (f.kind == frLabel && !cont || f.kind == frLoop && cont)
		}
		if target {
			l.unwind(i)
			if !l.b.Live() {
				return
			}
			if cont {
				l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCContinue, f.cont)
			} else {
				l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCBreak, f.brk)
			}
			return
		}
	}
	l.fail("%s outside a loop at %d (label %q)", map[bool]string{true: "continue", false: "break"}[cont], s.Site.Start, s.Name)
}

// ret returns (with the value, evaluated first) after every cleanup in force has run.
func (l *lowerer) ret(s *ctree.Stmt) {
	var vals []model.ValIx
	if s.X != nil {
		vals = append(vals, l.Expr(s.X))
	}
	l.unwind(-1)
	if l.b.Live() {
		l.b.Ops().Return(l.site(s.Site), syn, vals...)
	}
}

// throw raises X, or again the value the innermost handler caught.
func (l *lowerer) throw(s *ctree.Stmt) {
	var v model.ValIx
	switch {
	case s.X != nil:
		v = l.Expr(s.X)
	case len(l.caught) > 0:
		v = l.caught[len(l.caught)-1]
	default:
		l.fail("a raise of the caught value outside a handler at %d", s.Site.Start)
		return
	}
	l.b.Ops().Panic(l.site(s.Site), syn, v)
}

// blockList lowers a block's statements; a local with a cleanup protects the rest of the block with it.
func (l *lowerer) blockList(list []*ctree.Stmt) {
	for i, c := range list {
		if c.Kind == ctree.StmtBlock && c.Group {
			l.fired(c.Row)
			l.blockList(append(append([]*ctree.Stmt(nil), c.List...), list[i+1:]...))
			return
		}
		if c.Kind == ctree.StmtLocal && c.Local.Cleanup != nil {
			l.stmt(c)
			rest, cl := list[i+1:], c.Local.Cleanup
			l.guarded(c.Site, c.Site, func() { l.blockList(rest) }, func() { l.Expr(cl) })
			return
		}
		l.stmt(c)
	}
}

// guarded runs body under cleanup: the cleanup runs inline at the normal end and before every jump out (the
// frame), and on a raise in its finaliser block, which raises the caught value again unless the cleanup itself
// leaves.
func (l *lowerer) guarded(at, catchAt ctree.Site, body, cleanup func()) {
	outer := l.prot
	rf := l.newTry(outer, at)
	head, fin := l.blockIn(rf), l.blockIn(outer)
	l.tries[rf].head, l.tries[rf].finally = head, fin
	l.b.Ops().Jump(l.site(at), syn, model.EdgeCNext, head)
	l.push(frame{kind: frCleanup, cleanup: cleanup, prot: outer})
	l.setProt(rf)
	l.b.Start(head)
	body()
	after := model.NoBlock
	if l.b.Live() {
		after = l.blockIn(outer)
		l.b.Ops().Jump(l.site(at), syn, model.EdgeCNext, after)
	}
	l.pop()
	l.setProt(outer)
	l.b.Start(fin)
	x := l.b.Ops().Catch(model.OpHead{Site: l.site(catchAt), Prov: syn, Type: basic(l.b, model.BasicUnknown, 0)})
	cleanup()
	if l.b.Live() {
		l.b.Ops().Panic(l.site(catchAt), syn, x) // the cleanup done, the caught value goes on
	}
	l.tries[rf].after = after
	if after != model.NoBlock {
		l.b.Start(after)
		cleanup()
	}
}

// try lowers a protected statement: with a finaliser, the handlers and the else part run under it (guarded); the
// body alone is protected by the handlers' region, whose handler block tests the caught value against each
// handler's types in order and raises it again when none matches.
func (l *lowerer) try(s *ctree.Stmt) {
	if s.Finally != nil {
		fin := s.Finally
		l.guarded(s.Site, fin.Site, func() { l.tryCatch(s) }, func() { l.stmt(fin) })
		return
	}
	l.tryCatch(s)
}

func (l *lowerer) tryCatch(s *ctree.Stmt) {
	if len(s.Catches) == 0 {
		l.stmt(s.Body)
		if s.Else != nil && l.b.Live() {
			l.stmt(s.Else)
		}
		return
	}
	outer := l.prot
	rh := l.newTry(outer, s.Site)
	head, hb := l.blockIn(rh), l.blockIn(outer)
	l.tries[rh].head, l.tries[rh].handler = head, hb
	after := model.NoBlock
	toAfter := func() {
		if l.b.Live() {
			if after == model.NoBlock {
				after = l.blockIn(outer)
			}
			l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, after)
		}
	}
	l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, head)
	l.setProt(rh)
	l.b.Start(head)
	l.stmt(s.Body)
	l.setProt(outer)
	if s.Else != nil && l.b.Live() {
		// the else part runs after a body that raised nothing, outside the handlers' region
		els := l.block()
		l.b.Ops().Jump(l.site(s.Else.Site), syn, model.EdgeCNext, els)
		l.b.Start(els)
		l.stmt(s.Else)
	}
	toAfter()
	l.b.Start(hb)
	caught := l.b.Ops().Catch(model.OpHead{Site: l.site(s.Catches[0].Site), Prov: syn, Type: basic(l.b, model.BasicUnknown, 0)})
	l.caught = append(l.caught, caught)
	for _, c := range s.Catches {
		if !l.handler(c, caught, toAfter) {
			break
		}
	}
	if l.b.Live() {
		l.b.Ops().Panic(l.site(s.Catches[len(s.Catches)-1].Site), syn, caught) // no handler matched: the value goes on
	}
	l.caught = l.caught[:len(l.caught)-1]
	l.tries[rh].after = after
	if after != model.NoBlock {
		l.b.Start(after)
	}
}

// handler lowers one handler at the handler block's current point: a typed handler tests the caught value against
// each of its types in order (an OpTypeAssert test per type); the first that holds binds the value as that type and
// enters the handler's body, which is lowered once. A catch-all binds the value as caught. It reports whether a
// later handler can still be reached (false after a catch-all).
func (l *lowerer) handler(c *ctree.Catch, caught model.ValIx, toAfter func()) bool {
	ops := l.b.Ops()
	lx := model.NoLocal
	if c.Local != nil {
		lx = l.b.Local(nil, c.Local.Name, l.typ(c.Local.Type), model.LocalVar, l.site(c.Local.Site))
		l.locals[c.Local.ID] = lx
	}
	bind := func(v model.ValIx) {
		if lx != model.NoLocal {
			ops.Define(l.stmtHead(c.Local.Site), model.AssignCopy, lx, v)
		}
	}
	if len(c.Types) == 0 {
		bind(caught)
		l.stmt(c.Body)
		toAfter()
		return false
	}
	bt := basic(l.b, model.BasicBool, 0)
	body := l.block()
	for _, t := range c.Types {
		ty := l.typ(t)
		test := ops.TypeAssert(model.OpHead{Site: l.site(c.Site), Prov: typed, Type: bt}, model.AssertTest, caught, ty)
		match, next := l.block(), l.block()
		ops.Branch(l.site(c.Site), syn, test, match, next)
		l.b.Start(match)
		bind(ops.TypeAssert(model.OpHead{Site: l.site(c.Site), Prov: typed, Type: ty}, model.AssertCaseBind, caught, ty))
		ops.Jump(l.site(c.Site), syn, model.EdgeCNext, body)
		l.b.Start(next)
	}
	rest := l.block() // where the next handler's tests continue: the body is laid out first
	ops.Jump(l.site(c.Site), syn, model.EdgeCNext, rest)
	l.b.Start(body)
	l.stmt(c.Body)
	toAfter()
	l.b.Start(rest)
	return true
}
