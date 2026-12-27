package memgraph

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// belowHeld is the generation's below run as a load holds it (model.BelowRecord): the record, and its key rows by
// the held key node. A load holds no record before publication stores it, or when the run failed (absent, detail):
// every call decision is then Open for that reason.
type belowHeld struct {
	rec    *model.BelowRecord
	keyRow map[uint32]uint32 // held key node → its row of rec.Keys
	keys   *keyDAG           // the written-below key sets, indexed by key
	absent model.Reason
	detail string
	// writers are writersBelow's answers by (site, key) (belowcall.go), made on first use while the record is held:
	// they read only the record and the closed function-value calls it holds (HoldForward), which change only when
	// another record is held. Questions running concurrently share them (recomputed per call decision, 12% of
	// a sync run).
	writers *sync.Map
	// defUse are the record's def-use edges by held memory node (defuse.go)
	defUse *defUseHeld
	// memo is the bytes writers and the key sets' memo (keyDAG.reach) hold, charged with the lifetime caches
	// (life_charge.go) and returned when the record is dropped (dropBelow)
	memo *atomic.Int64
}

// memoGrew states that the record's memos grew by n bytes (writers, keys).
func (b *belowHeld) memoGrew(gr *Graph, n int64) {
	if b.memo != nil {
		b.memo.Add(n)
		gr.lifeGrew(n)
	}
}

// dropBelow drops the held below record and returns what its memos were charged.
func (gr *Graph) dropBelow() {
	if m := gr.below.memo; m != nil {
		gr.lifeGrew(-m.Swap(0))
	}
	gr.below = belowHeld{}
}

// loadBelow reads the generation's below run, if it has one (none until publication stores it). A run that failed at
// publication (an Absent record) is held as no run (HoldBelow), its reason and detail kept for the generation's
// absence.
func (gr *Graph) loadBelow(ctx context.Context) (*model.BelowRecord, error) {
	rec, _, err := gr.g.Below(ctx, BelowCode())
	return rec, err
}

// HoldBelow holds below record rec (nil: the generation has none): its key rows are numbered by the held key nodes,
// one lookup per stored key. A key no held row names has no node in this load (a per-scope load), and no read of it is
// held. A record of another call layer fails the load.
func (gr *Graph) HoldBelow(rec *model.BelowRecord) error {
	gr.dropBelow()
	if err := gr.HoldForward(rec); err != nil {
		return err
	}
	gr.JoinRuns(rec) // a publication load joined after the below run stored the record (a reader's load holds it)
	if rec == nil {
		return nil
	}
	if rec.Head.Absent != model.ReasonInvalid {
		gr.below.absent, gr.below.detail = rec.Head.Absent, rec.Detail.At(0)
		return nil
	}
	if int(rec.Head.Nodes) != len(gr.cl.Nodes.Unit) {
		return fmt.Errorf("%w: the below run holds %d nodes, the call layer %d", store.ErrCorrupt, rec.Head.Nodes, len(gr.cl.Nodes.Unit))
	}
	gr.below.memo = new(atomic.Int64)
	gr.below.keys = newKeyDAG(rec.Sets, rec.Members, rec.Below, rec.BelowComp, rec.Keys.Len())
	gr.below.keys.grew = []*atomic.Int64{gr.below.memo, &gr.life.held} // a value, not a closure: loads compare equal
	gr.below.keyRow = make(map[uint32]uint32, rec.Keys.Len())
	for i := range rec.Keys.Spans {
		if n, err := gr.NodeOf(rec.Keys.At(model.StrIx(i))); err == nil {
			gr.below.keyRow[n] = uint32(i)
		}
	}
	gr.below.rec = rec
	gr.below.writers = &sync.Map{}
	gr.below.defUse = gr.holdDefUse(rec)
	return nil
}

// belowWhy is why what runs below the generation's calls is not known: the failed run's reason, or NotBuilt when the
// generation holds no below record; ReasonInvalid when it holds one.
func (gr *Graph) belowWhy() model.Reason {
	switch {
	case gr.below.rec != nil:
		return model.ReasonInvalid
	case gr.below.absent != model.ReasonInvalid:
		return gr.below.absent
	}
	return model.ReasonNotBuilt
}

// belowFlag reports whether call-layer node t has below flag f.
func (gr *Graph) belowFlag(t uint32, f uint8) bool {
	r := gr.below.rec
	return r != nil && int(t) < len(r.Flags) && r.Flags[t]&f != 0
}

// belowHolds reports whether a write at or below call-layer node t writes key node k: t's component or one at or below
// it writes k (keyDAG.holds).
func (gr *Graph) belowHolds(t, k uint32) bool {
	r := gr.below.rec
	row, ok := gr.below.keyRow[k]
	if r == nil || !ok || int(t) >= len(r.Set) {
		return false
	}
	return gr.below.keys.holds(r.Set[t], row)
}

// holdersBelow are the call-layer nodes below call value site whose sets hold key node k: the follow descends from
// the site's targets over call rows that are no spawn, only into nodes whose set holds k, so it pays only for the
// paths that lead to a writer of k.
func (gr *Graph) holdersBelow(site, k uint32) map[uint32]bool {
	seen := map[uint32]bool{}
	var stack []uint32
	enter := func(t uint32) {
		if !seen[t] && gr.belowHolds(t, k) {
			seen[t] = true
			stack = append(stack, t)
		}
	}
	gr.callTargets(site, enter)
	code := gr.codeAt(site)
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		gr.callRows(&gr.Fwd, x, code, func(e uint32) {
			if gr.Fwd.Aux[e]&model.AuxSpawn == 0 {
				enter(gr.Fwd.To[e])
			}
		})
		gr.valueCalled(x, enter)
	}
	return seen
}

// callTargets visits the call-layer nodes call value site names: its call rows, and for a call through a function
// value the callables its local function-value rows name (valueCallees), or, resolved across functions, the callee
// set the below record closes (valueCalls).
func (gr *Graph) callTargets(site uint32, visit func(t uint32)) {
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		if callKinds[gr.Fwd.Kind[e]] {
			visit(gr.Fwd.To[e])
		}
	})
	gr.valueCallees(site, func(t uint32, _ model.FuncRefForm, _ model.Completeness) { visit(t) })
	for _, t := range gr.values.at[site] {
		visit(t)
	}
}

// anyTarget reports whether pred holds for a node site's call rows name.
func (gr *Graph) anyTarget(site uint32, pred func(t uint32) bool) bool {
	hit := false
	gr.callTargets(site, func(t uint32) { hit = hit || pred(t) })
	return hit
}

// layerCode reports whether call-layer node t is repository code: a callable with facts, or a dispatch node (its
// candidates are).
func (gr *Graph) layerCode(t uint32) bool {
	if int(t) >= len(gr.cl.Nodes.Kind) {
		return false // a declaration node outside the call layer
	}
	return gr.Fn(t) || gr.cl.Nodes.Kind[t] == model.LinkUnitDispatch
}

// belowAt is why what runs below call value site is not known: the site's own op (no rule, opaque, a call through a
// function value resolved across functions whose callee set the below record does not close), the generation's
// missing below record, or the first target the record marks; ReasonInvalid when it is known.
func (gr *Graph) belowAt(site uint32) model.Reason {
	if gr.noRule(gr.fns[gr.Owner[site]], gr.Local(site)) || gr.Op[site] == model.OpOpaqueCall {
		return gr.Why[site]
	}
	if gr.Flags[site]&FlagIndirect != 0 && !gr.valueResolved(site) {
		return model.ReasonOpenDispatch // its callees resolve across functions, per question: none is known here
	}
	if why := gr.belowWhy(); why != model.ReasonInvalid {
		return why
	}
	why := model.ReasonInvalid
	r := gr.below.rec
	gr.callTargets(site, func(t uint32) {
		if why == model.ReasonInvalid && int(t) < len(r.Unknown) {
			why = r.Unknown[t]
		}
	})
	return why
}
