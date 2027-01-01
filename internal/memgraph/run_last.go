package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Some lanes of a question may go on without a useful end: where a router goes, in a program whose types hold each other
// in circles (nats-server: RouterUsesWork). Followed in turn with the others they kept the whole answer from coming, the
// conditions in the same function too. So they are followed last (Desc.Last), for the work the routes question may take.
// Past it what was found stands, and the answer breaks where the question went into them.

// lastLanes are a run's facts in the lanes of Desc.Last.
type lastLanes struct {
	facts []fact   // to follow when nothing else is left
	begun []uint32 // the nodes where the question went into one of the lanes
	from  int64    // the steps the run had taken when it followed the first
}

// keepLast reports whether fact f waits until nothing else is left to follow, and keeps it then.
func (r *run) keepLast(f fact) bool {
	d := r.d
	if r.tabulating() || !slices.Contains(d.Last, f.lane) {
		return false
	}
	if !slices.Contains(d.Last, r.factNow.lane) && !slices.Contains(r.last.begun, f.node) {
		r.last.begun = append(r.last.begun, f.node)
	}
	r.last.facts = append(r.last.facts, f)
	return true
}

// takeLast has the run go on with the facts kept for last, and reports whether there are any.
func (r *run) takeLast() bool {
	if r.stopped || len(r.last.facts) == 0 {
		return false
	}
	if r.fuse == nil {
		r.fuse, r.last.from = &routesWork, r.scanSteps()
	}
	r.queue, r.last.facts = r.last.facts, nil
	return true
}

// detailPastLast is the detail of the breaks where the lanes followed last ended at their work.
const detailPastLast = "the router of this registration was followed for as long as this question may take, and not to the end: what " +
	"runs in front of the handler may be missing; no condition in the code is missing for it"

// pastLast ends the question at the work its last lanes may take.
func (r *run) pastLast() {
	for _, n := range r.last.begun {
		r.brkKey("work", ResBreak{At: n, Kind: "absent", Reason: model.ReasonBudget, Far: n, NoneStored: true, Detail: detailPastLast})
	}
	r.queue, r.last.facts = nil, nil
}
