package memgraph

import (
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A dispatch call reached by an object of types none of which a candidate is stored for, at a node code outside the
// repository implements too, runs a method outside the repository (one promoted from an embedded library value, a
// library type's own): the call is open. An object is of every type it is allocated of or converted to, and a
// conversion may give it a matching type after it reached the call, so the call is judged on the object's final
// types, at the fixed point (solveOpeningEmpty), never on the types it had when it arrived.

// openUnmatched opens every dispatch call not yet open that an object of no matched type reaches, and reports whether
// it opened one.
func (vf *valueFlow) openUnmatched() bool {
	opened := false
	keys := map[uint32]string{} // creation → its types, as one key (made once per round)
	key := func(c uint32) string {
		if k, ok := keys[c]; ok {
			return k
		}
		b := make([]byte, 0, 32*len(vf.types[c]))
		for _, t := range vf.types[c] {
			b = append(b, t[:]...)
		}
		keys[c] = string(b)
		return keys[c]
	}
	for _, on := range slices.Sorted(maps.Keys(vf.dispatches)) {
		g := vf.dispatches[on]
		// the receiver var's objects of a stated type, one per set of types
		byKey := map[string]uint32{}
		vf.done.unmatchedScanned += int64(len(vf.vars[on].set))
		for _, c := range vf.vars[on].set {
			if c == vfNil || c == vfHeld || len(vf.types[c]) == 0 {
				continue
			}
			if k := key(c); byKey[k] == 0 {
				byKey[k] = c + 1
			}
		}
		if len(byKey) == 0 {
			continue
		}
		for _, si := range g.sites {
			if vf.sites[si].open == model.ReasonInvalid && vf.unmatchedAt(si, byKey) {
				vf.openSite(si, model.ReasonOutsideCode)
				vf.done.unmatchedOpened++
				opened = true
			}
		}
	}
	return opened
}

// unmatchedAt reports whether some object of objs (one per set of types, stored +1) is of no type a candidate is
// stored for at a node of dispatch site si that code outside the repository implements too.
func (vf *valueFlow) unmatchedAt(si int32, objs map[string]uint32) bool {
	for _, x := range vf.siteNodes(&vf.sites[si]) {
		nd := vf.node(x)
		if nd.closed || len(nd.untyped) > 0 {
			continue
		}
		for _, c1 := range objs {
			if !slices.ContainsFunc(vf.types[c1-1], func(t model.KeyHash) bool { return len(nd.byType[t]) > 0 }) {
				return true
			}
		}
	}
	return false
}
