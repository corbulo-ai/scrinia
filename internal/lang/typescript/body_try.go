package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// pendingTry is a protected region translated but not yet added: regions are added
// when the body finishes, outer ones first, so a region's parent has a smaller row.
type pendingTry struct {
	head, after, handler, finally model.BlockIx
	parent                        int // the enclosing pending region (-1: none)
	site                          model.Site
	implicit                      bool // the async body's region: no statement writes it
}

// newTry opens a pending region inside parent.
func (f *fn) newTry(parent int, n nid) int {
	f.tries = append(f.tries, pendingTry{head: model.NoBlock, after: model.NoBlock, handler: model.NoBlock,
		finally: model.NoBlock, parent: parent, site: f.site(n)})
	return len(f.tries) - 1
}

// addTries adds the pending regions after the structured ones and marks the blocks each protects.
func (f *fn) addTries() {
	base := f.nreg
	for _, t := range f.tries {
		parent := model.NoRegion
		if t.parent >= 0 {
			parent = model.RegionIx(base + t.parent)
		}
		flags := model.RegionFlags(0)
		if t.implicit {
			flags = model.RegionImplicit
		}
		f.b.Ops().AddTryRegion(model.TrySpec{Head: t.head, After: t.after, Handler: t.handler, Finally: t.finally,
			Parent: parent, Flags: flags, Site: t.site})
	}
	for x, r := range f.inTry {
		f.b.Ops().Protect(x, model.RegionIx(base+r))
	}
}

// tryStmt translates try/catch/finally as two regions: the finaliser's and, inside it, the handler's; the try
// block is protected by the handler's region, the handler by the finaliser's, the finaliser's exceptional copy by
// the region outside. The finaliser runs inline before every normal exit (a jump or return leaving the try or the
// handler, and at the statement's continuation) and, on the exceptional path, in its own block that catches the
// value in flight and raises it again unless the finaliser itself exits.
func (f *fn) tryStmt(n nid) {
	s := f.s
	f.kindRow(n)
	handler, fin := s.child(n, "handler"), s.child(n, "finalizer")
	outer := f.prot
	rf, rh := -1, -1
	if fin != noNode {
		rf = f.newTry(outer, n)
	}
	inner := rf
	if handler != noNode {
		parent := outer
		if rf >= 0 {
			parent = rf
		}
		rh = f.newTry(parent, n)
		inner = rh
	}
	head := f.blockIn(inner)
	hb, fb := model.NoBlock, model.NoBlock
	if rh >= 0 {
		hb = f.blockIn(f.tries[rh].parent)
		f.tries[rh].head, f.tries[rh].handler = head, hb
	}
	if rf >= 0 {
		fb = f.blockIn(outer)
		f.tries[rf].head, f.tries[rf].finally = head, fb
	}
	finBody := s.child(fin, "body")
	cleanup := func() {
		f.kindRow(fin)
		f.blockStmt(finBody)
	}
	if rf >= 0 {
		f.push(frame{kind: frCleanup, cleanup: cleanup})
		f.frames[len(f.frames)-1].prot = outer
	}
	after := model.NoBlock
	normal := func(at nid) {
		if f.b.Live() {
			if after == model.NoBlock {
				after = f.blockIn(outer)
			}
			f.jump(at, model.EdgeCNext, after)
		}
	}
	f.jump(n, model.EdgeCNext, head)
	f.prot = inner
	f.b.Start(head)
	f.blockStmt(s.child(n, "body"))
	normal(n)
	if rh >= 0 {
		f.prot = f.tries[rh].parent
		f.b.Start(hb)
		f.catchClause(handler)
		normal(handler)
	}
	if rf >= 0 {
		f.frames = f.frames[:len(f.frames)-1]
	}
	f.prot = outer
	if rf >= 0 {
		f.b.Start(fb)
		x := f.typed(f.b.Ops().Catch(f.head(fin, f.unknown(), syntaxExact)), f.unknown())
		cleanup()
		if f.b.Live() {
			f.b.Ops().Panic(f.site(fin), syntaxExact, x)
		}
	}
	for _, r := range []int{rf, rh} {
		if r >= 0 {
			f.tries[r].after = after
		}
	}
	if after != model.NoBlock {
		f.b.Start(after)
		if rf >= 0 {
			cleanup()
		}
	}
}

// catchClause starts a handler: the caught value, bound to the clause's parameter (a pattern binds its names:
// bindPattern), then the clause's block.
func (f *fn) catchClause(c nid) {
	s := f.s
	f.kindRow(c)
	v := f.typed(f.b.Ops().Catch(f.head(c, f.unknown(), syntaxExact)), f.unknown())
	if p := s.child(c, "parameter"); p != noNode {
		if b, ok := f.m.b.bindAt[p]; ok && s.k(p) == "identifier" {
			f.writeBinding(b, v, p, true)
		} else {
			f.bindPattern(p, v, bindDefine)
		}
	}
	f.blockStmt(s.child(c, "body"))
}
