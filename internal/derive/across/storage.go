package across

import (
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// storageLocals marks the locals whose storage is a cell: a local whose address is taken, one a closure captures
// (the parent sees no capture mode: it may be by reference), a by-reference capture (the parent's variable) other
// than one its parent fixes (sharedCapture), and a local of aggregate type (its parts are cells).
func (a *fn) storageLocals() {
	b := a.b
	o := &b.Ops
	a.storage = make([]bool, len(b.Locals.Type))
	a.fixedCaptures()
	mark := func(l model.LocalIx) {
		if int(l) < len(a.storage) {
			a.storage[l] = true
		}
	}
	for l, t := range b.Locals.Type {
		a.w.Add(1)
		if a.aggregate(t) {
			a.storage[l] = true
		}
	}
	for i, k := range o.Kind {
		a.w.Add(1)
		switch {
		case k == model.OpAddrLocal:
			mark(model.LocalIx(o.A[i]))
		case k == model.OpCaptureIn && a.sharedCapture(i):
			mark(model.LocalIx(o.A[i]))
		case k == model.OpClosure:
			for _, c := range a.extra(i) {
				a.w.Add(1)
				if !a.heldFixed[model.LocalIx(c)] {
					mark(model.LocalIx(c))
				}
			}
		}
	}
}

// fixedCaptures records the captures whose value no write changes once a closure holds them (derive's exact
// captures: nothing writes the variable after the closure is made, its address is not taken and no closure writes
// it), on both sides:
//   - a closure body's by-reference capture its parent fixes (d.Captures) reads one value, the one the parent held
//     when it made the closure, as a by-value capture does: every read of it inside the closure is that value,
//     whatever other code runs between two reads;
//   - a local of this body that every closure it makes captures so (derive.ExactCaptured) needs no cell: no closure
//     writes it and this body writes it no more once one is made, so its reads here are its definitions' values
//     like any local's, and each closure holds the value reaching its creation (capturedSet).
//
// A capture of aggregate type (its parts are cells) stays the variable: a part written in place after the creation
// is no definition derive's exact captures see.
func (a *fn) fixedCaptures() {
	a.fixed, a.heldFixed = map[model.LocalIx]bool{}, map[model.LocalIx]bool{}
	scalar := func(l model.LocalIx) bool { return int(l) < len(a.b.Locals.Type) && !a.aggregate(a.b.Locals.Type[l]) }
	for _, l := range a.d.Captures.Local {
		a.w.Add(1)
		if scalar(l) {
			a.fixed[l] = true
		}
	}
	held, values := derive.ExactCaptured(a.b, a.d, a.w)
	for l := range held {
		a.w.Add(1)
		if scalar(l) {
			a.heldFixed[l] = true
		}
	}
	a.heldValue = values
}

// capturedSet is the set Closure op i holds for its capture at position n, of local l: the local's storage, or for
// a local every closure captures fixed (fixedCaptures) the value reaching the creation (heldLocals proved it is
// one of the body's derived values).
func (a *fn) capturedSet(i, n int, l model.LocalIx) setID {
	if !a.heldFixed[l] {
		return a.storageOf(l)
	}
	return a.org.val[a.heldValue[[2]uint32{uint32(i), uint32(n)}]]
}

// sharedCapture reports whether CaptureIn op i reads the parent's variable itself: a by-reference capture its
// parent does not fix (fixedCaptures).
func (a *fn) sharedCapture(i int) bool {
	o := &a.b.Ops
	return model.CaptureMode(o.Sub[i]) == model.CaptureByReference && !a.fixed[model.LocalIx(o.A[i])]
}
