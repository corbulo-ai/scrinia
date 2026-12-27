package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// unstatedBreaks records the breaks at node n, which the walk goes on from, of a follow that states no break rules (a
// user's hand-written follow): an answer with gaps is never complete, and without rules nothing names
// the gaps the walk crossed. Over the call family it walks: forward, n's open callee sets (calleeOpenBreaks) or n as
// a dispatch node whose candidates are not all known; backward, n as a callable whose stored caller set (the call
// layer's) is open. Over any family, n as a value whose callable's facts are absent. These are the stored facts the
// tree's queries state as break rules (reach.json, origins.json); a follow that states its own rules decides its own
// breaks. A node the walk stops at (a rule's stop, the question's scope) is not gone on from and breaks nothing.
func (r *run) unstatedBreaks(n uint32) {
	d, gr := r.d, r.gr
	if r.tabulating() && !r.relationTabulation() || d.Ask != query.AskFollow || len(d.Breaks) > 0 {
		return
	}
	fwdCall, revCall := false, false
	for i := range d.Rules {
		if d.Rules[i].Fam != graphaccess.FamCall {
			continue
		}
		if d.Rules[i].Adj == Out {
			fwdCall = true
		} else {
			revCall = true
		}
	}
	switch gr.Kinds[n] {
	case KindCallable:
		if fwdCall && gr.Fn(n) {
			for _, b := range gr.calleeOpenBreaks(n) {
				r.brkKey("", b)
			}
		}
		if fwdCall && !gr.Fn(n) && gr.openDispatch(n) {
			why := gr.cl.Nodes.Reason[n]
			if why == model.ReasonInvalid {
				why = model.ReasonOpenDispatch
			}
			r.brkKey("", ResBreak{At: n, Kind: "open_dispatch", Reason: why, Paths: 1, Far: n, NoneStored: true,
				Detail: "a dispatch node whose candidates are not all known: the follow states no break rules"})
		}
		if revCall && gr.Fn(n) && !closedCompl(gr.cl.Nodes.Compl[n]) {
			r.brkKey("", ResBreak{At: n, Kind: "open_caller_set", Reason: gr.cl.Nodes.Reason[n], Paths: 1, Far: n, NoneStored: true,
				Detail: "the callable's caller set is not closed: the follow states no break rules"})
		}
	case KindValue:
		if gr.Flags[n]&FlagAbsent != 0 {
			r.brkKey("", ResBreak{At: n, Kind: "absent", Reason: gr.absentReason(n), Paths: 1, Far: n, NoneStored: true,
				Detail: "the facts of the value's callable are absent"})
		}
	}
}
