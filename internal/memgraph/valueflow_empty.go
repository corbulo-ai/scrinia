package memgraph

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A site the value-flow run leaves closed must name what it runs (a callee, a channel's make) or be reached by nil
// alone (no site is closed for want of a row). A site whose watched set is closed and
// empty, or holds values that run nothing here (an object no stored candidate of its node runs on), is reached by
// something the run does not place: a caller it does not bind, a shape with no rule. Its watched var is Open
// (NotBuilt) and the run goes on from there, so what that var flows to is open too (a callable whose receiver is
// opened runs every stored candidate, its results open), until no site is left closed with nothing.

// vfNil is the value nil (a nil literal, undefined, or the zero value of a type whose zero is nil): a site reached
// by it alone runs nothing and is decided. It is no node: the record leaves it out of its sets.
const vfNil = ^uint32(0) - 2

// solveOpeningEmpty solves to a fixed point, opens the var of every site left closed with nothing and every dispatch
// call an object of no matched type reaches (openUnmatched), and solves again, until no such site is left: each
// round only opens, so it ends, and each decides on a fixed point, so no delivery order changes it.
func (vf *valueFlow) solveOpeningEmpty(ctx context.Context) error {
	for {
		vf.done.rounds++
		if err := vf.solve(ctx); err != nil {
			return err
		}
		// a call opened for an unmatched object may bring values to the sites after it: they are judged empty only
		// once no such call is left to open
		// a field read or write whose base holds no object reads the declaration's place or fills every object's
		// place (valueflow_objfields.go): what it reaches may be a call opened above or a site judged empty below.
		// Both are decided on this fixed point, in this order, and go on in one round.
		unmatched := vf.openUnmatched()
		if vf.recvUnmatched() {
			unmatched = true // the objects handed may bring values to sites after them, as a call opened does
		}
		empty := vf.emptyObjBases()
		if unmatched {
			vf.done.roundsUnmatched++
		}
		if empty {
			vf.done.roundsEmptyBases++
		}
		if unmatched || empty {
			continue
		}
		if !vf.openEmpty() {
			return nil
		}
		vf.done.roundsEmpty++
	}
}

// openEmpty opens the watched var of every site closed with nothing and reports whether it opened one.
func (vf *valueFlow) openEmpty() bool {
	opened := false
	for si := range vf.sites {
		s := &vf.sites[si]
		if s.kind == model.ValueSiteInvalid || s.open != model.ReasonInvalid {
			continue
		}
		v := &vf.vars[s.on]
		if v.why != model.ReasonInvalid || vf.onlyNil(v.set) || vf.names(s, v.set) {
			continue
		}
		vf.setOpen(s.on, model.ReasonNotBuilt)
		opened = true
	}
	return opened
}

// onlyNil reports whether set is nil alone (not empty).
func (vf *valueFlow) onlyNil(set []uint32) bool {
	for _, c := range set {
		if c != vfNil {
			return false
		}
	}
	return len(set) > 0
}

// names reports whether site s, its watched var holding set, runs a callable (bound, or any of a closed node's
// candidates) or, a channel op, names a make.
func (vf *valueFlow) names(s *vfSite, set []uint32) bool {
	if s.kind != model.ValueSiteChannel {
		return len(s.bound) > 0 || s.all
	}
	for _, c := range set {
		if c < vfHeld && vf.gr.Op[c] == model.OpChanMake { // vfOther, vfNil and vfHeld are no node
			return true
		}
	}
	return false
}
