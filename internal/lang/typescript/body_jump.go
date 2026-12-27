package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// frameKind is what a statement a jump can leave is.
type frameKind uint8

const (
	frLoop    frameKind = iota + 1 // a loop: break and continue
	frBreak                        // a switch or a labelled statement: break only
	frCleanup                      // a protected region whose cleanup runs before a normal exit leaves it
)

// frame is one enclosing statement of the jump stack.
type frame struct {
	kind    frameKind
	label   string
	brk     model.BlockIx // the break target, reserved at the first break
	cont    model.BlockIx // the continue target (a loop)
	broken  bool          // a break reached brk
	sw      bool          // a switch (an unlabelled break leaves it; a labelled block it does not)
	prot    int           // the protected region the targets belong to
	cleanup func()        // frCleanup: emits the cleanup inline
	id      int           // the frame's identity in its function (push order)
}

// leaveKey is one jump statement's way out of a cleanup frame towards a target block.
type leaveKey struct {
	frame int // the innermost cleanup frame it leaves
	to    model.BlockIx
	kind  model.EdgeKind
	n     nid
}

// push opens a frame (its brk NoBlock to reserve it at the first break); its targets belong to the current
// protected region.
func (f *fn) push(fr frame) {
	fr.prot, fr.id = f.prot, f.frameSeq
	f.frameSeq++
	f.frames = append(f.frames, fr)
}

// pop closes the innermost frame and returns its break target (NoBlock when nothing broke out of it).
func (f *fn) pop() model.BlockIx {
	fr := f.frames[len(f.frames)-1]
	f.frames = f.frames[:len(f.frames)-1]
	if !fr.broken {
		return model.NoBlock
	}
	return fr.brk
}

// breakTarget reserves (once) frame k's break target.
func (f *fn) breakTarget(k int) model.BlockIx {
	fr := &f.frames[k]
	if fr.brk == model.NoBlock {
		fr.brk = f.blockIn(fr.prot)
	}
	fr.broken = true
	return fr.brk
}

// leave runs, innermost first, the cleanup of every protected region between the jump and frame target (-1: all
// of them, a return): each in a block of the region outside it, so what the cleanup raises is not handled by the
// region it leaves. It reports whether control still flows (a cleanup may itself exit).
func (f *fn) leave(target int, n nid) bool {
	prot := f.prot
	saved := f.frames
	defer func() { f.prot, f.frames = prot, saved }()
	for k := len(saved) - 1; k > target; k-- {
		fr := saved[k]
		if fr.kind != frCleanup {
			continue
		}
		x := f.blockIn(fr.prot)
		f.jump(n, model.EdgeCNext, x)
		f.b.Start(x)
		f.prot, f.frames = fr.prot, saved[:k]
		fr.cleanup()
		if !f.b.Live() {
			return false
		}
	}
	return true
}

// leaveTo is jump statement n leaving to block to (an edge of kind) out of every frame above frame k: through the
// cleanups it crosses (leave), then the jump. A cleanup holding a jump statement is translated once per path that
// runs it inline, and that statement's way out is the same blocks every time (the same cleanups, then the same
// target): it is translated once and every later copy jumps to it, so cleanups nested in cleanups that jump do not
// multiply (each level would otherwise double the copies of every level outside it).
func (f *fn) leaveTo(k int, n nid, kind model.EdgeKind, to model.BlockIx) {
	inner := -1
	for j := len(f.frames) - 1; j > k; j-- {
		if f.frames[j].kind == frCleanup {
			inner = j
			break
		}
	}
	if inner < 0 {
		f.jump(n, kind, to)
		return
	}
	key := leaveKey{frame: f.frames[inner].id, to: to, kind: kind, n: n}
	if x, ok := f.leaves[key]; ok {
		f.jump(n, model.EdgeCNext, x)
		return
	}
	x := f.blockIn(f.frames[inner].prot) // outside the cleanup's region, wherever a copy of n jumps from
	if f.leaves == nil {
		f.leaves = map[leaveKey]model.BlockIx{}
	}
	f.leaves[key] = x
	f.jump(n, model.EdgeCNext, x)
	f.b.Start(x)
	if f.leave(k, n) {
		f.jump(n, kind, to)
	}
}

// jumpStmt translates break and continue (with or without a label) through the cleanups they leave.
func (f *fn) jumpStmt(n nid) {
	s := f.s
	f.kindRow(n)
	label := ""
	if l := s.firstOfKind(n, "statement_identifier"); l != noNode {
		f.row(rStatementIdentifier)
		label = s.text(l)
	}
	cont := s.k(n) == "continue_statement"
	for k := len(f.frames) - 1; k >= 0; k-- {
		fr := &f.frames[k]
		if fr.kind == frCleanup || (cont && fr.kind != frLoop) || (label != "" && fr.label != label) {
			continue
		}
		if label == "" && !cont && fr.kind == frBreak && !fr.sw {
			continue // an unlabelled break leaves the innermost loop or switch, not a labelled block
		}
		var to model.BlockIx
		kind := model.EdgeCBreak
		if cont {
			to, kind = fr.cont, model.EdgeCContinue
		} else {
			to = f.breakTarget(k)
		}
		f.leaveTo(k, n, kind, to)
		return
	}
	f.fail("%s: %s %q outside a statement it can leave", s.at(n), s.k(n), label)
}

// labeled translates a labelled statement: a labelled loop or switch carries the label; any other statement is a
// labelled region whose break leaves it.
func (f *fn) labeled(n nid) {
	s := f.s
	f.kindRow(n)
	label := s.text(s.child(n, "label"))
	f.row(rStatementIdentifier)
	body := s.child(n, "body")
	switch s.k(body) {
	case "for_statement", "for_in_statement", "while_statement", "do_statement", "switch_statement":
		f.stmt(body, label)
		return
	}
	lb := f.block()
	f.jump(n, model.EdgeCNext, lb)
	f.b.Start(lb)
	f.push(frame{kind: frBreak, label: label, brk: model.NoBlock, cont: model.NoBlock})
	f.stmt(body, "")
	brk := f.pop()
	if brk != model.NoBlock {
		if f.b.Live() {
			f.jump(body, model.EdgeCNext, brk)
		}
		f.b.Start(brk)
	}
	f.region(model.RegionLabeled, lb, brk, label, 0, n)
}
